package winservice

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type process struct {
	pid      uint32
	job      windows.Handle
	done     chan struct{}
	stop     sync.Once
	console  bool
	handleMu sync.Mutex
	handle   windows.Handle
	exitCode uint32
	waitErr  error
}

func (p *process) terminate() {
	p.stop.Do(func() { windows.CloseHandle(p.job) })
}

func startProcess(exe, workingDir string, args []string, privateConsole bool, log func(string)) (*process, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, err
	}
	p := &process{job: job, done: make(chan struct{}), console: privateConsole}
	keep := false
	defer func() {
		if !keep {
			p.terminate()
		}
	}()
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		return nil, err
	}
	sa := windows.SecurityAttributes{InheritHandle: 1}
	sa.Length = uint32(unsafe.Sizeof(sa))
	var read, write windows.Handle
	if err := windows.CreatePipe(&read, &write, &sa, 0); err != nil {
		return nil, err
	}
	defer windows.CloseHandle(write)
	reader := os.NewFile(uintptr(read), "sing-box log pipe")
	defer func() {
		if !keep {
			reader.Close()
		}
	}()
	nul, _ := windows.UTF16PtrFromString("NUL")
	stdin, err := windows.CreateFile(nul, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, &sa,
		windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(stdin)
	attributes, err := windows.NewProcThreadAttributeList(2)
	if err != nil {
		return nil, err
	}
	defer attributes.Delete()
	handles := [...]windows.Handle{stdin, write}
	if err := attributes.Update(windows.PROC_THREAD_ATTRIBUTE_HANDLE_LIST, unsafe.Pointer(&handles[0]), unsafe.Sizeof(handles)); err != nil {
		return nil, err
	}
	const procThreadAttributeJobList = 0x2000d
	if err := attributes.Update(procThreadAttributeJobList, unsafe.Pointer(&job), unsafe.Sizeof(job)); err != nil {
		return nil, err
	}
	startup := windows.StartupInfoEx{}
	startup.Cb = uint32(unsafe.Sizeof(startup))
	startup.Flags = windows.STARTF_USESTDHANDLES
	flags := uint32(windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_NO_WINDOW)
	if privateConsole {
		flags = windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_NEW_CONSOLE
		startup.Flags |= windows.STARTF_USESHOWWINDOW
		startup.ShowWindow = windows.SW_HIDE
	}
	startup.StdInput, startup.StdOutput, startup.StdErr = stdin, write, write
	startup.ProcThreadAttributeList = attributes.List()
	image, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return nil, err
	}
	command, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(append([]string{exe}, args...)))
	if err != nil {
		return nil, err
	}
	cwd, err := windows.UTF16PtrFromString(workingDir)
	if err != nil {
		return nil, err
	}
	var info windows.ProcessInformation
	err = windows.CreateProcess(image, command, nil, nil, true, flags,
		nil, cwd, &startup.StartupInfo, &info)
	if err != nil {
		return nil, err
	}
	windows.CloseHandle(info.Thread)
	keep = true
	p.pid = info.ProcessId
	p.handle = info.Process
	go func() {
		drained := make(chan struct{})
		go func() {
			defer close(drained)
			defer reader.Close()
			lines := bufio.NewReaderSize(reader, 16<<10)
			for {
				line, more, err := lines.ReadLine()
				if err != nil {
					return
				}
				log(string(line))
				if !more {
					continue
				}
				for more && err == nil {
					_, more, err = lines.ReadLine()
				}
			}
		}()
		_, p.waitErr = windows.WaitForSingleObject(info.Process, windows.INFINITE)
		if p.waitErr == nil {
			p.waitErr = windows.GetExitCodeProcess(info.Process, &p.exitCode)
		}
		p.handleMu.Lock()
		windows.CloseHandle(info.Process)
		p.handle = 0
		p.handleMu.Unlock()
		p.terminate()
		<-drained
		close(p.done)
	}()
	return p, nil
}

func runProcess(ctx context.Context, exe, workingDir string, args []string, log func(string)) error {
	p, err := startProcess(exe, workingDir, args, false, log)
	if err != nil {
		return err
	}
	if err := p.wait(ctx); err != nil {
		_ = p.stopAndWait()
		return err
	}
	if p.waitErr != nil {
		return p.waitErr
	}
	if p.exitCode != 0 {
		return fmt.Errorf("sing-box exited with status %d", p.exitCode)
	}
	return nil
}

func (p *process) wait(ctx context.Context) error {
	select {
	case <-p.done:
		return nil
	case <-ctx.Done():
		p.terminate()
		return ctx.Err()
	}
}

func (p *process) stopAndWait() error {
	if p.console && p.requestConsoleStop() {
		timer := time.NewTimer(2 * time.Second)
		defer timer.Stop()
		select {
		case <-p.done:
			return nil
		case <-timer.C:
		}
	}
	p.terminate()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return p.wait(ctx)
}

var consoleMu sync.Mutex
var ignorePrivateConsoleEvent = windows.NewCallback(func(uintptr) uintptr { return 1 })

func (p *process) requestConsoleStop() bool {
	consoleMu.Lock()
	defer consoleMu.Unlock()
	// Keep the process handle open while attaching so the PID cannot be reused.
	p.handleMu.Lock()
	defer p.handleMu.Unlock()
	if p.handle == 0 {
		return false
	}
	if ok, _, _ := kernel.NewProc("AttachConsole").Call(uintptr(p.pid)); ok == 0 {
		return false
	}
	defer kernel.NewProc("FreeConsole").Call()
	var pids [2]uint32
	count, _, _ := kernel.NewProc("GetConsoleProcessList").Call(uintptr(unsafe.Pointer(&pids[0])), uintptr(len(pids)))
	self := uint32(os.Getpid())
	if count != 2 || !((pids[0] == p.pid && pids[1] == self) || (pids[1] == p.pid && pids[0] == self)) {
		return false
	}
	handler := kernel.NewProc("SetConsoleCtrlHandler")
	if ok, _, _ := handler.Call(ignorePrivateConsoleEvent, 1); ok == 0 {
		return false
	}
	// FreeConsole resets the handler table. Keep the handler installed until detach.
	ok, _, _ := kernel.NewProc("GenerateConsoleCtrlEvent").Call(0, 0)
	return ok != 0
}

func started(ctx context.Context, p *process, lastLog func() string) error {
	timer := time.NewTimer(450 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-p.done:
		return fmt.Errorf("sing-box quit during startup: %s", strings.TrimSpace(lastLog()))
	case <-ctx.Done():
		return errors.Join(ctx.Err(), p.stopAndWait())
	case <-timer.C:
		return nil
	}
}
