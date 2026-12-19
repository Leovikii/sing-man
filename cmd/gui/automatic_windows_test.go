package main

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Leovikii/sing-man/internal/winservice"
)

func TestSuccessfulStartRearmsAutomaticPauseAfterManualStop(t *testing.T) {
	b, err := newBackend(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer b.cancel()
	syncFailure := errors.New("service unavailable")
	for _, tc := range []struct {
		mode    string
		started bool
		failure error
		enabled bool
		stopped bool
	}{
		{"always", false, nil, false, true},
		{"smart", true, syncFailure, true, true},
		{"always", true, nil, true, false},
		{"off", true, nil, false, false},
	} {
		if _, err := b.Execute(Command{Kind: "stop"}); err != nil {
			t.Fatal(err)
		}
		err := b.setAutoPause(b.context, func(_ context.Context, request winservice.Request) (winservice.Response, error) {
			if request.Operation != winservice.SetAutoPause || request.AutoPause != tc.enabled {
				t.Fatalf("mode %s, started %v: unexpected service request %+v", tc.mode, tc.started, request)
			}
			return winservice.Response{}, tc.failure
		}, tc.mode, tc.started)
		if !errors.Is(err, tc.failure) || b.autoStopped != tc.stopped {
			t.Fatalf("mode %s, started %v: error = %v, stopped = %v", tc.mode, tc.started, err, b.autoStopped)
		}
	}
}

func TestPolicySwitchRetainsPendingRecovery(t *testing.T) {
	b, err := newBackend(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b.state.Profiles = []Profile{{ID: "p"}}
	b.state.Active, b.coreVersion, b.state.AutoConnect = "p", "1.14.8", "always"
	b.pausedAt = -winservice.UptimeMillis()
	b.sleeping = true
	b.automaticRouteMu.Lock()
	defer b.automaticRouteMu.Unlock()
	defer b.cancel()
	set := func(mode string) {
		t.Helper()
		if _, err := b.Execute(Command{Kind: "saveSettings", Settings: desktopSettings{AutoConnect: &mode}}); err != nil {
			t.Fatal(err)
		}
	}
	set("smart")
	if b.pausedAt >= 0 || b.cancelAutomatic != nil {
		t.Fatal("sleep pause lost or started before wake")
	}
	b.sleeping = false
	b.pausedAt = winservice.UptimeMillis()
	set("always")
	if b.cancelAutomatic == nil || b.pausedAt == 0 {
		t.Fatal("lost route wait")
	}
	set("off")
	if b.cancelAutomatic != nil || b.pausedAt != 0 {
		t.Fatal("still waiting after off")
	}
	set("smart")
	if b.cancelAutomatic != nil {
		t.Fatal("created a recovery without intent")
	}
}

func TestSmartRetryBound(t *testing.T) {
	for _, tc := range []struct {
		result        string
		portal, stale bool
		calls         int
	}{
		{"networkTimeout", false, false, 2}, {"networkUnverified", false, false, 2}, {"standby", false, false, 1}, {"", false, false, 1}, {"networkUnverified", true, false, 0}, {"networkTimeout", false, true, 1},
	} {
		n := 0
		retrySmartProbe(t.Context(), 0, func() bool { return !tc.stale }, func() bool { return tc.portal }, func() string { n++; return tc.result })
		if n != tc.calls {
			t.Fatal(tc, n)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	n := 0
	retrySmartProbe(ctx, time.Minute, func() bool { return true }, func() bool { return false }, func() string { n++; cancel(); return "networkTimeout" })
	if n != 1 {
		t.Fatal(n)
	}
}

func TestDashboardRequiresVisibleAwakeWindow(t *testing.T) {
	b, err := newBackend(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer b.cancel()
	b.setDashboardVisible(true)
	if !b.dashboardActive() {
		t.Fatal("visible window should probe")
	}
	b.suspendAutomaticConnection()
	if b.dashboardActive() {
		t.Fatal("asleep")
	}
	b.setDashboardVisible(false)
	b.resumeAutomaticConnection()
	if b.dashboardActive() {
		t.Fatal("resume in tray")
	}
	b.setDashboardVisible(true)
	if !b.dashboardActive() {
		t.Fatal("restore")
	}
}

func TestDuplicateWakeCoalesces(t *testing.T) {
	b, err := newBackend(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer b.cancel()
	b.resumeAutomaticConnection()
	<-b.dashboardWake
	b.resumeAutomaticConnection()
	if len(b.dashboardWake) > 0 {
		t.Fatal("duplicate resume")
	}
	b.suspendAutomaticConnection()
	b.resumeAutomaticConnection()
	if len(b.dashboardWake) != 1 || b.sleeping {
		t.Fatal("new suspend/resume suppressed")
	}
	<-b.dashboardWake
	b.lastResume--
	b.pausedAt = -winservice.UptimeMillis()
	b.resumeAutomaticConnection()
	if len(b.dashboardWake) != 1 {
		t.Fatal("service pause newer than previous wake was ignored")
	}
}

func TestFollowDefaultRoutesRecoversWithoutRepeatingSameRoute(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var route atomic.Uint64
	registered := make(chan chan struct{}, 1)
	unregistered := make(chan struct{})
	reads := make(chan uint64, 10)
	attempts := make(chan bool, 10)
	go followDefaultRoutes(ctx, 10*time.Millisecond, func() (map[defaultRoute]struct{}, error) {
		current := route.Load()
		reads <- current
		if current == 0 {
			return nil, nil
		}
		return map[defaultRoute]struct{}{{LUID: current}: {}}, nil
	}, func(wake chan struct{}) (func(), error) {
		registered <- wake
		return func() { close(unregistered) }, nil
	}, nil, nil, false, func(ready bool, _ func() bool) bool {
		attempts <- ready
		return ready && route.Load() == 2
	})
	waitAttempt := func(want bool) {
		t.Helper()
		select {
		case attempt := <-attempts:
			if attempt != want {
				t.Fatalf("attempt with route ready = %v, want %v", attempt, want)
			}
		case <-ctx.Done():
			t.Fatal("no automatic connection attempt")
		}
	}
	waitAttempt(false)
	var wake chan struct{}
	select {
	case wake = <-registered:
	case <-ctx.Done():
		t.Fatal("route listener was not registered")
	}
	for _, want := range []uint64{0, 1, 1, 2} {
		switch want {
		case 1, 2:
			route.Store(want)
			wake <- struct{}{}
		}
		select {
		case got := <-reads:
			if got != want {
				t.Fatalf("read route %d, want %d", got, want)
			}
		case <-ctx.Done():
			t.Fatal("route snapshot was not read")
		}
	}
	waitAttempt(true)
	waitAttempt(true)
	select {
	case <-unregistered:
	case <-ctx.Done():
		t.Fatal("route listener still active after connection")
	}
	select {
	case <-attempts:
		t.Fatal("same default route triggered another connection attempt")
	default:
	}
}

func TestManualStopCancelsRouteWaitAndBlocksWake(t *testing.T) {
	b, err := newBackend(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer b.cancel()
	b.state.Profiles = []Profile{{ID: "p"}}
	b.state.Active, b.coreVersion = "p", "1.14.8"
	ctx, cancel := context.WithCancel(b.context)
	defer cancel()
	b.cancelAutomatic = cancel
	registered := make(chan struct{})
	unregistered := make(chan struct{})
	go followDefaultRoutes(ctx, time.Hour, func() (map[defaultRoute]struct{}, error) { return nil, nil },
		func(chan struct{}) (func(), error) {
			close(registered)
			return func() { close(unregistered) }, nil
		}, nil, nil, false, func(bool, func() bool) bool { return false })
	select {
	case <-registered:
	case <-time.After(5 * time.Second):
		t.Fatal("route listener was not registered")
	}
	if _, err := b.Execute(Command{Kind: "stop"}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-unregistered:
	case <-time.After(5 * time.Second):
		t.Fatal("route listener still active after manual stop")
	}
	b.cancelAutomatic = nil
	b.resumeAutomaticConnection()
	if b.cancelAutomatic != nil {
		t.Fatal("wake started automatic connection after manual stop")
	}
}

func TestWindowsDefaultRouteNotificationRegistration(t *testing.T) {
	if _, err := winservice.ReadDefaultRoutes(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		unwatch, err := winservice.WatchDefaultRoutes(make(chan struct{}, 1))
		if err != nil {
			t.Fatal(err)
		}
		unwatch()
	}
}

func TestConnectivityChangeRetriesSamePhysicalRoute(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	listener := make(chan chan struct{}, 1)
	attempts := make(chan struct{}, 2)
	done := make(chan struct{})
	unwatched := make(chan struct{})
	go func() {
		defer close(done)
		count := 0
		followDefaultRoutes(ctx, time.Millisecond, func() (map[defaultRoute]struct{}, error) {
			return map[defaultRoute]struct{}{{LUID: 1}: {}}, nil
		}, func(chan struct{}) (func(), error) {
			return func() { close(unwatched) }, nil
		}, func(events chan struct{}) (func(), error) {
			listener <- events
			return func() {}, nil
		}, nil, true, func(ready bool, _ func() bool) bool {
			if !ready {
				return false
			}
			count++
			attempts <- struct{}{}
			return count == 2
		})
	}()
	events := <-listener
	select {
	case <-attempts:
	case <-ctx.Done():
		t.Fatal("initial probe did not run")
	}
	events <- struct{}{}
	select {
	case <-unwatched:
	case <-ctx.Done():
		t.Fatal("connectivity change did not retry and release the route watcher")
	}
	<-done
}

func TestAutomaticRecoveryUsesTheSelectedMode(t *testing.T) {
	for _, tc := range []struct {
		mode, decision string
		probes, starts int
		finished       bool
	}{
		{"smart", "networkUnverified", 1, 0, false},
		{"smart", "standby", 1, 0, false},
		{"smart", "", 1, 1, true},
		{"always", "networkUnverified", 0, 1, true},
	} {
		t.Run(tc.mode+"/"+tc.decision, func(t *testing.T) {
			b, err := newBackend(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer b.cancel()
			b.state.Profiles = []Profile{{ID: "test"}}
			b.state.Active, b.coreVersion, b.state.AutoConnect = "test", "1.14.8", tc.mode
			b.pausedAt = winservice.UptimeMillis()
			probes, starts := 0, 0
			finished := b.tryAutomaticConnection(b.context, true, func() bool { return true }, func(context.Context) string {
				probes++
				return tc.decision
			}, func(context.Context, string) error {
				starts++
				return nil
			})
			if probes != tc.probes || starts != tc.starts || finished != tc.finished || (b.pausedAt == 0) != (tc.finished || tc.decision == "standby") {
				t.Fatalf("probes=%d, starts=%d, finished=%v, pausedAt=%d", probes, starts, finished, b.pausedAt)
			}
		})
	}
}

func TestRecoveryRequiresPriorPauseAndPowerResume(t *testing.T) {
	b, err := newBackend(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer b.cancel()
	b.state.Profiles = []Profile{{ID: "test"}}
	b.state.Active, b.coreVersion, b.state.AutoConnect = "test", "1.14.8", "always"
	b.resumeAutomaticConnection()
	if b.cancelAutomatic != nil {
		t.Fatal("wake started a kernel that was already stopped")
	}
	b.pausedAt = -(b.lastResume + 1000)
	b.startAutomaticConnection(false)
	if b.cancelAutomatic != nil {
		t.Fatal("sleep-paused kernel may only recover after a newer wake")
	}
}

func TestSmartStandbyRechecksAndDiscardsStaleStart(t *testing.T) {
	b, err := newBackend(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer b.cancel()
	b.state.Profiles = []Profile{{ID: "p"}}
	b.state.Active, b.coreVersion, b.state.AutoConnect = "p", "1.14.8", "smart"
	ctx, cancel := context.WithTimeout(b.context, 3*time.Second)
	defer cancel()
	b.cancelAutomatic = cancel
	b.automaticWake = make(chan struct{}, 1)
	var routeEvents, connectivity chan struct{}
	var probes, starts int
	route := uint64(1)
	followDefaultRoutes(ctx, time.Millisecond, func() (map[defaultRoute]struct{}, error) {
		return map[defaultRoute]struct{}{{LUID: route}: {}}, nil
	}, func(events chan struct{}) (func(), error) {
		routeEvents = events
		return func() {}, nil
	}, func(events chan struct{}) (func(), error) {
		connectivity = events
		return func() {}, nil
	}, b.automaticWake, false, func(ready bool, current func() bool) bool {
		done := b.tryAutomaticConnection(ctx, ready, current, func(context.Context) string {
			probes++
			switch probes {
			case 1, 3:
				return "standby"
			case 2:
				route++
				routeEvents <- struct{}{}
			case 4:
				connectivity <- struct{}{}
			}
			return ""
		}, func(context.Context, string) error {
			starts++
			return nil
		})
		if probes == 1 || probes == 3 {
			if b.status != "standby" || done {
				t.Fatal("standby ended monitoring")
			}
			if probes == 1 {
				b.suspendAutomaticConnection()
				b.resumeAutomaticConnection()
			} else {
				connectivity <- struct{}{}
			}
		}
		return done
	})
	if probes != 5 || starts != 1 || ctx.Err() != nil {
		t.Fatalf("probes=%d starts=%d err=%v", probes, starts, ctx.Err())
	}
}

func TestStandbyProfileAndPolicyChanges(t *testing.T) {
	b, err := newBackend(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer b.cancel()
	b.state.Profiles = []Profile{{ID: "p"}}
	b.state.Active, b.state.AutoConnect, b.status = "p", "smart", "standby"
	ctx, cancel := context.WithCancel(b.context)
	defer cancel()
	b.cancelAutomatic = cancel
	if _, err := b.Execute(Command{Kind: "selectProfile", ID: "p"}); err != nil {
		t.Fatal(err)
	}
	if ctx.Err() != nil || b.status != "standby" {
		t.Fatal("editing canceled standby")
	}
	off := "off"
	if _, err := b.Execute(Command{Kind: "saveSettings", Settings: desktopSettings{AutoConnect: &off}}); err != nil {
		t.Fatal(err)
	}
	if ctx.Err() == nil || b.status == "standby" || b.cancelAutomatic != nil {
		t.Fatal("disabling smart mode retained standby")
	}
}

func TestManualStopDuringSmartProbe(t *testing.T) {
	b, err := newBackend(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer b.cancel()
	b.state.Profiles = []Profile{{ID: "p"}}
	b.state.Active, b.state.AutoConnect, b.coreVersion = "p", "smart", "1.14.8"
	ctx, cancel := context.WithCancel(b.context)
	defer cancel()
	b.cancelAutomatic = cancel
	done := b.tryAutomaticConnection(ctx, true, func() bool { return true }, func(context.Context) string {
		if _, err := b.Execute(Command{Kind: "stop"}); err != nil {
			t.Fatal(err)
		}
		return ""
	}, func(context.Context, string) error {
		t.Fatal("started after manual stop")
		return nil
	})
	if !done || !b.autoStopped || ctx.Err() == nil {
		t.Fatal("manual stop did not cancel detection")
	}
}
