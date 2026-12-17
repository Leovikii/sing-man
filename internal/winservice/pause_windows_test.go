package winservice

import (
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestRouteLossRequiresContinuousAbsenceAfterAWorkingRoute(t *testing.T) {
	var loss routeLoss
	now := time.Now()
	for _, step := range []struct {
		at           time.Duration
		known, ready bool
		wait         time.Duration
		pause        bool
	}{
		{0, true, false, 0, false},
		{time.Second, true, true, 0, false},
		{2 * time.Second, true, false, routeLossDelay, false},
		{3 * time.Second, true, true, 0, false},
		{4 * time.Second, true, false, routeLossDelay, false},
		{7 * time.Second, false, false, 0, false},
		{8 * time.Second, true, false, routeLossDelay, false},
		{11 * time.Second, true, false, time.Second, false},
		{12 * time.Second, true, false, 0, true},
	} {
		if wait, pause := loss.observe(step.known, step.ready, now.Add(step.at)); wait != step.wait || pause != step.pause {
			t.Fatalf("at %v: observe = %v, %v, want %v, %v", step.at, wait, pause, step.wait, step.pause)
		}
	}
}

func TestPauseStateOutlivesServiceView(t *testing.T) {
	token, writer, err := newPauseState("Local")
	if err != nil {
		t.Fatal(err)
	}
	reader, err := OpenPauseState(token)
	if err != nil {
		writer.Close()
		t.Fatal(err)
	}
	defer reader.Close()
	if got := reader.PausedAt(); got != 0 {
		t.Fatalf("initial pause time = %d", got)
	}
	start := -UptimeMillis()
	atomic.StoreInt64(writer.value(), start)
	writer.Close()
	if got := reader.PausedAt(); got != start {
		t.Fatalf("pause time after writer closed = %d, want %d", got, start)
	}
}

func TestSuspendStopsAnArmedCoreAndStartsServiceIdleTimeout(t *testing.T) {
	_, state, err := newPauseState("Local")
	if err != nil {
		t.Fatal(err)
	}
	defer state.Close()
	system, err := windows.GetSystemDirectory()
	if err != nil {
		t.Fatal(err)
	}
	core, err := startProcess(filepath.Join(system, "ping.exe"), system, []string{"-n", "15", "127.0.0.1"}, false, func([]byte) {})
	if err != nil {
		t.Fatal(err)
	}
	defer core.stopAndWait()
	e := &engine{core: core, pause: state, pauseBegan: UptimeMillis()}
	session := &controlSession{activity: make(chan struct{}, 1)}
	session.current.Store(e)
	policy := newPausePolicy(session)
	defer policy.close()

	policy.sleep = UptimeMillis()
	policy.update()
	if state.PausedAt() != 0 || !e.isRunning() {
		t.Fatal("suspend paused a kernel with the automatic policy disabled")
	}
	e.autoPause = true
	policy.update()
	if state.PausedAt() != 0 || !e.isRunning() {
		t.Fatal("enabling the policy replayed an earlier suspend")
	}
	e.awaitingPolicy = true
	e.autoPause = false
	session.operation.Lock()
	policy.sleep = UptimeMillis()
	policy.update()
	session.operation.Unlock()
	policy.update()
	if policy.sleep == 0 || !e.isRunning() {
		t.Fatal("suspend lost during proxy handoff")
	}
	policy.resume()
	if policy.sleep != 0 || !policy.refresh {
		t.Fatal("resume retained a pending suspend")
	}
	if _, err := e.execute(t.Context(), Request{Operation: SetAutoPause, AutoPause: true}); err != nil {
		t.Fatal(err)
	}
	policy.update()
	if !e.isRunning() {
		t.Fatal("stale suspend paused the kernel after wake")
	}
	policy.sleep = UptimeMillis()
	policy.update()
	if state.PausedAt() >= 0 || e.isRunning() || policy.routes != nil {
		t.Fatal("suspend did not record the pause, stop the kernel, and release route notifications")
	}
	if remaining := session.idleRemaining(idleDelay); remaining <= 0 || remaining > idleDelay {
		t.Fatalf("idle timeout after pause = %v, want within %v", remaining, idleDelay)
	}
}

func TestWatchRetryBound(t *testing.T) {
	for i := range 6 {
		if (WatchRetry(i) != nil) != (i < 4) {
			t.Fatal(i)
		}
	}
}
