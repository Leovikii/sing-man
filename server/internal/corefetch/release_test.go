package corefetch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(t *testing.T, version, platform, arch, contents string) publication {
	t.Helper()
	name := assetName(platform, arch, version)
	digest := sha256.Sum256([]byte(contents))
	var release publication
	body := fmt.Sprintf(`{"tag_name":"v%s","prerelease":%t,"assets":[{"name":%q,"browser_download_url":%q,"size":%d,"digest":"sha256:%s"}]}`,
		version, strings.Contains(version, "-"), name, downloads+"v"+version+"/"+name, len(contents), hex.EncodeToString(digest[:]))
	if err := json.Unmarshal([]byte(body), &release); err != nil {
		t.Fatal(err)
	}
	return release
}

func TestSelectLatestCompatibleAsset(t *testing.T) {
	for _, target := range []Options{{Platform: "windows", Arch: "amd64"}, {Platform: "debian", Arch: "amd64"}, {Platform: "openwrt", Arch: "x86_64"}} {
		releases := []publication{
			fixture(t, "1.15.0-alpha.2", target.Platform, target.Arch, "package"),
			fixture(t, "1.14.7", target.Platform, target.Arch, "package"),
			fixture(t, "1.15.0-alpha.10", target.Platform, target.Arch, "package"),
			fixture(t, "1.16.0", target.Platform, "wrong", "wrong architecture"),
		}
		for _, test := range []struct {
			preview bool
			want    string
		}{{false, "1.14.7"}, {true, "1.15.0-alpha.10"}} {
			target.Preview = test.preview
			asset, err := selectAsset(target, releases)
			if err != nil || asset.Version != test.want {
				t.Fatalf("%s preview %t: got %+v, %v", target.Platform, test.preview, asset, err)
			}
		}
	}
}

func TestRejectUnverifiedMetadata(t *testing.T) {
	options := Options{Platform: "openwrt", Arch: "x86_64"}
	for _, update := range []func(*publication){
		func(r *publication) { r.Assets[0].Link = "https://other.example/file.apk" },
		func(r *publication) { r.Assets[0].Digest = "sha256:unknown" },
		func(r *publication) { r.Assets[0].Size = maxPackage + 1 },
		func(r *publication) { r.Assets = append(r.Assets, r.Assets[0]) },
		func(r *publication) { r.Draft = true },
	} {
		release := fixture(t, "1.14.7", options.Platform, options.Arch, "package")
		update(&release)
		if _, err := selectAsset(options, []publication{release}); err == nil {
			t.Fatal("unverified asset was accepted")
		}
	}
}

func TestHTTPProxyReceivesLookupAndDownloadConnections(t *testing.T) {
	requests := make(chan string, 2)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect {
			t.Errorf("proxy method: %s", r.Method)
		}
		requests <- r.Host
		http.Error(w, "fixture intentionally declines the tunnel", http.StatusBadGateway)
	}))
	defer proxy.Close()
	options := Options{Platform: "debian", Arch: "amd64", Connection: proxy.URL}
	client, err := New(options)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	ctx := context.Background()
	if _, err := client.Resolve(ctx); err == nil {
		t.Fatal("lookup ignored failed proxy handshake")
	}
	release := fixture(t, "1.14.7", options.Platform, options.Arch, "package")
	asset, err := selectAsset(options, []publication{release})
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Download(ctx, asset, filepath.Join(t.TempDir(), asset.Name), nil); err == nil {
		t.Fatal("download ignored failed proxy handshake")
	}
	for _, want := range []string{"api.github.com:443", "github.com:443"} {
		select {
		case got := <-requests:
			if got != want {
				t.Fatalf("unexpected proxy target %s, want %s", got, want)
			}
		default:
			t.Fatalf("proxy did not receive request to %s", want)
		}
	}
}

func TestRelayUsesSameConnectionAndRejectsTamperedDownload(t *testing.T) {
	for _, body := range []string{"package", "tamper!", "too small or large"} {
		t.Run(body, func(t *testing.T) {
			options := Options{Platform: "debian", Arch: "amd64"}
			release := fixture(t, "1.14.7", options.Platform, options.Arch, "package")
			relay := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/" + repository + "/latest":
					json.NewEncoder(w).Encode(release)
				case "/" + release.Assets[0].Link:
					fmt.Fprint(w, body)
				default:
					t.Errorf("unexpected request through relay: %s", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer relay.Close()
			options.Connection = relay.URL
			client, err := New(options)
			if err != nil {
				t.Fatal(err)
			}
			client.http = relay.Client()
			asset, err := client.Resolve(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), asset.Name)
			err = client.Download(context.Background(), asset, path, nil)
			if body == "package" {
				data, readErr := os.ReadFile(path)
				if err != nil || readErr != nil || string(data) != body {
					t.Fatalf("download: %v, read: %v, data: %q", err, readErr, data)
				}
			} else if _, statErr := os.Stat(path); err == nil || !os.IsNotExist(statErr) {
				t.Fatalf("tampered download left on disk: %v, %v", err, statErr)
			}
		})
	}
}
