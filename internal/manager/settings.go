package manager

import (
	"os"
	"path/filepath"

	"github.com/Leovikii/sing-man/internal/change"
	"github.com/Leovikii/sing-man/internal/configuration"
	"github.com/Leovikii/sing-man/internal/store"
)

var SettingsPath = filepath.Join(ConfigDir, "settings.json")

func ReadCLIMode() (CLIMode, error) {
	cfg, err := configuration.ReadSettings(SettingsPath)
	if err != nil {
		return CLIMode{}, err
	}
	if cfg.Linux == nil {
		return CLIMode{}, os.ErrNotExist
	}
	return CLIMode{WebUI: cfg.Linux.WebUI, Bind: cfg.Linux.Bind}, nil
}

func SaveCLIMode(mode CLIMode) error {
	cfg, err := configuration.ReadSettings(SettingsPath)
	if err != nil {
		return err
	}
	if cfg.Linux == nil {
		cfg.Linux = &configuration.LinuxSettings{}
	}
	cfg.Linux.WebUI, cfg.Linux.Bind = mode.WebUI, mode.Bind
	return store.WriteJSON(SettingsPath, cfg)
}

func SavePreferences(prefs Preferences) error {
	if !prefs.Valid() {
		return os.ErrInvalid
	}
	cfg, err := configuration.ReadSettings(SettingsPath)
	if err != nil {
		return err
	}
	return saveAppearance(cfg, prefs)
}

func saveAppearance(cfg configuration.Settings, prefs Preferences) error {
	if cfg.Appearance == prefs {
		return nil
	}
	cfg.Appearance = prefs
	if err := store.WriteJSON(SettingsPath, cfg); err != nil {
		return err
	}
	change.Notify(change.Preferences)
	return nil
}

func readState() (State, error) {
	cfg, err := configuration.ReadSettings(SettingsPath)
	if err != nil {
		return State{}, err
	}
	return readStateWithSettings(cfg)
}

func readStateWithSettings(cfg configuration.Settings) (State, error) {
	s, err := readStateFile(filepath.Join(StateDir, "device.json"))
	if err != nil {
		return s, err
	}
	s.Overrides = cfg.Overrides.Enabled
	if cfg.Linux != nil {
		s.Delayed = cfg.Linux.StartupDelay
	}
	idx, err := configuration.ReadIndex(ConfigDir)
	s.Profiles, s.ActiveProfileID = idx.Profiles, idx.Active
	return s, err
}

func saveState(s State) error {
	cfg, err := configuration.ReadSettings(SettingsPath)
	if err != nil {
		return err
	}
	if cfg.Linux == nil && s.Delayed {
		cfg.Linux = &configuration.LinuxSettings{}
	}
	if cfg.Linux != nil && cfg.Linux.StartupDelay != s.Delayed || cfg.Overrides.Enabled != s.Overrides {
		if cfg.Linux != nil {
			cfg.Linux.StartupDelay = s.Delayed
		}
		cfg.Overrides.Enabled = s.Overrides
		if err := store.WriteJSON(SettingsPath, cfg); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(StateDir, 0750); err != nil {
		return err
	}
	device := struct {
		Schema          int    `json:"schemaVersion"`
		Hash            string `json:"hash"`
		ProfileHash     string `json:"profileHash,omitempty"`
		Boot            *bool  `json:"boot,omitempty"`
		Managed         bool   `json:"managed"`
		ProfileRequired bool   `json:"profileRequired,omitempty"`
	}{s.Schema, s.Hash, s.ProfileHash, s.Boot, s.Managed, s.ProfileRequired}
	if err := store.WriteJSON(filepath.Join(StateDir, "device.json"), device); err != nil {
		return err
	}
	return s.profileIndex().Save(ConfigDir)
}
