package main

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const desktopTimeout = 30 * time.Second

var errNoDesktop = errors.New("no interactive desktop shell")

func openDesktopShell(access uint32) (windows.Handle, error) {
	user32 := windows.NewLazySystemDLL("user32.dll")
	shell, _, _ := user32.NewProc("GetShellWindow").Call()
	if shell == 0 {
		return 0, errNoDesktop
	}
	var pid uint32
	user32.NewProc("GetWindowThreadProcessId").Call(shell, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 {
		return 0, errNoDesktop
	}
	return windows.OpenProcess(access|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
}

func desktopToken() (windows.Token, error) {
	process, err := openDesktopShell(0)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(process)
	return openMediumToken(process, windows.TOKEN_QUERY|windows.TOKEN_DUPLICATE)
}

func openMediumToken(process windows.Handle, access uint32) (windows.Token, error) {
	var shellToken windows.Token
	if err := windows.OpenProcessToken(process, access, &shellToken); err != nil {
		return 0, err
	}
	if err := checkMediumToken(shellToken); err != nil {
		shellToken.Close()
		return 0, err
	}
	return shellToken, nil
}

func checkMediumToken(shellToken windows.Token) error {
	integrity, err := tokenIntegrity(shellToken)
	if err != nil {
		return err
	}
	if !mediumDesktop(integrity, shellToken.IsElevated()) {
		return errors.New("desktop shell does not have medium integrity")
	}
	return nil
}

const mediumRID, highRID, systemRID = 0x2000, 0x3000, 0x4000

func tokenIntegrity(token windows.Token) (uint32, error) {
	var needed uint32
	_ = windows.GetTokenInformation(token, windows.TokenIntegrityLevel, nil, 0, &needed)
	if needed < uint32(unsafe.Sizeof(windows.Tokenmandatorylabel{})) || needed > 4096 {
		return 0, errors.New("could not determine desktop integrity level")
	}
	buffer := make([]byte, needed)
	if err := windows.GetTokenInformation(token, windows.TokenIntegrityLevel, &buffer[0], needed, &needed); err != nil {
		return 0, err
	}
	label := (*windows.Tokenmandatorylabel)(unsafe.Pointer(&buffer[0]))
	count := label.Label.Sid.SubAuthorityCount()
	if count == 0 {
		return 0, errors.New("could not determine desktop integrity level")
	}
	return label.Label.Sid.SubAuthority(uint32(count - 1)), nil
}

func mediumDesktop(integrity uint32, elevated bool) bool {
	return !elevated && integrity >= mediumRID && integrity < highRID
}

func sameElevatedDesktop(shell windows.Token, integrity uint32) bool {
	if !highDesktop(integrity, shell.IsElevated()) {
		return false
	}
	current := windows.GetCurrentProcessToken()
	level, err := tokenIntegrity(current)
	if err != nil || !highDesktop(level, current.IsElevated()) {
		return false
	}
	shellUser, shellErr := shell.GetTokenUser()
	currentUser, currentErr := current.GetTokenUser()
	return shellErr == nil && currentErr == nil && shellUser.User.Sid.Equals(currentUser.User.Sid)
}

func highDesktop(integrity uint32, elevated bool) bool {
	return elevated && integrity >= highRID && integrity < systemRID
}

func desktopCommand(argument string) (uint32, error) {
	base, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFilesX64, 0)
	if err != nil {
		return 1, err
	}
	exe := filepath.Join(base, "Sing Man", "sing-man.exe")
	wait := argument == "--request-quit" || argument == "--prepare-uninstall"
	shell, err := openDesktopShell(windows.PROCESS_CREATE_PROCESS)
	if errors.Is(err, errNoDesktop) && wait {
		return runDesktopMaintenance(exe, argument)
	}
	if err != nil {
		return 1, err
	}
	defer windows.CloseHandle(shell)
	var token windows.Token
	if err := windows.OpenProcessToken(shell, windows.TOKEN_QUERY|windows.TOKEN_DUPLICATE, &token); err != nil {
		return 1, err
	}
	defer token.Close()
	integrity, err := tokenIntegrity(token)
	if err != nil {
		return 1, err
	}
	if !mediumDesktop(integrity, token.IsElevated()) {
		if sameElevatedDesktop(token, integrity) {
			if wait {
				return runDesktopMaintenance(exe, argument)
			}
			var args []string
			if argument != "" {
				args = append(args, argument)
			}
			command := exec.Command(exe, args...)
			command.Dir = filepath.Dir(exe)
			if err := command.Start(); err != nil {
				return 1, err
			}
			return 0, command.Process.Release()
		}
		return 1, errors.New("desktop shell does not have an eligible launch token")
	}
	var env *uint16
	if err := windows.CreateEnvironmentBlock(&env, token, false); err != nil {
		return 1, err
	}
	defer windows.DestroyEnvironmentBlock(env)
	args := []string{exe}
	if argument != "" {
		args = append(args, argument)
	}
	image, _ := windows.UTF16PtrFromString(exe)
	command, _ := windows.UTF16PtrFromString(windows.ComposeCommandLine(args))
	cwd, _ := windows.UTF16PtrFromString(filepath.Dir(exe))
	attributes, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return 1, err
	}
	defer attributes.Delete()
	if err := attributes.Update(windows.PROC_THREAD_ATTRIBUTE_PARENT_PROCESS, unsafe.Pointer(&shell), unsafe.Sizeof(shell)); err != nil {
		return 1, err
	}
	startup := windows.StartupInfoEx{ProcThreadAttributeList: attributes.List()}
	startup.Cb = uint32(unsafe.Sizeof(startup))
	var process windows.ProcessInformation
	// The child inherits the desktop shell's token. Verify it before running any GUI code.
	if err := windows.CreateProcess(image, command, nil, nil, false,
		windows.CREATE_UNICODE_ENVIRONMENT|windows.EXTENDED_STARTUPINFO_PRESENT|windows.CREATE_SUSPENDED,
		env, cwd, &startup.StartupInfo, &process); err != nil {
		return 1, fmt.Errorf("launch Sing Man as desktop user: %w", err)
	}
	defer windows.CloseHandle(process.Thread)
	defer windows.CloseHandle(process.Process)
	if err := verifyDesktopChild(process.Process, token); err != nil {
		windows.TerminateProcess(process.Process, 1)
		return 1, err
	}
	if _, err := windows.ResumeThread(process.Thread); err != nil {
		windows.TerminateProcess(process.Process, 1)
		return 1, err
	}
	if wait {
		if err := waitDesktopMaintenance(process.Process, desktopTimeout); err != nil {
			return 1, err
		}
		var exit uint32
		err = windows.GetExitCodeProcess(process.Process, &exit)
		return exit, err
	}
	return 0, nil
}

func waitDesktopMaintenance(process windows.Handle, timeout time.Duration) error {
	result, err := windows.WaitForSingleObject(process, uint32(timeout/time.Millisecond))
	if err != nil {
		return err
	}
	if result == windows.WAIT_OBJECT_0 {
		return nil
	}
	return errors.Join(context.DeadlineExceeded, windows.TerminateProcess(process, 1))
}

func runDesktopMaintenance(exe, argument string) (uint32, error) {
	ctx, cancel := context.WithTimeout(context.Background(), desktopTimeout)
	defer cancel()
	err := exec.CommandContext(ctx, exe, argument).Run()
	if ctx.Err() != nil {
		return 1, ctx.Err()
	}
	var exit *exec.ExitError
	switch {
	case err == nil:
		return 0, nil
	case errors.As(err, &exit):
		return uint32(exit.ExitCode()), nil
	default:
		return 1, err
	}
}

func verifyDesktopChild(process windows.Handle, desktop windows.Token) error {
	child, err := openMediumToken(process, windows.TOKEN_QUERY)
	if err != nil {
		return err
	}
	defer child.Close()
	expected, err := desktop.GetTokenUser()
	if err != nil {
		return err
	}
	actual, err := child.GetTokenUser()
	if err != nil {
		return err
	}
	if !expected.User.Sid.Equals(actual.User.Sid) {
		return errors.New("Sing Man must run as the interactive desktop user")
	}
	return nil
}
