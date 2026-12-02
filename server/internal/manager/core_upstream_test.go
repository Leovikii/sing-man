package manager

import (
	"fmt"
	"strings"
	"testing"
)

func TestParseUpstreamOpenWrtCore(t *testing.T) {
	digest := strings.Repeat("a", 64)
	asset := fmt.Sprintf(`{"name":"sing-box_1.14.7_openwrt_x86_64.apk","browser_download_url":%q,"digest":"sha256:%s","size":123}`,
		coreReleaseURL+"v1.14.7/sing-box_1.14.7_openwrt_x86_64.apk", digest)
	body := fmt.Sprintf(`{"tag_name":"v1.14.7","assets":[%s]}`, asset)
	release, err := parseUpstreamCore(body, "1.14.7", "x86_64")
	if err != nil || release.Version != "1.14.7" || release.Size != 123 || release.SHA256 != digest {
		t.Fatalf("valid asset = %+v, %v", release, err)
	}
	for _, test := range []struct{ name, body, version, arch string }{
		{"prerelease", strings.Replace(body, `{"tag_name"`, `{"prerelease":true,"tag_name"`, 1), "", "x86_64"},
		{"unexpected version", body, "1.14.8", "x86_64"},
		{"wrong architecture", body, "", "aarch64"},
		{"foreign URL", strings.Replace(body, "github.com", "example.com", 1), "", "x86_64"},
		{"bad digest", strings.Replace(body, digest, "bogus", 1), "", "x86_64"},
		{"oversized", strings.Replace(body, "123", "999999999", 1), "", "x86_64"},
		{"duplicate", strings.Replace(body, asset, asset+","+asset, 1), "", "x86_64"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := parseUpstreamCore(test.body, test.version, test.arch); err == nil {
				t.Fatal("unexpectedly accepted an invalid asset")
			}
		})
	}
}
