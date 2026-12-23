package manager

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Leovikii/sing-man/internal/configuration"
	"github.com/Leovikii/sing-man/internal/dashboard"
	"github.com/Leovikii/sing-man/internal/platform"
)

func TestCleanUpdateFiles(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"app-update-123", "core-update-123", "core-remove-123", "profiles", "cancel-dir"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"app.pending", "cancel-123"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := cleanUpdateFiles(dir); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{
		"app.pending": true, "app-update-123": true, "cancel-dir": true,
		"profiles": true, "core-update-123": false, "core-remove-123": false, "cancel-123": false,
	} {
		if _, err := os.Stat(filepath.Join(dir, name)); (err == nil) != want {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestPreferencePatch(t *testing.T) {
	isolatedMaintenance(t)
	for _, test := range []struct {
		body   string
		status int
	}{
		{`{"language":"en"}`, 200}, {`{"themeMode":"dark"}`, 200}, {`{"themeMode":null}`, 400}, {`{"colorScheme":"unknown"}`, 400}, {`{"invalid":"system"}`, 400}, {`{}`, 400}, {`{"colorScheme":"pink"}`, 200},
	} {
		res := httptest.NewRecorder()
		Manager{}.savePreferences(res, httptest.NewRequest("PUT", "/preferences", strings.NewReader(test.body)))
		if res.Code != test.status || (res.Header().Get("X-Sing-Man-Renew") == "1") != (test.status == 200) {
			t.Fatal(test.body, res.Code)
		}
	}
	cfg, err := configuration.ReadSettings(SettingsPath)
	if err != nil || cfg.Appearance != (Preferences{Theme: "dark", Language: "en", Color: "pink"}) {
		t.Fatal(cfg, err)
	}
}

func TestRenameDoesNotRequireReadableArchive(t *testing.T) {
	isolatedMaintenance(t)
	const id = "baf0f1d1-5555-4000-8000-000000000002"
	state := State{Schema: 1, Overrides: true, Profiles: []profile{{ID: id, Source: "local", Name: "local"}}}
	if err := commitProfileCache(id, profileCache{Raw: []byte("{}")}, state); err != nil {
		t.Fatal(err)
	}
	stale := "stale"
	rename := Command{Kind: "saveProfile", ID: id, Source: "local", Name: "renamed", ExpectedRevision: &stale}
	if err := rename.prepareSubscription(t.Context()); err == nil || !strings.Contains(err.Error(), "changed outside") {
		t.Fatal("accepted stale rename", err)
	}
	if err := os.Chmod(filepath.Join(ConfigDir, "profiles", id+".json"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := ProfileContent(id); err == nil {
		t.Fatal("read unsafe archive")
	}
	cmd := Command{Kind: "saveProfile", ID: id, Source: "local", Name: "renamed"}
	if err := cmd.prepareSubscription(t.Context()); err != nil {
		t.Fatal(err)
	}
	if cmd.prepared.Validate || cmd.prepared.Target.Name != "renamed" {
		t.Fatal("rename touched content")
	}
}

func TestPanelTargetCacheRevalidatesExpiredAndReplacedProcesses(t *testing.T) {
	var cache panelTargetCache
	defer cache.invalidate(nil)
	pid := os.Getpid()
	start := processStart(pid)
	if start == "" {
		t.Fatal("cannot identify test process")
	}
	calls := 0
	endpoint := dashboard.Endpoint{Address: "127.0.0.1:9090"}
	resolve := func(context.Context) (int, string, dashboard.Endpoint) {
		calls++
		return pid, start, endpoint
	}
	first := cache.get(t.Context(), resolve)
	if first == nil || cache.get(t.Context(), resolve) != first || calls != 1 {
		t.Fatal("consecutive requests did not reuse the verified target")
	}
	cache.expires = time.Now().Add(-time.Second)
	if cache.get(t.Context(), resolve) != first || calls != 2 {
		t.Fatal("expiry did not refresh the target and keep its verified transport")
	}
	cache.target.start = "other-process"
	second := cache.get(t.Context(), resolve)
	if second == nil || second == first || calls != 3 {
		t.Fatal("a reused PID kept the old target")
	}
	cache.invalidate(first)
	if cache.get(t.Context(), resolve) != second || calls != 3 {
		t.Fatal("an obsolete proxy failure invalidated the replacement")
	}
	cache.invalidate(nil)
	if cache.get(t.Context(), resolve) == second || calls != 4 {
		t.Fatal("configuration invalidation did not force verification")
	}
}

func TestRemovingActiveConfigDisablesStandaloneCoreBoot(t *testing.T) {
	config := []byte(`{"route":{}}`)
	core := platform.Core{Config: "/etc/sing-box/config.json", Version: "1.14.8", Boot: true}
	undo, boot, err := prepareConfigurationRemoval(core, State{Hash: configDigest(config)}, config)
	if err != nil || boot == nil || boot.Enabled || !bytes.Equal(undo.Content, config) {
		t.Fatalf("standalone removal lost its config backup or boot change: %+v, %+v, %v", undo, boot, err)
	}
}

func TestExternalConfigurationRequiresCapturedOriginal(t *testing.T) {
	previous := coreOriginPath
	defer func() { coreOriginPath = previous }()
	coreOriginPath = filepath.Join(t.TempDir(), "origin.json")
	const path = "/etc/sing-box/config.json"
	for _, raw := range []string{`{}`, `{"inbounds":[]}`, `{"inbounds":[{"type":"mixed"}]}`} {
		data := []byte(raw)
		saved, err := json.Marshal(coreOrigin{Path: path, Content: data})
		if err != nil || os.WriteFile(coreOriginPath, saved, 0600) != nil {
			t.Fatal("write origin", err)
		}
		if externalConfig(path, data) != strings.Contains(raw, "mixed") || externalConfig(path+".other", data) || externalConfig(path, append(data, ' ')) {
			t.Fatal(raw)
		}
	}
}

func TestUnappliedProfileDoesNotOwnSystemConfig(t *testing.T) {
	isolatedMaintenance(t)
	id := "00000000-0000-4000-8000-000000000001"
	state := State{Schema: 1, ActiveProfileID: id, Profiles: []profile{{ID: id, Source: "local"}}}
	core := platform.Core{Version: "fixture", Boot: true, Config: filepath.Join(StateDir, "external.json")}
	raw := []byte(`{"route":{}}`)
	if err := os.WriteFile(core.Config, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err := commitProfileCache(id, profileCache{Raw: raw}, state); err != nil {
		t.Fatal(err)
	}
	if err := (Manager{}).manageProfile(t.Context(), state, core, command{Kind: "removeProfile", ID: id}); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(core.Config); err != nil || !bytes.Equal(data, raw) {
		t.Fatal("external config changed", err)
	}
	if next, err := readState(); err != nil || next.ActiveProfileID != "" || len(next.Profiles) != 0 {
		t.Fatal(next, err)
	}
}

func TestRestoreCoreConfigurationAfterPackageRemoval(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("requires a root-owned configuration directory")
	}
	// OpenWrt links /run into /tmp, which the configuration guard rejects.
	root, err := os.MkdirTemp("/root", "sing-man-config-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	dir := filepath.Join(root, "removed-by-package")
	path := filepath.Join(dir, "nested", "config.json")
	if err := restoreCoreConfiguration(path, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(dir); !os.IsNotExist(err) {
		t.Fatalf("empty backup should leave the directory absent: %v", err)
	}
	want := []byte(`{"route":{}}`)
	if err := restoreCoreConfiguration(path, want); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, want) {
		t.Fatalf("restored configuration = %q, %v", got, err)
	}
	link := filepath.Join(root, "linked")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	for _, content := range [][]byte{nil, want} {
		if err := restoreCoreConfiguration(filepath.Join(link, "missing", "config.json"), content); err == nil {
			t.Fatal("rollback accepted a symlinked ancestor")
		}
	}
}

func TestReinstallRestoresRetainedCoreBoot(t *testing.T) {
	fresh := State{}
	if boot := reinstalledCoreBoot(&fresh, false); boot != nil || fresh.Boot == nil || !*fresh.Boot || !fresh.Delayed {
		t.Fatal(fresh)
	}
	if enabled, delayed := fresh.Startup(false, false); !enabled || !delayed {
		t.Fatal("pending preference", fresh)
	}
	if boot := reinstalledCoreBoot(&fresh, true); boot != nil {
		t.Fatal("placeholder enabled boot", boot)
	}
	fresh.Delayed = false
	if fresh.startupDelayForChange(false, false, true, nil) {
		t.Fatal("lost immediate startup preference")
	}
	if boot := reinstalledCoreBoot(&State{}, true); boot == nil || !boot.Enabled || !boot.Delayed {
		t.Fatal(boot)
	}
	off := false
	if boot := reinstalledCoreBoot(&State{Boot: &off}, true); boot == nil || boot.Enabled {
		t.Fatal(boot)
	}
	enabled := true
	state := State{Boot: &enabled, Delayed: true}
	if boot := reinstalledCoreBoot(&state, true); boot == nil || !boot.Enabled || !boot.Delayed || state.ProfileRequired {
		t.Fatalf("retained configuration did not restore delayed boot: %+v, %+v", state, boot)
	}
	if boot := reinstalledCoreBoot(&state, false); boot != nil || !state.ProfileRequired {
		t.Fatalf("missing configuration was allowed to boot: %+v, %+v", state, boot)
	}
}

func TestStartupDelayUsesObservedBootMode(t *testing.T) {
	for _, test := range []struct {
		name                             string
		stored, nativeBoot, helper, want bool
	}{
		{"remember delay while startup is off", true, false, false, true},
		{"native startup overrides saved delay", true, true, false, false},
		{"active delay overrides saved immediate startup", false, false, true, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, got := (State{Delayed: test.stored}).Startup(test.nativeBoot, test.helper); got != test.want {
				t.Fatalf("StartupDelay = %v, want %v", got, test.want)
			}
		})
	}
}

func TestStartupDelayDefaultsOnlyWhenEnabling(t *testing.T) {
	noDelay := false
	for _, row := range []struct {
		name                      string
		saved, native, helper, on bool
		explicit                  *bool
		want                      bool
	}{
		{"newly enabled", false, false, false, true, nil, true},
		{"already immediate despite saved delay", true, true, false, true, nil, false},
		{"already delayed", false, false, true, true, nil, true},
		{"explicit immediate despite saved delay", true, false, false, true, &noDelay, false},
		{"turn delay off independently", true, false, true, true, &noDelay, false},
		{"stays disabled", false, false, false, false, nil, false},
		{"stays disabled with saved delay", true, false, false, false, nil, true},
		{"disable immediate startup", true, true, false, false, nil, false},
		{"disable delayed startup", false, false, true, false, nil, true},
	} {
		t.Run(row.name, func(t *testing.T) {
			if got := (State{Delayed: row.saved}).startupDelayForChange(row.native, row.helper, row.on, row.explicit); got != row.want {
				t.Fatalf("startupDelayForChange = %v, want %v", got, row.want)
			}
		})
	}
}

func TestCoreProbe(t *testing.T) {
	for args, want := range map[string]bool{
		"version\x00": true, "check\x00-c\x00/tmp/config.json\x00-D\x00/tmp\x00": true,
		"run\x00": false, "version": false, "version\x00run\x00": false, "check\x00": false,
		"-D\x00/tmp\x00run\x00": false, "": false,
	} {
		if coreProbe([]byte(platform.Binary+"\x00"+args)) != want {
			t.Errorf("unexpected classification for %q", args)
		}
	}
}

func TestGlobalDownloadAccelerationPersistence(t *testing.T) {
	isolatedMaintenance(t)
	if !readUpdate("core").Accelerate || !readUpdate("app").Accelerate {
		t.Fatal("acceleration was disabled by default")
	}
	if err := setUpdate("app", updateState{State: "available", Version: "2.0.0", CheckedAt: 123}); err != nil {
		t.Fatal(err)
	}
	if err := setUpdateOption("accelerate", true); err != nil {
		t.Fatal(err)
	}
	if job := readUpdate("app"); !job.Accelerate || job.Version != "2.0.0" || job.CheckedAt != 123 || job.State != "available" {
		t.Fatalf("acceleration cleared the update: %+v", job)
	}
	if err := setUpdateOption("core", true); err != nil {
		t.Fatal(err)
	}
	off := false
	if err := (Manager{}).mutate(t.Context(), command{Kind: "setAccelerate", Accelerate: &off}); err != nil {
		t.Fatal(err)
	}
	if err := setUpdate("core", updateState{State: "checkError"}); err != nil {
		t.Fatal(err)
	}
	if job := readUpdate("core"); job.Accelerate || readUpdate("app").Accelerate || !job.Preview || job.State != "idle" || job.Version != "" {
		t.Fatalf("unexpected persisted download options: %+v", job)
	}
	if err := SaveCLIMode(CLIMode{WebUI: true}); err != nil {
		t.Fatal(err)
	}
	if err := SavePreferences(Preferences{Theme: "dark", Language: "zh-Hans", Color: "blue"}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(updatePath("core")); err != nil {
		t.Fatal(err)
	}
	if cfg, err := configuration.ReadSettings(SettingsPath); err != nil || cfg.Updates.Accelerate || !cfg.Updates.CorePreview || cfg.Appearance.Language != "zh-Hans" || !cfg.Linux.WebUI {
		t.Fatal("lost preferences", err)
	}
	if job := readUpdate("core"); job.Accelerate || readUpdate("app").Accelerate || !job.Preview {
		t.Fatal("preferences depend on temporary job data")
	}
	if err := setUpdate("app", updateState{State: "updating", ID: "test"}); err != nil {
		t.Fatal(err)
	}
	if err := setUpdateOption("accelerate", true); err != nil {
		t.Fatal(err)
	}
	if readUpdate("app").Accelerate {
		t.Fatal("in-flight job changed connection")
	}
	if err := setUpdate("app", updateState{State: "installError"}); err != nil {
		t.Fatal(err)
	}
	if !readUpdate("core").Accelerate || !readUpdate("app").Accelerate || readUpdate("app").State != "installError" {
		t.Fatal("acceleration did not persist when re-enabled")
	}
}

func TestSubscriptionScope(t *testing.T) {
	for _, raw := range []string{"http://host/path", "https://a:secret@host/path", "https://host/path#fragment"} {
		if _, err := configuration.SubscriptionURL(raw); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
	for _, raw := range []string{"::1", "127.0.0.1", "::ffff:10.0.2.2", "169.254.169.254", "100.64.1.2", "198.18.1.2", "0.1.2.3", "192.0.2.1", "64:ff9b::", "2001:db8::1"} {
		if configuration.PublicSubscriptionAddress(netip.MustParseAddr(raw)) {
			t.Errorf("accepted non-public %s", raw)
		}
	}
	if !configuration.PublicSubscriptionAddress(netip.MustParseAddr("1.1.1.1")) {
		t.Fatal("public address rejected")
	}
	if configDigest([]byte("x")) == configDigest([]byte("y")) {
		t.Fatal("digest is independent of the configuration")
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
	replaced, err := configuration.WithoutPortLimits([]byte(linuxTemplate), false)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(replaced), "invert") || !strings.Contains(string(replaced), `"bypass"`) ||
		!strings.Contains(string(replaced), `"hijack-dns"`) || !strings.Contains(string(replaced), `"listen_port": 1080`) {
		t.Fatalf("unexpected generated config: %s", replaced)
	}
	single := strings.Replace(linuxTemplate, `{"type":"logical","mode":"and","rules":[{"network":"udp"},{"invert":true,"port":[443]}]},`, "", 1)
	if result, err := configuration.WithoutPortLimits([]byte(single), false); err != nil || strings.Contains(string(result), `"network"`) {
		t.Fatalf("single TCP gate was not removed: %s, %v", result, err)
	}
	if _, err := configuration.WithoutPortLimits([]byte(strings.ReplaceAll(linuxTemplate, `"DR"`, `"\u0044R"`)), false); err != nil {
		t.Fatalf("escaped route tag was rejected: %v", err)
	}
}

func TestDashboard(t *testing.T) {
	const input = `{"inbounds":[{"type":"mixed","listen_port":1080}]}`
	config, _, _, err := configuration.PrepareDashboard([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	endpoints, _ := dashboard.Endpoints(config)
	if len(endpoints) != 1 || !strings.HasPrefix(endpoints[0].Address, "127.0.0.1:") {
		t.Fatalf("generated endpoints %v", endpoints)
	}
	if !dashboard.AllowedPath("/dashboard/", http.MethodPost, "/daemon.StartedService/GetVersion") ||
		dashboard.AllowedPath("/dashboard/", http.MethodPost, "/daemon.StartedService/TailscaleLogout") ||
		dashboard.AllowedPath("/dashboard/", http.MethodGet, "/api/v1/snapshot") {
		t.Fatal("incorrect dashboard route allowlist")
	}
	for _, route := range []string{"/ui/assets/main.js", "/ui/", "/providers"} {
		request := httptest.NewRequest(http.MethodGet, route, nil)
		if !dashboard.ValidRequestPath(request.URL) || !dashboard.AllowedPath("/ui/", request.Method, request.URL.Path) {
			t.Errorf("valid dashboard route rejected: %s", route)
		}
	}
	request := httptest.NewRequest(http.MethodGet, "/ui//assets/main.js", nil)
	if dashboard.ValidRequestPath(request.URL) || dashboard.AllowedPath("/ui/", request.Method, request.URL.Path) {
		t.Fatal("noncanonical dashboard route was accepted")
	}
	var transformed map[string]json.RawMessage
	json.Unmarshal(config, &transformed)
	if !strings.Contains(string(transformed["inbounds"]), "1080") {
		t.Fatal("generated dashboard changed the inbound")
	}
}

func TestDashboardListenerAddresses(t *testing.T) {
	for _, test := range []struct{ listen, dial string }{
		{"127.0.0.1:9090", "127.0.0.1:9090"},
		{"127.0.0.2:9090", ""},
		{"127.0.0.1:0", ""},
		{"0.0.0.0:9090", ""},
		{"[::]:9090", ""},
		{"[::1]:9090", ""},
		{"[::ffff:127.0.0.1]:9090", ""},
		{"localhost:9090", ""},
		{":9090", ""},
		{"192.168.1.1:9090", ""},
		{"203.0.113.1:9090", ""},
		{"example.test:9090", ""},
	} {
		endpoint, ok := dashboard.ParseEndpoint(test.listen, "/dashboard/", "")
		if ok != (test.dial != "") || endpoint.Address != test.dial {
			t.Errorf("listen %q: got %q, want %q", test.listen, endpoint.Address, test.dial)
		}
	}
	config := []byte(`{"services":[{"type":"api","listen":"127.0.0.1","listen_port":9090,"dashboard":true}],"experimental":{"clash_api":{"external_controller":"127.0.0.1:9191","external_ui":"ui"}}}`)
	endpoints, _ := dashboard.Endpoints(config)
	if len(endpoints) != 2 || endpoints[0].Address != "127.0.0.1:9090" || endpoints[1].Address != "127.0.0.1:9191" {
		t.Fatalf("unexpected dashboard endpoints: %+v", endpoints)
	}
	if endpoints, _ := dashboard.Endpoints(bytes.ReplaceAll(config, []byte("127.0.0.1"), []byte("0.0.0.0"))); len(endpoints) != 0 {
		t.Fatalf("accepted wildcard dashboard endpoints: %+v", endpoints)
	}
}

func TestDashboardListenerOwnership(t *testing.T) {
	wildcard := "0: 00000000:2382 00000000:0000 0A 0 0 0 0 0 123\n"
	listener := fmt.Sprintf("1: %08X:2382 00000000:0000 0A 0 0 0 0 0 123\n", binary.NativeEndian.Uint32([]byte{127, 0, 0, 1}))
	competing := strings.Replace(listener, " 123\n", " 456\n", 1)
	for _, test := range []struct {
		rows  string
		owned bool
	}{
		{wildcard, false},
		{listener, true},
		{competing, false},
		{listener + competing, false},
	} {
		if owned := dashboardListener(strings.NewReader(test.rows), map[string]bool{"123": true}, 9090); owned != test.owned {
			t.Errorf("%q: ownership %v, want %v", test.rows, owned, test.owned)
		}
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
			status := "grpc-status: 16\n"
			var reply bytes.Buffer
			if apiAuthorized.Load() && r.Header.Get("Authorization") == "Bearer test-key" {
				reply.Write([]byte{0, 0, 0, 0, 3, 10, 1, '1'})
				status = "grpc-status: 0\n"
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
	endpoint := dashboard.Endpoint{Address: strings.TrimPrefix(server.URL, "http://"), Path: "/dashboard/", Token: "test-key", LogTag: "0"}
	logs := []string{"sing-box[11]: ERROR service/api[0]: update dashboard: status 503"}
	logs = append(logs, "sing-box[12]: ERROR service/api[other]: update dashboard: status 503")
	status := func() map[string]any {
		return dashboard.Probe(context.Background(), server.Client(), endpoint, 12, logs)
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
	if result := status(); result["reason"] != "download" {
		t.Fatalf("a HTML directory listing must not hide the download failure: %v", result)
	}
	logs = append(logs, "sing-box[12]: INFO service/api[0]: dashboard: updated")
	if result := status(); result["reason"] != "api" {
		t.Fatalf("accepted the HTML without authentication: %v", result)
	}
	apiAuthorized.Store(true)
	if result := status(); result["state"] != "ready" || result["session"] != 12 {
		t.Fatalf("did not recover when the API became available: %v", result)
	}
}

func TestDashboardWaitFollowsCoreSession(t *testing.T) {
	wait := &dashboard.Wait{}
	start := time.Unix(100, 0)
	for _, test := range []struct {
		pid     int
		elapsed time.Duration
		probe   string
		state   string
		reason  string
	}{
		{12, 0, "pending", "loading", ""},
		{12, time.Second, "loading", "loading", ""},
		{12, time.Minute, "downloading", "downloading", ""},
		{12, 2 * time.Minute, "downloading", "unavailable", "timeout"},
		{12, 3 * time.Minute, "ready", "ready", ""},
		{13, 4 * time.Minute, "pending", "loading", ""},
		{13, 4*time.Minute + 30*time.Second, "pending", "unavailable", "timeout"},
		{13, 5 * time.Minute, "ready", "ready", ""},
		{13, 6 * time.Minute, "unavailable", "unavailable", ""},
	} {
		result := wait.Progress(test.pid, start.Add(test.elapsed), map[string]any{"state": test.probe})
		reason, _ := result["reason"].(string)
		if result["state"] != test.state || reason != test.reason {
			t.Fatalf("PID %d, %s, %s: got %v, want %s %s", test.pid, test.elapsed, test.probe, result, test.state, test.reason)
		}
	}
}

func TestClashDashboardDownloadsBeforeListening(t *testing.T) {
	const config = `{"experimental":{"clash_api":{"external_controller":"127.0.0.1:9090","external_ui":"ui"}}}`
	endpoints, _ := dashboard.Endpoints([]byte(config))
	if len(endpoints) != 1 {
		t.Fatal("missing Clash endpoint")
	}
	logs := []string{"sing-box[14]: ERROR clash-api: download external ui error: old", "sing-box[15]: INFO clash-api: downloading external ui using outbound/direct[DR]"}
	if result := dashboard.Preparing(endpoints[0], 15, logs); result["state"] != "downloading" {
		t.Fatalf("Clash download was not detected before its listener was ready: %v", result)
	}
	logs = append(logs, "sing-box[15]: ERROR clash-api: download external ui error: download external ui failed: 503")
	if result := dashboard.Preparing(endpoints[0], 15, logs); result["reason"] != "download" {
		t.Fatalf("failed Clash download was not detected: %v", result)
	}
}
func TestOverrideDefaultAndExplicitPreference(t *testing.T) {
	path := filepath.Join(t.TempDir(), "device.json")
	state, err := readStateFile(path)
	if err != nil || !state.Overrides {
		t.Fatalf("expected an enabled default: %+v, %v", state, err)
	}
	for _, enabled := range []bool{false, true} {
		state.Overrides = enabled
		data, err := json.Marshal(state)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		loaded, err := readStateFile(path)
		if err != nil || loaded.Overrides != enabled {
			t.Fatalf("preference changed after reload: %+v, %v", loaded, err)
		}
	}
}

func TestUnknownDeviceSchemaIsNotMigrated(t *testing.T) {
	isolatedMaintenance(t)
	path := filepath.Join(StateDir, "device.json")
	for _, raw := range []string{`{}`, `{"schemaVersion":2}`} {
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := readState(); err == nil {
			t.Fatal("accepted unknown device schema", raw)
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != raw {
			t.Fatal("changed device state", err)
		}
	}
}

func TestOfflineRenameWritesOnlyIndex(t *testing.T) {
	isolatedMaintenance(t)
	const id = "baf0f1d1-5555-4000-8000-000000000001"
	p := profile{ID: id, Source: "nodes", Name: "Travel", Address: "https://example.org/", UpdatedAt: "2026-12-16T00:00:00Z"}
	if err := (configuration.ProfileIndex{Active: id, Profiles: []profile{p}}).Save(ConfigDir); err != nil {
		t.Fatal(err)
	}
	input := Command{Kind: "saveProfile", ID: id, Source: p.Source, Name: "Home", Address: p.Address}
	if err := (Manager{}).run(t.Context(), input); err != nil {
		t.Fatal(err)
	}
	state, err := readState()
	if err != nil || state.ActiveProfileID != id || len(state.Profiles) != 1 || state.Profiles[0].Name != "Home" || state.Profiles[0].UpdatedAt != p.UpdatedAt {
		t.Fatal("unexpected rename result", err)
	}
	if fileExists(SettingsPath) || fileExists(filepath.Join(StateDir, "device.json")) {
		t.Fatal("rename wrote unrelated state")
	}
}

func TestInactiveProfileCreatesStateDir(t *testing.T) {
	isolatedMaintenance(t)
	const id = "baf0f1d1-5555-4000-8000-000000000001"
	state := State{Schema: 1, Profiles: []profile{{ID: id, Source: "local", Name: "local"}}}
	cache := profileCache{Raw: []byte("{}")}
	if err := saveProfileCache(id, cache); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(StateDir); err != nil {
		t.Fatal(err)
	}
	if err := replaceProfileCache(t.Context(), state, state, id, cache, []byte("{ }")); err != nil {
		t.Fatal(err)
	}
	if raw, err := ProfileContent(id); err != nil || string(raw) != "{ }" || fileExists(configTransaction) {
		t.Fatal("profile transaction incomplete", err)
	}
}

func TestProfileConflictAndRemovalRecovery(t *testing.T) {
	isolatedMaintenance(t)
	const id = "baf0f1d1-5555-4000-8000-000000000001"
	state := State{Schema: 1, Overrides: true, Profiles: []profile{{ID: id, Source: "local", Name: "local"}}}
	cache := profileCache{Raw: []byte("{}")}
	if err := commitProfileCache(id, cache, state); err != nil {
		t.Fatal(err)
	}
	input := Command{prepared: &configuration.ProfileChange{}, baseDigest: configDigest(cache.Raw)}
	if _, err := input.targetCache(id); err != nil {
		t.Fatal(err)
	}
	if err := configuration.WriteProfile(ConfigDir, id, []byte("edited")); err != nil {
		t.Fatal(err)
	}
	if _, err := input.targetCache(id); err == nil {
		t.Fatal("download accepted concurrent edit")
	}
	edit := Command{Kind: "saveProfile", ID: id, Source: "local", Content: "{}", Name: "local", ExpectedRevision: &input.baseDigest}
	if err := edit.prepareSubscription(t.Context()); err == nil || !strings.Contains(err.Error(), "changed outside") {
		t.Fatal("stale editor accepted", err)
	}
	if err := replaceProfileCache(t.Context(), state, State{}, id, cache, nil); err == nil {
		t.Fatal("removed concurrent edit")
	}
	// Simulate interruption after removing the archive, before updating the index.
	undo, err := json.Marshal(configurationUndo{State: state, ProfileID: id, Old: cache})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configTransaction, undo, 0600); err != nil {
		t.Fatal(err)
	}
	if err := configuration.WriteProfile(ConfigDir, id, nil); err != nil {
		t.Fatal(err)
	}
	if err := recoverConfiguration(t.Context()); err != nil {
		t.Fatal(err)
	}
	if raw, err := ProfileContent(id); err != nil || !bytes.Equal(raw, cache.Raw) {
		t.Fatal("archive not restored", err)
	}
	if err := (Manager{}).manageProfile(t.Context(), state, platform.Core{}, Command{Kind: "removeProfile", ID: id}); err != nil {
		t.Fatal(err)
	}
	if next, err := readState(); err != nil || len(next.Profiles) != 0 {
		t.Fatal("index not cleared", err)
	}
	if raw, err := ProfileContent(id); err != nil || raw != nil {
		t.Fatal("archive not removed", err)
	}
}

func TestRefuseSharedWorkDir(t *testing.T) {
	for _, target := range []string{"data", "", t.TempDir()} {
		if err := resetDirectory(t.Context(), target); err == nil || err.Error() != "unknown directory" {
			t.Fatal(target, err)
		}
	}
	if err := checkResetPath("/proc"); err == nil {
		t.Fatal("accepted mount point")
	}
	if err := resetWork(platform.Core{WorkDir: "/var/lib/sing-box", Config: "/var/lib/sing-box/config.json"}); err == nil {
		t.Fatal("accepted configuration inside work directory")
	}
	dir := t.TempDir()
	if err := resetWork(platform.Core{WorkDir: dir}); err == nil {
		t.Fatal("accepted shared path")
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Fatal(err)
	}
	if err := checkResetPath(link); err == nil {
		t.Fatal("accepted linked path")
	}
}

func TestDraftPreviewDoesNotWrite(t *testing.T) {
	isolatedMaintenance(t)
	request := httptest.NewRequest("POST", "/configuration", strings.NewReader(`{"source":"local","content":"{}"}`))
	response := httptest.NewRecorder()
	Manager{}.Handler().ServeHTTP(response, request)
	if response.Code != 200 || response.Header().Get("Cache-Control") != "no-store" || !strings.Contains(response.Body.String(), `"content":"{}"`) {
		t.Fatalf("%d %s", response.Code, response.Body.String())
	}
	for _, dir := range []string{ConfigDir, StateDir} {
		if entries, err := os.ReadDir(dir); err != nil || len(entries) > 0 {
			t.Fatalf("preview wrote %v: %v", entries, err)
		}
	}
}

func TestMissingLinuxSettings(t *testing.T) {
	isolatedMaintenance(t)
	if err := saveState(State{Schema: 1, Delayed: true, Overrides: true}); err != nil {
		t.Fatal(err)
	}
	s, err := readState()
	if err != nil || !s.Delayed {
		t.Fatal(s, err)
	}
}
func TestPanelInvalidationDuringResolution(t *testing.T) {
	var cache panelTargetCache
	start := processStart(os.Getpid())
	done := make(chan struct{})
	go func() {
		defer close(done)
		if target := cache.get(t.Context(), func(context.Context) (int, string, dashboard.Endpoint) {
			cache.invalidate(nil)
			return os.Getpid(), start, dashboard.Endpoint{}
		}); target != nil {
			t.Error("stale target")
		}
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("resolution held mutex")
	}
	target := cache.get(t.Context(), func(context.Context) (int, string, dashboard.Endpoint) {
		return os.Getpid(), start, dashboard.Endpoint{}
	})
	target.proxy.ErrorHandler(httptest.NewRecorder(), nil, context.Canceled)
	if cache.target != target {
		t.Fatal("cancellation invalidated proxy")
	}
}

func TestSnapshotLogs(t *testing.T) {
	for _, tc := range []struct {
		lines []string
		want  string
	}{
		{nil, "[]"},
		{[]string{"WARN one", "", "ERROR two"}, `[{"time":"","level":"WARN","message":{"text":"WARN one"}},{"time":"","level":"ERROR","message":{"text":"ERROR two"}}]`},
	} {
		if got, err := json.Marshal(snapshotLogs(tc.lines)); err != nil || string(got) != tc.want {
			t.Fatalf("%s: %v", got, err)
		}
	}
}

func TestConcurrentRename(t *testing.T) {
	isolatedMaintenance(t)
	p := profile{ID: "baf0f1d1-5555-4000-8000-000000000002", Source: "local", Name: "one"}
	other := profile{ID: "baf0f1d1-5555-4000-8000-000000000003", Source: "local", Name: "two"}
	idx := configuration.ProfileIndex{Profiles: []profile{p, other}}
	if err := idx.Save(ConfigDir); err != nil {
		t.Fatal(err)
	}
	cmd := Command{Kind: "saveProfile", ID: p.ID, Name: "new", Source: p.Source, ExpectedProfile: p.Metadata()}
	if err := cmd.prepareSubscription(t.Context()); err != nil {
		t.Fatal(err)
	}
	idx.Profiles[1].Name = "independent"
	if err := idx.Save(ConfigDir); err != nil {
		t.Fatal(err)
	}
	if err := (Manager{}).mutate(t.Context(), cmd); err != nil {
		t.Fatal(err)
	}
	got, err := configuration.ReadIndex(ConfigDir)
	if err != nil || got.Profiles[0].Name != "new" || got.Profiles[1].Name != "independent" {
		t.Fatal(got, err)
	}
	if err := cmd.prepareSubscription(t.Context()); err == nil {
		t.Fatal("accepted stale form")
	}
}
