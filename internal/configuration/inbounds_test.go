package configuration

import (
	"bytes"
	"testing"
)

func TestDesktopIPv6Only(t *testing.T) {
	data := []byte(`{"inbounds":[{"type":"tun","address":["fdfe:dcba:9876::1/126"]}]}`)
	p := Profile{Raw: data}
	p.ReadCapabilities()
	candidate, err := DesktopInbounds(data, "tun", true)
	if err != nil || p.Capabilities.IPv6 || !bytes.Contains(candidate, []byte(desktopIPv6)) {
		t.Fatal(string(candidate), err)
	}
}

func TestDesktopIPv6OverrideOnlyChangesPreset(t *testing.T) {
	data := []byte(`{"inbounds":[{"type":"tun","address":["172.19.0.1/30","fdfe:dcba:9876::1/126","fd00::1/64"]}]}`)
	p := Profile{Raw: data}
	p.ReadCapabilities()
	if !p.Capabilities.IPv6 {
		t.Fatal("the preset is not offered for IPv6 override")
	}
	for _, disabled := range []bool{false, true} {
		candidate, err := DesktopInbounds(data, "tun", disabled)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(candidate, []byte(desktopIPv6)) == disabled || !bytes.Contains(candidate, []byte("fd00::1/64")) || !bytes.Contains(candidate, []byte("172.19.0.1/30")) {
			t.Fatalf("unexpected TUN addresses with IPv6 override disabled=%t: %s", disabled, candidate)
		}
	}
	if !bytes.Contains(data, []byte(desktopIPv6)) {
		t.Fatal("the original profile changed")
	}
}
