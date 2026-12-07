package winservice

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

// Interactive users can start, stop, and query the service. Network and
// Remote Desktop logons cannot exercise those rights.
const serviceSDDL = "D:(D;;0x34;;;NU)(D;;0x34;;;S-1-5-14)(A;;GA;;;SY)(A;;GA;;;BA)(A;;0x34;;;IU)"

var setServiceObjectSecurity = windows.NewLazySystemDLL("advapi32.dll").NewProc("SetServiceObjectSecurity")

func openService(access uint32) (*mgr.Service, error) {
	manager, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return nil, err
	}
	defer windows.CloseServiceHandle(manager)
	name, _ := windows.UTF16PtrFromString(Name)
	handle, err := windows.OpenService(manager, name, access)
	if err != nil {
		return nil, err
	}
	return &mgr.Service{Name: Name, Handle: handle}, nil
}

func StopService(ctx context.Context) error {
	service, err := openService(windows.SERVICE_STOP | windows.SERVICE_QUERY_STATUS)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return nil
	}
	if err != nil {
		return err
	}
	defer service.Close()
	for {
		status, err := service.Query()
		if err != nil || status.State == svc.Stopped {
			return err
		}
		if status.State != svc.StopPending && status.State != svc.StartPending {
			if _, err := service.Control(svc.Stop); err != nil && !errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) &&
				!errors.Is(err, windows.ERROR_SERVICE_CANNOT_ACCEPT_CTRL) {
				return err
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func InstalledHelper() (string, error) {
	programFiles, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFilesX64, 0)
	if err != nil {
		return "", err
	}
	return filepath.Join(programFiles, "Sing Man", "sing-man-service.exe"), nil
}

func Register() error {
	binary, err := os.Executable()
	if err != nil {
		return err
	}
	expected, err := InstalledHelper()
	if err != nil {
		return err
	}
	if !strings.EqualFold(binary, expected) {
		return fmt.Errorf("service must be registered from %s", expected)
	}
	dir, err := openDirectory(filepath.Dir(binary), 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(dir)
	if err := checkNoReparse(binary); err != nil {
		return err
	}
	_, root, err := openData(true)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(root)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := StopService(ctx); err != nil {
		return err
	}
	manager, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer manager.Disconnect()
	config := mgr.Config{
		ServiceType:      windows.SERVICE_WIN32_OWN_PROCESS,
		StartType:        mgr.StartManual,
		ErrorControl:     mgr.ErrorNormal,
		ServiceStartName: "LocalSystem",
		DisplayName:      "Sing Man Kernel Service",
		Description:      "Runs the Sing Man kernel on demand.",
	}
	sd, err := windows.SecurityDescriptorFromString(serviceSDDL)
	if err != nil {
		return err
	}
	service, err := manager.OpenService(Name)
	created := errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST)
	switch {
	case created:
		service, err = manager.CreateService(Name, binary, config)
	case err == nil:
		config.BinaryPathName = windows.EscapeArg(binary)
		if err := service.UpdateConfig(config); err != nil {
			service.Close()
			return err
		}
	}
	if err != nil {
		return err
	}
	defer service.Close()
	if ok, _, err := setServiceObjectSecurity.Call(uintptr(service.Handle), windows.DACL_SECURITY_INFORMATION, uintptr(unsafe.Pointer(sd))); ok == 0 {
		if created {
			return errors.Join(err, service.Delete())
		}
		return err
	}
	return nil
}

func Unregister() error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := StopService(ctx); err != nil {
		return err
	}
	service, err := openService(windows.DELETE)
	if err == nil {
		err = service.Delete()
		service.Close()
	}
	if err != nil && !errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) && !errors.Is(err, windows.ERROR_SERVICE_MARKED_FOR_DELETE) {
		return err
	}
	path, root, err := openData(false)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	err = checkNoReparse(path)
	windows.CloseHandle(root)
	if err != nil {
		return err
	}
	return os.RemoveAll(path)
}
