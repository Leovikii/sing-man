package dashboard

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestPanelLinksExpireAndCookiesFollowCoreSession(t *testing.T) {
	var sessions Sessions
	expired := sessions.Link("core-a")
	sessions.links[strings.TrimPrefix(expired, "/connect/")] = grant{"core-a", time.Now().Add(-time.Second)}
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
