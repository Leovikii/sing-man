package server

import (
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/Leovikii/sing-man/server/internal/store"
)

func TestManagementSetupAndPasswordChange(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	bind := listener.Addr().String()
	dir := t.TempDir()
	if err := Setup(dir, bind, "example-password", nil, os.Getgid()); err == nil {
		t.Fatal("setup accepted an already occupied port")
	}
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	if err := Setup(dir, bind, "example-password", nil, os.Getgid()); err != nil {
		t.Fatal(err)
	}
	if err := Setup(dir, bind, "example-password", nil, os.Getgid()); err == nil {
		t.Fatal("setup overwrote existing credentials")
	}
	site := Site{Bind: bind, Names: []string{"127.0.0.1", "panel.example"}}
	if err := site.ResetPassword("example-password"); err != nil {
		t.Fatal(err)
	}
	expiry := time.Now().Add(time.Hour)
	before := site.token(expiry)
	if err := site.ResetPassword("another-example-password"); err != nil {
		t.Fatal(err)
	}
	if site.Bind != bind || len(site.Names) != 2 || site.token(expiry) == before {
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
		t.Fatal("changing the listener changed the accepted HTTPS identities")
	}
	if err := site.CheckCertificate(filepath.Join(dir, "https.crt"), filepath.Join(dir, "https.key")); err == nil {
		t.Fatal("certificate check accepted an uncovered management name")
	}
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
	if err := Setup(dir, bind, "example-password", []string{"panel.example", "::"}, os.Getgid()); err != nil {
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
		t.Fatalf("unexpected HTTPS identities: %v", site.Names)
	}
}
