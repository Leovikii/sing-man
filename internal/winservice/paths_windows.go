package winservice

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const dataSDDL = "O:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;;FRFX;;;IU)"

var getAllUsersProfileDirectory = windows.NewLazySystemDLL("userenv.dll").NewProc("GetAllUsersProfileDirectoryW")

func dataPath() (string, error) {
	// Resolve ProgramData without loading the desktop shell into the service.
	buffer := make([]uint16, windows.MAX_PATH)
	size := uint32(len(buffer))
	ok, _, err := getAllUsersProfileDirectory.Call(uintptr(unsafe.Pointer(&buffer[0])), uintptr(unsafe.Pointer(&size)))
	if ok == 0 && err == windows.ERROR_INSUFFICIENT_BUFFER && size > uint32(len(buffer)) {
		buffer = make([]uint16, size)
		ok, _, err = getAllUsersProfileDirectory.Call(uintptr(unsafe.Pointer(&buffer[0])), uintptr(unsafe.Pointer(&size)))
	}
	if ok == 0 {
		return "", err
	}
	return filepath.Join(windows.UTF16ToString(buffer), "Sing Man"), nil
}

// Lock the directory against renaming until the privileged operation completes.
func openDirectory(path string, access uint32) (windows.Handle, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	handle, err := windows.CreateFile(name, access|windows.FILE_READ_ATTRIBUTES, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return 0, err
	}
	var info windows.ByHandleFileInformation
	err = windows.GetFileInformationByHandle(handle, &info)
	if err == nil && (info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 || info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0) {
		err = fmt.Errorf("refusing non-directory or reparse point at %s", path)
	}
	if err != nil {
		windows.CloseHandle(handle)
		return 0, err
	}
	return handle, nil
}

func openData(create bool) (string, windows.Handle, error) {
	path, err := dataPath()
	if err != nil {
		return "", 0, err
	}
	parent, err := openDirectory(filepath.Dir(path), 0)
	if err != nil {
		return "", 0, err
	}
	defer windows.CloseHandle(parent)
	expected, err := windows.SecurityDescriptorFromString(dataSDDL)
	if err != nil {
		return "", 0, err
	}
	if create {
		name, err := windows.UTF16PtrFromString(path)
		if err != nil {
			return "", 0, err
		}
		var sa windows.SecurityAttributes
		sa.Length = uint32(unsafe.Sizeof(sa))
		sa.SecurityDescriptor = expected
		if err := windows.CreateDirectory(name, &sa); err != nil && !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
			return "", 0, err
		}
	}
	root, err := openDirectory(path, windows.READ_CONTROL)
	if err != nil {
		return "", 0, err
	}
	if err := verifyDataACL(root, expected); err != nil {
		windows.CloseHandle(root)
		return "", 0, err
	}
	return path, root, nil
}

func verifyDataACL(handle windows.Handle, expected *windows.SECURITY_DESCRIPTOR) error {
	current, err := windows.GetSecurityInfo(handle, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	owner, _, err := current.Owner()
	if err != nil {
		return err
	}
	control, _, err := current.Control()
	if err != nil {
		return err
	}
	aces := func(sd *windows.SECURITY_DESCRIPTOR) string {
		_, value, _ := strings.Cut(sd.String(), "(")
		return value
	}
	if (!owner.IsWellKnown(windows.WinLocalSystemSid) && !owner.IsWellKnown(windows.WinBuiltinAdministratorsSid)) ||
		control&windows.SE_DACL_PROTECTED == 0 || aces(current) == "" || aces(current) != aces(expected) {
		return errors.New("Sing Man data directory has an unexpected owner or ACL")
	}
	return nil
}

func checkNoReparse(path string) error {
	return filepath.WalkDir(path, func(name string, _ os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		value, err := windows.UTF16PtrFromString(name)
		if err != nil {
			return err
		}
		attributes, err := windows.GetFileAttributes(value)
		if err != nil {
			return err
		}
		if attributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return fmt.Errorf("refusing reparse point at %s", name)
		}
		return nil
	})
}

const WebviewSetup = "MicrosoftEdgeWebview2Setup.exe"

// Only reclaim abandoned MkdirTemp stages. A live installer denies DELETE
// access to its directory even while the bootstrapper itself is closed.
func cleanWebviewStages(root string) {
	entries, _ := os.ReadDir(root)
	for _, entry := range entries {
		suffix, ok := strings.CutPrefix(entry.Name(), "webview-")
		if !ok || !entry.IsDir() {
			continue
		}
		n, err := strconv.ParseUint(suffix, 10, 32)
		if err != nil || strconv.FormatUint(n, 10) != suffix {
			continue
		}
		info, err := entry.Info()
		if err != nil || time.Since(info.ModTime()) < 24*time.Hour {
			continue
		}
		dir := filepath.Join(root, entry.Name())
		// ReadDir cannot share the DELETE handle used for the final check.
		if checkNoReparse(dir) != nil {
			continue
		}
		files, err := os.ReadDir(dir)
		if err != nil || len(files) > 1 || len(files) == 1 && (files[0].Name() != WebviewSetup || !files[0].Type().IsRegular()) {
			continue
		}
		handle, err := openDirectory(dir, windows.DELETE)
		if err != nil {
			continue
		}
		if len(files) == 1 {
			_ = os.Remove(filepath.Join(dir, WebviewSetup))
		}
		windows.CloseHandle(handle)
		_ = os.Remove(dir) // Only empty directories.
	}
}

func WithWebviewStage(run func(string) error) error {
	root, handle, err := openData(true)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(handle)
	cleanWebviewStages(root)
	dir, err := os.MkdirTemp(root, "webview-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	lock, err := openDirectory(dir, windows.FILE_LIST_DIRECTORY)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(lock)
	return run(dir)
}
