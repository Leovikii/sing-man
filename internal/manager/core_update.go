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
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Leovikii/sing-man/internal/change"
	"github.com/Leovikii/sing-man/internal/corefetch"
	"github.com/Leovikii/sing-man/internal/platform"
	"github.com/Leovikii/sing-man/internal/platform/openwrt"
	"github.com/Leovikii/sing-man/internal/store"
)

var corePending = StateDir + "/core.pending"
var coreCache = StateDir + "/core-current" + platform.Extension()

const defaultCoreConfig = `{"inbounds":[],"outbounds":[{"type":"direct","tag":"direct"}]}`

var coreOriginPath = StateDir + "/core-origin.json"

type coreOrigin struct {
	Path    string
	Content []byte
	Mode    os.FileMode
	Group   int
}

func captureOrigin(path string, data []byte) coreOrigin {
	origin := coreOrigin{Path: path, Content: data, Mode: 0600}
	if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() {
		origin.Mode = info.Mode().Perm()
		origin.Group = int(info.Sys().(*syscall.Stat_t).Gid)
	}
	return origin
}

type coreUndo struct {
	Core       platform.Core
	State      State
	Config     []byte
	UCI        []byte
	Previous   string
	Standalone string
	InitScript []byte
	Delayed    bool
	Directory  string
	NewOrigin  bool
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

func canInstallCore(core platform.Core) bool {
	return !core.Package || core.Version != ""
}

// Avoid replacing or starting another copy alongside an independently launched process.
func checkCoreProcess(core platform.Core) error {
	info, err := os.Stat(platform.Binary)
	if err != nil {
		return err
	}
	processes, err := os.ReadDir("/proc")
	if err != nil {
		return err
	}
	for _, process := range processes {
		pid, err := strconv.Atoi(process.Name())
		if err != nil || pid == core.PID {
			continue
		}
		exe := platform.ProcPath(pid, "exe")
		binary, err := os.Stat(exe)
		if err != nil || !os.SameFile(info, binary) {
			continue
		}
		cmd, err := os.ReadFile(platform.ProcPath(pid, "cmdline"))
		if err == nil && coreProbe(cmd) {
			continue
		}
		// A process exiting between reads can leave an empty cmdline.
		if len(cmd) == 0 {
			if _, err := os.Stat(exe); errors.Is(err, os.ErrNotExist) {
				continue
			}
		}
		return errors.New("sing-box is running outside its service")
	}
	return nil
}

// Only ignore the exact read-only commands used by the platform adapter.
func coreProbe(cmd []byte) bool {
	args := strings.Split(string(cmd), "\x00")
	if len(args) < 3 || args[0] != platform.Binary || args[len(args)-1] != "" {
		return false
	}
	return len(args) == 3 && args[1] == "version" ||
		len(args) == 7 && args[1] == "check" && args[2] == "-c" && args[3] != "" && args[4] == "-D" && args[5] != ""
}

func coreClient(ctx context.Context, version string, accelerate, preview bool) (*corefetch.Client, error) {
	arch, err := platform.Arch(ctx)
	if err != nil {
		return nil, fmt.Errorf("could not read the sing-box package architecture: %w", err)
	}
	return corefetch.New(corefetch.Options{
		Platform: platform.ID, Arch: arch, Version: version, Preview: preview, Accelerate: accelerate,
	})
}

func coreLatest(ctx context.Context, preview bool) (corefetch.Asset, error) {
	client, err := coreClient(ctx, "", false, preview)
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

func fetchCore(ctx context.Context, directory, current string, job *updateState) (corefetch.Asset, string, error) {
	client, err := coreClient(ctx, job.Version, job.Accelerate, job.Preview)
	if err != nil {
		return corefetch.Asset{}, "", err
	}
	defer client.Close()
	asset, err := client.Resolve(ctx)
	if err != nil {
		return corefetch.Asset{}, "", err
	}
	job.Version = asset.Version
	if current != "" && corefetch.Compare(asset.Version, current) <= 0 {
		job.State = "latest"
		return asset, "", nil
	}
	if err := diskSpace(directory, asset.Size); err != nil {
		return corefetch.Asset{}, "", err
	}
	path := filepath.Join(directory, asset.Name)
	var progress io.Writer
	if job.ID != "" {
		if err := setUpdate("core", *job); err != nil {
			return corefetch.Asset{}, "", err
		}
		progress = downloadReporter("core", job.ID, asset.Size)
	}
	if err := client.Download(ctx, asset, path, progress); err != nil {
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

func InstallCore(ctx context.Context, accelerate, preview, upgrade bool) error {
	lock, err := Lock()
	if err != nil {
		return err
	}
	defer change.Notify(change.State)
	defer lock.Close()
	if err := CheckMaintenance(); err != nil {
		return err
	}
	core, err := platform.Read(ctx)
	if err != nil {
		return err
	}
	if !canInstallCore(core) {
		return errors.New("installed sing-box version could not be verified")
	}
	if !upgrade && core.Package {
		return nil
	}
	return installCorePackage(ctx, core, &updateState{Accelerate: accelerate, Preview: preview})
}

func UninstallCore(ctx context.Context, accelerate bool) error {
	lock, err := Lock()
	if err != nil {
		return err
	}
	defer change.Notify(change.State)
	defer lock.Close()
	if err := CheckMaintenance(); err != nil {
		return err
	}
	return uninstallCoreLocked(ctx, accelerate)
}

func uninstallCoreLocked(ctx context.Context, accelerate bool) (result error) {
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
	if !core.Package || core.Version == "" {
		return errors.New("sing-box is not a recognized system package")
	}
	if err := checkCoreProcess(core); err != nil {
		return err
	}
	directory, err := os.MkdirTemp(StateDir, "core-remove-")
	if err != nil {
		return err
	}
	defer func() {
		if !fileExists(corePending) {
			result = errors.Join(result, os.RemoveAll(directory))
		}
	}()
	config, err := readConfig(core.Config)
	if err != nil {
		return err
	}
	undo, err := backupCore(ctx, core, state, config, directory, filepath.Join(directory, "extracted"), accelerate)
	if err != nil {
		return err
	}
	if err := store.WriteJSON(corePending, undo); err != nil {
		return err
	}
	defer func() {
		if result != nil {
			rollback, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
			defer cancel()
			result = errors.Join(result, recoverCore(rollback))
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
	if err := restoreCoreConfiguration(core.Config, config); err != nil {
		return err
	}
	state.ProfileRequired = state.needsConfiguration()
	state.Managed = false
	if err := saveState(state); err != nil {
		return err
	}
	if err := restoreFile(coreCache, nil); err != nil {
		return err
	}
	job := readUpdate("core")
	if err := setUpdate("core", updateState{State: "idle", Accelerate: job.Accelerate, Preview: job.Preview}); err != nil {
		return err
	}
	return os.Remove(corePending)
}

func installCorePackage(ctx context.Context, core platform.Core, job *updateState) (result error) {
	if core.Version != "" && job.Version != "" && corefetch.Compare(job.Version, core.Version) <= 0 {
		job.State = "latest"
		return nil
	}
	state, err := readState()
	if err != nil {
		return err
	}
	directory, err := os.MkdirTemp(StateDir, "core-update-")
	if err != nil {
		return err
	}
	defer func() {
		if !fileExists(corePending) {
			result = errors.Join(result, os.RemoveAll(directory))
		}
	}()
	asset, candidate, err := fetchCore(ctx, directory, core.Version, job)
	if err != nil {
		return err
	}
	if job.State == "latest" {
		return nil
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
	undo, err := backupCore(ctx, core, state, config, directory, extraction, job.Accelerate)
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
	if core.Version != "" {
		current, err := platform.Read(ctx)
		if err != nil || current != core {
			return errors.New("sing-box changed during update preparation")
		}
		if err := checkCoreProcess(core); err != nil {
			return err
		}
	}
	if err := job.beginInstall(ctx, "core"); err != nil {
		return err
	}
	undo.NewOrigin = !fileExists(coreOriginPath)
	if err := store.WriteJSON(corePending, undo); err != nil {
		return err
	}
	defer func() {
		if result != nil {
			rollback, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
			defer cancel()
			result = errors.Join(result, recoverCore(rollback))
		}
	}()
	if undo.NewOrigin {
		if err := store.WriteJSON(coreOriginPath, captureOrigin(core.Config, config)); err != nil {
			return err
		}
	}
	if config == nil {
		if err := store.Write(core.Config, []byte(defaultCoreConfig), 0o600); err != nil {
			return err
		}
	}
	if core.Version != "" && core.Fallback {
		if core.Running {
			if err := platform.Action(ctx, "stop"); err != nil {
				return err
			}
			if err := platform.Wait(ctx, false); err != nil {
				return err
			}
		}
		if err := platform.Action(ctx, "disable"); err != nil {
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
	if undo.UCI != nil {
		if err := store.Replace(openwrt.UCI, undo.UCI); err != nil {
			return err
		}
	}
	installed, err := platform.Read(ctx)
	if err != nil || installed.Version != actual {
		return errors.New("installed core version does not match the candidate")
	}
	if core.Version != "" && (installed.Config != core.Config || installed.WorkDir != core.WorkDir) {
		return errors.New("the new service does not preserve the existing configuration paths")
	}
	if config != nil {
		installedConfig, err := readConfig(core.Config)
		if err != nil {
			return err
		}
		if configDigest(config) != configDigest(installedConfig) {
			if err := restoreFile(core.Config, config); err != nil {
				return err
			}
		}
	}
	restore, delayed := core, undo.Delayed
	if core.Version == "" {
		restore.Boot, restore.Running, delayed = false, false, false
		hasConfig := state.ActiveProfileID != "" && config != nil && configDigest(config) == state.Hash ||
			state.ActiveProfileID == "" && externalConfig(core.Config, config)
		if boot := reinstalledCoreBoot(&state, hasConfig); boot != nil {
			restore.Boot, delayed = boot.Enabled, boot.Enabled && boot.Delayed
		}
	}
	if err := restoreCoreService(ctx, restore, delayed); err != nil {
		return err
	}
	state.Managed = true
	if err := saveState(state); err != nil {
		return err
	}
	if err := restoreFile(coreCache, nil); err != nil {
		return err
	}
	return os.Remove(corePending)
}

func reinstalledCoreBoot(state *State, hasConfig bool) *configurationBoot {
	if state.Boot == nil {
		enabled := true
		state.Boot, state.Delayed = &enabled, true
	}
	if !hasConfig || state.needsConfiguration() {
		state.ProfileRequired = state.Hash == ""
		return nil
	}
	return &configurationBoot{Enabled: *state.Boot, Delayed: state.Delayed}
}

func restoreCoreService(ctx context.Context, core platform.Core, delayed bool) error {
	action := "stop"
	if core.Running {
		action = "restart"
	}
	if err := platform.Action(ctx, action); err != nil {
		return err
	}
	if err := platform.Wait(ctx, core.Running); err != nil {
		return err
	}
	return platform.SetBoot(ctx, core.Boot || delayed, delayed)
}

func backupCore(ctx context.Context, core platform.Core, state State, config []byte, directory, extraction string, accelerate bool) (coreUndo, error) {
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
		if core.Package {
			undo.Previous, err = previousCore(ctx, core.Version, accelerate, directory, extraction)
			return undo, err
		}
		undo.Standalone = filepath.Join(directory, "sing-box")
		if err := backupExecutable(platform.Binary, undo.Standalone); err != nil {
			return undo, err
		}
		if !platform.Debian() && !core.Fallback {
			undo.InitScript, err = os.ReadFile(openwrt.Init)
		}
		return undo, err
	}
	return undo, nil
}

func backupExecutable(source, target string) error {
	info, err := os.Lstat(source)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Sys().(*syscall.Stat_t).Uid != 0 {
		return errors.New("standalone sing-box is not a regular root-owned executable")
	}
	return store.CopyFile(source, target, info.Mode().Perm())
}

func previousCore(ctx context.Context, version string, accelerate bool, directory, extraction string) (string, error) {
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
	previous := filepath.Join(directory, "rollback")
	if err := os.Mkdir(previous, 0o700); err != nil {
		return "", err
	}
	if file := nativeRollbackPackage(ctx, previous, matches, extraction); file != "" {
		return file, nil
	}
	_, file, err := fetchCore(ctx, previous, "", &updateState{Version: version, Accelerate: accelerate, Preview: true})
	if err != nil {
		return "", fmt.Errorf("verified rollback package is unavailable: %w", err)
	}
	if !matches(file) {
		return "", errors.New("rollback package does not match the installed sing-box binary")
	}
	return file, os.RemoveAll(extraction)
}

func nativeRollbackPackage(ctx context.Context, directory string, matches func(string) bool, extraction string) string {
	var candidates []string
	if platform.Debian() {
		version, err := platform.Run(ctx, "/usr/bin/dpkg-query", "-W", "-f=$"+"{Version}", "sing-box")
		arch, archErr := platform.Arch(ctx)
		if err != nil || archErr != nil {
			return ""
		}
		name := "sing-box_" + strings.ReplaceAll(string(version), ":", "%3a") + "_" + arch + ".deb"
		candidate := filepath.Join(directory, name)
		cached := filepath.Join("/var/cache/apt/archives", name)
		if err := store.CopyFile(cached, candidate, 0o600); err == nil {
			candidates = append(candidates, candidate)
		} else {
			// APT authenticates downloads against its configured repository metadata.
			download, cancel := context.WithTimeout(ctx, 35*time.Second)
			defer cancel()
			cmd := exec.CommandContext(download, "/usr/bin/apt-get", "download", "sing-box="+string(version))
			cmd.Dir = directory
			if err := cmd.Run(); err == nil {
				candidates = append(candidates, candidate)
			}
		}
	} else {
		installed, err := platform.Run(ctx, "/usr/bin/apk", "list", "--installed", "sing-box")
		fields := strings.Fields(string(installed))
		if err != nil || len(fields) == 0 || !strings.HasPrefix(fields[0], "sing-box-") {
			return ""
		}
		name := fields[0]
		if apk(ctx, "fetch", "--output", directory, "sing-box="+strings.TrimPrefix(name, "sing-box-")) == nil {
			candidates = append(candidates, filepath.Join(directory, name+".apk"))
		}
	}
	for _, file := range candidates {
		valid := matches(file)
		if os.RemoveAll(extraction) != nil {
			return ""
		}
		if valid {
			return file
		}
	}
	return ""
}

func restoreCoreConfiguration(path string, content []byte) error {
	dir := filepath.Dir(path)
	if !filepath.IsAbs(dir) {
		return errors.New("configuration directory must be absolute")
	}
	ancestor := dir
	for {
		_, err := os.Lstat(ancestor)
		if err == nil {
			break
		}
		if !errors.Is(err, os.ErrNotExist) || filepath.Dir(ancestor) == ancestor {
			return err
		}
		ancestor = filepath.Dir(ancestor)
	}
	if ancestor != dir {
		if err := safeConfigDirectory(ancestor); err != nil {
			return err
		}
		if content == nil {
			return nil
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	if err := safeConfig(path); err != nil {
		return err
	}
	return restoreFile(path, content)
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
	} else if platform.Debian() || platform.Installed(ctx, "sing-box") {
		if err := removePackage(ctx, "sing-box"); err != nil {
			return err
		}
	}
	if undo.Standalone != "" {
		if err := backupExecutable(undo.Standalone, platform.Binary); err != nil {
			return err
		}
		if undo.InitScript != nil {
			if err := store.Write(openwrt.Init, undo.InitScript, 0o755); err != nil {
				return err
			}
		}
	}
	if err := restoreCoreConfiguration(undo.Core.Config, undo.Config); err != nil {
		return err
	}
	if !platform.Debian() {
		if err := restoreFile(openwrt.UCI, undo.UCI); err != nil {
			return err
		}
	}
	if undo.Previous != "" || undo.Standalone != "" {
		if err := restoreCoreService(ctx, undo.Core, undo.Delayed); err != nil {
			return err
		}
	}
	if err := saveState(undo.State); err != nil {
		return err
	}
	if undo.NewOrigin {
		if err := restoreFile(coreOriginPath, nil); err != nil {
			return err
		}
	}
	if err := os.Remove(corePending); err != nil {
		return err
	}
	return os.RemoveAll(undo.Directory)
}
