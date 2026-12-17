package winservice

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	"github.com/Leovikii/sing-man/internal/apprelease"
	"github.com/Leovikii/sing-man/internal/corefetch"
	"golang.org/x/sys/windows"
)

func InstalledVersion() (string, error) {
	root, err := dataPath()
	if err != nil {
		return "", err
	}
	return installedVersion(root)
}

func installedVersion(root string) (string, error) {
	data, err := os.ReadFile(filepath.Join(root, "core", "version"))
	if err != nil {
		return "", err
	}
	if version := string(data); apprelease.ValidVersion(version) {
		return version, nil
	}
	return "", errors.New("invalid installed sing-box version")
}

func writeInstalledVersion(file, version string) error {
	if err := os.WriteFile(file, []byte(version), 0o600); err != nil {
		return err
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;FA;;;SY)(A;;FA;;;BA)(A;;FR;;;IU)")
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(file, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil)
}

func (e *engine) installCore(ctx context.Context, request Request, receive func(int64, io.Writer) error) error {
	defer e.refreshVersion()
	version, config := request.Version, request.Config
	if !apprelease.ValidVersion(version) {
		return errors.New("invalid sing-box version")
	}
	current := e.snapshot()
	if current.Version != "" && corefetch.Compare(version, current.Version) <= 0 {
		return errors.New("installed sing-box is already at this release or newer")
	}
	client, err := corefetch.New(corefetch.Options{Platform: "windows", Arch: "amd64", Accelerate: request.Accelerate, Preview: request.Preview, Version: version})
	if err != nil {
		return err
	}
	defer client.Close()
	asset, err := client.Resolve(ctx)
	if err != nil {
		return err
	}
	stage, err := os.MkdirTemp(e.run, "core-update-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	archive := filepath.Join(stage, asset.Name)
	if err := receiveCoreArchive(archive, asset, receive); err != nil {
		return err
	}
	defer debug.FreeOSMemory()
	extracted := filepath.Join(stage, "core")
	if err := extractCore(archive, extracted); err != nil {
		return err
	}
	exe := filepath.Join(extracted, "sing-box.exe")
	if err := checkVersion(ctx, exe, asset.Version); err != nil {
		return err
	}
	if err := writeInstalledVersion(filepath.Join(extracted, "version"), asset.Version); err != nil {
		return err
	}
	if current.PID != 0 && len(config) == 0 {
		return errors.New("running configuration is required to update sing-box")
	}
	var candidate string
	if len(config) != 0 {
		candidate, err = e.check(ctx, exe, config)
		if err != nil {
			return err
		}
		defer func() {
			if candidate != "" {
				os.Remove(candidate)
			}
		}()
	}
	destination := filepath.Dir(e.executable())
	hadCore, err := presentCore(destination)
	if err != nil {
		return err
	}
	backup := filepath.Join(e.root, "core.previous")
	if err := clearStaleCoreBackup(e.root); err != nil {
		return err
	}
	if err := createCoreJournal(e.root, hadCore); err != nil {
		return err
	}
	err = e.stop()
	if err == nil && hadCore {
		err = renameCore(destination, backup)
	}
	if err == nil {
		err = renameCore(extracted, destination)
	}
	if err == nil && current.PID != 0 {
		err = e.start(ctx, candidate, current.Mode)
		candidate = ""
	}
	if err == nil {
		err = os.Remove(filepath.Join(e.root, "core.pending"))
	}
	if err != nil {
		if stopErr := e.stop(); stopErr != nil {
			return errors.Join(err, stopErr)
		}
		if recoverErr := recoverCore(e.root); recoverErr != nil {
			return errors.Join(err, recoverErr)
		}
		if hadCore && current.PID != 0 && ctx.Err() == nil {
			checked, checkErr := e.check(ctx, e.executable(), config)
			if checkErr != nil {
				return errors.Join(err, checkErr)
			}
			err = errors.Join(err, e.start(ctx, checked, current.Mode))
		}
		return err
	}
	cleanCommittedBackup(backup)
	return nil
}

func receiveCoreArchive(archive string, asset corefetch.Asset, receive func(int64, io.Writer) error) error {
	file, err := os.OpenFile(archive, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	hash := sha256.New()
	receiveErr := receive(asset.Size, io.MultiWriter(file, hash))
	info, statErr := file.Stat()
	if err := errors.Join(receiveErr, statErr, file.Sync(), file.Close()); err != nil {
		return err
	}
	if info.Size() != asset.Size || hex.EncodeToString(hash.Sum(nil)) != asset.SHA256 {
		return errors.New("sing-box archive does not match the official release digest")
	}
	return nil
}

func createCoreJournal(root string, hadCore bool) error {
	path := filepath.Join(root, "core.pending")
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	state := "new"
	if hadCore {
		state = "replace"
	}
	_, err = file.WriteString(state)
	if err := errors.Join(err, file.Sync(), file.Close()); err != nil {
		return errors.Join(err, os.Remove(path))
	}
	return nil
}

func presentCore(path string) (bool, error) {
	err := checkNoReparse(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func clearStaleCoreBackup(root string) error {
	if _, err := os.Lstat(filepath.Join(root, "core.pending")); err == nil {
		return errors.New("incomplete kernel update requires service restart")
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	path := filepath.Join(root, "core.previous")
	present, err := presentCore(path)
	if err != nil || !present {
		return err
	}
	return retryCoreFile(func() error { return os.RemoveAll(path) })
}

func cleanCommittedBackup(path string) {
	if err := retryCoreFile(func() error { return os.RemoveAll(path) }); err != nil {
		log.Printf("deferred kernel backup cleanup: %v", err)
	}
}

func recoverCore(root string) error {
	backup := filepath.Join(root, "core.previous")
	current := filepath.Join(root, "core")
	journal := filepath.Join(root, "core.pending")
	saved, err := presentCore(backup)
	if err != nil {
		return err
	}
	installed, err := presentCore(current)
	if err != nil {
		return err
	}
	state, err := os.ReadFile(journal)
	if errors.Is(err, os.ErrNotExist) {
		cleanCommittedBackup(backup)
		return nil
	}
	if err != nil {
		return err
	}
	switch string(state) {
	case "new":
		if saved {
			return errors.New("unexpected previous core during first installation")
		}
		if err := retryCoreFile(func() error { return os.RemoveAll(current) }); err != nil {
			return err
		}
	case "replace":
		if saved {
			if err := retryCoreFile(func() error { return os.RemoveAll(current) }); err != nil {
				return err
			}
			if err := renameCore(backup, current); err != nil {
				return err
			}
		} else if !installed {
			return errors.New("kernel replacement lost both core directories")
		}
	default:
		return errors.New("invalid kernel replacement journal")
	}
	return os.Remove(journal)
}

func renameCore(from, to string) error {
	return retryCoreFile(func() error { return os.Rename(from, to) })
}

func retryCoreFile(operation func() error) error {
	for attempt := 0; ; attempt++ {
		err := operation()
		if attempt == 4 || !(errors.Is(err, windows.ERROR_SHARING_VIOLATION) ||
			errors.Is(err, windows.ERROR_LOCK_VIOLATION) || errors.Is(err, windows.ERROR_ACCESS_DENIED)) {
			return err
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func (e *engine) removeCore() error {
	defer e.refreshVersion()
	if err := e.stop(); err != nil {
		return err
	}
	if err := e.restoreProxy(); err != nil {
		return err
	}
	if err := clearStaleCoreBackup(e.root); err != nil {
		return err
	}
	destination := filepath.Dir(e.executable())
	if err := checkNoReparse(destination); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	stage, err := os.MkdirTemp(e.run, "core-remove-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	return renameCore(destination, filepath.Join(stage, "core"))
}

func checkVersion(ctx context.Context, executable, version string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var reported string
	err := runProcess(ctx, executable, filepath.Dir(executable), []string{"version"}, func(line string) {
		if value, ok := strings.CutPrefix(strings.TrimSpace(line), "sing-box version "); ok {
			reported = value
		}
	})
	if err != nil {
		return err
	}
	if reported != version {
		return errors.New("staged sing-box does not match the selected release")
	}
	return nil
}

func extractCore(archive, destination string) error {
	entries, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer entries.Close()
	if err := os.Mkdir(destination, 0o700); err != nil {
		return err
	}
	allowed := map[string]string{
		"sing-box.exe": "sing-box.exe", "wintun.dll": "wintun.dll",
		"windivert.dll": "WinDivert.dll", "windivert64.sys": "WinDivert64.sys",
	}
	for _, entry := range entries.File {
		name := strings.TrimSuffix(entry.Name, "/")
		if !filepath.IsLocal(filepath.FromSlash(name)) || path.Clean(name) != name || strings.ContainsAny(name, "\\:") ||
			!entry.Mode().IsRegular() && !entry.Mode().IsDir() {
			return errors.New("unexpected sing-box archive entry")
		}
		target, accept := allowed[strings.ToLower(path.Base(name))]
		if !accept {
			continue
		}
		if !entry.Mode().IsRegular() || entry.UncompressedSize64 > 128<<20 {
			return errors.New("invalid sing-box archive file")
		}
		in, err := entry.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(filepath.Join(destination, target), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			in.Close()
			return err
		}
		n, copyErr := io.Copy(out, io.LimitReader(in, int64(entry.UncompressedSize64)+1))
		if err := errors.Join(copyErr, in.Close(), out.Close()); err != nil {
			return err
		}
		if n != int64(entry.UncompressedSize64) {
			return fmt.Errorf("unexpected size for %s", target)
		}
	}
	return nil
}
