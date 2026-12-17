package manager

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/Leovikii/sing-man/internal/apprelease"
	"github.com/Leovikii/sing-man/internal/platform"
)

var trustedReleaseKey = ConfigDir + "/release.pub"

func releaseKey(path string) ([]byte, error) {
	saved, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(bytes.TrimSpace(saved), bytes.TrimSpace(apprelease.PublicKey)) {
		return nil, errors.New("installed release key differs from the application key")
	}
	return apprelease.PublicKey, nil
}

func fetchRelease(ctx context.Context, current, expected, directory string, options updateState) (apprelease.Release, error) {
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
	preview := options.Preview || (expected != "" && expected == current)
	target := apprelease.Target{Arch: arch, BaseAsset: platform.Asset(arch), Extension: platform.Extension(), PublicKey: key, ExtraCA: roots, Preview: preview, Accelerate: options.Accelerate}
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
