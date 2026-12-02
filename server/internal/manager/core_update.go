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
	"regexp"
	"strings"
	"syscall"

	"github.com/Leovikii/sing-man/server/internal/platform"
	"github.com/Leovikii/sing-man/server/internal/platform/openwrt"
	"github.com/Leovikii/sing-man/server/internal/store"
)

var corePending = StateDir + "/core.pending"
var coreCache = StateDir + "/core-current.deb"
var debVersion = regexp.MustCompile(`^[0-9][0-9A-Za-z.+:~\-]*$`)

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

func coreChannel(ctx context.Context, core platform.Core, state State) string {
	if platform.Debian() {
		if core.Version == "" && !core.Package || core.Package && state.Adopted {
			return "apt"
		}
		return ""
	}
	if core.Version == "" && core.Package {
		return ""
	}
	if core.Version == "" {
		if _, err := os.Lstat(openwrt.Init); errors.Is(err, os.ErrNotExist) {
			return "upstream"
		}
	}
	if core.Package && state.Adopted {
		if state.Managed {
			return "upstream"
		}
		return "repository"
	}
	return ""
}

func coreLatest(ctx context.Context) (string, error) {
	state, err := readState()
	if err != nil {
		return "", err
	}
	core, err := platform.Read(ctx)
	if err != nil {
		return "", err
	}
	switch coreChannel(ctx, core, state) {
	case "apt":
		if fileExists("/etc/apt/sources.list.d/sing-man-sagernet.list") {
			if err := commandOK(ctx, "/usr/bin/apt-get", "-o", "Dir::Etc::sourcelist=/etc/apt/sources.list.d/sing-man-sagernet.list", "-o", "Dir::Etc::sourceparts=-", "-o", "APT::Update::Error-Mode=any", "update"); err != nil {
				return "", errors.New("sing-box APT release source unavailable")
			}
		}
		data, err := platform.Run(ctx, "/usr/bin/apt-cache", "policy", "sing-box")
		if err == nil {
			for _, line := range strings.Split(string(data), "\n") {
				if version, ok := strings.CutPrefix(strings.TrimSpace(line), "Candidate: "); ok && debVersion.MatchString(version) {
					return version, nil
				}
			}
		}
		return "", errors.New("no sing-box candidate in the configured APT sources")
	case "upstream":
		data, err := platform.Run(ctx, openwrt.CoreWorker, "--openwrt-worker", "check")
		if err != nil {
			return "", errors.New("upstream release unavailable")
		}
		return strings.TrimSpace(string(data)), nil
	case "repository":
		if err := apk(ctx, "update"); err != nil {
			return "", errors.New("OpenWrt repositories unavailable")
		}
		data, err := platform.Run(ctx, "/usr/bin/apk", "search", "--exact", "sing-box")
		if err != nil {
			return "", err
		}
		for _, line := range strings.Fields(string(data)) {
			if version, ok := strings.CutPrefix(line, "sing-box-"); ok && versionRE.MatchString(version) {
				return version, nil
			}
		}
		return "", errors.New("no sing-box package in the configured software sources")
	}
	return "", errors.New("no supported core update channel")
}

func coreCurrent(ctx context.Context, core platform.Core, channel string) string {
	if channel == "apt" && core.Package {
		output, err := platform.Run(ctx, "/usr/bin/dpkg-query", "-W", "-f=${Version}", "sing-box")
		if err == nil {
			return strings.TrimSpace(string(output))
		}
	}
	if channel == "repository" {
		output, _ := platform.Run(ctx, "/usr/bin/apk", "list", "--installed", "sing-box")
		fields := strings.Fields(string(output))
		if len(fields) > 0 {
			if version, ok := strings.CutPrefix(fields[0], "sing-box-"); ok {
				return version
			}
		}
	}
	return core.Version
}

func diskSpace(path string, needed int64) error {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		return err
	}
	if stat.Bavail*uint64(stat.Bsize) < uint64(needed) {
		return errors.New("insufficient space for installation and rollback")
	}
	return nil
}

func fetchCore(ctx context.Context, channel, version, directory string) (string, error) {
	if channel == "apt" {
		if !debVersion.MatchString(version) {
			return "", errors.New("invalid Debian core package version")
		}
		if err := os.Mkdir(directory, 0o700); err != nil {
			return "", err
		}
		if cached, err := platform.Run(ctx, "/usr/bin/dpkg-deb", "--field", coreCache, "Version"); err == nil && strings.TrimSpace(string(cached)) == version {
			file := filepath.Join(directory, "sing-box.deb")
			return file, commandOK(ctx, "/bin/cp", "--", coreCache, file)
		}
		cmd := exec.CommandContext(ctx, "/usr/bin/apt-get", "download", "sing-box="+version)
		cmd.Dir = directory
		if err := cmd.Run(); err != nil {
			return "", errors.New("exact sing-box package unavailable from APT")
		}
		packages, err := filepath.Glob(filepath.Join(directory, "*.deb"))
		if err != nil || len(packages) != 1 {
			return "", errors.New("invalid downloaded sing-box package")
		}
		return packages[0], nil
	}
	if !versionRE.MatchString(version) {
		return "", errors.New("invalid core package version")
	}
	if err := os.Mkdir(directory, 0o700); err != nil {
		return "", err
	}
	if channel == "upstream" {
		file := filepath.Join(directory, "sing-box.apk")
		if err := commandOK(ctx, openwrt.CoreWorker, "--openwrt-worker", "download", version, file); err != nil {
			return "", errors.New("upstream core APK download or verification failed")
		}
		return file, nil
	}
	if err := apk(ctx, "fetch", "--output", directory, "sing-box="+version); err != nil {
		return "", errors.New("exact core APK unavailable from the configured sources")
	}
	packages, err := filepath.Glob(filepath.Join(directory, "*.apk"))
	if err != nil || len(packages) != 1 {
		return "", errors.New("invalid downloaded core APK")
	}
	return packages[0], nil
}

func coreBinary(ctx context.Context, channel, packagePath string) (string, error) {
	extraction := filepath.Join(filepath.Dir(packagePath), "extracted")
	if err := os.MkdirAll(extraction, 0o700); err != nil {
		return "", err
	}
	if err := extractPackage(ctx, packagePath, extraction, channel == "upstream"); err != nil {
		return "", errors.New("could not extract core package")
	}
	binary := filepath.Join(extraction, "usr/bin/sing-box")
	if !fileExists(binary) {
		return "", errors.New("core APK is missing its executable")
	}
	return binary, nil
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

func installCore(ctx context.Context, version string) error {
	return installCorePackage(ctx, version, "")
}

// InstallMissingCore is the SSH installer entry point. A supplied APK must
// already have been verified against the signed bootstrap manifest.
func InstallMissingCore(ctx context.Context, version, verifiedAPK string) error {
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
	if core.Version != "" || core.Package {
		return nil
	}
	if platform.Debian() {
		if version != "" || verifiedAPK != "" {
			return errors.New("Debian installs sing-box from a signed APT source")
		}
		version, err = coreLatest(ctx)
		if err != nil {
			return err
		}
	} else if !versionRE.MatchString(version) || strings.Contains(version, "-") || !filepath.IsAbs(verifiedAPK) {
		return errors.New("an absolute path to a verified stable sing-box APK is required")
	}
	return installCorePackage(ctx, version, verifiedAPK)
}

func installCorePackage(ctx context.Context, version, verifiedAPK string) (result error) {
	state, err := readState()
	if err != nil {
		return err
	}
	core, err := platform.Read(ctx)
	if err != nil {
		return err
	}
	channel := coreChannel(ctx, core, state)
	if channel == "" {
		return errors.New("core package source is not supported")
	}
	if err := diskSpace(StateDir, 96<<20); err != nil {
		return err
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
	candidate := filepath.Join(directory, "sing-box.apk")
	if verifiedAPK != "" {
		if err := commandOK(ctx, "/bin/cp", "--", verifiedAPK, candidate); err != nil {
			return err
		}
	} else {
		candidate, err = fetchCore(ctx, channel, version, filepath.Join(directory, "incoming"))
		if err != nil {
			return err
		}
	}
	executable, err := coreBinary(ctx, channel, candidate)
	if err != nil {
		return err
	}
	actual, err := platform.Version(ctx, executable)
	expected := strings.Split(version, "-r")[0]
	if channel == "apt" {
		expected = version[strings.IndexByte(version, ':')+1:]
		if revision := strings.LastIndexByte(expected, '-'); revision >= 0 {
			expected = expected[:revision]
		}
	}
	if err != nil || actual != expected {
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
	undo := coreUndo{Core: core, State: state, Config: config, Directory: directory}
	if !platform.Debian() {
		undo.UCI, err = os.ReadFile(openwrt.UCI)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if core.Version != "" {
		undo.Delayed, err = platform.CoreBootDelayed(ctx)
		if err != nil {
			return err
		}
		undo.Previous, err = fetchCore(ctx, channel, coreCurrent(ctx, core, channel), filepath.Join(directory, "previous"))
		if err != nil {
			return err
		}
		previous, err := coreBinary(ctx, channel, undo.Previous)
		if err != nil {
			return err
		}
		oldDigest, oldErr := fileDigest(previous)
		nowDigest, nowErr := fileDigest(platform.Binary)
		if err := errors.Join(oldErr, nowErr); err != nil || string(oldDigest) != string(nowDigest) {
			return errors.New("previous APK does not match the installed core")
		}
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
	args := []string{"add"}
	if channel == "upstream" {
		args = append(args, "--allow-untrusted")
	}
	if platform.Debian() {
		err = debInstall(ctx, candidate, false)
	} else {
		err = apk(ctx, append(args, candidate)...)
	}
	if err != nil {
		return fmt.Errorf("core package could not be installed: %w", err)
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
	state.Adopted, state.Managed = true, channel == "upstream"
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
	if platform.Debian() {
		if err := os.Rename(candidate, coreCache); err != nil {
			return err
		}
	}
	return os.Remove(corePending)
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
		args := []string{"add", "--network=no"}
		if undo.State.Managed {
			args = append(args, "--allow-untrusted")
		}
		if platform.Debian() {
			err = debInstall(ctx, undo.Previous, true)
		} else {
			err = apk(ctx, append(args, undo.Previous)...)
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
	if err := os.Remove(corePending); err != nil {
		return err
	}
	return os.RemoveAll(undo.Directory)
}
