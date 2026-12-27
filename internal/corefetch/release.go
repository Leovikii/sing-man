// Package corefetch resolves and verifies official sing-box release packages.
package corefetch

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/Leovikii/sing-man/internal/configuration"
	"github.com/Leovikii/sing-man/internal/release"
)

const repository = "https://api.github.com/repos/SagerNet/sing-box/releases"
const downloads = "https://github.com/SagerNet/sing-box/releases/download/"
const maxPackage = 256 << 20

var versionRE = regexp.MustCompile(`^(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})(?:-(alpha|beta|rc)\.(0|[1-9][0-9]{0,8}))?$`)
var archRE = regexp.MustCompile(`^[a-z0-9][a-z0-9_]{0,31}$`)

type Options struct {
	Platform   string `json:"platform"`
	Arch       string `json:"arch"`
	Preview    bool   `json:"preview"`
	Version    string `json:"version,omitempty"`
	Accelerate bool   `json:"accelerate"`
}

type Asset struct {
	Version string `json:"version"`
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	Notes   string `json:"notes"`
	SHA256  string `json:"sha256"`
	link    string
}

type Client struct {
	options Options
	http    *http.Client
}

func New(options Options) (*Client, error) {
	if err := Validate(options); err != nil {
		return nil, err
	}
	client, err := release.Client(nil, nil)
	if err != nil {
		return nil, err
	}
	return &Client{options: options, http: client}, nil
}

func ValidVersion(version string) bool { return versionRE.MatchString(version) }

func Validate(options Options) error {
	if assetName(options.Platform, options.Arch, "1.0.0") == "" || !archRE.MatchString(options.Arch) {
		return errors.New("unsupported sing-box package target")
	}
	if options.Version != "" && !ValidVersion(options.Version) {
		return errors.New("invalid sing-box version")
	}
	return nil
}

func (client *Client) Close() { client.http.CloseIdleConnections() }

type publication struct {
	Tag        string `json:"tag_name"`
	Notes      string `json:"body"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
	Assets     []struct {
		Name   string `json:"name"`
		Link   string `json:"browser_download_url"`
		Size   int64  `json:"size"`
		Digest string `json:"digest"`
	} `json:"assets"`
}

func (client *Client) Resolve(ctx context.Context) (Asset, error) {
	options := client.options
	address := repository + "/latest"
	list := options.Version == "" && options.Preview
	if options.Version != "" {
		address = repository + "/tags/v" + options.Version
	} else if list {
		address = repository + "?per_page=10"
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	response, err := release.Open(ctx, client.http, address)
	if err != nil {
		return Asset{}, fmt.Errorf("look up sing-box release: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return Asset{}, fmt.Errorf("look up sing-box release: HTTP %d", response.StatusCode)
	}
	decoder := json.NewDecoder(io.LimitReader(response.Body, 8<<20))
	var releases []publication
	if list {
		if err := decoder.Decode(&releases); err != nil {
			return Asset{}, fmt.Errorf("invalid sing-box release list: %w", err)
		}
	} else {
		releases = make([]publication, 1)
		if err := decoder.Decode(&releases[0]); err != nil {
			return Asset{}, errors.New("invalid sing-box release")
		}
	}
	return selectAsset(options, releases)
}

func selectAsset(options Options, releases []publication) (Asset, error) {
	var best Asset
	for _, release := range releases {
		version, ok := strings.CutPrefix(release.Tag, "v")
		if !ok || release.Draft || !ValidVersion(version) ||
			release.Prerelease != strings.Contains(version, "-") ||
			options.Version != "" && version != options.Version ||
			release.Prerelease && !options.Preview ||
			best.Version != "" && Compare(version, best.Version) <= 0 {
			continue
		}
		name := assetName(options.Platform, options.Arch, version)
		var result Asset
		for _, asset := range release.Assets {
			if asset.Name != name {
				continue
			}
			digest, ok := strings.CutPrefix(asset.Digest, "sha256:")
			if _, err := hex.DecodeString(digest); !ok || err != nil || len(digest) != 64 ||
				asset.Size <= 0 || asset.Size > maxPackage || asset.Link != downloads+release.Tag+"/"+name || result.Name != "" {
				return Asset{}, errors.New("invalid official sing-box package metadata")
			}
			result = Asset{Version: version, Name: name, Size: asset.Size, Notes: release.Notes, link: asset.Link, SHA256: strings.ToLower(digest)}
		}
		if result.Name != "" {
			best = result
		}
	}
	if best.Name == "" {
		return Asset{}, errors.New("no official sing-box package for the selected target and channel")
	}
	return best, nil
}

func assetName(platform, arch, version string) string {
	switch platform {
	case "windows":
		return "sing-box-" + version + "-windows-" + arch + ".zip"
	case "debian":
		return "sing-box_" + version + "_linux_" + arch + ".deb"
	case "openwrt":
		return "sing-box_" + version + "_openwrt_" + arch + ".apk"
	}
	return ""
}

func Compare(a, b string) int {
	validA, validB := ValidVersion(a), ValidVersion(b)
	switch {
	case validA && validB:
		return release.Compare(a, b)
	case validA:
		return 1
	case validB:
		return -1
	default:
		return 0
	}
}

func (client *Client) Download(ctx context.Context, asset Asset, path string, progress io.Writer) error {
	if asset.link == "" || asset.SHA256 == "" {
		return errors.New("resolve the official sing-box package before downloading")
	}
	if err := release.Download(ctx, client.http, configuration.ReleaseURL(asset.link, client.options.Accelerate), path, asset.Size, asset.SHA256, progress, os.O_EXCL); err != nil {
		return fmt.Errorf("download sing-box package: %w", err)
	}
	return nil
}
