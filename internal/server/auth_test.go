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

func TestPasswordCharacterMinimumAndRequestLimit(t *testing.T) {
	var site Site
	if err := site.ResetPassword("三个字"); err == nil {
		t.Fatal("accepted a three-character password")
	}
	password := " 密码 "
	if err := site.ResetPassword(password); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(site.PasswordHash, passwordHash(password, site.Salt)) {
		t.Fatal("password hash did not preserve input")
	}
	if err := site.ResetPassword(strings.Repeat("界", 300)); err != nil {
		t.Fatal(err)
	}
	if err := site.ResetPassword(strings.Repeat("界", MaxRequestBody)); err == nil {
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
		t.Fatal("changing the listener changed the accepted HTTP hosts")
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
		t.Fatalf("unexpected HTTP hosts: %v", site.Names)
	}
}
