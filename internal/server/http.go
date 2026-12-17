package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Leovikii/sing-man/internal/change"
	"github.com/Leovikii/sing-man/internal/dashboard"
	"github.com/Leovikii/sing-man/ui"
)

type Web struct {
	Site          Site
	Version       string
	Platform      string
	Files         fs.FS
	Worker        *http.Client
	PanelPort     string
	panelSessions dashboard.Sessions
	initialized   atomic.Pointer[Site]

	loginMu     sync.Mutex
	loginAt     map[netip.Addr]time.Time
	loginActive int

	eventMu    sync.Mutex
	listeners  map[chan string]string
	stopEvents context.CancelFunc
}

func (web *Web) Handler() http.Handler {
	routes := http.NewServeMux()
	routes.HandleFunc("GET /api/v1/events", func(w http.ResponseWriter, r *http.Request) { web.events(w, r, change.Dir) })
	routes.HandleFunc("GET /api/v1/identity", web.identity)
	routes.HandleFunc("POST /api/v1/login", web.login)
	routes.HandleFunc("POST /api/v1/setup", web.setupCredentials)
	routes.HandleFunc("POST /api/v1/logout", func(w http.ResponseWriter, r *http.Request) {
		_, id := web.currentSite().session(r)
		web.closeStreams(id)
		http.SetCookie(w, &http.Cookie{Name: cookieName, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: -1})
		web.panelSessions.Revoke(w, id)
		writeJSON(w, map[string]bool{"authenticated": false})
	})
	routes.HandleFunc("GET /api/v1/health", web.health)
	routes.HandleFunc("POST /api/v1/dashboard", web.connectDashboard)
	for _, pattern := range []string{
		"GET /api/v1/snapshot", "GET /api/v1/preferences", "PUT /api/v1/preferences",
		"GET /api/v1/configuration", "POST /api/v1/configuration", "POST /api/v1/commands",
		"GET /api/v1/jobs/{id}",
	} {
		routes.HandleFunc(pattern, web.forward)
	}
	routes.Handle("/api/", http.NotFoundHandler())
	routes.Handle("/", ui.CompressedAssets(web.Files, http.FileServerFS(web.Files)))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !web.Site.acceptsHost(r.Host) && !acceptsLocalDestination(r) {
			http.Error(w, "invalid management host", http.StatusMisdirectedRequest)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-store")
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			origin, err := url.Parse(r.Header.Get("Origin"))
			if err != nil || origin.Scheme != "http" || !strings.EqualFold(origin.Host, r.Host) ||
				origin.User != nil || origin.Path != "" || origin.RawQuery != "" || origin.Fragment != "" {
				http.Error(w, "origin denied", http.StatusForbidden)
				return
			}
			if strings.HasPrefix(r.URL.Path, "/api/") {
				contentType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
				if contentType != "application/json" {
					http.Error(w, "JSON required", http.StatusUnsupportedMediaType)
					return
				}
			}
			limit := int64(MaxRequestBody)
			if r.URL.Path == "/api/v1/commands" || r.URL.Path == "/api/v1/configuration" {
				limit += 8 << 20
			}
			if r.ContentLength > limit {
				http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
		}
		routes.ServeHTTP(w, r)
	})
}

func acceptsLocalDestination(r *http.Request) bool {
	local, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr)
	if !ok {
		return false
	}
	host, port := httpDestination(r.Host)
	if host == "" || port != strconv.Itoa(local.Port) {
		return false
	}
	return local.IP.Equal(net.ParseIP(host))
}

func httpDestination(authority string) (host, port string) {
	host = requestHostname(authority)
	if host == "" {
		return "", ""
	}
	if strings.HasPrefix(authority, "[") {
		address, err := netip.ParseAddr(host)
		if err != nil || !address.Is6() || address.Zone() != "" {
			return "", ""
		}
	}
	if _, port, err := net.SplitHostPort(authority); err == nil {
		if port == "" {
			return "", ""
		}
		return host, port
	}
	if host == authority && !strings.Contains(authority, ":") ||
		authority == "["+host+"]" && net.ParseIP(host) != nil {
		return host, "80"
	}
	return "", ""
}

func (web *Web) connectDashboard(w http.ResponseWriter, r *http.Request) {
	expires, id := web.currentSite().session(r)
	if id == "" {
		http.Error(w, "sign-in required", http.StatusUnauthorized)
		return
	}
	path := r.URL.Query().Get("path")
	if web.PanelPort == "" || (path != "/dashboard/" && path != "/ui/") {
		http.NotFound(w, r)
		return
	}
	host := requestHostname(r.Host)
	if host == "" {
		http.NotFound(w, r)
		return
	}
	link := web.panelSessions.LinkFor(strings.ToLower(host), id, expires)
	if link == "" {
		http.Error(w, "sign-in required", http.StatusUnauthorized)
		return
	}
	location := url.URL{Scheme: "http", Host: net.JoinHostPort(host, web.PanelPort), Path: link, RawQuery: url.Values{"path": {path}}.Encode()}
	writeJSON(w, map[string]string{"url": location.String()})
}

func requestHostname(authority string) string {
	parsed, err := url.Parse("http://" + authority)
	if err != nil || parsed.User != nil || parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return ""
	}
	return parsed.Hostname()
}

func (web *Web) PanelHandler() http.Handler {
	proxy := httputil.ReverseProxy{
		Rewrite: func(request *httputil.ProxyRequest) {
			request.SetURL(&url.URL{Scheme: "http", Host: "worker"})
			request.Out.Header.Del("Cookie")
			request.Out.Header.Del("Authorization")
			request.Out.Header.Del("Origin")
			request.Out.Header.Del("Referer")
		},
		Transport:      web.Worker.Transport,
		ModifyResponse: dashboard.ScrubResponse,
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if !requestTooLarge(w, err) {
				http.Error(w, "dashboard unavailable", http.StatusBadGateway)
			}
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, port := httpDestination(r.Host)
		if host == "" || port != web.PanelPort || (!web.Site.acceptsHost(r.Host) && !acceptsLocalDestination(r)) || !dashboard.ValidRequestPath(r.URL) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "worker-src 'none'; object-src 'none'; base-uri 'self'")
		scope := strings.ToLower(host)
		path := r.URL.Query().Get("path")
		if (path == "/dashboard/" || path == "/ui/") && web.panelSessions.Connect(w, r, scope, path, false) {
			return
		}
		request, release, allowed := web.panelSessions.PanelRequest(r, scope)
		defer release()
		if !allowed || !(dashboard.AllowedPath("/dashboard/", r.Method, r.URL.Path) || dashboard.AllowedPath("/ui/", r.Method, r.URL.Path)) {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead || r.Header.Get("Upgrade") != "" {
			origin, httpOrigin := strings.CutPrefix(r.Header.Get("Origin"), "http://")
			originHost, originPort := httpDestination(origin)
			if !httpOrigin || !strings.EqualFold(originHost, host) || originPort != port {
				http.Error(w, "origin denied", http.StatusForbidden)
				return
			}
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if r.ContentLength > MaxRequestBody {
				http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
				return
			}
			request.Body = http.MaxBytesReader(w, request.Body, MaxRequestBody)
		}
		proxy.ServeHTTP(w, request)
	})
}

func (web *Web) identity(w http.ResponseWriter, r *http.Request) {
	site := web.currentSite()
	expires, id := site.session(r)
	if id != "" && r.Method == http.MethodGet {
		renewSession(w, site, id, expires)
	}
	web.writeIdentity(w, id != "")
}

func (web *Web) writeIdentity(w http.ResponseWriter, authenticated bool) {
	writeJSON(w, map[string]any{"platform": web.Platform, "version": web.Version, "authenticated": authenticated, "setupRequired": web.currentSite().NeedsSetup()})
}

func (web *Web) currentSite() Site {
	if site := web.initialized.Load(); site != nil {
		return *site
	}
	return web.Site
}

func ReadCredentials(w http.ResponseWriter, r *http.Request) (Credentials, bool) {
	var form Credentials
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, MaxRequestBody))
	err := decoder.Decode(&form)
	if err == nil {
		if err = decoder.Decode(new(json.RawMessage)); errors.Is(err, io.EOF) {
			return form, true
		}
	}
	if !requestTooLarge(w, err) {
		http.Error(w, "invalid credentials request", http.StatusBadRequest)
	}
	return Credentials{}, false
}

func (web *Web) login(w http.ResponseWriter, r *http.Request) {
	form, valid := ReadCredentials(w, r)
	if !valid {
		return
	}
	site := web.currentSite()
	if site.NeedsSetup() {
		http.Error(w, "set up WebUI credentials first", http.StatusConflict)
		return
	}
	if !web.beginLogin(r.RemoteAddr, time.Now()) {
		http.Error(w, "try again shortly", http.StatusTooManyRequests)
		return
	}
	defer web.endLogin()
	hash := passwordHash(form.Password, site.Salt)
	provided, expected := sha256.Sum256([]byte(strings.TrimSpace(form.Username))), sha256.Sum256([]byte(site.Username))
	if subtle.ConstantTimeCompare(hash, site.PasswordHash)&subtle.ConstantTimeCompare(provided[:], expected[:]) != 1 {
		http.Error(w, "invalid credentials", http.StatusUnauthorized)
		return
	}
	web.startSession(w, site)
}

func (web *Web) setupCredentials(w http.ResponseWriter, r *http.Request) {
	if !web.currentSite().NeedsSetup() {
		http.Error(w, ErrCredentialsExist.Error(), http.StatusConflict)
		return
	}
	form, ok := ReadCredentials(w, r)
	if !ok {
		return
	}
	if !web.beginLogin(r.RemoteAddr, time.Now()) {
		http.Error(w, "try again shortly", http.StatusTooManyRequests)
		return
	}
	defer web.endLogin()
	data, _ := json.Marshal(form)
	reply, err := web.worker(r, http.MethodPost, "/setup-credentials", bytes.NewReader(data))
	if err != nil {
		if requestTooLarge(w, err) {
			return
		}
		http.Error(w, "worker unavailable", http.StatusServiceUnavailable)
		return
	}
	defer reply.Body.Close()
	if reply.StatusCode == http.StatusBadRequest {
		w.WriteHeader(reply.StatusCode)
		io.Copy(w, io.LimitReader(reply.Body, 1024))
		return
	}
	if reply.StatusCode != http.StatusOK && reply.StatusCode != http.StatusConflict {
		w.WriteHeader(reply.StatusCode)
		return
	}
	var site Site
	if err := json.NewDecoder(io.LimitReader(reply.Body, MaxRequestBody)).Decode(&site); err != nil || site.Validate() != nil || site.NeedsSetup() {
		http.Error(w, "worker credentials unavailable", http.StatusServiceUnavailable)
		return
	}
	web.initialized.Store(&site)
	if reply.StatusCode == http.StatusConflict {
		http.Error(w, ErrCredentialsExist.Error(), http.StatusConflict)
		return
	}
	web.startSession(w, site)
}

func (web *Web) startSession(w http.ResponseWriter, site Site) {
	setSessionCookie(w, site, newSessionID())
	web.writeIdentity(w, true)
}

func renewSession(w http.ResponseWriter, site Site, id string, expires time.Time) {
	if remaining := time.Until(expires); remaining > 0 && remaining < renewalWindow {
		setSessionCookie(w, site, id)
	}
}

func setSessionCookie(w http.ResponseWriter, site Site, id string) {
	expiry := time.Now().Add(sessionDuration).Truncate(time.Second)
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: site.signSession(expiry, id), Path: "/",
		HttpOnly: true, SameSite: http.SameSiteStrictMode, Expires: expiry})
}

func (web *Web) beginLogin(remote string, now time.Time) bool {
	peer, err := netip.ParseAddrPort(remote)
	if err != nil {
		return false
	}
	address := peer.Addr().Unmap()
	if address.Is6() {
		address = netip.PrefixFrom(address.WithZone(""), 64).Masked().Addr()
	}
	web.loginMu.Lock()
	defer web.loginMu.Unlock()
	if web.loginActive >= 2 || now.Before(web.loginAt[address]) {
		return false
	}
	if len(web.loginAt) >= 256 {
		for address, until := range web.loginAt {
			if !now.Before(until) {
				delete(web.loginAt, address)
			}
		}
		if len(web.loginAt) >= 256 {
			var oldest netip.Addr
			for source, until := range web.loginAt {
				if !oldest.IsValid() || until.Before(web.loginAt[oldest]) {
					oldest = source
				}
			}
			delete(web.loginAt, oldest)
		}
	}
	if web.loginAt == nil {
		web.loginAt = make(map[netip.Addr]time.Time)
	}
	web.loginAt[address] = now.Add(2 * time.Second)
	web.loginActive++
	return true
}

func (web *Web) endLogin() {
	web.loginMu.Lock()
	defer web.loginMu.Unlock()
	web.loginActive--
}

func (web *Web) health(w http.ResponseWriter, r *http.Request) {
	file, fileErr := fs.Stat(web.Files, "index.html")
	if fileErr != nil || file.Size() == 0 {
		http.Error(w, "frontend unavailable", http.StatusServiceUnavailable)
		return
	}
	reply, err := web.worker(r, "GET", "/health", nil)
	if err != nil {
		http.Error(w, "worker unavailable", http.StatusServiceUnavailable)
		return
	}
	defer reply.Body.Close()
	if reply.StatusCode != http.StatusOK {
		http.Error(w, "worker unavailable", http.StatusServiceUnavailable)
		return
	}
	var worker struct {
		Version string `json:"version"`
	}
	if err := json.NewDecoder(reply.Body).Decode(&worker); err != nil || worker.Version != web.Version {
		http.Error(w, "worker version unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, map[string]string{"version": web.Version})
}

func (web *Web) worker(r *http.Request, method, path string, body io.Reader) (*http.Response, error) {
	request, err := http.NewRequestWithContext(r.Context(), method, "http://worker"+path, body)
	if err != nil {
		return nil, err
	}
	return web.Worker.Do(request)
}

func (web *Web) forward(w http.ResponseWriter, r *http.Request) {
	site := web.currentSite()
	expires, id := site.session(r)
	if id == "" {
		http.Error(w, "sign-in required", http.StatusUnauthorized)
		return
	}
	reply, err := web.worker(r, r.Method, strings.TrimPrefix(r.URL.RequestURI(), "/api/v1"), r.Body)
	if err != nil {
		if requestTooLarge(w, err) {
			return
		}
		http.Error(w, "worker unavailable", http.StatusServiceUnavailable)
		return
	}
	defer reply.Body.Close()
	if (r.Method == http.MethodPost || r.Method == http.MethodPut) && reply.StatusCode < 300 && reply.Header.Get("X-Sing-Man-Background") == "" {
		renewSession(w, site, id, expires)
	}
	w.Header().Set("Content-Type", reply.Header.Get("Content-Type"))
	w.WriteHeader(reply.StatusCode)
	io.Copy(w, reply.Body)
}

func requestTooLarge(w http.ResponseWriter, err error) bool {
	var limit *http.MaxBytesError
	if errors.As(err, &limit) {
		http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
		return true
	}
	return false
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(value)
}

const maxEventStreams = 32

func (web *Web) subscribe(dir, owner string) (chan string, int) {
	web.eventMu.Lock()
	defer web.eventMu.Unlock()
	if len(web.listeners) >= maxEventStreams {
		return nil, http.StatusTooManyRequests
	}
	if len(web.listeners) == 0 {
		ctx, cancel := context.WithCancel(context.Background())
		events, err := change.Watch(ctx, dir)
		if err != nil {
			cancel()
			return nil, http.StatusServiceUnavailable
		}
		web.stopEvents = cancel
		web.listeners = make(map[chan string]string)
		go web.broadcast(ctx, dir, events)
	}
	ch := make(chan string, 2)
	web.listeners[ch] = owner
	return ch, 0
}

func (web *Web) closeStreams(owner string) {
	web.eventMu.Lock()
	defer web.eventMu.Unlock()
	for ch, id := range web.listeners {
		if id == owner {
			web.removeStreamLocked(ch)
		}
	}
}

func (web *Web) unsubscribe(ch chan string) {
	web.eventMu.Lock()
	defer web.eventMu.Unlock()
	web.removeStreamLocked(ch)
}

func (web *Web) removeStreamLocked(ch chan string) {
	if _, ok := web.listeners[ch]; ok {
		close(ch)
		delete(web.listeners, ch)
		if len(web.listeners) == 0 {
			web.stopEvents()
		}
	}
}

func (web *Web) broadcast(ctx context.Context, dir string, events <-chan string) {
	for {
		kind, ok := <-events
		if kind == change.State {
			if revision := change.Revision(dir); revision != 0 {
				kind += ":" + strconv.FormatUint(revision, 10)
			}
		}
		web.eventMu.Lock()
		if ctx.Err() != nil {
			web.eventMu.Unlock()
			return
		}
		if !ok {
			for ch := range web.listeners {
				close(ch)
			}
			web.listeners = nil
			web.stopEvents()
			web.eventMu.Unlock()
			return
		}
		for ch := range web.listeners {
			select {
			case ch <- kind:
			default:
				// A slow browser needs a full refresh, not a backlog.
				select {
				case <-ch:
				default:
				}
				ch <- "all"
			}
		}
		web.eventMu.Unlock()
	}
}

func (web *Web) events(w http.ResponseWriter, r *http.Request, dir string) {
	expires, id := web.currentSite().session(r)
	if id == "" {
		http.Error(w, "sign-in required", http.StatusUnauthorized)
		return
	}
	if r.Method == http.MethodHead {
		return
	}
	events, status := web.subscribe(dir, id)
	if status != 0 {
		http.Error(w, "events unavailable", status)
		return
	}
	defer web.unsubscribe(events)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	stream := http.NewResponseController(w)
	heartbeat := time.NewTicker(25 * time.Second)
	defer heartbeat.Stop()
	expiry := time.NewTimer(time.Until(expires))
	defer expiry.Stop()
	message := ": ready\n\n"
	for {
		stream.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if _, err := io.WriteString(w, message); err != nil || stream.Flush() != nil {
			return
		}
		stream.SetWriteDeadline(time.Time{})
		select {
		case <-r.Context().Done():
			return
		case <-expiry.C:
			return
		case <-heartbeat.C:
			message = ": ping\n\n"
		case kind, ok := <-events:
			if !ok {
				return
			}
			message = "data: " + kind + "\n\n"
		}
	}
}
