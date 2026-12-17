package apprelease

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Leovikii/sing-man/internal/configuration"
)

type missingRelease struct{}

func (missingRelease) RoundTrip(req *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusNotFound, Body: http.NoBody}, nil
}

func TestMissingStableRelease(t *testing.T) {
	client := &http.Client{Transport: missingRelease{}}
	for _, test := range []struct{ url, want string }{
		{releaseAPI + "/latest", NoStableRelease},
		{configuration.ReleaseURL(releaseAPI+"/latest", true), NoStableRelease},
		{releaseAPI + "?per_page=20", "release download returned HTTP 404"},
		{releaseRepository + "v0.1.0/package.deb", "release download returned HTTP 404"},
	} {
		err := releaseRead(t.Context(), client, test.url, 1024, nil)
		if err == nil || err.Error() != test.want {
			t.Errorf("%s: %v", test.url, err)
		}
	}
}

func TestReleaseChannels(t *testing.T) {
	releases := []releaseCandidate{
		{Tag: "v0.2.0-beta.9", Prerelease: true},
		{Tag: "v0.3.0", Draft: true},
		{Tag: "v0.2.0-beta.10", Prerelease: true},
		{Tag: "v0.1.0"},
		{Tag: "v0.4.0-alpha.1"},
	}
	if got := selectRelease(releases, false).Tag; got != "v0.1.0" {
		t.Errorf("stable release = %q", got)
	}
	if got := selectRelease(releases[:4], true).Tag; got != "v0.2.0-beta.10" {
		t.Errorf("preview release = %q", got)
	}
}

func TestReleaseOrdering(t *testing.T) {
	for _, pair := range [][2]string{
		{"0.1.0-test.2", "0.1.0-test.10"},
		{"1.14.9", "1.14.10"},
		{"1.15.0-beta.2", "1.15.0"},
	} {
		if Compare(pair[0], pair[1]) >= 0 || Compare(pair[1], pair[0]) <= 0 {
			t.Errorf("unexpected order for %v", pair)
		}
	}
	for _, value := range []string{"../0.1.0", "1.2.3-../../", "1.2.3-beta/evil"} {
		if ValidVersion(value) {
			t.Errorf("accepted %s", value)
		}
	}
}

func TestFetchAndDownloadWindowsInstaller(t *testing.T) {
	pub, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	const version = "0.1.0-alpha.8"
	const asset = "sing-man-windows-x64-0.1.0-alpha.8-setup.exe"
	const base = "sing-man-windows-x64-setup.exe"
	packageData := []byte("NSIS fixture")
	manifest := []byte(fmt.Sprintf("%s x64 %s %x %d\n", version, asset, sha256.Sum256(packageData), len(packageData)))
	var privateHits atomic.Int32
	otherPrivate := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		privateHits.Add(1)
	}))
	defer otherPrivate.Close()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/" + base + ".manifest":
			w.Write(manifest)
		case "/" + base + ".manifest.ed25519":
			w.Write(ed25519.Sign(private, manifest))
		case "/" + asset:
			w.Write(packageData)
		case "/bad/" + asset:
			w.Write([]byte(strings.Repeat("x", len(packageData))))
		case "/redirect/" + asset:
			http.Redirect(w, r, otherPrivate.URL, http.StatusTemporaryRedirect)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	root := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	target := Target{Arch: "x64", BaseAsset: base, Extension: "-setup.exe", PublicKey: publicPEM(t, pub), ExtraCA: root, Source: &server.URL, Accelerate: true}
	dir := t.TempDir()
	if _, err := Fetch(t.Context(), target, "0.1.0-alpha.7", version, dir); err == nil || !strings.Contains(err.Error(), "prerelease") {
		t.Fatalf("stable channel accepted a signed prerelease: %v", err)
	}
	target.Preview = true
	if _, err := Fetch(t.Context(), target, "0.1.0", version, dir); !errors.Is(err, ErrOlderRelease) {
		t.Fatalf("signed downgrade was not rejected: %v", err)
	}
	installer, err := Fetch(context.Background(), target, "0.1.0-alpha.7", version, dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := installer.Download(context.Background(), filepath.Join(dir, asset), nil); err != nil {
		t.Fatal(err)
	}
	installer.Base = server.URL + "/bad/"
	if err := installer.Download(context.Background(), filepath.Join(dir, "bad.exe"), nil); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("tampered installer was accepted: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "bad.exe")); !os.IsNotExist(err) {
		t.Fatalf("unverified download remains on disk: %v", err)
	}
	installer.Base = server.URL + "/redirect/"
	if err := installer.Download(t.Context(), filepath.Join(dir, "redirect.exe"), nil); err == nil || privateHits.Load() != 0 {
		t.Fatalf("private source redirect escaped the configured origin: %v", err)
	}
	target.Source = nil
	installer.client, err = releaseClient(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	installer.Base = server.URL + "/"
	if err := installer.Download(t.Context(), filepath.Join(dir, "blocked.exe"), nil); err == nil {
		t.Fatal("unconfigured private address was accepted")
	}
}
