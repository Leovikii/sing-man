// Package corefetch resolves and verifies official sing-box release packages.
package corefetch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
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
	Connection string `json:"connection,omitempty"`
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
	relay   string
}

func New(options Options) (*Client, error) {
	if err := Validate(options); err != nil {
		return nil, err
	}
	transport := &http.Transport{
		DialContext:           (&net.Dialer{Timeout: 8 * time.Second}).DialContext,
		TLSHandshakeTimeout:   8 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
		IdleConnTimeout:       30 * time.Second,
	}
	var relay string
	if options.Connection != "" {
		connection, _ := url.Parse(options.Connection)
		if connection.Scheme == "https" {
			relay = strings.TrimRight(connection.String(), "/")
		} else {
			transport.Proxy = http.ProxyURL(connection)
		}
	}
	return &Client{options: options, relay: relay, http: &http.Client{
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 || req.URL.Scheme != "https" || req.URL.User != nil {
				return errors.New("invalid HTTPS release redirect")
			}
			return nil
		},
	}}, nil
}

func Validate(options Options) error {
	if assetName(options.Platform, options.Arch, "1.0.0") == "" || !archRE.MatchString(options.Arch) {
		return errors.New("unsupported sing-box package target")
	}
	if options.Version != "" && !versionRE.MatchString(options.Version) {
		return errors.New("invalid sing-box version")
	}
	if options.Connection == "" {
		return nil
	}
	connection, err := url.Parse(options.Connection)
	if err != nil || connection.Hostname() == "" || connection.ForceQuery || connection.RawQuery != "" || connection.Fragment != "" {
		return errors.New("invalid download proxy or HTTPS relay URL")
	}
	switch connection.Scheme {
	case "https":
		if connection.User != nil {
			return errors.New("invalid HTTPS download relay")
		}
	case "http", "socks5", "socks5h":
		if connection.Path != "" && connection.Path != "/" {
			return errors.New("invalid download proxy")
		}
	default:
		return errors.New("unsupported download proxy or HTTPS relay scheme")
	}
	return nil
}

func (client *Client) Close() { client.http.CloseIdleConnections() }

func (client *Client) open(ctx context.Context, address string) (*http.Response, error) {
	if client.relay != "" {
		address = client.relay + "/" + address
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, errors.New("invalid release request")
	}
	request.Header.Set("User-Agent", "Sing-Man")
	response, err := client.http.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("could not reach release server through the selected connection")
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		return nil, fmt.Errorf("release server returned HTTP %d", response.StatusCode)
	}
	return response, nil
}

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
	response, err := client.open(ctx, address)
	if err != nil {
		return Asset{}, fmt.Errorf("look up sing-box release: %w", err)
	}
	defer response.Body.Close()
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
		if !ok || release.Draft || !versionRE.MatchString(version) ||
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
	key := func(version string) [5]int {
		fields := versionRE.FindStringSubmatch(version)
		if fields == nil {
			return [5]int{-1}
		}
		var result [5]int
		for i := range 3 {
			result[i], _ = strconv.Atoi(fields[i+1])
		}
		result[3] = map[string]int{"alpha": 0, "beta": 1, "rc": 2, "": 3}[fields[4]]
		result[4], _ = strconv.Atoi(fields[5])
		return result
	}
	left, right := key(a), key(b)
	for i := range left {
		if difference := left[i] - right[i]; difference != 0 {
			return difference
		}
	}
	return 0
}

func (client *Client) Download(ctx context.Context, asset Asset, path string, progress io.Writer) (result error) {
	if asset.link == "" || asset.SHA256 == "" {
		return errors.New("resolve the official sing-box package before downloading")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	response, err := client.open(ctx, asset.link)
	if err != nil {
		return fmt.Errorf("download sing-box package: %w", err)
	}
	defer response.Body.Close()
	if response.ContentLength >= 0 && response.ContentLength != asset.Size {
		return errors.New("sing-box package size does not match the release")
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		result = errors.Join(result, file.Close())
		if result != nil {
			os.Remove(path)
		}
	}()
	hash := sha256.New()
	writer := io.MultiWriter(file, hash)
	if progress != nil {
		writer = io.MultiWriter(file, hash, progress)
	}
	size, err := io.Copy(writer, io.LimitReader(response.Body, asset.Size+1))
	if err != nil {
		return fmt.Errorf("write sing-box package: %w", err)
	}
	if size != asset.Size || hex.EncodeToString(hash.Sum(nil)) != asset.SHA256 {
		return errors.New("sing-box package size or SHA-256 does not match the release")
	}
	return nil
}
