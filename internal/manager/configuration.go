package manager

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/Leovikii/sing-man/internal/configuration"
	"github.com/Leovikii/sing-man/internal/platform"
	"github.com/Leovikii/sing-man/internal/store"
)

var configTransaction = StateDir + "/configuration.pending"

type profileCache struct {
	Raw []byte `json:"raw"`
}

type configurationUndo struct {
	Config    string
	Content   []byte
	Old       profileCache
	State     State
	Running   bool
	ProfileID string             `json:",omitempty"`
	Boot      *configurationBoot `json:",omitempty"`
}

type configurationBoot struct {
	Enabled bool
	Delayed bool
}

func (m Manager) configuration(w http.ResponseWriter, r *http.Request) {
	state, err := readState()
	if err != nil {
		http.Error(w, "configuration preview unavailable", http.StatusServiceUnavailable)
		return
	}
	id := r.URL.Query().Get("profileId")
	if _, index := state.profile(id); index < 0 {
		reply(w, nil)
		return
	}
	data, err := ProfileContent(id)
	if err != nil {
		http.Error(w, "configuration preview unavailable", http.StatusServiceUnavailable)
		return
	}
	if data == nil {
		reply(w, nil)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	reply(w, configuration.ProfileView(data, r.URL.Query().Get("preview") == "1"))
}

func configDigest(data []byte) string { return configuration.Digest(data) }

func safeConfig(path string) error {
	if err := safeConfigDirectory(filepath.Dir(path)); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > configuration.MaxSize || info.Mode().Perm()&0o022 != 0 ||
		info.Sys().(*syscall.Stat_t).Uid != 0 {
		return errors.New("unsafe active configuration file")
	}
	return nil
}

func safeConfigDirectory(dir string) error {
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil || !filepath.IsAbs(dir) || resolved != dir {
		return errors.New("configuration directory is unavailable or symlinked")
	}
	for ; dir != "/"; dir = filepath.Dir(dir) {
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() || info.Mode().Perm()&0o022 != 0 || info.Sys().(*syscall.Stat_t).Uid != 0 {
			return errors.New("configuration directory must be controlled by root")
		}
	}
	return nil
}

func readConfig(path string) ([]byte, error) {
	if err := safeConfig(path); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	return data, err
}

func (m Manager) applyConfiguration(ctx context.Context, state State, core platform.Core, input command, id string, replacement *profile) error {
	target, index := state.profile(id)
	if replacement != nil {
		target = *replacement
	} else if index < 0 {
		return errors.New("select a profile first")
	}
	old, err := readConfig(core.Config)
	if err != nil {
		return err
	}
	if state.Hash != "" && state.Hash != configDigest(old) {
		return configuration.Problem{Code: "changed", Detail: "active configuration was modified outside Sing Man"}
	}
	cached, err := input.targetCache(id)
	if err != nil {
		return err
	}
	next := cached
	if replacement != nil && replacement.Raw != nil {
		next.Raw = replacement.Raw
	}
	if next.Raw == nil {
		return configuration.Problem{Code: "unreadable", Detail: "configuration file is missing"}
	}
	web := WebUIEnabled()
	target.Raw = next.Raw
	if err := target.PreparePlatform(false); err != nil {
		return err
	}
	next.Raw = target.Raw
	allowOverrides := state.Overrides && web
	if slices.Contains([]string{"mode", "setLogLevel"}, input.Kind) && !allowOverrides {
		return errors.New("configuration overrides are disabled")
	}
	if input.Kind == "mode" {
		if !slices.Contains([]string{"all", "config"}, input.Value) || cached.Raw == nil {
			return errors.New("configuration does not support changing the port scope")
		}
		if _, err := configuration.WithoutPortLimits(cached.Raw, false); err != nil && (input.Value == "all" || !target.AllPorts) {
			return errors.New("configuration does not support changing the port scope")
		}
		target.AllPorts = input.Value == "all"
	}
	if input.Kind == "setLogLevel" {
		if !slices.Contains([]string{"", "trace", "debug", "info", "warn", "error", "fatal", "panic"}, input.Value) {
			return errors.New("invalid sing-box log level")
		}
		target.LogLevel = input.Value
	}
	logLevel := ""
	if allowOverrides {
		logLevel = target.LogLevel
	}
	candidate, err := prepareConfiguration(ctx, core, next.Raw, allowOverrides && target.AllPorts, logLevel, web)
	if err != nil {
		return err
	}
	current, err := readConfig(core.Config)
	if err != nil || configDigest(current) != configDigest(old) {
		return configuration.Problem{Code: "changed", Detail: "active configuration changed while preparing the update"}
	}
	if current, err := ProfileContent(id); err != nil || !bytes.Equal(current, cached.Raw) {
		return configuration.Problem{Code: "changed", Detail: "profile changed while preparing the update"}
	}
	if !fileExists(coreOriginPath) {
		if err := store.WriteJSON(coreOriginPath, captureOrigin(core.Config, old)); err != nil {
			return err
		}
	}
	undo := configurationUndo{Config: core.Config, Content: old, Old: cached, State: state, Running: core.Running, ProfileID: id}
	var boot *configurationBoot
	if state.needsConfiguration() && state.Boot != nil && *state.Boot {
		boot = &configurationBoot{Enabled: true, Delayed: state.Delayed}
	}
	target.Raw = nil
	state.Profiles = slices.Clone(state.Profiles)
	if index < 0 {
		state.Profiles = append(state.Profiles, target)
	} else {
		state.Profiles[index] = target
	}
	state.ActiveProfileID = id
	state.Hash = configDigest(candidate)
	state.ProfileHash = configDigest(next.Raw)
	state.ProfileRequired = false
	if err := replaceConfiguration(ctx, core, undo, candidate, &next, state, boot); err != nil {
		return fmt.Errorf("could not apply the configuration: %w", err)
	}
	return nil
}

func prepareConfiguration(ctx context.Context, core platform.Core, raw []byte, allPorts bool, logLevel string, web bool) ([]byte, error) {
	candidate := raw
	var err error
	if allPorts {
		candidate, err = configuration.WithoutPortLimits(candidate, false)
		if err != nil {
			return nil, errors.New("the configuration no longer supports all ports. Turn off the override first")
		}
	}
	candidate, err = configuration.ApplyLogLevel(candidate, logLevel)
	if err != nil {
		return nil, err
	}
	if web {
		candidate, _, _, err = configuration.PrepareDashboard(candidate)
		if err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(StateDir, 0o750); err != nil {
		return nil, err
	}
	file, err := os.CreateTemp(StateDir, ".sing-man-candidate-")
	if err != nil {
		return nil, err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(candidate)
	closeErr := file.Close()
	if err := errors.Join(err, closeErr); err != nil {
		return nil, err
	}
	if err := platform.Check(ctx, platform.Binary, file.Name(), core.WorkDir); err != nil {
		return nil, err
	}
	return candidate, nil
}

type OverrideSettings struct {
	Enabled, Ports, Logs, AllPorts bool
	LogLevel                       string
}

func ReadOverrideSettings(ctx context.Context) (result OverrideSettings, err error) {
	if !WebUIEnabled() {
		return result, nil
	}
	state, err := readState()
	result.Enabled = state.Overrides
	if err != nil || !state.Overrides {
		return result, err
	}
	core, err := platform.Read(ctx)
	if err != nil {
		return result, err
	}
	return state.OverrideSettings(core)
}

func (state State) OverrideSettings(core platform.Core) (OverrideSettings, error) {
	result := OverrideSettings{Enabled: state.Overrides}
	if !state.Overrides || core.Version == "" {
		return result, nil
	}
	current, err := readConfig(core.Config)
	if err != nil || state.Hash != configDigest(current) {
		return result, err
	}
	active, _ := state.profile(state.ActiveProfileID)
	cache, err := loadProfileCache(active.ID)
	if err != nil || cache.Raw == nil {
		return result, err
	}
	result.Ports, result.Logs = configuration.LinuxOverrides(cache.Raw)
	result.AllPorts, result.LogLevel = active.AllPorts, active.LogLevel
	return result, nil
}

// SetOverridesLocked requires the caller to hold the device lock.
func SetOverridesLocked(ctx context.Context, enabled bool) error {
	if !WebUIEnabled() {
		return errors.New("enable the WebUI before enabling configuration overrides")
	}
	return applyOverridesLocked(ctx, enabled, true)
}

// ApplyWebUIModeLocked reconciles the runtime config without changing the user's preference.
func ApplyWebUIModeLocked(ctx context.Context, webUI bool) error {
	return applyOverridesLocked(ctx, webUI, false)
}

func applyOverridesLocked(ctx context.Context, enabled, savePreference bool) error {
	previous, err := readState()
	if err != nil || (savePreference && previous.Overrides == enabled) {
		return err
	}
	next := previous
	if savePreference {
		next.Overrides = enabled
	}
	active, _ := previous.profile(previous.ActiveProfileID)
	if active.ID == "" || previous.Hash == "" || savePreference && !active.AllPorts && active.LogLevel == "" {
		if !savePreference {
			return nil
		}
		return saveState(next)
	}
	core, err := platform.Read(ctx)
	if err != nil {
		return err
	}
	if core.Version == "" && !core.Package && !fileExists(platform.Binary) {
		if savePreference {
			return saveState(next)
		}
		return nil
	}
	old, err := readConfig(core.Config)
	if err != nil {
		return err
	}
	if previous.Hash != configDigest(old) {
		if !savePreference && !enabled {
			return nil
		}
		return configuration.Problem{Code: "changed", Detail: "active configuration was modified outside Sing Man"}
	}
	cache, err := loadProfileCache(active.ID)
	if err != nil {
		return err
	}
	if cache.Raw == nil {
		return errors.New("original configuration unavailable")
	}
	if configDigest(cache.Raw) != previous.ProfileHash {
		return errors.New("configuration changed outside Sing Man; select it again to validate it")
	}
	web := enabled
	if savePreference {
		web = WebUIEnabled()
	}
	enabled = web && next.Overrides
	level := ""
	if enabled {
		level = active.LogLevel
	}
	active.Raw = cache.Raw
	if err := active.PreparePlatform(false); err != nil {
		return err
	}
	candidate, err := prepareConfiguration(ctx, core, active.Raw, enabled && active.AllPorts, level, web)
	if err != nil {
		return err
	}
	next.Hash = configDigest(candidate)
	if next.Hash == previous.Hash && !savePreference {
		return nil
	}
	undo := configurationUndo{Config: core.Config, Content: old, State: previous, Old: cache, Running: core.Running, ProfileID: active.ID}
	return replaceConfiguration(ctx, core, undo, candidate, nil, next, nil)
}

func removeActiveConfiguration(ctx context.Context, core platform.Core, before, after State, cache profileCache) error {
	old, err := readConfig(core.Config)
	if err != nil {
		return err
	}
	undo, boot, err := prepareConfigurationRemoval(core, before, old)
	if err != nil {
		return err
	}
	undo.ProfileID, undo.Old = before.ActiveProfileID, cache
	return replaceConfiguration(ctx, core, undo, nil, &profileCache{}, after, boot)
}

func prepareConfigurationRemoval(core platform.Core, before State, old []byte) (configurationUndo, *configurationBoot, error) {
	if before.Hash != "" && before.Hash != configDigest(old) {
		return configurationUndo{}, nil, configuration.Problem{Code: "changed", Detail: "active configuration was modified outside Sing Man"}
	}
	undo := configurationUndo{Config: core.Config, Content: old, State: before}
	var boot *configurationBoot
	if core.Version != "" {
		boot = &configurationBoot{}
	}
	return undo, boot, nil
}

func replaceConfiguration(ctx context.Context, core platform.Core, undo configurationUndo, data []byte, cache *profileCache, state State, boot *configurationBoot) (result error) {
	if boot != nil {
		delayed, err := platform.CoreBootDelayed(ctx)
		if err != nil {
			return err
		}
		undo.Boot = &configurationBoot{Enabled: core.Boot || delayed, Delayed: delayed}
	}
	if err := os.MkdirAll(StateDir, 0750); err != nil {
		return err
	}
	if err := store.WriteJSON(configTransaction, undo); err != nil {
		return err
	}
	defer func() {
		if result != nil {
			result = errors.Join(result, recoverConfiguration(context.WithoutCancel(ctx)))
		}
	}()
	if boot != nil && !boot.Enabled {
		if err := platform.SetBoot(ctx, false, false); err != nil {
			return err
		}
	}
	if err := commitConfiguration(ctx, core.Config, data, core.Running, undo.ProfileID, cache, state); err != nil {
		return err
	}
	if boot != nil && boot.Enabled {
		if err := platform.SetBoot(ctx, true, boot.Delayed); err != nil {
			return err
		}
	}
	return os.Remove(configTransaction)
}

func commitConfiguration(ctx context.Context, path string, data []byte, running bool, id string, cache *profileCache, state State) error {
	if data == nil {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	} else if err := store.Write(path, data, 0600); err != nil {
		return err
	}
	if running {
		pid, err := platform.Status(ctx)
		if err != nil {
			return err
		}
		if err := runCore(ctx, "restart", data, pid); err != nil {
			return err
		}
	}
	if cache != nil {
		if err := saveProfileCache(id, *cache); err != nil {
			return err
		}
	}
	return saveState(state)
}

func recoverConfiguration(ctx context.Context) error {
	undo, err := store.Read[configurationUndo](configTransaction)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if undo.Config == "" {
		if err := commitProfileCache(undo.ProfileID, undo.Old, undo.State); err != nil {
			return err
		}
		return os.Remove(configTransaction)
	}
	current, _, err := platform.ConfigPaths(ctx)
	if err != nil || current != undo.Config {
		return errors.New("configuration path changed")
	}
	if err := safeConfig(undo.Config); err != nil {
		return err
	}
	var cache *profileCache
	if undo.ProfileID != "" {
		cache = &undo.Old
	}
	if err := commitConfiguration(ctx, undo.Config, undo.Content, undo.Running, undo.ProfileID, cache, undo.State); err != nil {
		return err
	}
	boot := undo.Boot
	if boot != nil {
		if err := platform.SetBoot(ctx, boot.Enabled, boot.Delayed); err != nil {
			return err
		}
	}
	return os.Remove(configTransaction)
}

// Set once at worker startup, before serving requests. CLI processes recover inline.
func Recover() error {
	lock, err := Lock()
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := CheckMaintenance(); err != nil {
		if IsBusy(err) {
			return nil
		}
		return err
	}
	return cleanUpdateFiles(StateDir)
}

func recoverPending(ctx context.Context) error {
	if fileExists(corePending) {
		if err := recoverCore(ctx); err != nil {
			return err
		}
		for _, target := range []string{"core", "remove-core"} {
			if job := readUpdate(target); job.State == "updating" {
				job.State, job.Error, job.Progress = "installError", "Interrupted kernel update", 0
				if err := setUpdate(target, job); err != nil {
					return err
				}
			}
		}
		_ = os.Remove(progressPath("core"))
	}
	if fileExists(configTransaction) {
		return recoverConfiguration(ctx)
	}
	return nil
}

// Called with the device lock held. Never remove the files of a pending update.
func cleanUpdateFiles(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, target := range []string{"app", "core"} {
		if _, err := os.Stat(filepath.Join(dir, target+".pending")); !errors.Is(err, os.ErrNotExist) {
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() && (strings.HasPrefix(name, target+"-update-") || (target == "core" && strings.HasPrefix(name, "core-remove-"))) {
				if err := os.RemoveAll(filepath.Join(dir, name)); err != nil {
					return err
				}
			}
		}
	}
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasPrefix(entry.Name(), "cancel-") {
			if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}
