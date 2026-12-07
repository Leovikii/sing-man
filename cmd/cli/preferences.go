package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/Leovikii/sing-man/internal/manager"
	"github.com/Leovikii/sing-man/internal/store"
	shared "github.com/Leovikii/sing-man/ui"
)

var preferencesFile = filepath.Join(manager.ConfigDir, "preferences.json")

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
	return store.WriteJSON(preferencesFile, prefs)
}

var managementChinese = func() map[string]string {
	var glossary map[string]string
	if err := json.Unmarshal(shared.ManagementChinese, &glossary); err != nil {
		panic(err)
	}
	return glossary
}()

func readPreferences() (manager.Preferences, error) {
	var prefs manager.Preferences
	if err := json.Unmarshal([]byte(shared.DefaultPreferences), &prefs); err != nil {
		return prefs, err
	}
	data, err := os.ReadFile(preferencesFile)
	if errors.Is(err, os.ErrNotExist) {
		return prefs, nil
	}
	if err != nil {
		return prefs, err
	}
	var saved manager.Preferences
	if err := json.Unmarshal(data, &saved); err != nil {
		return prefs, err
	}
	if saved.Theme != "" {
		prefs.Theme = saved.Theme
	}
	if saved.Color != "" {
		prefs.Color = saved.Color
	}
	if saved.Language != "" {
		prefs.Language = saved.Language
	}
	return prefs, nil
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
