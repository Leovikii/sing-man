package main

import (
	"context"
	"log"
	"maps"
	"time"

	"github.com/Leovikii/sing-man/internal/winservice"
)

const routeSettleDelay = 1250 * time.Millisecond
const resumeRecoveryWindow = 30 * time.Second

type defaultRoute = winservice.DefaultRoute

func followDefaultRoutes(ctx context.Context, delay time.Duration, snapshot func() (map[defaultRoute]struct{}, error),
	watch, connectivity func(chan struct{}) (func(), error), resume <-chan struct{}, settleFirst bool, attempt func(bool, func() bool) bool) {
	var previous map[defaultRoute]struct{}
	var checked, wasReady bool
	network := make(chan struct{}, 1)
	wake := make(chan struct{}, 1)
	var stops []func()
	var retry <-chan time.Time
	var retries int
	register := func() bool {
		retry = nil
		before := len(stops)
		for _, source := range []struct {
			name   string
			start  *func(chan struct{}) (func(), error)
			events chan struct{}
		}{{"routes", &watch, wake}, {"connectivity", &connectivity, network}} {
			if *source.start == nil {
				continue
			}
			stop, err := (*source.start)(source.events)
			if err != nil {
				log.Printf("watch %s: %v", source.name, err)
				continue
			}
			stops = append(stops, stop)
			*source.start = nil
		}
		if watch != nil || connectivity != nil {
			retry = winservice.WatchRetry(retries)
			retries++
		}
		return len(stops) > before
	}
	register()
	defer func() {
		for _, stop := range stops {
			stop()
		}
	}()
	try := func(force bool) bool {
		if ctx.Err() != nil {
			return true
		}
		routes, err := snapshot()
		ready := err == nil && len(routes) > 0
		if checked && ready == wasReady && maps.Equal(previous, routes) && (!ready || !force) {
			return false
		}
		checked, wasReady, previous = true, ready, routes
		// Leave pending notifications queued for the settle loop. Interface
		// notifications alone need not mean the default route changed.
		return attempt(ready, func() bool {
			if len(network) != 0 || len(resume) != 0 {
				return false
			}
			if len(wake) != 0 {
				now, err := snapshot()
				if err != nil || !maps.Equal(routes, now) {
					checked = false
					return false
				}
			}
			return true
		})
	}
	if !settleFirst && try(false) {
		return
	}
	var timer *time.Timer
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()
	for {
		force := false
		if !settleFirst {
			select {
			case <-ctx.Done():
				return
			case <-retry:
				// Recheck changes missed before registration succeeded.
				if !register() {
					continue
				}
				force = true
			case <-wake:
			case <-network:
				force = true
			case <-resume:
				force = true
			}
		}
		settleFirst = false
		if timer == nil {
			timer = time.NewTimer(delay)
		} else {
			timer.Reset(delay)
		}
	settle:
		for {
			select {
			case <-ctx.Done():
				return
			case <-retry:
				if register() {
					force = true
				}
			case <-wake:
				timer.Reset(delay)
			case <-network:
				force = true
				timer.Reset(delay)
			case <-resume:
				force = true
				timer.Reset(delay)
			case <-timer.C:
				break settle
			}
		}
		if try(force) {
			return
		}
	}
}

func (b *Backend) suspendAutomaticConnection() {
	b.mu.Lock()
	if b.sleeping {
		b.mu.Unlock()
		return
	}
	b.sleeping = true
	b.mu.Unlock()
	b.wakeDashboard()
	if b.window.Load() != nil {
		b.app.Event.Emit("sing-man:sleep", true)
	}
}

func (b *Backend) resumeAutomaticConnection() {
	now := winservice.UptimeMillis()
	b.mu.Lock()
	if !b.sleeping && b.lastResume >= -b.pausedAt && b.lastResume != 0 && now-b.lastResume < routeSettleDelay.Milliseconds() {
		b.mu.Unlock()
		return
	}
	wasSleeping := b.sleeping
	b.sleeping = false
	b.lastResume = now
	process, client := b.core, b.service
	b.wakingCore = process
	if b.cancelAutomatic != nil {
		select {
		case b.automaticWake <- struct{}{}:
		default:
		}
	}
	b.mu.Unlock()
	b.wakeDashboard()
	if wasSleeping && b.window.Load() != nil {
		b.app.Event.Emit("sing-man:sleep", false)
	}
	if process != nil && client != nil {
		go func() {
			probe, cancel := context.WithTimeout(b.context, 3*time.Second)
			defer cancel()
			b.checkServiceCore(probe, client, process)
		}()
	}
	b.startAutomaticConnection(false)
}

func (b *Backend) automaticAllowed() bool {
	_, configured := b.state.active()
	return !b.autoStopped && configured && b.coreVersion != "" &&
		(b.state.AutoConnect == "smart" || b.state.AutoConnect == "always") &&
		b.status != "recoveryFailed"
}

func (b *Backend) setAutoPause(ctx context.Context, call func(context.Context, winservice.Request) (winservice.Response, error), mode string, started bool) error {
	b.mu.Lock()
	enabled := (started || !b.autoStopped) && (mode == "smart" || mode == "always")
	b.mu.Unlock()
	if _, err := call(ctx, winservice.Request{Operation: winservice.SetAutoPause, AutoPause: enabled}); err != nil {
		return err
	}
	if started {
		b.mu.Lock()
		b.autoStopped = false
		b.mu.Unlock()
	}
	return nil
}

func (b *Backend) cancelAutomaticLocked() {
	if b.cancelAutomatic != nil {
		b.cancelAutomatic()
		b.cancelAutomatic = nil
		b.autoGeneration++
	}
}

func (b *Backend) startAutomaticConnection(cold bool) {
	b.mu.Lock()
	waitingForWake := b.sleeping || b.pausedAt < 0 && b.lastResume < -b.pausedAt
	if (!cold && b.pausedAt == 0) || (waitingForWake && !cold) || b.context.Err() != nil ||
		b.cancelAutomatic != nil || !b.automaticAllowed() || b.core != nil {
		b.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(b.context)
	wake := make(chan struct{}, 1)
	b.automaticWake = wake
	b.cancelAutomatic = cancel
	b.autoGeneration++
	generation := b.autoGeneration
	var connectivity func(chan struct{}) (func(), error)
	if b.state.AutoConnect == "smart" {
		connectivity = winservice.WatchConnectivity
	}
	b.mu.Unlock()
	go func() {
		defer func() {
			cancel()
			b.mu.Lock()
			if b.autoGeneration == generation {
				b.cancelAutomatic = nil
			}
			b.mu.Unlock()
		}()
		b.automaticRouteMu.Lock()
		defer b.automaticRouteMu.Unlock()
		if ctx.Err() == nil {
			followDefaultRoutes(ctx, routeSettleDelay, winservice.ReadDefaultRoutes, winservice.WatchDefaultRoutes,
				connectivity, wake, !cold, func(ready bool, current func() bool) bool {
					return b.tryAutomaticConnection(ctx, ready, current, func(ctx context.Context) string {
						return smartConnection(ctx, func() bool {
							b.mu.Lock()
							sleeping := b.sleeping
							b.mu.Unlock()
							return !sleeping && current()
						})
					}, b.coreAction)
				})
		}
	}()
}

func (b *Backend) checkServiceCore(ctx context.Context, client *winservice.Client, process *coreProcess) {
	b.mu.Lock()
	paused := process != nil && process == b.core && process.pause.PausedAt() != 0
	b.mu.Unlock()
	if paused {
		b.serviceExited(client, process, false)
		return
	}
	reply, err := client.Observe(ctx, winservice.Request{Operation: winservice.Status})
	if err == nil && reply.Status.PID == 0 {
		b.serviceExited(client, process, false)
		return
	}
	select {
	case <-client.Done():
		b.serviceExited(client, process, true)
	default:
	}
}

func (b *Backend) tryAutomaticConnection(ctx context.Context, ready bool, current func() bool,
	probe func(context.Context) string, action func(context.Context, string) error) bool {
	b.mu.Lock()
	if ctx.Err() != nil || !b.automaticAllowed() || b.core != nil {
		b.mu.Unlock()
		return true
	}
	if b.sleeping {
		b.mu.Unlock()
		return false
	}
	mode := b.state.AutoConnect
	if !ready {
		b.status = "networkUnverified"
		b.mu.Unlock()
		b.notifyFrontend()
		return false
	}
	if mode == "smart" {
		b.status = "detecting"
	}
	b.mu.Unlock()

	decision := ""
	if mode == "smart" {
		b.notifyFrontend()
		decision = probe(ctx)
	}
	b.action.Lock()
	defer b.action.Unlock()
	if ctx.Err() == nil && !current() {
		return false
	}
	b.mu.Lock()
	if ctx.Err() != nil || !b.automaticAllowed() || b.core != nil || b.state.AutoConnect != mode {
		b.mu.Unlock()
		return true
	}
	if b.sleeping {
		b.mu.Unlock()
		return false
	}
	b.status = decision
	if decision == "standby" {
		b.pausedAt = 0
	}
	b.mu.Unlock()
	if decision != "" {
		b.notifyFrontend()
		return false
	}
	start, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	err := action(start, "start")
	b.mu.Lock()
	done := err == nil || !b.automaticAllowed() || b.serviceUnavailable
	if done {
		b.pausedAt = 0
	}
	b.mu.Unlock()
	b.notifyFrontend()
	return done
}
