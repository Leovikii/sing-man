package main

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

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
		return map[defaultRoute]struct{}{{luid: current}: {}}, nil
	}, func(wake chan struct{}) (func(), error) {
		registered <- wake
		return func() { close(unregistered) }, nil
	}, func(ready bool) bool {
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
	b.automaticStarted = true
	ctx, cancel := context.WithCancel(b.context)
	defer cancel()
	b.cancelAutomatic = cancel
	registered := make(chan struct{})
	unregistered := make(chan struct{})
	go followDefaultRoutes(ctx, time.Hour, func() (map[defaultRoute]struct{}, error) { return nil, nil },
		func(chan struct{}) (func(), error) {
			close(registered)
			return func() { close(unregistered) }, nil
		}, func(bool) bool { return false })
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
	if _, err := defaultRoutes(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		unwatch, err := watchDefaultRoutes(make(chan struct{}, 1))
		if err != nil {
			t.Fatal(err)
		}
		unwatch()
	}
}
