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
	}, nil, nil, false, func(ready bool) bool {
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
	for _, want := range []uint64{0, 0, 1, 1, 2} {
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
		}, nil, nil, false, func(bool) bool { return false })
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
		}, nil, true, func(ready bool) bool {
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
		{"smart", "standby", 1, 0, true},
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
			finished := b.tryAutomaticConnection(b.context, true, func(context.Context) string {
				probes++
				return tc.decision
			}, func(context.Context, string) error {
				starts++
				return nil
			})
			if probes != tc.probes || starts != tc.starts || finished != tc.finished || (b.pausedAt == 0) != tc.finished {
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
