package apprelease

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Leovikii/sing-man/internal/configuration"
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

func Compare(left, right string) int {
	if left == right {
		return 0
	}
	core := func(value string) ([]string, string) {
		base, pre, _ := strings.Cut(value, "-")
		return strings.Split(base, "."), pre
	}
	a, aPre := core(left)
	b, bPre := core(right)
	if len(a) != 3 || len(b) != 3 {
		return strings.Compare(left, right)
	}
	for i := range a {
		if order := comparePart(a[i], b[i]); order != 0 {
			return order
		}
	}
	if aPre == "" && bPre != "" {
		return 1
	}
	if bPre == "" && aPre != "" {
		return -1
	}
	a = strings.Split(aPre, ".")
	b = strings.Split(bPre, ".")
	for i := 0; i < len(a) && i < len(b); i++ {
		if order := comparePart(a[i], b[i]); order != 0 {
			return order
		}
	}
	return len(a) - len(b)
}

func comparePart(left, right string) int {
	a, aErr := strconv.ParseUint(left, 10, 64)
	b, bErr := strconv.ParseUint(right, 10, 64)
	switch {
	case aErr == nil && bErr == nil:
		if a == b {
			return 0
		}
		if a < b {
			return -1
		}
		return 1
	case aErr == nil:
		return -1
	case bErr == nil:
		return 1
	default:
		return strings.Compare(left, right)
	}
}

func releaseClient(extra []byte, privateSource *url.URL) (*http.Client, error) {
	roots, err := x509.SystemCertPool()
	if err != nil {
		return nil, err
	}
	if extra != nil && !roots.AppendCertsFromPEM(extra) {
		return nil, errors.New("invalid local release CA")
	}
	return &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
			DialContext: configuration.PublicDialer(func(host, port string) bool {
				if privateSource == nil || !strings.EqualFold(host, privateSource.Hostname()) {
					return false
				}
				expected := privateSource.Port()
				if expected == "" {
					expected = "443"
				}
				return port == expected
			}),
			TLSHandshakeTimeout:   8 * time.Second,
			ResponseHeaderTimeout: 15 * time.Second,
		},
		CheckRedirect: func(request *http.Request, via []*http.Request) error {
			if request.URL.Scheme != "https" || request.URL.Hostname() == "" || request.URL.User != nil || len(via) >= 6 {
				return errors.New("release redirect rejected")
			}
			return nil
		},
	}, nil
}

func releaseRead(ctx context.Context, client *http.Client, address string, limit int64, output io.Writer) error {
	request, err := http.NewRequestWithContext(ctx, "GET", address, nil)
	if err != nil {
		return err
	}
	if request.URL.Scheme != "https" || request.URL.Hostname() == "" || request.URL.User != nil {
		return errors.New("invalid HTTPS release request")
	}
	request.Header.Set("User-Agent", "Sing-Man")
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound && (address == releaseAPI+"/latest" || address == configuration.ReleaseURL(releaseAPI+"/latest", true)) {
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

func releaseDownload(ctx context.Context, client *http.Client, address, path string, limit int64, progress io.Writer) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	var output io.Writer = file
	if progress != nil {
		output = io.MultiWriter(file, progress)
	}
	if err := releaseRead(ctx, client, address, limit, output); err != nil {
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

func releaseBase(ctx context.Context, client *http.Client, expected string, source *string, preview, accelerate bool) (string, string, error) {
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
	if err := releaseRead(lookup, client, configuration.ReleaseURL(endpoint, accelerate), 2<<20, &data); err != nil {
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
	client, err := releaseClient(target.ExtraCA, source)
	if err != nil {
		return Release{}, err
	}
	defer client.CloseIdleConnections()
	accelerate := target.Accelerate && target.Source == nil && len(target.ExtraCA) == 0
	base, notes, err := releaseBase(ctx, client, expected, target.Source, target.Preview, accelerate)
	if err != nil {
		return Release{}, err
	}
	asset := target.BaseAsset + ".manifest"
	name := filepath.Join(directory, "release.manifest")
	metadata := base
	tag := ""
	if target.Source == nil {
		path := strings.TrimPrefix(base, releaseRepository)
		tag = strings.TrimSuffix(path, "/")
		metadata = configuration.ReleaseURL(releaseMetadata+path, accelerate)
		base = configuration.ReleaseURL(base, accelerate)
	}
	if err := releaseDownload(ctx, client, metadata+asset, name, 4096, nil); err != nil {
		return Release{}, err
	}
	if err := releaseDownload(ctx, client, metadata+asset+".ed25519", name+".ed25519", 4096, nil); err != nil {
		return Release{}, err
	}
	data, dataErr := os.ReadFile(name)
	signature, sigErr := os.ReadFile(name + ".ed25519")
	if err := errors.Join(dataErr, sigErr); err != nil {
		return Release{}, err
	}
	manifest, err := VerifyManifest(data, target.PublicKey, signature, target.Arch, target.BaseAsset, target.Extension)
	if err != nil {
		return Release{}, err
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

func (record Release) Download(ctx context.Context, name string, progress io.Writer) (err error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	defer record.client.CloseIdleConnections()
	file, err := os.OpenFile(name, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, file.Close())
		if err != nil {
			err = errors.Join(err, os.Remove(name))
		}
	}()
	digest := sha256.New()
	output := io.MultiWriter(file, digest)
	if progress != nil {
		output = io.MultiWriter(output, progress)
	}
	if err := releaseRead(ctx, record.client, record.Base+record.Asset, record.Size, output); err != nil {
		return err
	}
	if size, err := file.Seek(0, io.SeekCurrent); err != nil || size != record.Size {
		return errors.New("package size mismatch")
	}
	if hex.EncodeToString(digest.Sum(nil)) != record.SHA256 {
		return errors.New("package checksum mismatch")
	}
	return file.Sync()
}
