package server

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func TestHTTPLoginAtWildcardDestination(t *testing.T) {
	site := Site{Bind: DefaultBind, Names: []string{"router.test"}}
	if err := site.ResetPassword("example-password"); err != nil {
		t.Fatal(err)
	}
	web := Web{Site: site}
	for _, ip := range []string{"192.0.2.8", "2001:db8::8"} {
		origin := "http://" + net.JoinHostPort(ip, "9091")
		request := httptest.NewRequest(http.MethodPost, origin+"/api/v1/login", strings.NewReader(`{"password":"example-password"}`))
		request.RemoteAddr = net.JoinHostPort(ip, "30200")
		request = request.WithContext(context.WithValue(request.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.ParseIP(ip), Port: 9091}))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Origin", origin)
		reply := httptest.NewRecorder()
		web.Handler().ServeHTTP(reply, request)
		cookies := reply.Result().Cookies()
		if reply.Code != http.StatusOK || len(cookies) != 1 || cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].Domain != "" || cookies[0].SameSite != http.SameSiteStrictMode {
			t.Fatalf("invalid HTTP login response for %s: %d, %s", ip, reply.Code, reply.Header())
		}
	}
}

type workerTransport func(*http.Request) (*http.Response, error)

func TestLoginSchedulesEachSourceAndBoundsConcurrentWork(t *testing.T) {
	var web Web
	now := time.Now()
	if !web.beginLogin("192.0.2.1:6000", now) {
		t.Fatal("first source was blocked")
	}
	if web.beginLogin("[::ffff:192.0.2.1]:6001", now) {
		t.Fatal("a different source port or mapped IP bypassed the source limit")
	}
	if !web.beginLogin("192.0.2.2:6000", now) || web.beginLogin("192.0.2.3:6000", now) {
		t.Fatal("another source should be admitted up to the global concurrency limit")
	}
	web.endLogin()
	web.endLogin()
	if web.beginLogin("192.0.2.1:6000", now) || !web.beginLogin("192.0.2.1:6000", now.Add(2*time.Second)) {
		t.Fatal("the source cooldown was not enforced")
	}
	web.endLogin()
}

func (send workerTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return send(request)
}

func TestProfilePreviewForwardsID(t *testing.T) {
	site := Site{Names: []string{"router.test"}, SessionKey: []byte("test session key")}
	web := Web{Site: site, Worker: &http.Client{Transport: workerTransport(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path != "/configuration" || request.URL.Query().Get("profileId") != "requested-id" {
			t.Errorf("worker received %s", request.URL)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("null"))}, nil
	})}}
	request := httptest.NewRequest("GET", "http://router.test/api/v1/configuration?profileId=requested-id", nil)
	request.AddCookie(&http.Cookie{Name: cookieName, Value: site.token(time.Now().Add(time.Minute))})
	reply := httptest.NewRecorder()
	web.Handler().ServeHTTP(reply, request)
	if reply.Code != http.StatusOK || reply.Body.String() != "null" {
		t.Fatalf("response: %d %s", reply.Code, reply.Body.String())
	}
}

func TestWebManagementBoundary(t *testing.T) {
	const host = "http://router.test:9091"
	site := Site{Names: []string{"router.test"}, SessionKey: []byte("test session key")}
	web := Web{Site: site, Version: "0.1.0-test.1", Files: fstest.MapFS{"index.html": {Data: []byte("Sing Man")}}}
	mux := web.Handler()
	for _, test := range []struct {
		method, target, origin string
		code                   int
	}{
		{"GET", host + "/api/v1/identity", "", 200},
		{"GET", host + "/api/v1/snapshot", "", 401},
		{"GET", host + "/dashboard/", "", 401},
		{"POST", host + "/api/v1/commands", "http://foreign.test", 403},
		{"GET", "http://foreign.test/api/v1/identity", "", 421},
	} {
		request := httptest.NewRequest(test.method, test.target, strings.NewReader("{}"))
		request.Header.Set("Origin", test.origin)
		request.Header.Set("Content-Type", "application/json")
		reply := httptest.NewRecorder()
		mux.ServeHTTP(reply, request)
		if reply.Code != test.code {
			t.Errorf("%s %s: got %d want %d", test.method, test.target, reply.Code, test.code)
		}
	}
	req := httptest.NewRequest("GET", host+"/api/v1/identity", nil)
	req.AddCookie(&http.Cookie{Name: cookieName, Value: site.token(time.Now().Add(time.Minute))})
	if !site.authorized(req) {
		t.Fatal("valid session rejected")
	}
	expired := httptest.NewRequest("GET", host+"/api/v1/identity", nil)
	expired.AddCookie(&http.Cookie{Name: cookieName, Value: site.token(time.Now().Add(-time.Minute))})
	if site.authorized(expired) {
		t.Fatal("expired session accepted")
	}
}
