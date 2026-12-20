package configuration

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/netip"
	"strings"
	"testing"
)

const testLinks = "trojan://password@example.org:443?sni=test.example#proxy\nss://YWVzLTEyOC1nY206cGFzcw@example.org:8080#proxy\n"

func TestComposeNodes(t *testing.T) {
	for _, tc := range []struct {
		raw            string
		count, skipped int
	}{
		{testLinks, 2, 0},
		{base64.URLEncoding.EncodeToString([]byte(testLinks)), 2, 0},
		{"proxies:\n  - {name: proxy, type: trojan, server: example.org, port: 443, password: secret}\n  - {type: direct}", 1, 1},
		{`{"outbounds":[{"type":"direct"},{"type":"selector"},{"type":"bridge"},
  {"type":"http","tag":"proxy","server":"example.org","server_port":80,"domain_resolver":{"server":"local"},"bind_interface":"private"},
  {"type":"trojan","tag":"proxy","server":"example.org","server_port":443,"password":"pass","tls":{"enabled":true,"unknown":"private"}},
  {"type":"http","server":"example.org","server_port":80,"detour":"chain"},
  {"type":"http","server":"example.org","server_port":80,"tls":{"certificate_path":"/tmp/secret"}}]}`, 2, 5},
	} {
		for _, desktop := range []bool{false, true} {
			raw, count, skipped, err := composeNodes([]byte(tc.raw), desktop)
			if err != nil || count != tc.count || skipped != tc.skipped {
				t.Fatalf("result: %d/%d, %v", count, skipped, err)
			}
			var doc struct {
				Outbounds []struct {
					Tag       string
					Outbounds []string
				}
			}
			if err := json.Unmarshal(raw, &doc); err != nil {
				t.Fatal(err)
			}
			names := doc.Outbounds[1].Outbounds
			if len(names) != count || names[0] != "proxy (2)" || count == 2 && names[1] != "proxy (3)" {
				t.Fatalf("names %v", names)
			}
			for _, bad := range []string{`"domain_resolver"`, `"unknown"`, `"bind_interface"`, `"GLOBAL"`, `"JP"`, `"VLAN"`, `"MR"`, `"BR"`, `"DR"`} {
				if bytes.Contains(raw, []byte(bad)) {
					t.Errorf("unexpected %s", bad)
				}
			}
			expanded, err := WithoutPortLimits(raw, desktop)
			if err != nil || bytes.Contains(expanded, []byte("8443")) || bytes.Contains(expanded, []byte(`"preferred_by": "bridge"`)) != desktop || bytes.Contains(expanded, []byte(`"action": "bypass"`)) == desktop {
				t.Fatalf("port override desktop=%t: %v", desktop, err)
			}
		}
	}
}
func TestNodeTemplateLayout(t *testing.T) {
	for desktop, template := range map[bool][]byte{true: windowsTemplate, false: linuxTemplate} {
		for _, key := range []string{`"mtu":`, `"format": "binary"`, `"default_http_client":`, `"auto_redirect": false`} {
			if bytes.Contains(template, []byte(key)) {
				t.Errorf("unexpected template override %s (desktop=%v)", key, desktop)
			}
		}
		raw, _, _, err := composeNodes([]byte(testLinks), desktop)
		if err != nil {
			t.Fatal(err)
		}
		var doc struct{ Outbounds []json.RawMessage }
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}
		nodes := doc.Outbounds[len(doc.Outbounds)-2:]
		original := bytes.Replace(raw, []byte("[\n        \"proxy (2)\",\n        \"proxy (3)\"\n      ]"), []byte("[]"), 1)
		for _, node := range nodes {
			original = bytes.Replace(original, append([]byte(",\n    "), node...), nil, 1)
		}
		if !bytes.Equal(original, template) {
			t.Errorf("template formatting changed (desktop=%v)", desktop)
		}
		for _, name := range []string{"", "unknown"} {
			p := Profile{Source: "nodes", Template: name, Raw: raw, SubscriptionInfo: SubscriptionInfo{NodeCount: 2}}
			if p.PreparePlatform(desktop) == nil || p.Template != name || !bytes.Equal(p.Raw, raw) {
				t.Fatal("accepted invalid template", name)
			}
		}
	}
}

func TestNoUsableNodes(t *testing.T) {
	for _, raw := range []string{"", "not a link", strings.Repeat("A", MaxSize+1), `{"outbounds":[{"type":"direct"}]}`, "http://example.org:99999", "ss://broken", "vless://bad@example.org:443", "proxies: [*bad]"} {
		if _, _, _, err := composeNodes([]byte(raw), true); err == nil {
			t.Error("invalid subscription accepted")
		}
	}
}

func TestNodeNumbers(t *testing.T) {
	link := "vmess://" + base64.StdEncoding.EncodeToString([]byte(`{"add":"example.org","port":"443","id":"11111111-1111-4111-8111-111111111111","aid":"","net":"tcp","scy":"auto"}`))
	if rebuildNode(proxyFields(parseLink(link))) == nil {
		t.Fatal("empty aid")
	}
	for _, value := range []any{1e6, 1 << 20, uint64(1 << 30)} {
		if !validNodeValue("up_mbps", value) {
			t.Fatal(value)
		}
	}
	for _, value := range []any{1.5, -1, 1e10, "42", true} {
		if validNodeValue("up_mbps", value) {
			t.Fatal(value)
		}
	}
}
func TestDualStackOrder(t *testing.T) {
	a := netip.MustParseAddr
	ips := interleaveAddresses([]netip.Addr{a("::1"), a("::2"), a("::3"), a("1.1.1.1")})
	if ips[1] != a("1.1.1.1") || ips[2] != a("::2") {
		t.Fatal(ips)
	}
}
