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
const grantLimit = 128

type grant struct {
	scope      string
	ownerUntil time.Time
	owner      string
	expires    time.Time
	ctx        context.Context
	cancel     context.CancelFunc
}

// Sessions binds one-time links and panel cookies to a specific host or core session.
type Sessions struct {
	mu      sync.Mutex
	links   map[string]grant
	cookies map[string]grant
}

func (s *Sessions) Link(scope string) string {
	return s.LinkFor(scope, "", time.Time{})
}

func (s *Sessions) LinkFor(scope, owner string, until time.Time) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if owner != "" && !time.Now().Before(until) {
		return ""
	}
	if s.links == nil {
		s.links = make(map[string]grant)
	}
	return "/connect/" + issue(s.links, grant{scope: scope, owner: owner, ownerUntil: until}, time.Minute)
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
	if len(grants) >= grantLimit {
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
	if entry.owner != "" && entry.ownerUntil.Before(entry.expires) {
		entry.expires = entry.ownerUntil
	}
	grants[key] = entry
	return key
}

func (s *Sessions) Connect(w http.ResponseWriter, r *http.Request, scope, destination string, partitioned bool) bool {
	key, ok := strings.CutPrefix(r.URL.Path, "/connect/")
	if r.Method != http.MethodGet || !ok {
		return false
	}
	var expires time.Time
	s.mu.Lock()
	entry, found := s.links[key]
	now := time.Now()
	valid := found && entry.scope == scope && now.Before(entry.expires)
	var token string
	if valid {
		delete(s.links, key)
		if s.cookies == nil {
			s.cookies = make(map[string]grant)
		}
		if entry.owner != "" {
			entry.ctx, entry.cancel = context.WithCancel(context.Background())
		}
		token = issue(s.cookies, entry, 12*time.Hour)
		expires = s.cookies[token].expires
	}
	s.mu.Unlock()
	if !valid {
		http.NotFound(w, r)
		return true
	}
	cookie := &http.Cookie{Name: sessionCookie, Value: token, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteStrictMode, Expires: expires}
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

func (s *Sessions) Revoke(w http.ResponseWriter, owner string) {
	if owner != "" {
		s.mu.Lock()
		for _, grants := range []map[string]grant{s.links, s.cookies} {
			for token, entry := range grants {
				if entry.owner == owner {
					removeGrant(grants, token, entry)
				}
			}
		}
		s.mu.Unlock()
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: -1})
}
