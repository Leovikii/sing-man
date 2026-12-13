package manager

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/Leovikii/sing-man/cmd/cli/packaging"
	"github.com/Leovikii/sing-man/internal/apprelease"
	"github.com/Leovikii/sing-man/internal/platform"
	"github.com/Leovikii/sing-man/internal/store"
)

const trustedReleaseKey = ConfigDir + "/release.pub"

// A Beta installation already verified the transition package with its old key.
// Only migrate the exact shipped pin, never a locally supplied unrelated key.
func releaseKey(path string) ([]byte, error) {
	saved, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if bytes.Equal(bytes.TrimSpace(saved), bytes.TrimSpace([]byte(packaging.ReleasePublicKey))) {
		if err := store.Replace(path, apprelease.PublicKey); err != nil {
			return nil, err
		}
	} else if !bytes.Equal(bytes.TrimSpace(saved), bytes.TrimSpace(apprelease.PublicKey)) {
		return nil, errors.New("installed release key differs from the application key")
	}
	return apprelease.PublicKey, nil
}

func fetchRelease(ctx context.Context, current, expected, directory string) (apprelease.Release, error) {
	arch, err := platform.Arch(ctx)
	if err != nil {
		return apprelease.Release{}, errors.New("unknown package architecture")
	}
	key, err := releaseKey(trustedReleaseKey)
	if err != nil {
		return apprelease.Release{}, err
	}
	roots, err := os.ReadFile(filepath.Join(ConfigDir, "release-ca.crt"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return apprelease.Release{}, err
	}
	// The installed version may be a prerelease even after switching to stable.
	preview := readUpdate("app").Preview || (expected != "" && expected == current)
	target := apprelease.Target{Arch: arch, BaseAsset: platform.Asset(arch), Extension: platform.Extension(), PublicKey: key, ExtraCA: roots, Preview: preview}
	if source, err := os.ReadFile(filepath.Join(ConfigDir, "release-source")); err == nil {
		value := strings.TrimSpace(string(source))
		if expected != "" && expected == current && apprelease.ValidVersion(current) {
			value = strings.TrimRight(value, "/") + "/v" + current
		}
		target.Source = &value
	} else if !errors.Is(err, os.ErrNotExist) {
		return apprelease.Release{}, err
	}
	return apprelease.Fetch(ctx, target, current, expected, directory)
}
