package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
	"unsafe"

	"github.com/Leovikii/sing-man/internal/configuration"
	"github.com/Leovikii/sing-man/internal/dashboard"
	"github.com/Leovikii/sing-man/internal/release"
	"github.com/Leovikii/sing-man/internal/winservice"
	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func TestRequestQuitHoldsMutexUntilCleanup(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	lock, err := windows.CreateMutex(nil, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(lock)
	if err := requestQuit(lock, "test-"+newID()); err != nil {
		t.Fatal(err)
	}
	if err := windows.ReleaseMutex(lock); err != nil {
		t.Fatal("lost exclusive access before cleanup", err)
	}
}

func TestInstallDeadline(t *testing.T) {
	for _, budget := range []time.Duration{2 * time.Minute, 5 * time.Minute} {
		synctest.Test(t, func(t *testing.T) {
			b := Backend{context: t.Context()}
			download, stop := context.WithTimeout(b.context, 5*time.Minute)
			defer stop()
			time.Sleep(5*time.Minute - time.Second)
			install, cancel, err := b.installContext(download, budget)
			if err != nil {
				t.Fatal(err)
			}
			defer cancel()
			deadline, _ := install.Deadline()
			if time.Until(deadline) != budget {
				t.Fatal("wrong install budget")
			}
			time.Sleep(2 * time.Second)
			if download.Err() == nil || install.Err() != nil {
				t.Fatal("download deadline interrupted install")
			}
			if _, _, err := b.installContext(download, budget); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatal(err)
			}
		})
	}
}

func TestHiddenDashboardClosesIdleConnection(t *testing.T) {
	closed := make(chan struct{}, 1)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateClosed {
			closed <- struct{}{}
		}
	}
	server.Start()
	defer server.Close()
	transport := &http.Transport{}
	defer transport.CloseIdleConnections()
	response, err := (&http.Client{Transport: transport}).Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	b := Backend{context: ctx, dashboardWake: make(chan struct{}, 1)}
	done := make(chan bool, 1)
	go func() { done <- b.waitDashboard(&coreProcess{}, transport) }()
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("idle connection left open")
	}
	b.setDashboardVisible(true)
	if !<-done {
		t.Fatal("dashboard did not resume")
	}
}

func TestCancelDownload(t *testing.T) {
	b, err := newBackend(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer b.cancel()
	for _, target := range []string{"core", "app"} {
		ctx, cancel := context.WithCancel(t.Context())
		b.cancelDownload = cancel
		b.setUpdate(target, "updating", "1", "", 0)
		id := b.updates[target].ID
		b.setUpdate(target, "updating", "1", "", 99)
		cmd := Command{Kind: "cancelDownload", Target: target, ID: id}
		if _, err := b.Execute(cmd); err != nil || ctx.Err() == nil {
			t.Fatal("cancel", err)
		}
		b.setUpdate(target, "idle", "", "", 0)
		next, stop := context.WithCancel(t.Context())
		b.cancelDownload = stop
		b.setUpdate(target, "updating", "1", "", 0)
		if _, err := b.Execute(cmd); err == nil || next.Err() != nil {
			t.Fatal("stale cancel")
		}
		cmd.ID = b.updates[target].ID
		b.setUpdate(target, "updating", "1", "", 100)
		if _, err := b.Execute(cmd); err == nil || next.Err() != nil {
			t.Fatal("cancel while installing")
		}
		stop()
	}
}

func TestSettingsReplacement(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	// Windows readers without FILE_SHARE_DELETE prevent replacement.
	for _, held := range []bool{true, false} {
		reader, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		if !held {
			time.AfterFunc(5*time.Millisecond, func() { reader.Close() })
		}
		err = replaceFile(path, []byte("updated"))
		if held {
			reader.Close()
		}
		if (err != nil) != held {
			t.Fatalf("held=%t: %v", held, err)
		}
		want := "updated"
		if held {
			want = "original"
		}
		if raw, err := os.ReadFile(path); err != nil || string(raw) != want {
			t.Fatalf("got %q: %v", raw, err)
		}
		if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
			t.Fatalf("unexpected temporary files: %v, %v", files, err)
		}
	}
}

func TestLatestIgnoresReleaseNotes(t *testing.T) {
	b := &Backend{updates: make(map[string]release.State)}
	b.setUpdate("core", "latest", "1.0.0", "release notes", 0)
	if b.updates["core"].Error != "" || b.updates["core"].Notes != "" {
		t.Fatal(b.updates)
	}
}

func TestProxyListenerWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b, process := new(Backend), new(coreProcess)
		start := time.Now()
		err := b.enableProxy(t.Context(), nil, process, "")
		if err == nil || err.Error() != "the sing-box proxy listener is unavailable" || time.Since(start) != 8*time.Second {
			t.Fatalf("listener timeout after %v: %v", time.Since(start), err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(time.Second, cancel)
		start = time.Now()
		if err := b.enableProxy(ctx, nil, process, ""); err != context.Canceled || time.Since(start) != time.Second {
			t.Fatalf("listener cancellation after %v: %v", time.Since(start), err)
		}
	})
}

func TestProxyStartupError(t *testing.T) {
	timeout := errors.New("the sing-box proxy listener is unavailable")
	status := winservice.Snapshot{PauseToken: "first"}
	observe := func(_ context.Context, req winservice.Request) (winservice.Response, error) {
		if req.Operation != winservice.Status {
			t.Fatal(req.Operation)
		}
		return winservice.Response{Status: status}, nil
	}
	if got := proxyStartupError(t.Context(), observe, "first", timeout); got != timeout {
		t.Fatal(got)
	}
	status.LastError = "sing-box startup failed: ruleset EOF"
	if got := proxyStartupError(t.Context(), observe, "first", timeout); got.Error() != status.LastError {
		t.Fatal(got)
	}
	if got := proxyStartupError(t.Context(), observe, "retry", timeout); got != timeout {
		t.Fatal("previous failure leaked into retry")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got := proxyStartupError(ctx, nil, "first", context.Canceled); got != context.Canceled {
		t.Fatal(got)
	}
}

func TestInterruptedCoreAndFailedStart(t *testing.T) {
	b, err := newBackend(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer b.cancel()
	b.serviceUnavailable = false
	b.coreVersion = "test"
	b.state.AutoConnect = "off"
	b.state.Active = newID()
	b.state.Profiles = []Profile{{ID: b.state.Active}}
	check := func(want string) {
		t.Helper()
		if got := b.Snapshot()["status"]; got != want {
			t.Fatalf("status = %v, want %s", got, want)
		}
	}
	for _, disconnected := range []bool{false, true} {
		b.service = new(winservice.Client)
		b.setCore(&coreProcess{exited: make(chan struct{})})
		check("running")
		b.serviceExited(b.service, b.core, disconnected)
		check("coreExited")
		if err := b.coreAction(t.Context(), "start"); err == nil {
			t.Fatal("started with a missing profile file")
		}
		check("error")
	}
	b.setCore(nil)
	check("stopped")
}

func TestTrayUpdatesOnlyForVisibleChanges(t *testing.T) {
	b, err := newBackend(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer b.cancel()
	refreshes := 0
	b.refreshTray = func() { refreshes++ }
	for _, mode := range []string{"proxy", "proxy", "tun"} {
		b.setCore(&coreProcess{mode: mode, exited: make(chan struct{})})
	}
	b.setCore(nil)
	b.setCore(nil)
	if refreshes != 3 {
		t.Fatalf("core refreshes = %d", refreshes)
	}
	prefs := b.Preferences()
	prefs.Theme = "dark"
	if err := b.SetPreferences(prefs); err != nil || refreshes != 3 {
		t.Fatalf("theme refreshes = %d, err = %v", refreshes, err)
	}
	prefs.Language = "en"
	if err := b.SetPreferences(prefs); err != nil || refreshes != 4 {
		t.Fatalf("language refreshes = %d, err = %v", refreshes, err)
	}
}

func TestFailedDashboardEvent(t *testing.T) {
	client := new(winservice.Client)
	b := &Backend{dashboardWake: make(chan struct{}, 1), service: client, core: &coreProcess{pid: 42, created: 7}}
	event := winservice.Snapshot{PID: 42, Created: 7, DashboardRevision: 1, Dashboard: map[string]dashboard.DownloadState{"service/api[ui]": dashboard.DownloadFailed}}
	b.updateDashboardDownload(client, event)
	if len(b.dashboardWake) != 1 || b.core.dashboardDownload["service/api[ui]"] != dashboard.DownloadFailed {
		t.Fatal("failed download did not wake dashboard")
	}
	<-b.dashboardWake
	b.updateDashboardDownload(client, event)
	if len(b.dashboardWake) != 0 {
		t.Fatal("duplicate event woke dashboard")
	}
	// Stop after the first probe, with no listener ready yet.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	b.context, b.service = ctx, nil
	b.dashboardVisible.Store(true)
	b.watchDashboard(b.core, []byte(`{"services":[{"type":"api","tag":"ui","listen_port":9090,"dashboard":{"enabled":true}}]}`))
	if b.dashboard["reason"] != "download" || b.endpoint.Address != "" {
		t.Fatal(b.dashboard)
	}
}

func TestManagedDashboardStartupBackoff(t *testing.T) {
	var startup dashboardStartup
	now := time.Now()
	for _, want := range []time.Duration{2, 4, 8, 15, 15} {
		delay, expired := startup.next(now, true, false)
		if delay != want*time.Second || expired {
			t.Fatalf("delay %s, expired %v, want %ds", delay, expired, want)
		}
		now = now.Add(delay)
	}
	if delay, expired := startup.next(startup.downloadUntil, true, false); delay != 0 || !expired {
		t.Fatal("managed dashboard kept polling after the startup deadline")
	}
	startup = dashboardStartup{}
	startup.next(now, false, false)
	if delay, expired := startup.next(now.Add(30*time.Second), false, false); delay != 0 || !expired {
		t.Fatal("ordinary startup did not retain its 30-second deadline")
	}
	if delay, expired := startup.next(now, false, true); delay != 3*time.Minute || expired {
		t.Fatal("ready dashboard did not switch to the steady interval")
	}
}

func TestDownloadProgressNotifiesWindowsHost(t *testing.T) {
	for _, target := range []string{"core", "app"} {
		t.Run(target, func(t *testing.T) {
			b := Backend{updates: make(map[string]release.State)}
			b.refreshTray = func() { t.Fatal("download refreshed tray") }
			progress := b.downloadReporter(target, "1.2.3", 100)
			progress.Write(make([]byte, 10))
			progress.Write(make([]byte, 10))
			progress.Write(make([]byte, 80))
			if b.revision.Load() != 2 || b.updates[target].Progress != 99 {
				t.Fatalf("download notifications = %v", b.revision.Load())
			}
			b.setUpdate(target, "updating", "1.2.3", "", 100)
			if b.revision.Load() != 3 || b.updates[target].Progress != 100 {
				t.Fatalf("notifications with installation stage = %v", b.revision.Load())
			}
		})
	}
}

func TestUninstallRecognizesMalformedProxyBackup(t *testing.T) {
	backend := Backend{dir: t.TempDir()}
	if err := backend.restoreProxy(); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(backend.dir, "runtime"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(backend.dir, "runtime/proxy.json"), []byte(`{"owned":`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := backend.restoreProxy(); !errors.Is(err, errSavedProxy) {
		t.Fatalf("restoreProxy returned %v, want corrupt backup indication", err)
	}
}

func TestRemoveTileEntry(t *testing.T) {
	parent := `Software\SingManTileQA-` + newID()
	for _, name := range []string{"other.exe", "sing-man.exe"} {
		path := filepath.Join(parent, name)
		key, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.SET_VALUE)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			registry.DeleteKey(registry.CURRENT_USER, path)
			registry.DeleteKey(registry.CURRENT_USER, parent)
		})
		err = key.SetDWordValue("Category", 0)
		key.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err := removeTileEntry(parent, "sing-man.exe"); err != nil {
			t.Fatal(err)
		}
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, filepath.Join(parent, "other.exe"), registry.READ)
	if err != nil {
		t.Fatal(err)
	}
	key.Close()
	if err := removeTileEntry(parent, "other.exe"); err != nil {
		t.Fatal(err)
	}
	if key, err := registry.OpenKey(registry.CURRENT_USER, parent, registry.READ); !errors.Is(err, registry.ErrNotExist) {
		key.Close()
		t.Fatalf("empty tile key left behind: %v", err)
	}
}

func TestSessionWindowRestoresProxyOnlyOnConfirmedEnd(t *testing.T) {
	path := "Software\\SingManProxyQA-" + newID()
	key, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := registry.DeleteKey(registry.CURRENT_USER, path); err != nil {
			t.Error(err)
		}
	})
	defer key.Close()
	if err := key.SetStringValue("ProxyServer", "127.0.0.1:7890"); err != nil {
		t.Fatal(err)
	}
	if err := key.SetDWordValue("ProxyEnable", 1); err != nil {
		t.Fatal(err)
	}
	backend := Backend{dir: t.TempDir(), proxyKey: path}
	disabled := uint32(0)
	if err := backend.save("runtime/proxy.json", winservice.ProxyBackup{Owned: "127.0.0.1:7890", Enabled: &disabled}); err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	suspended := make(chan struct{}, 1)
	resumed := make(chan struct{}, 2)
	stop, err := watchSessionEnd(func() { ended <- backend.endSession() }, func() { suspended <- struct{}{} }, func() { resumed <- struct{}{} })
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	user := windows.NewLazySystemDLL("user32.dll")
	class := sessionWindowClassName()
	hwnd, _, err := user.NewProc("FindWindowW").Call(uintptr(unsafe.Pointer(class)), 0)
	if hwnd == 0 {
		t.Fatalf("find hidden session window: %v", err)
	}
	send := user.NewProc("SendMessageW")
	if accept, _, _ := send.Call(hwnd, 0x0218, 4, 0); accept != 1 || len(suspended) != 1 {
		t.Fatal("session window did not handle power suspend")
	}
	for _, event := range []uintptr{18, 7} {
		if accept, _, _ := send.Call(hwnd, 0x0218, event, 0); accept != 1 {
			t.Fatalf("session window did not handle power resume %d", event)
		}
		select {
		case <-resumed:
		default:
			t.Fatalf("power resume %d did not trigger its callback", event)
		}
	}
	if accept, _, _ := send.Call(hwnd, 0x0011, 0, 0); accept != 1 {
		t.Fatal("session window rejected WM_QUERYENDSESSION")
	}
	send.Call(hwnd, 0x0016, 0, 0)
	select {
	case <-ended:
		t.Fatal("session cleanup ran when shutdown was cancelled")
	default:
	}
	if enabled, _, err := key.GetIntegerValue("ProxyEnable"); err != nil || enabled != 1 {
		t.Fatalf("cancelled session changed ProxyEnable to %d, %v", enabled, err)
	}
	send.Call(hwnd, 0x0016, 1, 0)
	select {
	case err := <-ended:
		if err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatal("session cleanup did not run")
	}
	if enabled, _, err := key.GetIntegerValue("ProxyEnable"); err != nil || enabled != 0 {
		t.Fatalf("ProxyEnable = %d, %v", enabled, err)
	}
	if _, _, err := key.GetStringValue("ProxyServer"); !errors.Is(err, registry.ErrNotExist) {
		t.Fatalf("ProxyServer was not removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(backend.dir, "runtime/proxy.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("proxy backup was not removed: %v", err)
	}
}

func TestCoreActionPreservesProxyRecoveryFailure(t *testing.T) {
	b := &Backend{status: "recoveryFailed"}
	for _, action := range []string{"start", "restart"} {
		if err := b.coreAction(t.Context(), action); err == nil || b.status != "recoveryFailed" {
			t.Fatalf("%s crossed recovery failure: %v, %s", action, err, b.status)
		}
	}
}

func TestImportedProfileDefaultsPreserveExistingOverrides(t *testing.T) {
	backend := Backend{dir: t.TempDir()}
	backend.state.Overrides = true
	backend.coreVersion = "fixture"
	backend.checkConfig = func(context.Context, []byte) error { return nil }
	if err := os.Mkdir(filepath.Join(backend.dir, "runtime"), 0700); err != nil {
		t.Fatal(err)
	}
	const raw = `{"inbounds":[{"type":"mixed","listen":"127.0.0.1","listen_port":7890}],"outbounds":[{"type":"direct"}]}`
	if err := backend.configure(context.Background(), Command{Kind: "saveProfile", Source: "local", Name: "Imported", Content: raw}); err != nil {
		t.Fatal(err)
	}
	profile := &backend.state.Profiles[0]
	if !profile.Inbound || profile.NoIPv6 || profile.AllPorts {
		t.Fatalf("unexpected new profile overrides: %+v", *profile)
	}
	rejected := errors.New("invalid with current core")
	backend.checkConfig = func(context.Context, []byte) error { return rejected }
	if err := backend.configure(t.Context(), Command{Kind: "saveProfile", Source: "local", ID: profile.ID, Name: "Imported", Content: raw}); !errors.Is(err, rejected) {
		t.Fatal("skipped revalidation", err)
	}
	backend.checkConfig = func(context.Context, []byte) error { return nil }
	profile.Inbound, profile.NoIPv6 = false, true
	if err := backend.configure(context.Background(), Command{Kind: "saveProfile", Source: "local", ID: profile.ID, Name: "Renamed"}); err != nil {
		t.Fatal(err)
	}
	profile = &backend.state.Profiles[0]
	if profile.Inbound || !profile.NoIPv6 || profile.AllPorts {
		t.Fatalf("unexpected existing profile overrides: %+v", *profile)
	}
	profile.Inbound, profile.Mode = true, "proxy"
	const tun = `{"inbounds":[{"type":"tun","address":["172.19.0.1/30"]}],"outbounds":[{"type":"direct"}]}`
	if err := backend.configure(context.Background(), Command{Kind: "saveProfile", Source: "local", ID: profile.ID, Name: "Renamed", Content: tun}); err != nil {
		t.Fatal(err)
	}
	profile = &backend.state.Profiles[0]
	if !profile.Inbound || profileMode(*profile) != "tun" || profile.NoIPv6 {
		t.Fatalf("outdated overrides survived a profile replacement: %+v", *profile)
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
	}{{"show", shown}, {"exit", exited}, {"show", shown}, {"exit", exited}} {
		signalWindow(instance, event.name)
		select {
		case <-event.response:
		case <-time.After(time.Second):
			t.Fatalf("missing window event %s", event.name)
		}
	}
}

func TestCaptivePortalAndOfflineStartup(t *testing.T) {
	portal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/direct":
			http.Redirect(w, r, "/login", http.StatusFound)
		case "/login":
			w.WriteHeader(http.StatusNoContent)
		default:
			fmt.Fprint(w, "<html>Sign in to use Wi-Fi</html>")
		}
	}))
	client := portal.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	probes := [3]connectionProbe{
		{portal.URL + "/direct", 204, ""},
		{portal.URL + "/connecttest.txt", 200, "Microsoft Connect Test"},
		{portal.URL + "/success.html", 200, "<body>success</body>"},
	}
	got := connectionRound(t.Context(), client, probes)
	portal.Close()
	if got != "networkUnverified" {
		t.Fatalf("accepted captive portal: %q", got)
	}
	if got := connectionRound(t.Context(), client, probes); got != "networkUnverified" {
		t.Fatalf("accepted unreachable network: %q", got)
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
	if !winservice.OwnsListener(os.Getpid(), address) {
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
	// Local profile persistence is independent of the host's installed service.
	b.coreVersion = ""
	raw := "{\n  \"inbounds\": [],\n  \"outbounds\": [{ \"type\": \"direct\" }]\n}\n"
	input := Command{Kind: "saveProfile", Source: "local", Name: "Local profile", Content: raw, RequestID: "baf0f1d1-5555-4000-8000-000000000001"}
	if err := b.configure(t.Context(), input); err == nil {
		t.Fatal("saved without a core")
	}
	b.coreVersion = "fixture"
	b.checkConfig = func(context.Context, []byte) error { return nil }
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

func TestDesktopInactiveProfileDoesNotReplaceRunningConfiguration(t *testing.T) {
	b, err := newBackend(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer b.cancel()
	b.coreVersion = "fixture"
	b.checkConfig = func(context.Context, []byte) error { return nil }
	save := Command{Kind: "saveProfile", Name: "Same", Source: "local", Content: `{"outbounds":[{"type":"direct"}]}`}
	if err := b.configure(t.Context(), save); err != nil {
		t.Fatal(err)
	}
	id := b.state.Active
	process := &coreProcess{}
	b.core = process
	if err := b.configure(t.Context(), save); err != nil {
		t.Fatal(err)
	}
	other := b.state.Profiles[1]
	save.ID = other.ID
	save.Content = `{"outbounds":[{"type":"socks","server":"example.org","server_port":1080,"domain_resolver":"local"}]}`
	rejected := errors.New("domain resolver not found: local")
	b.checkConfig = func(context.Context, []byte) error { return rejected }
	if err := b.configure(t.Context(), save); !errors.Is(err, rejected) {
		t.Fatal("inactive edit skipped validation", err)
	}
	got, err := configuration.ReadProfile(b.dir, other.ID)
	if err != nil || other.Raw != nil || configuration.ProfileRevision(got) != other.ArchiveRevision || string(got) != `{"outbounds":[{"type":"direct"}]}` || b.state.Profiles[1].UpdatedAt != other.UpdatedAt {
		t.Fatal("failed edit changed the archive", err)
	}
	if err := b.configure(t.Context(), Command{Kind: "removeProfile", ID: other.ID}); err != nil {
		t.Fatal(err)
	}
	if b.core != process || b.state.Active != id || len(b.state.Profiles) != 1 {
		t.Fatal("inactive operation disrupted running configuration")
	}
}

func TestDesktopEditorUsesOpenedFile(t *testing.T) {
	b, err := newBackend(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.shutdown)
	b.coreVersion = "fixture"
	b.checkConfig = func(context.Context, []byte) error { return nil }
	const raw = `{"outbounds":[{"type":"direct"}]}`
	input := Command{Kind: "saveProfile", Name: "Local", Source: "local", Content: raw}
	if err := b.configure(t.Context(), input); err != nil {
		t.Fatal(err)
	}
	input.ID = b.state.Active
	if preview := b.Configuration(input.ID, true); len(preview) != 1 || !strings.Contains(preview["content"], "\n") {
		t.Fatal(preview)
	}
	revision := b.Configuration(input.ID, false)["revision"]
	input.ExpectedRevision = &revision
	path := filepath.Join(b.dir, "profiles", input.ID+".json")
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := b.configure(t.Context(), input); err == nil || !strings.Contains(err.Error(), "changed outside") {
		t.Fatal("overwrote concurrent change", err)
	}
	opened := b.Configuration(input.ID, false)
	if opened["content"] != "{" {
		t.Fatal("lost external edit")
	}
	revision = opened["revision"]
	if err := b.configure(t.Context(), input); err != nil {
		t.Fatal(err)
	}
	if b.Configuration(input.ID, false)["content"] != raw {
		t.Fatal("repair was not persisted")
	}
	const external = `{"inbounds":[{"type":"mixed","listen_port":8080}]}`
	if err := os.WriteFile(path, []byte(external), 0600); err != nil {
		t.Fatal(err)
	}
	// The editor omits the revision for a name-only change.
	rename := Command{Kind: "saveProfile", ID: input.ID, Name: "Only name", Source: "local"}
	b.checkConfig = func(context.Context, []byte) error { return errors.New("unexpected validation on rename") }
	if err := b.configure(t.Context(), rename); err != nil {
		t.Fatal(err)
	}
	if b.state.Profiles[0].Name != rename.Name || b.Configuration(input.ID, false)["content"] != external {
		t.Fatal("ordinary rename changed the file")
	}
	input.Name, input.Content = "Renamed", ""
	if err := b.configure(t.Context(), input); err == nil || !strings.Contains(err.Error(), "changed outside") {
		t.Fatal("accepted stale rename", err)
	}
	revision = b.Configuration(input.ID, false)["revision"]
	process := &coreProcess{}
	b.core = process
	if err := b.configure(t.Context(), input); err != nil {
		t.Fatal(err)
	}
	p := b.state.Profiles[0]
	if b.core != process || p.Name != input.Name || string(p.Raw) != raw || b.Configuration(input.ID, false)["content"] != external {
		t.Fatal("rename changed the kernel, applied content or disk file")
	}
	b.core = nil
	if err := b.coreAction(t.Context(), "start"); err == nil || !strings.Contains(err.Error(), "unexpected validation") || string(b.state.Profiles[0].Raw) != raw {
		t.Fatal("failed validation changed the active document", err)
	}
	b.checkConfig = func(context.Context, []byte) error { return nil }
	if err := b.configure(t.Context(), Command{Kind: "selectProfile", ID: input.ID}); err != nil {
		t.Fatal(err)
	}
	if p := b.state.Profiles[0]; string(p.Raw) != external || len(p.Capabilities.Modes) == 0 {
		t.Fatal("selection did not reload the document and capabilities")
	}
}

func TestDesktopRestoreAndInterruptedEdit(t *testing.T) {
	dir := t.TempDir()
	const id = "baf0f1d1-5555-4000-8000-000000000001"
	total := int64(4096)
	p := Profile{ID: id, Name: "Backup", Source: "subscription", Address: "https://example.org/", LogLevel: "warn", SubscriptionInfo: configuration.SubscriptionInfo{Total: &total}}
	index := configuration.ProfileIndex{Active: id, Profiles: []Profile{p}}
	raw := []byte(" { \"outbounds\": [] }\n")
	if err := index.Save(dir); err != nil {
		t.Fatal(err)
	}
	if err := configuration.WriteProfile(dir, id, raw); err != nil {
		t.Fatal(err)
	}
	b, err := newBackend(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.shutdown)
	if got, ok := b.state.active(); !ok || got.LogLevel != "warn" || !bytes.Equal(got.Raw, raw) {
		t.Fatal("standalone backup was not loaded")
	}
	b.state.AppPreview = true
	if err := b.saveDesktopSettings(b.state); err != nil {
		t.Fatal(err)
	}
	prefs := b.Preferences()
	prefs.Language = "zh-Hans"
	if err := b.SetPreferences(prefs); err != nil {
		t.Fatal(err)
	}
	if err := b.save(profilePending, profileUndo{Index: index, ID: id, Raw: raw}); err != nil {
		t.Fatal(err)
	}
	if err := configuration.WriteProfile(dir, id, []byte("{}")); err != nil {
		t.Fatal(err)
	}
	if err := (configuration.ProfileIndex{}).Save(dir); err != nil {
		t.Fatal(err)
	}
	next, err := newBackend(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(next.shutdown)
	got, ok := next.state.active()
	if !ok || got.ID != id || got.Total == nil || *got.Total != total || !bytes.Equal(got.Raw, raw) || !next.state.AppPreview || next.Preferences() != prefs {
		t.Fatal("interrupted write lost profile or settings")
	}
	if _, err := os.Stat(filepath.Join(dir, profilePending)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("transaction was not cleared", err)
	}
}

func TestDesktopRemoveDamagedProfile(t *testing.T) {
	b, err := newBackend(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.shutdown)
	b.coreVersion = "fixture"
	b.checkConfig = func(context.Context, []byte) error { return nil }
	for _, missing := range []bool{true, false} {
		if err := b.configure(t.Context(), Command{Kind: "saveProfile", Source: "local", Name: "Local", Content: `{"outbounds":[{"type":"direct"}]}`}); err != nil {
			t.Fatal(err)
		}
		id := b.state.Active
		raw := []byte("{")
		if missing {
			raw = nil
		}
		if err := configuration.WriteProfile(b.dir, id, raw); err != nil {
			t.Fatal(err)
		}
		b.coreVersion = ""
		if err := b.configure(t.Context(), Command{Kind: "removeProfile", ID: id}); err != nil {
			t.Fatal(err)
		}
		if b.state.Active != "" || len(b.state.Profiles) != 0 {
			t.Fatal("removed profile still selected")
		}
		if _, err := configuration.ReadProfile(b.dir, id); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("profile file remains", err)
		}
		b.coreVersion = "fixture"
	}
}

func TestProgramLogDoesNotRefreshTray(t *testing.T) {
	refreshes := 0
	b := &Backend{refreshTray: func() { refreshes++ }}
	for range 305 {
		b.recordAppLog("INFO", "Sing Man applied a configuration.")
	}
	if len(b.logs) != 300 || b.logs[0]["sequence"] != uint64(6) || refreshes != 0 {
		t.Fatalf("program events retained = %d, tray refreshes = %d", len(b.logs), refreshes)
	}
}

func TestDesktopCoreLifecycle(t *testing.T) {
	if os.Getenv("SING_MAN_TEST_INSTALLED_SERVICE") != "1" {
		t.Skip("requires a disposable Windows installation with the official kernel already installed")
	}
	dir := t.TempDir()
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
	t.Cleanup(func() {
		if err := registry.DeleteKey(registry.CURRENT_USER, b.proxyKey); err != nil {
			t.Error(err)
		}
	})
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
	execute(Command{Kind: "saveProfile", Source: "local", Name: "Core fixture", Content: config})
	var pid int
	for _, action := range []string{"start", "restart"} {
		if result := execute(Command{Kind: action}); result["status"] != "running" {
			t.Fatalf("expected a running core after %s: %v", action, result)
		}
		previous := pid
		b.mu.Lock()
		pid = b.core.pid
		b.mu.Unlock()
		if pid == previous || !winservice.OwnsListener(pid, address) {
			t.Fatalf("expected a new owned kernel listener after %s", action)
		}
		if proxy, _, err := key.GetStringValue("ProxyServer"); err != nil || proxy != address {
			t.Fatalf("expected the kernel listener in the isolated proxy key, got %q (%v)", proxy, err)
		}
	}
	execute(Command{Kind: "stop"})
	proxy, err := winservice.ReadProxy(key)
	if err != nil || proxy.Server == nil || *proxy.Server != "127.0.0.1:5544" || proxy.Enabled == nil || *proxy.Enabled != 0 {
		t.Fatalf("expected the prior proxy settings to be restored: %+v %v", proxy, err)
	}
	conn, err := net.DialTimeout("tcp4", address, time.Second)
	if err == nil {
		conn.Close()
		t.Fatal("the kernel listener survived stop")
	}
	b.action.Lock()
	err = b.startCore(context.Background(), coreCandidate{data: []byte(`{"outbounds":[{"type":"sing-man-invalid"}]}`)})
	b.action.Unlock()
	if err == nil {
		t.Fatal("expected the kernel service to reject an unknown outbound type")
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

func TestSaveUWPSelectsOnePathOnlyForValidatedChanges(t *testing.T) {
	const sid = "S-1-15-2-1234"
	apps := []UWPApp{{SID: sid}}
	for _, tc := range []struct {
		name     string
		elevated bool
		changes  []UWPChange
		wantCall string
		invalid  bool
	}{
		{"unchanged", false, []UWPChange{{SID: sid}}, "", false},
		{"elevated unchanged", true, []UWPChange{{SID: sid}}, "", false},
		{"unknown", true, []UWPChange{{SID: "S-1-15-2-1", Exempt: true}}, "", true},
		{"elevated", true, []UWPChange{{SID: sid, Exempt: true}}, "direct", false},
		{"standard", false, []UWPChange{{SID: sid, Exempt: true}}, "helper", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls string
			applyErr := errors.New("Windows rejected the change")
			err := saveUWPChanges(apps, tc.changes, tc.elevated, func(actions []string) error {
				calls += "direct"
				if len(actions) != 1 || actions[0] != "+"+sid {
					t.Fatalf("unexpected actions: %v", actions)
				}
				return applyErr
			}, func() error {
				calls += "helper"
				return applyErr
			})
			if calls != tc.wantCall || tc.invalid && err == nil ||
				tc.wantCall != "" && !errors.Is(err, applyErr) || !tc.invalid && tc.wantCall == "" && err != nil {
				t.Fatalf("calls = %q, error = %v", calls, err)
			}
		})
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

func TestPreviewDraft(t *testing.T) {
	b := &Backend{dir: t.TempDir()}
	if view := b.PreviewDraft(Command{Source: "local", Content: "{}"}); view["content"] != "{}" {
		t.Fatal(view)
	}
	if entries, err := os.ReadDir(b.dir); err != nil || len(entries) > 0 {
		t.Fatalf("preview wrote %v: %v", entries, err)
	}
}

func TestStartupSettings(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"windows":{}}`), 0600); err != nil {
		t.Fatal(err)
	}
	b, err := newBackend(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer b.cancel()
	if b.autostart.Load() != autostartEnabled() || b.state.CloseAction != "tray" || b.state.AutoConnect != "smart" {
		t.Fatal("startup settings")
	}
}

func TestIdleDisconnect(t *testing.T) {
	for _, err := range []error{io.ErrUnexpectedEOF, windows.ERROR_PIPE_NOT_CONNECTED, windows.ERROR_NO_DATA, fmt.Errorf("write: %w", windows.ERROR_BROKEN_PIPE)} {
		if !idleDisconnect(err) {
			t.Fatal(err)
		}
	}
	for _, err := range []error{context.Canceled, context.DeadlineExceeded, windows.ERROR_ACCESS_DENIED, errors.New("unexpected EOF")} {
		if idleDisconnect(err) {
			t.Fatal(err)
		}
	}
}

func TestInactiveArchiveRevision(t *testing.T) {
	dir := t.TempDir()
	b, err := newBackend(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.shutdown)
	b.coreVersion = "fixture"
	b.checkConfig = func(context.Context, []byte) error { return nil }
	save := Command{Kind: "saveProfile", Name: "Local", Source: "local", Content: `{"inbounds":[{"type":"mixed","listen_port":1080}],"outbounds":[]}`}
	if err = b.configure(t.Context(), save); err != nil {
		t.Fatal(err)
	}
	save.RequestID = "baf0f1d1-5555-4000-8000-000000000002"
	for range 2 {
		if err = b.configure(t.Context(), save); err != nil {
			t.Fatal(err)
		}
	}
	if err = b.loadDesktop(); err != nil {
		t.Fatal(err)
	}
	if len(b.state.Profiles) != 2 || b.state.Profiles[1].Raw != nil || b.state.Profiles[1].ArchiveRevision == "" {
		t.Fatal("inactive document retained or duplicated")
	}
	selectOther := Command{Kind: "selectProfile", ID: save.RequestID}
	if err = configuration.WriteProfile(dir, save.RequestID, []byte("{}")); err != nil {
		t.Fatal(err)
	}
	save.ID = save.RequestID
	if err = b.configure(t.Context(), save); err == nil || !strings.Contains(err.Error(), "changed outside") {
		t.Fatal("overwrote external change", err)
	}
	if err = b.configure(t.Context(), selectOther); err == nil || b.state.Active == selectOther.ID {
		t.Fatal("selection applied an archive incompatible with the inbound override", err)
	}
	external := strings.Replace(save.Content, "1080", "2080", 1)
	if err = configuration.WriteProfile(dir, save.RequestID, []byte(external)); err != nil {
		t.Fatal(err)
	}
	if err = b.configure(t.Context(), selectOther); err != nil {
		t.Fatal(err)
	}
	p, ok := b.state.active()
	if !ok || b.state.Profiles[0].Raw != nil || p.ID != save.RequestID || string(p.Raw) != external || !slices.Contains(p.Capabilities.Modes, "proxy") {
		t.Fatal("active document was not restored")
	}
}

func TestFirstLoginStartup(t *testing.T) {
	b, err := newBackend(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer b.cancel()
	calls := 0
	set := func(on bool) error {
		if !on {
			t.Fatal("disabled")
		}
		calls++
		return nil
	}
	if err := b.initializeStartup(set); err != nil || !b.autostart.Load() || b.state.AutoConnect != "smart" {
		t.Fatal(err)
	}
	b.autostart.Store(false)
	if err := b.initializeStartup(set); err != nil || calls != 1 || b.autostart.Load() {
		t.Fatal("overrode user choice", err)
	}
}

func TestDirectoryAndAccelerationCommands(t *testing.T) {
	b, err := newBackend(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer b.cancel()
	for _, target := range []string{"data", b.dir, ""} {
		if _, err := b.Execute(Command{Kind: "cleanDirectory", Target: target}); err == nil {
			t.Fatal("accepted", target)
		}
	}
	if !b.state.Accelerate {
		t.Fatal("acceleration disabled by default")
	}
	on, off := true, false
	for _, input := range []Command{{Kind: "setAccelerate", Accelerate: &off}, {Kind: "setUpdatePreview", Target: "app", CorePreview: &on}} {
		if _, err := b.Execute(input); err != nil {
			t.Fatal(err)
		}
	}
	next, err := newBackend(b.dir)
	if err != nil {
		t.Fatal(err)
	}
	defer next.cancel()
	if next.state.Accelerate || !next.state.AppPreview || next.state.Preview {
		t.Fatal(next.state)
	}
}

func TestStartupPreservesUnknownFiles(t *testing.T) {
	dir := t.TempDir()
	work, err := os.MkdirTemp(dir, "update-")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "setup.exe"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	names := []string{"update-123", "update-1a/file", "update-user/file", "removed-core-data/file", "uwp-list.json", "check-test.json"}
	for _, name := range names {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	held, err := os.Open(filepath.Join(dir, names[0]))
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	b, err := newBackend(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer b.cancel()
	if _, err := os.Stat(work); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("stale installer", err)
	}
	for _, name := range names {
		if data, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(data) != name {
			t.Fatal(name, err)
		}
	}
}

func TestDesktopIndexConflictAndRecovery(t *testing.T) {
	const id = "baf0f1d1-5555-4000-8000-000000000002"
	for _, file := range []string{id + ".json", "index.json"} {
		t.Run(file, func(t *testing.T) {
			b := Backend{dir: t.TempDir()}
			old := Profile{ID: id, Name: "old", Source: "local", Raw: []byte("{}")}
			before := State{Active: id, Profiles: []Profile{old}}
			if err := b.commitDesktop(State{}, before, id); err != nil {
				t.Fatal(err)
			}
			newer := old
			newer.Name = "external"
			next := State{Active: id, Profiles: []Profile{newer}}
			if err := next.index().Save(b.dir); err != nil {
				t.Fatal(err)
			}
			if err := b.commitDesktop(before, State{}, id); err == nil {
				t.Fatal("overwrote external change")
			}
			if idx, err := configuration.ReadIndex(b.dir); err != nil || idx.Profiles[0].Name != "external" {
				t.Fatal(idx, err)
			}
			if err := b.writeIndex(before.index()); err != nil {
				t.Fatal(err)
			}
			next.Profiles[0].Raw = []byte("{ }")
			path, err := windows.UTF16PtrFromString(filepath.Join(b.dir, "profiles", file))
			if err != nil {
				t.Fatal(err)
			}
			h, err := windows.CreateFile(path, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, 0, 0)
			if err != nil {
				t.Fatal(err)
			}
			err = b.commitDesktop(before, next, id)
			windows.CloseHandle(h)
			if err == nil || !b.recoveryRequired {
				t.Fatal("missing recovery guard", err)
			}
			pending := filepath.Join(b.dir, profilePending)
			data, err := os.ReadFile(pending)
			if err != nil {
				t.Fatal(err)
			}
			if b.commitDesktop(before, next, id) == nil || b.checkIndex() == nil {
				t.Fatal("accepted new transaction")
			}
			if got, err := os.ReadFile(pending); err != nil || !bytes.Equal(got, data) {
				t.Fatal("lost rollback record", err)
			}
			restarted := Backend{dir: b.dir}
			if err := restarted.loadDesktop(); err != nil {
				t.Fatal(err)
			}
			if got := restarted.state.Profiles[0]; got.Name != old.Name || !bytes.Equal(got.Raw, old.Raw) {
				t.Fatal(got)
			}
			if _, err := os.Stat(pending); !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
			if err := restarted.commitDesktop(before, next, id); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestInstallerLifetime(t *testing.T) {
	if code := os.Getenv("SING_MAN_TEST_INSTALLER_EXIT"); code != "" {
		_, _ = io.ReadAll(os.Stdin)
		if code == "failure" {
			os.Exit(1)
		}
		os.Exit(0)
	}
	for _, scenario := range []string{"success", "failure", "timeout", "cancel"} {
		t.Run(scenario, func(t *testing.T) {
			timeout, stop := context.WithTimeout(t.Context(), 10*time.Second)
			defer stop()
			child := exec.CommandContext(timeout, os.Args[0], "-test.run=^TestInstallerLifetime$")
			child.Env = append(os.Environ(), "SING_MAN_TEST_INSTALLER_EXIT="+scenario)
			pipe, err := child.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err = child.Start(); err != nil {
				t.Fatal(err)
			}
			defer child.Wait()
			defer pipe.Close()
			pending := scenario == "timeout" || scenario == "cancel"
			deadline := 10 * time.Second
			if scenario == "timeout" {
				deadline = time.Millisecond
			}
			ctx, cancel := context.WithTimeout(t.Context(), deadline)
			defer cancel()
			if scenario == "cancel" {
				cancel()
			}
			if !pending {
				pipe.Close()
			}
			reported := false
			var result error
			err = child.Process.WithHandle(func(handle uintptr) {
				result = waitInstaller(ctx, windows.Handle(handle), func() {
					reported = true
					pipe.Close()
				})
			})
			if err != nil || reported != pending || timeout.Err() != nil {
				t.Fatal(err, reported, timeout.Err())
			}
			if scenario == "failure" {
				if result == nil || result.Error() != "elevated application update failed" {
					t.Fatal(result)
				}
			} else if result != nil {
				t.Fatal(result)
			}
		})
	}
	if waitInstaller(t.Context(), 0, func() {}) == nil {
		t.Fatal("invalid handle accepted")
	}
}

func TestExclusiveBindDiagnostic(t *testing.T) {
	fd, err := windows.Socket(windows.AF_INET, windows.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.Closesocket(fd)
	const exclusiveAddrUse = -5
	if err := windows.SetsockoptInt(fd, windows.SOL_SOCKET, exclusiveAddrUse, 1); err != nil {
		t.Fatal(err)
	}
	if err := windows.Bind(fd, &windows.SockaddrInet4{}); err != nil {
		t.Fatal(err)
	}
	address, err := windows.Getsockname(fd)
	if err != nil {
		t.Fatal(err)
	}
	data := []byte(fmt.Sprintf(`{"inbounds":[{"type":"mixed","listen":"127.0.0.1","listen_port":%d}]}`, address.(*windows.SockaddrInet4).Port))
	err = configuration.CheckListeners(data, 0, listenerProcess, nil)
	if err == nil || !strings.Contains(err.Error(), "10013") || strings.Contains(err.Error(), "reserved") {
		t.Fatal(err)
	}
}

func TestUpdateErrorRedaction(t *testing.T) {
	b := Backend{updates: make(map[string]release.State)}
	b.setUpdate("app", "installError", "", "download package: https://example.test/path?sig=private", 0)
	if strings.Contains(fmt.Sprint(b.logs, b.updates), "private") || !strings.Contains(fmt.Sprint(b.logs), "download package") {
		t.Fatal("unexpected update diagnostics")
	}
}
