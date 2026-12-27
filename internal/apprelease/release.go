package apprelease

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/Leovikii/sing-man/internal/configuration"
	"github.com/Leovikii/sing-man/internal/release"
)

const releaseRepository = "https://github.com/Leovikii/sing-man/releases/download/"
const releaseAPI = "https://api.github.com/repos/Leovikii/sing-man/releases"
const NoStableRelease = "No stable release available"
const releaseMetadata = "https://raw.githubusercontent.com/Leovikii/sing-man/release-metadata/releases/"

var archRE = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

type Target struct {
	Arch, BaseAsset, Extension string
	PublicKey, ExtraCA         []byte
	Source                     *string
	Accelerate                 bool
	Preview                    bool
}

type Release struct {
	Manifest
	Base   string
	Notes  string
	client *http.Client
}

func Compare(left, right string) int { return release.Compare(left, right) }

func releaseRead(ctx context.Context, client *http.Client, address string, limit int64, output io.Writer) error {
	response, err := release.Open(ctx, client, address)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound && address == releaseAPI+"/latest" {
		return errors.New(NoStableRelease)
	}
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("release download returned HTTP %d", response.StatusCode)
	}
	if response.ContentLength > limit {
		return errors.New("release asset exceeds its size limit")
	}
	n, err := io.Copy(output, io.LimitReader(response.Body, limit+1))
	if err != nil {
		return err
	}
	if n > limit {
		return errors.New("release asset exceeds its size limit")
	}
	return nil
}

func releaseDownload(ctx context.Context, client *http.Client, address, path string, limit int64) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	if err := releaseRead(ctx, client, address, limit, file); err != nil {
		return err
	}
	return file.Sync()
}

func validUpdateSource(value string) bool {
	address, err := url.Parse(value)
	return err == nil && address.Scheme == "https" && address.Hostname() != "" &&
		address.User == nil && address.RawQuery == "" && !address.ForceQuery && address.Fragment == ""
}

type releaseCandidate struct {
	Tag        string `json:"tag_name"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
	Body       string `json:"body"`
}

func selectRelease(releases []releaseCandidate, preview bool) releaseCandidate {
	var best releaseCandidate
	for _, item := range releases {
		version, ok := strings.CutPrefix(item.Tag, "v")
		if !ok || !ValidVersion(version) || item.Draft || (!preview && (item.Prerelease || strings.Contains(version, "-"))) {
			continue
		}
		if best.Tag == "" || Compare(version, strings.TrimPrefix(best.Tag, "v")) > 0 {
			best = item
		}
	}
	return best
}

func releaseBase(ctx context.Context, client *http.Client, expected string, source *string, preview bool) (string, string, error) {
	if source != nil {
		if !validUpdateSource(*source) {
			return "", "", errors.New("invalid release source")
		}
		return strings.TrimRight(*source, "/") + "/", "", nil
	}
	if expected != "" {
		return releaseRepository + "v" + expected + "/", "", nil
	}
	endpoint := releaseAPI + "/latest"
	if preview {
		endpoint = releaseAPI + "?per_page=20"
	}
	var data strings.Builder
	lookup, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	if err := releaseRead(lookup, client, endpoint, 2<<20, &data); err != nil {
		return "", "", err
	}
	var releases []releaseCandidate
	var err error
	if preview {
		err = json.Unmarshal([]byte(data.String()), &releases)
	} else {
		releases = make([]releaseCandidate, 1)
		err = json.Unmarshal([]byte(data.String()), &releases[0])
	}
	if err != nil {
		return "", "", err
	}
	best := selectRelease(releases, preview)
	if best.Tag == "" {
		return "", "", errors.New("no Sing Man release is available")
	}
	return releaseRepository + best.Tag + "/", strings.TrimSpace(best.Body), nil
}

var ErrOlderRelease = errors.New("signed release is older than the installed version")

func Fetch(ctx context.Context, target Target, current, expected, directory string) (Release, error) {
	ctx, cancel := context.WithTimeout(ctx, 70*time.Second)
	defer cancel()
	if !archRE.MatchString(target.Arch) || target.BaseAsset == "" || target.Extension == "" {
		return Release{}, errors.New("unknown package target")
	}
	if expected != "" && !ValidVersion(expected) {
		return Release{}, errors.New("invalid release version")
	}
	var source *url.URL
	if target.Source != nil && validUpdateSource(*target.Source) {
		source, _ = url.Parse(*target.Source)
	}
	client, err := release.Client(target.ExtraCA, source)
	if err != nil {
		return Release{}, err
	}
	defer client.CloseIdleConnections()
	return fetch(ctx, client, target, current, expected, directory)
}

func fetch(ctx context.Context, client *http.Client, target Target, current, expected, directory string) (Release, error) {
	base, notes, err := releaseBase(ctx, client, expected, target.Source, target.Preview)
	if err != nil {
		if err.Error() == NoStableRelease {
			return Release{}, err
		}
		return Release{}, fmt.Errorf("check release: %w", err)
	}
	asset := target.BaseAsset + ".manifest"
	name := filepath.Join(directory, "release.manifest")
	metadata := base
	tag := ""
	if target.Source == nil {
		path := strings.TrimPrefix(base, releaseRepository)
		tag = strings.TrimSuffix(path, "/")
		accelerate := target.Accelerate && len(target.ExtraCA) == 0
		metadata = configuration.ReleaseURL(releaseMetadata+path, accelerate)
		base = configuration.ReleaseURL(base, accelerate)
	}
	if err := releaseDownload(ctx, client, metadata+asset, name, 4096); err != nil {
		return Release{}, fmt.Errorf("download manifest: %w", err)
	}
	if err := releaseDownload(ctx, client, metadata+asset+".ed25519", name+".ed25519", 4096); err != nil {
		return Release{}, fmt.Errorf("download signature: %w", err)
	}
	data, dataErr := os.ReadFile(name)
	signature, sigErr := os.ReadFile(name + ".ed25519")
	if err := errors.Join(dataErr, sigErr); err != nil {
		return Release{}, err
	}
	manifest, err := VerifyManifest(data, target.PublicKey, signature, target.Arch, target.BaseAsset, target.Extension)
	if err != nil {
		return Release{}, fmt.Errorf("verify manifest: %w", err)
	}
	record := Release{Manifest: manifest, Base: base, Notes: notes, client: client}
	if (expected != "" && record.Version != expected) || (tag != "" && tag != "v"+record.Version) {
		return Release{}, errors.New("unexpected signed release version")
	}
	if !target.Preview && strings.Contains(record.Version, "-") {
		return Release{}, errors.New("signed release is a prerelease")
	}
	if ValidVersion(current) && Compare(record.Version, current) < 0 {
		return Release{}, ErrOlderRelease
	}
	return record, nil
}

func (record Release) Download(ctx context.Context, name string, progress io.Writer) error {
	defer record.client.CloseIdleConnections()
	if err := release.Download(ctx, record.client, record.Base+record.Asset, name, record.Size, record.SHA256, progress, os.O_TRUNC); err != nil {
		return fmt.Errorf("download package: %w", err)
	}
	return nil
}
