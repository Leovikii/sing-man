package winservice

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type process struct {
	pid      uint32
	created  int64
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

func startProcess(exe, workingDir string, args []string, privateConsole bool, log func([]byte)) (*process, error) {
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
	if err := windows.SetHandleInformation(read, windows.HANDLE_FLAG_INHERIT, 0); err != nil {
		return nil, err
	}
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
	p.created, _ = creationTime(info.Process)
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
				log(line)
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

func creationTime(handle windows.Handle) (int64, error) {
	var created, exited, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(handle, &created, &exited, &kernel, &user); err != nil {
		return 0, err
	}
	return created.Nanoseconds(), nil
}

func OwnsListenerInstance(pid uint32, created int64, address string) bool {
	if pid == 0 || created == 0 {
		return false
	}
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, pid)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(handle)
	start, err := creationTime(handle)
	if err != nil || start != created || !OwnsListener(int(pid), address) {
		return false
	}
	state, err := windows.WaitForSingleObject(handle, 0)
	return err == nil && state == uint32(windows.WAIT_TIMEOUT)
}

func runProcess(ctx context.Context, exe, workingDir string, args []string, log func(string)) error {
	p, err := startProcess(exe, workingDir, args, false, func(line []byte) { log(string(line)) })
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
	if p.console && p.tryGracefulStop() {
		return nil
	}
	p.terminate()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return p.wait(ctx)
}

func (p *process) tryGracefulStop() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if p.requestConsoleStop(ctx) {
		select {
		case <-p.done:
			return true
		case <-ctx.Done():
		}
	}
	return false
}

func (p *process) requestConsoleStop(ctx context.Context) bool {
	executable, err := os.Executable()
	if err != nil {
		return false
	}
	p.handleMu.Lock()
	if p.handle == 0 {
		p.handleMu.Unlock()
		return false
	}
	var target windows.Handle
	self := windows.CurrentProcess()
	err = windows.DuplicateHandle(self, p.handle, self, &target, windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, true, 0)
	p.handleMu.Unlock()
	if err != nil {
		return false
	}
	defer windows.CloseHandle(target)
	command := exec.CommandContext(ctx, executable, "--interrupt-core", strconv.FormatUint(uint64(target), 10))
	command.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags:              windows.CREATE_NO_WINDOW,
		AdditionalInheritedHandles: []syscall.Handle{syscall.Handle(target)},
	}
	output, err := command.CombinedOutput()
	if err != nil {
		log.Printf("graceful sing-box stop: %v %s", err, strings.TrimSpace(string(output)))
	}
	return err == nil
}

var ignorePrivateConsoleEvent = windows.NewCallback(func(uintptr) uintptr { return 1 })

// InterruptPrivateConsole is executed by the short-lived, detached helper.
func InterruptPrivateConsole(argument string) error {
	value, err := strconv.ParseUint(argument, 10, strconv.IntSize)
	if err != nil {
		return err
	}
	target := windows.Handle(value)
	pid, err := windows.GetProcessId(target)
	if err != nil {
		return fmt.Errorf("resolve console target: %w", err)
	}
	state, err := windows.WaitForSingleObject(target, 0)
	if err != nil || state != uint32(windows.WAIT_TIMEOUT) {
		return errors.New("console target has exited or is unavailable")
	}
	// CREATE_NO_WINDOW can still give a console-subsystem image a console
	// handle. Detach the helper before joining the target's private console.
	kernel.NewProc("FreeConsole").Call()
	if ok, _, err := kernel.NewProc("AttachConsole").Call(uintptr(pid)); ok == 0 {
		return fmt.Errorf("attach private console: %w", err)
	}
	var pids [2]uint32
	count, _, _ := kernel.NewProc("GetConsoleProcessList").Call(uintptr(unsafe.Pointer(&pids[0])), uintptr(len(pids)))
	self := uint32(os.Getpid())
	if count != 2 || !((pids[0] == pid && pids[1] == self) || (pids[1] == pid && pids[0] == self)) {
		return fmt.Errorf("expected a private console, found %d processes", count)
	}
	handler := kernel.NewProc("SetConsoleCtrlHandler")
	if ok, _, err := handler.Call(ignorePrivateConsoleEvent, 1); ok == 0 {
		return fmt.Errorf("protect console helper: %w", err)
	}
	if ok, _, err := kernel.NewProc("GenerateConsoleCtrlEvent").Call(0, 0); ok == 0 {
		return fmt.Errorf("signal private console: %w", err)
	}
	return nil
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
