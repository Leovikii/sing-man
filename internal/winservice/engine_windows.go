package winservice

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/Leovikii/sing-man/internal/configuration"
	"github.com/Leovikii/sing-man/internal/dashboard"
	"golang.org/x/sys/windows"
)

type engine struct {
	root   string
	run    string
	work   string
	user   *windows.SID
	notify func(string)

	mu             sync.Mutex
	core           *process
	stopping       bool
	diag           *coreDiagnostics
	mode           string
	version        string
	lastError      string
	proxy          *ProxyBackup
	pause          PauseState
	pauseToken     string
	pauseBegan     int64
	autoPause      bool
	awaitingPolicy bool
}

type coreDiagnostics struct {
	mu       sync.Mutex
	starting atomic.Bool
	last     string
	panel    map[string]dashboard.DownloadState
	revision uint64
}

func newCoreDiagnostics(endpoints []dashboard.Endpoint) *coreDiagnostics {
	d := &coreDiagnostics{}
	d.starting.Store(true)
	for _, endpoint := range endpoints {
		if key := dashboard.DownloadKey(endpoint); key != "" {
			if d.panel == nil {
				d.panel = make(map[string]dashboard.DownloadState)
			}
			d.panel[key] = dashboard.DownloadPending
		}
	}
	return d
}

var startupLevel = regexp.MustCompile(`(?:^|\s)(?:ERROR|FATAL|PANIC)(?:\[|:|\s)`)

func (d *coreDiagnostics) record(line string) bool {
	key, state := dashboard.DownloadEvent(line)
	if key == "" && !d.starting.Load() {
		return false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.starting.Load() {
		if public := configuration.PublicLog(line); startupLevel.MatchString(public) {
			d.last = diagnosticTail(public)
		}
	}
	if previous, ok := d.panel[key]; ok && previous != state {
		d.panel[key] = state
		d.revision++
		return true
	}
	return false
}

func diagnosticTail(line string) string {
	if len(line) <= 750 {
		return line
	}
	start := len(line) - 750
	for start < len(line) && !utf8.RuneStart(line[start]) {
		start++
	}
	return strings.Clone(line[start:])
}

func (d *coreDiagnostics) startupError(fallback string) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.last == "" {
		return fallback
	}
	return StartupFailurePrefix + d.last
}

func (d *coreDiagnostics) finishStartup() {
	d.mu.Lock()
	d.starting.Store(false)
	d.last = ""
	d.mu.Unlock()
}

func (d *coreDiagnostics) dashboard() (map[string]dashboard.DownloadState, uint64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return maps.Clone(d.panel), d.revision
}

func (e *engine) executable() string { return filepath.Join(e.root, "core", "sing-box.exe") }

func (e *engine) refreshVersion() {
	version, _ := installedVersion(e.root)
	e.mu.Lock()
	e.version = version
	e.mu.Unlock()
}

func (e *engine) snapshot() Snapshot {
	e.mu.Lock()
	defer e.mu.Unlock()
	result := Snapshot{Version: e.version, LastError: e.lastError}
	if e.diag != nil && e.diag.starting.Load() {
		result.LastError = e.diag.startupError(result.LastError)
	}
	// Keep the instance identifier available after an exit during handoff.
	if strings.HasPrefix(result.LastError, StartupFailurePrefix) {
		result.PauseToken = e.pauseToken
	}
	if e.core != nil {
		select {
		case <-e.core.done:
		default:
			result.PID = e.core.pid
			result.Created = e.core.created
			result.Mode = e.mode
			result.PauseToken = e.pauseToken
			if e.diag != nil {
				result.Dashboard, result.DashboardRevision = e.diag.dashboard()
			}
		}
	}
	return result
}

func (e *engine) isRunning() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.core != nil
}

func (e *engine) check(ctx context.Context, exe string, raw []byte) (string, error) {
	config, err := serviceConfig(raw)
	if err != nil {
		return "", err
	}
	if err := checkNoReparse(filepath.Dir(exe)); err != nil {
		return "", err
	}
	if err := checkNoReparse(e.work); err != nil {
		return "", err
	}
	file, err := os.CreateTemp(e.run, "config-*.json")
	if err != nil {
		return "", err
	}
	path := file.Name()
	_, writeErr := file.Write(config)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		os.Remove(path)
		return "", err
	}
	check, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	var logMu sync.Mutex
	var lastLine string
	err = runProcess(check, exe, e.work, []string{"check", "-c", path, "-D", e.work}, func(line string) {
		logMu.Lock()
		lastLine = line
		logMu.Unlock()
	})
	if err != nil {
		os.Remove(path)
		logMu.Lock()
		last := lastLine
		logMu.Unlock()
		return "", fmt.Errorf("sing-box rejected the configuration: %w %s", err, diagnosticTail(configuration.PublicLog(last)))
	}
	return path, nil
}

func (e *engine) start(ctx context.Context, checked, mode string) error {
	keep := false
	defer func() {
		if !keep {
			os.Remove(checked)
		}
	}()
	if err := ctx.Err(); err != nil {
		return err
	}
	if e.isRunning() {
		return errors.New("sing-box is already running")
	}
	pauseBegan := UptimeMillis()
	var pauseToken string
	var pause PauseState
	if e.user != nil {
		var err error
		pauseToken, pause, err = newPauseState("Global")
		if err != nil {
			return fmt.Errorf("create kernel pause state: %w", err)
		}
	}
	defer func() {
		if !keep {
			pause.Close()
		}
	}()
	config, err := os.ReadFile(checked)
	if err != nil {
		return err
	}
	endpoints, _ := dashboard.DesktopEndpoints(config)
	diag := newCoreDiagnostics(endpoints)
	p, err := startProcess(e.executable(), e.work, []string{"run", "-c", checked, "-D", e.work}, true, func(line []byte) {
		if (diag.starting.Load() || bytes.Contains(line, []byte("service/api[")) || bytes.Contains(line, []byte("clash-api: "))) &&
			diag.record(string(line)) {
			e.mu.Lock()
			current := e.diag == diag
			e.mu.Unlock()
			if current {
				e.notify("dashboard")
			}
		}
	})
	if err != nil {
		return err
	}
	if err := started(ctx, p, diag); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return errors.Join(err, p.stopAndWait())
	}
	select {
	case <-p.done:
		return errors.New(diag.startupError("sing-box quit during startup"))
	default:
	}
	keep = true
	e.mu.Lock()
	e.pause.Close()
	e.pause, e.pauseToken, e.pauseBegan, e.autoPause = pause, pauseToken, pauseBegan, false
	e.awaitingPolicy = true
	e.core, e.diag = p, diag
	e.mode = mode
	e.lastError = ""
	e.mu.Unlock()
	go func() {
		<-p.done
		os.Remove(checked)
		e.mu.Lock()
		current := e.core == p
		unexpected := current && !e.stopping
		if current {
			e.core, e.diag = nil, nil
		}
		if unexpected {
			e.lastError = diag.startupError("sing-box stopped unexpectedly")
			if err := e.restoreProxyLocked(); err != nil {
				log.Printf("restore proxy after sing-box exit: %v", err)
			}
		}
		e.mu.Unlock()
		if unexpected {
			e.notify("coreExited")
		}
	}()
	return nil
}

func (e *engine) rememberError(err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.lastError = err.Error()
}

func (e *engine) restoreProxy() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.restoreProxyLocked()
}

func (e *engine) restoreProxyLocked() error {
	if e.proxy == nil {
		return nil
	}
	if err := restorePeerProxy(e.user, *e.proxy); err != nil {
		return err
	}
	e.proxy = nil
	return nil
}

func (e *engine) stop() error {
	e.mu.Lock()
	p := e.core
	e.stopping = p != nil
	e.mu.Unlock()
	if p == nil {
		return nil
	}
	err := p.stopAndWait()
	e.mu.Lock()
	defer e.mu.Unlock()
	e.stopping = false
	select {
	case <-p.done:
		e.core, e.diag = nil, nil
	default:
	}
	return err
}
