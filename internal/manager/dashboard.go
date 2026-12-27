package manager

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
	"os"
	"path/filepath"
	"strings"
	"sync"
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
	inodes := socketInodes(pid)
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

func selectDashboard(pid int, data []byte) (dashboard.Endpoint, string) {
	if data == nil {
		return dashboard.Endpoint{}, "unavailable"
	}
	options, disabled := dashboard.Endpoints(data)
	for _, endpoint := range options {
		if ownsListener(pid, endpoint) {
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
	target := m.panelTargets.get(r.Context(), resolvePanelTarget)
	if target == nil || !dashboard.AllowedPath(target.endpoint.Path, r.Method, r.URL.Path) {
		http.NotFound(w, r)
		return
	}
	target.proxy.ServeHTTP(w, r)
}

type panelTarget struct {
	pid      int
	start    string
	endpoint dashboard.Endpoint
	proxy    *httputil.ReverseProxy
}

type panelTargetCache struct {
	mu        sync.Mutex
	resolving chan struct{}
	target    *panelTarget
	expires   time.Time
}

func processStart(pid int) string {
	info, err := os.ReadFile(platform.ProcPath(pid, "stat"))
	end := strings.LastIndexByte(string(info), ')')
	if err != nil || end < 0 {
		return ""
	}
	fields := strings.Fields(string(info[end+1:]))
	if len(fields) <= 19 || fields[0] == "Z" || fields[0] == "X" {
		return ""
	}
	return fields[19]
}

const panelTargetTTL = 3 * time.Second

func resolvePanelTarget(ctx context.Context) (int, string, dashboard.Endpoint) {
	pid, config, err := platform.DashboardTarget(ctx)
	if err != nil || pid <= 1 {
		return 0, "", dashboard.Endpoint{}
	}
	start := processStart(pid)
	if start == "" {
		return 0, "", dashboard.Endpoint{}
	}
	data, _ := readConfig(config)
	endpoint, state := selectDashboard(pid, data)
	if state != "ready" || processStart(pid) != start {
		return 0, "", dashboard.Endpoint{}
	}
	return pid, start, endpoint
}

func (c *panelTargetCache) get(ctx context.Context, resolve func(context.Context) (int, string, dashboard.Endpoint)) *panelTarget {
	c.mu.Lock()
	for {
		if ctx.Err() != nil {
			c.mu.Unlock()
			return nil
		}
		if target := c.target; target != nil && time.Now().Before(c.expires) && processStart(target.pid) == target.start {
			c.mu.Unlock()
			return target
		}
		pending := c.resolving
		if pending == nil {
			break
		}
		c.mu.Unlock()
		select {
		case <-pending:
		case <-ctx.Done():
			return nil
		}
		c.mu.Lock()
	}
	pending := make(chan struct{})
	c.resolving = pending
	c.mu.Unlock()
	pid, start, endpoint := resolve(ctx)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.resolving != pending {
		return nil
	}
	close(pending)
	c.resolving = nil
	if ctx.Err() != nil {
		return nil
	}
	if start == "" {
		c.clear()
		return nil
	}
	c.expires = time.Now().Add(panelTargetTTL)
	if target := c.target; target != nil && target.pid == pid && target.start == start && target.endpoint == endpoint {
		return target
	}
	c.clear()
	target := &panelTarget{pid: pid, start: start, endpoint: endpoint}
	target.proxy = dashboard.VerifiedProxy(endpoint, func(context.Context) bool {
		if processStart(pid) != start || !ownsListener(pid, endpoint) || processStart(pid) != start {
			return false
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.target == target
	})
	target.proxy.ErrorHandler = func(w http.ResponseWriter, _ *http.Request, err error) {
		if errors.Is(err, context.Canceled) {
			return
		}
		c.invalidate(target)
		http.Error(w, "dashboard upstream unavailable", http.StatusBadGateway)
	}
	c.target = target
	return target
}

func (c *panelTargetCache) clear() {
	if c.target != nil {
		c.target.proxy.Transport.(*http.Transport).CloseIdleConnections()
		c.target = nil
	}
}

func (c *panelTargetCache) invalidate(target *panelTarget) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if target == nil || c.target == target {
		if c.resolving != nil {
			close(c.resolving)
			c.resolving = nil
		}
		c.clear()
	}
}

var panelProbeClient = &http.Client{Transport: &http.Transport{IdleConnTimeout: 30 * time.Second}, Timeout: 500 * time.Millisecond, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func dashboardStatus(wait *dashboard.Wait, ctx context.Context, core platform.Core, data []byte, logs []string) map[string]any {
	now := time.Now()
	if core.PID == 0 {
		return wait.Progress(0, now, map[string]any{"state": "unavailable", "canOpenInBrowser": false})
	}
	endpoint, state := selectDashboard(core.PID, data)
	if state == "pending" {
		return wait.Progress(core.PID, now, dashboard.Preparing(endpoint, core.PID, logs))
	}
	if state != "ready" {
		return wait.Progress(core.PID, now, map[string]any{"state": state, "canOpenInBrowser": false})
	}
	result := dashboard.Probe(ctx, panelProbeClient, endpoint, core.PID, logs)
	if result["state"] == "ready" {
		result["managed"] = true
		result["canOpenInBrowser"] = true
	}
	return wait.Progress(core.PID, now, result)
}

func socketInodes(pid int) map[string]bool {
	dir := platform.ProcPath(pid, "fd")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	inodes := make(map[string]bool)
	for _, entry := range entries {
		link, err := os.Readlink(filepath.Join(dir, entry.Name()))
		if err == nil && strings.HasPrefix(link, "socket:[") && strings.HasSuffix(link, "]") {
			inodes[link[8:len(link)-1]] = true
		}
	}
	return inodes
}
