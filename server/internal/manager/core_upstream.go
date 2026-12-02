package manager

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Leovikii/sing-man/server/internal/platform/openwrt"
)

const coreReleaseAPI = "https://api.github.com/repos/SagerNet/sing-box/releases/"
const coreReleaseURL = "https://github.com/SagerNet/sing-box/releases/download/"

func fetchUpstreamCore(ctx context.Context, version string) (release, error) {
	endpoint := coreReleaseAPI + "latest"
	if version != "" {
		if !validVersion(version) || strings.Contains(version, "-") {
			return release{}, errors.New("invalid upstream core version")
		}
		endpoint = coreReleaseAPI + "tags/v" + version
	}
	arch, err := openwrt.Arch(ctx)
	if err != nil || !archRE.MatchString(arch) {
		return release{}, errors.New("invalid OpenWrt package architecture")
	}
	client, err := releaseClient()
	if err != nil {
		return release{}, err
	}
	var body strings.Builder
	lookup, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	if err := releaseRead(lookup, client, endpoint, 2<<20, &body); err != nil {
		return release{}, err
	}
	return parseUpstreamCore(body.String(), version, arch)
}

func parseUpstreamCore(body, expected, arch string) (release, error) {
	var upstream struct {
		releaseCandidate
		Assets []struct {
			Name   string `json:"name"`
			URL    string `json:"browser_download_url"`
			Digest string `json:"digest"`
			Size   int64  `json:"size"`
		} `json:"assets"`
	}
	if err := json.Unmarshal([]byte(body), &upstream); err != nil {
		return release{}, err
	}
	version, ok := strings.CutPrefix(upstream.Tag, "v")
	if !ok || upstream.Draft || upstream.Prerelease || !validVersion(version) ||
		strings.Contains(version, "-") || expected != "" && version != expected {
		return release{}, errors.New("upstream core version does not match a stable release")
	}
	name := fmt.Sprintf("sing-box_%s_openwrt_%s.apk", version, arch)
	base := coreReleaseURL + upstream.Tag + "/"
	var record release
	for _, asset := range upstream.Assets {
		if asset.Name != name {
			continue
		}
		hash, hasSHA := strings.CutPrefix(asset.Digest, "sha256:")
		if _, err := hex.DecodeString(hash); err != nil || !hasSHA || len(hash) != 64 ||
			record.Asset != "" || asset.URL != base+name || asset.Size <= 0 || asset.Size > maxReleasePackage {
			return release{}, errors.New("invalid official OpenWrt core asset")
		}
		record = release{Version: version, Arch: arch, Asset: name, SHA256: strings.ToLower(hash), Size: asset.Size, Base: base}
	}
	if record.Asset == "" {
		return release{}, errors.New("official OpenWrt core asset not found")
	}
	return record, nil
}
