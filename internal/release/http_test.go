package release

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/Leovikii/sing-man/internal/configuration"
)

type failingTransport struct{}

func (failingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return nil, errors.New("connection refused")
}

func TestPublicRoute(t *testing.T) {
	c, err := Client(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, address := range []string{"https://127.0.0.1", "https://github.com:8443", "https://github.com.example.org", "https://localhost"} {
		if _, err := Open(t.Context(), c, address); !errors.Is(err, configuration.ErrAddressScope) {
			t.Fatal(address, err)
		}
	}
	c.Transport = failingTransport{}
	_, err = Open(t.Context(), c, "https://github.com/test?sig=private")
	if err == nil || strings.Contains(err.Error(), "private") || !strings.Contains(err.Error(), "refused") {
		t.Fatal(err)
	}
}

func TestProxyConnect(t *testing.T) {
	seen := make(chan string, 1)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r.Method + " " + r.Host
		w.WriteHeader(http.StatusForbidden)
	}))
	defer proxy.Close()
	address, err := url.Parse(proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	client, err := Client(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	client.Transport = client.Transport.(routes).proxy
	_, err = Open(context.WithValue(t.Context(), proxyKey{}, address), client, "https://api.github.com/check?sig=private")
	if err == nil || strings.Contains(err.Error(), "private") {
		t.Fatal(err)
	}
	select {
	case got := <-seen:
		if got != "CONNECT api.github.com:443" {
			t.Fatal(got)
		}
	default:
		t.Fatal("proxy was bypassed")
	}
}
