package manager

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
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

	"github.com/Leovikii/sing-man/server/internal/platform"
)

const releaseRepository = "https://github.com/Leovikii/sing-man/releases/download/"
const releaseAPI = "https://api.github.com/repos/Leovikii/sing-man/releases"
const releaseMetadata = "https://raw.githubusercontent.com/Leovikii/sing-man/release-metadata/releases/"
const trustedReleaseKey = ConfigDir + "/release.pub"
const maxReleasePackage = 64 << 20

var versionRE = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(-[a-zA-Z0-9]+([.-][a-zA-Z0-9]+)*)?$`)
var archRE = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

type release struct {
	Version string
	Arch    string
	Asset   string
	SHA256  string
	Size    int64
	Base    string
	Notes   string
}

func validVersion(version string) bool {
	return len(version) <= 64 && versionRE.MatchString(version)
}

func versionOrder(left, right string) int {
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

func releaseClient() (*http.Client, error) {
	roots, err := x509.SystemCertPool()
	if err != nil {
		return nil, err
	}
	if extra, err := os.ReadFile(filepath.Join(ConfigDir, "release-ca.crt")); err == nil {
		if !roots.AppendCertsFromPEM(extra) {
			return nil, errors.New("invalid local release CA")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return &http.Client{
		Timeout:   70 * time.Second,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}},
		CheckRedirect: func(request *http.Request, via []*http.Request) error {
			if request.URL.Scheme != "https" || len(via) >= 6 {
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
	request.Header.Set("User-Agent", "Sing-Man")
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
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

func validUpdateMirror(value string) bool {
	address, err := url.Parse(value)
	return err == nil && address.Scheme == "https" && address.Hostname() != "" &&
		address.User == nil && address.RawQuery == "" && !address.ForceQuery && address.Fragment == ""
}

type releaseCandidate struct {
	Tag        string `json:"tag_name"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
}

func selectReleaseVersion(releases []releaseCandidate, preview bool) string {
	best := ""
	for _, item := range releases {
		version, ok := strings.CutPrefix(item.Tag, "v")
		if !ok || !validVersion(version) || item.Draft || (!preview && (item.Prerelease || strings.Contains(version, "-"))) {
			continue
		}
		if best == "" || versionOrder(version, best) > 0 {
			best = version
		}
	}
	return best
}

func releaseBase(ctx context.Context, client *http.Client, current, expected, mirror string) (string, error) {
	override, err := os.ReadFile(filepath.Join(ConfigDir, "release-source"))
	if err == nil && mirror == "" {
		if !validUpdateMirror(strings.TrimSpace(string(override))) {
			return "", errors.New("invalid release source")
		}
		return strings.TrimRight(strings.TrimSpace(string(override)), "/") + "/", nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if expected != "" {
		base := releaseRepository + "v" + expected + "/"
		if mirror != "" {
			base = strings.TrimRight(mirror, "/") + "/" + base
		}
		return base, nil
	}

	preview := strings.Contains(current, "-")
	endpoint := releaseAPI + "/latest"
	if preview {
		endpoint = releaseAPI + "?per_page=20"
	}
	var data strings.Builder
	lookup, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	if err := releaseRead(lookup, client, endpoint, 2<<20, &data); err != nil {
		return "", err
	}
	var releases []releaseCandidate
	if preview {
		err = json.Unmarshal([]byte(data.String()), &releases)
	} else {
		releases = make([]releaseCandidate, 1)
		err = json.Unmarshal([]byte(data.String()), &releases[0])
	}
	if err != nil {
		return "", err
	}
	best := selectReleaseVersion(releases, preview)
	if best == "" {
		return "", errors.New("no Sing Man server release is available")
	}
	return releaseRepository + "v" + best + "/", nil
}

func signatureBytes(file string) ([]byte, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "untrusted comment: ") {
		return nil, errors.New("invalid release signature format")
	}
	return base64.StdEncoding.DecodeString(strings.TrimSpace(lines[1]))
}

func verifyManifest(_ context.Context, file, signature, arch string) (release, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return release{}, err
	}
	key, keyErr := signatureBytes(trustedReleaseKey)
	sig, sigErr := signatureBytes(signature)
	if keyErr != nil || sigErr != nil || len(key) != 10+ed25519.PublicKeySize || len(sig) != 10+ed25519.SignatureSize ||
		string(key[:2]) != "Ed" || string(key[:10]) != string(sig[:10]) || !ed25519.Verify(key[10:], data, sig[10:]) {
		return release{}, errors.New("release manifest signature verification failed")
	}
	fields := strings.Fields(string(data))
	if len(fields) != 5 || !validVersion(fields[0]) || fields[1] != arch || len(fields[3]) != sha256.Size*2 {
		return release{}, errors.New("release manifest does not match this platform and architecture")
	}
	extension := platform.Extension()
	if fields[2] != strings.TrimSuffix(platform.Asset(arch), extension)+"-"+fields[0]+extension {
		return release{}, errors.New("release manifest does not match this platform and architecture")
	}
	size, err := strconv.ParseInt(fields[4], 10, 64)
	if _, digestErr := hex.DecodeString(fields[3]); digestErr != nil || err != nil || size <= 0 || size > maxReleasePackage {
		return release{}, errors.New("invalid package checksum or size")
	}
	return release{Version: fields[0], Arch: arch, Asset: fields[2], SHA256: strings.ToLower(fields[3]), Size: size}, nil
}

func fetchRelease(ctx context.Context, current, expected, mirror, directory string) (release, error) {
	arch, err := platform.Arch(ctx)
	if err != nil || !archRE.MatchString(arch) {
		return release{}, errors.New("unknown package architecture")
	}
	client, err := releaseClient()
	if err != nil {
		return release{}, err
	}
	base, err := releaseBase(ctx, client, current, expected, mirror)
	if err != nil {
		return release{}, err
	}
	asset := platform.Asset(arch) + ".manifest"
	name := filepath.Join(directory, "release.manifest")
	metadata := base
	origin := base
	if mirror != "" {
		origin = strings.TrimPrefix(base, strings.TrimRight(mirror, "/")+"/")
	}
	tag := ""
	if path, ok := strings.CutPrefix(origin, releaseRepository); ok {
		tag = strings.TrimSuffix(path, "/")
		metadata = releaseMetadata + path
		if mirror != "" {
			metadata = strings.TrimRight(mirror, "/") + "/" + metadata
		}
	}
	if err := releaseDownload(ctx, client, metadata+asset, name, 4096); err != nil {
		return release{}, err
	}
	if err := releaseDownload(ctx, client, metadata+asset+".sig", name+".sig", 4096); err != nil {
		return release{}, err
	}
	record, err := verifyManifest(ctx, name, name+".sig", arch)
	record.Base = base
	if err != nil {
		return release{}, err
	}
	if (expected != "" && record.Version != expected) || (tag != "" && tag != "v"+record.Version) {
		return release{}, errors.New("unexpected signed release version")
	}
	if expected == "" && tag != "" {
		var notes strings.Builder
		if releaseRead(ctx, client, releaseAPI+"/tags/"+tag, 2<<20, &notes) == nil {
			var details struct {
				releaseCandidate
				Body string `json:"body"`
			}
			if json.Unmarshal([]byte(notes.String()), &details) == nil && details.Tag == tag && !details.Draft {
				record.Notes = strings.TrimSpace(details.Body)
			}
		}
	}
	return record, err
}

func (record release) download(ctx context.Context, name string) error {
	client, err := releaseClient()
	if err != nil {
		return err
	}
	if err := releaseDownload(ctx, client, record.Base+record.Asset, name, record.Size); err != nil {
		return err
	}
	info, err := os.Stat(name)
	if err != nil || info.Size() != record.Size {
		return errors.New("package size mismatch")
	}
	actual, err := fileDigest(name)
	if err != nil || hex.EncodeToString(actual) != record.SHA256 {
		return errors.New("package checksum mismatch")
	}
	return nil
}
