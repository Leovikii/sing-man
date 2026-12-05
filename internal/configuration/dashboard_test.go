package configuration

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestDesktopDashboardRespectsProfileSettings(t *testing.T) {
	for _, fixture := range []string{
		` { "services":[{"type":"api","dashboard":true}] } `,
		` { "services":[{"type":"api","dashboard":false}] } `,
		` { "services":[{"type":"api","dashboard":{"enabled":false}}] } `,
		` { "services":[{"type":"api","dashboard":{}}] } `,
		` { "experimental":{"clash_api":{"external_ui":"dashboard"}} } `,
	} {
		raw := []byte(fixture)
		got, address, secret, err := PrepareDesktopDashboard(raw)
		if err != nil || address != "" || secret != "" || !bytes.Equal(got, raw) {
			t.Fatalf("changed existing dashboard settings: %s, %v", got, err)
		}
	}
}

func TestDesktopDashboardAddsAuthenticatedLoopbackService(t *testing.T) {
	raw := []byte(`{"services":[{"type":"api","tls":{"enabled":true}}],"unknown":true}`)
	got, address, secret, err := PrepareDesktopDashboard(raw)
	if err != nil || !strings.HasPrefix(address, "127.0.0.1:") || len(secret) < 20 {
		t.Fatalf("dashboard address=%q, secret length=%d, error=%v", address, len(secret), err)
	}
	var result struct {
		Services []map[string]json.RawMessage
		Unknown  bool
	}
	if err := json.Unmarshal(got, &result); err != nil || !result.Unknown || len(result.Services) != 2 ||
		string(result.Services[0]["tls"]) != `{"enabled":true}` || string(result.Services[1]["secret"]) != `"`+secret+`"` {
		t.Fatalf("unexpected dashboard runtime configuration: %v", err)
	}
}
