package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Leovikii/sing-man/internal/configuration"

	"github.com/Leovikii/sing-man/internal/manager"
	"github.com/Leovikii/sing-man/internal/platform"
	"github.com/Leovikii/sing-man/internal/server"
	"github.com/Leovikii/sing-man/internal/store"
)

type tuiProfile = configuration.Profile

type tuiSnapshot struct {
	lines                   []string
	preferences             manager.Preferences
	profiles                []tuiProfile
	active                  string
	core                    platform.Core
	override                manager.OverrideSettings
	panel                   platform.PanelStatus
	site                    server.Site
	bind                    string
	coreUpdate, appUpdate   manager.UpdateProgress
	web, hasSite            bool
	coreKnown, bootKnown    bool
	boot, delay, direct     bool
	corePreview, appPreview bool
	err                     error
}

func readTUISnapshot(ctx context.Context) tuiSnapshot {
	var state tuiSnapshot
	var prefsErr error
	state.preferences, prefsErr = readPreferences()
	mode, modeErr := manager.ReadCLIMode()
	state.web = mode.WebUI
	state.site, state.err = store.Read[server.Site](filepath.Join(manager.ConfigDir, "host.json"))
	state.hasSite = state.err == nil
	state.bind = mode.Bind
	if state.hasSite {
		state.bind = state.site.Bind
	}
	if state.bind == "" {
		state.bind = server.DefaultBind
	}
	if errors.Is(state.err, os.ErrNotExist) && !state.web {
		state.err = nil
	}
	if !errors.Is(modeErr, os.ErrNotExist) {
		state.err = errors.Join(state.err, modeErr)
	}
	local, localErr := manager.LocalState()
	state.active = local.ActiveProfileID
	state.profiles = local.Profiles
	core, coreErr := platform.Read(ctx)
	state.core, state.coreKnown = core, coreErr == nil
	state.boot, state.delay = local.Boot != nil && *local.Boot, local.Delayed
	state.bootKnown = coreErr == nil && localErr == nil
	if state.coreKnown && core.Version != "" {
		delayed, err := platform.CoreBootDelayed(ctx)
		state.boot, state.delay = core.Boot || delayed, local.StartupDelay(core.Boot, delayed)
		state.bootKnown = localErr == nil && err == nil
		state.err = errors.Join(state.err, err)
	}
	if state.web {
		panel, panelErr := platform.ReadPanelStatus(ctx)
		settings, overrideErr := manager.ReadOverrideSettings(ctx)
		state.panel, state.override = panel, settings
		state.err = errors.Join(state.err, panelErr, overrideErr)
	}
	state.corePreview, state.direct = manager.UpdateOptions("core")
	state.appPreview, _ = manager.UpdateOptions("app")
	state.coreUpdate, state.appUpdate = manager.ReadUpdateProgress("core"), manager.ReadUpdateProgress("app")
	state.err = errors.Join(state.err, prefsErr, localErr, coreErr)
	return state
}

func (s *tui) heading(text string) tuiRow { return tuiRow{text: text} }

func (s *tui) section(title string) tuiRow { return tuiRow{section: s.text(title)} }

func (s *tui) button(label string, action func()) tuiCell {
	return tuiCell{label: "[ " + s.text(label) + " ]", action: action}
}

func (s *tui) buttons(cells ...tuiCell) tuiRow { return tuiRow{cells: cells} }

func (s *tui) toggle(label string, enabled bool, action func(bool)) tuiRow {
	state, tone := "[━○] "+s.text("Off"), tuiMuted
	if enabled {
		state, tone = "[●━] "+s.text("On"), tuiAccent
	}
	return s.buttons(tuiCell{
		label:  s.text(label),
		value:  state,
		tone:   tone,
		action: func() { action(!enabled) },
	})
}

func (s *tui) selectValue(label, value string, choices, names []string, apply func(string)) tuiRow {
	index := slices.Index(choices, value)
	if index < 0 {
		index = 0
	}
	return s.buttons(tuiCell{
		label: s.text(label),
		value: "‹ " + s.text(names[index]) + " ›",
		tone:  tuiAccent,
		turn:  func(step int) { apply(choices[(index+step+len(choices))%len(choices)]) },
	})
}

func (s *tui) command(command manager.Command) func() {
	activity := "Saving settings…"
	switch command.Kind {
	case "checkUpdate":
		activity = "Checking for updates…"
	case "installUpdate":
		activity = "Scheduling update…"
	case "cleanDirectory":
		activity = "Resetting…"
	case "removeCore":
		activity = "Uninstalling sing-box…"
	case "update":
		activity = "Updating subscription…"
	case "selectProfile":
		activity = "Applying configuration…"
	case "removeProfile":
		activity = "Deleting profile…"
	}
	return func() {
		s.task(activity, func(ctx context.Context) tuiResult {
			result := tuiResult{err: (manager.Manager{Version: version}).RunCommand(ctx, command)}
			if result.err == nil && command.Kind == "cleanDirectory" && command.Target == "data" {
				result.exit = true
			}
			if result.err == nil && command.Kind == "installUpdate" {
				result.update = command.Target
			}
			return result
		})
	}
}

func (s *tui) action(label, activity string, apply func(context.Context) error) tuiCell {
	return s.button(label, func() { s.execute(activity, apply) })
}

func (s *tui) confirmed(label, target string, action func()) tuiCell {
	tone := tuiNeutral
	switch label {
	case "Clean working directory", "Clean data folder", "Uninstall sing-box", "Uninstall Sing Man", "Delete profile", "Reset WebUI credentials":
		tone = tuiDanger
	case "Download kernel", "Install update":
		tone = tuiAccent
	}
	cell := s.button(label, func() {
		s.confirm(label, target, action)
		s.modal.danger = tone == tuiDanger
	})
	cell.tone = tone
	return cell
}

func (s *tui) updateRows(target, display string) []tuiRow {
	state := s.state.coreUpdate
	if target == "app" {
		state = s.state.appUpdate
	}
	if state.State == "updating" {
		return []tuiRow{s.heading(s.updateStatus(target, display, state.Percent))}
	}
	command := manager.Command{Kind: "checkUpdate", Target: target}
	label := "Check for updates"
	if target == "core" && s.state.coreKnown && s.state.core.Version == "" {
		label, command.Kind = "Download kernel", "installUpdate"
	} else if state.State == "available" {
		label, command.Kind, command.ExpectedVersion = "Install update", "installUpdate", state.Version
	}
	cell := s.button(label, s.command(command))
	if command.Kind == "installUpdate" {
		cell = s.confirmed(label, display+" "+state.Version, s.command(command))
		if command.ExpectedVersion != "" {
			cell.label = "[ " + s.text("Update to") + " " + state.Version + " ]"
		}
	}
	return []tuiRow{s.heading(s.updateLine(target, display)), s.buttons(cell)}
}

func (s *tui) serviceButton(kind string) tuiCell {
	label, activity := "Start", "Starting sing-box…"
	if kind == "stop" {
		label, activity = "Stop", "Stopping sing-box…"
	} else if kind == "restart" {
		label, activity = "Restart", "Restarting sing-box…"
	}
	return s.action(label, activity, func(ctx context.Context) error { return (manager.Manager{Version: version}).RunLocal(ctx, kind, "") })
}

func (s *tui) directory(target string) tuiRow {
	label, message := "Clean working directory", s.text("Delete all files in the working directory?")+" "+s.state.core.WorkDir
	if target == "data" {
		label, message = "Clean data folder", s.text("Delete all settings, profiles and credentials and stop WebUI?")
	}
	cell := s.confirmed(label, message, s.command(manager.Command{Kind: "cleanDirectory", Target: target}))
	if !s.state.coreKnown || s.state.core.Running {
		cell.action = nil
	}
	return s.buttons(cell)
}

func (s *tui) kernelRows() []tuiRow {
	bootSetting := func(boot bool, on bool) {
		command := manager.Command{Kind: "saveSettings"}
		if boot {
			command.Settings.Autostart = &on
		} else {
			command.Settings.Delay = &on
		}
		s.command(command)()
	}
	update := s.updateRows("core", "sing-box")
	if len(update) > 1 && s.state.core.Version != "" {
		update[1].cells = append(update[1].cells, s.confirmed("Uninstall sing-box", "sing-box", s.command(manager.Command{Kind: "removeCore"})))
	}
	toggle := "start"
	if s.state.core.Running {
		toggle = "stop"
	}
	rows := []tuiRow{s.section("Service status"), s.heading("sing-box: " + s.coreStatus()), s.buttons(s.serviceButton(toggle), s.serviceButton("restart"))}
	if s.state.core.Version != "" && s.state.bootKnown {
		rows = append(rows, s.section("Startup"), s.toggle("Run at startup", s.state.boot, func(on bool) { bootSetting(true, on) }))
		if s.state.boot {
			rows = append(rows, s.toggle("Startup delay", s.state.delay, func(on bool) { bootSetting(false, on) }))
		}
	} else if !s.state.coreKnown || s.state.core.Version != "" {
		rows = append(rows, s.heading(s.text("Run at startup")+": "+s.text("Could not read status")))
	}
	rows = append(rows, s.section("Kernel"),
		s.toggle("Download acceleration", !s.state.direct, func(enabled bool) {
			direct := !enabled
			s.command(manager.Command{Kind: "setCoreDirect", CoreDirect: &direct})()
		}),
		s.toggle("Include sing-box prereleases", s.state.corePreview, func(on bool) {
			s.command(manager.Command{Kind: "setUpdatePreview", Target: "core", CorePreview: &on})()
		}))
	if s.state.core.WorkDir != "" {
		rows = append(rows, s.directory("work"))
	}
	return append(rows, update...)
}

func (s *tui) selectedProfile() tuiProfile {
	for _, profile := range s.state.profiles {
		if profile.ID == s.profile {
			return profile
		}
	}
	return tuiProfile{}
}

func (s *tui) profileForm(profile tuiProfile) {
	title := "New profile"
	if profile.ID != "" {
		title = "Edit profile"
	}
	fields := []tuiField{{label: "Profile name", value: profile.Name}, {label: "Subscription URL", value: profile.Address}}
	if profile.Source == "local" {
		fields[1] = tuiField{label: "Replacement file (optional)"}
	}
	s.form(title, "Saving profile…", fields, func(ctx context.Context, values []string) tuiResult {
		if profile.Source == "local" && strings.TrimSpace(values[1]) != "" {
			return tuiResult{err: (manager.Manager{Version: version}).SaveLocal(ctx, profile.ID, strings.TrimSpace(values[0]), strings.TrimSpace(values[1]))}
		}
		return tuiResult{err: (manager.Manager{Version: version}).RunCommand(ctx, manager.Command{
			Kind: "saveProfile", Source: profile.Source, ID: profile.ID, Name: strings.TrimSpace(values[0]), Address: strings.TrimSpace(values[1]),
		})}
	})
}

var profileSources = []string{"local", "subscription", "nodes"}
var sourceLabels = []string{"Local configuration", "Remote configuration", "Remote nodes"}

func (s *tui) newProfile() {
	s.form("New profile", "Saving profile…", []tuiField{{label: "Source", value: "local", choices: profileSources}, {label: "Profile name"}, {label: "Configuration file"}}, func(ctx context.Context, values []string) tuiResult {
		m := manager.Manager{Version: version}
		name, input := strings.TrimSpace(values[1]), strings.TrimSpace(values[2])
		if values[0] == "local" {
			if name == "" {
				name = filepath.Base(input)
			}
			return tuiResult{err: m.ImportLocal(ctx, name, input)}
		}
		return tuiResult{err: m.RunCommand(ctx, manager.Command{Kind: "saveProfile", Name: name, Source: values[0], Address: input})}
	})
}

func (s *tui) configurationRows() []tuiRow {
	selected := s.selectedProfile()
	rows := []tuiRow{s.section("Configuration management")}
	if len(s.state.profiles) == 0 {
		rows = append(rows, s.heading(s.text("No profiles")))
	}
	for _, profile := range s.state.profiles {
		marker := "  "
		if profile.ID == s.state.active {
			marker = "● "
		}
		focus := "  "
		if profile.ID == selected.ID {
			focus = "› "
		}
		updated := ""
		if t, err := time.Parse(time.RFC3339, profile.UpdatedAt); err == nil {
			updated = t.Local().Format("2006-01-02 15:04")
		}
		rows = append(rows, s.buttons(tuiCell{
			label: focus + marker + profile.Name, value: updated, profile: profile.ID, action: func() {
				s.profile = profile.ID
				if profile.ID != s.state.active {
					s.command(manager.Command{Kind: "selectProfile", ID: profile.ID})()
				}
			},
		}))
	}
	rows = append(rows, s.buttons(s.button("New profile", s.newProfile)))
	if selected.ID != "" {
		summary := ""
		if i := slices.Index(profileSources, selected.Source); i >= 0 {
			summary = s.text(sourceLabels[i])
		}
		if selected.Source == "nodes" {
			summary += fmt.Sprintf("  %s %d", s.text("Nodes"), selected.NodeCount)
		}
		rows = append(rows, s.section("Details"), s.heading(summary))
		var usage []string
		for _, field := range []struct {
			label string
			value *int64
		}{{"Used", selected.Used}, {"Total", selected.Total}} {
			if field.value != nil {
				n := float64(*field.value)
				for _, unit := range []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB", "EiB"} {
					if n < 1024 || unit == "EiB" {
						usage = append(usage, fmt.Sprintf("%s %.3g %s", s.text(field.label), n, unit))
						break
					}
					n /= 1024
				}
			}
		}
		if selected.Expire != nil {
			usage = append(usage, s.text("Expires")+" "+time.Unix(*selected.Expire, 0).Format("2006-01-02"))
		}
		if len(usage) > 0 {
			rows = append(rows, s.heading(strings.Join(usage, "  ")))
		}
		edit, preview, remove := s.button("Edit", nil), s.button("Preview", nil), s.button("Delete", nil)
		update := s.button("Update", nil)
		edit.action = func() { s.profileForm(selected) }
		preview.action = func() {
			s.task("Reading configuration…", func(context.Context) tuiResult {
				raw, err := manager.ProfileContent(selected.ID)
				view := configuration.ProfileView(raw, true)
				if err != nil || view == nil {
					return tuiResult{err: errors.New("Could not read configuration")}
				}
				return tuiResult{lines: strings.Split(view["content"], "\n")}
			})
		}
		if selected.ID != s.state.active || s.state.coreKnown && !s.state.core.Running {
			remove = s.confirmed("Delete profile", selected.Name, s.command(manager.Command{Kind: "removeProfile", ID: selected.ID}))
		}
		if selected.Address != "" {
			update.action = s.command(manager.Command{Kind: "update", ID: selected.ID})
		}
		remove.label = s.button("Delete", nil).label
		actions := []tuiCell{preview}
		if update.action != nil {
			actions = append(actions, update)
		}
		rows = append(rows, s.buttons(append(actions, edit, remove)...))
	}
	if s.state.web && selected.ID == s.state.active {
		settings := s.state.override
		rows = append(rows, s.section("Config override"), s.toggle("Enabled", settings.Enabled, func(on bool) {
			value := "off"
			if on {
				value = "on"
			}
			s.command(manager.Command{Kind: "setConfigOverrides", Value: value})()
		}))
		if settings.Enabled && settings.Ports {
			rows = append(rows, s.toggle("Proxy all ports", settings.AllPorts, func(on bool) {
				value := "config"
				if on {
					value = "all"
				}
				s.command(manager.Command{Kind: "mode", Value: value})()
			}))
		}
		if settings.Enabled && settings.Logs {
			rows = append(rows, s.selectValue("Log level", settings.LogLevel,
				[]string{"", "trace", "debug", "info", "warn", "error", "fatal", "panic"},
				[]string{"Default", "trace", "debug", "info", "warn", "error", "fatal", "panic"},
				func(value string) { s.command(manager.Command{Kind: "setLogLevel", Value: value})() }))
		}
	}
	return rows
}

func (s *tui) configureWeb(enabled bool, bind string) {
	activity := "Disabling WebUI…"
	if enabled {
		activity = "Enabling WebUI…"
	}
	s.execute(activity, func(ctx context.Context) error {
		return configureWebUITo(ctx, enabled, bind, nil, io.Discard)
	})
}

func (s *tui) webRows() []tuiRow {
	bind := s.state.bind
	host, port, _ := net.SplitHostPort(bind)
	site := s.state.site
	site.Bind = bind
	panel, _ := site.PanelBind()
	_, panelPort, _ := net.SplitHostPort(panel)
	if panelPort == "" {
		panelPort = "—"
	}
	rows := []tuiRow{
		s.section("WebUI"),
		s.toggle("WebUI", s.state.web, func(on bool) { s.configureWeb(on, bind) }),
		s.heading(s.text("Listen address") + ": " + host + "   " + s.text("Listen port") + ": " + port),
		s.heading(s.text("Dashboard port") + ": " + panelPort),
	}
	if s.state.web {
		if authority, _, err := site.Access(); err == nil {
			rows = append(rows, s.heading(fmt.Sprintf(s.text("WebUI address: %s"), "http://"+authority+"/")))
		}
	}
	rows = append(rows, s.buttons(s.button("Edit listener", func() {
		s.form("Edit listener", "Saving listener…", []tuiField{{label: "Listen address", value: host}, {label: "Listen port", value: port}},
			func(ctx context.Context, values []string) tuiResult {
				bind := net.JoinHostPort(strings.Trim(strings.TrimSpace(values[0]), "[]"), strings.TrimSpace(values[1]))
				return tuiResult{err: changeListener(ctx, io.Discard, bind, nil)}
			})
	})))
	if s.state.hasSite {
		target := site.Username
		if target == "" {
			target = "WebUI"
		}
		rows = append(rows, s.section("Credentials"), s.buttons(s.button("Change WebUI credentials", func() {
			s.form("Change WebUI credentials", "Saving credentials…", []tuiField{{label: "Administrator username", value: site.Username},
				{label: "New password", password: true}, {label: "Confirm password", password: true}}, func(ctx context.Context, values []string) tuiResult {
				if values[1] != values[2] {
					return tuiResult{err: errors.New("The new passwords do not match")}
				}
				err := changeWebUICredentials(ctx, io.Discard, strings.TrimSpace(values[0]), values[1])
				return tuiResult{err: err}
			})
		}), s.confirmed("Reset WebUI credentials", target, func() {
			s.execute("Resetting credentials…", func(ctx context.Context) error {
				return resetWebUICredentials(ctx, io.Discard)
			})
		})))
	}
	return rows
}

func (s *tui) systemRows() []tuiRow {
	rows := []tuiRow{
		s.section("Appearance"),
		s.selectValue("Language", s.state.preferences.Language,
			[]string{"system", "en", "zh-Hans"}, []string{"Follow system", "English", "简体中文"}, func(value string) {
				s.execute("Saving language…", func(context.Context) error {
					return changePreferences(func(prefs *manager.Preferences) { prefs.Language = value })
				})
			}),
		s.selectValue("Color scheme", s.state.preferences.Color,
			[]string{"pink", "mauve", "blue"}, []string{"Pink", "Purple", "Blue"}, func(value string) {
				s.execute("Saving color scheme…", func(context.Context) error {
					return changePreferences(func(prefs *manager.Preferences) { prefs.Color = value })
				})
			}),
		s.section("Program management"),
		s.toggle("Include Sing Man prereleases", s.state.appPreview, func(on bool) {
			s.command(manager.Command{Kind: "setUpdatePreview", Target: "app", CorePreview: &on})()
		}),
	}
	rows = append(rows, s.updateRows("app", "Sing Man")...)
	rows = append(rows, s.directory("data"))
	return append(rows, s.buttons(
		s.confirmed("Uninstall Sing Man", "Sing Man", func() {
			s.task("Uninstalling Sing Man…", func(ctx context.Context) tuiResult { return tuiResult{exit: true, err: manager.Uninstall(ctx)} })
		})))
}

func (s *tui) coreStatus() string {
	if !s.hasState {
		return s.text("Loading…")
	}
	core := s.state.core
	if !s.state.coreKnown {
		return s.text("Could not read status")
	}
	if core.Version == "" {
		return s.text("Not installed")
	}
	if core.Running {
		return "● " + s.text("Running") + " " + core.Version
	}
	return s.text("Stopped") + " " + core.Version
}

func (s *tui) updateLine(target, name string) string {
	state := s.state.coreUpdate
	if target == "app" {
		state = s.state.appUpdate
	}
	switch state.State {
	case "updating":
		if state.Percent >= 100 {
			return name + ": " + s.text("Installing…")
		}
		return fmt.Sprintf("%s: %s %d%%", name, s.text("Downloading…"), state.Percent)
	case "available":
		return name + ": " + s.text("Update available") + " " + state.Version
	case "latest":
		return name + ": " + s.text("Up to date") + " " + state.Version
	case "success":
		return name + ": " + s.text("Operation completed") + " " + state.Version
	case "checkError":
		return name + " " + s.text("Update check failed")
	case "installError":
		return name + " " + s.text("Failed")
	}
	if target == "app" {
		return name + " " + version
	}
	if s.state.core.Version == "" {
		return name + ": " + s.text("Not installed")
	}
	return name + " " + s.state.core.Version
}

func (s *tui) statusLine() string {
	if s.state.coreUpdate.State == "updating" {
		return s.updateStatus("core", "sing-box", s.state.coreUpdate.Percent)
	}
	if s.state.appUpdate.State == "updating" {
		return s.updateStatus("app", "Sing Man", s.state.appUpdate.Percent)
	}
	if s.showActivity() {
		return s.text(s.activity)
	}
	if s.feedbackErr {
		return "✗ " + s.text(s.feedback)
	}
	if s.state.err != nil && !s.busy {
		return "✗ " + s.state.err.Error()
	}
	if s.feedback == "Operation completed" {
		return "✓ " + s.text(s.feedback)
	}
	return s.text(s.feedback)
}

func (s *tui) showActivity() bool {
	return s.busy && !s.quitWhenReady && s.state.coreUpdate.State != "updating" && s.state.appUpdate.State != "updating"
}

func (s *tui) updateStatus(target, name string, percent int) string {
	label := s.updateLine(target, name)
	if percent >= 100 {
		return label
	}
	filled := min(10, max(0, percent/10))
	return label + "  " + strings.Repeat("━", filled) + strings.Repeat("─", 10-filled)
}
