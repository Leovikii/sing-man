package manager

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/Leovikii/sing-man/internal/apprelease"
	"github.com/Leovikii/sing-man/internal/platform"
)

const trustedReleaseKey = ConfigDir + "/release.pub"

func fetchRelease(ctx context.Context, current, expected, mirror, directory string) (apprelease.Release, error) {
	arch, err := platform.Arch(ctx)
	if err != nil {
		return apprelease.Release{}, errors.New("unknown package architecture")
	}
	key, err := os.ReadFile(trustedReleaseKey)
	if err != nil {
		return apprelease.Release{}, err
	}
	roots, err := os.ReadFile(filepath.Join(ConfigDir, "release-ca.crt"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return apprelease.Release{}, err
	}
	target := apprelease.Target{Arch: arch, BaseAsset: platform.Asset(arch), Extension: platform.Extension(), PublicKey: key, ExtraCA: roots, Preview: readUpdate("app").Preview}
	if source, err := os.ReadFile(filepath.Join(ConfigDir, "release-source")); err == nil {
		value := strings.TrimSpace(string(source))
		target.Source = &value
	} else if !errors.Is(err, os.ErrNotExist) {
		return apprelease.Release{}, err
	}
	return apprelease.Fetch(ctx, target, current, expected, mirror, directory)
}
