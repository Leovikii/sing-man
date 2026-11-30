package server

import (
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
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
	if err := site.SetListener("[::]:8443", nil); err == nil {
		t.Fatal("listener accepted a wildcard management address")
	}
	if err := site.CheckCertificate(filepath.Join(dir, "https.crt"), filepath.Join(dir, "https.key")); err == nil {
		t.Fatal("certificate check accepted an uncovered management name")
	}
}
