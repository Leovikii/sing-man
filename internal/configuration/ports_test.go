package configuration

import (
	"bytes"
	"fmt"
	"testing"
)

func TestDesktopBridgePortScope(t *testing.T) {
	const gate = `[
		{"type":"logical","mode":"and","rules":[{"network":"tcp"},{"port":[80,443],"invert":true}]},
		{"type":"logical","mode":"and","rules":[{"network":"udp"},{"port":[443],"invert":true}]},
		{"ip_is_private":true},{"clash_mode":"direct"}
	]`
	raw := []byte(fmt.Sprintf(`{"outbounds":[{"type":"direct","tag":"DR"},{"type":"bridge","tag":"BR"}],"route":{"rules":[
		{"action":"hijack-dns","port":53},
		{"type":"logical","mode":"or","outbound":"DR","rules":%s},
		{"type":"logical","mode":"and","outbound":"BR","rules":[{"preferred_by":"BR"},{"type":"logical","mode":"or","rules":%s}]}
	]}}`, gate, gate))
	if _, err := WithoutPortLimits(raw, false); err == nil {
		t.Fatal("the Linux override accepted a Windows bridge template")
	}
	candidate, err := WithoutPortLimits(raw, true)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(candidate, []byte(`"network"`)) || bytes.Count(candidate, []byte(`"ip_is_private"`)) != 2 ||
		!bytes.Contains(candidate, []byte(`"preferred_by": "BR"`)) || !bytes.Contains(candidate, []byte(`"hijack-dns"`)) {
		t.Fatalf("unexpected desktop port override: %s", candidate)
	}
}
