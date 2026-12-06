package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const autoRunKey = `Software\Microsoft\Windows\CurrentVersion\Run`
const internetSettings = `Software\Microsoft\Windows\CurrentVersion\Internet Settings`

var tcpTable = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetExtendedTcpTable")
var internetOption = windows.NewLazySystemDLL("wininet.dll").NewProc("InternetSetOptionW")
var dwmAttribute = windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")

func sessionUser() (string, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", err
	}
	return user.User.Sid.String(), nil
}

func launchElevated() error {
	// A split token can elevate within the current user profile and HKCU hive.
	var elevationType, size uint32
	if err := windows.GetTokenInformation(windows.GetCurrentProcessToken(), windows.TokenElevationType,
		(*byte)(unsafe.Pointer(&elevationType)), uint32(unsafe.Sizeof(elevationType)), &size); err != nil {
		return err
	}
	const tokenElevationTypeLimited = 3
	if elevationType != tokenElevationTypeLimited {
		return errors.New("Windows must be able to elevate the current account to manage this configuration")
	}
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	user, err := sessionUser()
	if err != nil {
		return err
	}
	id := newID()
	attributes, err := windowIPCAttributes(user)
	if err != nil {
		return err
	}
	ready, err := windows.CreateEvent(attributes, 1, 0, windowEvent(user, "elevate-ready-"+id))
	if ready == 0 {
		return err
	}
	defer windows.CloseHandle(ready)
	commit, err := windows.CreateEvent(attributes, 1, 0, windowEvent(user, "elevate-commit-"+id))
	if commit == 0 {
		return err
	}
	defer windows.CloseHandle(commit)
	if err := shellExecute("runas", executable, "--start-core "+user+" "+id, 1); err != nil {
		return err
	}
	if result, err := windows.WaitForSingleObject(ready, 5000); err != nil || result != windows.WAIT_OBJECT_0 {
		return errors.New("elevated Sing Man did not confirm startup")
	}
	return windows.SetEvent(commit)
}

func acceptElevatedHandoff(user, id string) error {
	commit, err := windows.OpenEvent(windows.SYNCHRONIZE, false, windowEvent(user, "elevate-commit-"+id))
	if err != nil {
		return err
	}
	defer windows.CloseHandle(commit)
	ready, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, windowEvent(user, "elevate-ready-"+id))
	if err != nil {
		return err
	}
	defer windows.CloseHandle(ready)
	if err := windows.SetEvent(ready); err != nil {
		return err
	}
	if result, err := windows.WaitForSingleObject(commit, 5000); err != nil || result != windows.WAIT_OBJECT_0 {
		return errors.New("the original Sing Man instance did not confirm handoff")
	}
	return nil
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

func signalWindow(user, action string) {
	event, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, windowEvent(user, action))
	if err == nil {
		defer windows.CloseHandle(event)
		windows.SetEvent(event)
	}
}

func requestQuit(lock windows.Handle, user string) error {
	for range 15 {
		signalWindow(user, "exit")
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
				return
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
	if result != 0 && uint32(result) != 0x80070057 {
		return fmt.Errorf("native Mica is unavailable: 0x%x", uint32(result))
	}
	return nil
}

func ownsWindowsListener(pid int, listen string) bool {
	owners := inspectWindowsListeners(listen, true)
	return pid > 0 && len(owners) == 1 && owners[0] == uint32(pid)
}

func windowsListeners(listen string) []uint32 {
	return inspectWindowsListeners(listen, false)
}

func inspectWindowsListeners(listen string, includeDualStack bool) []uint32 {
	host, port, err := net.SplitHostPort(listen)
	if host == "" {
		host = "0.0.0.0"
	}
	address, ipErr := netip.ParseAddr(host)
	number, portErr := strconv.ParseUint(port, 10, 16)
	if err != nil || ipErr != nil || portErr != nil || number == 0 {
		return nil
	}
	address = address.Unmap()
	owners := windowsListenersForAddress(address, uint16(number), false)
	if includeDualStack && len(owners) == 0 {
		if address.Is4() {
			owners = windowsListenersForAddress(netip.IPv6Unspecified(), uint16(number), true)
		} else if address.IsUnspecified() {
			owners = windowsListenersForAddress(netip.IPv4Unspecified(), uint16(number), false)
		}
	}
	return owners
}

func windowsListenersForAddress(address netip.Addr, port uint16, wildcardOnly bool) []uint32 {
	family, rowSize := uintptr(windows.AF_INET), 24
	if address.Is6() {
		family, rowSize = windows.AF_INET6, 56
	}
	var size uint32
	tcpTable.Call(0, uintptr(unsafe.Pointer(&size)), 0, family, 3, 0)
	for attempt := 0; size >= 4 && size <= 16<<20 && attempt < 3; attempt++ {
		data := make([]byte, size)
		result, _, _ := tcpTable.Call(uintptr(unsafe.Pointer(&data[0])), uintptr(unsafe.Pointer(&size)), 0, family, 3, 0)
		if result == uintptr(windows.ERROR_INSUFFICIENT_BUFFER) {
			continue
		}
		if result != 0 {
			return nil
		}
		return listenerOwners(data, rowSize, address, port, wildcardOnly)
	}
	return nil
}

func matchesWindowsListener(data []byte, rowSize int, address netip.Addr, port uint16, pid uint32) bool {
	owners := windowsListenerOwners(data, rowSize, address, port)
	return len(owners) == 1 && owners[0] == pid
}

func windowsListenerOwners(data []byte, rowSize int, address netip.Addr, port uint16) []uint32 {
	return listenerOwners(data, rowSize, address, port, false)
}

func listenerOwners(data []byte, rowSize int, address netip.Addr, port uint16, wildcardOnly bool) []uint32 {
	if len(data) < 4 {
		return nil
	}
	count := int(binary.LittleEndian.Uint32(data[:4]))
	if count > (len(data)-4)/rowSize {
		return nil
	}
	var owners []uint32
	for i := range count {
		row := data[4+i*rowSize : 4+(i+1)*rowSize]
		ip := netip.AddrFrom4([4]byte(row[4:8]))
		portOffset, stateOffset := 8, 0
		if rowSize == 56 {
			ip, portOffset, stateOffset = netip.AddrFrom16([16]byte(row[:16])), 20, 48
		}
		if binary.BigEndian.Uint16(row[portOffset:]) != port || binary.LittleEndian.Uint32(row[stateOffset:]) != 2 || wildcardOnly && !ip.IsUnspecified() ||
			(!address.IsUnspecified() && !ip.IsUnspecified() && ip != address) {
			continue
		}
		owner := binary.LittleEndian.Uint32(row[rowSize-4:])
		if !slices.Contains(owners, owner) {
			owners = append(owners, owner)
		}
	}
	return owners
}

type proxyState struct {
	Server  *string
	Enabled *uint32
	Owned   string
}

func readProxy(key registry.Key) (proxyState, error) {
	var state proxyState
	if server, _, err := key.GetStringValue("ProxyServer"); err == nil {
		state.Server = &server
	} else if !errors.Is(err, registry.ErrNotExist) {
		return state, err
	}
	if enabled, _, err := key.GetIntegerValue("ProxyEnable"); err == nil {
		value := uint32(enabled)
		state.Enabled = &value
	} else if !errors.Is(err, registry.ErrNotExist) {
		return state, err
	}
	return state, nil
}

func refreshProxy() {
	internetOption.Call(0, 39, 0, 0)
	internetOption.Call(0, 37, 0, 0)
}

func (b *Backend) enableProxy(ctx context.Context, process *coreProcess, server string) error {
	deadline, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	for !ownsWindowsListener(process.command.Process.Pid, server) {
		select {
		case <-process.exited:
			return errors.New("sing-box quit before its proxy listener became available")
		case <-deadline.Done():
			return errors.New("the sing-box proxy listener is unavailable")
		case <-time.After(100 * time.Millisecond):
		}
	}
	key, _, err := registry.CreateKey(registry.CURRENT_USER, b.proxyKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	state, err := readProxy(key)
	if err != nil {
		return err
	}
	state.Owned = server
	if err := b.save("proxy.json", state); err != nil {
		return err
	}
	if err := key.SetStringValue("ProxyServer", server); err != nil {
		return err
	}
	if err := key.SetDWordValue("ProxyEnable", 1); err != nil {
		return err
	}
	if b.proxyKey == internetSettings {
		refreshProxy()
	}
	return nil
}

var errSavedProxy = errors.New("could not read saved system proxy settings")

func (b *Backend) restoreProxy() error {
	path := filepath.Join(b.dir, "proxy.json")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var previous proxyState
	if err := json.Unmarshal(data, &previous); err != nil || previous.Owned == "" {
		return errSavedProxy
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, b.proxyKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	current, err := readProxy(key)
	if err != nil {
		return err
	}
	if current.Server != nil && strings.EqualFold(*current.Server, previous.Owned) {
		if current.Enabled != nil && *current.Enabled == 1 {
			if previous.Enabled == nil {
				err = key.DeleteValue("ProxyEnable")
			} else {
				err = key.SetDWordValue("ProxyEnable", *previous.Enabled)
			}
			if err != nil {
				return err
			}
		}
		if previous.Server == nil {
			err = key.DeleteValue("ProxyServer")
		} else {
			err = key.SetStringValue("ProxyServer", *previous.Server)
		}
		if err != nil {
			return err
		}
		if b.proxyKey == internetSettings {
			refreshProxy()
		}
	}
	return os.Remove(path)
}
