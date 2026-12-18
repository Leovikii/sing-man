package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"testing/synctest"
	"time"
)

func TestHTTPLoginAtWildcardDestination(t *testing.T) {
	site := Site{Bind: DefaultBind, Names: []string{"router.test"}}
	if err := site.SetCredentials(testCredentials); err != nil {
		t.Fatal(err)
	}
	web := Web{Site: site}
	for _, ip := range []string{"192.0.2.8", "2001:db8::8"} {
		origin := "http://" + net.JoinHostPort(ip, "9091")
		request := httptest.NewRequest(http.MethodPost, origin+"/api/v1/login", strings.NewReader(`{"username":"admin","password":"example-password"}`))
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

func TestSharedEventStreams(t *testing.T) {
	var web Web
	dir := t.TempDir()
	var listeners []chan string
	for range maxEventStreams {
		ch, status := web.subscribe(dir, "test")
		if status != 0 {
			t.Fatal(status)
		}
		listeners = append(listeners, ch)
		defer web.unsubscribe(ch)
	}
	web.Site = Site{Username: "admin", Names: []string{"router.test"}, SessionKey: []byte(strings.Repeat("x", 32))}
	req := httptest.NewRequest("GET", "http://router.test/api/v1/events", nil)
	req.AddCookie(testSession(&web, time.Now().Add(time.Minute)))
	rec := httptest.NewRecorder()
	web.events(rec, req, dir)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatal(rec.Code)
	}
	for range 5 {
		if err := os.WriteFile(filepath.Join(dir, "preferences"), nil, 0600); err != nil {
			t.Fatal(err)
		}
		for _, ch := range listeners[1:] {
			select {
			case kind := <-ch:
				if kind != "preferences" {
					t.Fatal(kind)
				}
			case <-time.After(time.Second):
				t.Fatal("slow reader blocked other streams")
			}
		}
	}
	if <-listeners[0] != "all" {
		t.Fatal("missed invalidation")
	}
	for _, ch := range listeners {
		web.unsubscribe(ch)
	}
	if _, status := web.subscribe(filepath.Join(dir, "missing"), "test"); status != http.StatusServiceUnavailable {
		t.Fatal("watcher still active", status)
	}
}

func TestEvents(t *testing.T) {
	web := Web{Site: Site{Username: "admin", Names: []string{"router.test"}, SessionKey: []byte(strings.Repeat("x", 32))}}
	req := httptest.NewRequest("GET", "http://router.test/api/v1/events", nil)
	rec := httptest.NewRecorder()
	web.Handler().ServeHTTP(rec, req)
	if rec.Code != 401 {
		t.Fatal(rec.Code)
	}
	dir := t.TempDir()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { web.events(w, r, dir) }))
	defer srv.Close()
	req, _ = http.NewRequest("GET", srv.URL, nil)
	req.AddCookie(testSession(&web, time.Now().Add(time.Minute)))
	c := srv.Client()
	c.Timeout = 3 * time.Second
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatal(res.Status)
	}
	if err := os.WriteFile(filepath.Join(dir, "state"), []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	const want = ": ready\n\ndata: state\n\n"
	data := make([]byte, len(want))
	if _, err := io.ReadFull(res.Body, data); err != nil || string(data) != want {
		t.Fatal(string(data), err)
	}
	if err := os.WriteFile(filepath.Join(dir, "state"), []byte{42, 0, 0, 0, 0, 0, 0, 0}, 0600); err != nil {
		t.Fatal(err)
	}
	const versioned = "data: state:42\n\n"
	data = make([]byte, len(versioned))
	if _, err := io.ReadFull(res.Body, data); err != nil || string(data) != versioned {
		t.Fatal(string(data), err)
	}
	logout := httptest.NewRequest("POST", "http://router.test/api/v1/logout", strings.NewReader("{}"))
	logout.Header.Set("Origin", "http://router.test")
	logout.Header.Set("Content-Type", "application/json")
	logout.AddCookie(req.Cookies()[0])
	web.Handler().ServeHTTP(rec, logout)
	os.WriteFile(filepath.Join(dir, "preferences"), nil, 0600)
	if data, err := io.ReadAll(res.Body); err != nil || len(data) > 0 {
		t.Fatal(string(data), err)
	}
}

func TestSessionExpiryAndRenewal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		web := Web{Site: Site{Username: "admin", Names: []string{"router.test"}, SessionKey: []byte(strings.Repeat("x", 32))}}
		handler := web.Handler()
		cookie := testSession(&web, time.Now().Add(90*24*time.Hour))
		visit := func() *httptest.ResponseRecorder {
			req := httptest.NewRequest("GET", "http://router.test/api/v1/identity", nil)
			req.AddCookie(cookie)
			reply := httptest.NewRecorder()
			handler.ServeHTTP(reply, req)
			return reply
		}
		time.Sleep(60 * 24 * time.Hour)
		if visit().Header().Get("Set-Cookie") != "" {
			t.Fatal("renewed with exactly 30 days remaining")
		}
		time.Sleep(time.Second)
		next := visit().Result().Cookies()
		if len(next) != 1 || time.Until(next[0].Expires) != 90*24*time.Hour || strings.Split(next[0].Value, ".")[1] != strings.Split(cookie.Value, ".")[1] {
			t.Fatal("visit did not renew the same login for 90 days")
		}
		cookie.Value = "0" + cookie.Value
		if reply := visit(); reply.Header().Get("Set-Cookie") != "" || !strings.Contains(reply.Body.String(), `"authenticated":false`) {
			t.Fatal("tampered session accepted")
		}

		// Another listener keeps the filesystem watcher outside this virtual clock test.
		other := make(chan string)
		web.listeners = map[chan string]string{other: "another device"}
		req := httptest.NewRequest("GET", "http://router.test/api/v1/events", nil)
		req.AddCookie(testSession(&web, time.Now().Add(55*time.Second)))
		start := time.Now()
		reply := httptest.NewRecorder()
		web.events(reply, req, "")
		if reply.Code != 200 || time.Since(start) != 55*time.Second || strings.Count(reply.Body.String(), ": ping") != 2 || reply.Header().Get("Set-Cookie") != "" {
			t.Fatalf("unexpected stream lifetime or renewal: %v, %s", time.Since(start), reply.Body)
		}
		reply = httptest.NewRecorder()
		web.events(reply, req, "")
		if reply.Code != 401 || len(web.listeners) != 1 {
			t.Fatal("expired SSE cookie reconnected or displaced another device")
		}
	})
}

type workerTransport func(*http.Request) (*http.Response, error)

func TestFirstSetupAndSessionLifecycle(t *testing.T) {
	const origin = "http://router.test:9091"
	dir := t.TempDir()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	bind := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	if err := Setup(dir, bind, nil, []string{"router.test"}, os.Getgid()); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "host.json")
	initial := Site{Names: []string{"router.test"}}
	initial.ClearCredentials()
	var initialized Site
	web := Web{Site: initial, Worker: &http.Client{Transport: workerTransport(func(r *http.Request) (*http.Response, error) {
		result := httptest.NewRecorder()
		if r.URL.Path == "/setup-credentials" {
			credentials, ok := ReadCredentials(result, r)
			if !ok {
				t.Fatal("worker did not receive credentials")
			}
			var err error
			initialized, err = InitializeCredentials(file, credentials)
			if err != nil {
				t.Fatal(err)
			}
			writeJSON(result, initialized)
		} else if r.URL.Query().Has("background") {
			writeJSON(result, map[string]bool{"refresh": false})
		} else if r.URL.Query().Has("fail") {
			result.WriteHeader(http.StatusBadRequest)
		} else if r.URL.Query().Has("error") {
			writeJSON(result, map[string]any{"notice": map[string]string{"intent": "error"}})
		} else if r.URL.Path == "/commands" || r.URL.Path == "/preferences" {
			result.Header().Set("X-Sing-Man-Renew", "1")
		}
		return result.Result(), nil
	})}}
	handler := web.Handler()
	peer := 0
	call := func(method, path, source, body string, cookie *http.Cookie, status int) *httptest.ResponseRecorder {
		t.Helper()
		peer++
		r := httptest.NewRequest(method, origin+"/api/v1/"+path, strings.NewReader(body))
		r.RemoteAddr = fmt.Sprintf("192.0.2.%d:30000", peer)
		r.Header.Set("Origin", source)
		r.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s: status %d, want %d, body %s", method, path, w.Code, status, w.Body)
		}
		return w
	}
	if body := call("GET", "identity", "", "", nil, 200).Body; !strings.Contains(body.String(), `"setupRequired":true`) {
		t.Fatal(body)
	}
	call("GET", "snapshot", "", "", nil, 401)
	credentials := `{"username":"owner","password":"test password"}`
	call("POST", "setup", "http://router.test:9092", credentials, nil, 403)
	created := call("POST", "setup", origin, credentials, nil, 200)
	if strings.Contains(created.Body.String(), "sessionKey") || !strings.Contains(created.Body.String(), `"setupRequired":false`) {
		t.Fatal(created.Body)
	}
	cookie := created.Result().Cookies()[0]
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || time.Until(cookie.Expires) < sessionDuration-time.Minute {
		t.Fatalf("unexpected persistent cookie: %s", cookie)
	}
	call("POST", "setup", origin, credentials, nil, 409)
	call("POST", "dashboard?path=/ui/", "", "{}", cookie, 403)
	call("POST", "dashboard?path=/ui/", "http://router.test:9092", "{}", cookie, 403)
	call("POST", "login", origin, `{"username":"admin","password":"test password"}`, nil, 401)
	session := call("POST", "login", origin, `{"username":"owner","password":"test password"}`, nil, 200).Result().Cookies()[0]
	if time.Until(session.Expires) < sessionDuration-time.Minute || session.Value == cookie.Value {
		t.Fatalf("unexpected session cookie: %s", session)
	}
	old := testSession(&web, time.Now().Add(renewalWindow-time.Hour))
	if call("PUT", "preferences?fail=1", origin, "{}", old, 400).Header().Get("Set-Cookie") != "" {
		t.Fatal("failed update renewed the session")
	}
	if cookies := call("PUT", "preferences", origin, "{}", old, 200).Result().Cookies(); len(cookies) != 1 || time.Until(cookies[0].Expires) < sessionDuration-time.Minute {
		t.Fatal("successful update did not renew the session")
	}
	for _, request := range [][2]string{{"GET", "snapshot"}, {"POST", "commands?background=1"}, {"POST", "commands?error=1"}, {"POST", "configuration"}} {
		if cookies := call(request[0], request[1], origin, "{}", old, 200).Result().Cookies(); len(cookies) != 0 {
			t.Fatal("background request renewed the session")
		}
	}
	renewed := call("POST", "commands", origin, "{}", old, 200).Result().Cookies()
	if len(renewed) != 1 || time.Until(renewed[0].Expires) < sessionDuration-time.Minute {
		t.Fatal("foreground command did not renew the session")
	}
	call("POST", "logout", origin, "{}", old, 200)
	// Logout clears this browser. Stateless copies remain valid until expiry or key rotation.
	call("GET", "snapshot", "", "", renewed[0], 200)
	if cookie := call("POST", "logout", origin, "{}", cookie, 200).Result().Cookies()[0]; cookie.MaxAge >= 0 {
		t.Fatal("logout did not remove the cookie")
	}
	initialized.ClearCredentials()
	reset := httptest.NewRequest("GET", origin+"/api/v1/identity", nil)
	reset.AddCookie(cookie)
	if _, id := initialized.session(reset); id != "" || !initialized.NeedsSetup() {
		t.Fatal("reset preserved the session or left credentials configured")
	}
}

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
	if !web.beginLogin("[2001:db8:1::1]:6000", now) || web.beginLogin("[2001:db8:1::2]:6000", now) {
		t.Fatal("IPv6 addresses on the same subnet must share a cooldown")
	}
	web.endLogin()
}

func TestLoginTableCapacityAllowsNewSources(t *testing.T) {
	var web Web
	now := time.Now()
	for i := 0; i <= 256; i++ {
		if !web.beginLogin(fmt.Sprintf("[2001:db8:%x::1]:6000", i), now.Add(time.Duration(i)*time.Millisecond)) {
			t.Fatalf("new source %d was rejected", i)
		}
		web.endLogin()
	}
	if len(web.loginAt) != 256 || web.beginLogin("[2001:db8:100::2]:7000", now.Add(time.Second)) {
		t.Fatal("login source capacity or IPv6 cooldown was not maintained")
	}
}

func (send workerTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return send(request)
}

func testSession(web *Web, expiry time.Time) *http.Cookie {
	return &http.Cookie{Name: cookieName, Value: web.currentSite().signSession(expiry, newSessionID())}
}

func TestWebRestartKeepsLoginUntilKeyRotation(t *testing.T) {
	site := Site{Username: "admin", Names: []string{"router.test"}, SessionKey: []byte(strings.Repeat("x", 32))}
	cookie := testSession(&Web{Site: site}, time.Now().Add(sessionDuration))
	request := httptest.NewRequest("GET", "http://router.test/api/v1/identity", nil)
	request.AddCookie(cookie)
	for _, want := range []bool{true, false} {
		restarted := Web{Site: site}
		response := httptest.NewRecorder()
		restarted.Handler().ServeHTTP(response, request)
		var identity struct{ Authenticated bool }
		if err := json.NewDecoder(response.Body).Decode(&identity); err != nil || identity.Authenticated != want {
			t.Fatalf("identity = %+v, want %v (%v)", identity, want, err)
		}
		if want {
			if err := site.SetCredentials(testCredentials); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestPanelLimitsClonedStreamingRequest(t *testing.T) {
	var received int64
	web := &Web{Site: Site{Names: []string{"router.test"}}, PanelPort: "9092",
		Worker: &http.Client{Transport: workerTransport(func(r *http.Request) (*http.Response, error) {
			var err error
			received, err = io.Copy(io.Discard, r.Body)
			return nil, err
		})},
	}
	link := web.panelSessions.LinkFor("router.test", "fixture", time.Now().Add(time.Minute))
	response := httptest.NewRecorder()
	web.panelSessions.Connect(response, httptest.NewRequest(http.MethodGet, link, nil), "router.test", "/ui/", false)
	request := httptest.NewRequest(http.MethodPatch, "http://router.test:9092/configs", strings.NewReader(strings.Repeat("x", MaxRequestBody+8)))
	request.ContentLength = -1
	request.Header.Set("Origin", "http://router.test:9092")
	request.AddCookie(response.Result().Cookies()[0])
	response = httptest.NewRecorder()
	web.PanelHandler().ServeHTTP(response, request)
	if response.Code != http.StatusRequestEntityTooLarge || received != MaxRequestBody {
		t.Fatalf("forwarded %d bytes and got status %d", received, response.Code)
	}
}

func TestProfilePreviewForwardsID(t *testing.T) {
	site := Site{Username: "admin", Names: []string{"router.test"}, SessionKey: []byte(strings.Repeat("x", 32))}
	web := Web{Site: site, Worker: &http.Client{Transport: workerTransport(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path != "/configuration" || (request.Method == "GET" && request.URL.Query().Get("profileId") != "requested-id") {
			t.Errorf("worker received %s", request.URL)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("null"))}, nil
	})}}
	request := httptest.NewRequest("GET", "http://router.test/api/v1/configuration?profileId=requested-id", nil)
	request.AddCookie(testSession(&web, time.Now().Add(time.Minute)))
	reply := httptest.NewRecorder()
	web.Handler().ServeHTTP(reply, request)
	if reply.Code != http.StatusOK || reply.Body.String() != "null" {
		t.Fatalf("response: %d %s", reply.Code, reply.Body.String())
	}
	for _, status := range []int{http.StatusUnauthorized, http.StatusOK} {
		request := httptest.NewRequest("POST", "http://router.test/api/v1/configuration", strings.NewReader("{}"))
		request.Header.Set("Origin", "http://router.test")
		request.Header.Set("Content-Type", "application/json")
		if status == http.StatusOK {
			request.AddCookie(testSession(&web, time.Now().Add(time.Minute)))
		}
		reply := httptest.NewRecorder()
		web.Handler().ServeHTTP(reply, request)
		if reply.Code != status || reply.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("preview: %d %s", reply.Code, reply.Body.String())
		}
	}
}

func TestWebManagementBoundary(t *testing.T) {
	const host = "http://router.test:9091"
	site := Site{Username: "admin", Names: []string{"router.test"}, SessionKey: []byte(strings.Repeat("x", 32))}
	web := Web{Site: site, Version: "0.1.0-test.1", Files: fstest.MapFS{"index.html": {Data: []byte("Sing Man")}}}
	mux := web.Handler()
	for _, test := range []struct {
		method, target, origin string
		code                   int
	}{
		{"GET", host + "/api/v1/identity", "", 200},
		{"GET", host + "/api/v1/snapshot", "", 401},
		{"POST", host + "/api/v1/dashboard?path=/dashboard/", host, 401},
		{"GET", host + "/api/v1/dashboard?path=/dashboard/", "", 404},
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
	req.AddCookie(&http.Cookie{Name: cookieName, Value: site.signSession(time.Now().Add(time.Minute), newSessionID())})
	if _, id := site.session(req); id == "" {
		t.Fatal("valid session rejected")
	}
	expired := httptest.NewRequest("GET", host+"/api/v1/identity", nil)
	expired.AddCookie(&http.Cookie{Name: cookieName, Value: site.signSession(time.Now().Add(-time.Minute), newSessionID())})
	if _, id := site.session(expired); id != "" {
		t.Fatal("expired session accepted")
	}
}

func TestDashboardUsesSeparatePanelOriginAndCredentials(t *testing.T) {
	site := Site{Username: "admin", Names: []string{"router.test"}, SessionKey: []byte(strings.Repeat("x", 32))}
	web := Web{Site: site, PanelPort: "9092", Files: fstest.MapFS{}, Worker: &http.Client{Transport: workerTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/ui/" || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Errorf("unexpected panel upstream request: %s", r.URL.Path)
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Set-Cookie": {"ignored=1"}}, Body: io.NopCloser(strings.NewReader("panel"))}, nil
	})}}
	management, panel := web.Handler(), web.PanelHandler()
	request := httptest.NewRequest(http.MethodPost, "http://router.test:9091/api/v1/dashboard?path=/ui/", strings.NewReader("{}"))
	request.Header.Set("Origin", "http://router.test:9091")
	request.Header.Set("Content-Type", "application/json")
	admin := testSession(&web, time.Now().Add(time.Minute))
	request.AddCookie(admin)
	response := httptest.NewRecorder()
	management.ServeHTTP(response, request)
	var connection struct{ URL string }
	if err := json.NewDecoder(response.Body).Decode(&connection); err != nil {
		t.Fatal(err)
	}
	location, err := url.Parse(connection.URL)
	if err != nil || response.Code != http.StatusOK || location.Host != "router.test:9092" {
		t.Fatalf("panel connect did not issue a link to the separate origin: %d %v", response.Code, location)
	}
	connect := httptest.NewRequest(http.MethodGet, location.String(), nil)
	response = httptest.NewRecorder()
	panel.ServeHTTP(response, connect)
	cookies := response.Result().Cookies()
	if response.Code != http.StatusSeeOther || len(cookies) != 1 || cookies[0].Name == admin.Name || !cookies[0].HttpOnly {
		t.Fatal("panel did not issue a separate HTTP-only cookie")
	}
	response = httptest.NewRecorder()
	panel.ServeHTTP(response, connect)
	if response.Code != http.StatusNotFound {
		t.Fatal("panel accepted a reused connection link")
	}
	page := httptest.NewRequest(http.MethodGet, "http://router.test:9092/ui/", nil)
	page.AddCookie(admin)
	response = httptest.NewRecorder()
	panel.ServeHTTP(response, page)
	if response.Code != http.StatusNotFound {
		t.Fatal("management cookie granted panel access")
	}
	page.AddCookie(cookies[0])
	response = httptest.NewRecorder()
	panel.ServeHTTP(response, page)
	if response.Code != http.StatusOK || response.Header().Get("Set-Cookie") != "" {
		t.Fatal("authenticated panel proxy failed")
	}
	response = httptest.NewRecorder()
	management.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "http://router.test:9091/ui/", nil))
	if response.Code != http.StatusNotFound {
		t.Fatal("dashboard was served on the management origin")
	}
	issue := func(owner *http.Cookie) *http.Request {
		t.Helper()
		issue := httptest.NewRequest(http.MethodPost, "http://router.test:9091/api/v1/dashboard?path=/ui/", strings.NewReader("{}"))
		issue.Header.Set("Origin", "http://router.test:9091")
		issue.Header.Set("Content-Type", "application/json")
		issue.AddCookie(owner)
		reply := httptest.NewRecorder()
		management.ServeHTTP(reply, issue)
		var body struct{ URL string }
		if err := json.NewDecoder(reply.Body).Decode(&body); err != nil || reply.Code != http.StatusOK {
			t.Fatalf("issue panel link: %d %s, %v", reply.Code, reply.Body, err)
		}
		return httptest.NewRequest(http.MethodGet, body.URL, nil)
	}
	pending := issue(admin)
	other := testSession(&web, time.Now().Add(time.Minute))
	otherLink := issue(other)
	response = httptest.NewRecorder()
	panel.ServeHTTP(response, otherLink)
	otherCookies := response.Result().Cookies()
	if response.Code != http.StatusSeeOther || len(otherCookies) != 1 {
		t.Fatal("second login did not receive a panel cookie")
	}
	active, release, ok := web.panelSessions.PanelRequest(page, "router.test")
	defer release()
	if !ok {
		t.Fatal("first login could not start a panel connection")
	}
	logout := httptest.NewRequest(http.MethodPost, "http://router.test:9091/api/v1/logout", strings.NewReader("{}"))
	logout.Header.Set("Origin", "http://router.test:9091")
	logout.Header.Set("Content-Type", "application/json")
	logout.AddCookie(admin)
	response = httptest.NewRecorder()
	management.ServeHTTP(response, logout)
	if cleared := response.Result().Cookies(); len(cleared) != 2 || cleared[0].MaxAge >= 0 || cleared[1].MaxAge >= 0 {
		t.Fatal("logout failed to clear both cookies")
	}
	select {
	case <-active.Context().Done():
	case <-time.After(time.Second):
		t.Fatal("logout did not cancel the active dashboard connection")
	}
	otherPage := httptest.NewRequest(http.MethodGet, "http://router.test:9092/ui/", nil)
	otherPage.AddCookie(otherCookies[0])
	for _, check := range []struct {
		request *http.Request
		status  int
	}{
		{page, http.StatusNotFound}, {pending, http.StatusNotFound}, {otherPage, http.StatusOK},
	} {
		response = httptest.NewRecorder()
		panel.ServeHTTP(response, check.request)
		if response.Code != check.status {
			t.Fatalf("after logout %s: status %d, want %d", check.request.URL, response.Code, check.status)
		}
	}
}

func TestInvalidSessionKeyAndIPv6Host(t *testing.T) {
	site := Site{Names: []string{"::1"}}
	request := httptest.NewRequest(http.MethodGet, "http://[::1]/api/v1/identity", nil)
	if _, id := site.session(request); id != "" || site.Validate() == nil {
		t.Fatal("site accepted an invalid session")
	}
	if !site.acceptsHost(request.Host) || !site.acceptsHost("[::1]:9091") {
		t.Fatal("site rejected its IPv6 host")
	}
}

func TestLoginRequestBodyLimit(t *testing.T) {
	web := Web{Site: Site{Names: []string{"router.test"}}}
	request := httptest.NewRequest(http.MethodPost, "http://router.test/api/v1/login",
		strings.NewReader(`{"password":"sample"}`+strings.Repeat(" ", MaxRequestBody)))
	request.ContentLength = -1
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", "http://router.test")
	reply := httptest.NewRecorder()
	web.Handler().ServeHTTP(reply, request)
	if reply.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized login returned %d", reply.Code)
	}
}

func TestHTTPDestinationUsesDefaultPortOnlyWhenOmitted(t *testing.T) {
	for _, test := range []struct{ authority, host, port string }{
		{"192.0.2.1", "192.0.2.1", "80"},
		{"[2001:db8::1]", "2001:db8::1", "80"},
		{"router.test:9092", "router.test", "9092"},
		{"router.test:", "", ""},
		{"[192.0.2.1]:80", "", ""},
		{"192.0.2.1/path", "", ""},
		{"2001:db8::1", "", ""},
		{"user@router.test", "", ""},
	} {
		host, port := httpDestination(test.authority)
		if host != test.host || port != test.port {
			t.Errorf("httpDestination(%q) = %q, %q; want %q, %q", test.authority, host, port, test.host, test.port)
		}
	}
}
