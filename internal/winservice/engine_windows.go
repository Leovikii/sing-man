package winservice

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"golang.org/x/sys/windows"
)

const logCapacity = 256 << 10

type engine struct {
	root   string
	run    string
	work   string
	user   *windows.SID
	notify func(string)

	mu        sync.Mutex
	core      *process
	mode      string
	lastError string
	proxy     *ProxyBackup
	logs      []Log
	logSize   int
	sequence  uint64
}

func (e *engine) executable() string { return filepath.Join(e.root, "core", "sing-box.exe") }

func (e *engine) snapshot() Snapshot {
	version, _ := installedVersion(e.root)
	result := Snapshot{Version: version}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.core != nil {
		select {
		case <-e.core.done:
		default:
			result.PID = e.core.pid
			result.Mode = e.mode
		}
	}
	result.LastError = e.lastError
	return result
}

func (e *engine) isRunning() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.core != nil
}

func (e *engine) appendLog(text string) {
	e.mu.Lock()
	e.sequence++
	e.logs = append(e.logs, Log{Sequence: e.sequence, Text: text})
	e.logSize += len(text) + 32
	for e.logSize > logCapacity {
		e.logSize -= len(e.logs[0].Text) + 32
		e.logs[0] = Log{}
		e.logs = e.logs[1:]
	}
	e.mu.Unlock()
	e.notify("logs")
}

func (e *engine) readLogs(after uint64) []Log {
	e.mu.Lock()
	defer e.mu.Unlock()
	for i, line := range e.logs {
		if line.Sequence > after {
			return append([]Log(nil), e.logs[i:]...)
		}
	}
	return nil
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
		if len(last) > 750 {
			last = last[len(last)-750:]
		}
		return "", fmt.Errorf("sing-box rejected the configuration: %w %s", err, last)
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
	p, err := startProcess(e.executable(), e.work, []string{"run", "-c", checked, "-D", e.work}, true, e.appendLog)
	if err != nil {
		return err
	}
	if err := started(ctx, p, func() string {
		e.mu.Lock()
		defer e.mu.Unlock()
		if len(e.logs) == 0 {
			return ""
		}
		return e.logs[len(e.logs)-1].Text
	}); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return errors.Join(err, p.stopAndWait())
	}
	select {
	case <-p.done:
		return errors.New("sing-box quit during startup")
	default:
	}
	keep = true
	e.mu.Lock()
	e.core = p
	e.mode = mode
	e.lastError = ""
	e.mu.Unlock()
	go func() {
		<-p.done
		os.Remove(checked)
		e.mu.Lock()
		unexpected := e.core == p
		if unexpected {
			e.core = nil
			e.lastError = "sing-box stopped unexpectedly"
			_ = e.restoreProxyLocked()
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
	e.core = nil
	e.mu.Unlock()
	if p == nil {
		return nil
	}
	return p.stopAndWait()
}
