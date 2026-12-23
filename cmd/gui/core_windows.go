package main

import (
	"bytes"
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

type coreProcess struct {
	id                string
	pid               int
	created           int64
	exited            chan struct{}
	dashboardDownload map[string]dashboard.DownloadState
	dashboardRevision uint64
	mode              string
	candidate         coreCandidate
	pause             winservice.PauseState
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
	if err := profile.PreparePlatform(true); err != nil {
		return nil, err
	}
	raw := profile.Raw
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
	candidate, _, _, err := configuration.PrepareDashboard(raw)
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

func (b *Backend) coreAction(ctx context.Context, action string) (result error) {
	b.mu.Lock()
	state, current := b.state, b.core
	recoveryFailed := b.status == "recoveryFailed"
	b.mu.Unlock()
	if current != nil && action == "start" && !recoveryFailed {
		return nil
	}
	defer func() {
		if result != nil {
			b.mu.Lock()
			if action != "stop" && state.Active != "" && b.coreVersion != "" && b.core == nil && b.status != "recoveryFailed" {
				b.status = "error"
			}
			b.mu.Unlock()
			message := "Sing Man could not " + action + " sing-box."
			if strings.HasPrefix(result.Error(), winservice.StartupFailurePrefix) {
				message = configuration.PublicLog(result.Error())
			}
			b.recordAppLog("ERROR", message)
			return
		}
		switch action {
		case "stop":
			b.recordAppLog("INFO", "Sing Man stopped sing-box.")
		case "restart":
			b.recordAppLog("INFO", "Sing Man restarted sing-box.")
		default:
			b.recordAppLog("INFO", "Sing Man started sing-box.")
		}
	}()
	if action == "stop" {
		return b.stopCore()
	}
	if err := b.checkIndex(); err != nil {
		return err
	}
	if recoveryFailed {
		return errors.New("restore the system proxy before starting sing-box")
	}
	profile, ok := state.active()
	if !ok {
		return errors.New("no active configuration")
	}
	raw, err := configuration.ReadProfile(b.dir, profile.ID)
	if err != nil {
		return err
	}
	if !bytes.Equal(raw, profile.Raw) || profile.Source == "nodes" && profile.Template != "windows" {
		if err := b.configure(ctx, Command{Kind: "selectProfile", ID: profile.ID}); err != nil {
			return err
		}
		if current != nil {
			return nil
		}
		b.mu.Lock()
		profile, _ = b.state.active()
		b.mu.Unlock()
	}
	candidate, err := b.coreConfig(profile, state.Overrides)
	if err != nil {
		return err
	}
	b.mu.Lock()
	b.status = ""
	b.mu.Unlock()
	return b.startCore(ctx, candidate)
}

func idleDisconnect(err error) bool {
	return errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) ||
		errors.Is(err, windows.ERROR_BROKEN_PIPE) || errors.Is(err, windows.ERROR_NO_DATA) || errors.Is(err, windows.ERROR_PIPE_NOT_CONNECTED)
}

// An idle controller can disconnect before accepting a request. Never replay
// a restart or an upload that has already begun.
func (b *Backend) idleCall(ctx context.Context, req winservice.Request, body *os.File, size int64) (*winservice.Client, winservice.Response, error) {
	for attempt := 0; ; attempt++ {
		client, err := b.serviceConnection(ctx)
		if err != nil {
			return nil, winservice.Response{}, err
		}
		var result winservice.Response
		if body == nil {
			result, err = client.Call(ctx, req)
		} else {
			result, err = client.Upload(ctx, req, body, size)
		}
		if err == nil || attempt != 0 || ctx.Err() != nil || result.Error != "" || result.UploadSize != 0 || req.Operation == winservice.Restart || !idleDisconnect(err) {
			return client, result, err
		}
		b.mu.Lock()
		running := b.core != nil
		b.mu.Unlock()
		if running {
			return client, result, err
		}
		if body != nil {
			pos, e := body.Seek(0, io.SeekCurrent)
			if e != nil || pos != 0 {
				return client, result, err
			}
			if _, e = body.Seek(0, io.SeekStart); e != nil {
				return client, result, e
			}
		}
		client.Close()
		select {
		case <-client.Done():
		case <-ctx.Done():
			return client, result, ctx.Err()
		}
	}
}

func (b *Backend) validateConfig(ctx context.Context, raw []byte) error {
	if b.checkConfig != nil {
		return b.checkConfig(ctx, raw)
	}
	if _, _, err := b.idleCall(ctx, winservice.Request{Operation: winservice.Check, Config: raw}, nil, 0); err != nil {
		return errors.New(configuration.PublicLog(err.Error()))
	}
	return nil
}

func (b *Backend) applyState(ctx context.Context, previous, next State, changedID string, running, validateActive bool) error {
	b.mu.Lock()
	before, _ := b.state.active()
	b.mu.Unlock()
	profile, configured := next.active()
	oldRuntime, newRuntime := before, profile
	oldRuntime.Name, oldRuntime.Address, oldRuntime.UpdatedAt, oldRuntime.SubscriptionInfo = profile.Name, profile.Address, profile.UpdatedAt, profile.SubscriptionInfo
	changed := previous.Overrides != next.Overrides || !reflect.DeepEqual(oldRuntime, newRuntime)
	var candidate coreCandidate
	if configured && (changed || validateActive) {
		var err error
		candidate, err = b.coreConfig(profile, next.Overrides)
		if err != nil {
			return err
		}
		if !running || !changed {
			if err := b.validateConfig(ctx, candidate.data); err != nil {
				return err
			}
		}
	}
	if running && changed {
		if err := b.checkIndex(); err != nil {
			return err
		}
		if configured {
			if err := b.startCore(ctx, candidate); err != nil {
				return err
			}
		} else if err := b.stopCore(); err != nil {
			return err
		}
	}
	if err := b.commitDesktop(previous, next, changedID); err != nil {
		if running && changed {
			return errors.Join(err, b.restoreCore(before, previous.Overrides))
		}
		return err
	}
	for i := range next.Profiles {
		p := &next.Profiles[i]
		if p.ID != next.Active && p.Raw != nil {
			releaseArchive(p)
		}
	}
	b.mu.Lock()
	b.state = next
	if !configured {
		b.cancelAutomaticLocked()
		b.pausedAt = 0
	}
	if !configured || !running && b.cancelAutomatic == nil {
		b.status = ""
	}
	b.mu.Unlock()
	if configured && changed {
		b.recordAppLog("INFO", "Sing Man applied the selected configuration.")
	}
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
	request := winservice.Request{Operation: operation, Config: candidate.data, Mode: candidate.mode()}
	client, result, err := b.idleCall(ctx, request, nil, 0)
	if err != nil {
		if old != nil && result.ConfirmsStopped(err) {
			b.setCore(nil)
			restore, cancel := context.WithTimeout(b.context, 40*time.Second)
			defer cancel()
			err = errors.Join(err, b.rollbackCandidate(restore, old.candidate))
		}
		return errors.New(configuration.PublicLog(err.Error()))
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
		if status.LastError != "" {
			return errors.New(status.LastError)
		}
		return errors.New("Sing Man service did not retain the kernel process")
	}
	pause, pauseErr := winservice.OpenPauseState(status.PauseToken)
	process := &coreProcess{
		id: newID(), pid: int(status.PID), created: status.Created, exited: make(chan struct{}), mode: status.Mode, candidate: candidate,
		dashboardDownload: status.Dashboard, dashboardRevision: status.DashboardRevision, pause: pause,
	}
	b.setCore(process)
	if pauseErr != nil {
		return errors.Join(pauseErr, b.stopCore())
	}
	if err := b.restoreProxyOrReport(); err != nil {
		return errors.Join(err, b.stopCore())
	}
	if candidate.proxy != "" {
		if err := b.enableProxy(ctx, client, process, status.PauseToken); err != nil {
			return errors.Join(err, b.stopCore())
		}
	} else if _, err := client.Call(ctx, winservice.Request{Operation: winservice.SyncProxyBackup}); err != nil {
		return errors.Join(err, b.stopCore())
	}
	b.mu.Lock()
	autoConnect := b.state.AutoConnect
	b.mu.Unlock()
	if err := b.setAutoPause(ctx, client.Call, autoConnect, true); err != nil {
		return errors.Join(err, b.stopCore())
	}
	go b.watchDashboard(process, candidate.data)
	return nil
}

func proxyStartupError(ctx context.Context, observe func(context.Context, winservice.Request) (winservice.Response, error), token string, fallback error) error {
	if ctx.Err() != nil || token == "" {
		return fallback
	}
	probe, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	result, err := observe(probe, winservice.Request{Operation: winservice.Status})
	if err == nil && result.Status.PauseToken == token && strings.HasPrefix(result.Status.LastError, winservice.StartupFailurePrefix) {
		return errors.New(result.Status.LastError)
	}
	return fallback
}

func (b *Backend) setCore(process *coreProcess) {
	b.mu.Lock()
	changed := (b.core == nil) != (process == nil) || b.core != nil && process != nil && b.core.mode != process.mode
	if b.core != nil {
		close(b.core.exited)
		b.core.pause.Close()
	}
	b.core, b.status = process, ""
	b.dashboard, b.endpoint = nil, dashboard.Endpoint{}
	b.mu.Unlock()
	if changed && b.refreshTray != nil {
		b.refreshTray()
	}
	b.panelProxy.Get("", dashboard.Endpoint{})
}

func (b *Backend) stopCore() error {
	b.mu.Lock()
	client, running := b.service, b.core != nil
	b.mu.Unlock()
	var stopErr error
	var ctx context.Context
	if client != nil && running {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		var result winservice.Response
		result, stopErr = client.Call(ctx, winservice.Request{Operation: winservice.Stop})
		if !result.ConfirmsStopped(stopErr) {
			return stopErr
		}
	}
	b.setCore(nil)
	err := b.restoreProxyOrReport()
	if ctx != nil && err == nil {
		_, syncErr := client.Call(ctx, winservice.Request{Operation: winservice.SyncProxyBackup})
		stopErr = errors.Join(stopErr, syncErr)
	}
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
