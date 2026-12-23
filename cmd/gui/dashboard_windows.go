package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"github.com/Leovikii/sing-man/internal/dashboard"
	"github.com/Leovikii/sing-man/internal/winservice"
)

func (b *Backend) startDashboardHost() error {
	if err := os.MkdirAll(filepath.Join(b.dir, "runtime"), 0700); err != nil {
		return err
	}
	file := filepath.Join(b.dir, "runtime", "dashboard-port")
	port := "0"
	if data, err := os.ReadFile(file); err == nil {
		port = strings.TrimSpace(string(data))
	}
	listener, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", port))
	if err != nil && port != "0" {
		listener, err = net.Listen("tcp4", "127.0.0.1:0")
	}
	if err != nil {
		return err
	}
	_, selected, _ := net.SplitHostPort(listener.Addr().String())
	if port != selected {
		if err := replaceFile(file, []byte(selected+"\n")); err != nil {
			listener.Close()
			return err
		}
	}
	b.panelHost = "sing-man-dashboard.localhost:" + selected
	b.panel = &http.Server{Handler: http.HandlerFunc(b.serveDashboard), ReadHeaderTimeout: 3 * time.Second, MaxHeaderBytes: 32 << 10}
	go b.panel.Serve(listener)
	return nil
}

func (b *Backend) panelURL(endpoint dashboard.Endpoint, processID string) string {
	host, _, _ := net.SplitHostPort(endpoint.Address)
	if endpoint.LogTag != dashboard.ManagedTag && net.ParseIP(host).IsLoopback() {
		return "http://" + endpoint.Address + endpoint.Path
	}
	if processID == "" {
		return "http://" + b.panelHost + endpoint.Path
	}
	return "http://" + b.panelHost + b.panelSessions.Link(processID+endpoint.Address+endpoint.Path)
}

func (b *Backend) serveDashboard(w http.ResponseWriter, r *http.Request) {
	if r.Host != b.panelHost || !dashboard.ValidRequestPath(r.URL) {
		http.NotFound(w, r)
		return
	}
	b.mu.Lock()
	process, endpoint := b.core, b.endpoint
	b.mu.Unlock()
	if process == nil || endpoint.Address == "" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	scope := process.id + endpoint.Address + endpoint.Path
	if b.panelSessions.Connect(w, r, scope, endpoint.Path, true) {
		return
	}
	if !b.panelSessions.Authorized(r, scope) ||
		!dashboard.AllowedPath(endpoint.Path, r.Method, r.URL.Path) {
		http.NotFound(w, r)
		return
	}
	if origin := r.Header.Get("Origin"); (origin != "" || r.Method != http.MethodGet && r.Method != http.MethodHead || r.Header.Get("Upgrade") != "") && !strings.EqualFold(origin, "http://"+b.panelHost) {
		http.NotFound(w, r)
		return
	}
	b.panelProxy.GetVerified(process.id, endpoint, func(ctx context.Context) bool {
		return b.serviceOwnsListener(ctx, process, endpoint.Address)
	}).ServeHTTP(w, r)
}

type dashboardStartup struct {
	until, downloadUntil time.Time
	delay                time.Duration
	ready                bool
}

func (startup *dashboardStartup) next(now time.Time, missingManagedPage, ready bool) (time.Duration, bool) {
	startup.ready = startup.ready || ready
	if ready {
		return 3 * time.Minute, false
	}
	if startup.ready {
		return time.Minute, false
	}
	if startup.until.IsZero() {
		startup.until = now.Add(30 * time.Second)
	}
	if missingManagedPage && startup.downloadUntil.IsZero() && now.Before(startup.until) {
		startup.downloadUntil = now.Add(2 * time.Minute)
	}
	if !startup.downloadUntil.IsZero() {
		remaining := startup.downloadUntil.Sub(now)
		if remaining <= 0 {
			return 0, true
		}
		startup.delay = min(max(2*time.Second, 2*startup.delay), 15*time.Second)
		return min(startup.delay, remaining), false
	}
	remaining := startup.until.Sub(now)
	return min(2*time.Second, max(0, remaining)), remaining <= 0
}

func (b *Backend) watchDashboard(process *coreProcess, data []byte) {
	options, disabled := dashboard.DesktopEndpoints(data)
	if len(options) == 0 {
		state := "unavailable"
		if disabled {
			state = "disabled"
		}
		b.setDashboard(process, dashboard.Endpoint{}, map[string]any{"state": state, "canOpenInBrowser": false})
		return
	}
	transport := &http.Transport{}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 500 * time.Millisecond, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	var startup dashboardStartup
	var retry uint64
	timer := time.NewTimer(time.Minute)
	timer.Stop()
	defer timer.Stop()
	pid := process.pid
	for {
		if !b.waitDashboard(process, transport) {
			return
		}
		if current := b.dashboardRetry.Load(); current != retry {
			startup, retry = dashboardStartup{}, current
		}
		var selected dashboard.Endpoint
		result := map[string]any{"state": "pending"}
		for _, endpoint := range options {
			if b.serviceOwnsListener(b.context, process, endpoint.Address) {
				result = dashboard.ProbeReadiness(b.context, client, endpoint, pid)
				selected = endpoint
				break
			}
		}
		ready := result["state"] == "ready"
		delay, timedOut := startup.next(time.Now(), selected.LogTag == dashboard.ManagedTag && result["state"] == "loading", ready)
		switch {
		case ready:
			result["url"] = b.panelURL(selected, "")
			result["canOpenInBrowser"] = true
			if strings.HasPrefix(result["url"].(string), "http://"+b.panelHost+"/") {
				result["managed"] = true
			}
		case timedOut || startup.ready:
			reason := "timeout"
			if result["reason"] == "api" {
				reason = "api"
			}
			result = map[string]any{"state": "unavailable", "canOpenInBrowser": false, "reason": reason}
			selected = dashboard.Endpoint{}
		case result["state"] == "pending" || result["state"] == "loading":
			endpoint := selected
			if endpoint.Address == "" {
				endpoint = options[0]
			}
			b.mu.Lock()
			download := process.dashboardDownload[dashboard.DownloadKey(endpoint)]
			b.mu.Unlock()
			result = map[string]any{"state": "loading"}
			if download != dashboard.DownloadPending {
				if download == dashboard.DownloadFailed {
					delay = 0
					selected = dashboard.Endpoint{}
				}
				result = dashboard.DownloadPreparation(download)
			}
		}
		b.setDashboard(process, selected, result)
		var tick <-chan time.Time
		if delay > 0 {
			timer.Reset(delay)
			tick = timer.C
		}
		select {
		case <-b.context.Done():
			return
		case <-process.exited:
			return
		case <-b.dashboardWake:
			timer.Stop()
		case <-tick:
		}
	}
}

func (b *Backend) waitDashboard(process *coreProcess, transport *http.Transport) bool {
	for !b.dashboardActive() {
		transport.CloseIdleConnections()
		select {
		case <-b.context.Done():
			return false
		case <-process.exited:
			return false
		case <-b.dashboardWake:
		}
	}
	return true
}

func (b *Backend) dashboardActive() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.dashboardVisible.Load() && !b.sleeping
}

func (b *Backend) setDashboardVisible(visible bool) {
	if b.dashboardVisible.Swap(visible) == visible {
		return
	}
	b.wakeDashboard()
}

func (b *Backend) wakeDashboard() {
	select {
	case b.dashboardWake <- struct{}{}:
	default:
	}
}

func (b *Backend) setDashboard(process *coreProcess, endpoint dashboard.Endpoint, result map[string]any) {
	b.mu.Lock()
	changed := b.core == process && (!reflect.DeepEqual(b.dashboard, result) || b.endpoint != endpoint)
	if changed {
		b.endpoint, b.dashboard = endpoint, result
	}
	b.mu.Unlock()
	if changed {
		b.notifyFrontend()
	}
}

func (b *Backend) DashboardURL() (string, error) {
	b.mu.Lock()
	ready := b.dashboard["state"] == "ready"
	endpoint := b.endpoint
	process := b.core
	b.mu.Unlock()
	if !ready || process == nil || !b.serviceOwnsListener(b.context, process, endpoint.Address) {
		return "", errors.New("dashboard is unavailable")
	}
	return b.panelURL(endpoint, process.id), nil
}

func (b *Backend) serviceOwnsListener(ctx context.Context, process *coreProcess, address string) bool {
	b.mu.Lock()
	client, current := b.service, b.core == process
	b.mu.Unlock()
	if client == nil || !current {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	result, err := client.Observe(ctx, winservice.Request{Operation: winservice.VerifyListener, Listener: address})
	if err != nil || !result.Owned || int(result.Status.PID) != process.pid || result.Status.Created != process.created {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.core == process && b.service == client
}

func (b *Backend) openDashboard() error {
	address, err := b.DashboardURL()
	if err != nil {
		return err
	}
	return shellExecute("open", address, "", 1)
}
