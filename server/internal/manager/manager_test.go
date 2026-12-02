package manager

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
)

func TestReleaseChannels(t *testing.T) {
	releases := []releaseCandidate{
		{Tag: "v0.2.0-beta.9", Prerelease: true},
		{Tag: "v0.3.0", Draft: true},
		{Tag: "v0.2.0-beta.10", Prerelease: true},
		{Tag: "v0.1.0"},
		{Tag: "v0.4.0-alpha.1"},
	}
	if got := selectReleaseVersion(releases, false); got != "0.1.0" {
		t.Errorf("stable release = %q", got)
	}
	if got := selectReleaseVersion(releases[:4], true); got != "0.2.0-beta.10" {
		t.Errorf("preview release = %q", got)
	}
}

func TestReleaseOrdering(t *testing.T) {
	for _, pair := range [][2]string{
		{"0.1.0-test.2", "0.1.0-test.10"},
		{"1.14.9", "1.14.10"},
		{"1.15.0-beta.2", "1.15.0"},
	} {
		if versionOrder(pair[0], pair[1]) >= 0 || versionOrder(pair[1], pair[0]) <= 0 {
			t.Errorf("unexpected order for %v", pair)
		}
	}
	for _, value := range []string{"../0.1.0", "1.2.3-../../", "1.2.3-beta/evil"} {
		if validVersion(value) {
			t.Errorf("accepted %s", value)
		}
	}
}

func TestSubscriptionScope(t *testing.T) {
	for _, raw := range []string{"http://host/path", "https://a:secret@host/path", "https://host/path#fragment"} {
		if _, err := subscriptionURL(raw); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
	for _, raw := range []string{"::1", "127.0.0.1", "::ffff:10.0.2.2", "169.254.169.254", "100.64.1.2", "198.18.1.2"} {
		if publicAddress(netip.MustParseAddr(raw)) {
			t.Errorf("accepted non-public %s", raw)
		}
	}
	if !publicAddress(netip.MustParseAddr("1.1.1.1")) {
		t.Fatal("public address rejected")
	}
	if configDigest([]byte("x")) == configDigest([]byte("y")) {
		t.Fatal("digest is independent of the configuration")
	}
}

func TestImportSingleSubscription(t *testing.T) {
	var state State
	err := json.Unmarshal([]byte(`{
		"schemaVersion":1,"source":"https://router.test/config","hash":"active",
		"adopted":true,"updatedAt":"2026-11-30T00:00:00Z","allPorts":true
	}`), &state)
	if err != nil {
		t.Fatal(err)
	}
	state.importSource()
	state.importSource()
	active, _ := state.profile(state.ActiveProfileID)
	if len(state.Profiles) != 1 || active.ID != importedProfileID ||
		active.Address != "https://router.test/config" || active.UpdatedAt != "2026-11-30T00:00:00Z" ||
		!active.AllPorts || state.Hash != "active" || !state.Adopted || state.Source != "" {
		t.Fatalf("migration lost profile or effective state: %+v", state)
	}
}

const linuxTemplate = `{
	"inbounds": [{"type":"mixed","listen_port":1080}],
	"outbounds": [{"type":"direct","tag":"DR"}],
	"route":{"rules":[{"port":53,"action":"hijack-dns"},
		{"type":"logical","mode":"or","action":"bypass","outbound":"DR","rules":[
			{"type":"logical","mode":"and","rules":[{"network":"tcp"},{"invert":true,"port":[80,443]}]},
			{"type":"logical","mode":"and","rules":[{"network":"udp"},{"invert":true,"port":[443]}]},
			{"ip_is_private":true},{"clash_mode":"direct"}]}]}
}`

func TestPortTemplate(t *testing.T) {
	replaced, err := portsConfiguration([]byte(linuxTemplate))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(replaced), "invert") || !strings.Contains(string(replaced), `"bypass"`) ||
		!strings.Contains(string(replaced), `"hijack-dns"`) || !strings.Contains(string(replaced), `"listen_port": 1080`) {
		t.Fatalf("unexpected generated config: %s", replaced)
	}
	if _, err := portsConfiguration([]byte(strings.Replace(linuxTemplate, `"udp"`, `"tcp"`, 1))); err == nil {
		t.Fatal("accepted an incomplete port gate")
	}
}

func TestDashboard(t *testing.T) {
	const input = `{"inbounds":[{"type":"mixed","listen_port":1080}]}`
	config, err := withDashboard([]byte(input), "1.14.0")
	if err != nil {
		t.Fatal(err)
	}
	endpoints, _ := dashboards(config)
	if len(endpoints) != 1 || !strings.HasPrefix(endpoints[0].Address, "127.0.0.1:") {
		t.Fatalf("generated endpoints %v", endpoints)
	}
	if !allowedDashboardPath("/dashboard/", http.MethodPost, "/daemon.StartedService/GetVersion") ||
		allowedDashboardPath("/dashboard/", http.MethodPost, "/daemon.StartedService/TailscaleLogout") ||
		allowedDashboardPath("/dashboard/", http.MethodGet, "/api/v1/snapshot") {
		t.Fatal("incorrect dashboard route allowlist")
	}
	var transformed map[string]json.RawMessage
	json.Unmarshal(config, &transformed)
	if !strings.Contains(string(transformed["inbounds"]), "1080") {
		t.Fatal("generated dashboard changed the inbound")
	}
}

func TestDashboardProbeWaitsForResourcesAndAuthenticatedAPI(t *testing.T) {
	var pageReady, apiAuthorized atomic.Bool
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/dashboard/":
			if !pageReady.Load() {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write([]byte("<title>Dashboard</title>"))
		case "/daemon.StartedService/GetVersion":
			requests.Add(1)
			w.Header().Set("Content-Type", "application/grpc-web+proto")
			status := "grpc-status: 16\r\n"
			var reply bytes.Buffer
			if apiAuthorized.Load() && r.Header.Get("Authorization") == "Bearer test-key" {
				reply.Write([]byte{0, 0, 0, 0, 3, 10, 1, '1'})
				status = "grpc-status: 0\r\n"
			}
			reply.WriteByte(128)
			binary.Write(&reply, binary.BigEndian, uint32(len(status)))
			reply.WriteString(status)
			w.Write(reply.Bytes())
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	endpoint := dashboardEndpoint{Address: strings.TrimPrefix(server.URL, "http://"), Path: "/dashboard/", Token: "test-key", Managed: true}
	logs := []string{"sing-box[11]: ERROR service/api[0]: update dashboard: status 503"}
	status := func() map[string]any {
		return probeDashboard(context.Background(), server.Client(), endpoint, 12, logs)
	}
	if result := status(); result["state"] != "loading" || requests.Load() != 0 {
		t.Fatalf("used stale logs or connected before resources were ready: %v", result)
	}
	logs = append(logs, "sing-box[12]: INFO service/api[0]: updating dashboard from URL: https://example.test")
	if result := status(); result["state"] != "downloading" {
		t.Fatalf("missing download feedback: %v", result)
	}
	logs = append(logs, "sing-box[12]: ERROR service/api[0]: update dashboard: status 503")
	if result := status(); result["reason"] != "download" {
		t.Fatalf("missing download failure: %v", result)
	}
	pageReady.Store(true)
	if result := status(); result["reason"] != "api" {
		t.Fatalf("accepted the HTML without authentication: %v", result)
	}
	apiAuthorized.Store(true)
	if result := status(); result["state"] != "ready" || result["session"] != 12 {
		t.Fatalf("did not recover when the API became available: %v", result)
	}
}
