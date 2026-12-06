package winservice

import (
	"context"
	"fmt"
	"net"
	"os"
	"testing"
	"time"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
)

func TestControlSessionForwardsPowerNotifications(t *testing.T) {
	controller, service := net.Pipe()
	defer controller.Close()
	defer service.Close()
	if err := controller.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	session := controlSession{activity: make(chan struct{}, 1)}
	session.conn.Store(&service)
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
	}{{4, "suspend"}, {18, "resume"}} {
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

func TestClientKeepsLifecycleEventsWhileLogsArePending(t *testing.T) {
	client := &Client{events: make(chan string), eventWake: make(chan struct{}, 1), done: make(chan struct{})}
	defer close(client.done)
	for range 32 {
		client.queueEvent("logs")
	}
	client.queueEvent("coreExited")
	client.queueEvent("resume")
	go client.deliverEvents()
	for _, want := range []string{"logs", "coreExited", "resume"} {
		select {
		case got := <-client.Events():
			if got != want {
				t.Fatalf("event = %q, want %q", got, want)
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
	config := winio.PipeConfig{SecurityDescriptor: pipeDACL + "(A;;GA;;;" + user.User.Sid.String() + ")" + pipeIntegrity}
	listener, err := winio.ListenPipe(path, &config)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	root := t.TempDir()
	session := controlSession{activity: make(chan struct{}, 1)}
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
		var result Response
		if err := ReadFrame(conn, &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	if result := call(Request{Operation: Handshake, Protocol: Protocol}); result.Error != "" {
		t.Fatalf("handshake: %s", result.Error)
	}
	if result := call(Request{Operation: Status}); result.Error != "" || result.Status.PID != 0 {
		t.Fatalf("idle status: %+v", result)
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
