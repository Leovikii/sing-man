package winservice

import (
	"crypto/rand"
	"errors"
	"log"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	PowerSuspend         = 4
	PowerResumeSuspend   = 7
	PowerResumeAutomatic = 18
)

const routeLossDelay = 4 * time.Second

var openFileMapping = kernel.NewProc("OpenFileMappingW")
var getTickCount64 = kernel.NewProc("GetTickCount64")

func UptimeMillis() int64 {
	value, _, _ := getTickCount64.Call()
	return int64(value)
}

// The GUI keeps a read-only view so it can identify an intentional stop even
// if the service exits while Windows has frozen the desktop.
type PauseState struct {
	address uintptr
	handle  windows.Handle
}

func newPauseState(namespace string) (string, PauseState, error) {
	token := namespace + `\SingManPause-` + rand.Text()
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;SY)(A;;0x4;;;IU)")
	if err != nil {
		return "", PauseState{}, err
	}
	sa := windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	name, _ := windows.UTF16PtrFromString(token)
	handle, err := windows.CreateFileMapping(windows.InvalidHandle, &sa, windows.PAGE_READWRITE, 0, 8, name)
	if err != nil {
		if handle != 0 {
			windows.CloseHandle(handle)
		}
		return "", PauseState{}, err
	}
	address, err := windows.MapViewOfFile(handle, windows.FILE_MAP_WRITE, 0, 0, 8)
	if err != nil {
		windows.CloseHandle(handle)
		return "", PauseState{}, err
	}
	return token, PauseState{address: address, handle: handle}, nil
}

func OpenPauseState(token string) (PauseState, error) {
	name, err := windows.UTF16PtrFromString(token)
	if err != nil {
		return PauseState{}, err
	}
	raw, _, err := openFileMapping.Call(windows.FILE_MAP_READ, 0, uintptr(unsafe.Pointer(name)))
	if raw == 0 {
		return PauseState{}, err
	}
	handle := windows.Handle(raw)
	defer windows.CloseHandle(handle)
	address, err := windows.MapViewOfFile(handle, windows.FILE_MAP_READ, 0, 0, 8)
	return PauseState{address: address}, err
}

func (p PauseState) Close() {
	if p.address != 0 {
		windows.UnmapViewOfFile(p.address)
	}
	if p.handle != 0 {
		windows.CloseHandle(p.handle)
	}
}

// The address returned by MapViewOfFile points to aligned memory outside Go's heap.
func (p PauseState) value() *int64 { return *(**int64)(unsafe.Pointer(&p.address)) }

// A negative timestamp records a system suspend. Zero means the core has
// never been paused. The timestamp is comparable across both Windows processes.
func (p PauseState) PausedAt() int64 {
	if p.address == 0 {
		return 0
	}
	return atomic.LoadInt64(p.value())
}

type routeLoss struct {
	hadRoute bool
	since    time.Time
}

func (loss *routeLoss) observe(known, ready bool, now time.Time) (time.Duration, bool) {
	if !known || ready {
		loss.hadRoute = loss.hadRoute || known && ready
		loss.since = time.Time{}
		return 0, false
	}
	if !loss.hadRoute {
		return 0, false
	}
	if loss.since.IsZero() {
		loss.since = now
	}
	remaining := routeLossDelay - now.Sub(loss.since)
	return remaining, remaining <= 0
}

type pausePolicy struct {
	session  *controlSession
	wake     chan struct{}
	routes   <-chan struct{}
	unwatch  func()
	timer    *time.Timer
	deadline <-chan time.Time
	observed PauseState
	loss     routeLoss
	sleep    int64
	refresh  bool
	retry    <-chan time.Time
	retries  int
}

func newPausePolicy(session *controlSession) *pausePolicy {
	return &pausePolicy{session: session, wake: make(chan struct{}, 1)}
}

func (p *pausePolicy) close() {
	if p.unwatch != nil {
		p.unwatch()
		p.unwatch, p.routes = nil, nil
	}
	if p.timer != nil {
		p.timer.Stop()
		p.deadline = nil
	}
	p.retry, p.retries = nil, 0
	p.observed, p.loss = PauseState{}, routeLoss{}
}

func (p *pausePolicy) resume() {
	p.sleep = 0
	p.refresh = true
}

func (p *pausePolicy) update() {
	s := p.session
	if !s.operation.TryLock() {
		return
	}
	defer s.operation.Unlock()
	e := s.current.Load()
	// The controller arms the policy only after it has handed over the proxy backup.
	if e != nil && e.awaitingPolicy && e.isRunning() {
		p.close()
		return
	}
	if e == nil || !e.autoPause || !e.isRunning() {
		p.sleep = 0
		p.close()
		return
	}
	pausedAt := int64(0)
	if p.sleep >= e.pauseBegan && p.sleep != 0 {
		pausedAt = -p.sleep
	}
	p.sleep = 0
	if pausedAt == 0 && p.observed != e.pause {
		p.close()
		p.observed = e.pause
		p.refresh = true
	}
	if pausedAt == 0 && p.unwatch == nil && p.retry == nil && p.retries <= watchRetries {
		unwatch, err := WatchDefaultRoutes(p.wake)
		if err != nil {
			log.Printf("watch physical default routes: %v", err)
			p.retry = WatchRetry(p.retries)
			p.retries++
		} else {
			p.unwatch, p.routes = unwatch, p.wake
			p.refresh = true
		}
	}
	if pausedAt == 0 && p.refresh {
		p.refresh = false
		routes, err := ReadDefaultRoutes()
		remaining, offline := p.loss.observe(err == nil, len(routes) != 0, time.Now())
		switch {
		case offline:
			pausedAt = UptimeMillis()
		case remaining > 0:
			if p.timer == nil {
				p.timer = time.NewTimer(remaining)
			} else {
				p.timer.Reset(remaining)
			}
			p.deadline = p.timer.C
		case p.timer != nil:
			p.timer.Stop()
			p.deadline = nil
		}
	}
	if pausedAt == 0 {
		return
	}
	err := e.stop()
	if e.isRunning() {
		log.Printf("pause sing-box: %v", err)
		return
	}
	if err := errors.Join(err, e.restoreProxy()); err != nil {
		log.Printf("pause sing-box: %v", err)
	}
	p.close()
	if e.pause.address != 0 {
		atomic.StoreInt64(e.pause.value(), pausedAt)
	}
	s.notify("coreExited")
}
