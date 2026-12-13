package apprelease

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"strings"
	"testing"
)

func publicPEM(t *testing.T, key ed25519.PublicKey) []byte {
	t.Helper()
	der, err := x509.MarshalPKIXPublicKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})
}

func TestEmbeddedPublicKey(t *testing.T) {
	if _, err := ParsePublicKey(PublicKey); err != nil {
		t.Fatal(err)
	}
}

func TestSignedManifestBindsTargetAndContents(t *testing.T) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	data := []byte(fmt.Sprintf("0.1.0-alpha.8 x64 sing-man-windows-x64-0.1.0-alpha.8-setup.exe %s 42\n", strings.Repeat("a", 64)))
	key, sig := publicPEM(t, public), ed25519.Sign(private, data)
	other, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []struct{ pub, sig []byte }{
		{publicPEM(t, other), sig}, {key, sig[:63]}, {key, append(sig, 0)},
		{[]byte("untrusted comment: test"), sig}, {key, append([]byte("Ed12345678"), sig...)},
	} {
		if _, err := VerifyManifest(data, invalid.pub, invalid.sig, "x64", "sing-man-windows-x64", "-setup.exe"); err == nil {
			t.Fatal("accepted wrong key or invalid signature")
		}
	}
	got, err := VerifyManifest(data, key, sig, "x64", "sing-man-windows-x64", "-setup.exe")
	if err != nil || got.Size != 42 || got.Version != "0.1.0-alpha.8" {
		t.Fatalf("manifest = %+v, %v", got, err)
	}
	if _, err := VerifyManifest(append(data, ' '), key, sig, "x64", "sing-man-windows-x64", "-setup.exe"); err == nil {
		t.Fatal("accepted changed contents")
	}
	if _, err := VerifyManifest(data, key, sig, "amd64", "sing-man-debian-amd64.deb", ".deb"); err == nil {
		t.Fatal("accepted a package for another target")
	}
}
