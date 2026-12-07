package dashboard

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strings"
	"sync"
	"time"
)

const sessionCookie = "sing-man-dashboard"
const sessionLimit = 128

type grant struct {
	scope   string
	owner   string
	expires time.Time
	ctx     context.Context
	cancel  context.CancelFunc
}

// Sessions binds one-time links and panel cookies to a specific host or core session.
type Sessions struct {
	mu      sync.Mutex
	links   map[string]grant
	cookies map[string]grant
	active  map[string]time.Time
}

func (s *Sessions) Link(scope string) string {
	return s.LinkFor(scope, "")
}

func (s *Sessions) LinkFor(scope, owner string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if owner != "" && !time.Now().Before(s.active[owner]) {
		return ""
	}
	if s.links == nil {
		s.links = make(map[string]grant)
	}
	return "/connect/" + issue(s.links, grant{scope: scope, owner: owner}, time.Minute)
}

func removeGrant(grants map[string]grant, token string, entry grant) {
	if entry.cancel != nil {
		entry.cancel()
	}
	delete(grants, token)
}

func issue(grants map[string]grant, entry grant, lifetime time.Duration) string {
	now := time.Now()
	for token, entry := range grants {
		if !now.Before(entry.expires) {
			removeGrant(grants, token, entry)
		}
	}
	if len(grants) >= 128 {
		var oldest string
		for token, entry := range grants {
			if oldest == "" || entry.expires.Before(grants[oldest].expires) {
				oldest = token
			}
		}
		removeGrant(grants, oldest, grants[oldest])
	}
	var token [24]byte
	rand.Read(token[:])
	key := hex.EncodeToString(token[:])
	entry.expires = now.Add(lifetime)
	grants[key] = entry
	return key
}

func (s *Sessions) Connect(w http.ResponseWriter, r *http.Request, scope, destination string, partitioned bool) bool {
	key, ok := strings.CutPrefix(r.URL.Path, "/connect/")
	if r.Method != http.MethodGet || !ok {
		return false
	}
	lifetime := 12 * time.Hour
	s.mu.Lock()
	entry, found := s.links[key]
	now := time.Now()
	valid := found && entry.scope == scope && now.Before(entry.expires) &&
		(entry.owner == "" || now.Before(s.active[entry.owner]))
	var token string
	if valid {
		delete(s.links, key)
		if s.cookies == nil {
			s.cookies = make(map[string]grant)
		}
		if entry.owner != "" {
			entry.ctx, entry.cancel = context.WithCancel(context.Background())
		}
		token = issue(s.cookies, entry, lifetime)
	}
	s.mu.Unlock()
	if !valid {
		http.NotFound(w, r)
		return true
	}
	cookie := &http.Cookie{Name: sessionCookie, Value: token, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteStrictMode, Expires: time.Now().Add(lifetime)}
	if partitioned {
		cookie.SameSite, cookie.Secure, cookie.Partitioned = http.SameSiteNoneMode, true, true
	}
	http.SetCookie(w, cookie)
	http.Redirect(w, r, destination, http.StatusSeeOther)
	return true
}

func (s *Sessions) Authorized(r *http.Request, scope string) bool {
	_, ok := s.authorizedGrant(r, scope)
	return ok
}

func (s *Sessions) authorizedGrant(r *http.Request, scope string) (grant, bool) {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return grant{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.cookies[cookie.Value]
	now := time.Now()
	if expiry := s.active[entry.owner]; entry.owner != "" && expiry.Before(entry.expires) {
		entry.expires = expiry
	}
	return entry, ok && entry.scope == scope && now.Before(entry.expires)
}

func (s *Sessions) PanelRequest(r *http.Request, scope string) (*http.Request, func(), bool) {
	entry, ok := s.authorizedGrant(r, scope)
	if !ok {
		return r, func() {}, false
	}
	if entry.ctx == nil {
		return r, func() {}, true
	}
	ctx, cancel := context.WithDeadline(r.Context(), entry.expires)
	stop := context.AfterFunc(entry.ctx, cancel)
	return r.WithContext(ctx), func() { stop(); cancel() }, true
}

func (s *Sessions) Active(owner string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return time.Now().Before(s.active[owner])
}

func (s *Sessions) Register(owner string, until time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for id, expiry := range s.active {
		if !now.Before(expiry) {
			s.removeLogin(id)
		}
	}
	if owner == "" || !now.Before(until) || len(s.active) >= sessionLimit || !s.active[owner].IsZero() {
		return false
	}
	if s.active == nil {
		s.active = make(map[string]time.Time)
	}
	s.active[owner] = until
	return true
}

func (s *Sessions) Renew(owner string, until time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	expiry := s.active[owner]
	if !time.Now().Before(expiry) {
		return false
	}
	if until.After(expiry) {
		s.active[owner] = until
	}
	return true
}

func (s *Sessions) removeLogin(owner string) {
	delete(s.active, owner)
	for _, grants := range []map[string]grant{s.links, s.cookies} {
		for token, entry := range grants {
			if entry.owner == owner {
				removeGrant(grants, token, entry)
			}
		}
	}
}

func (s *Sessions) Revoke(w http.ResponseWriter, owner string) {
	if owner != "" {
		s.mu.Lock()
		s.removeLogin(owner)
		s.mu.Unlock()
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: -1})
}
