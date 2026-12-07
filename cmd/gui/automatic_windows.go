package main

import (
	"context"
	"errors"
	"maps"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/Leovikii/sing-man/internal/winservice"
	"golang.org/x/sys/windows"
)

const routeSettleDelay = 1250 * time.Millisecond
const resumeRecoveryWindow = 30 * time.Second

type defaultRoute struct {
	luid    uint64
	gateway windows.RawSockaddrInet
}

func defaultRoutes() (map[defaultRoute]struct{}, error) {
	var table *windows.MibIpForwardTable2
	if err := windows.GetIpForwardTable2(windows.AF_UNSPEC, &table); err != nil {
		if errors.Is(err, windows.ERROR_NOT_FOUND) {
			return nil, nil
		}
		return nil, err
	}
	defer windows.FreeMibTable(unsafe.Pointer(table))
	routes := make(map[defaultRoute]struct{})
	for _, row := range table.Rows() {
		if row.DestinationPrefix.PrefixLength != 0 || row.Loopback != 0 {
			continue
		}
		link := windows.MibIfRow2{InterfaceLuid: row.InterfaceLuid}
		if err := windows.GetIfEntry2Ex(0, &link); err == nil && link.OperStatus != windows.IfOperStatusUp {
			continue
		}
		routes[defaultRoute{row.InterfaceLuid, row.NextHop}] = struct{}{}
	}
	return routes, nil
}

// The desktop has a single automatic connection attempt. Register its wake
// channel here so the native callback needs no Go pointer as caller context.
var routeWake atomic.Pointer[chan struct{}]

var routeCallback = windows.NewCallback(func(_ uintptr, row *windows.MibIpForwardRow2, _ uint32) uintptr {
	if row == nil || row.DestinationPrefix.PrefixLength == 0 {
		if wake := routeWake.Load(); wake != nil {
			select {
			case *wake <- struct{}{}:
			default:
			}
		}
	}
	return 0
})

func watchDefaultRoutes(wake chan struct{}) (func(), error) {
	if !routeWake.CompareAndSwap(nil, &wake) {
		return nil, errors.New("already watching default routes")
	}
	var handle windows.Handle
	if err := windows.NotifyRouteChange2(windows.AF_UNSPEC, routeCallback, nil, false, &handle); err != nil {
		routeWake.Store(nil)
		return nil, err
	}
	return func() {
		windows.CancelMibChangeNotify2(handle)
		routeWake.Store(nil)
	}, nil
}

// Follow route changes only after an attempt has to wait. Register before
// reading again so a change during the initial probe cannot be lost.
func followDefaultRoutes(ctx context.Context, delay time.Duration, snapshot func() (map[defaultRoute]struct{}, error),
	watch func(chan struct{}) (func(), error), attempt func(bool) bool) {
	var previous map[defaultRoute]struct{}
	var checked, wasReady bool
	try := func() bool {
		if ctx.Err() != nil {
			return true
		}
		routes, err := snapshot()
		ready := err != nil || len(routes) > 0
		if checked && ready == wasReady && maps.Equal(previous, routes) {
			return false
		}
		checked, wasReady, previous = true, ready, routes
		return attempt(ready)
	}
	if try() || ctx.Err() != nil {
		return
	}
	wake := make(chan struct{}, 1)
	unwatch, err := watch(wake)
	if err != nil {
		return
	}
	defer unwatch()
	if try() {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-wake:
		}
		timer := time.NewTimer(delay)
	settle:
		for {
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-wake:
				timer.Reset(delay)
			case <-timer.C:
				break settle
			}
		}
		if try() {
			return
		}
	}
}

func (b *Backend) resumeAutomaticConnection() {
	b.wakeDashboard()
	b.mu.Lock()
	if time.Since(b.lastResume) > resumeRecoveryWindow {
		b.lastResume = time.Now()
		b.wakingCore = b.core
	}
	b.mu.Unlock()
	b.startAutomaticConnection(true)
}

func (b *Backend) automaticAllowed() bool {
	_, configured := b.state.active()
	return !b.autoStopped && configured && b.coreVersion != "" &&
		(b.state.AutoConnect == "smart" || b.state.AutoConnect == "always") &&
		b.status != "recoveryFailed" && b.status != "standby"
}

func (b *Backend) startAutomaticConnection(resume bool) {
	b.mu.Lock()
	if !resume {
		b.automaticStarted = true
	}
	if !b.automaticStarted || b.context.Err() != nil || b.cancelAutomatic != nil || !b.automaticAllowed() || (!resume && b.core != nil) {
		b.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(b.context)
	b.cancelAutomatic = cancel
	b.autoGeneration++
	generation := b.autoGeneration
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
		if resume {
			timer := time.NewTimer(routeSettleDelay)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
			}
			b.mu.Lock()
			process, client := b.core, b.service
			b.mu.Unlock()
			if process != nil && client != nil {
				probe, cancel := context.WithTimeout(ctx, 3*time.Second)
				defer cancel()
				b.checkServiceCore(probe, client, process)
				return
			}
		}
		b.automaticRouteMu.Lock()
		defer b.automaticRouteMu.Unlock()
		followDefaultRoutes(ctx, routeSettleDelay, defaultRoutes, watchDefaultRoutes, func(ready bool) bool {
			return b.tryAutomaticConnection(ctx, ready)
		})
	}()
}

func (b *Backend) checkServiceCore(ctx context.Context, client *winservice.Client, process *coreProcess) {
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

func (b *Backend) tryAutomaticConnection(ctx context.Context, ready bool) bool {
	b.mu.Lock()
	if ctx.Err() != nil || !b.automaticAllowed() || b.core != nil {
		b.mu.Unlock()
		return true
	}
	mode := b.state.AutoConnect
	if !ready {
		b.status = "networkUnverified"
		b.mu.Unlock()
		b.notify()
		return false
	}
	if mode == "smart" {
		b.status = "detecting"
	}
	b.mu.Unlock()

	decision := ""
	if mode == "smart" {
		b.notify()
		decision = smartConnection(ctx)
	}
	b.action.Lock()
	defer b.action.Unlock()
	b.mu.Lock()
	if ctx.Err() != nil || !b.automaticAllowed() || b.core != nil || b.state.AutoConnect != mode {
		b.mu.Unlock()
		return true
	}
	b.status = decision
	b.mu.Unlock()
	if decision != "" {
		b.notify()
		return decision == "standby"
	}
	start, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	err := b.coreAction(start, "start")
	b.mu.Lock()
	if err != nil && b.status == "" {
		b.status = "error"
	}
	done := err == nil || !b.automaticAllowed() || b.serviceUnavailable
	b.mu.Unlock()
	b.notify()
	return done
}
