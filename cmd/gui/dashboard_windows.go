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
	file := filepath.Join(b.dir, "dashboard-port")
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
	if process == nil || endpoint.Address == "" || !winservice.OwnsListenerInstance(uint32(process.pid), process.created, endpoint.Address) {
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
	b.panelProxy.Get(process.id, endpoint).ServeHTTP(w, r)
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
	wait := &dashboard.Wait{}
	pid := process.pid
	for {
		for !b.dashboardVisible.Load() {
			select {
			case <-b.context.Done():
				return
			case <-process.exited:
				return
			case <-b.dashboardWake:
			}
		}
		var selected dashboard.Endpoint
		b.mu.Lock()
		download := process.dashboardDownload
		b.mu.Unlock()
		result := dashboard.DownloadPreparation(download[dashboard.DownloadKey(options[0])])
		for _, endpoint := range options {
			if b.serviceOwnsListener(process, endpoint.Address) {
				preparation := dashboard.DownloadPreparation(download[dashboard.DownloadKey(endpoint)])
				result = dashboard.ProbePrepared(b.context, client, endpoint, pid, preparation)
				selected = endpoint
				break
			}
		}
		result = wait.Progress(pid, time.Now(), result)
		delay := 2 * time.Second
		if result["state"] == "ready" {
			result["url"] = b.panelURL(selected, "")
			result["canOpenInBrowser"] = true
			if strings.HasPrefix(result["url"].(string), "http://"+b.panelHost+"/") {
				result["managed"] = true
			}
			delay = 60 * time.Second
		}
		b.setDashboard(process, selected, result)
		timer := time.NewTimer(delay)
		select {
		case <-b.context.Done():
			timer.Stop()
			return
		case <-process.exited:
			timer.Stop()
			return
		case <-b.dashboardWake:
			timer.Stop()
		case <-timer.C:
		}
	}
}

func (b *Backend) setDashboardVisible(visible bool) {
	if b.dashboardVisible.Swap(visible) == visible {
		return
	}
	b.wakeDashboard()
	if visible {
		b.notifyFrontend()
	}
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
	if !ready || process == nil || !b.serviceOwnsListener(process, endpoint.Address) {
		return "", errors.New("dashboard is unavailable")
	}
	return b.panelURL(endpoint, process.id), nil
}

func (b *Backend) serviceOwnsListener(process *coreProcess, address string) bool {
	b.mu.Lock()
	client := b.service
	b.mu.Unlock()
	if client == nil || !winservice.OwnsListenerInstance(uint32(process.pid), process.created, address) {
		return false
	}
	ctx, cancel := context.WithTimeout(b.context, 2*time.Second)
	defer cancel()
	result, err := client.Observe(ctx, winservice.Request{Operation: winservice.VerifyListener, Listener: address})
	return err == nil && result.Owned && int(result.Status.PID) == process.pid && result.Status.Created == process.created
}

func (b *Backend) openDashboard() error {
	address, err := b.DashboardURL()
	if err != nil {
		return err
	}
	return shellExecute("open", address, "", 1)
}
