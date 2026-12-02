package manager

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"mime"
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
	Managed bool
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
		var fields struct {
			Enabled *bool
			Path    string
		}
		json.Unmarshal(service.Dashboard, &fields)
		if string(service.Dashboard) == "false" || fields.Enabled != nil && !*fields.Enabled {
			disabled = true
			continue
		}
		if !service.TLS.Enabled && service.Port != 0 {
			address := net.JoinHostPort(service.Listen, strconv.Itoa(int(service.Port)))
			if local, ok := loopback(address); ok {
				result = append(result, dashboardEndpoint{local, "/dashboard/", service.Secret, fields.Path == "sing-man-dashboard"})
			}
		}
	}
	clash := config.Experimental.Clash
	if address, ok := loopback(clash.Address); ok && clash.UI != "" {
		result = append(result, dashboardEndpoint{address, "/ui/", clash.Secret, false})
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

func dashboardStatus(ctx context.Context, core platform.Core, logs []string) map[string]any {
	if core.PID == 0 {
		return map[string]any{"state": "unavailable", "canOpenInBrowser": false}
	}
	endpoint, state := selectDashboard(core)
	if state != "ready" {
		return map[string]any{"state": state, "canOpenInBrowser": false}
	}
	client := &http.Client{Timeout: 500 * time.Millisecond, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return probeDashboard(ctx, client, endpoint, core.PID, logs)
}

func probeDashboard(ctx context.Context, client *http.Client, endpoint dashboardEndpoint, pid int, logs []string) map[string]any {
	unavailable := map[string]any{"state": "unavailable", "canOpenInBrowser": false}
	base := "http://" + endpoint.Address
	request, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+endpoint.Path, nil)
	if endpoint.Token != "" {
		request.Header.Set("Authorization", "Bearer "+endpoint.Token)
	}
	response, err := client.Do(request)
	if err != nil {
		return unavailable
	}
	response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		if endpoint.Managed {
			switch dashboardDownloadStatus(pid, logs) {
			case "failed":
				unavailable["reason"] = "download"
				return unavailable
			case "complete":
				return unavailable
			case "downloading":
				return map[string]any{"state": "downloading"}
			}
		}
		return map[string]any{"state": "loading"}
	}
	contentType, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if response.StatusCode != http.StatusOK || contentType != "text/html" {
		return unavailable
	}
	if !dashboardAPIReady(ctx, client, endpoint) {
		unavailable["reason"] = "api"
		return unavailable
	}
	return map[string]any{"state": "ready", "url": endpoint.Path, "session": pid}
}

func dashboardDownloadStatus(pid int, logs []string) string {
	pidPrefix := fmt.Sprintf("sing-box[%d]: ", pid)
	for i := len(logs) - 1; i >= 0; i-- {
		_, message, current := strings.Cut(logs[i], pidPrefix)
		_, service, native := strings.Cut(message, "service/api[")
		_, event, valid := strings.Cut(service, "]: ")
		if !current || !native || !valid {
			continue
		}
		switch {
		case strings.HasPrefix(event, "updating dashboard from URL: "):
			return "downloading"
		case strings.HasPrefix(event, "update dashboard: "):
			return "failed"
		case event == "dashboard: updated":
			return "complete"
		}
	}
	return ""
}

func dashboardAPIReady(ctx context.Context, client *http.Client, endpoint dashboardEndpoint) bool {
	base := "http://" + endpoint.Address
	native := endpoint.Path == "/dashboard/"
	request, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+"/version", nil)
	if native {
		request, _ = http.NewRequestWithContext(ctx, http.MethodPost, base+"/daemon.StartedService/GetVersion", bytes.NewReader(make([]byte, 5)))
		request.Header.Set("Content-Type", "application/grpc-web+proto")
		request.Header.Set("x-grpc-web", "1")
	}
	if endpoint.Token != "" {
		request.Header.Set("Authorization", "Bearer "+endpoint.Token)
	}
	response, err := client.Do(request)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return false
	}
	if !native {
		var version struct{ Version string }
		return json.NewDecoder(io.LimitReader(response.Body, 4096)).Decode(&version) == nil && version.Version != ""
	}
	contentType, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if contentType != "application/grpc-web+proto" && contentType != "application/grpc-web" {
		return false
	}
	if status := response.Header.Get("Grpc-Status"); status != "" && status != "0" {
		return false
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, 4096))
	if err != nil || len(body) < 10 || body[0] != 0 {
		return false
	}
	messageSize := uint64(binary.BigEndian.Uint32(body[1:5]))
	if messageSize == 0 || messageSize > uint64(len(body)-10) {
		return false
	}
	trailers := body[5+messageSize:]
	if trailers[0] != 128 || uint64(binary.BigEndian.Uint32(trailers[1:5])) != uint64(len(trailers)-5) {
		return false
	}
	for _, line := range strings.Split(string(trailers[5:]), "\n") {
		key, value, found := strings.Cut(line, ":")
		if found && strings.EqualFold(key, "grpc-status") {
			return strings.TrimSpace(value) == "0"
		}
	}
	return false
}
