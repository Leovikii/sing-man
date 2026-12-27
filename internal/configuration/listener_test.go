package configuration

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"testing"
)

func TestListenerDiagnostics(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	addr := l.Addr().String()
	data := []byte(fmt.Sprintf(`{"experimental":{"clash_api":{"external_controller":"%s"}}}`, addr))
	unknown := func(netip.AddrPort, int) (int, string) { return 0, "" }
	err = CheckListeners(data, 0, unknown, nil)
	if err == nil || !strings.Contains(err.Error(), "port is in use") {
		t.Fatal(err)
	}
	l.Close()
	failure := errors.New("listen tcp " + addr + ": bind: address already in use https://test.example/?sig=private")
	err = CheckListeners(data, 0, unknown, failure)
	if err == nil || strings.Contains(err.Error(), "private") || !strings.Contains(err.Error(), addr) || !strings.Contains(err.Error(), "port is in use") {
		t.Fatal(err)
	}
	if got := ErrorNotice(err)["message"].(map[string]string)["code"]; got != "listen" {
		t.Fatal(got)
	}
	if err := CheckListeners(data, 0, unknown, nil); err != nil {
		t.Fatal(err)
	}
}
