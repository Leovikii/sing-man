package winservice

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Leovikii/sing-man/internal/dashboard"
	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
)

func TestObserveTimeoutKeepsTheNextRPCAligned(t *testing.T) {
	controller, service := net.Pipe()
	defer service.Close()
	if err := service.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	client := &Client{conn: controller, rpc: make(chan struct{}, 1), responses: make(chan Response, 1), done: make(chan struct{})}
	defer client.Close()
	go client.read()
	received := make(chan error, 1)
	go func() {
		var request Request
		received <- ReadFrame(service, &request)
	}()
	request := Request{Operation: Status}
	first := make(chan error, 1)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() {
		_, err := client.Observe(ctx, request)
		first <- err
	}()
	if err := <-received; err != nil {
		t.Fatal(err)
	}
	cancel()
	if err := <-first; !errors.Is(err, context.Canceled) {
		t.Fatalf("observe error = %v", err)
	}
	for _, operation := range []Operation{Stop, Restart} {
		deadline, cancelWait := context.WithTimeout(t.Context(), 30*time.Millisecond)
		result, err := client.Call(deadline, Request{Operation: operation})
		cancelWait()
		if !errors.Is(err, context.DeadlineExceeded) || result.ConfirmsStopped(err) {
			t.Fatalf("queued %s gave a confirmed stop or missed its deadline: %+v, %v", operation, result, err)
		}
	}
	if err := WriteFrame(service, Response{Status: Snapshot{PID: 111}}); err != nil {
		t.Fatalf("late status reply closed the pipe: %v", err)
	}
	go func() {
		var next Request
		if err := ReadFrame(service, &next); err == nil && next.Operation == Restart {
			_ = WriteFrame(service, Response{Error: "new configuration could not start"})
		}
	}()
	next, cancelNext := context.WithTimeout(t.Context(), time.Second)
	defer cancelNext()
	if result, err := client.Call(next, Request{Operation: Restart}); err == nil || !result.ConfirmsStopped(err) {
		t.Fatalf("failed restart with a confirmed exit = %+v, %v", result, err)
	}
}

func TestDiagnosticTailPreservesUTF8(t *testing.T) {
	line := strings.Repeat("界", 300) + "!"
	want := strings.Repeat("界", 249) + "!"
	d := newCoreDiagnostics(nil)
	d.record("ERROR " + line)
	for _, got := range []string{diagnosticTail(line), strings.TrimPrefix(d.startupError(""), "sing-box startup failed: ")} {
		if !utf8.ValidString(got) || got != want {
			t.Fatalf("diagnostic tail is invalid: %d bytes, valid UTF-8: %v", len(got), utf8.ValidString(got))
		}
	}
}

func TestStartupFailureBeforeProxyHandoff(t *testing.T) {
	root := t.TempDir()
	exited := make(chan Snapshot, 1)
	e := &engine{root: root, run: root, work: root}
	e.notify = func(event string) {
		if event == "coreExited" {
			exited <- e.snapshot()
		}
	}
	defer e.stop()
	if err := os.Mkdir(filepath.Dir(e.executable()), 0700); err != nil {
		t.Fatal(err)
	}
	exe, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.executable(), exe, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"immediate.json", "delayed.json"} {
		file := filepath.Join(root, name)
		if err := os.WriteFile(file, []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
		err := e.start(t.Context(), file, "proxy")
		var got string
		if name == "immediate.json" {
			if err == nil {
				t.Fatal("early exit accepted")
			}
			got = err.Error()
		} else {
			if err != nil || e.snapshot().PID == 0 {
				t.Fatalf("did not reach proxy handoff: %v", err)
			}
			select {
			case status := <-exited:
				got = status.LastError
			case <-time.After(5 * time.Second):
				t.Fatal("no exit event")
			}
		}
		if !strings.Contains(got, "EOF") || strings.Contains(got, "private") || strings.Contains(got, "sensitive") {
			t.Fatalf("%s: %q", name, got)
		}
	}
}

func TestUnconfirmedStopKeepsRunningSnapshot(t *testing.T) {
	p := &process{pid: 123, done: make(chan struct{})}
	e := &engine{core: p}
	if _, err := e.execute(t.Context(), Request{Operation: Stop}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("stop with no exit confirmation = %v", err)
	}
	if status := e.snapshot(); status.PID != p.pid {
		t.Fatalf("unconfirmed stop lost the running process: %+v", status)
	}
	close(p.done)
	if _, err := e.execute(t.Context(), Request{Operation: Stop}); err != nil || e.isRunning() {
		t.Fatalf("stop retry after exit failed: %v", err)
	}
}

func TestObserveClosesAnUnresponsiveProbeAtItsHardDeadline(t *testing.T) {
	controller, service := net.Pipe()
	defer service.Close()
	defer controller.Close()
	service.SetDeadline(time.Now().Add(2 * time.Second))
	client := &Client{conn: controller, rpc: make(chan struct{}, 1), responses: make(chan Response, 1), done: make(chan struct{})}
	go client.read()
	request := Request{Operation: Status}
	received := make(chan error, 1)
	go func() { received <- ReadFrame(service, new(Request)) }()
	errCh := make(chan error, 1)
	go func() {
		_, err := client.observe(t.Context(), request, 100*time.Millisecond)
		errCh <- err
	}()
	if err := <-received; err != nil {
		t.Fatal(err)
	}
	if err := <-errCh; !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("hard deadline: %v", err)
	}
	select {
	case <-client.Done():
	case <-time.After(time.Second):
		t.Fatal("unresponsive connection was left open")
	}
}

func TestDiagnosticsKeepsOnlyDashboardStateAfterStartup(t *testing.T) {
	d := newCoreDiagnostics([]dashboard.Endpoint{{Path: "/dashboard/", LogTag: "panel"}})
	if d.record("ERROR startup error excerpt") || !strings.Contains(d.startupError(""), "startup error excerpt") {
		t.Fatal("startup diagnostics were not retained locally")
	}
	e := engine{core: &process{pid: 1, done: make(chan struct{})}, diag: d, awaitingPolicy: true}
	if _, err := e.execute(t.Context(), Request{Operation: SetAutoPause}); err != nil {
		t.Fatal(err)
	}
	for range 1000 {
		if d.record("outbound connection accepted") {
			t.Fatal("ordinary kernel traffic changed dashboard state")
		}
	}
	if d.startupError("") != "" || e.snapshot().LastError != "" {
		t.Fatal("the service retained post-startup traffic logs")
	}
	if !d.record("service/api[panel]: updating dashboard from URL: https://example.org") ||
		d.record("service/api[panel]: updating dashboard from URL: https://example.org") {
		t.Fatal("dashboard should emit an event only when status changes")
	}
	if state, revision := d.dashboard(); state["service/api[panel]"] != dashboard.Downloading || revision != 1 {
		t.Fatalf("dashboard snapshot = %+v (%d)", state, revision)
	}
	if !d.record("service/api[panel]: update dashboard: download failed") {
		t.Fatal("dashboard download failure was not reported")
	}
}

func TestStatusUsesCachedVersionUntilKernelChanges(t *testing.T) {
	e := &engine{root: t.TempDir()}
	dir := filepath.Join(e.root, "core")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	version := filepath.Join(dir, "version")
	for _, next := range []string{"1.14.7", "1.14.8"} {
		if err := os.WriteFile(version, []byte(next), 0o600); err != nil {
			t.Fatal(err)
		}
		if next != "1.14.7" && e.snapshot().Version != "1.14.7" {
			t.Fatal("status reread the installed version")
		}
		e.refreshVersion()
		if got := e.snapshot().Version; got != next {
			t.Fatalf("version = %q, want %q", got, next)
		}
	}
	if err := os.Remove(version); err != nil {
		t.Fatal(err)
	}
	e.refreshVersion()
	if e.snapshot().Version != "" {
		t.Fatal("removed core still reported its cached version")
	}
}

func TestControlSessionForwardsPowerNotifications(t *testing.T) {
	controller, service := net.Pipe()
	defer controller.Close()
	defer service.Close()
	if err := controller.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	session := controlSession{activity: make(chan struct{}, 1), eventWake: make(chan struct{}, 1)}
	session.conn.Store(&service)
	go session.flushEvents(t.Context())
	session.beginWork()
	controls := make(chan svc.ChangeRequest, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		session.waitForStop(t.Context().Done(), controls, nil, svc.Status{}, time.Minute)
	}()
	for _, event := range []struct {
		kind uint32
		name string
	}{{4, "suspend"}, {18, "resume"}, {4, "suspend"}, {7, "resume"}} {
		controls <- svc.ChangeRequest{Cmd: svc.PowerEvent, EventType: event.kind}
		var response Response
		if err := ReadFrame(controller, &response); err != nil || response.Event != event.name {
			t.Fatalf("power event %d = %+v, %v", event.kind, response, err)
		}
	}
	controls <- svc.ChangeRequest{Cmd: svc.PreShutdown}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("service did not leave its control loop on preshutdown")
	}
}

func TestPowerSuspendsAndCoalescesDashboardEvents(t *testing.T) {
	controller, service := net.Pipe()
	defer controller.Close()
	defer service.Close()
	session := controlSession{eventWake: make(chan struct{}, 1)}
	session.conn.Store(&service)
	go session.flushEvents(t.Context())
	read := func(timeout time.Duration) (Response, error) {
		t.Helper()
		controller.SetReadDeadline(time.Now().Add(timeout))
		var response Response
		err := ReadFrame(controller, &response)
		return response, err
	}
	session.powerEvent("suspend")
	if response, err := read(time.Second); err != nil || response.Event != "suspend" {
		t.Fatalf("suspend = %+v, %v", response, err)
	}
	for range 20 {
		session.notify("dashboard")
	}
	if response, err := read(200 * time.Millisecond); err == nil {
		t.Fatalf("event sent during suspend: %+v", response)
	}
	session.powerEvent("resume")
	for _, want := range []string{"resume", "dashboard"} {
		if response, err := read(time.Second); err != nil || response.Event != want {
			t.Fatalf("want %s, got %+v, %v", want, response, err)
		}
	}
	if response, err := read(200 * time.Millisecond); err == nil {
		t.Fatalf("duplicate event after resume: %+v", response)
	}
}

func TestEventTimeoutPreservesNamedPipeFrames(t *testing.T) {
	path := fmt.Sprintf("%s-event-test-%d", Pipe, os.Getpid())
	listener, err := winio.ListenPipe(path, &winio.PipeConfig{MessageMode: true, OutputBufferSize: 8 << 10})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	accepted := make(chan net.Conn, 1)
	go func() {
		peer, _ := listener.Accept()
		accepted <- peer
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	controller, err := winio.DialPipeContext(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer controller.Close()
	var service net.Conn
	select {
	case service = <-accepted:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if service == nil {
		t.Fatal("named pipe accept failed")
	}
	defer service.Close()
	deadline, _ := ctx.Deadline()
	controller.SetReadDeadline(deadline)
	session := controlSession{eventWake: make(chan struct{}, 1)}
	session.conn.Store(&service)
	sent := 0
	for sent < 4096 && session.writeEvent("dashboard") {
		sent++
	}
	if sent == 0 || sent == 4096 {
		t.Fatalf("pipe did not apply backpressure after %d events", sent)
	}
	for range sent {
		var event Response
		if err := ReadFrame(controller, &event); err != nil || event.Event != "dashboard" {
			t.Fatalf("event before timeout = %+v, %v", event, err)
		}
	}
	want := Response{Status: Snapshot{PID: 123}}
	if err := session.write(service, want); err != nil {
		t.Fatalf("RPC write after timeout: %v", err)
	}
	var got Response
	if err := ReadFrame(controller, &got); err != nil || got.Status.PID != want.Status.PID || got.Event != "" {
		t.Fatalf("RPC response after timeout = %+v, %v", got, err)
	}
	controller.Close()
	session.writeEvent("coreExited")
	if _, err := service.Write([]byte("closed")); err == nil {
		t.Fatal("event write did not close a broken connection")
	}
}

func TestControlSessionWaitsForActivityToEnd(t *testing.T) {
	const delay = 35 * time.Millisecond
	session := controlSession{activity: make(chan struct{}, 1)}
	session.beginWork()
	abort := make(chan struct{})
	defer close(abort)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		session.waitForStop(abort, nil, nil, svc.Status{}, delay)
	}()
	select {
	case <-stopped:
		t.Fatal("service exited during an operation")
	case <-time.After(3 * delay):
	}
	session.finishWork()
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("service did not exit after becoming idle")
	}
	if session.beginWork() {
		t.Fatal("idle shutdown admitted a new request")
	}
}

func TestClientKeepsLifecycleEventsAndNewestDashboard(t *testing.T) {
	client := &Client{events: make(chan Response), eventWake: make(chan struct{}, 1), done: make(chan struct{})}
	defer close(client.done)
	for i := 1; i <= 32; i++ {
		client.queueEvent(Response{Event: "dashboard", Status: Snapshot{DashboardRevision: uint64(i)}})
	}
	client.queueEvent(Response{Event: "coreExited"})
	client.queueEvent(Response{Event: "suspend"})
	client.queueEvent(Response{Event: "resume"})
	go client.deliverEvents()
	for _, want := range []string{"dashboard", "coreExited", "resume"} {
		select {
		case got := <-client.Events():
			if got.Event != want || want == "dashboard" && got.Status.DashboardRevision != 32 {
				t.Fatalf("event = %+v, want %q", got, want)
			}
		case <-time.After(time.Second):
			t.Fatalf("missing event %q", want)
		}
	}
}

func TestControlSessionRPCAndDisconnect(t *testing.T) {
	path := fmt.Sprintf("%s-session-test-%d", Pipe, os.Getpid())
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	// In production the listener's SYSTEM token owns the pipe instances.
	config := winio.PipeConfig{
		SecurityDescriptor: pipeDACL + "(A;;GA;;;" + user.User.Sid.String() + ")" + pipeIntegrity,
		MessageMode:        true, OutputBufferSize: 8 << 10,
	}
	listener, err := winio.ListenPipe(path, &config)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	root := t.TempDir()
	session := controlSession{activity: make(chan struct{}, 1), eventWake: make(chan struct{}, 1)}
	session.powerEvent("suspend")
	session.notify("dashboard")
	go session.flushEvents(ctx)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		session.serve(ctx, listener, root)
	}()
	conn, err := winio.DialPipeAccessImpLevel(ctx, path, pipeAccess, winio.PipeImpLevelIdentification)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if deadline, ok := ctx.Deadline(); ok {
		if err := conn.SetDeadline(deadline); err != nil {
			t.Fatal(err)
		}
	}
	call := func(request Request) Response {
		t.Helper()
		if err := WriteFrame(conn, request); err != nil {
			t.Fatal(err)
		}
		for {
			var result Response
			if err := ReadFrame(conn, &result); err != nil {
				t.Fatal(err)
			}
			if result.Event == "" {
				return result
			}
		}
	}
	if result := call(Request{Operation: Handshake, Protocol: Protocol}); result.Error != "" {
		t.Fatalf("handshake: %s", result.Error)
	}
	var event Response
	if err := ReadFrame(conn, &event); err != nil || event.Event != "dashboard" {
		t.Fatalf("handshake did not release held dashboard event: %+v, %v", event, err)
	}
	if result := call(Request{Operation: Status}); result.Error != "" || result.Status.PID != 0 {
		t.Fatalf("idle status: %+v", result)
	}
	session.powerEvent("suspend")
	if err := ReadFrame(conn, &event); err != nil || event.Event != "suspend" {
		t.Fatalf("suspend event = %+v, %v", event, err)
	}
	session.notify("dashboard")
	if err := WriteFrame(conn, Request{Operation: Status}); err != nil {
		t.Fatal(err)
	}
	status, dashboardEvent := false, false
	for range 2 {
		var frame Response
		if err := ReadFrame(conn, &frame); err != nil {
			t.Fatal(err)
		}
		status = status || frame.Event == "" && frame.Error == ""
		dashboardEvent = dashboardEvent || frame.Event == "dashboard"
	}
	if !status || !dashboardEvent {
		t.Fatalf("next RPC did not restore dashboard events: status %v, dashboard event %v", status, dashboardEvent)
	}
	if result := call(Request{Operation: SyncProxyBackup}); result.Error != "" {
		t.Fatalf("clear proxy snapshot: %s", result.Error)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-stopped:
	case <-ctx.Done():
		t.Fatal("service session did not exit after the controller disconnected")
	}
}
