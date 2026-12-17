package configuration

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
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

func TestCurrentPortTemplates(t *testing.T) {
	const udp = `{"type":"logical","mode":"and","rules":[{"network":"udp"},{"invert":true,"port":[443,8443]}]}`
	const global = `{"clash_mode":"global","invert":true}`
	const private = `{"ip_is_private":true}`
	const direct = `{"clash_mode":"direct"}`
	const geo = `{"rule_set":"geoip-cn"}`
	const geoOrUDP = `{"type":"logical","mode":"or","rules":[` + udp + `,` + geo + `]}`
	const geoOutsideGlobal = `{"type":"logical","mode":"and","rules":[` + global + `,` + geoOrUDP + `]}`
	const keptGeo = `{"type":"logical","mode":"and","rules":[` + global + `,` + geo + `]}`
	const directRule = `{"type":"logical","mode":"or","outbound":"local","rules":[` + geoOutsideGlobal + `,` + private + `,` + direct + `]}`
	const keptDirect = `{"type":"logical","mode":"or","outbound":"local","rules":[` + keptGeo + `,` + private + `,` + direct + `]}`
	const bridgeMatch = `{"preferred_by":"desktop-link"}`
	const bridgeRule = `{"type":"logical","mode":"and","outbound":"desktop-link","rules":[` + bridgeMatch + `,{"type":"logical","mode":"or","rules":[` + geoOutsideGlobal + `,` + private + `,` + direct + `]}]}`
	const keptBridge = `{"type":"logical","mode":"and","outbound":"desktop-link","rules":[` + bridgeMatch + `,{"type":"logical","mode":"or","rules":[` + keptGeo + `,` + private + `,` + direct + `]}]}`
	const standalone = `{"type":"logical","mode":"and","outbound":"local","rules":[` + global + `,{"network":"udp"},{"invert":true,"port":[443,8443]}]}`
	const dns = `{"port":53,"action":"hijack-dns"}`
	const icmp = `{"network":"icmp","outbound":"local"}`

	for _, test := range []struct {
		name, input, want string
		desktop           bool
	}{
		{"windows", dns + "," + bridgeRule + "," + directRule + "," + icmp, dns + "," + keptBridge + "," + keptDirect + "," + icmp, true},
		{"linux", dns + "," + strings.Replace(directRule, `"outbound"`, `"action":"bypass","outbound"`, 1) + "," + icmp,
			dns + "," + strings.Replace(keptDirect, `"outbound"`, `"action":"bypass","outbound"`, 1) + "," + icmp, false},
		{"momo", dns + "," + standalone + "," + icmp, dns + "," + icmp, false},
		{"single branch", `{"type":"logical","mode":"or","action":"bypass","outbound":"local","rules":[` + udp + `,` + private + `]}`,
			`{"action":"bypass","outbound":"local","ip_is_private":true}`, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			outbounds := `{"type":"direct","tag":"local"}`
			if test.desktop {
				outbounds += `,{"type":"bridge","tag":"desktop-link"}`
			}
			raw := []byte(`{"outbounds":[` + outbounds + `],"route":{"rules":[` + test.input + `]}}`)
			result, err := WithoutPortLimits(raw, test.desktop)
			if err != nil {
				t.Fatal(err)
			}
			var config struct {
				Route struct{ Rules []any }
			}
			var want []any
			if err := json.Unmarshal(result, &config); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte("["+test.want+"]"), &want); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(config.Route.Rules, want) {
				t.Fatalf("unexpected route: %s", result)
			}
		})
	}
}

func TestPortScopeIgnoresOtherRules(t *testing.T) {
	const gate = `{"type":"logical","mode":"and","outbound":"local","rules":[{"network":"udp"},{"port":[443],"invert":true}]}`
	const config = `{"outbounds":[{"type":"direct","tag":"local"},{"type":"selector","tag":"proxy"}],"route":{"rules":[%s]}}`
	for _, rule := range []string{
		strings.Replace(gate, `"local"`, `"proxy"`, 1),
		strings.Replace(gate, `"invert":true`, `"invert":false`, 1),
		strings.Replace(gate, `"mode":"and"`, `"mode":"and","invert":true`, 1),
		strings.Replace(gate, `"outbound":`, `"action":"reject","outbound":`, 1),
	} {
		if _, err := WithoutPortLimits([]byte(fmt.Sprintf(config, rule)), false); err == nil {
			t.Errorf("accepted non-bypass rule %s", rule)
		}
	}
}

func TestPortScopeAcceptsSinglePortNumber(t *testing.T) {
	const raw = `{"outbounds":[{"type":"direct","tag":"local"}],"route":{"rules":[
		{"type":"logical","mode":"and","outbound":"local","rules":[{"network":"udp"},{"port":443,"invert":true}]},
		{"action":"hijack-dns","port":53}
	]}}`
	result, err := WithoutPortLimits([]byte(raw), false)
	if err != nil || bytes.Contains(result, []byte("443")) || !bytes.Contains(result, []byte("hijack-dns")) {
		t.Fatalf("single-port gate was not removed: %s, %v", result, err)
	}
}

func TestProfileCapabilitiesMatchOverrides(t *testing.T) {
	const gate = `{"outbounds":[{"type":"direct","tag":"D"}],"route":{"rules":[{"type":"logi\u0063al","outbound":"D","mode":"and","rules":[{"network":"tcp"},{"port":[80],"invert":true}]}]}}`
	for _, raw := range []string{gate, strings.Replace(gate, "direct", "bridge", 1), "null", "{", "{}", `{"log":{"disabled":true}}`, `{"inbounds":[{"type":"mixed"},{"type":"tun","address":["fdfe:dcba:9876::1/126"]}]}`, `{"inbounds":[{"type":"http"},{"type":"mixed"}]}`} {
		p := Profile{Raw: []byte(raw)}
		p.ReadCapabilities()
		c := p.Capabilities
		_, ports := WithoutPortLimits(p.Raw, true)
		_, logs := ApplyLogLevel(p.Raw, "info")
		lp, ll := LinuxOverrides(p.Raw)
		_, linux := WithoutPortLimits(p.Raw, false)
		var modes []string
		for _, mode := range []string{"proxy", "tun", "mixed"} {
			if _, err := DesktopInbounds(p.Raw, mode, false); err == nil {
				modes = append(modes, mode)
			}
		}
		if !reflect.DeepEqual(c.Modes, modes) {
			t.Fatalf("mode mismatch: %s", raw)
		}
		if c.Ports != (ports == nil) || c.Logs != (logs == nil) || lp != (linux == nil) || ll != c.Logs {
			t.Fatalf("override mismatch: %s", raw)
		}
	}
}
