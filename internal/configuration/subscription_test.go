package configuration

import (
	"bytes"
	"context"
	"crypto/x509"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSubscriptionUserAgentIncludesRedirect(t *testing.T) {
	const raw = " {\n\"inbounds\": []\n}\n"
	fixture := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if agent := r.UserAgent(); agent != "sing-box" {
			t.Errorf("%s user agent = %q", r.URL.Path, agent)
		}
		if r.URL.Path == "/" {
			http.Redirect(w, r, "/config", http.StatusFound)
			return
		}
		w.Write([]byte(raw))
	}))
	defer fixture.Close()
	roots := x509.NewCertPool()
	roots.AddCert(fixture.Certificate())
	got, err := DownloadSubscription(context.Background(), fixture.URL, roots, []string{"127.0.0.1"})
	if err != nil || !bytes.Equal(got, []byte(raw)) {
		t.Fatalf("subscription = %q, %v", got, err)
	}
}
