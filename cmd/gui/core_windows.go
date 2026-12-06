package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Leovikii/sing-man/internal/configuration"
	"github.com/Leovikii/sing-man/internal/dashboard"
	"github.com/Leovikii/sing-man/internal/winservice"
	"golang.org/x/sys/windows"
)

var validRequestID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

type coreProcess struct {
	id        string
	pid       int
	exited    chan struct{}
	logs      []string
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

func (c coreCandidate) mode() string {
	switch {
	case c.elevate && c.proxy != "":
		return "mixed"
	case c.elevate:
		return "tun"
	case c.proxy != "":
		return "proxy"
	default:
		return ""
	}
}

func (b *Backend) coreConfig(profile Profile, overrides bool) (coreCandidate, error) {
	initial, err := prepareProfile(profile, overrides)
	if err != nil {
		return coreCandidate{}, err
	}
	data, elevate, proxy, err := configuration.WindowsCoreConfig(initial)
	return coreCandidate{data: data, elevate: elevate, proxy: proxy}, err
}

func (b *Backend) serviceConnection(ctx context.Context) (*winservice.Client, error) {
	b.mu.Lock()
	current := b.service
	b.mu.Unlock()
	if current != nil {
		select {
		case <-current.Done():
		default:
			return current, nil
		}
	}
	client, err := winservice.Connect(ctx)
	if err != nil {
		b.mu.Lock()
		b.serviceUnavailable = true
		b.mu.Unlock()
		return nil, err
	}
	b.mu.Lock()
	b.service = client
	b.serviceUnavailable = false
	b.mu.Unlock()
	go b.watchService(client)
	return client, nil
}

func (b *Backend) coreAction(ctx context.Context, action string) error {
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
	candidate, err := b.coreConfig(profile, state.Overrides)
	if err != nil {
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
	if err := b.coreAction(start, "start"); err != nil {
		b.mu.Lock()
		if b.status == "" {
			b.status = "error"
		}
		b.mu.Unlock()
	}
	b.notify()
}

func (b *Backend) applyState(ctx context.Context, previous, next State, running bool) error {
	before, _ := previous.active()
	profile, configured := next.active()
	changed := previous.Overrides != next.Overrides || !reflect.DeepEqual(before, profile)
	var candidate coreCandidate
	if configured && changed {
		var err error
		candidate, err = b.coreConfig(profile, next.Overrides)
		if err != nil {
			return err
		}
		if b.coreVersion != "" && !running {
			client, err := b.serviceConnection(ctx)
			if err != nil {
				return err
			}
			if _, err := client.Call(ctx, winservice.Request{Operation: winservice.Check, Config: candidate.data}); err != nil {
				return errors.New(publicLog(err.Error()))
			}
		}
	}
	if running && changed {
		if configured {
			if err := b.startCore(ctx, candidate); err != nil {
				return err
			}
		} else if err := b.stopCore(); err != nil {
			return err
		}
	}
	if err := b.save("settings.json", next); err != nil {
		if running && changed {
			return errors.Join(err, b.restoreCore(before, previous.Overrides))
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
	candidate, err := b.coreConfig(profile, overrides)
	if err != nil {
		return err
	}
	return b.startCore(ctx, candidate)
}

func (b *Backend) startCore(ctx context.Context, candidate coreCandidate) error {
	b.mu.Lock()
	old := b.core
	b.mu.Unlock()
	operation := winservice.Start
	if old != nil {
		operation = winservice.Restart
	}
	for _, address := range coreTCPListeners(candidate.data) {
		for _, owner := range winservice.ListenerOwners(address, true) {
			if old == nil || int(owner) != old.pid {
				return fmt.Errorf("sing-box cannot listen on %s: port is in use by %s", address, listenerProcess(owner))
			}
		}
	}
	client, err := b.serviceConnection(ctx)
	if err != nil {
		return err
	}
	result, err := client.Call(ctx, winservice.Request{Operation: operation, Config: candidate.data, Mode: candidate.mode()})
	if err != nil {
		if result.Status.PID == 0 && old != nil {
			b.setCore(nil)
			restore, cancel := context.WithTimeout(b.context, 40*time.Second)
			defer cancel()
			err = errors.Join(err, b.rollbackCandidate(restore, old.candidate))
		}
		return errors.New(publicLog(err.Error()))
	}
	err = b.adoptCore(ctx, client, result.Status, candidate)
	if err != nil && old != nil {
		restore, cancel := context.WithTimeout(b.context, 40*time.Second)
		defer cancel()
		return errors.Join(err, b.rollbackCandidate(restore, old.candidate))
	}
	return err
}

func (b *Backend) rollbackCandidate(ctx context.Context, candidate coreCandidate) error {
	if err := b.restoreCandidate(ctx, candidate); err != nil {
		return errors.Join(err, b.restoreProxyOrReport())
	}
	return nil
}

func (b *Backend) restoreCandidate(ctx context.Context, candidate coreCandidate) error {
	client, err := b.serviceConnection(ctx)
	if err != nil {
		return err
	}
	result, err := client.Call(ctx, winservice.Request{Operation: winservice.Start, Config: candidate.data, Mode: candidate.mode()})
	if err != nil {
		return err
	}
	return b.adoptCore(ctx, client, result.Status, candidate)
}

func (b *Backend) adoptCore(ctx context.Context, client *winservice.Client, status winservice.Snapshot, candidate coreCandidate) error {
	if status.PID == 0 {
		return errors.New("Sing Man service did not retain the kernel process")
	}
	process := &coreProcess{id: newID(), pid: int(status.PID), exited: make(chan struct{}), mode: status.Mode, candidate: candidate}
	b.setCore(process)
	if err := b.restoreProxyOrReport(); err != nil {
		return errors.Join(err, b.stopCore())
	}
	if candidate.proxy != "" {
		if err := b.enableProxy(ctx, client, process, candidate.proxy); err != nil {
			return errors.Join(err, b.stopCore())
		}
	} else if _, err := client.Call(ctx, winservice.Request{Operation: winservice.SyncProxyBackup}); err != nil {
		return errors.Join(err, b.stopCore())
	}
	go b.watchDashboard(process, candidate.data)
	return nil
}

func (b *Backend) setCore(process *coreProcess) {
	b.mu.Lock()
	if b.core != nil {
		close(b.core.exited)
	}
	b.core, b.status = process, ""
	b.dashboard, b.endpoint = nil, dashboard.Endpoint{}
	b.mu.Unlock()
	b.panelProxy.Get("", dashboard.Endpoint{})
}

func (b *Backend) stopCore() error {
	b.mu.Lock()
	client, running := b.service, b.core != nil
	b.mu.Unlock()
	err := b.restoreProxy()
	var stopErr error
	if client != nil && running {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		var result winservice.Response
		result, stopErr = client.Call(ctx, winservice.Request{Operation: winservice.Stop})
		if result.Status.PID != 0 {
			b.reportProxyRecoveryFailure(err)
			return errors.Join(err, stopErr)
		}
		if err == nil && stopErr == nil {
			_, stopErr = client.Call(ctx, winservice.Request{Operation: winservice.SyncProxyBackup})
		}
	}
	b.setCore(nil)
	b.reportProxyRecoveryFailure(err)
	return errors.Join(err, stopErr)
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

func (b *Backend) shutdown() {
	b.cancel()
	b.action.Lock()
	defer b.action.Unlock()
	_ = b.stopCore()
	b.mu.Lock()
	client := b.service
	b.mu.Unlock()
	if client != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		_, _ = client.Call(ctx, winservice.Request{Operation: winservice.Shutdown})
		client.Close()
	}
	if b.panel != nil {
		b.panel.Close()
	}
}
