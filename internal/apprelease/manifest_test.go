package apprelease

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"
)

func TestSignedManifestBindsTargetAndContents(t *testing.T) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	record := func(payload []byte) []byte {
		return []byte("untrusted comment: fixture\n" + base64.StdEncoding.EncodeToString(append([]byte("Edfixture!"), payload...)))
	}
	data := []byte(fmt.Sprintf("0.1.0-alpha.8 x64 sing-man-windows-x64-0.1.0-alpha.8-setup.exe %s 42\n", strings.Repeat("a", 64)))
	key, sig := record(public), record(ed25519.Sign(private, data))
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
