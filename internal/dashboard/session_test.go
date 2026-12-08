package dashboard

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestVerifiedProxyChecksOnlyNewConnectionsBeforeSendingRequests(t *testing.T) {
	var requests, verifies atomic.Int32
	var allowed atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Header.Get("Authorization") != "Bearer panel-token" {
			t.Error("verified connection did not receive the dashboard token")
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer upstream.Close()
	proxy := VerifiedProxy(Endpoint{Address: strings.TrimPrefix(upstream.URL, "http://"), Token: "panel-token"}, func(context.Context) bool {
		verifies.Add(1)
		return allowed.Load()
	})
	for _, want := range []int{http.StatusBadGateway, http.StatusNoContent, http.StatusNoContent} {
		w := httptest.NewRecorder()
		proxy.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/version", nil))
		if w.Code != want {
			t.Fatalf("response %d, want %d", w.Code, want)
		}
		allowed.Store(true)
	}
	if requests.Load() != 2 || verifies.Load() != 2 {
		t.Fatalf("upstream requests %d, verifications %d", requests.Load(), verifies.Load())
	}
}

func TestProbeReadinessWaitsForPageAndAPIWithoutLogs(t *testing.T) {
	var page, api atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/ui/" && page.Load():
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusOK)
		case r.URL.Path == "/version" && api.Load():
			w.Write([]byte(`{"version":"test"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	endpoint := Endpoint{Address: strings.TrimPrefix(upstream.URL, "http://"), Path: "/ui/"}
	for _, want := range []string{"loading", "pending", "ready"} {
		result := ProbeReadiness(t.Context(), upstream.Client(), endpoint, 42)
		if result["state"] != want {
			t.Fatalf("state = %v, want %q", result, want)
		}
		if want == "loading" {
			page.Store(true)
		} else {
			api.Store(true)
		}
	}
}

func TestSessionCapacityExpiryAndRevocation(t *testing.T) {
	var sessions Sessions
	now := time.Now()
	for i := range sessionLimit {
		if !sessions.Register(strconv.Itoa(i), now.Add(time.Hour)) {
			t.Fatalf("login %d rejected before capacity", i)
		}
	}
	if sessions.Register("extra", now.Add(time.Hour)) || !sessions.Active("0") {
		t.Fatal("capacity displaced an active login")
	}
	sessions.active["0"] = now.Add(-time.Second)
	if !sessions.Register("extra", now.Add(time.Hour)) || sessions.Active("0") {
		t.Fatal("expired login did not release capacity")
	}
	renewing := make(chan struct{})
	go func() {
		defer close(renewing)
		for range 10 {
			sessions.Renew("extra", now.Add(2*time.Hour))
		}
	}()
	sessions.Revoke(httptest.NewRecorder(), "extra")
	<-renewing
	if sessions.Active("extra") || sessions.Renew("extra", now.Add(2*time.Hour)) || sessions.LinkFor("host", "extra") != "" {
		t.Fatal("renewal or dashboard link resurrected a revoked login")
	}
}

func TestPanelLinksExpireAndCookiesFollowCoreSession(t *testing.T) {
	var sessions Sessions
	expired := sessions.Link("core-a")
	sessions.links[strings.TrimPrefix(expired, "/connect/")] = grant{scope: "core-a", expires: time.Now().Add(-time.Second)}
	for _, test := range []struct{ path, scope string }{{expired, "core-a"}, {sessions.Link("core-a"), "core-b"}} {
		response := httptest.NewRecorder()
		if !sessions.Connect(response, httptest.NewRequest(http.MethodGet, test.path, nil), test.scope, "/ui/", true) || response.Code != http.StatusNotFound {
			t.Fatal("expired or wrong-session link was accepted")
		}
	}
	response := httptest.NewRecorder()
	sessions.Connect(response, httptest.NewRequest(http.MethodGet, sessions.Link("core-a"), nil), "core-a", "/ui/", true)
	cookies := response.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || !cookies[0].Secure || !cookies[0].Partitioned {
		t.Fatal("desktop panel did not set its partitioned session cookie")
	}
	request := httptest.NewRequest(http.MethodGet, "/ui/", nil)
	request.AddCookie(cookies[0])
	if !sessions.Authorized(request, "core-a") || sessions.Authorized(request, "core-b") {
		t.Fatal("panel cookie was not restricted to its issuing core session")
	}
}

func TestProxyConnectionsAreReusedWithinOneCoreSession(t *testing.T) {
	var connections atomic.Int32
	upstream := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("dashboard"))
	}))
	upstream.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			connections.Add(1)
		}
	}
	upstream.Start()
	defer upstream.Close()
	var pool ProxyPool
	defer pool.Get("", Endpoint{})
	endpoint := Endpoint{Address: strings.TrimPrefix(upstream.URL, "http://"), Path: "/ui/"}
	for _, owner := range []string{"core-a", "core-a", "core-b", "core-b"} {
		response := httptest.NewRecorder()
		pool.Get(owner, endpoint).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/ui/", nil))
		if response.Code != http.StatusOK {
			t.Fatalf("dashboard proxy returned %d", response.Code)
		}
	}
	if got := connections.Load(); got != 2 {
		t.Fatalf("want one connection per core session, got %d", got)
	}
}
