package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/Leovikii/sing-man/internal/apprelease"
	"github.com/Leovikii/sing-man/internal/configuration"
	"github.com/Leovikii/sing-man/internal/dashboard"
	"golang.org/x/sys/windows"
)

var errElevation = errors.New("administrator authorization is required to start this configuration")
var validRequestID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

type coreProcess struct {
	id        string
	command   *exec.Cmd
	job       windows.Handle
	once      sync.Once
	exited    chan struct{}
	logs      []string
	stopping  bool
	mode      string
	candidate coreCandidate
}

func newID() string {
	var bytes [16]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(bytes[:])
}

func hiddenCommand(ctx context.Context, program string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	return cmd
}

func (b *Backend) executable() string { return filepath.Join(b.dir, "core", "sing-box.exe") }

func versionAt(ctx context.Context, name string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	data, err := hiddenCommand(ctx, name, "version").Output()
	if err != nil {
		return "", err
	}
	line, _, _ := strings.Cut(string(data), "\n")
	value, ok := strings.CutPrefix(strings.TrimSpace(line), "sing-box version ")
	if !ok || !apprelease.ValidVersion(value) {
		return "", errors.New("unexpected sing-box version output")
	}
	return value, nil
}

func (b *Backend) readCoreVersion() (string, error) { return versionAt(b.context, b.executable()) }

func prepareProfile(profile Profile, overrides bool) ([]byte, error) {
	raw := []byte(profile.Raw)
	var err error
	if overrides {
		if profile.AllPorts {
			raw, err = configuration.WithoutPortLimits(raw, true)
			if err != nil {
				return nil, err
			}
		}
		if !slices.Contains([]string{"", "trace", "debug", "info", "warn", "error", "fatal", "panic"}, profile.LogLevel) {
			return nil, errors.New("invalid log level")
		}
		raw, err = configuration.ApplyLogLevel(raw, profile.LogLevel)
		if err != nil {
			return nil, err
		}
		if profile.Inbound {
			raw, err = configuration.DesktopInbounds(raw, profileMode(profile), profile.NoIPv6)
			if err != nil {
				return nil, err
			}
		}
	}
	candidate, _, _, err := configuration.PrepareDesktopDashboard(raw)
	return candidate, err
}

type coreCandidate struct {
	data    []byte
	elevate bool
	proxy   string
}

func (b *Backend) checkCore(ctx context.Context, profile Profile, overrides bool, exe string) (coreCandidate, error) {
	initial, err := prepareProfile(profile, overrides)
	if err != nil {
		return coreCandidate{}, err
	}
	data, elevate, proxy, err := configuration.WindowsCoreConfig(initial)
	if err != nil {
		return coreCandidate{}, err
	}
	path := filepath.Join(b.dir, "check-"+newID()+".json")
	if err := replaceFile(path, data); err != nil {
		return coreCandidate{}, err
	}
	defer os.Remove(path)
	check, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	cmd := hiddenCommand(check, exe, "check", "-c", path, "-D", b.dir)
	cmd.Dir = filepath.Dir(exe)
	output, err := cmd.CombinedOutput()
	if err != nil {
		msg := publicLog(string(output))
		if len(msg) > 750 {
			msg = msg[len(msg)-750:]
		}
		return coreCandidate{}, fmt.Errorf("sing-box rejected the configuration: %s", strings.TrimSpace(msg))
	}
	return coreCandidate{data: data, elevate: elevate, proxy: proxy}, nil
}

func (b *Backend) coreAction(ctx context.Context, action string, interactive bool) error {
	b.mu.Lock()
	state, current := b.state, b.core
	b.status = ""
	b.mu.Unlock()
	if action == "stop" {
		return b.stopCore()
	}
	if current != nil && action == "start" {
		return nil
	}
	profile, ok := state.active()
	if !ok {
		return errors.New("no active configuration")
	}
	candidate, err := b.checkCore(ctx, profile, state.Overrides, b.executable())
	if err != nil {
		return err
	}
	if candidate.elevate && !windows.GetCurrentProcessToken().IsElevated() {
		if !interactive {
			b.mu.Lock()
			b.status = "permissionRequired"
			b.mu.Unlock()
			return errElevation
		}
		if err := b.stopCore(); err != nil {
			return err
		}
		if err := launchElevated(); err != nil {
			if current != nil {
				restore, cancel := context.WithTimeout(b.context, 40*time.Second)
				defer cancel()
				err = errors.Join(err, b.startCore(restore, current.candidate))
			}
			return err
		}
		go b.quit()
		return nil
	}
	if err := b.stopCore(); err != nil {
		return err
	}
	return b.startCore(ctx, candidate)
}

func (b *Backend) startAtLogin() {
	b.mu.Lock()
	_, configured := b.state.active()
	mode := b.state.AutoConnect
	canStart := mode != "off" && configured && b.coreVersion != "" && b.core == nil && b.status != "recoveryFailed"
	ctx, cancel := context.WithCancel(b.context)
	defer cancel()
	if canStart && mode == "smart" {
		b.cancelStartup = cancel
		b.status = "detecting"
	}
	b.mu.Unlock()
	if !canStart {
		return
	}
	if mode == "smart" {
		b.notify()
		decision := smartConnection(ctx)
		b.action.Lock()
		defer b.action.Unlock()
		b.mu.Lock()
		if ctx.Err() != nil {
			b.mu.Unlock()
			return
		}
		b.cancelStartup = nil
		b.status = decision
		b.mu.Unlock()
		if decision != "" {
			b.notify()
			return
		}
	} else {
		if !b.action.TryLock() {
			return
		}
		defer b.action.Unlock()
		b.mu.Lock()
		_, configured = b.state.active()
		canStart = b.state.AutoConnect == "always" && configured && b.coreVersion != "" && b.core == nil && b.status != "recoveryFailed"
		b.mu.Unlock()
		if !canStart {
			return
		}
	}
	start, cancelStart := context.WithTimeout(ctx, 40*time.Second)
	defer cancelStart()
	if err := b.coreAction(start, "start", false); err != nil && !errors.Is(err, errElevation) {
		b.mu.Lock()
		b.status = "error"
		b.mu.Unlock()
	}
	b.notify()
}

func (b *Backend) applyState(ctx context.Context, previous, next State, running bool) error {
	before, _ := previous.active()
	profile, configured := next.active()
	changed := previous.Overrides != next.Overrides || !reflect.DeepEqual(before, profile)
	var candidate coreCandidate
	var err error
	if configured && changed {
		if b.coreVersion != "" {
			candidate, err = b.checkCore(ctx, profile, next.Overrides, b.executable())
		} else {
			_, err = prepareProfile(profile, next.Overrides)
		}
		if err != nil {
			return err
		}
	}
	if running && changed {
		if candidate.elevate && !windows.GetCurrentProcessToken().IsElevated() {
			return fmt.Errorf("stop sing-box before applying this configuration: %w", errElevation)
		}
		if err := b.stopCore(); err != nil {
			return err
		}
		if configured {
			if err := b.startCore(ctx, candidate); err != nil {
				return errors.Join(err, b.restoreCore(before, previous.Overrides))
			}
		}
	}
	if err := b.save("settings.json", next); err != nil {
		if running && changed {
			return errors.Join(err, b.stopCore(), b.restoreCore(before, previous.Overrides))
		}
		return err
	}
	b.mu.Lock()
	b.state = next
	if !running || !configured {
		b.status = ""
	}
	b.mu.Unlock()
	return nil
}

func (b *Backend) restoreCore(profile Profile, overrides bool) error {
	ctx, cancel := context.WithTimeout(b.context, 40*time.Second)
	defer cancel()
	candidate, err := b.checkCore(ctx, profile, overrides, b.executable())
	if err != nil {
		return err
	}
	return b.startCore(ctx, candidate)
}

func newCoreJob() (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, err
	}
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		windows.CloseHandle(job)
		return 0, err
	}
	return job, nil
}

func (b *Backend) startCore(ctx context.Context, candidate coreCandidate) error {
	if candidate.elevate && !windows.GetCurrentProcessToken().IsElevated() {
		return errElevation
	}
	for _, address := range coreTCPListeners(candidate.data) {
		if owners := inspectWindowsListeners(address, true); len(owners) > 0 {
			return fmt.Errorf("sing-box cannot listen on %s: port is in use by %s", address, listenerProcess(owners[0]))
		}
	}
	path := filepath.Join(b.dir, "running.json")
	if err := replaceFile(path, candidate.data); err != nil {
		return err
	}
	job, err := newCoreJob()
	if err != nil {
		return err
	}
	cmd := hiddenCommand(context.Background(), b.executable(), "run", "-c", path, "-D", b.dir)
	cmd.Dir = filepath.Dir(b.executable())
	reader, writer := io.Pipe()
	cmd.Stdout, cmd.Stderr = writer, writer
	mode := ""
	switch {
	case candidate.elevate && candidate.proxy != "":
		mode = "mixed"
	case candidate.elevate:
		mode = "tun"
	case candidate.proxy != "":
		mode = "proxy"
	}
	process := &coreProcess{id: newID(), command: cmd, job: job, exited: make(chan struct{}), mode: mode, candidate: candidate}
	if err := cmd.Start(); err != nil {
		writer.Close()
		reader.Close()
		windows.CloseHandle(job)
		return err
	}
	logsDone := make(chan struct{})
	go func() {
		defer close(logsDone)
		b.collectLogs(process, reader)
	}()
	handle, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err == nil {
		err = windows.AssignProcessToJobObject(job, handle)
		windows.CloseHandle(handle)
	}
	if err != nil {
		cmd.Process.Kill()
		cmd.Wait()
		writer.Close()
		<-logsDone
		windows.CloseHandle(job)
		return err
	}
	b.mu.Lock()
	b.core, b.status = process, ""
	b.dashboard, b.endpoint = nil, dashboard.Endpoint{}
	b.mu.Unlock()
	go func() {
		cmd.Wait()
		writer.Close()
		process.once.Do(func() { windows.CloseHandle(job) })
		b.mu.Lock()
		unexpected := b.core == process && !process.stopping
		if b.core == process {
			b.core, b.dashboard, b.endpoint = nil, nil, dashboard.Endpoint{}
			if unexpected {
				b.status = "error"
			}
		}
		b.mu.Unlock()
		close(process.exited)
		if unexpected {
			b.action.Lock()
			b.mu.Lock()
			stopped := b.core == nil
			b.mu.Unlock()
			if stopped {
				b.restoreProxy()
			}
			b.action.Unlock()
			b.notify()
		}
	}()
	select {
	case <-process.exited:
		<-logsDone
		if len(process.logs) > 0 {
			return fmt.Errorf("sing-box quit during startup: %s", process.logs[len(process.logs)-1])
		}
		return errors.New("sing-box quit during startup")
	case <-ctx.Done():
		return errors.Join(ctx.Err(), b.stopCore())
	case <-time.After(450 * time.Millisecond):
	}
	if candidate.proxy != "" {
		if err := b.enableProxy(ctx, process, candidate.proxy); err != nil {
			return errors.Join(err, b.stopCore())
		}
	}
	go b.watchDashboard(process, candidate.data)
	return nil
}

func (b *Backend) stopCore() error {
	b.mu.Lock()
	process := b.core
	if process != nil {
		process.stopping = true
	}
	b.status, b.dashboard, b.endpoint = "", nil, dashboard.Endpoint{}
	b.mu.Unlock()
	b.panelProxy.Get("", dashboard.Endpoint{})
	if process != nil {
		process.once.Do(func() { windows.CloseHandle(process.job) })
		select {
		case <-process.exited:
		case <-time.After(5 * time.Second):
			killErr := process.command.Process.Kill()
			if errors.Is(killErr, os.ErrProcessDone) {
				killErr = nil
			}
			return errors.Join(errors.New("sing-box has not exited"), killErr, b.restoreProxy())
		}
	}
	return b.restoreProxy()
}

func coreTCPListeners(data []byte) []string {
	type listener struct {
		Type    string `json:"type"`
		Address string `json:"listen"`
		Port    uint16 `json:"listen_port"`
	}
	var config struct {
		Inbounds     []listener `json:"inbounds"`
		Services     []listener `json:"services"`
		Experimental struct {
			Clash struct {
				Address string `json:"external_controller"`
			} `json:"clash_api"`
		} `json:"experimental"`
	}
	if json.Unmarshal(data, &config) != nil {
		return nil
	}
	var addresses []string
	for _, entry := range append(config.Inbounds, config.Services...) {
		if entry.Port == 0 || !slices.Contains([]string{"mixed", "http", "socks", "api"}, entry.Type) {
			continue
		}
		address := entry.Address
		if address == "" {
			address = "0.0.0.0"
		}
		addresses = append(addresses, net.JoinHostPort(address, strconv.Itoa(int(entry.Port))))
	}
	if address := config.Experimental.Clash.Address; address != "" {
		if strings.HasPrefix(address, ":") {
			address = "0.0.0.0" + address
		}
		addresses = append(addresses, address)
	}
	return addresses
}

func listenerProcess(pid uint32) string {
	label := fmt.Sprintf("PID %d", pid)
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return label
	}
	defer windows.CloseHandle(process)
	path := make([]uint16, 32768)
	size := uint32(len(path))
	if err := windows.QueryFullProcessImageName(process, 0, &path[0], &size); err == nil && size > 0 {
		return fmt.Sprintf("%s (%s)", filepath.Base(windows.UTF16ToString(path[:size])), label)
	}
	return label
}

var urlPattern = regexp.MustCompile(`https?://[^\s"'<>]+`)
var colorPattern = regexp.MustCompile("\x1b\\[[0-9;]*m")

func publicLog(line string) string {
	return urlPattern.ReplaceAllString(colorPattern.ReplaceAllString(line, ""), "[URL]")
}

func (b *Backend) collectLogs(process *coreProcess, reader *io.PipeReader) {
	defer reader.Close()
	lines := bufio.NewReaderSize(reader, 256<<10)
	for {
		data, more, err := lines.ReadLine()
		if err != nil {
			return
		}
		if more {
			for more && err == nil {
				_, more, err = lines.ReadLine()
			}
			continue
		}
		line := publicLog(string(data))
		level := "INFO"
		if strings.Contains(line, "ERROR") || strings.Contains(line, "FATAL") {
			level = "ERROR"
		} else if strings.Contains(line, "WARN") {
			level = "WARN"
		}
		b.mu.Lock()
		if len(b.logs) >= 300 {
			b.logs = b.logs[1:]
		}
		if len(process.logs) >= 150 {
			process.logs = process.logs[1:]
		}
		process.logs = append(process.logs, fmt.Sprintf("sing-box[%d]: %s", process.command.Process.Pid, line))
		b.logSequence++
		b.logs = append(b.logs, map[string]any{"sequence": b.logSequence, "time": time.Now().Format(time.RFC3339), "level": level, "message": map[string]string{"text": line}})
		b.mu.Unlock()
	}
}

func (b *Backend) shutdown() {
	b.cancel()
	b.action.Lock()
	defer b.action.Unlock()
	b.stopCore()
	if b.panel != nil {
		b.panel.Close()
	}
}
