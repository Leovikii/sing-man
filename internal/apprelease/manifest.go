package apprelease

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"regexp"
	"strconv"
	"strings"
)

const MaxPackageSize = 64 << 20

var versionRE = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(-[a-zA-Z0-9]+([.-][a-zA-Z0-9]+)*)?$`)

type Manifest struct {
	Version string
	Arch    string
	Asset   string
	SHA256  string
	Size    int64
}

func ValidVersion(version string) bool {
	return len(version) <= 64 && versionRE.MatchString(version)
}

func VerifyManifest(data, publicKey, signature []byte, arch, baseAsset, extension string) (Manifest, error) {
	key, keyErr := signatureBytes(publicKey)
	sig, sigErr := signatureBytes(signature)
	if keyErr != nil || sigErr != nil || len(key) != 10+ed25519.PublicKeySize || len(sig) != 10+ed25519.SignatureSize ||
		string(key[:2]) != "Ed" || string(key[:10]) != string(sig[:10]) || !ed25519.Verify(key[10:], data, sig[10:]) {
		return Manifest{}, errors.New("release manifest signature verification failed")
	}
	fields := strings.Fields(string(data))
	if len(fields) != 5 || !ValidVersion(fields[0]) || fields[1] != arch || len(fields[3]) != sha256.Size*2 ||
		fields[2] != strings.TrimSuffix(baseAsset, extension)+"-"+fields[0]+extension {
		return Manifest{}, errors.New("release manifest does not match this platform and architecture")
	}
	size, err := strconv.ParseInt(fields[4], 10, 64)
	if _, digestErr := hex.DecodeString(fields[3]); digestErr != nil || err != nil || size <= 0 || size > MaxPackageSize {
		return Manifest{}, errors.New("invalid package checksum or size")
	}
	return Manifest{Version: fields[0], Arch: arch, Asset: fields[2], SHA256: strings.ToLower(fields[3]), Size: size}, nil
}

func signatureBytes(data []byte) ([]byte, error) {
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "untrusted comment: ") {
		return nil, errors.New("invalid release signature format")
	}
	return base64.StdEncoding.DecodeString(strings.TrimSpace(lines[1]))
}
