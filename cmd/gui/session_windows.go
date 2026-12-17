package main

import (
	"fmt"
	"os"
	"runtime"
	"unsafe"

	"github.com/Leovikii/sing-man/internal/winservice"
	"golang.org/x/sys/windows"
)

func sessionWindowClassName() *uint16 {
	name, _ := windows.UTF16PtrFromString(fmt.Sprintf("SingManSessionEnd-%d", os.Getpid()))
	return name
}

// watchSessionEnd owns a hidden top-level window so broadcasts still arrive
// after the Wails window closes to the tray.
func watchSessionEnd(restore, suspend, resume func()) (func(), error) {
	const (
		wmQueryEndSession = 0x0011
		wmEndSession      = 0x0016
		wmClose           = 0x0010
		wmDestroy         = 0x0002
		wmPowerBroadcast  = 0x0218
	)
	user := windows.NewLazySystemDLL("user32.dll")
	setPriority := windows.NewLazySystemDLL("kernel32.dll").NewProc("SetProcessShutdownParameters")
	if ok, _, err := setPriority.Call(0x300, 0); ok == 0 {
		return nil, fmt.Errorf("set session shutdown priority: %w", err)
	}
	defWindowProc := user.NewProc("DefWindowProcW")
	postQuitMessage := user.NewProc("PostQuitMessage")
	callback := windows.NewCallback(func(hwnd uintptr, msg uint32, wparam, lparam uintptr) uintptr {
		switch msg {
		case wmQueryEndSession:
			return 1
		case wmEndSession:
			if wparam != 0 {
				restore()
			}
			return 0
		case wmPowerBroadcast:
			if suspend != nil && wparam == winservice.PowerSuspend {
				suspend()
				return 1
			}
			if resume != nil && (wparam == winservice.PowerResumeAutomatic || wparam == winservice.PowerResumeSuspend) {
				resume()
				return 1
			}
		case wmDestroy:
			postQuitMessage.Call(0)
			return 0
		}
		result, _, _ := defWindowProc.Call(hwnd, uintptr(msg), wparam, lparam)
		return result
	})
	type setup struct {
		hwnd uintptr
		err  error
	}
	ready := make(chan setup, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		className := sessionWindowClassName()
		instance, _, err := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW").Call(0)
		if instance == 0 {
			ready <- setup{err: fmt.Errorf("get session window module: %w", err)}
			return
		}
		type windowClass struct {
			style                uint32
			proc                 uintptr
			classExtra, wndExtra int32
			instance, icon       uintptr
			cursor, background   uintptr
			menuName, className  *uint16
		}
		class := windowClass{proc: callback, instance: instance, className: className}
		if atom, _, err := user.NewProc("RegisterClassW").Call(uintptr(unsafe.Pointer(&class))); atom == 0 {
			ready <- setup{err: fmt.Errorf("register session window class: %w", err)}
			return
		}
		defer user.NewProc("UnregisterClassW").Call(uintptr(unsafe.Pointer(className)), instance)
		hwnd, _, err := user.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(className)), 0, 0x80000000, 0, 0, 0, 0, 0, 0, instance, 0)
		if hwnd == 0 {
			ready <- setup{err: fmt.Errorf("create session window: %w", err)}
			return
		}
		ready <- setup{hwnd: hwnd}
		getMessage := user.NewProc("GetMessageW")
		dispatch := user.NewProc("DispatchMessageW")
		var msg struct {
			window         uintptr
			message        uint32
			wparam, lparam uintptr
			time           uint32
			x, y           int32
			private        uint32
		}
		for {
			result, _, _ := getMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
			if int32(result) <= 0 {
				return
			}
			dispatch.Call(uintptr(unsafe.Pointer(&msg)))
		}
	}()
	window := <-ready
	if window.err != nil {
		return nil, window.err
	}
	return func() { user.NewProc("PostMessageW").Call(window.hwnd, wmClose, 0, 0) }, nil
}
