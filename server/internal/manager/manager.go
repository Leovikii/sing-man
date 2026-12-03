package manager

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/Leovikii/sing-man/server/internal/platform"
	"github.com/Leovikii/sing-man/server/internal/store"
)

const lockPath = "/var/lock/sm-manager.lock"
const ConfigDir = "/etc/sing-man"

var StateDir = platform.StateDir()

const RunDir = "/var/run/sing-man"
const Socket = RunDir + "/worker.sock"
const bootCancelled = RunDir + "/skip-core-boot"

type Preferences struct {
	Theme    string `json:"themeMode"`
	Color    string `json:"colorScheme"`
	Language string `json:"language"`
}

type State struct {
	Schema          int       `json:"schemaVersion"`
	Adopted         bool      `json:"adopted"`
	Hash            string    `json:"hash"`
	Delayed         bool      `json:"delayed"`
	Boot            *bool     `json:"boot,omitempty"`
	Managed         bool      `json:"managed"`
	Profiles        []profile `json:"profiles,omitempty"`
	ActiveProfileID string    `json:"activeProfileId,omitempty"`
	ProfileRequired bool      `json:"profileRequired,omitempty"`
	Source          string    `json:"source,omitempty"`
	UpdatedAt       string    `json:"updatedAt,omitempty"`
	AllPorts        bool      `json:"allPorts,omitempty"`
}

type Manager struct {
	Version  string
	Defaults Preferences
}

type command struct {
	Kind           string `json:"kind"`
	ID             string `json:"id"`
	Name           string `json:"name"`
	RequestID      string `json:"requestId"`
	Address        string `json:"address"`
	Value          string `json:"value"`
	Target         string `json:"target"`
	Background     bool   `json:"background"`
	CorePreview    *bool  `json:"corePreview"`
	CoreConnection string `json:"coreConnection"`
	Settings       struct {
		Autostart *bool `json:"autostart"`
		Delay     *bool `json:"startupDelay"`
	} `json:"settings"`
}

var errBusy = errors.New("another operation is in progress")
var logColor = regexp.MustCompile("\x1b\\[[0-9;]*m")
var logURL = regexp.MustCompile(`https?://[^\s"'<>]+`)

func readState() (State, error) {
	state, err := store.Read[State](filepath.Join(ConfigDir, "manager.json"))
	if errors.Is(err, os.ErrNotExist) {
		return State{Schema: 1}, nil
	}
	if err == nil && state.Schema != 1 {
		return State{}, errors.New("unsupported manager settings version")
	}
	state.importSource()
	return state, err
}

func saveState(state State) error {
	return store.WriteJSON(filepath.Join(ConfigDir, "manager.json"), state)
}

func Lock() (*os.File, error) {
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
	state, err := readState()
	if err != nil {
		http.Error(w, "manager state unavailable", http.StatusServiceUnavailable)
		return
	}
	core, err := platform.Read(ctx)
	status := "stopped"
	switch {
	case err != nil:
		status = "unavailable"
	case core.Version == "":
		status = "coreMissing"
	case core.Running:
		status = "running"
	case !fileExists(core.Config) || state.needsConfiguration():
		status = "configMissing"
	}
	logs := make([]any, 0)
	coreLogs := platform.Logs(ctx)
	for i, line := range coreLogs {
		if line != "" {
			line = logColor.ReplaceAllString(line, "")
			coreLogs[i] = line
			level := logLevel(line)
			line = logURL.ReplaceAllString(line, "[URL]")
			logs = append(logs, map[string]any{"time": "", "level": level, "message": map[string]string{"text": line}})
		}
	}
	settings := map[string]bool{}
	if err == nil && core.Package && state.Adopted {
		delay, delayErr := platform.CoreBootDelayed(ctx)
		if delayErr == nil {
			settings["autostart"] = core.Boot || delay
			settings["startupDelay"] = state.Delayed
		}
	}
	externalEdit := false
	if state.Adopted && state.Hash != "" && core.Package && err == nil {
		if data, readErr := readConfig(core.Config); readErr == nil {
			externalEdit = state.Hash != configDigest(data)
		}
	}
	profiles := state.Profiles
	if profiles == nil {
		profiles = []profile{}
	}
	active, _ := state.profile(state.ActiveProfileID)
	cache, _ := loadProfileCache(active.ID)
	result := map[string]any{
		"status": status, "mode": nil, "profiles": profiles, "activeProfileId": nullable(active.ID), "appVersion": m.Version,
		"coreVersion": nullable(core.Version), "updatedAt": nullable(active.UpdatedAt), "logs": logs,
		"settings": settings, "inboundOverride": map[string]bool{"enabled": false, "editable": false},
		"canManageProfiles": true, "canAdoptCore": err == nil && core.Package && !state.Adopted,
		"externalConfigurationEdit": externalEdit,
		"updates":                   m.updates(ctx, core, state),
		"dashboard":                 dashboardStatus(ctx, core, coreLogs),
	}
	if problem != nil {
		result["notice"] = map[string]any{"intent": "error", "message": map[string]string{"text": problem.Error()}}
	}
	if state.Adopted && cache.Raw != nil && !externalEdit {
		if _, err := portsConfiguration(cache.Raw); err == nil {
			result["portOverride"] = active.AllPorts
		}
	}
	reply(w, result)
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
	prefs, err := store.Read[Preferences](filepath.Join(ConfigDir, "preferences.json"))
	if errors.Is(err, os.ErrNotExist) {
		prefs, err = m.Defaults, nil
	}
	if err != nil {
		http.Error(w, "preferences unavailable", http.StatusServiceUnavailable)
		return
	}
	reply(w, prefs)
}

func (m Manager) savePreferences(w http.ResponseWriter, r *http.Request) {
	var prefs Preferences
	if err := decode(w, r, &prefs); err != nil ||
		!oneOf(prefs.Theme, "system", "light", "dark") ||
		!oneOf(prefs.Color, "pink", "mauve", "blue") ||
		!oneOf(prefs.Language, "system", "zh-Hans", "en") {
		http.Error(w, "invalid preferences", http.StatusBadRequest)
		return
	}
	if err := store.WriteJSON(filepath.Join(ConfigDir, "preferences.json"), prefs); err != nil {
		http.Error(w, "preferences unavailable", http.StatusServiceUnavailable)
		return
	}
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

func decode(w http.ResponseWriter, r *http.Request, value any) error {
	reader := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
	reader.DisallowUnknownFields()
	return reader.Decode(value)
}

func (m Manager) execute(w http.ResponseWriter, r *http.Request) {
	var input command
	if err := decode(w, r, &input); err != nil {
		http.Error(w, "invalid command", http.StatusBadRequest)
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
	lock, err := Lock()
	if err != nil {
		m.snapshot(w, r.Context(), err)
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 80*time.Second)
	defer cancel()
	if fileExists(corePending) || fileExists(configTransaction) || fileExists(appPending) {
		err = errors.New("a previous operation needs recovery")
	} else {
		err = m.mutate(ctx, input)
	}
	lock.Close()
	m.snapshot(w, r.Context(), err)
}

func (m Manager) mutate(ctx context.Context, input command) error {
	if input.Kind == "installUpdate" {
		return startUpdate(input.Target, "", input.CoreConnection, input.CorePreview)
	}
	if err := CheckMaintenance(); err != nil {
		return err
	}
	if input.Kind == "checkUpdate" {
		return m.checkUpdate(ctx, input.Target, false, input.CoreConnection, input.CorePreview != nil && *input.CorePreview)
	}
	state, err := readState()
	if err != nil {
		return err
	}
	core, err := platform.Read(ctx)
	if err != nil {
		return errors.New("sing-box status unavailable")
	}
	switch input.Kind {
	case "saveProfile", "selectProfile", "removeProfile":
		return m.manageProfile(ctx, state, core, input)
	case "adoptCore":
		if core.Version == "" || !core.Package {
			return errors.New("no manageable sing-box package found")
		}
		data, err := readConfig(core.Config)
		if err != nil {
			return err
		}
		digest := configDigest(data)
		if state.Adopted && state.Hash != digest {
			if active, index := state.profile(state.ActiveProfileID); index >= 0 {
				if err := saveProfileCache(active.ID, profileCache{}); err != nil {
					return err
				}
				state.Profiles[index].AllPorts = false
				state.Profiles[index].UpdatedAt = ""
			}
		}
		state.Adopted = true
		state.Hash = digest
		state.ProfileRequired = false
		if state.Boot == nil {
			state.Boot = &core.Boot
		}
		return saveState(state)
	}
	if !state.Adopted || !core.Package {
		return errors.New("manage the installed sing-box first")
	}
	switch input.Kind {
	case "start", "stop", "restart":
		if input.Kind != "stop" && state.needsConfiguration() {
			return errors.New("apply a configuration before starting sing-box")
		}
		if err := os.WriteFile(bootCancelled, nil, 0o600); err != nil {
			return err
		}
		if err := platform.Action(ctx, input.Kind); err != nil {
			return fmt.Errorf("could not %s sing-box", input.Kind)
		}
		return platform.Wait(ctx, input.Kind != "stop")
	case "saveSettings":
		enabled, err := platform.CoreBootDelayed(ctx)
		if err != nil {
			return err
		}
		enabled = enabled || core.Boot
		if input.Settings.Autostart != nil {
			enabled = *input.Settings.Autostart
		}
		delay := state.Delayed
		if input.Settings.Delay != nil {
			delay = *input.Settings.Delay
		}
		if state.needsConfiguration() && enabled {
			return errors.New("apply a configuration before enabling startup")
		}
		if err := platform.SetBoot(ctx, enabled, delay); err != nil {
			return errors.New("could not change sing-box startup")
		}
		state.Delayed = delay
		state.Boot = &enabled
		return saveState(state)
	case "update", "mode":
		return m.applyConfiguration(ctx, state, core, input, state.ActiveProfileID, nil)
	}
	return errors.New("unsupported operation")
}

func Boot(ctx context.Context) error {
	timer := time.NewTimer(30 * time.Second)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-ctx.Done():
		return ctx.Err()
	}
	lock, err := Lock()
	if err != nil {
		return err
	}
	defer lock.Close()
	state, err := readState()
	if err != nil {
		return err
	}
	enabled, err := platform.CoreBootDelayed(ctx)
	if err != nil || !enabled || !state.Delayed || !state.Adopted || state.needsConfiguration() || fileExists(bootCancelled) {
		return err
	}
	core, err := platform.Read(ctx)
	if err != nil || !fileExists(core.Config) || core.Running {
		return err
	}
	if err := platform.Action(ctx, "start"); err != nil {
		return err
	}
	return platform.Wait(ctx, true)
}
