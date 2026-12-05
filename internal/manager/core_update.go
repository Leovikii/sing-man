package manager

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/Leovikii/sing-man/internal/corefetch"
	"github.com/Leovikii/sing-man/internal/platform"
	"github.com/Leovikii/sing-man/internal/platform/openwrt"
	"github.com/Leovikii/sing-man/internal/store"
)

var corePending = StateDir + "/core.pending"
var coreCache = StateDir + "/core-current" + platform.Extension()

const defaultCoreConfig = `{"inbounds":[],"outbounds":[{"type":"direct","tag":"direct"}]}`

type coreUndo struct {
	Core      platform.Core
	State     State
	Config    []byte
	UCI       []byte
	Previous  string
	Delayed   bool
	Directory string
}

func commandOK(ctx context.Context, path string, args ...string) error {
	_, err := platform.Run(ctx, path, args...)
	return err
}

func apk(ctx context.Context, args ...string) error {
	return commandOK(ctx, "/usr/bin/apk", args...)
}

func debInstall(ctx context.Context, file string, offline bool) error {
	if offline {
		// The verified rollback package is already local and its dependencies
		// are still installed. APT's --no-download can reject local DEBs.
		return commandOK(ctx, "/usr/bin/dpkg", "--force-confold", "--install", file)
	}
	return commandOK(ctx, "/usr/bin/apt-get", "-o", "Dpkg::Options::=--force-confold", "-y", "--no-install-recommends", "--allow-downgrades", "install", file)
}

func removePackage(ctx context.Context, name string) error {
	if platform.Debian() {
		return commandOK(ctx, "/usr/bin/dpkg", "--remove", name)
	}
	return apk(ctx, "del", name)
}

func canManageCore(core platform.Core, state State) bool {
	if core.Version != "" || core.Package {
		return core.Version != "" && core.Package && state.Adopted
	}
	if !platform.Debian() {
		_, err := os.Lstat(openwrt.Init)
		return errors.Is(err, os.ErrNotExist)
	}
	return true
}

func coreClient(ctx context.Context, version string, direct, preview bool) (*corefetch.Client, error) {
	arch, err := platform.Arch(ctx)
	if err != nil {
		return nil, fmt.Errorf("could not read the sing-box package architecture: %w", err)
	}
	return corefetch.New(corefetch.Options{
		Platform: platform.ID, Arch: arch, Version: version, Preview: preview, Direct: direct,
	})
}

func coreLatest(ctx context.Context, direct, preview bool) (corefetch.Asset, error) {
	client, err := coreClient(ctx, "", direct, preview)
	if err != nil {
		return corefetch.Asset{}, err
	}
	defer client.Close()
	return client.Resolve(ctx)
}

func diskSpace(path string, needed int64) error {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		return err
	}
	available := stat.Bavail * uint64(stat.Bsize)
	if available < uint64(needed) {
		return fmt.Errorf("%w: %s needs %d bytes, %d available", syscall.ENOSPC, path, needed, available)
	}
	return nil
}

func fetchCore(ctx context.Context, version string, direct, preview bool, directory string) (corefetch.Asset, string, error) {
	client, err := coreClient(ctx, version, direct, preview)
	if err != nil {
		return corefetch.Asset{}, "", err
	}
	defer client.Close()
	asset, err := client.Resolve(ctx)
	if err != nil {
		return corefetch.Asset{}, "", err
	}
	if err := diskSpace(directory, asset.Size); err != nil {
		return corefetch.Asset{}, "", err
	}
	path := filepath.Join(directory, asset.Name)
	if err := client.Download(ctx, asset, path, nil); err != nil {
		return corefetch.Asset{}, "", err
	}
	return asset, path, nil
}

func coreBinary(ctx context.Context, packagePath, extraction string) (string, error) {
	if err := os.MkdirAll(extraction, 0o700); err != nil {
		return "", err
	}
	if err := extractPackage(ctx, packagePath, extraction, true); err != nil {
		return "", fmt.Errorf("could not extract core package: %w", packageSpaceError(err))
	}
	binary := filepath.Join(extraction, "usr/bin/sing-box")
	if !fileExists(binary) {
		return "", errors.New("core package is missing its executable")
	}
	return binary, nil
}

func packageSpaceError(err error) error {
	var command *exec.ExitError
	if errors.As(err, &command) && strings.Contains(strings.ToLower(string(command.Stderr)), "no space left on device") {
		return errors.Join(syscall.ENOSPC, err)
	}
	return err
}

func extractPackage(ctx context.Context, path, directory string, allowUnsignedAPK bool) error {
	if platform.Debian() {
		return commandOK(ctx, "/usr/bin/dpkg-deb", "--extract", path, directory)
	}
	args := []string{"extract", "--destination", directory}
	if allowUnsignedAPK {
		args = append(args, "--allow-untrusted")
	}
	return apk(ctx, append(args, path)...)
}

func fileDigest(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return nil, err
	}
	return hash.Sum(nil), nil
}

func InstallCore(ctx context.Context, direct, preview, upgrade bool) error {
	lock, err := Lock()
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := CheckMaintenance(); err != nil {
		return err
	}
	core, err := platform.Read(ctx)
	if err != nil {
		return err
	}
	if core.Package && core.Version != "" {
		if !upgrade {
			return nil
		}
		asset, err := coreLatest(ctx, direct, preview)
		if err != nil {
			return err
		}
		if corefetch.Compare(asset.Version, core.Version) <= 0 {
			return nil
		}
		return installCorePackage(ctx, asset.Version, direct, preview)
	}
	if core.Version != "" || core.Package {
		return errors.New("existing sing-box installation needs to be managed before installing a package")
	}
	return installCorePackage(ctx, "", direct, preview)
}

func UninstallCore(ctx context.Context, direct bool) (result error) {
	lock, err := Lock()
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := CheckMaintenance(); err != nil {
		return err
	}
	state, err := readState()
	if err != nil {
		return err
	}
	core, err := platform.Read(ctx)
	if err != nil {
		return err
	}
	if core.Version == "" && !core.Package {
		return nil
	}
	if !canManageCore(core, state) {
		return errors.New("manage the installed sing-box first")
	}
	directory, err := os.MkdirTemp(StateDir, "core-remove-")
	if err != nil {
		return err
	}
	defer func() {
		if !fileExists(corePending) {
			os.RemoveAll(directory)
		}
	}()
	config, err := readConfig(core.Config)
	if err != nil {
		return err
	}
	undo, err := backupCore(ctx, core, state, config, directory, filepath.Join(directory, "extracted"), direct)
	if err != nil {
		return err
	}
	if err := store.WriteJSON(corePending, undo); err != nil {
		return err
	}
	defer func() {
		if result != nil {
			result = errors.Join(result, recoverCore(context.WithoutCancel(ctx)))
		}
	}()
	if err := platform.SetBoot(ctx, false, false); err != nil {
		return err
	}
	if err := platform.Action(ctx, "stop"); err != nil {
		return err
	}
	if err := platform.Wait(ctx, false); err != nil {
		return err
	}
	if err := removePackage(ctx, "sing-box"); err != nil {
		return err
	}
	if platform.Installed(ctx, "sing-box") {
		return errors.New("sing-box is still installed")
	}
	if err := restoreFile(core.Config, config); err != nil {
		return err
	}
	state.Adopted = false
	if err := saveState(state); err != nil {
		return err
	}
	return os.Remove(corePending)
}

func installCorePackage(ctx context.Context, version string, direct, preview bool) (result error) {
	state, err := readState()
	if err != nil {
		return err
	}
	core, err := platform.Read(ctx)
	if err != nil {
		return err
	}
	if !canManageCore(core, state) {
		return errors.New("existing sing-box installation needs to be managed before updating")
	}
	directory, err := os.MkdirTemp(StateDir, "core-update-")
	if err != nil {
		return err
	}
	defer func() {
		if !fileExists(corePending) {
			os.RemoveAll(directory)
		}
	}()
	asset, candidate, err := fetchCore(ctx, version, direct, preview, directory)
	if err != nil {
		return err
	}
	extraction := filepath.Join(directory, "extracted")
	executable, err := coreBinary(ctx, candidate, extraction)
	if err != nil {
		return err
	}
	actual, err := platform.Version(ctx, executable)
	if err != nil || actual != asset.Version {
		return errors.New("candidate sing-box version does not match the release")
	}
	if err := os.MkdirAll(filepath.Dir(core.Config), 0o755); err != nil {
		return err
	}
	config, err := readConfig(core.Config)
	if err != nil {
		return err
	}
	active := core.Config
	if config == nil {
		active = filepath.Join(directory, "default.json")
		if err := store.Write(active, []byte(defaultCoreConfig), 0o600); err != nil {
			return err
		}
	}
	if err := platform.Check(ctx, executable, active, core.WorkDir); err != nil {
		return err
	}
	coreFile, err := os.Stat(executable)
	if err != nil {
		return err
	}
	if err := os.RemoveAll(extraction); err != nil {
		return err
	}
	undo, err := backupCore(ctx, core, state, config, directory, extraction, direct)
	if err != nil {
		return err
	}
	if err := diskSpace(filepath.Dir(platform.Binary), coreFile.Size()); err != nil {
		return err
	}
	configAgain, err := readConfig(core.Config)
	if err != nil || configDigest(configAgain) != configDigest(config) {
		return errors.New("configuration changed during update preparation")
	}
	if err := store.WriteJSON(corePending, undo); err != nil {
		return err
	}
	defer func() {
		if result != nil {
			result = errors.Join(result, recoverCore(context.WithoutCancel(ctx)))
		}
	}()
	if config == nil {
		if err := store.Write(core.Config, []byte(defaultCoreConfig), 0o600); err != nil {
			return err
		}
	}
	if platform.Debian() {
		err = debInstall(ctx, candidate, false)
	} else {
		err = apk(ctx, "add", "--allow-untrusted", candidate)
	}
	if err != nil {
		return fmt.Errorf("core package could not be installed: %w", packageSpaceError(err))
	}
	if version, err := platform.Version(ctx, platform.Binary); err != nil || version != actual {
		return errors.New("installed core version does not match the candidate")
	}
	if undo.UCI != nil {
		if err := store.Replace(openwrt.UCI, undo.UCI); err != nil {
			return err
		}
	}
	if core.Running {
		if err := platform.Action(ctx, "restart"); err != nil {
			return err
		}
		if err := platform.Wait(ctx, true); err != nil {
			return err
		}
	} else {
		if err := platform.Action(ctx, "stop"); err != nil {
			return err
		}
	}
	if err := platform.SetBoot(ctx, core.Boot || undo.Delayed, undo.Delayed); err != nil {
		return err
	}
	state.Adopted, state.Managed = true, true
	if core.Version == "" {
		if state.Boot == nil {
			state.Delayed = true
		} else if *state.Boot && state.Hash != "" {
			if err := platform.SetBoot(ctx, true, state.Delayed); err != nil {
				return err
			}
		}
	}
	if err := saveState(state); err != nil {
		return err
	}
	if err := os.Rename(candidate, coreCache); err != nil {
		return err
	}
	return os.Remove(corePending)
}

func backupCore(ctx context.Context, core platform.Core, state State, config []byte, directory, extraction string, direct bool) (coreUndo, error) {
	undo := coreUndo{Core: core, State: state, Config: config, Directory: directory}
	var err error
	if !platform.Debian() {
		undo.UCI, err = os.ReadFile(openwrt.UCI)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return undo, err
		}
	}
	if core.Version != "" {
		undo.Delayed, err = platform.CoreBootDelayed(ctx)
		if err != nil {
			return undo, err
		}
		undo.Previous, err = previousCore(ctx, core.Version, direct, directory, extraction)
		return undo, err
	}
	return undo, nil
}

func previousCore(ctx context.Context, version string, direct bool, directory, extraction string) (string, error) {
	installed, err := fileDigest(platform.Binary)
	if err != nil {
		return "", err
	}
	matches := func(file string) bool {
		binary, err := coreBinary(ctx, file, extraction)
		if err != nil {
			return false
		}
		digest, err := fileDigest(binary)
		return err == nil && string(digest) == string(installed)
	}
	cached := filepath.Join(directory, "previous"+platform.Extension())
	if err := os.Link(coreCache, cached); err == nil {
		valid := matches(cached)
		if err := os.RemoveAll(extraction); err != nil {
			return "", err
		}
		if valid {
			return cached, nil
		}
	}
	previous := filepath.Join(directory, "rollback")
	if err := os.Mkdir(previous, 0o700); err != nil {
		return "", err
	}
	_, file, err := fetchCore(ctx, version, direct, true, previous)
	if err != nil {
		return "", fmt.Errorf("verified rollback package is unavailable: %w", err)
	}
	if !matches(file) {
		return "", errors.New("rollback package does not match the installed sing-box binary")
	}
	return file, os.RemoveAll(extraction)
}

func restoreFile(path string, content []byte) error {
	if content != nil {
		return store.Replace(path, content)
	}
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func recoverCore(ctx context.Context) error {
	undo, err := store.Read[coreUndo](corePending)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if undo.Previous != "" {
		if platform.Debian() {
			err = debInstall(ctx, undo.Previous, true)
		} else {
			err = apk(ctx, "add", "--network=no", "--allow-untrusted", undo.Previous)
		}
		if err != nil {
			return fmt.Errorf("restore previous core package: %w", err)
		}
	} else if platform.Installed(ctx, "sing-box") {
		if err := removePackage(ctx, "sing-box"); err != nil {
			return err
		}
	}
	if err := safeConfig(undo.Core.Config); err != nil {
		return err
	}
	if err := restoreFile(undo.Core.Config, undo.Config); err != nil {
		return err
	}
	if !platform.Debian() {
		if err := restoreFile(openwrt.UCI, undo.UCI); err != nil {
			return err
		}
	}
	if undo.Previous != "" {
		if err := platform.SetBoot(ctx, undo.Core.Boot || undo.Delayed, undo.Delayed); err != nil {
			return err
		}
		if undo.Core.Running {
			if err := platform.Action(ctx, "restart"); err != nil {
				return err
			}
			if err := platform.Wait(ctx, true); err != nil {
				return err
			}
		} else if err := platform.Action(ctx, "stop"); err != nil {
			return err
		}
	}
	if err := saveState(undo.State); err != nil {
		return err
	}
	if undo.Previous != "" {
		staged := filepath.Join(undo.Directory, "restore-cache"+platform.Extension())
		if err := os.Remove(staged); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := os.Link(undo.Previous, staged); err != nil {
			return err
		}
		if err := os.Rename(staged, coreCache); err != nil {
			return err
		}
	} else if err := os.Remove(coreCache); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Remove(corePending); err != nil {
		return err
	}
	return os.RemoveAll(undo.Directory)
}
