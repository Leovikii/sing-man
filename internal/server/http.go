package server

import (
	"crypto/subtle"
	"encoding/json"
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
	"time"
)

type Web struct {
	Site     Site
	Version  string
	Platform string
	Files    fs.FS
	Worker   *http.Client

	loginMu     sync.Mutex
	loginAt     map[netip.Addr]time.Time
	loginActive int
}

func (web *Web) Handler() http.Handler {
	routes := http.NewServeMux()
	routes.HandleFunc("GET /api/v1/identity", web.identity)
	routes.HandleFunc("POST /api/v1/login", web.login)
	routes.HandleFunc("GET /api/v1/health", web.health)
	for _, pattern := range []string{
		"GET /api/v1/snapshot", "GET /api/v1/preferences", "PUT /api/v1/preferences",
		"GET /api/v1/configuration", "POST /api/v1/commands",
		"GET /api/v1/jobs/{id}",
	} {
		routes.HandleFunc(pattern, web.forward)
	}
	routes.Handle("/api/", http.NotFoundHandler())
	for _, path := range []string{"/dashboard/", "/ui/", "/version", "/traffic", "/memory", "/logs", "/connections", "/connections/", "/proxies", "/proxies/", "/configs", "/rules", "/providers/"} {
		routes.HandleFunc(path, web.dashboard)
	}
	routes.Handle("/", http.FileServerFS(web.Files))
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
			r.Body = http.MaxBytesReader(w, r.Body, MaxRequestBody)
		}
		if r.Header.Get("Upgrade") != "" && r.Header.Get("Origin") != "http://"+r.Host {
			http.Error(w, "origin denied", http.StatusForbidden)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/daemon.StartedService/") {
			web.dashboard(w, r)
			return
		}
		routes.ServeHTTP(w, r)
	})
}

func acceptsLocalDestination(r *http.Request) bool {
	local, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr)
	if !ok {
		return false
	}
	host, port, err := net.SplitHostPort(r.Host)
	if err != nil || port != strconv.Itoa(local.Port) {
		return false
	}
	return local.IP.Equal(net.ParseIP(host))
}

func (web *Web) dashboard(w http.ResponseWriter, r *http.Request) {
	if !web.Site.authorized(r) {
		http.Error(w, "sign-in required", http.StatusUnauthorized)
		return
	}
	proxy := httputil.ReverseProxy{
		Director: func(request *http.Request) {
			request.URL.Scheme = "http"
			request.URL.Host = "worker"
			request.Header.Del("Cookie")
		},
		Transport: web.Worker.Transport,
	}
	proxy.ServeHTTP(w, r)
}

func (web *Web) identity(w http.ResponseWriter, r *http.Request) {
	web.writeIdentity(w, web.Site.authorized(r))
}

func (web *Web) writeIdentity(w http.ResponseWriter, authenticated bool) {
	writeJSON(w, map[string]any{"platform": web.Platform, "version": web.Version, "authenticated": authenticated})
}

func (web *Web) login(w http.ResponseWriter, r *http.Request) {
	var form signInForm
	if err := json.NewDecoder(r.Body).Decode(&form); err != nil {
		http.Error(w, "invalid sign-in", http.StatusBadRequest)
		return
	}
	now := time.Now()
	if !web.beginLogin(r.RemoteAddr, now) {
		http.Error(w, "try again shortly", http.StatusTooManyRequests)
		return
	}
	defer web.endLogin()
	hash := passwordHash(form.Password, web.Site.Salt)
	if subtle.ConstantTimeCompare(hash, web.Site.PasswordHash) != 1 {
		http.Error(w, "invalid credentials", http.StatusUnauthorized)
		return
	}
	expiry := now.Add(sessionDuration)
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: web.Site.token(expiry), Path: "/", Expires: expiry,
		HttpOnly: true, SameSite: http.SameSiteStrictMode,
	})
	web.writeIdentity(w, true)
}

func (web *Web) beginLogin(remote string, now time.Time) bool {
	peer, _ := netip.ParseAddrPort(remote)
	address := peer.Addr().Unmap()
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
			return false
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
	if !web.Site.authorized(r) {
		http.Error(w, "sign-in required", http.StatusUnauthorized)
		return
	}
	reply, err := web.worker(r, r.Method, strings.TrimPrefix(r.URL.RequestURI(), "/api/v1"), r.Body)
	if err != nil {
		http.Error(w, "worker unavailable", http.StatusServiceUnavailable)
		return
	}
	defer reply.Body.Close()
	w.Header().Set("Content-Type", reply.Header.Get("Content-Type"))
	w.WriteHeader(reply.StatusCode)
	io.Copy(w, reply.Body)
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(value)
}
