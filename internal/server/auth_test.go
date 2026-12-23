package server

import (
	"bytes"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Leovikii/sing-man/internal/store"
)

var testCredentials = Credentials{Username: "admin", Password: "example-password"}

func TestPanelBind(t *testing.T) {
	for _, tt := range []struct {
		name string
		site Site
		want string
	}{
		{"default", Site{Bind: DefaultBind}, "[::]:9092"},
		{"IPv4", Site{Bind: "127.0.0.1:8080"}, "127.0.0.1:8081"},
		{"explicit", Site{Bind: DefaultBind, PanelPort: 9192}, "[::]:9192"},
		{"highest port", Site{Bind: "[::1]:65535"}, "[::1]:65534"},
		{"same port", Site{Bind: DefaultBind, PanelPort: 9091}, ""},
		{"invalid port", Site{Bind: DefaultBind, PanelPort: 65536}, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.site.PanelBind()
			if got != tt.want || (err != nil) != (tt.want == "") {
				t.Fatalf("PanelBind() = %q, %v, want %q", got, err, tt.want)
			}
		})
	}
}

func TestPasswordCharacterMinimumAndRequestLimit(t *testing.T) {
	var site Site
	if err := site.SetCredentials(Credentials{Username: "admin", Password: "三个字"}); err == nil {
		t.Fatal("accepted a three-character password")
	}
	password := " 密码 "
	if err := site.SetCredentials(Credentials{Username: "admin", Password: password}); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(site.PasswordHash, passwordHash(password, site.Salt)) {
		t.Fatal("password hash did not preserve input")
	}
	if err := site.SetCredentials(Credentials{Username: "admin", Password: strings.Repeat("界", 300)}); err != nil {
		t.Fatal(err)
	}
	if err := site.SetCredentials(Credentials{Username: "admin", Password: strings.Repeat("界", MaxRequestBody)}); err == nil {
		t.Fatal("accepted a password too large to submit")
	}
}

func TestManagementSetupAndPasswordChange(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	bind := listener.Addr().String()
	dir := t.TempDir()
	if err := Setup(dir, bind, &testCredentials, nil, os.Getgid()); err == nil {
		t.Fatal("setup accepted an already occupied port")
	}
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	if err := Setup(dir, bind, nil, nil, os.Getgid()); err != nil {
		t.Fatal(err)
	}
	if err := Setup(dir, bind, &testCredentials, nil, os.Getgid()); err == nil {
		t.Fatal("setup overwrote existing credentials")
	}
	site := Site{Bind: bind, Names: []string{"127.0.0.1", "panel.example"}}
	if err := site.SetCredentials(testCredentials); err != nil {
		t.Fatal(err)
	}
	expiry := time.Now().Add(time.Hour)
	const id = "0123456789012345678901"
	before := site.signSession(expiry, id)
	if err := site.SetCredentials(Credentials{Username: "admin", Password: "another-example-password"}); err != nil {
		t.Fatal(err)
	}
	if site.Bind != bind || len(site.Names) != 2 || site.signSession(expiry, id) == before {
		t.Fatal("password reset changed listener settings or retained existing session")
	}
	_, port, err := net.SplitHostPort(bind)
	if err != nil {
		t.Fatal(err)
	}
	if err := site.SetListener(net.JoinHostPort("::", port), nil); err != nil {
		t.Fatal(err)
	}
	if !site.acceptsHost("panel.example") || site.acceptsHost("[::]:"+port) {
		t.Fatal("changing the listener changed the accepted HTTP hosts")
	}
}

func TestManagementInterfaceOrder(t *testing.T) {
	rank := func(name string) int { return managementPriority(net.Interface{Name: name, Flags: net.FlagUp}) }
	if managementPriority(net.Interface{Flags: net.FlagLoopback | net.FlagUp}) >= 0 || managementPriority(net.Interface{}) >= 0 ||
		rank("br-lan") >= rank("eth0") || rank("eth0") >= rank("docker0") {
		t.Fatal("management interface order")
	}
	if names := managementNames("0.0.0.0", []string{"::1"}, false); len(names) != 1 || names[0] != "127.0.0.1" {
		t.Fatal(names)
	}
	names := managementNames("::", []string{"panel.example", "192.0.2.2"}, true)
	if len(names) != 2 || names[0] != "panel.example" {
		t.Fatal(names)
	}
	t.Log("Auto-discovered management names", managementNames("::", nil, true))
}

func TestWildcardSiteIdentity(t *testing.T) {
	listener, err := net.Listen("tcp6", "[::]:0")
	if err != nil {
		t.Skipf("IPv6 unavailable: %v", err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	bind := net.JoinHostPort("::", strconv.Itoa(port))
	if err := Setup(dir, bind, &testCredentials, []string{"panel.example", "::"}, os.Getgid()); err != nil {
		t.Fatal(err)
	}
	site, err := store.Read[Site](filepath.Join(dir, "host.json"))
	if err != nil {
		t.Fatal(err)
	}
	authority, dial, err := site.Access()
	if err != nil || authority != net.JoinHostPort("panel.example", strconv.Itoa(port)) || dial != net.JoinHostPort("::1", strconv.Itoa(port)) {
		t.Fatalf("wildcard access = %q via %q, %v", authority, dial, err)
	}
	if len(site.Names) != 1 || !site.acceptsHost(authority) || site.acceptsHost(bind) {
		t.Fatalf("unexpected HTTP hosts: %v", site.Names)
	}
}
