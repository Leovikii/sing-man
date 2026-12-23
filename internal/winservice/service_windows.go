package winservice

import (
	"context"
	"errors"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Leovikii/sing-man/internal/configuration"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
)

const idleDelay = 12 * time.Second

// The caller owns the service session or the exclusive application update lock.
func cleanStages(root string, entries []os.DirEntry, prefixes ...string) {
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		for _, prefix := range prefixes {
			suffix, ok := strings.CutPrefix(entry.Name(), prefix)
			if !ok || suffix == "" || strings.Trim(suffix, "0123456789") != "" {
				continue
			}
			path := filepath.Join(root, entry.Name())
			if err := checkNoReparse(path); err != nil {
				log.Printf("skipping stale stage: %v", err)
			} else if err := os.RemoveAll(path); err != nil {
				log.Printf("cannot clean stale stage: %v", err)
			}
			break
		}
	}
}

type serviceHandler struct{}

func Run() error { return svc.Run(Name, serviceHandler{}) }

func (serviceHandler) Execute(_ []string, changes <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	status <- svc.Status{State: svc.StartPending}
	root, rootHandle, err := openData(false)
	if err != nil {
		log.Print(err)
		return true, 1
	}
	defer windows.CloseHandle(rootHandle)
	if err := recoverCore(root); err != nil {
		log.Print(err)
		return true, 1
	}
	listener, err := listen()
	if err != nil {
		log.Print(err)
		return true, 1
	}
	defer listener.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	session := &controlSession{activity: make(chan struct{}, 1), eventWake: make(chan struct{}, 1)}
	go session.flushEvents(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		session.serve(ctx, listener, root)
	}()

	running := svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptPreShutdown | svc.AcceptPowerEvent}
	status <- running
	session.waitForStop(done, changes, status, running, idleDelay)
	status <- svc.Status{State: svc.StopPending, WaitHint: 8000}
	cancel()
	listener.Close()
	<-done
	return false, 0
}

func (s *controlSession) waitForStop(done <-chan struct{}, changes <-chan svc.ChangeRequest, status chan<- svc.Status, running svc.Status, delay time.Duration) {
	idle := time.NewTimer(delay)
	defer idle.Stop()
	policy := newPausePolicy(s)
	defer policy.close()
	for {
		select {
		case <-done:
			return
		case <-policy.retry:
			policy.retry = nil
		case <-policy.routes:
			policy.refresh = true
		case <-policy.deadline:
			policy.deadline = nil
			policy.refresh = true
		case <-idle.C:
			s.lifecycle.Lock()
			remaining := s.idleRemaining(delay)
			if remaining == 0 {
				s.stopping = true
			}
			s.lifecycle.Unlock()
			if remaining == 0 {
				return
			}
			if remaining > 0 {
				idle.Reset(remaining)
			}
		case <-s.activity:
			s.lifecycle.Lock()
			remaining := s.idleRemaining(delay)
			s.lifecycle.Unlock()
			if remaining < 0 {
				idle.Stop()
			} else {
				idle.Reset(remaining)
			}
		case request, ok := <-changes:
			if !ok {
				return
			}
			switch request.Cmd {
			case svc.PreShutdown:
				if e := s.current.Load(); e != nil {
					if err := e.restoreProxy(); err != nil {
						log.Print(err)
					}
				}
				return
			case svc.Stop:
				return
			case svc.Interrogate:
				status <- running
			case svc.PowerEvent:
				switch request.EventType {
				case PowerSuspend:
					policy.sleep = UptimeMillis()
					s.powerEvent("suspend")
				case PowerResumeAutomatic, PowerResumeSuspend:
					policy.resume()
					s.powerEvent("resume")
				}
			}
		}
		policy.update()
	}
}

type controlSession struct {
	activity  chan struct{}
	eventWake chan struct{}
	current   atomic.Pointer[engine]
	conn      atomic.Pointer[net.Conn]
	writer    sync.Mutex
	operation sync.Mutex
	lifecycle sync.Mutex
	busy      bool
	stopping  bool
	idleSince time.Time

	eventMu      sync.Mutex
	pending      []string
	suspended    bool
	backpressure bool
	eventEpoch   uint64
}

func (s *controlSession) changed() {
	s.lifecycle.Lock()
	s.idleSince = time.Now()
	s.lifecycle.Unlock()
	s.signalActivity()
}

func (s *controlSession) signalActivity() {
	select {
	case s.activity <- struct{}{}:
	default:
	}
}

func (s *controlSession) idleRemaining(delay time.Duration) time.Duration {
	e := s.current.Load()
	if s.busy || e != nil && e.isRunning() {
		return -1
	}
	if s.idleSince.IsZero() {
		return 0
	}
	return max(0, delay-time.Since(s.idleSince))
}

func (s *controlSession) beginWork() bool {
	s.lifecycle.Lock()
	defer s.lifecycle.Unlock()
	if s.stopping {
		return false
	}
	s.busy = true
	return true
}

func (s *controlSession) finishWork() {
	s.lifecycle.Lock()
	s.busy = false
	s.idleSince = time.Now()
	s.lifecycle.Unlock()
	s.signalActivity()
}

func (s *controlSession) write(conn net.Conn, response Response) error {
	s.writer.Lock()
	defer s.writer.Unlock()
	conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
	if err := WriteFrame(conn, response); err != nil {
		conn.Close()
		return err
	}
	return nil
}

func (s *controlSession) writeEvent(name string) bool {
	s.writer.Lock()
	defer s.writer.Unlock()
	if name == "dashboard" {
		s.eventMu.Lock()
		paused := s.suspended
		if paused {
			s.queueEvent(name)
		}
		s.eventMu.Unlock()
		if paused {
			return true
		}
	}
	peer := s.conn.Load()
	if peer == nil {
		return true
	}
	conn := *peer
	if err := conn.SetWriteDeadline(time.Now().Add(250 * time.Millisecond)); err != nil {
		conn.Close()
		return true
	}
	response := Response{Event: name}
	if engine := s.current.Load(); name == "dashboard" && engine != nil {
		response.Status = engine.snapshot()
	}
	n, size, err := writeEventFrame(conn, response)
	var failure net.Error
	if n == 0 && errors.As(err, &failure) && failure.Timeout() {
		return false
	}
	if n != size || err != nil {
		conn.Close()
	}
	return true
}

func (s *controlSession) notify(name string) {
	if name == "coreExited" {
		s.changed()
	}
	s.eventMu.Lock()
	defer s.eventMu.Unlock()
	s.queueEvent(name)
}

// queueEvent and wakeEvents run with eventMu held.
func (s *controlSession) queueEvent(name string) {
	if !slices.Contains(s.pending, name) {
		s.pending = append(s.pending, name)
	}
	s.wakeEvents()
}

func (s *controlSession) wakeEvents() {
	if s.conn.Load() == nil || s.backpressure || len(s.pending) == 0 ||
		(s.suspended && len(s.pending) == 1 && s.pending[0] == "dashboard") {
		return
	}
	select {
	case s.eventWake <- struct{}{}:
	default:
	}
}

func (s *controlSession) powerEvent(name string) {
	s.eventMu.Lock()
	defer s.eventMu.Unlock()
	s.suspended = name == "suspend"
	if !s.suspended {
		s.backpressure = false
		s.eventEpoch++
	}
	s.pending = slices.DeleteFunc(s.pending, func(event string) bool {
		return event == "suspend" || event == "resume"
	})
	s.queueEvent(name)
}

func (s *controlSession) resumeEvents() {
	s.eventMu.Lock()
	defer s.eventMu.Unlock()
	s.suspended, s.backpressure = false, false
	s.eventEpoch++
	s.pending = slices.DeleteFunc(s.pending, func(event string) bool { return event == "suspend" })
	s.wakeEvents()
}

func (s *controlSession) flushEvents(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.eventWake:
		}
		for _, name := range []string{"suspend", "resume", "coreExited", "dashboard"} {
			s.eventMu.Lock()
			index := slices.Index(s.pending, name)
			if s.backpressure || index < 0 || name == "dashboard" && s.suspended {
				s.eventMu.Unlock()
				continue
			}
			epoch := s.eventEpoch
			s.pending = slices.Delete(s.pending, index, index+1)
			s.eventMu.Unlock()
			if s.writeEvent(name) {
				continue
			}
			s.eventMu.Lock()
			if epoch == s.eventEpoch {
				s.backpressure = true
			}
			if name == "dashboard" || name == "coreExited" || name == "resume" && !s.suspended {
				s.queueEvent(name)
			}
			s.eventMu.Unlock()
		}
	}
}

func (s *controlSession) serve(ctx context.Context, listener net.Listener, root string) {
	for ctx.Err() == nil {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		if !s.beginWork() {
			conn.Close()
			return
		}
		conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		stop := context.AfterFunc(ctx, func() { conn.Close() })
		accepted := s.servePeer(ctx, conn, root)
		s.finishWork()
		stop()
		conn.Close()
		if accepted {
			return
		}
	}
}

func (s *controlSession) servePeer(ctx context.Context, conn net.Conn, root string) bool {
	var hello Request
	if err := ReadFrame(conn, &hello); err != nil {
		return false
	}
	if hello.Operation != Handshake || hello.Protocol != Protocol {
		s.write(conn, Response{Error: "Sing Man service protocol is incompatible"})
		return false
	}
	peer, err := clientPeer(conn)
	if err != nil {
		s.write(conn, Response{Error: err.Error()})
		return false
	}
	defer windows.CloseHandle(peer.process)
	peerContext, cancel := context.WithCancel(ctx)
	defer cancel()
	stopWatching, err := watchPeer(peer.process, func() {
		cancel()
		conn.Close()
	})
	if err != nil {
		s.write(conn, Response{Error: err.Error()})
		return false
	}
	defer stopWatching()

	run := filepath.Join(root, "run")
	work := filepath.Join(run, peer.user.String())
	for _, dir := range []string{run, work} {
		if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			s.write(conn, Response{Error: err.Error()})
			return false
		}
		handle, err := openDirectory(dir, 0)
		if err != nil {
			s.write(conn, Response{Error: err.Error()})
			return false
		}
		defer windows.CloseHandle(handle)
	}
	stale, err := os.ReadDir(run)
	if err != nil {
		s.write(conn, Response{Error: err.Error()})
		return false
	}
	cleanStages(run, stale, "core-update-", "core-remove-")
	for _, entry := range stale {
		if !entry.IsDir() && strings.HasPrefix(entry.Name(), "config-") && strings.HasSuffix(entry.Name(), ".json") {
			if err := os.Remove(filepath.Join(run, entry.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
				s.write(conn, Response{Error: err.Error()})
				return false
			}
		}
	}
	e := &engine{root: root, run: run, work: work, user: peer.user, notify: s.notify}
	e.refreshVersion()
	s.current.Store(e)
	defer func() {
		s.conn.Store(nil)
		s.operation.Lock()
		defer s.operation.Unlock()
		if err := errors.Join(e.restoreProxy(), e.stop()); err != nil {
			log.Print(err)
		}
		e.pause.Close()
		s.current.Store(nil)
	}()
	conn.SetReadDeadline(time.Time{})
	s.resumeEvents()
	if err := s.write(conn, Response{Status: e.snapshot()}); err != nil {
		return true
	}
	s.eventMu.Lock()
	s.conn.Store(&conn)
	s.wakeEvents()
	s.eventMu.Unlock()
	s.finishWork()
	for peerContext.Err() == nil {
		var request Request
		if err := ReadFrame(conn, &request); err != nil {
			break
		}
		if !s.beginWork() {
			break
		}
		s.resumeEvents()
		var result Response
		var err error
		s.operation.Lock()
		before := e.pause
		var began int64
		switch request.Operation {
		case Start, Restart, InstallCore:
			began = UptimeMillis()
		}
		if request.Operation == InstallCore {
			err = e.installCore(peerContext, request, func(size int64, destination io.Writer) error {
				if err := s.write(conn, Response{UploadSize: size}); err != nil {
					return err
				}
				conn.SetReadDeadline(time.Now().Add(2 * time.Minute))
				defer conn.SetReadDeadline(time.Time{})
				if _, err := io.CopyN(destination, conn, size); err != nil {
					conn.Close()
					return err
				}
				return nil
			})
		} else {
			result, err = e.execute(peerContext, request)
		}
		if err != nil {
			result.Error = err.Error()
			e.rememberError(err)
		}
		if began != 0 && before != e.pause && e.awaitingPolicy {
			// Include the validation and replacement phase of the same start operation.
			e.pauseBegan = began
		}
		result.Status = e.snapshot()
		writeErr := s.write(conn, result)
		s.operation.Unlock()
		s.finishWork()
		if writeErr != nil || request.Operation == Shutdown {
			break
		}
	}
	return true
}

func watchPeer(process windows.Handle, exited func()) (func(), error) {
	stop, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return nil, err
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		event, err := windows.WaitForMultipleObjects([]windows.Handle{stop, process}, false, windows.INFINITE)
		if err != nil || event == windows.WAIT_OBJECT_0+1 {
			exited()
		}
	}()
	return func() {
		windows.SetEvent(stop)
		<-done
		windows.CloseHandle(stop)
	}, nil
}

func (e *engine) execute(ctx context.Context, request Request) (Response, error) {
	switch request.Operation {
	case ResetWorkDir:
		if e.isRunning() {
			return Response{}, errors.New("stop sing-box before cleaning")
		}
		if err := checkNoReparse(e.work); err != nil {
			return Response{}, err
		}
		return Response{}, configuration.EmptyDirectory(e.work)
	case Status:
		return Response{}, nil
	case VerifyListener:
		core := e.snapshot()
		return Response{Owned: OwnsListenerInstance(core.PID, core.Created, request.Listener)}, nil
	case SyncProxyBackup:
		if request.Proxy != nil && strings.TrimSpace(request.Proxy.Owned) == "" {
			return Response{}, errors.New("system proxy backup has no owned address")
		}
		e.mu.Lock()
		e.proxy = request.Proxy
		e.mu.Unlock()
		return Response{}, nil
	case SetAutoPause:
		// This is the controller's final startup step, after proxy handoff.
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.awaitingPolicy && e.core == nil {
			if e.lastError != "" {
				return Response{}, errors.New(e.lastError)
			}
			return Response{}, errors.New("sing-box quit during startup")
		}
		if e.diag != nil {
			select {
			case <-e.core.done:
				return Response{}, errors.New(e.diag.startupError("sing-box quit during startup"))
			default:
			}
			e.diag.finishStartup()
		}
		e.awaitingPolicy = false
		e.autoPause = request.AutoPause
		return Response{}, nil
	case Check, Start, Restart:
		switch request.Mode {
		case "", "proxy", "tun", "mixed":
		default:
			return Response{}, errors.New("unknown kernel mode")
		}
		path, err := e.check(ctx, e.executable(), request.Config)
		if err != nil {
			return Response{}, err
		}
		if request.Operation == Check {
			return Response{}, os.Remove(path)
		}
		if request.Operation == Restart {
			if err := e.stop(); err != nil {
				return Response{}, errors.Join(err, os.Remove(path))
			}
		}
		return Response{}, e.start(ctx, path, request.Mode)
	case Stop:
		return Response{}, e.stop()
	case RemoveCore:
		return Response{}, e.removeCore()
	case Shutdown:
		return Response{}, errors.Join(e.restoreProxy(), e.stop())
	default:
		return Response{}, errors.New("unsupported kernel service operation")
	}
}
