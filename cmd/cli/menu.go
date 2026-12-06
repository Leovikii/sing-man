package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Leovikii/sing-man/internal/manager"
	"github.com/Leovikii/sing-man/internal/platform"
	"github.com/Leovikii/sing-man/internal/server"
	"github.com/Leovikii/sing-man/internal/store"
	shared "github.com/Leovikii/sing-man/ui"
)

var preferencesFile = filepath.Join(manager.ConfigDir, "preferences.json")
var errMenuSelection = errors.New("menu selection complete")
var errMenuUninstalled = errors.New("Sing Man was uninstalled")
var menuChinese = func() map[string]string {
	var glossary map[string]string
	if err := json.Unmarshal(shared.ManagementChinese, &glossary); err != nil {
		panic(err)
	}
	return glossary
}()

type console struct{ input *bufio.Scanner }

type menuItem struct {
	label string
	run   func() error
}

func readPreferences() (manager.Preferences, error) {
	prefs, err := store.Read[manager.Preferences](preferencesFile)
	if errors.Is(err, os.ErrNotExist) {
		err = json.Unmarshal([]byte(shared.DefaultPreferences), &prefs)
	}
	return prefs, err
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

func menuTranslation() func(string) string {
	prefs, _ := readPreferences()
	chinese := menuLocale(prefs.Language, os.Getenv) == "zh-Hans"
	return func(message string) string {
		if chinese && menuChinese[message] != "" {
			return menuChinese[message]
		}
		return message
	}
}

func (c console) text(prompt string) (string, error) {
	fmt.Print(prompt)
	if c.input.Scan() {
		return strings.TrimSpace(c.input.Text()), nil
	}
	if err := c.input.Err(); err != nil {
		return "", err
	}
	return "", io.EOF
}

func (c console) menu(title, back string, items func() []menuItem) error {
	for {
		t := menuTranslation()
		entries := items()
		fmt.Printf("\n%s\n", t(title))
		for i, entry := range entries {
			fmt.Printf("  %d. %s\n", i+1, t(entry.label))
		}
		fmt.Printf("  0. %s\n", t(back))
		selection, err := c.text("> ")
		if err != nil {
			return err
		}
		choice, err := strconv.Atoi(selection)
		if err != nil || choice < 0 || choice > len(entries) {
			fmt.Fprintln(os.Stderr, t("Pick an action from the menu."))
			continue
		}
		if choice == 0 {
			return nil
		}
		if err := entries[choice-1].run(); err != nil {
			if errors.Is(err, errMenuSelection) {
				return nil
			}
			if errors.Is(err, io.EOF) || errors.Is(err, errMenuUninstalled) {
				return err
			}
			fmt.Fprintln(os.Stderr, err)
		}
	}
}

func currentValue(label, value string) string {
	t := menuTranslation()
	return fmt.Sprintf("%s [%s]", t(label), t(value))
}

func toggleValue(on bool, err error) string {
	if err != nil {
		return "Could not read status"
	}
	if on {
		return "On"
	}
	return "Off"
}

func selectOnce(action func() error) func() error {
	return func() error {
		if err := action(); err != nil {
			return err
		}
		return errMenuSelection
	}
}

func cliAction(args ...string) func() error {
	return func() error { return run(args) }
}

func cliCommand(input manager.Command) func() error {
	return func() error { return (manager.Manager{Version: version}).RunCommand(context.Background(), input) }
}

func (c console) confirm(action func() error) func() error {
	return func() error {
		answer, err := c.text(menuTranslation()("Apply this operation? [y/N]") + " ")
		if err != nil || !strings.EqualFold(answer, "y") && !strings.EqualFold(answer, "yes") {
			return err
		}
		return action()
	}
}

func (c console) mainMenu() error {
	err := c.menu("Sing Man", "Exit", func() []menuItem {
		preferences, err := readPreferences()
		language := map[string]string{"system": "Follow system", "en": "English", "zh-Hans": "简体中文"}[preferences.Language]
		if err != nil || language == "" {
			language = "Could not read status"
		}
		return []menuItem{
			{"Service status", cliAction("status")},
			{"Program management", c.programMenu},
			{"Kernel", c.kernelMenu},
			{"Configuration management", c.configurationMenu},
			{"WebUI management", c.webUIMenu},
			{currentValue("Language", language), c.languageMenu},
		}
	})
	if errors.Is(err, io.EOF) || errors.Is(err, errMenuUninstalled) {
		return nil
	}
	return err
}

func (c console) languageMenu() error {
	return c.menu("Choose a language", "Back", func() []menuItem {
		current, readErr := readPreferences()
		var items []menuItem
		for _, option := range [][2]string{{"Follow system", "system"}, {"English", "en"}, {"简体中文", "zh-Hans"}} {
			name := option[0]
			if readErr == nil && current.Language == option[1] {
				name = menuTranslation()(name) + " ✓"
			}
			items = append(items, menuItem{name, func() error {
				prefs, err := readPreferences()
				if err != nil {
					return err
				}
				prefs.Language = option[1]
				return store.WriteJSON(preferencesFile, prefs)
			}})
		}
		return items
	})
}

func updateMenuAction(kind string, target string) func() error {
	return func() error {
		if err := cliCommand(manager.Command{Kind: kind, Target: target})(); err != nil {
			return err
		}
		return manager.WriteUpdateStatus(os.Stdout, target)
	}
}

func (c console) chooseSetting(label string, enabled bool, command manager.Command) func() error {
	return func() error {
		return c.menu(label, "Back", func() []menuItem {
			current := command
			choices := make([]menuItem, 0, 2)
			for _, on := range []bool{true, false} {
				choice := current
				name := "Off"
				choice.CorePreview, choice.CoreDirect = nil, nil
				switch choice.Kind {
				case "setCoreDirect":
					direct := !on
					choice.CoreDirect = &direct
				case "setUpdatePreview":
					choice.CorePreview = &on
				case "saveSettings":
					if choice.Value == "boot" {
						choice.Settings.Autostart = &on
					} else {
						choice.Settings.Delay = &on
					}
				case "setConfigOverrides":
					choice.Value = "off"
					if on {
						choice.Value = "on"
					}
				}
				if on {
					name = "On"
				}
				if on == enabled {
					name = menuTranslation()(name) + " ✓"
				}
				choices = append(choices, menuItem{name, selectOnce(cliCommand(choice))})
			}
			return choices
		})
	}
}

func (c console) programMenu() error {
	return c.menu("Program management", "Back", func() []menuItem {
		preview, _ := manager.UpdateOptions("app")
		return []menuItem{
			{"Check for updates", updateMenuAction("checkUpdate", "app")},
			{"Install update", c.confirm(updateMenuAction("installUpdate", "app"))},
			{"Update status", cliAction("update-status", "app")},
			{currentValue("Include Sing Man prereleases", toggleValue(preview, nil)), c.chooseSetting("Include Sing Man prereleases", preview, manager.Command{Kind: "setUpdatePreview", Target: "app"})},
			{"Uninstall Sing Man", c.confirm(func() error {
				if err := run([]string{"uninstall"}); err != nil {
					return err
				}
				return errMenuUninstalled
			})},
		}
	})
}

func (c console) kernelMenu() error {
	return c.menu("Kernel", "Back", func() []menuItem {
		preview, direct := manager.UpdateOptions("core")
		state, err := manager.LocalState()
		boot := state.Boot != nil && *state.Boot
		delay := state.Delayed
		core, coreErr := platform.Read(context.Background())
		if coreErr == nil && core.Version != "" {
			delayed, delayErr := platform.CoreBootDelayed(context.Background())
			coreErr = delayErr
			boot = core.Boot || delayed
			delay = state.StartupDelay(core.Boot, delayed)
		}
		err = errors.Join(err, coreErr)
		return []menuItem{
			{"Install sing-box", updateMenuAction("installUpdate", "core")},
			{"Start", cliAction("core", "start")}, {"Stop", cliAction("core", "stop")}, {"Restart", cliAction("core", "restart")},
			{"Logs", cliAction("core", "logs")},
			{"Check for updates", updateMenuAction("checkUpdate", "core")},
			{"Install update", c.confirm(updateMenuAction("installUpdate", "core"))},
			{"Uninstall sing-box", c.confirm(cliCommand(manager.Command{Kind: "removeCore"}))},
			{currentValue("Run at startup", toggleValue(boot, err)), c.chooseSetting("Run at startup", boot, manager.Command{Kind: "saveSettings", Value: "boot"})},
			{currentValue("Startup delay", toggleValue(delay, err)), c.chooseSetting("Startup delay", delay, manager.Command{Kind: "saveSettings", Value: "delay"})},
			{currentValue("Download acceleration", toggleValue(!direct, nil)), c.chooseSetting("Download acceleration", !direct, manager.Command{Kind: "setCoreDirect"})},
			{currentValue("Include sing-box prereleases", toggleValue(preview, nil)), c.chooseSetting("Include sing-box prereleases", preview, manager.Command{Kind: "setUpdatePreview", Target: "core"})},
			{"Update status", cliAction("update-status", "core")},
		}
	})
}

func (c console) profileChoice(action string, apply func(id string) error) error {
	state, err := manager.LocalState()
	if err != nil {
		return err
	}
	if len(state.Profiles) == 0 {
		fmt.Println(menuTranslation()("No profiles"))
		return nil
	}
	return c.menu(action, "Back", func() []menuItem {
		state, _ := manager.LocalState()
		entries := make([]menuItem, 0, len(state.Profiles))
		for _, profile := range state.Profiles {
			name, id := profile.Name, profile.ID
			if id == state.ActiveProfileID {
				name += " ✓"
			}
			entries = append(entries, menuItem{name, selectOnce(func() error { return apply(id) })})
		}
		return entries
	})
}

func (c console) editProfile(id string) error {
	t := menuTranslation()
	name, err := c.text(t("Profile name") + ": ")
	if err != nil {
		return err
	}
	address, err := c.text(t("Subscription URL") + ": ")
	if err != nil {
		return err
	}
	return cliCommand(manager.Command{Kind: "saveProfile", ID: id, Name: name, Address: address})()
}

func (c console) configurationMenu() error {
	return c.menu("Configuration management", "Back", func() []menuItem {
		state, err := manager.LocalState()
		name := "No profiles"
		if err != nil {
			name = "Could not read status"
		}
		for _, profile := range state.Profiles {
			if profile.ID == state.ActiveProfileID {
				name = profile.Name
				break
			}
		}
		items := []menuItem{
			{"New profile", func() error { return c.editProfile("") }},
			{"Import configuration", func() error {
				path, err := c.text(menuTranslation()("Configuration file") + ": ")
				if err != nil {
					return err
				}
				return run([]string{"config", "import", path})
			}},
			{currentValue("Choose a profile", name), func() error {
				return c.profileChoice("Choose a profile", func(id string) error { return cliCommand(manager.Command{Kind: "selectProfile", ID: id})() })
			}},
			{"Edit profile", func() error { return c.profileChoice("Edit profile", c.editProfile) }},
			{"Preview profile", func() error {
				return c.profileChoice("Preview profile", func(id string) error {
					data, err := manager.ProfileContent(id)
					if err != nil {
						return err
					}
					if data == nil {
						fmt.Println(menuTranslation()("No saved configuration"))
					} else {
						fmt.Println(string(data))
					}
					return nil
				})
			}},
			{"Update profile", cliCommand(manager.Command{Kind: "update"})},
			{"Delete profile", func() error {
				return c.profileChoice("Delete profile", func(id string) error { return c.confirm(cliCommand(manager.Command{Kind: "removeProfile", ID: id}))() })
			}},
		}
		if manager.WebUIEnabled() {
			enabled, err := manager.OverridesEnabled()
			items = append(items, menuItem{currentValue("Config override", toggleValue(enabled, err)), c.overrideMenu})
		}
		return items
	})
}

func (c console) overrideMenu() error {
	return c.menu("Config override", "Back", func() []menuItem {
		state, err := manager.ReadOverrideSettings(context.Background())
		items := []menuItem{{currentValue("Config override", toggleValue(state.Enabled, err)), c.chooseSetting("Config override", state.Enabled, manager.Command{Kind: "setConfigOverrides"})}}
		selected := func(label string, active bool) string {
			if active {
				return menuTranslation()(label) + " ✓"
			}
			return label
		}
		if state.Ports {
			items = append(items, menuItem{currentValue("Proxy all ports", toggleValue(state.AllPorts, nil)), func() error {
				return c.menu("Proxy all ports", "Back", func() []menuItem {
					return []menuItem{{selected("On", state.AllPorts), selectOnce(cliAction("override", "ports", "all"))}, {selected("Off", !state.AllPorts), selectOnce(cliAction("override", "ports", "config"))}}
				})
			}})
		}
		if state.Logs {
			items = append(items, menuItem{currentValue("Log level", displayLogLevel(state.LogLevel)), func() error {
				return c.menu("Log level", "Back", func() []menuItem {
					levels := []menuItem{{selected("Default", state.LogLevel == ""), selectOnce(cliAction("override", "log", "default"))}}
					for _, level := range []string{"trace", "debug", "info", "warn", "error", "fatal", "panic"} {
						levels = append(levels, menuItem{selected(level, level == state.LogLevel), selectOnce(cliAction("override", "log", level))})
					}
					return levels
				})
			}})
		}
		return items
	})
}

func displayLogLevel(level string) string {
	if level == "" {
		return "Default"
	}
	return level
}

func currentWebUIBind() string {
	site, err := store.Read[server.Site](filepath.Join(manager.ConfigDir, "host.json"))
	if err == nil {
		return site.Bind
	}
	mode, _ := store.Read[manager.CLIMode](manager.CLIModePath)
	if mode.Bind != "" {
		return mode.Bind
	}
	return server.DefaultBind
}

func (c console) webUIMenu() error {
	return c.menu("WebUI management", "Back", func() []menuItem {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		services, serviceErr := platform.ReadPanelStatus(ctx)
		healthy := serviceErr == nil && services.WebUI == "running" && services.Worker == "running" && manager.WaitApp(ctx, version) == nil
		host, port, err := net.SplitHostPort(currentWebUIBind())
		if err != nil {
			host, port = "Could not read status", "Could not read status"
		}
		site, _ := store.Read[server.Site](filepath.Join(manager.ConfigDir, "host.json"))
		credentialStatus := site.Username
		if credentialStatus == "" {
			credentialStatus = menuTranslation()("First-time setup required")
		}
		return []menuItem{
			{currentValue("Service status", toggleValue(healthy, serviceErr)), func() error {
				fmt.Println(currentWebUIBind())
				if manager.WebUIEnabled() {
					site, err := store.Read[server.Site](filepath.Join(manager.ConfigDir, "host.json"))
					if err != nil {
						return err
					}
					if err := printSiteURL(site); err != nil {
						return err
					}
				}
				return run([]string{"status"})
			}},
			{"Enable WebUI", cliAction("init", "--webui=true")}, {"Disable WebUI", cliAction("init", "--webui=false")},
			{currentValue("Listen address", host), func() error { return c.editListener(true) }},
			{currentValue("Listen port", port), func() error { return c.editListener(false) }},
			{currentValue("Change WebUI credentials", credentialStatus), func() error {
				username, err := c.text(menuTranslation()("Administrator username (Enter to keep current): "))
				if err != nil {
					return err
				}
				terminal, _ := unix.IoctlGetTermios(int(os.Stdin.Fd()), unix.TCGETS)
				password, err := promptPassword(c.input, terminal)
				if err != nil {
					return err
				}
				return changeWebUICredentials(strings.TrimSpace(username), password)
			}},
			{"Reset WebUI credentials", c.confirm(resetWebUICredentials)},
		}
	})
}

func (c console) editListener(address bool) error {
	host, port, err := net.SplitHostPort(currentWebUIBind())
	if err != nil {
		return err
	}
	prompt, value := "Listen port", port
	if address {
		prompt, value = "Listen address", host
	}
	text, err := c.text(fmt.Sprintf("%s [%s]: ", menuTranslation()(prompt), value))
	if err != nil || text == "" || text == value {
		return err
	}
	if address {
		host = strings.Trim(text, "[]")
	} else {
		port = text
	}
	return changeListener(net.JoinHostPort(host, port), nil)
}
