package dashboard

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strings"
	"sync"
	"time"
)

const sessionCookie = "sing-man-dashboard"

type grant struct {
	scope   string
	expires time.Time
}

// Sessions binds one-time links and panel cookies to a specific host or core session.
type Sessions struct {
	mu      sync.Mutex
	links   map[string]grant
	cookies map[string]grant
}

func (s *Sessions) Link(scope string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.links == nil {
		s.links = make(map[string]grant)
	}
	return "/connect/" + issue(s.links, scope, time.Minute)
}

func issue(grants map[string]grant, scope string, lifetime time.Duration) string {
	now := time.Now()
	for token, entry := range grants {
		if !now.Before(entry.expires) {
			delete(grants, token)
		}
	}
	if len(grants) >= 128 {
		var oldest string
		for token, entry := range grants {
			if oldest == "" || entry.expires.Before(grants[oldest].expires) {
				oldest = token
			}
		}
		delete(grants, oldest)
	}
	var token [24]byte
	rand.Read(token[:])
	key := hex.EncodeToString(token[:])
	grants[key] = grant{scope, now.Add(lifetime)}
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
	valid := found && entry.scope == scope && time.Now().Before(entry.expires)
	var token string
	if valid {
		delete(s.links, key)
		if s.cookies == nil {
			s.cookies = make(map[string]grant)
		}
		token = issue(s.cookies, scope, lifetime)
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
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.cookies[cookie.Value]
	return ok && entry.scope == scope && time.Now().Before(entry.expires)
}
