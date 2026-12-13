package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"

	"github.com/Leovikii/sing-man/internal/apprelease"
)

func TestSign(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	publicDER, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	privateDER, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	public := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: publicDER})
	secret := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privateDER})
	path := filepath.Join(t.TempDir(), "test.manifest")
	data := []byte("signed bytes\n")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	paths := []string{path}
	if err := sign(apprelease.PublicKey, secret, paths); err == nil {
		t.Fatal("accepted a mismatched private key")
	}
	if err := sign(public, nil, paths); err == nil {
		t.Fatal("accepted an empty private key")
	}
	if _, err := os.Stat(path + ".ed25519"); !os.IsNotExist(err) {
		t.Fatal("unexpected signature after failure")
	}
	if err := sign(public, secret, paths); err != nil {
		t.Fatal(err)
	}
	sig, err := os.ReadFile(path + ".ed25519")
	if err != nil || !ed25519.Verify(pub, data, sig) {
		t.Fatalf("invalid detached signature: %v", err)
	}
}
