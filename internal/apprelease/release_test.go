package apprelease

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Leovikii/sing-man/internal/release"
)

type missingRelease struct{}

func (missingRelease) RoundTrip(req *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusNotFound, Body: http.NoBody}, nil
}

func TestMissingStableRelease(t *testing.T) {
	client := &http.Client{Transport: missingRelease{}}
	for _, test := range []struct{ url, want string }{
		{releaseAPI + "/latest", NoStableRelease},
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
		{"0.1.0-rc.2", "0.1.0-rc.10"},
		{"0.1.0-rc.4", "0.1.0"},
		{"1.14.9", "1.14.10"},
		{"1.15.0-beta.2", "1.15.0"},
	} {
		if !ValidVersion(pair[0]) || !ValidVersion(pair[1]) || Compare(pair[0], pair[1]) >= 0 || Compare(pair[1], pair[0]) <= 0 {
			t.Errorf("unexpected order for %v", pair)
		}
	}
	for _, value := range []string{"../0.1.0", "1.2.3-../../", "1.2.3-beta/evil", "01.2.3", "1.2.3-test.1", "1.2.3-rc.01", "1.2.3+build", "1.2.65536", "0.1.0-rc.65536", "1.2.3\n"} {
		if ValidVersion(value) {
			t.Errorf("accepted %s", value)
		}
	}
}

type releaseTransport func(*http.Request) (*http.Response, error)

func (f releaseTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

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
	for _, tc := range []struct {
		name, expected, prefix string
	}{
		{"public preview", "", "https://gh-proxy.org/"},
		{"known version accelerated", version, "https://gh-proxy.org/"},
		{"known version direct", version, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			public := target
			public.Source, public.ExtraCA, public.Preview = nil, nil, true
			public.Accelerate = tc.prefix != ""
			metadata := tc.prefix + releaseMetadata + "v" + version + "/" + base + ".manifest"
			requests := []struct {
				url  string
				body []byte
			}{
				{releaseAPI + "?per_page=20", []byte(`[{"tag_name":"v` + version + `","prerelease":true}]`)},
				{metadata, manifest},
				{metadata + ".ed25519", ed25519.Sign(private, manifest)},
				{tc.prefix + releaseRepository + "v" + version + "/" + asset, packageData},
			}
			if tc.expected != "" {
				requests = requests[1:] // Known versions must start with the manifest.
			}
			client := &http.Client{Transport: releaseTransport(func(req *http.Request) (*http.Response, error) {
				if len(requests) == 0 || req.URL.String() != requests[0].url {
					t.Fatal(req.URL)
				}
				body := requests[0].body
				requests = requests[1:]
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(body)), ContentLength: int64(len(body))}, nil
			})}
			installer, err := fetch(t.Context(), client, public, "", tc.expected, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if err := installer.Download(t.Context(), filepath.Join(t.TempDir(), asset), nil); err != nil || len(requests) != 0 {
				t.Fatal(err, len(requests))
			}
		})
	}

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
	installer.client, err = release.Client(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	installer.Base = server.URL + "/"
	if err := installer.Download(t.Context(), filepath.Join(dir, "blocked.exe"), nil); err == nil {
		t.Fatal("unconfigured private address was accepted")
	}
}

func TestExpectedReleaseStages(t *testing.T) {
	for _, stage := range []string{"check release", "download manifest", "download signature"} {
		t.Run(stage, func(t *testing.T) {
			expected := "0.1.1"
			if stage == "check release" {
				expected = ""
			}
			count := 0
			client := &http.Client{Transport: releaseTransport(func(req *http.Request) (*http.Response, error) {
				count++
				if expected != "" && req.URL.Host != "gh-proxy.org" {
					t.Fatal("unexpected request", req.URL.Host)
				}
				status := 503
				if stage == "download signature" && count == 1 {
					status = 200
				}
				return &http.Response{StatusCode: status, Body: http.NoBody}, nil
			})}
			_, err := fetch(t.Context(), client, Target{Accelerate: true, BaseAsset: "example"}, "", expected, t.TempDir())
			if err == nil || !strings.Contains(err.Error(), stage) || !strings.Contains(err.Error(), "HTTP 503") {
				t.Fatal(err)
			}
		})
	}
}
