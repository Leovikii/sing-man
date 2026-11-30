package manager

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Leovikii/sing-man/server/internal/platform"
)

type dashboardEndpoint struct {
	Address string
	Path    string
	Token   string
}

func dashboards(configuration []byte) ([]dashboardEndpoint, bool) {
	var config struct {
		Services []struct {
			Type      string
			Listen    string
			Port      uint16 `json:"listen_port"`
			Secret    string
			Dashboard json.RawMessage
			TLS       struct{ Enabled bool }
		}
		Experimental struct {
			Clash struct {
				Address string `json:"external_controller"`
				UI      string `json:"external_ui"`
				Secret  string
			} `json:"clash_api"`
		}
	}
	if json.Unmarshal(configuration, &config) != nil {
		return nil, false
	}
	var result []dashboardEndpoint
	disabled := false
	for _, service := range config.Services {
		if service.Type != "api" || len(service.Dashboard) == 0 {
			continue
		}
		var fields struct{ Enabled *bool }
		json.Unmarshal(service.Dashboard, &fields)
		if string(service.Dashboard) == "false" || fields.Enabled != nil && !*fields.Enabled {
			disabled = true
			continue
		}
		if !service.TLS.Enabled && service.Port != 0 {
			address := net.JoinHostPort(service.Listen, strconv.Itoa(int(service.Port)))
			if local, ok := loopback(address); ok {
				result = append(result, dashboardEndpoint{local, "/dashboard/", service.Secret})
			}
		}
	}
	clash := config.Experimental.Clash
	if address, ok := loopback(clash.Address); ok && clash.UI != "" {
		result = append(result, dashboardEndpoint{address, "/ui/", clash.Secret})
	}
	return result, disabled
}

func withDashboard(configuration []byte, version string) ([]byte, error) {
	if versionOrder(version, "1.14.0") < 0 {
		return configuration, nil
	}
	options, disabled := dashboards(configuration)
	if disabled || len(options) != 0 {
		return configuration, nil
	}
	var document map[string]json.RawMessage
	if err := json.Unmarshal(configuration, &document); err != nil {
		return nil, err
	}
	var services []json.RawMessage
	if raw := document["services"]; len(raw) != 0 {
		if err := json.Unmarshal(raw, &services); err != nil {
			return nil, err
		}
	}
	for _, service := range services {
		var typed struct{ Type string }
		if json.Unmarshal(service, &typed) == nil && typed.Type == "api" {
			return configuration, nil
		}
	}
	var experimental struct {
		Clash struct {
			UI string `json:"external_ui"`
		} `json:"clash_api"`
	}
	json.Unmarshal(document["experimental"], &experimental)
	if experimental.Clash.UI != "" {
		return configuration, nil
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	service := fmt.Sprintf(`{"type":"api","listen":"127.0.0.1","listen_port":%d,"dashboard":{"enabled":true,"path":"sing-man-dashboard"}}`, port)
	services = append(services, json.RawMessage(service))
	document["services"], err = json.Marshal(services)
	if err != nil {
		return nil, err
	}
	return json.MarshalIndent(document, "", "  ")
}

func loopback(address string) (string, bool) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return "", false
	}
	if host == "localhost" {
		host = "127.0.0.1"
	}
	ip, err := netip.ParseAddr(host)
	number, portErr := strconv.Atoi(port)
	if err != nil || portErr != nil || number < 1 || number > 65535 || !ip.IsLoopback() || ip.Zone() != "" {
		return "", false
	}
	return net.JoinHostPort(ip.String(), port), true
}

func ownsListener(pid int, address string) bool {
	target, err := netip.ParseAddrPort(address)
	if err != nil || pid <= 1 {
		return false
	}
	executable, err := os.Readlink(platform.ProcPath(pid, "exe"))
	if err != nil || executable != platform.Binary {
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
	table := "tcp"
	ip := target.Addr()
	var encoded string
	if ip.Is4() {
		bytes := ip.As4()
		encoded = fmt.Sprintf("%02X%02X%02X%02X", bytes[3], bytes[2], bytes[1], bytes[0])
	} else {
		table = "tcp6"
		bytes := ip.As16()
		for i := 0; i < len(bytes); i += 4 {
			encoded += fmt.Sprintf("%02X%02X%02X%02X", bytes[i+3], bytes[i+2], bytes[i+1], bytes[i])
		}
	}
	want := fmt.Sprintf("%s:%04X", encoded, target.Port())
	file, err := os.Open(platform.ProcPath(pid, "net/"+table))
	if err != nil {
		return false
	}
	defer file.Close()
	rows := bufio.NewScanner(file)
	for rows.Scan() {
		fields := strings.Fields(rows.Text())
		if len(fields) > 9 && fields[1] == want && fields[3] == "0A" && inodes[fields[9]] {
			return true
		}
	}
	return false
}

func selectDashboard(core platform.Core) (dashboardEndpoint, string) {
	data, err := readConfig(core.Config)
	if err != nil {
		return dashboardEndpoint{}, "unavailable"
	}
	options, disabled := dashboards(data)
	for _, endpoint := range options {
		if ownsListener(core.PID, endpoint.Address) {
			return endpoint, "ready"
		}
	}
	if disabled && len(options) == 0 {
		return dashboardEndpoint{}, "disabled"
	}
	return dashboardEndpoint{}, "unavailable"
}

func (m Manager) proxyDashboard(w http.ResponseWriter, r *http.Request) {
	pid, err := platform.Status(r.Context())
	if err != nil || pid == 0 {
		http.NotFound(w, r)
		return
	}
	config, _, err := platform.ConfigPaths(r.Context())
	if err != nil {
		http.NotFound(w, r)
		return
	}
	endpoint, state := selectDashboard(platform.Core{Config: config, PID: pid})
	if state != "ready" || !allowedDashboardPath(endpoint.Path, r.Method, r.URL.Path) {
		http.NotFound(w, r)
		return
	}
	upstream := &url.URL{Scheme: "http", Host: endpoint.Address}
	proxy := httputil.ReverseProxy{
		Rewrite: func(request *httputil.ProxyRequest) {
			request.SetURL(upstream)
			request.Out.Header.Del("Cookie")
			request.Out.Header.Del("Authorization")
			if endpoint.Token != "" {
				request.Out.Header.Set("Authorization", "Bearer "+endpoint.Token)
			}
		},
		Transport: &http.Transport{
			DialContext:           (&net.Dialer{Timeout: 3 * time.Second}).DialContext,
			ResponseHeaderTimeout: 6 * time.Second,
		},
		ModifyResponse: func(response *http.Response) error {
			response.Header.Del("Set-Cookie")
			response.Header.Del("Access-Control-Allow-Origin")
			return nil
		},
	}
	defer proxy.Transport.(*http.Transport).CloseIdleConnections()
	proxy.ServeHTTP(w, r)
}

var nativeMethods = map[string]bool{
	"GetVersion": true, "SubscribeServiceStatus": true, "SubscribeStatus": true, "SubscribeLog": true,
	"GetDefaultLogLevel": true, "ClearLogs": true, "SubscribeGroups": true, "GetClashModeStatus": true,
	"SubscribeClashMode": true, "SetClashMode": true, "URLTest": true, "SelectOutbound": true,
	"SetGroupExpand": true, "SubscribeConnections": true, "CloseConnection": true, "CloseAllConnections": true,
	"GetDeprecatedWarnings": true, "GetStartedAt": true, "SubscribeOutbounds": true, "SubscribeNotifications": true,
	"SubscribeTailscaleStatus": true,
}

func allowedDashboardPath(panel, method, path string) bool {
	if strings.HasPrefix(path, panel) {
		return method == "GET" || method == "HEAD"
	}
	if panel == "/dashboard/" && (method == "POST" || method == "GET") {
		rpc, ok := strings.CutPrefix(path, "/daemon.StartedService/")
		return ok && nativeMethods[rpc]
	}
	if panel != "/ui/" {
		return false
	}
	for _, prefix := range []string{"/version", "/traffic", "/memory", "/logs", "/connections", "/proxies", "/configs", "/rules", "/providers"} {
		if path != prefix && !strings.HasPrefix(path, prefix+"/") {
			continue
		}
		return method == "GET" || method == "PUT" && prefix == "/proxies" ||
			method == "PATCH" && prefix == "/configs" || method == "DELETE" && prefix == "/connections"
	}
	return false
}

func dashboardStatus(ctx context.Context, core platform.Core) map[string]any {
	if core.PID == 0 {
		return map[string]any{"state": "unavailable", "canOpenInBrowser": false}
	}
	endpoint, state := selectDashboard(core)
	if state == "ready" {
		dialCtx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
		defer cancel()
		client := &http.Client{Timeout: 500 * time.Millisecond, CheckRedirect: func(req *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}
		request, _ := http.NewRequestWithContext(dialCtx, "GET", "http://"+endpoint.Address+endpoint.Path, nil)
		if endpoint.Token != "" {
			request.Header.Set("Authorization", "Bearer "+endpoint.Token)
		}
		if response, err := client.Do(request); err == nil {
			response.Body.Close()
			if response.StatusCode == http.StatusOK {
				return map[string]any{"state": "ready", "url": endpoint.Path}
			}
		}
		state = "loading"
	}
	return map[string]any{"state": state, "canOpenInBrowser": false}
}
