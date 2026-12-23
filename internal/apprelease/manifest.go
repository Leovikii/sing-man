package apprelease

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"regexp"
	"strconv"
	"strings"
)

const MaxPackageSize = 64 << 20

var versionRE = regexp.MustCompile(`^(0|[1-9][0-9]{0,4})\.(0|[1-9][0-9]{0,4})\.(0|[1-9][0-9]{0,4})(?:-(?:alpha|beta|rc)\.(0|[1-9][0-9]{0,4}))?$`)

type Manifest struct {
	Version string
	Arch    string
	Asset   string
	SHA256  string
	Size    int64
}

func ValidVersion(version string) bool {
	fields := versionRE.FindStringSubmatch(version)
	if fields == nil {
		return false
	}
	for _, field := range fields[1:] {
		if len(field) == 5 && field > "65535" {
			return false
		}
	}
	return true
}

func VerifyManifest(data, publicKey, signature []byte, arch, baseAsset, extension string) (Manifest, error) {
	key, err := ParsePublicKey(publicKey)
	if err != nil || !ed25519.Verify(key, data, signature) {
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
