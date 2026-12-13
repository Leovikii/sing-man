package winservice

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/Leovikii/sing-man/internal/apprelease"
	"golang.org/x/sys/windows"
)

func WithStagedApplicationUpdate(source string, currentVersion func() (string, error), key []byte, run func(string) error) error {
	root, handle, err := openData(false)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(handle)
	name, err := windows.UTF16PtrFromString(filepath.Join(root, "app-update.lock"))
	if err != nil {
		return err
	}
	lock, err := windows.CreateFile(name, windows.GENERIC_WRITE, 0, nil, windows.OPEN_ALWAYS, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
		return errors.New("another application update is in progress")
	}
	if err != nil {
		return err
	}
	defer windows.CloseHandle(lock)
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	cleanStages(root, entries, "app-update-")
	current, err := currentVersion()
	if err != nil {
		return err
	}
	stage, err := os.MkdirTemp(root, "app-update-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	installer, err := stageLocalAppUpdate(source, stage, current, key)
	if err != nil {
		return err
	}
	return run(installer)
}

func stageLocalAppUpdate(source, stage, current string, key []byte) (string, error) {
	source = filepath.Clean(source)
	volume := filepath.VolumeName(source)
	if !filepath.IsAbs(source) || len(volume) != 2 {
		return "", errors.New("application update source must be a local directory")
	}
	drive, _ := windows.UTF16PtrFromString(volume + `\`)
	kind := windows.GetDriveType(drive)
	if kind != windows.DRIVE_FIXED && kind != windows.DRIVE_REMOVABLE && kind != windows.DRIVE_RAMDISK {
		return "", errors.New("application update source must use a local disk")
	}
	// Hold each ancestor against renaming so an elevated read cannot follow
	// a directory replaced with a junction after validation.
	ancestry := []string{source}
	for parent := filepath.Dir(source); parent != ancestry[len(ancestry)-1]; parent = filepath.Dir(parent) {
		ancestry = append(ancestry, parent)
	}
	for i := len(ancestry) - 1; i >= 0; i-- {
		handle, err := openDirectory(ancestry[i], 0)
		if err != nil {
			return "", err
		}
		defer windows.CloseHandle(handle)
	}
	return stageAppUpdate(source, stage, current, key)
}

func stageAppUpdate(source, stage, current string, key []byte) (string, error) {
	manifest, err := readUpdateMetadata(filepath.Join(source, "release.manifest"))
	if err != nil {
		return "", err
	}
	signature, err := readUpdateMetadata(filepath.Join(source, "release.manifest.ed25519"))
	if err != nil {
		return "", err
	}
	release, err := apprelease.VerifyManifest(manifest, key, signature, "x64", "sing-man-windows-x64-setup.exe", "-setup.exe")
	if err != nil {
		return "", err
	}
	if apprelease.Compare(release.Version, current) <= 0 {
		return "", errors.New("application update must be newer than the installed version")
	}
	input, err := boundedUpdateFile(filepath.Join(source, release.Asset))
	if err != nil {
		return "", err
	}
	defer input.Close()
	target := filepath.Join(stage, release.Asset)
	output, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	digest := sha256.New()
	size, copyErr := io.Copy(io.MultiWriter(output, digest), io.LimitReader(input, release.Size+1))
	if err := errors.Join(copyErr, output.Close()); err != nil {
		os.Remove(target)
		return "", err
	}
	if size != release.Size || hex.EncodeToString(digest.Sum(nil)) != release.SHA256 {
		os.Remove(target)
		return "", errors.New("staged application update did not match its signature")
	}
	return target, nil
}

// boundedUpdateFile opens the exact file used for verification, with write
// and delete sharing disabled for the lifetime of the read.
func boundedUpdateFile(name string) (*os.File, error) {
	path, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(path, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, err
	}
	var info windows.ByHandleFileInformation
	kind, kindErr := windows.GetFileType(h)
	err = windows.GetFileInformationByHandle(h, &info)
	if err != nil || kindErr != nil || kind != windows.FILE_TYPE_DISK ||
		info.FileAttributes&(windows.FILE_ATTRIBUTE_DIRECTORY|windows.FILE_ATTRIBUTE_REPARSE_POINT) != 0 {
		windows.CloseHandle(h)
		return nil, errors.New("application update requires an ordinary file")
	}
	return os.NewFile(uintptr(h), name), nil
}

func readUpdateMetadata(name string) ([]byte, error) {
	file, err := boundedUpdateFile(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 4097))
	if err != nil || len(data) > 4096 {
		return nil, errors.New("invalid application update metadata")
	}
	return data, nil
}
