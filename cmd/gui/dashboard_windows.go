package main

import (
	"context"
	"crypto/subtle"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/Leovikii/sing-man/internal/dashboard"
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
	b.panelKey = newID() + newID()
	b.panel = &http.Server{Handler: http.HandlerFunc(b.serveDashboard), ReadHeaderTimeout: 3 * time.Second, MaxHeaderBytes: 32 << 10}
	go b.panel.Serve(listener)
	return nil
}

func (b *Backend) panelURL(endpoint dashboard.Endpoint) string {
	host, _, _ := net.SplitHostPort(endpoint.Address)
	if endpoint.LogTag != dashboard.ManagedTag && net.ParseIP(host).IsLoopback() {
		return "http://" + endpoint.Address + endpoint.Path
	}
	return "http://" + b.panelHost + "/connect/" + b.panelKey
}

func (b *Backend) serveDashboard(w http.ResponseWriter, r *http.Request) {
	if r.Host != b.panelHost {
		http.NotFound(w, r)
		return
	}
	b.mu.Lock()
	process, endpoint := b.core, b.endpoint
	b.mu.Unlock()
	if process == nil || endpoint.Address == "" || !ownsWindowsListener(process.command.Process.Pid, endpoint.Address) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if r.Method == http.MethodGet && subtle.ConstantTimeCompare([]byte(r.URL.Path), []byte("/connect/"+b.panelKey)) == 1 {
		http.SetCookie(w, &http.Cookie{Name: "dashboard", Value: b.panelKey, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteNoneMode, Partitioned: true})
		http.Redirect(w, r, endpoint.Path, http.StatusSeeOther)
		return
	}
	cookie, err := r.Cookie("dashboard")
	if err != nil || subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(b.panelKey)) != 1 ||
		!dashboard.AllowedPath(endpoint.Path, r.Method, r.URL.Path) {
		http.NotFound(w, r)
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+b.panelHost {
		http.NotFound(w, r)
		return
	}
	r.Header.Del("Origin")
	proxy := dashboard.Proxy(endpoint)
	defer proxy.Transport.(*http.Transport).CloseIdleConnections()
	proxy.ServeHTTP(w, r)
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
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	pid := process.command.Process.Pid
	for {
		var selected dashboard.Endpoint
		b.mu.Lock()
		logs := slices.Clone(process.logs)
		b.mu.Unlock()
		result := dashboard.Preparing(options[0], pid, logs)
		for _, endpoint := range options {
			if ownsWindowsListener(pid, endpoint.Address) {
				result = dashboard.Probe(context.Background(), client, endpoint, pid, logs)
				selected = endpoint
				break
			}
		}
		result = wait.Progress(pid, time.Now(), result)
		if result["state"] == "ready" {
			result["url"] = b.panelURL(selected)
		}
		b.setDashboard(process, selected, result)
		select {
		case <-process.exited:
			return
		case <-ticker.C:
		}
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
		b.notify()
	}
}

func (b *Backend) openDashboard() error {
	b.mu.Lock()
	ready := b.dashboard["state"] == "ready"
	endpoint := b.endpoint
	process := b.core
	b.mu.Unlock()
	if !ready || process == nil || !ownsWindowsListener(process.command.Process.Pid, endpoint.Address) {
		return errors.New("dashboard is unavailable")
	}
	return shellExecute("open", b.panelURL(endpoint), "", 1)
}
