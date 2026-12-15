package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/Leovikii/sing-man/internal/configuration"
	"github.com/Leovikii/sing-man/internal/dashboard"
	"github.com/Leovikii/sing-man/internal/winservice"
	shared "github.com/Leovikii/sing-man/ui"
	"github.com/wailsapp/wails/v3/pkg/application"
)

type Preferences struct {
	Theme    string `json:"themeMode"`
	Color    string `json:"colorScheme"`
	Language string `json:"language"`
}

type Profile struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Address      string `json:"address"`
	Raw          []byte `json:"raw"`
	UpdatedAt    string `json:"updatedAt"`
	AllPorts     bool   `json:"allPorts,omitempty"`
	LogLevel     string `json:"logLevel,omitempty"`
	Inbound      bool   `json:"inbound,omitempty"`
	NoIPv6       bool   `json:"noIPv6,omitempty"`
	Mode         string `json:"mode,omitempty"`
	capabilities profileCapabilities
}

type profileCapabilities struct {
	ports, logs, ipv6 bool
	modes             []string
}

func (p *Profile) readCapabilities() {
	_, ports := configuration.WithoutPortLimits(p.Raw, true)
	_, logs := configuration.ApplyLogLevel(p.Raw, "info")
	p.capabilities = profileCapabilities{ports: ports == nil, logs: logs == nil,
		modes: configuration.DesktopModes(p.Raw), ipv6: configuration.DesktopIPv6Available(p.Raw)}
}

type State struct {
	Active      string    `json:"active"`
	Profiles    []Profile `json:"profiles"`
	Overrides   bool      `json:"overrides"`
	Direct      bool      `json:"direct"`
	Preview     bool      `json:"preview"`
	AppPreview  bool      `json:"appPreview"`
	AutoConnect string    `json:"autoConnectMode"`
	CloseAction string    `json:"closeAction"`
}

type desktopSettings struct {
	Autostart   *bool   `json:"autostart"`
	AutoConnect *string `json:"autoConnect"`
	CloseAction *string `json:"closeAction"`
}

type Command struct {
	ExpectedVersion string          `json:"expectedVersion"`
	Kind            string          `json:"kind"`
	ID              string          `json:"id"`
	Name            string          `json:"name"`
	Address         string          `json:"address"`
	Content         string          `json:"content"`
	RequestID       string          `json:"requestId"`
	Value           string          `json:"value"`
	Target          string          `json:"target"`
	Enabled         bool            `json:"enabled"`
	CoreDirect      *bool           `json:"coreDirect"`
	CorePreview     *bool           `json:"corePreview"`
	Settings        desktopSettings `json:"settings"`
}

type Backend struct {
	dir                string
	mu                 sync.Mutex
	action             sync.Mutex
	download           sync.Mutex
	uwpAction          sync.Mutex
	prefsWrite         sync.Mutex
	proxyMu            sync.Mutex
	sessionEnding      bool // Protected by proxyMu.
	state              State
	prefs              Preferences
	core               *coreProcess
	service            *winservice.Client
	serviceUnavailable bool
	coreVersion        string
	status             string
	trayError          string
	traySequence       uint64
	logs               []map[string]any
	logSequence        uint64
	updates            map[string]map[string]any
	dashboard          map[string]any
	dashboardVisible   atomic.Bool
	dashboardRetry     atomic.Uint64
	dashboardWake      chan struct{}
	endpoint           dashboard.Endpoint
	panel              *http.Server
	panelHost          string
	panelSessions      dashboard.Sessions
	panelProxy         dashboard.ProxyPool
	proxyKey           string
	app                *application.App
	window             atomic.Pointer[application.WebviewWindow]
	windowClosing      atomic.Bool
	autostart          atomic.Bool
	reopenWindow       bool // Main thread.
	showWindow         func()
	normalWindow       atomic.Pointer[windowPlacement]
	quit               func()
	refreshTray        func()
	context            context.Context
	cancel             context.CancelFunc
	cancelAutomatic    context.CancelFunc
	autoGeneration     uint64
	automaticRouteMu   sync.Mutex
	autoStopped        bool
	wakingCore         *coreProcess
	lastResume         int64
	lastManual         int64
	pausedAt           int64
	sleeping           bool
	automaticWake      chan struct{}
}

func newBackend(dir string) (*Backend, error) {
	b := &Backend{dir: dir, proxyKey: internetSettings, dashboardWake: make(chan struct{}, 1), logs: []map[string]any{}, updates: map[string]map[string]any{
		"core": {"state": "idle"}, "app": {"state": "idle"},
	}}
	b.state.CloseAction = "tray"
	b.state.AutoConnect = "smart"
	b.state.Overrides = true
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if entries, err := os.ReadDir(dir); err == nil {
		for _, entry := range entries {
			if entry.IsDir() && (strings.HasPrefix(entry.Name(), "update-") || strings.HasPrefix(entry.Name(), "removed-core-")) {
				_ = os.RemoveAll(filepath.Join(dir, entry.Name()))
			} else if entry.IsDir() && strings.HasPrefix(entry.Name(), "core-rollback-") {
				_ = os.Remove(filepath.Join(dir, entry.Name())) // Remove only empty backups.
			} else if !entry.IsDir() && filepath.Ext(entry.Name()) == ".json" && (strings.HasPrefix(entry.Name(), "uwp-") || strings.HasPrefix(entry.Name(), "check-")) {
				_ = os.Remove(filepath.Join(dir, entry.Name()))
			}
		}
	}
	if err := json.Unmarshal([]byte(shared.DefaultPreferences), &b.prefs); err != nil {
		return nil, err
	}
	for name, value := range map[string]any{"settings.json": &b.state, "appearance.json": &b.prefs} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(data, value); err != nil {
			return nil, err
		}
	}
	for i := range b.state.Profiles {
		b.state.Profiles[i].readCapabilities()
	}
	b.autostart.Store(autostartEnabled())
	b.context, b.cancel = context.WithCancel(context.Background())
	b.coreVersion, _ = winservice.InstalledVersion()
	b.serviceUnavailable = winservice.Available() != nil
	return b, nil
}

func replaceFile(name string, data []byte) error {
	file, err := os.CreateTemp(filepath.Dir(name), ".sing-man-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(data)
	if err := errors.Join(writeErr, file.Sync(), file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), name)
}

func (b *Backend) save(name string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return replaceFile(filepath.Join(b.dir, name), data)
}

func (b *Backend) Version() string { return version }

func (b *Backend) Preferences() Preferences {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.prefs
}

func (b *Backend) SetPreferences(prefs Preferences) error {
	if !slices.Contains([]string{"system", "light", "dark"}, prefs.Theme) ||
		!slices.Contains([]string{"pink", "mauve", "blue"}, prefs.Color) ||
		!slices.Contains([]string{"system", "zh-Hans", "en"}, prefs.Language) {
		return errors.New("invalid appearance preferences")
	}
	b.prefsWrite.Lock()
	defer b.prefsWrite.Unlock()
	if err := b.save("appearance.json", prefs); err != nil {
		return err
	}
	b.mu.Lock()
	b.prefs = prefs
	b.mu.Unlock()
	if b.refreshTray != nil {
		b.refreshTray()
	}
	return nil
}

func (b *Backend) Minimize() {
	if window := b.window.Load(); window != nil {
		window.Minimise()
	}
}

func (b *Backend) closeToTray() {
	application.InvokeAsync(func() {
		window := b.window.Load()
		if window == nil || b.windowClosing.Swap(true) {
			return
		}
		b.saveWindowPlacement()
		b.setDashboardVisible(false)
		window.Close()
		go func() {
			// Wails removes the window from its registry after closing the native window.
			ticker := time.NewTicker(20 * time.Millisecond)
			defer ticker.Stop()
			for {
				if _, exists := b.app.Window.GetByID(window.ID()); !exists {
					application.InvokeAsync(func() {
						b.window.Store(nil)
						b.windowClosing.Store(false)
						if b.reopenWindow {
							b.reopenWindow = false
							b.showWindow()
						}
					})
					return
				}
				select {
				case <-b.context.Done():
					return
				case <-ticker.C:
				}
			}
		}()
	})
}

func (b *Backend) CloseWindow() {
	b.mu.Lock()
	action := b.state.CloseAction
	b.mu.Unlock()
	switch action {
	case "ask":
		b.app.Event.Emit("sing-man:close")
	case "quit":
		go b.quit()
	default:
		b.closeToTray()
	}
}

func (b *Backend) ResolveClose(quit bool) {
	if quit {
		go b.quit()
	} else {
		b.closeToTray()
	}
}

func (b *Backend) saveSettings(settings desktopSettings) (result error) {
	if settings.CloseAction != nil && !slices.Contains([]string{"ask", "tray", "quit"}, *settings.CloseAction) {
		return errors.New("invalid window close action")
	}
	b.mu.Lock()
	previous := b.state
	b.mu.Unlock()
	next := previous
	if settings.AutoConnect != nil {
		switch *settings.AutoConnect {
		case "smart", "always", "off":
			next.AutoConnect = *settings.AutoConnect
		default:
			return errors.New("invalid automatic connection mode")
		}
	}
	if settings.CloseAction != nil {
		next.CloseAction = *settings.CloseAction
	}
	previousAutostart := autostartEnabled()
	changed := settings.Autostart != nil && *settings.Autostart != previousAutostart
	if changed {
		if err := setAutostart(*settings.Autostart); err != nil {
			return err
		}
		defer func() {
			if result != nil {
				result = errors.Join(result, setAutostart(previousAutostart))
				b.autostart.Store(autostartEnabled())
			}
		}()
	}
	if next.AutoConnect != previous.AutoConnect || next.CloseAction != previous.CloseAction {
		b.mu.Lock()
		client, running := b.service, b.core != nil
		b.mu.Unlock()
		if (next.AutoConnect == "off") != (previous.AutoConnect == "off") && running && client != nil {
			ctx, cancel := context.WithTimeout(b.context, 5*time.Second)
			defer cancel()
			if err := b.setAutoPause(ctx, client.Call, next.AutoConnect, false); err != nil {
				return err
			}
			defer func() {
				if result != nil {
					rollback, finish := context.WithTimeout(b.context, 3*time.Second)
					defer finish()
					result = errors.Join(result, b.setAutoPause(rollback, client.Call, previous.AutoConnect, false))
				}
			}()
		}
		if err := b.save("settings.json", next); err != nil {
			return err
		}
		b.mu.Lock()
		b.state = next
		if next.AutoConnect != previous.AutoConnect {
			b.cancelAutomaticLocked()
			b.pausedAt = 0
			switch b.status {
			case "standby", "detecting", "networkUnverified", "networkTimeout":
				b.status = ""
			}
		}
		b.mu.Unlock()
	}
	if changed {
		b.autostart.Store(*settings.Autostart)
	} else {
		b.autostart.Store(previousAutostart)
	}
	return nil
}

func (s State) active() (Profile, bool) {
	for _, profile := range s.Profiles {
		if profile.ID == s.Active {
			return profile, true
		}
	}
	return Profile{}, false
}

func (b *Backend) Configuration(id string) map[string]any {
	b.mu.Lock()
	defer b.mu.Unlock()
	if id == "" {
		id = b.state.Active
	}
	for _, profile := range b.state.Profiles {
		if profile.ID == id {
			return map[string]any{"filename": "config.json", "content": string(profile.Raw)}
		}
	}
	return nil
}

func (b *Backend) Snapshot() map[string]any {
	b.mu.Lock()
	defer b.mu.Unlock()
	profile, configured := b.state.active()
	status := b.status
	if b.serviceUnavailable && status != "recoveryFailed" {
		status = "kernelServiceUnavailable"
	}
	if status == "" {
		switch {
		case b.core != nil:
			status = "running"
		case b.coreVersion == "":
			status = "coreMissing"
		case !configured:
			status = "configMissing"
		default:
			status = "stopped"
		}
	}
	dashboard := b.dashboard
	if dashboard == nil {
		dashboard = map[string]any{"state": "unavailable", "canOpenInBrowser": false}
	}
	profiles := make([]map[string]any, 0, len(b.state.Profiles))
	for _, p := range b.state.Profiles {
		profiles = append(profiles, map[string]any{"id": p.ID, "name": p.Name, "address": p.Address, "local": p.Address == ""})
	}
	updates := make(map[string]map[string]any, len(b.updates))
	for key, update := range b.updates {
		copy := make(map[string]any, len(update)+2)
		for field, value := range update {
			copy[field] = value
		}
		if key == "core" {
			copy["direct"], copy["preview"] = b.state.Direct, b.state.Preview
		} else {
			copy["preview"] = b.state.AppPreview
		}
		updates[key] = copy
	}
	result := map[string]any{
		"status": status, "mode": nil, "profiles": profiles, "activeProfileId": nullable(b.state.Active),
		"appVersion": version, "coreVersion": nullable(b.coreVersion), "updatedAt": nullable(profile.UpdatedAt),
		"logs": slices.Clone(b.logs), "settings": map[string]any{
			"autostart": b.autostart.Load(), "autoConnect": b.state.AutoConnect, "closeAction": b.state.CloseAction,
		},
		"dashboard": dashboard, "canManageProfiles": true, "updates": updates,
		"canRemoveCore":   b.coreVersion != "",
		"configOverrides": b.state.Overrides,
	}
	if b.trayError != "" {
		result["trayNotice"] = map[string]any{"id": b.traySequence, "intent": "error", "message": map[string]string{"text": b.trayError}}
	}
	if configured {
		if b.state.Overrides {
			if profile.capabilities.ports {
				result["portOverride"] = profile.AllPorts
			}
			if profile.capabilities.logs {
				result["logLevelOverride"] = profile.LogLevel
			}
			if modes := profile.capabilities.modes; len(modes) != 0 {
				result["inboundOverride"] = map[string]bool{"editable": true, "enabled": profile.Inbound}
				if profile.Inbound && profile.capabilities.ipv6 {
					result["ipv6Override"] = !profile.NoIPv6
				}
				mode := profile.Mode
				if mode == "" {
					mode = modes[0]
				}
				result["mode"] = mode
				result["modeControl"] = map[string]any{"label": "Connection mode", "options": modes, "requiresInboundOverride": true}
			}
		}
	}
	return result
}

func nullable(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func profileMode(profile Profile) string {
	if profile.Mode == "" {
		if modes := configuration.DesktopModes(profile.Raw); len(modes) != 0 {
			return modes[0]
		}
	}
	return profile.Mode
}

func (b *Backend) notify() {
	if b.refreshTray != nil {
		b.refreshTray()
	}
	b.notifyFrontend()
}

func (b *Backend) notifyFrontend() {
	if b.app != nil && b.dashboardVisible.Load() {
		b.app.Event.Emit("sing-man:snapshot")
	}
}

func (b *Backend) AcknowledgeTrayNotice(id uint64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if id == b.traySequence {
		b.trayError = ""
	}
}

func (b *Backend) Execute(input Command) (map[string]any, error) {
	if !b.action.TryLock() {
		return nil, errors.New("another operation is in progress")
	}
	b.mu.Lock()
	var paused *coreProcess
	var service *winservice.Client
	if input.Kind == "stop" {
		b.autoStopped = true
	}
	editing := input.Kind == "selectProfile" || input.Kind == "removeProfile" || input.Kind == "saveProfile" ||
		input.Kind == "mode" || input.Kind == "setConfigOverrides" || input.Kind == "setInboundOverride" ||
		input.Kind == "setIPv6Override" || input.Kind == "setLogLevel" || input.Kind == "update"
	keepWatch := b.core == nil && b.cancelAutomatic != nil && b.state.AutoConnect == "smart"
	changeRunningPolicy := b.core != nil && input.Kind == "saveSettings" && input.Settings.AutoConnect != nil
	if input.Kind == "start" || input.Kind == "stop" || input.Kind == "restart" ||
		input.Kind == "removeCore" || changeRunningPolicy || editing && !keepWatch {
		b.lastManual, b.pausedAt, b.wakingCore = winservice.UptimeMillis(), 0, nil
		b.cancelAutomaticLocked()
		if b.core != nil && b.core.pause.PausedAt() != 0 {
			paused, service = b.core, b.service
		}
		switch b.status {
		case "standby", "detecting", "networkUnverified", "networkTimeout":
			b.status = ""
		}
	}
	b.mu.Unlock()
	if paused != nil {
		b.serviceExitedLocked(service, paused, false)
	}
	if input.Kind == "checkUpdate" || input.Kind == "installUpdate" {
		if input.Target != "core" && input.Target != "app" {
			b.action.Unlock()
			return nil, errors.New("invalid update target")
		}
		if !b.download.TryLock() {
			b.action.Unlock()
			return nil, errors.New("another update is in progress")
		}
		next, currentCore, err := b.saveUpdateOptions(input)
		if err != nil {
			b.download.Unlock()
			b.action.Unlock()
			return nil, err
		}
		working, failed := "checking", "checkError"
		if input.Kind == "installUpdate" {
			working, failed = "updating", "installError"
		}
		b.setUpdate(input.Target, working, "", "", 0)
		result := b.Snapshot()
		b.action.Unlock()
		go func() {
			defer b.download.Unlock()
			ctx, cancel := context.WithTimeout(b.context, 5*time.Minute)
			defer cancel()
			if err := b.update(ctx, input, next, currentCore); err != nil {
				b.setUpdate(input.Target, failed, "", err.Error(), 0)
			}
		}()
		return result, nil
	}
	defer b.action.Unlock()
	ctx, cancel := context.WithTimeout(b.context, 5*time.Minute)
	defer cancel()
	var err error
	switch input.Kind {
	case "retry":
		b.dashboardRetry.Add(1)
		b.wakeDashboard()
		b.mu.Lock()
		recovering := b.status == "recoveryFailed"
		b.mu.Unlock()
		if recovering {
			err = b.restoreProxy()
			if err == nil {
				b.mu.Lock()
				b.status = ""
				b.mu.Unlock()
				b.recordAppLog("INFO", "Sing Man restored the system proxy.")
			} else {
				b.recordAppLog("ERROR", "Sing Man could not restore the system proxy.")
			}
		} else {
			var client *winservice.Client
			client, err = b.serviceConnection(ctx)
			if err == nil {
				var response winservice.Response
				response, err = client.Call(ctx, winservice.Request{Operation: winservice.Status})
				if err == nil {
					b.mu.Lock()
					b.coreVersion = response.Status.Version
					if b.status == "error" {
						b.status = ""
					}
					b.mu.Unlock()
				}
			}
		}
	case "start", "stop", "restart":
		err = b.coreAction(ctx, input.Kind)
	case "dashboard":
		err = b.openDashboard()
	case "saveSettings":
		err = b.saveSettings(input.Settings)
	case "setCoreDirect", "setUpdatePreview":
		if !b.download.TryLock() {
			return nil, errors.New("another update is in progress")
		}
		defer b.download.Unlock()
		_, _, err = b.saveUpdateOptions(input)
	case "removeCore":
		if !b.download.TryLock() {
			return nil, errors.New("another update is in progress")
		}
		defer b.download.Unlock()
		err = b.removeCore()
	default:
		err = b.configure(ctx, input)
	}
	result := b.Snapshot()
	if b.refreshTray != nil {
		b.refreshTray()
	}
	if err != nil {
		result["notice"] = map[string]any{"intent": "error", "message": map[string]string{"text": err.Error()}}
	}
	return result, nil
}

func (b *Backend) configure(ctx context.Context, input Command) error {
	b.mu.Lock()
	previous, running := b.state, b.core != nil
	b.mu.Unlock()
	next := previous
	next.Profiles = slices.Clone(previous.Profiles)
	find := func(id string) int {
		return slices.IndexFunc(next.Profiles, func(p Profile) bool { return id == p.ID })
	}
	active := find(previous.Active)
	switch input.Kind {
	case "saveProfile", "update":
		id := input.ID
		if input.Kind == "update" {
			if id != "" && id != next.Active {
				return errors.New("the active profile changed before the update started")
			}
			id = next.Active
		}
		if id == "" && validRequestID.MatchString(input.RequestID) {
			if existing := find(input.RequestID); existing >= 0 {
				p := next.Profiles[existing]
				if p.Name == strings.TrimSpace(input.Name) && p.Address == strings.TrimSpace(input.Address) &&
					(p.Address != "" || string(p.Raw) == input.Content) {
					return nil
				}
				return errors.New("profile ID is already in use")
			}
		}
		i := find(id)
		var profile Profile
		if i >= 0 {
			profile = next.Profiles[i]
		} else {
			if id != "" || input.Kind == "update" || len(next.Profiles) >= 32 {
				return errors.New("profile is unavailable or the profile limit has been reached")
			}
			profile.ID = newID()
			if validRequestID.MatchString(input.RequestID) {
				profile.ID = input.RequestID
			}
		}
		if input.Kind == "saveProfile" {
			profile.Name = strings.TrimSpace(input.Name)
		}
		if profile.Name == "" || utf8.RuneCountInString(profile.Name) > 128 {
			return errors.New("profile name must contain 1 to 128 characters")
		}
		if input.Kind == "saveProfile" {
			profile.Address = strings.TrimSpace(input.Address)
		}
		switch {
		case input.Content != "" && input.Kind == "saveProfile" && profile.Address == "":
			if len(input.Content) > configuration.MaxSize || !json.Valid([]byte(input.Content)) {
				return errors.New("invalid local configuration file")
			}
			profile.Raw, profile.UpdatedAt = []byte(input.Content), time.Now().UTC().Format(time.RFC3339)
		case profile.Address != "" && input.Content == "":
			raw, err := configuration.DownloadSubscription(ctx, profile.Address, nil, nil)
			if err != nil {
				return err
			}
			profile.Raw, profile.UpdatedAt = raw, time.Now().UTC().Format(time.RFC3339)
		case i >= 0 && next.Profiles[i].Address == "" && profile.Address == "" && input.Content == "" && input.Kind == "saveProfile":
		default:
			return errors.New("choose a local configuration or enter an HTTPS subscription URL")
		}
		profile.readCapabilities()
		if i < 0 {
			profile.Inbound = len(profile.capabilities.modes) != 0
		} else if !bytes.Equal(next.Profiles[i].Raw, profile.Raw) {
			capabilities := profile.capabilities
			profile.Inbound = profile.Inbound && len(capabilities.modes) != 0
			profile.AllPorts = profile.AllPorts && capabilities.ports
			profile.NoIPv6 = profile.NoIPv6 && capabilities.ipv6
			if !capabilities.logs {
				profile.LogLevel = ""
			}
			if !slices.Contains(capabilities.modes, profile.Mode) {
				profile.Mode = ""
			}
		}
		if _, err := prepareProfile(profile, next.Overrides); err != nil {
			return err
		}
		if i < 0 {
			next.Profiles = append(next.Profiles, profile)
		} else {
			next.Profiles[i] = profile
		}
		if next.Active == "" {
			next.Active = profile.ID
		}
	case "selectProfile", "removeProfile":
		i := find(input.ID)
		if i < 0 {
			return errors.New("profile does not exist")
		}
		if input.Kind == "selectProfile" {
			next.Active = input.ID
		} else {
			next.Profiles = slices.Delete(next.Profiles, i, i+1)
			if next.Active == input.ID {
				next.Active = ""
				if len(next.Profiles) != 0 {
					next.Active = next.Profiles[0].ID
				}
			}
		}
	case "setConfigOverrides":
		if input.Value != "on" && input.Value != "off" {
			return errors.New("configuration override operation is unavailable")
		}
		next.Overrides = input.Value == "on"
	case "setLogLevel", "setInboundOverride", "setIPv6Override", "mode":
		if active < 0 || !next.Overrides {
			return errors.New("configuration overrides are disabled")
		}
		p := &next.Profiles[active]
		switch input.Kind {
		case "setLogLevel":
			p.LogLevel = input.Value
		case "setInboundOverride":
			p.Inbound = input.Enabled
		case "setIPv6Override":
			if !p.Inbound || !configuration.DesktopIPv6Available(p.Raw) {
				return errors.New("the active configuration has no supported TUN address override")
			}
			p.NoIPv6 = !input.Enabled
		case "mode":
			switch input.Value {
			case "config", "all":
				p.AllPorts = input.Value == "all"
			case "proxy", "mixed", "tun":
				if !p.Inbound {
					return errors.New("inbound override is disabled")
				}
				p.Mode = input.Value
			default:
				return errors.New("unsupported connection mode")
			}
		}
	default:
		return errors.New("command is not supported by the Windows host")
	}
	return b.applyState(ctx, previous, next, running)
}
