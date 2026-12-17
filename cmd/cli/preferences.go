package main

import (
	"encoding/json"
	"os"
	"strings"

	"github.com/Leovikii/sing-man/internal/configuration"
	"github.com/Leovikii/sing-man/internal/manager"
	shared "github.com/Leovikii/sing-man/ui"
)

var preferencesFile = manager.SettingsPath

func changePreferences(change func(*manager.Preferences)) error {
	lock, err := manager.Lock()
	if err != nil {
		return err
	}
	defer lock.Close()
	prefs, err := readPreferences()
	if err != nil {
		return err
	}
	change(&prefs)
	return manager.SavePreferences(prefs)
}

var managementChinese = func() map[string]string {
	var glossary map[string]string
	if err := json.Unmarshal(shared.ManagementChinese, &glossary); err != nil {
		panic(err)
	}
	return glossary
}()

func readPreferences() (manager.Preferences, error) {
	cfg, err := configuration.ReadSettings(preferencesFile)
	return cfg.Appearance, err
}

func menuLocale(language string, getenv func(string) string) string {
	if language == "system" || language == "" {
		for _, variable := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
			if language = getenv(variable); language != "" {
				break
			}
		}
	}
	if strings.HasPrefix(strings.ToLower(language), "zh") {
		return "zh-Hans"
	}
	return "en"
}

func managementText(chinese bool, message string) string {
	if chinese && managementChinese[message] != "" {
		return managementChinese[message]
	}
	return message
}

func menuTranslation() func(string) string {
	prefs, _ := readPreferences()
	chinese := menuLocale(prefs.Language, os.Getenv) == "zh-Hans"
	return func(message string) string { return managementText(chinese, message) }
}
