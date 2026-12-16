package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
	"unsafe"

	"github.com/Leovikii/sing-man/internal/winservice"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const autoRunKey = `Software\Microsoft\Windows\CurrentVersion\Run`
const internetSettings = winservice.InternetSettings

var dwmAttribute = windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")

func sessionUser() (string, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", err
	}
	return user.User.Sid.String(), nil
}

func windowEvent(user, action string) *uint16 {
	name, _ := windows.UTF16PtrFromString(`Local\SingMan-` + user + "-" + action)
	return name
}

func windowIPCAttributes(user string) (*windows.SecurityAttributes, error) {
	descriptor, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;SY)(A;;GA;;;" + user + ")S:(ML;;NW;;;ME)")
	if err != nil {
		return nil, err
	}
	return &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: descriptor}, nil
}

func signalWindow(user, action string) bool {
	event, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, windowEvent(user, action))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(event)
	return windows.SetEvent(event) == nil
}

func requestQuit(lock windows.Handle, user string) error {
	// Keep waiting for the user's decision without reopening a cancelled dialog.
	sent := false
	for range 15 {
		if !sent {
			sent = signalWindow(user, "exit")
		}
		status, err := windows.WaitForSingleObject(lock, 1000)
		if err != nil {
			return err
		}
		if status == windows.WAIT_OBJECT_0 || status == windows.WAIT_ABANDONED {
			return windows.ReleaseMutex(lock)
		}
	}
	return errors.New("Sing Man is still running")
}

func monitorWindow(user string, attributes *windows.SecurityAttributes, show, quit func()) (func(), error) {
	showEvent, err := windows.CreateEvent(attributes, 0, 0, windowEvent(user, "show"))
	if showEvent == 0 {
		return nil, err
	}
	exitEvent, err := windows.CreateEvent(attributes, 0, 0, windowEvent(user, "exit"))
	if exitEvent == 0 {
		windows.CloseHandle(showEvent)
		return nil, err
	}
	stopEvent, err := windows.CreateEvent(nil, 1, 0, nil)
	if stopEvent == 0 {
		windows.CloseHandle(showEvent)
		windows.CloseHandle(exitEvent)
		return nil, err
	}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		defer windows.CloseHandle(showEvent)
		defer windows.CloseHandle(exitEvent)
		for {
			status, err := windows.WaitForMultipleObjects([]windows.Handle{stopEvent, showEvent, exitEvent}, false, windows.INFINITE)
			if err != nil {
				return
			}
			switch status {
			case windows.WAIT_OBJECT_0 + 1:
				go show()
			case windows.WAIT_OBJECT_0 + 2:
				go quit()
			default:
				return
			}
		}
	}()
	return func() {
		windows.SetEvent(stopEvent)
		<-stopped
		windows.CloseHandle(stopEvent)
	}, nil
}

func shellExecute(verb, file, args string, show int32) error {
	operation, _ := windows.UTF16PtrFromString(verb)
	path, err := windows.UTF16PtrFromString(file)
	if err != nil {
		return err
	}
	parameters, err := windows.UTF16PtrFromString(args)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, operation, path, parameters, nil, show)
}

func launchElevatedProcess(path, args string, show int32) (windows.Handle, error) {
	// Keep a process handle and complete the shell handoff on this goroutine.
	type executeInfo struct {
		size, mask                  uint32
		window                      windows.Handle
		verb, file, parameters, dir *uint16
		show                        int32
		instance, list              uintptr
		class                       *uint16
		key                         windows.Handle
		hotkey                      uint32
		icon, process               windows.Handle
	}
	verb, _ := windows.UTF16PtrFromString("runas")
	file, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	parameters, err := windows.UTF16PtrFromString(args)
	if err != nil {
		return 0, err
	}
	info := executeInfo{mask: 0x140, verb: verb, file: file, parameters: parameters, show: show}
	info.size = uint32(unsafe.Sizeof(info))
	proc := windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")
	if success, _, err := proc.Call(uintptr(unsafe.Pointer(&info))); success == 0 {
		return 0, err
	}
	return info.process, nil
}

func autostartEnabled() bool {
	key, err := registry.OpenKey(registry.CURRENT_USER, autoRunKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer key.Close()
	_, _, err = key.GetStringValue("Sing Man")
	return err == nil
}

func setAutostart(enabled bool) error {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, autoRunKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	if !enabled {
		if err := key.DeleteValue("Sing Man"); !errors.Is(err, registry.ErrNotExist) {
			return err
		}
		return nil
	}
	path, err := os.Executable()
	if err != nil {
		return err
	}
	return key.SetStringValue("Sing Man", `"`+path+`" --autostart`)
}

func (b *Backend) SetWindowTheme(mode string, dark bool) error {
	if mode != "system" && mode != "light" && mode != "dark" {
		return errors.New("invalid window theme")
	}
	color := int32(0)
	if dark {
		color = 1
	}
	window := b.window.Load()
	if window == nil {
		return errors.New("window is unavailable")
	}
	hwnd := window.NativeWindow()
	if hwnd == nil {
		return errors.New("window is unavailable")
	}
	result, _, _ := dwmAttribute.Call(uintptr(hwnd), 20, uintptr(unsafe.Pointer(&color)), unsafe.Sizeof(color))
	if result != 0 {
		return fmt.Errorf("could not set native window theme: 0x%x", uint32(result))
	}
	backdrop := int32(2) // DWMSBT_MAINWINDOW
	result, _, _ = dwmAttribute.Call(uintptr(hwnd), 38, uintptr(unsafe.Pointer(&backdrop)), unsafe.Sizeof(backdrop))
	if result != 0 {
		return fmt.Errorf("native Mica is unavailable: 0x%x", uint32(result))
	}
	return nil
}

func (b *Backend) enableProxy(ctx context.Context, client *winservice.Client, process *coreProcess, server string) error {
	deadline, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	for !winservice.OwnsListener(process.pid, server) {
		select {
		case <-process.exited:
			return errors.New("sing-box quit before its proxy listener became available")
		case <-deadline.Done():
			return errors.New("the sing-box proxy listener is unavailable")
		case <-time.After(100 * time.Millisecond):
		}
	}
	b.proxyMu.Lock()
	defer b.proxyMu.Unlock()
	if b.sessionEnding {
		return context.Canceled
	}
	key, _, err := registry.CreateKey(registry.CURRENT_USER, b.proxyKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	state, err := winservice.ReadProxy(key)
	if err != nil {
		return err
	}
	state.Owned = server
	if err := b.save("runtime/proxy.json", state); err != nil {
		return err
	}
	if b.proxyKey == internetSettings {
		syncContext, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if _, err := client.Call(syncContext, winservice.Request{Operation: winservice.SyncProxyBackup, Proxy: &state}); err != nil {
			return err
		}
	}
	if err := key.SetStringValue("ProxyServer", server); err != nil {
		return err
	}
	if err := key.SetDWordValue("ProxyEnable", 1); err != nil {
		return err
	}
	if b.proxyKey == internetSettings {
		winservice.RefreshProxy()
	}
	return nil
}

var errSavedProxy = errors.New("could not read saved system proxy settings")

func (b *Backend) restoreProxy() error {
	b.proxyMu.Lock()
	defer b.proxyMu.Unlock()
	return b.restoreProxyLocked()
}

func (b *Backend) restoreProxyOrReport() error {
	err := b.restoreProxy()
	if err != nil {
		b.reportProxyRecoveryFailure(err)
	}
	return err
}

func (b *Backend) reportProxyRecoveryFailure(err error) {
	if err != nil {
		b.mu.Lock()
		b.status = "recoveryFailed"
		b.mu.Unlock()
	}
}

func (b *Backend) endSession() error {
	b.proxyMu.Lock()
	defer b.proxyMu.Unlock()
	b.sessionEnding = true
	return b.restoreProxyLocked()
}

func (b *Backend) restoreProxyLocked() error {
	path := filepath.Join(b.dir, "runtime/proxy.json")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var previous winservice.ProxyBackup
	if err := json.Unmarshal(data, &previous); err != nil || previous.Owned == "" {
		return errSavedProxy
	}
	_, err = winservice.RestoreProxy(registry.CURRENT_USER, b.proxyKey, previous)
	if err != nil {
		return err
	}
	if b.proxyKey == internetSettings {
		winservice.RefreshProxy()
	}
	return os.Remove(path)
}

func openExplorer(args ...string) error {
	dir, err := windows.GetWindowsDirectory()
	if err != nil {
		return err
	}
	cmd := exec.Command(filepath.Join(dir, "explorer.exe"), args...)
	if err = cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

func desktopWorkDir() string {
	user, err := sessionUser()
	if err != nil {
		return ""
	}
	root, err := windows.KnownFolderPath(windows.FOLDERID_ProgramData, 0)
	if err != nil {
		return ""
	}
	return filepath.Join(root, "Sing Man", "run", user)
}
