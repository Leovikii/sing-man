package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Leovikii/sing-man/internal/dashboard"
	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func TestDownloadProgressNotifiesWindowsHost(t *testing.T) {
	for _, target := range []string{"core", "app"} {
		t.Run(target, func(t *testing.T) {
			b := Backend{updates: make(map[string]map[string]any)}
			var reported []int
			b.refreshTray = func() { reported = append(reported, b.updates[target]["progress"].(int)) }
			progress := b.downloadReporter(target, "1.2.3", 100)
			progress.Write(make([]byte, 10))
			progress.Write(make([]byte, 10))
			progress.Write(make([]byte, 80))
			if !slices.Equal(reported, []int{10, 99}) {
				t.Fatalf("download notifications = %v", reported)
			}
			b.setUpdate(target, "updating", "1.2.3", "", 100)
			if !slices.Equal(reported, []int{10, 99, 100}) {
				t.Fatalf("notifications with installation stage = %v", reported)
			}
		})
	}
}

func TestUninstallRecognizesMalformedProxyBackup(t *testing.T) {
	backend := Backend{dir: t.TempDir()}
	if err := backend.restoreProxy(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(backend.dir, "proxy.json"), []byte(`{"owned":`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := backend.restoreProxy(); !errors.Is(err, errSavedProxy) {
		t.Fatalf("restoreProxy returned %v, want corrupt backup indication", err)
	}
}

func TestDashboardAddressPersistsAndConfiguredLoopbackConnectsDirectly(t *testing.T) {
	dir := t.TempDir()
	first := Backend{dir: dir}
	if err := first.startDashboardHost(); err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(first.panelHost)
	response, err := http.Get("http://127.0.0.1:" + port)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if err := first.panel.Close(); err != nil {
		t.Fatal(err)
	}
	second := Backend{dir: dir}
	if err := second.startDashboardHost(); err != nil {
		t.Fatal(err)
	}
	defer second.panel.Close()
	if first.panelHost != second.panelHost {
		t.Fatal("the proxy origin must persist while its connection credential rotates")
	}
	configured := dashboard.Endpoint{Address: "127.0.0.1:9090", Path: "/ui/"}
	if got := second.panelURL(configured, "core-instance"); got != "http://127.0.0.1:9090/ui/" {
		t.Fatalf("configured panel uses %q", got)
	}
	configured.LogTag = dashboard.ManagedTag
	if got := second.panelURL(configured, "core-instance"); !strings.HasPrefix(got, "http://"+second.panelHost+"/connect/") || got == second.panelURL(configured, "core-instance") {
		t.Fatalf("managed panel uses %q", got)
	}
}

func TestWindowIPCShowAndExit(t *testing.T) {
	user, err := sessionUser()
	if err != nil {
		t.Fatal(err)
	}
	attributes, err := windowIPCAttributes(user)
	if err != nil {
		t.Fatal(err)
	}
	instance := user + "-test-" + newID()
	shown, exited := make(chan struct{}, 1), make(chan struct{}, 1)
	stop, err := monitorWindow(instance, attributes, func() { shown <- struct{}{} }, func() { exited <- struct{}{} })
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	name, _ := windows.UTF16PtrFromString(`Local\SingMan-` + instance)
	lock, err := windows.CreateMutex(attributes, false, name)
	if lock == 0 {
		t.Fatal(err)
	}
	defer windows.CloseHandle(lock)
	for _, event := range []struct {
		name     string
		response <-chan struct{}
	}{{"show", shown}, {"exit", exited}} {
		signalWindow(instance, event.name)
		select {
		case <-event.response:
		case <-time.After(time.Second):
			t.Fatalf("missing window event %s", event.name)
		}
	}
}

func TestSmartConnectionUsesDirectAndBaselineResults(t *testing.T) {
	for _, test := range []struct {
		name             string
		google, baseline int
		want             string
	}{
		{"direct", 204, 200, "standby"},
		{"baseline", 503, 200, ""},
		{"unverified", 503, 503, "networkUnverified"},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/direct" {
					w.WriteHeader(test.google)
					return
				}
				if r.URL.Path == "/microsoft" {
					w.WriteHeader(test.baseline)
					fmt.Fprint(w, "Microsoft Connect Test")
					return
				}
				w.WriteHeader(503)
			}))
			defer server.Close()
			probes := [3]connectionProbe{{server.URL + "/direct", 204, ""}, {server.URL + "/microsoft", 200, "Microsoft Connect Test"}, {server.URL + "/apple", 200, "<body>success</body>"}}
			if got := detectConnection(context.Background(), server.Client(), probes); got != test.want {
				t.Fatalf("decision = %q, want %q", got, test.want)
			}
		})
	}
}

func TestFitDesktopBounds(t *testing.T) {
	screen := &application.Screen{ID: "main", WorkArea: application.Rect{X: 40, Y: 20, Width: 800, Height: 600}}
	placement := windowPlacement{Screen: "main", Bounds: application.Rect{X: 1000, Y: -20, Width: 600, Height: 500}}
	if got, want := fitWindowBounds(placement, screen), (application.Rect{X: 240, Y: 20, Width: 600, Height: 500}); got != want {
		t.Fatalf("clamped bounds = %+v, want %+v", got, want)
	}
	placement.Screen = "removed"
	if got, want := fitWindowBounds(placement, screen), (application.Rect{X: 140, Y: 70, Width: 600, Height: 500}); got != want {
		t.Fatalf("fallback bounds = %+v, want %+v", got, want)
	}
}

func TestWindowsListenerOwnership(t *testing.T) {
	data := make([]byte, 4+24)
	binary.LittleEndian.PutUint32(data, 1)
	row := data[4:]
	binary.LittleEndian.PutUint32(row, 2)
	copy(row[4:8], []byte{127, 0, 0, 1})
	binary.BigEndian.PutUint16(row[8:], 9090)
	binary.LittleEndian.PutUint32(row[20:], 1234)
	loopback := netip.MustParseAddr("127.0.0.1")
	if !matchesWindowsListener(data, 24, loopback, 9090, 1234) || matchesWindowsListener(data, 24, loopback, 9090, 5678) ||
		matchesWindowsListener(data, 24, loopback, 9091, 1234) {
		t.Fatal("Windows TCP table did not distinguish its owner and port")
	}
}

func TestWindowsDualStackListenerOwnership(t *testing.T) {
	listener, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	address := fmt.Sprintf("127.0.0.1:%d", listener.Addr().(*net.TCPAddr).Port)
	connection, err := net.DialTimeout("tcp4", address, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	if !ownsWindowsListener(os.Getpid(), address) {
		t.Fatal("the IPv4 loopback address did not resolve to the dual-stack listener owner")
	}
}

func TestDesktopLocalProfile(t *testing.T) {
	dir := t.TempDir()
	b, err := newBackend(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.shutdown)
	raw := "{\n  \"inbounds\": [],\n  \"outbounds\": [{ \"type\": \"direct\" }]\n}\n"
	input := Command{Kind: "saveProfile", Name: "Local profile", Content: raw, RequestID: "baf0f1d1-5555-4000-8000-000000000001"}
	for range 2 {
		if result, err := b.Execute(input); err != nil || result["notice"] != nil {
			t.Fatalf("save local profile: %v %v", result, err)
		}
	}
	next, err := newBackend(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(next.shutdown)
	if len(next.state.Profiles) != 1 || !bytes.Equal(next.state.Profiles[0].Raw, []byte(raw)) {
		t.Fatal("local profile was duplicated or its original bytes changed")
	}
	candidate, err := prepareProfile(next.state.Profiles[0], false)
	if err != nil || !bytes.Contains(candidate, []byte("sing-man-dashboard")) {
		t.Fatalf("desktop panel was not added with optional overrides off: %s %v", candidate, err)
	}
}

func TestDesktopCoreLifecycle(t *testing.T) {
	fixture := os.Getenv("SING_MAN_TEST_CORE")
	if fixture == "" {
		t.Skip("sing-box fixture not supplied")
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "core"), 0o700); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "core", "sing-box.exe"), data, 0o700); err != nil {
		t.Fatal(err)
	}
	b, err := newBackend(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.shutdown)
	b.proxyKey = "Software\\SingManProxyQA-" + newID()
	key, _, err := registry.CreateKey(registry.CURRENT_USER, b.proxyKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { registry.DeleteKey(registry.CURRENT_USER, b.proxyKey) })
	defer key.Close()
	if err := key.SetStringValue("ProxyServer", "127.0.0.1:5544"); err != nil {
		t.Fatal(err)
	}
	if err := key.SetDWordValue("ProxyEnable", 0); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	address := listener.Addr().String()
	listener.Close()
	config := fmt.Sprintf(`{"inbounds":[{"type":"mixed","listen":"127.0.0.1","listen_port":%d,"set_system_proxy":true}],"outbounds":[{"type":"direct"}],"services":[{"type":"api","listen":"127.0.0.1","listen_port":0,"dashboard":{"enabled":false}}]}`, port)
	execute := func(input Command) map[string]any {
		t.Helper()
		result, err := b.Execute(input)
		if err != nil || result["notice"] != nil {
			t.Fatalf("%s: %v %v", input.Kind, result, err)
		}
		return result
	}
	execute(Command{Kind: "saveProfile", Name: "Core fixture", Content: config})
	var pid int
	for _, action := range []string{"start", "restart"} {
		if result := execute(Command{Kind: action}); result["status"] != "running" {
			t.Fatalf("expected a running core after %s: %v", action, result)
		}
		previous := pid
		b.mu.Lock()
		pid = b.core.command.Process.Pid
		b.mu.Unlock()
		if pid == previous || !ownsWindowsListener(pid, address) {
			t.Fatalf("expected a new owned kernel listener after %s", action)
		}
		if proxy, _, err := key.GetStringValue("ProxyServer"); err != nil || proxy != address {
			t.Fatalf("expected the kernel listener in the isolated proxy key, got %q (%v)", proxy, err)
		}
	}
	execute(Command{Kind: "stop"})
	proxy, err := readProxy(key)
	if err != nil || proxy.Server == nil || *proxy.Server != "127.0.0.1:5544" || proxy.Enabled == nil || *proxy.Enabled != 0 {
		t.Fatalf("expected the prior proxy settings to be restored: %+v %v", proxy, err)
	}
	conn, err := net.DialTimeout("tcp4", address, time.Second)
	if err == nil {
		conn.Close()
		t.Fatal("the kernel listener survived stop")
	}
	if result := execute(Command{Kind: "removeCore"}); result["status"] != "coreMissing" || result["activeProfileId"] == nil {
		t.Fatalf("kernel removal should keep the profile: %v", result)
	}
	if err := os.MkdirAll(filepath.Dir(b.executable()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(b.executable(), data, 0o700); err != nil {
		t.Fatal(err)
	}
	b.action.Lock()
	err = b.startCore(context.Background(), coreCandidate{data: []byte("{broken")})
	b.action.Unlock()
	if err == nil || !strings.Contains(err.Error(), "FATAL") {
		t.Fatalf("expected the immediate exit diagnostic, got %v", err)
	}
}
func TestUWPChangesPreserveOtherApps(t *testing.T) {
	apps := []UWPApp{
		{SID: "S-1-15-2-1", Exempt: true},
		{SID: "S-1-15-2-2", Exempt: true},
		{SID: "S-1-15-2-3"},
	}
	actions, err := uwpActions(apps, []UWPChange{{SID: apps[1].SID}, {SID: apps[2].SID, Exempt: true}})
	if err != nil || len(actions) != 2 || actions[0] != "-S-1-15-2-2" || actions[1] != "+S-1-15-2-3" {
		t.Fatalf("actions = %v, %v", actions, err)
	}
	for _, changes := range [][]UWPChange{
		{{SID: "-s"}},
		{{SID: apps[0].SID}, {SID: apps[0].SID}},
	} {
		if _, err := uwpActions(apps, changes); err == nil {
			t.Fatalf("accepted invalid changes: %v", changes)
		}
	}
}

func TestReadDesktopUWPApps(t *testing.T) {
	if os.Getenv("SING_MAN_TEST_UWP") != "1" {
		t.Skip("set SING_MAN_TEST_UWP=1 on the Windows desktop")
	}
	apps, err := uwpApps(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, app := range apps {
		if app.Name == "" || appContainerSID.FindString(app.SID) != app.SID {
			t.Fatalf("invalid UWP app: %+v", app)
		}
	}
	t.Logf("read %d Windows AppContainer mappings", len(apps))
}

func TestDesktopSettingsPersistIndependently(t *testing.T) {
	dir := t.TempDir()
	b, err := newBackend(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer b.cancel()
	if b.state.AutoConnect != "smart" || b.state.CloseAction != "tray" {
		t.Fatalf("unexpected defaults: %+v", b.state)
	}
	enabled, action := "always", "ask"
	if err := b.saveSettings(desktopSettings{AutoConnect: &enabled}); err != nil {
		t.Fatal(err)
	}
	if err := b.saveSettings(desktopSettings{CloseAction: &action}); err != nil {
		t.Fatal(err)
	}
	action = "invalid"
	if err := b.saveSettings(desktopSettings{CloseAction: &action}); err == nil {
		t.Fatal("invalid close action was accepted")
	}
	reopened, err := newBackend(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.cancel()
	if reopened.state.AutoConnect != "always" || reopened.state.CloseAction != "ask" {
		t.Fatalf("settings were not persisted independently: %+v", reopened.state)
	}
}
func TestCorePortConflictReportsOwner(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	data := []byte(fmt.Sprintf(`{"services":[{"type":"api","listen":"127.0.0.1","listen_port":%d}]}`, port))
	backend := &Backend{dir: t.TempDir()}
	err = backend.startCore(t.Context(), coreCandidate{data: data})
	if err == nil || !strings.Contains(err.Error(), listener.Addr().String()) || !strings.Contains(err.Error(), fmt.Sprintf("PID %d", os.Getpid())) {
		t.Fatalf("unexpected listener diagnostic: %v", err)
	}
}
