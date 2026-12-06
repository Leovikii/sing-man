package manager

import (
	"bufio"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Leovikii/sing-man/internal/dashboard"
	"github.com/Leovikii/sing-man/internal/platform"
)

func ownsListener(pid int, endpoint dashboard.Endpoint) bool {
	port, err := dashboard.Port(endpoint.Address)
	if err != nil || pid <= 1 {
		return false
	}
	executable, err := os.Readlink(platform.ProcPath(pid, "exe"))
	if err != nil || executable != platform.Binary {
		return false
	}
	localNet, localErr := os.Readlink("/proc/self/ns/net")
	coreNet, coreErr := os.Readlink(platform.ProcPath(pid, "ns/net"))
	if localErr != nil || coreErr != nil || localNet != coreNet {
		return false
	}
	dir := platform.ProcPath(pid, "fd")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	inodes := make(map[string]bool)
	for _, entry := range entries {
		link, err := os.Readlink(filepath.Join(dir, entry.Name()))
		if err == nil && strings.HasPrefix(link, "socket:[") && strings.HasSuffix(link, "]") {
			inodes[link[8:len(link)-1]] = true
		}
	}
	file, err := os.Open(platform.ProcPath(pid, "net/tcp"))
	if err != nil {
		return false
	}
	defer file.Close()
	return dashboardListener(file, inodes, port)
}

func dashboardListener(file io.Reader, inodes map[string]bool, port uint64) bool {
	want := fmt.Sprintf("%08X:%04X", binary.NativeEndian.Uint32([]byte{127, 0, 0, 1}), port)
	owned := false
	rows := bufio.NewScanner(file)
	for rows.Scan() {
		fields := strings.Fields(rows.Text())
		if len(fields) <= 9 || fields[3] != "0A" || fields[1] != want {
			continue
		}
		if !inodes[fields[9]] {
			return false
		}
		owned = true
	}
	return owned && rows.Err() == nil
}

func selectDashboard(core platform.Core) (dashboard.Endpoint, string) {
	data, err := readConfig(core.Config)
	if err != nil {
		return dashboard.Endpoint{}, "unavailable"
	}
	options, disabled := dashboard.Endpoints(data)
	for _, endpoint := range options {
		if ownsListener(core.PID, endpoint) {
			return endpoint, "ready"
		}
	}
	if disabled && len(options) == 0 {
		return dashboard.Endpoint{}, "disabled"
	}
	if len(options) != 0 {
		return options[0], "pending"
	}
	return dashboard.Endpoint{}, "unavailable"
}

func (m Manager) proxyDashboard(w http.ResponseWriter, r *http.Request) {
	if !dashboard.ValidRequestPath(r.URL) {
		http.NotFound(w, r)
		return
	}
	pid, config, err := platform.DashboardTarget(r.Context())
	if err != nil || pid == 0 {
		m.panelProxy.Get("", dashboard.Endpoint{})
		http.NotFound(w, r)
		return
	}
	endpoint, state := selectDashboard(platform.Core{Config: config, PID: pid})
	if state != "ready" || !dashboard.AllowedPath(endpoint.Path, r.Method, r.URL.Path) {
		if state != "ready" {
			m.panelProxy.Get("", dashboard.Endpoint{})
		}
		http.NotFound(w, r)
		return
	}
	// Start time distinguishes a reused PID from the previously checked process.
	info, err := os.ReadFile(platform.ProcPath(pid, "stat"))
	fields := strings.Fields(string(info[strings.LastIndexByte(string(info), ')')+1:]))
	if err != nil || len(fields) <= 19 {
		http.NotFound(w, r)
		return
	}
	m.panelProxy.Get(strconv.Itoa(pid)+":"+fields[19], endpoint).ServeHTTP(w, r)
}

func dashboardStatus(wait *dashboard.Wait, ctx context.Context, core platform.Core, logs []string) map[string]any {
	now := time.Now()
	if core.PID == 0 {
		return wait.Progress(0, now, map[string]any{"state": "unavailable", "canOpenInBrowser": false})
	}
	endpoint, state := selectDashboard(core)
	if state == "pending" {
		return wait.Progress(core.PID, now, dashboard.Preparing(endpoint, core.PID, logs))
	}
	if state != "ready" {
		return wait.Progress(core.PID, now, map[string]any{"state": state, "canOpenInBrowser": false})
	}
	transport := &http.Transport{}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 500 * time.Millisecond, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	result := dashboard.Probe(ctx, client, endpoint, core.PID, logs)
	if result["state"] == "ready" {
		result["managed"] = true
		result["canOpenInBrowser"] = true
	}
	return wait.Progress(core.PID, now, result)
}
