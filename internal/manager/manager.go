package manager

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/Leovikii/sing-man/internal/change"
	"github.com/Leovikii/sing-man/internal/configuration"
	"github.com/Leovikii/sing-man/internal/dashboard"
	"github.com/Leovikii/sing-man/internal/platform"
)

var lockPath = "/var/lock/sm-manager.lock"

var ConfigDir = "/etc/sing-man"

var StateDir = platform.StateDir()

const RunDir = change.Dir
const Socket = RunDir + "/worker.sock"
const bootCancelled = RunDir + "/skip-core-boot"

type Preferences = configuration.Preferences

type State struct {
	Schema          int       `json:"schemaVersion"`
	Hash            string    `json:"hash"`
	ProfileHash     string    `json:"profileHash,omitempty"`
	Delayed         bool      `json:"delayed,omitempty"`
	Boot            *bool     `json:"boot,omitempty"`
	Managed         bool      `json:"managed"` // The installed package has been verified by Sing Man.
	Profiles        []profile `json:"profiles,omitempty"`
	ActiveProfileID string    `json:"activeProfileId,omitempty"`
	ProfileRequired bool      `json:"profileRequired,omitempty"`
	Overrides       bool      `json:"overrides"`
}

func (state State) Startup(nativeBoot, helperEnabled bool) (enabled, delayed bool) {
	if state.needsConfiguration() && state.Boot != nil {
		return *state.Boot, state.Delayed
	}
	return nativeBoot || helperEnabled, helperEnabled || (!nativeBoot && state.Delayed)
}

func (state State) startupDelayForChange(nativeBoot, helperEnabled, enabled bool, requested *bool) bool {
	if requested != nil {
		return *requested
	}
	wasEnabled, delay := state.Startup(nativeBoot, helperEnabled)
	if enabled && !wasEnabled {
		return true
	}
	return delay
}

type CLIMode struct {
	WebUI bool   `json:"webUI"`
	Bind  string `json:"bind,omitempty"`
}

func WebUIEnabled() bool {
	mode, err := ReadCLIMode()
	return err == nil && mode.WebUI
}

func OverridesEnabled() (bool, error) {
	state, err := readState()
	return state.Overrides, err
}

type Manager struct {
	previews     *configuration.PreviewCache
	Version      string
	Defaults     Preferences
	dashboard    *dashboard.Wait
	panelTargets *panelTargetCache
	overrides    *overrideCache
}

type Command struct {
	PreviewDigest    string `json:"previewDigest"`
	previews         *configuration.PreviewCache
	ExpectedVersion  string                         `json:"expectedVersion"`
	ExpectedProfile  *configuration.ProfileMetadata `json:"expectedProfile"`
	ExpectedRevision *string                        `json:"expectedRevision"`
	Kind             string                         `json:"kind"`
	ID               string                         `json:"id"`
	Name             string                         `json:"name"`
	RequestID        string                         `json:"requestId"`
	Address          string                         `json:"address"`
	Value            string                         `json:"value"`
	Target           string                         `json:"target"`
	Background       bool                           `json:"background"`
	CorePreview      *bool                          `json:"corePreview"`
	Accelerate       *bool                          `json:"accelerate"`
	Raw              []byte                         `json:"-"`
	Source           string                         `json:"source"`
	Content          string                         `json:"content"`
	prepared         *configuration.ProfileChange
	base             profile
	baseDigest       string
	Settings         struct {
		Autostart *bool `json:"autostart"`
		Delay     *bool `json:"startupDelay"`
	} `json:"settings"`
}

type command = Command

var errBusy = errors.New("another operation is in progress")

func IsBusy(err error) bool { return errors.Is(err, errBusy) }

func Logs(ctx context.Context) []string {
	lines := platform.Logs(ctx)
	for i, line := range lines {
		lines[i] = configuration.PublicLog(line)
	}
	return lines
}

func readStateFile(path string) (State, error) {
	state := State{Overrides: true}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return State{Schema: 1, Overrides: true}, nil
	}
	if err == nil {
		err = json.Unmarshal(data, &state)
	}
	if err == nil && state.Schema != 1 {
		return State{}, errors.New("unsupported manager settings version")
	}
	return state, err
}

// Lock serializes mutations and resolves interrupted transactions before reuse.
func Lock() (*os.File, error) {
	file, err := lockDevice()
	if err != nil {
		return nil, err
	}
	if fileExists(appPending) && dispatchAppRecovery != nil {
		file.Close()
		if err := dispatchAppRecovery(); err != nil {
			return nil, err
		}
		return nil, errBusy
	}
	if err := recoverPending(context.Background()); err != nil {
		file.Close()
		return nil, err
	}
	return file, nil
}

func lockDevice() (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o755); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errBusy
		}
		return nil, err
	}
	return file, nil
}

func (m Manager) Handler() http.Handler {
	m.dashboard = &dashboard.Wait{}
	m.panelTargets = &panelTargetCache{}
	m.overrides = &overrideCache{}
	routes := http.NewServeMux()
	routes.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		if _, err := readState(); err != nil {
			http.Error(w, "state unavailable", http.StatusServiceUnavailable)
			return
		}
		reply(w, map[string]string{"version": m.Version})
	})
	routes.HandleFunc("GET /snapshot", m.read)
	routes.HandleFunc("GET /preferences", m.readPreferences)
	routes.HandleFunc("PUT /preferences", m.savePreferences)
	routes.HandleFunc("GET /configuration", m.configuration)
	m.previews = &configuration.PreviewCache{}
	routes.HandleFunc("POST /configuration", func(w http.ResponseWriter, r *http.Request) {
		var input Command
		if !decode(w, r, &input, "invalid configuration preview") {
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		reply(w, m.previews.Preview(r.Context(), input.Source, input.Address, input.Content, false))
	})
	routes.HandleFunc("POST /commands", m.execute)
	routes.HandleFunc("GET /jobs/{id}", m.job)
	routes.HandleFunc("/", m.proxyDashboard)
	return routes
}

func reply(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(value)
}

func (m Manager) read(w http.ResponseWriter, r *http.Request) {
	m.snapshot(w, r.Context(), nil)
}

func (m Manager) snapshot(w http.ResponseWriter, ctx context.Context, problem error) {
	// Never acknowledge a change that arrived while the snapshot was being built.
	revision := change.Revision(RunDir)
	cfg, err := configuration.ReadSettings(SettingsPath)
	var state State
	if err == nil {
		state, err = readStateWithSettings(cfg)
	}
	if err != nil {
		http.Error(w, "manager state unavailable", http.StatusServiceUnavailable)
		return
	}
	core, err := platform.Read(ctx)
	canStart := err == nil && core.Version != "" && state.CanStart(core.Config)
	status := "stopped"
	switch {
	case err != nil:
		status = "unavailable"
	case core.Version == "":
		status = "coreMissing"
	case core.Running:
		status = "running"
	case !canStart:
		status = "configMissing"
	}
	coreLogs := Logs(ctx)
	logs := snapshotLogs(coreLogs)
	settings := map[string]bool{"accelerate": cfg.Updates.Accelerate}
	if err == nil && core.Version != "" {
		delay, delayErr := platform.CoreBootDelayed(ctx)
		if delayErr == nil {
			settings["autostart"], settings["startupDelay"] = state.Startup(core.Boot, delay)
		}
	}
	externalEdit := false
	var data []byte
	if (state.Hash != "" || core.PID != 0) && core.Version != "" && err == nil {
		var readErr error
		data, readErr = readConfig(core.Config)
		if state.Hash != "" && readErr == nil {
			externalEdit = state.Hash != configDigest(data)
		}
	}
	profiles := state.Profiles
	if profiles == nil {
		profiles = []profile{}
	}
	active, _ := state.profile(state.ActiveProfileID)
	cache, _ := loadProfileCache(active.ID)
	digest := configDigest(cache.Raw)
	if state.ProfileHash != "" && digest != state.ProfileHash {
		externalEdit = true
	}
	panelCore := core
	if err != nil || core.Version == "" {
		panelCore.PID = 0
	}
	panel := dashboardStatus(m.dashboard, ctx, panelCore, data, coreLogs)
	if core.Running && panel["state"] == "unavailable" && panel["reason"] == nil {
		if active.ID != "" && cache.Raw == nil {
			panel["reason"] = "unapplied"
		} else {
			panel["reason"] = "unconfigured"
		}
	}
	result := map[string]any{
		"revision":    revision,
		"directories": map[string]string{"data": ConfigDir, "work": core.WorkDir},
		"status":      status, "mode": nil, "profiles": profiles, "activeProfileId": nullable(active.ID), "appVersion": m.Version,
		"coreVersion": nullable(core.Version), "updatedAt": nullable(active.UpdatedAt), "logs": logs,
		"settings": settings, "inboundOverride": map[string]bool{"enabled": false, "editable": false},
		"canManageProfiles":         true,
		"canRestart":                canStart,
		"canRemoveCore":             err == nil && core.Version != "" && core.Package,
		"externalConfigurationEdit": externalEdit,
		"updates":                   m.updates(core, err == nil, &cfg),
		"dashboard":                 panel,
	}
	if task := readUpdate("remove-core"); task.State == "updating" {
		result["coreRemovalPending"] = true
	}
	if problem != nil {
		result["notice"] = map[string]any{"intent": "error", "message": map[string]string{"text": configuration.PublicLog(problem.Error())}}
	}
	if cfg.Linux != nil && cfg.Linux.WebUI {
		result["configOverrides"] = state.Overrides
		if state.Overrides && core.Version != "" && cache.Raw != nil && !externalEdit {
			ports, logs := m.overrides.available(active.ID, digest, cache.Raw)
			if ports {
				result["portOverride"] = active.AllPorts
			}
			if logs {
				result["logLevelOverride"] = active.LogLevel
			}
		}
	}
	reply(w, result)
}

type logMessage struct {
	Text string `json:"text"`
}

type logEntry struct {
	Time    string     `json:"time"`
	Level   string     `json:"level"`
	Message logMessage `json:"message"`
}

func snapshotLogs(lines []string) []logEntry {
	logs := make([]logEntry, 0, len(lines))
	for _, line := range lines {
		if line != "" {
			logs = append(logs, logEntry{Level: logLevel(line), Message: logMessage{Text: line}})
		}
	}
	return logs
}

func logLevel(line string) string {
	switch {
	case strings.Contains(line, "ERROR"), strings.Contains(line, "FATAL"), strings.Contains(line, "PANIC"):
		return "ERROR"
	case strings.Contains(line, "warn "), strings.Contains(line, "WARN"):
		return "WARN"
	case strings.Contains(line, "INFO"), strings.Contains(line, "DEBUG"), strings.Contains(line, "TRACE"):
		return "INFO"
	case strings.Contains(line, "err "):
		return "ERROR"
	default:
		return "INFO"
	}
}

func nullable(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func fileExists(name string) bool {
	info, err := os.Stat(name)
	return err == nil && info.Mode().IsRegular()
}

func (m Manager) readPreferences(w http.ResponseWriter, r *http.Request) {
	// Settings are atomically replaced. Readers must not contend with a concurrent save.
	cfg, err := configuration.ReadSettings(SettingsPath)
	prefs := cfg.Appearance
	if err != nil {
		http.Error(w, "preferences unavailable", http.StatusServiceUnavailable)
		return
	}
	reply(w, prefs)
}

func (m Manager) savePreferences(w http.ResponseWriter, r *http.Request) {
	var patch map[string]string
	if !decode(w, r, &patch, "invalid preferences") {
		return
	}
	if len(patch) == 0 {
		http.Error(w, "invalid preferences", http.StatusBadRequest)
		return
	}
	lock, err := Lock()
	if err != nil {
		http.Error(w, "preferences unavailable", http.StatusServiceUnavailable)
		return
	}
	defer lock.Close()
	cfg, err := configuration.ReadSettings(SettingsPath)
	if err != nil {
		http.Error(w, "preferences unavailable", http.StatusServiceUnavailable)
		return
	}
	prefs := cfg.Appearance
	for key, value := range patch {
		switch key {
		case "themeMode":
			prefs.Theme = value
		case "language":
			prefs.Language = value
		case "colorScheme":
			prefs.Color = value
		default:
			http.Error(w, "invalid preferences", http.StatusBadRequest)
			return
		}
	}
	if !prefs.Valid() {
		http.Error(w, "invalid preferences", http.StatusBadRequest)
		return
	}
	if err := saveAppearance(cfg, prefs); err != nil {
		http.Error(w, "preferences unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("X-Sing-Man-Renew", "1")
	reply(w, prefs)
}

func oneOf(value string, values ...string) bool {
	for _, item := range values {
		if value == item {
			return true
		}
	}
	return false
}

func decode(w http.ResponseWriter, r *http.Request, value any, invalidMessage string) bool {
	limit := int64(32 << 10)
	if _, ok := value.(*Command); ok {
		limit = 2*configuration.MaxSize + 32<<10
	}
	reader := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	reader.DisallowUnknownFields()
	err := reader.Decode(value)
	if err == nil {
		err = reader.Decode(new(json.RawMessage))
		if errors.Is(err, io.EOF) {
			return true
		}
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
	} else {
		http.Error(w, invalidMessage, http.StatusBadRequest)
	}
	return false
}

func (m Manager) execute(w http.ResponseWriter, r *http.Request) {
	var input command
	if !decode(w, r, &input, "invalid command") {
		return
	}
	if input.Background {
		if input.Kind != "checkUpdate" || input.Target != "app" {
			http.Error(w, "unsupported background command", http.StatusBadRequest)
			return
		}
		reply(w, map[string]bool{"refresh": m.backgroundAppUpdate(r.Context())})
		return
	}
	if input.Kind == "retry" {
		m.snapshot(w, r.Context(), nil)
		return
	}
	if input.Kind == "removeCore" {
		m.panelTargets.invalidate(nil)
		id, err := queueCoreRemoval()
		if err != nil {
			m.snapshot(w, r.Context(), err)
			return
		}
		w.Header().Set("X-Sing-Man-Renew", "1")
		reply(w, map[string]string{"jobId": id})
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 80*time.Second)
	defer cancel()
	err := m.run(ctx, input)
	if err != nil && input.Kind == "update" {
		id := input.ID
		if !configuration.ProfileID.MatchString(id) {
			id = "active"
		}
		log.Printf("configuration update (%s): %s", id, configuration.PublicLog(err.Error()))
	}
	if err == nil && input.Kind != "checkProfile" && input.Kind != "checkUpdate" {
		w.Header().Set("X-Sing-Man-Renew", "1")
	}
	m.snapshot(w, r.Context(), err)
}

func queueCoreRemoval() (string, error) {
	lock, err := Lock()
	if err != nil {
		return "", err
	}
	defer lock.Close()
	if err := reconcileQueuedUpdates(); err != nil {
		return "", err
	}
	if current := readUpdate("remove-core"); current.State == "updating" {
		return current.ID, nil
	}
	if err := CheckMaintenance(); err != nil {
		return "", err
	}
	if err := launchUpdate("remove-core", updateState{Accelerate: readUpdate("core").Accelerate}); err != nil {
		return "", err
	}
	return readUpdate("remove-core").ID, nil
}

func (m Manager) RunLocal(ctx context.Context, kind, value string) error {
	return m.RunCommand(ctx, Command{Kind: kind, Value: value})
}

func (m Manager) RunCommand(ctx context.Context, input Command) error {
	if os.Geteuid() != 0 {
		return errors.New("run this operation as root")
	}
	return m.run(ctx, input)
}

func (m Manager) ImportLocal(ctx context.Context, name, path string) error {
	return m.SaveLocal(ctx, Command{Name: name}, path)
}

func (m Manager) SaveLocal(ctx context.Context, input Command, path string) error {
	if os.Geteuid() != 0 {
		return errors.New("run this operation as root")
	}
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	defer file.Close()
	meta, err := file.Stat()
	if err != nil || !meta.Mode().IsRegular() || meta.Size() > configuration.MaxSize {
		return errors.New("configuration is not a supported regular file")
	}
	data, err := io.ReadAll(io.LimitReader(file, configuration.MaxSize+1))
	if err != nil || len(data) > configuration.MaxSize || !json.Valid(data) {
		return errors.New("configuration is not valid JSON")
	}
	return m.run(ctx, command{Kind: "saveProfile", ID: input.ID, ExpectedProfile: input.ExpectedProfile, Source: "local", Name: input.Name, Raw: data})
}

func (m Manager) run(ctx context.Context, input command) error {
	if input.Kind == "cancelDownload" {
		return cancelDownload(ctx, input.Target, input.ID)
	}
	if input.Kind == "removeCore" {
		return UninstallCore(ctx, readUpdate("core").Accelerate)
	}
	if input.Kind == "checkUpdate" {
		if !oneOf(input.Target, "app", "core") {
			return errors.New("unsupported update target")
		}
		if err := checkBeforeDownload(); err != nil {
			return err
		}
		return m.checkUpdate(ctx, input.Target, false)
	}
	if oneOf(input.Kind, "update", "saveProfile") {
		input.previews = m.previews
		if err := input.prepareSubscription(ctx); err != nil {
			return err
		}
	}
	lock, err := Lock()
	if err != nil {
		return err
	}
	defer change.Notify(change.State)
	defer lock.Close()
	if oneOf(input.Kind, "cleanDirectory", "start", "stop", "restart", "setConfigOverrides", "saveProfile", "selectProfile", "removeProfile", "update") ||
		input.Kind == "installUpdate" && input.Target == "core" {
		m.panelTargets.invalidate(nil)
		defer m.panelTargets.invalidate(nil)
	}
	return m.mutate(ctx, input)
}

func (input *Command) prepareSubscription(ctx context.Context) error {
	if err := checkBeforeDownload(); err != nil {
		return err
	}
	state, err := readState()
	if err != nil {
		return err
	}
	idx := state.profileIndex()
	id := input.ID
	if id == "" && input.Kind == "update" {
		id = idx.Active
	}
	previous, _ := idx.Find(id)
	request := input.profileRequest()
	if id != "" && (!request.RenameOnly(previous) || input.ExpectedRevision != nil) {
		raw, err := ProfileContent(id)
		if err != nil {
			return err
		}
		input.baseDigest = configuration.ProfileRevision(raw)
		if input.ExpectedRevision != nil && *input.ExpectedRevision != input.baseDigest {
			return errors.New("configuration changed outside Sing Man")
		}
	}
	if input.ID == "" && input.RequestID != "" && input.Source == "local" {
		if _, i := idx.Find(input.RequestID); i >= 0 {
			idx.Profiles = slices.Clone(idx.Profiles)
			idx.Profiles[i].Raw, err = ProfileContent(input.RequestID)
			if err != nil {
				return err
			}
		}
	}
	change, err := idx.Change(ctx, request, false, fileExists(platform.Binary), false)
	if err != nil {
		return err
	}
	input.base, _ = state.profile(change.Target.ID)
	input.prepared = &change
	return nil
}

func (m Manager) mutate(ctx context.Context, input command) error {
	if input.Kind == "installUpdate" {
		if !oneOf(input.Target, "app", "core") {
			return errors.New("unsupported update target")
		}
		current := readUpdate(input.Target)
		if input.ExpectedVersion != "" && (current.State != "available" || current.Version != input.ExpectedVersion ||
			input.Target == "core" && input.CorePreview != nil && *input.CorePreview != current.Preview) {
			return errors.New("the update changed before installation")
		}
		return startUpdate(input.Target, "")
	}
	if err := CheckMaintenance(); err != nil {
		return err
	}
	if input.Kind == "cleanDirectory" {
		return resetDirectory(ctx, input.Target)
	}
	if input.Kind == "setAccelerate" {
		if input.Accelerate == nil {
			return errors.New("download acceleration requires an on or off state")
		}
		return setUpdateOption("accelerate", *input.Accelerate)
	}
	if input.Kind == "setUpdatePreview" {
		if input.CorePreview == nil || !oneOf(input.Target, "app", "core") {
			return errors.New("invalid preview channel")
		}
		return setUpdateOption(input.Target, *input.CorePreview)
	}
	if input.Kind == "setConfigOverrides" {
		if !oneOf(input.Value, "on", "off") {
			return errors.New("invalid configuration override mode")
		}
		return SetOverridesLocked(ctx, input.Value == "on")
	}
	state, err := readState()
	if err != nil {
		return err
	}
	if input.prepared != nil {
		current, pos := state.profile(input.prepared.Target.ID)
		if !reflect.DeepEqual(input.base, current) {
			return errors.New("configuration changed while preparing the update")
		}
		// Merge only the prepared target into the latest locked index.
		idx := state.profileIndex()
		idx.Profiles = slices.Clone(idx.Profiles)
		if pos < 0 {
			if len(idx.Profiles) == 0 {
				idx.Active = input.prepared.Target.ID
			}
			idx.Profiles = append(idx.Profiles, input.prepared.Target)
		} else {
			idx.Profiles[pos] = input.prepared.Target
		}
		input.prepared.ProfileIndex = idx
		if !input.prepared.Validate {
			return input.prepared.ProfileIndex.Save(ConfigDir)
		}
	}
	core, err := platform.Read(ctx)
	if err != nil {
		return errors.New("sing-box status unavailable")
	}
	switch input.Kind {
	case "saveProfile", "selectProfile", "removeProfile", "checkProfile", "update":
		return m.manageProfile(ctx, state, core, input)
	}
	if core.Version == "" {
		return errors.New("sing-box is unavailable")
	}
	switch input.Kind {
	case "start", "stop", "restart":
		if input.Kind != "stop" && !state.CanStart(core.Config) {
			return errors.New("apply a configuration before starting sing-box")
		}
		if err := os.MkdirAll(RunDir, 0o750); err != nil {
			return err
		}
		if err := os.WriteFile(bootCancelled, nil, 0o600); err != nil {
			return err
		}
		if input.Kind != "stop" {
			return startCore(ctx, state, core, input.Kind)
		}
		if err := platform.Action(ctx, "stop"); err != nil {
			return errors.New("could not stop sing-box")
		}
		return platform.Wait(ctx, false)
	case "setCoreBoot", "saveSettings":
		helperEnabled, err := platform.CoreBootDelayed(ctx)
		if err != nil {
			return err
		}
		enabled, _ := state.Startup(core.Boot, helperEnabled)
		if input.Kind == "setCoreBoot" {
			if !oneOf(input.Value, "enable", "disable") {
				return errors.New("invalid startup setting")
			}
			enabled = input.Value == "enable"
		}
		if input.Settings.Autostart != nil {
			enabled = *input.Settings.Autostart
		}
		delay := state.startupDelayForChange(core.Boot, helperEnabled, enabled, input.Settings.Delay)
		if enabled && state.Hash == "" && !state.CanStart(core.Config) {
			state.ProfileRequired = true
		}
		return changeBoot(ctx, state, enabled, delay, platform.CaptureBoot, platform.SetBoot, saveState, readState)
	case "mode", "setLogLevel":
		return m.applyConfiguration(ctx, state, core, input, state.ActiveProfileID, nil)
	}
	return errors.New("unsupported operation")
}

func startCore(ctx context.Context, state State, core platform.Core, action string) error {
	if err := checkCoreProcess(core); err != nil {
		return err
	}
	reload := state.ActiveProfileID != "" && state.Hash == ""
	if reload && core.Running {
		return errors.New("select the restored profile before restarting")
	}
	if state.ActiveProfileID != "" && !reload {
		raw, err := readConfig(core.Config)
		if err != nil || state.Hash != configDigest(raw) {
			return errors.New("active configuration was modified outside Sing Man")
		}
		profile, err := ProfileContent(state.ActiveProfileID)
		if err != nil || !configuration.ValidProfileContent(profile) {
			return errors.New("configuration file is missing or invalid")
		}
		reload = configDigest(profile) != state.ProfileHash
	}
	if reload {
		// Applying a profile already restarts a running kernel and handles rollback.
		err := (Manager{}).applyConfiguration(ctx, state, core, command{}, state.ActiveProfileID, nil)
		if err != nil || core.Running {
			return err
		}
	} else if err := platform.Check(ctx, platform.Binary, core.Config, core.WorkDir); err != nil {
		return err
	}
	if err := platform.Action(ctx, action); err != nil {
		return fmt.Errorf("could not %s sing-box", action)
	}
	return platform.Wait(ctx, true)
}

func Boot(ctx context.Context) error {
	timer := time.NewTimer(30 * time.Second)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-ctx.Done():
		return ctx.Err()
	}
	lock, err := bootLock(ctx)
	if err != nil {
		return err
	}
	defer lock.Close()
	if ctx.Err() != nil || fileExists(bootCancelled) {
		return ctx.Err()
	}
	state, err := readState()
	if err != nil {
		return err
	}
	enabled, err := platform.CoreBootDelayed(ctx)
	if err != nil || !enabled || !state.Delayed || fileExists(bootCancelled) {
		return err
	}
	core, err := platform.Read(ctx)
	if err != nil || core.Version == "" || core.Running || !state.CanStart(core.Config) {
		return err
	}
	defer change.Notify(change.State)
	return startCore(ctx, state, core, "start")
}
