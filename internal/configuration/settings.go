package configuration

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"

	shared "github.com/Leovikii/sing-man/ui"
)

// ReleaseURL is only used with official release endpoints and verified asset paths.
func ReleaseURL(address string, accelerate bool) string {
	const relay = "https://gh-proxy.org/"
	if accelerate && !strings.HasPrefix(address, relay) {
		return relay + address
	}
	return address
}

type Preferences struct {
	Theme    string `json:"themeMode"`
	Color    string `json:"colorScheme"`
	Language string `json:"language"`
}

func (p Preferences) normalized(defaults Preferences) Preferences {
	if !slices.Contains([]string{"system", "light", "dark"}, p.Theme) {
		p.Theme = defaults.Theme
	}
	if !slices.Contains([]string{"pink", "mauve", "blue"}, p.Color) {
		p.Color = defaults.Color
	}
	if !slices.Contains([]string{"system", "zh-Hans", "en"}, p.Language) {
		p.Language = defaults.Language
	}
	return p
}

func (p Preferences) Valid() bool { return p == p.normalized(DefaultSettings().Appearance) }

type Settings struct {
	Appearance Preferences `json:"appearance"`
	Updates    struct {
		AppPreview  bool `json:"appPreview"`
		CorePreview bool `json:"corePreview"`
		Accelerate  bool `json:"accelerate"`
	} `json:"updates"`
	Overrides struct {
		Enabled bool `json:"enabled"`
	} `json:"overrides"`
	Windows *WindowsSettings `json:"windows,omitempty"`
	Linux   *LinuxSettings   `json:"linux,omitempty"`
}

type WindowsSettings struct {
	AutoConnect string `json:"autoConnectMode"`
	CloseAction string `json:"closeAction"`
}
type LinuxSettings struct {
	WebUI        bool   `json:"webUI"`
	Bind         string `json:"bind,omitempty"`
	StartupDelay bool   `json:"startupDelay"`
}

var defaults = func() Settings {
	var s Settings
	s.Overrides.Enabled = true
	s.Updates.Accelerate = true
	if err := json.Unmarshal([]byte(shared.DefaultPreferences), &s.Appearance); err != nil {
		panic(err)
	}
	return s
}()

func DefaultSettings() Settings { return defaults }

func ReadSettings(path string) (Settings, error) {
	cfg := DefaultSettings()
	defaults := cfg.Appearance
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if err = json.Unmarshal(data, &cfg); err != nil {
		return cfg, err
	}
	cfg.Appearance = cfg.Appearance.normalized(defaults)
	return cfg, nil
}
