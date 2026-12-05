package dashboard

import (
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
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Endpoint struct {
	Address string
	Path    string
	Token   string
	LogTag  string
}

const ManagedTag = "sing-man-dashboard"

func Endpoints(configuration []byte) ([]Endpoint, bool) {
	return endpoints(configuration, ParseEndpoint)
}

func DesktopEndpoints(configuration []byte) ([]Endpoint, bool) {
	return endpoints(configuration, func(address, path, token string) (Endpoint, bool) {
		host, port, err := net.SplitHostPort(address)
		number, portErr := strconv.ParseUint(port, 10, 16)
		if err != nil || portErr != nil || number == 0 {
			return Endpoint{}, false
		}
		switch host {
		case "", "0.0.0.0", "localhost":
			host = "127.0.0.1"
		case "::":
			host = "::1"
		}
		if net.ParseIP(host) == nil {
			return Endpoint{}, false
		}
		return Endpoint{Address: net.JoinHostPort(host, port), Path: path, Token: token}, true
	})
}

func endpoints(configuration []byte, parse func(string, string, string) (Endpoint, bool)) ([]Endpoint, bool) {
	var config struct {
		Services []struct {
			Type      string
			Tag       string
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
	var result []Endpoint
	disabled := false
	for index, service := range config.Services {
		if service.Type != "api" || len(service.Dashboard) == 0 {
			continue
		}
		var fields struct {
			Enabled *bool
		}
		json.Unmarshal(service.Dashboard, &fields)
		if string(service.Dashboard) == "false" || fields.Enabled != nil && !*fields.Enabled {
			disabled = true
			continue
		}
		if !service.TLS.Enabled && service.Port != 0 {
			address := net.JoinHostPort(service.Listen, strconv.Itoa(int(service.Port)))
			if endpoint, ok := parse(address, "/dashboard/", service.Secret); ok {
				endpoint.LogTag = service.Tag
				if endpoint.LogTag == "" {
					endpoint.LogTag = strconv.Itoa(index)
				}
				result = append(result, endpoint)
			}
		}
	}
	clash := config.Experimental.Clash
	if endpoint, ok := parse(clash.Address, "/ui/", clash.Secret); ok && clash.UI != "" {
		endpoint.LogTag = "clash-api"
		result = append(result, endpoint)
	}
	return result, disabled
}

func ParseEndpoint(address, path, token string) (Endpoint, bool) {
	port, err := Port(address)
	if err != nil {
		return Endpoint{}, false
	}
	return Endpoint{Address: fmt.Sprintf("127.0.0.1:%d", port), Path: path, Token: token}, true
}

func Port(address string) (uint64, error) {
	host, port, err := net.SplitHostPort(address)
	number, portErr := strconv.ParseUint(port, 10, 16)
	if err != nil || host != "127.0.0.1" || portErr != nil || number == 0 {
		return 0, fmt.Errorf("dashboard must listen on 127.0.0.1 with a valid port")
	}
	return number, nil
}

var nativeMethods = map[string]bool{
	"GetVersion": true, "SubscribeServiceStatus": true, "SubscribeStatus": true, "SubscribeLog": true,
	"GetDefaultLogLevel": true, "ClearLogs": true, "SubscribeGroups": true, "GetClashModeStatus": true,
	"SubscribeClashMode": true, "SetClashMode": true, "URLTest": true, "SelectOutbound": true,
	"SetGroupExpand": true, "SubscribeConnections": true, "CloseConnection": true, "CloseAllConnections": true,
	"GetDeprecatedWarnings": true, "GetStartedAt": true, "SubscribeOutbounds": true, "SubscribeNotifications": true,
	"SubscribeTailscaleStatus": true,
}

func AllowedPath(panel, method, path string) bool {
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

func Proxy(endpoint Endpoint) *httputil.ReverseProxy {
	upstream := &url.URL{Scheme: "http", Host: endpoint.Address}
	return &httputil.ReverseProxy{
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
}

type Wait struct {
	mu    sync.Mutex
	pid   int
	since time.Time
	ready bool
}

func (wait *Wait) Progress(pid int, now time.Time, result map[string]any) map[string]any {
	wait.mu.Lock()
	defer wait.mu.Unlock()
	if wait.pid != pid {
		wait.pid, wait.since, wait.ready = pid, now, false
	}
	if result["state"] == "ready" {
		wait.ready = true
		return result
	}
	switch result["state"] {
	case "downloading":
		if now.Sub(wait.since) < 2*time.Minute {
			return result
		}
	case "loading":
		if !wait.ready && now.Sub(wait.since) < 30*time.Second {
			return result
		}
	case "pending":
		if !wait.ready && now.Sub(wait.since) < 30*time.Second {
			return map[string]any{"state": "loading"}
		}
	default:
		return result
	}
	if result["reason"] == "api" {
		return map[string]any{"state": "unavailable", "canOpenInBrowser": false, "reason": "api"}
	}
	return map[string]any{"state": "unavailable", "canOpenInBrowser": false, "reason": "timeout"}
}

func Probe(ctx context.Context, client *http.Client, endpoint Endpoint, pid int, logs []string) map[string]any {
	unavailable := map[string]any{"state": "unavailable", "canOpenInBrowser": false}
	progress := Preparing(endpoint, pid, logs)
	if progress["reason"] == "download" {
		return progress
	}
	base := "http://" + endpoint.Address
	request, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+endpoint.Path, nil)
	if endpoint.Token != "" {
		request.Header.Set("Authorization", "Bearer "+endpoint.Token)
	}
	response, err := client.Do(request)
	if err != nil {
		return progress
	}
	response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		if progress["state"] != "pending" {
			return progress
		}
		return map[string]any{"state": "loading"}
	}
	contentType, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if response.StatusCode != http.StatusOK || contentType != "text/html" {
		return unavailable
	}
	if !dashboardAPIReady(ctx, client, endpoint) {
		return map[string]any{"state": "pending", "reason": "api"}
	}
	return map[string]any{"state": "ready", "url": endpoint.Path, "session": pid}
}

// Preparing reports download activity before an API service has bound its listener.
func Preparing(endpoint Endpoint, pid int, logs []string) map[string]any {
	if endpoint.LogTag == "" {
		return map[string]any{"state": "pending"}
	}
	pidPrefix := fmt.Sprintf("sing-box[%d]: ", pid)
	servicePrefix := "service/api[" + endpoint.LogTag + "]: "
	if endpoint.Path == "/ui/" {
		servicePrefix = "clash-api: "
	}
	for i := len(logs) - 1; i >= 0; i-- {
		_, message, current := strings.Cut(logs[i], pidPrefix)
		_, event, native := strings.Cut(message, servicePrefix)
		if !current || !native {
			continue
		}
		switch {
		case strings.HasPrefix(event, "updating dashboard from URL: "), strings.HasPrefix(event, "downloading external ui using outbound/"):
			return map[string]any{"state": "downloading"}
		case strings.HasPrefix(event, "update dashboard: "), strings.HasPrefix(event, "download external ui error: "):
			return map[string]any{"state": "unavailable", "canOpenInBrowser": false, "reason": "download"}
		case event == "dashboard: updated":
			return map[string]any{"state": "pending"}
		}
	}
	return map[string]any{"state": "pending"}
}

func dashboardAPIReady(ctx context.Context, client *http.Client, endpoint Endpoint) bool {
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
