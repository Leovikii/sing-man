package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Leovikii/sing-man/internal/manager"
	"github.com/Leovikii/sing-man/internal/platform"
	"github.com/Leovikii/sing-man/internal/server"
	"github.com/Leovikii/sing-man/internal/store"
)

type tuiProfile struct{ id, name, address string }

type tuiSnapshot struct {
	preferences               manager.Preferences
	profiles                  []tuiProfile
	active                    string
	core                      platform.Core
	override                  manager.OverrideSettings
	panel                     platform.PanelStatus
	site                      server.Site
	bind                      string
	coreUpdate, appUpdate     manager.UpdateProgress
	initialized, web, hasSite bool
	coreKnown, bootKnown      bool
	boot, delay, direct       bool
	corePreview, appPreview   bool
	err                       error
}

func readTUISnapshot(ctx context.Context) tuiSnapshot {
	var state tuiSnapshot
	var prefsErr error
	if lock, err := manager.Lock(); err == nil {
		state.preferences, prefsErr = readPreferences()
		lock.Close()
	}
	mode, modeErr := store.Read[manager.CLIMode](manager.CLIModePath)
	state.initialized, state.web = modeErr == nil, mode.WebUI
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
	for _, profile := range local.Profiles {
		state.profiles = append(state.profiles, tuiProfile{profile.ID, profile.Name, profile.Address})
	}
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
	state, tone := "○ "+s.text("Off"), tuiMuted
	if enabled {
		state, tone = "● "+s.text("On"), tuiPositive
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
	case "Uninstall sing-box", "Uninstall Sing Man", "Delete profile", "Reset WebUI credentials":
		tone = tuiDanger
	case "Install / update", "Install update":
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
	command := manager.Command{Kind: "installUpdate", Target: target}
	if state.State == "available" {
		command.ExpectedVersion = state.Version
	} else if target == "app" {
		command.Kind = "checkUpdate"
	}
	action := s.command(command)
	if command.Kind == "checkUpdate" {
		return []tuiRow{s.heading(s.updateLine(target, display)), s.buttons(s.button("Check for updates", action))}
	}
	label := "Install update"
	if target == "core" {
		label = "Install / update"
	}
	return []tuiRow{
		s.heading(s.updateLine(target, display)),
		s.buttons(s.button("Check for updates", s.command(manager.Command{Kind: "checkUpdate", Target: target})),
			s.confirmed(label, display, action)),
	}
}

func (s *tui) kernelRows() []tuiRow {
	m := manager.Manager{Version: version}
	local := func(kind string) func(context.Context) error {
		return func(ctx context.Context) error { return m.RunLocal(ctx, kind, "") }
	}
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
	update[1].cells = append(update[1].cells, s.confirmed("Uninstall sing-box", "sing-box", s.command(manager.Command{Kind: "removeCore"})))
	start := s.action("Start", "Starting sing-box…", local("start"))
	start.tone = tuiAccent
	rows := []tuiRow{
		s.section("Service status"),
		s.heading("sing-box: " + s.coreStatus()),
		s.buttons(start, s.action("Stop", "Stopping sing-box…", local("stop")),
			s.action("Restart", "Restarting sing-box…", local("restart")),
			s.button("Logs", func() {
				s.task("Reading logs…", func(ctx context.Context) tuiResult {
					return tuiResult{title: "Logs", lines: manager.Logs(ctx)}
				})
			})),
	}
	if s.state.core.Version != "" && s.state.bootKnown {
		rows = append(rows, s.section("Startup"), s.toggle("Run at startup", s.state.boot, func(on bool) { bootSetting(true, on) }))
		if s.state.boot {
			rows = append(rows, s.toggle("Startup delay", s.state.delay, func(on bool) { bootSetting(false, on) }))
		}
	} else if !s.state.coreKnown || s.state.core.Version != "" {
		rows = append(rows, s.heading(s.text("Run at startup")+": "+s.text("Could not read status")))
	}
	rows = append(rows, s.section("Updates"),
		s.toggle("Download acceleration", !s.state.direct, func(enabled bool) {
			direct := !enabled
			s.command(manager.Command{Kind: "setCoreDirect", CoreDirect: &direct})()
		}),
		s.toggle("Include sing-box prereleases", s.state.corePreview, func(on bool) {
			s.command(manager.Command{Kind: "setUpdatePreview", Target: "core", CorePreview: &on})()
		}))
	return append(rows, update...)
}

func (s *tui) selectedProfile() tuiProfile {
	for _, profile := range s.state.profiles {
		if profile.id == s.profile {
			return profile
		}
	}
	return tuiProfile{}
}

func (s *tui) profileForm(profile tuiProfile) {
	title := "New profile"
	if profile.id != "" {
		title = "Edit profile"
	}
	s.form(title, "Saving profile…", []tuiField{{label: "Profile name", value: profile.name},
		{label: "Subscription URL", value: profile.address}}, func(ctx context.Context, values []string) tuiResult {
		return tuiResult{err: (manager.Manager{Version: version}).RunCommand(ctx, manager.Command{
			Kind: "saveProfile", ID: profile.id, Name: strings.TrimSpace(values[0]), Address: strings.TrimSpace(values[1]),
		})}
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
		if profile.id == s.state.active {
			marker = "● "
		}
		focus := "  "
		if profile.id == selected.id {
			focus = "› "
		}
		rows = append(rows, s.buttons(tuiCell{
			label: focus + marker + profile.name, profile: profile.id, action: func() { s.profile = profile.id },
		}))
	}
	makeActive := s.button("Set active", nil)
	edit, preview, remove := s.button("Edit profile", nil), s.button("Preview profile", nil), s.button("Delete profile", nil)
	update := s.button("Update profile", nil)
	if selected.id != "" {
		if selected.id != s.state.active {
			makeActive.action = s.command(manager.Command{Kind: "selectProfile", ID: selected.id})
		}
		edit.action = func() { s.profileForm(selected) }
		preview.action = func() {
			s.task("Reading configuration…", func(context.Context) tuiResult {
				raw, err := manager.ProfileContent(selected.id)
				if len(raw) == 0 {
					return tuiResult{title: "No saved configuration", err: err}
				}
				var pretty bytes.Buffer
				if json.Indent(&pretty, raw, "", "  ") == nil {
					raw = pretty.Bytes()
				}
				return tuiResult{title: "Preview profile", lines: strings.Split(string(raw), "\n"), err: err}
			})
		}
		remove = s.confirmed("Delete profile", selected.name, s.command(manager.Command{Kind: "removeProfile", ID: selected.id}))
		if selected.id == s.state.active && selected.address != "" {
			update.action = s.command(manager.Command{Kind: "update", ID: selected.id})
		}
	}
	create := s.button("New profile", func() { s.profileForm(tuiProfile{}) })
	create.tone = tuiAccent
	rows = append(rows, s.buttons(makeActive, create, edit),
		s.buttons(s.button("Import configuration", func() {
			s.form("Import configuration", "Importing configuration…", []tuiField{{label: "Configuration file"}}, func(ctx context.Context, values []string) tuiResult {
				path := strings.TrimSpace(values[0])
				return tuiResult{err: (manager.Manager{Version: version}).ImportLocal(ctx, filepath.Base(path), path)}
			})
		}), update), s.buttons(preview, remove))
	if s.state.web {
		settings := s.state.override
		rows = append(rows, s.section("Config override"), s.toggle("Config override", settings.Enabled, func(on bool) {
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
		first := !initialized()
		if err := configureWebUITo(ctx, enabled, bind, nil, io.Discard); err != nil {
			return err
		}
		if first {
			return manager.UpdateExistingCore(ctx)
		}
		return nil
	})
}

func (s *tui) webRows() []tuiRow {
	bind := s.state.bind
	if s.draftBind != "" {
		bind = s.draftBind
	}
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
	if !s.state.initialized {
		rows = append(rows, s.buttons(s.button("Use CLI without WebUI", func() { s.configureWeb(false, bind) })))
	}
	rows = append(rows, s.buttons(s.button("Edit listener", func() {
		s.form("Edit listener", "Saving listener…", []tuiField{{label: "Listen address", value: host}, {label: "Listen port", value: port}},
			func(ctx context.Context, values []string) tuiResult {
				bind := net.JoinHostPort(strings.Trim(strings.TrimSpace(values[0]), "[]"), strings.TrimSpace(values[1]))
				if !initialized() {
					var candidate server.Site
					if err := candidate.SetListener(bind, nil); err != nil {
						return tuiResult{err: err}
					}
					return tuiResult{draftBind: bind}
				}
				return tuiResult{err: changeSiteTo(ctx, func(site *server.Site) error { return site.SetListener(bind, nil) }, true, io.Discard)}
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
				err := changeSiteTo(ctx, func(site *server.Site) error {
					username := strings.TrimSpace(values[0])
					if username == "" {
						username = site.Username
					}
					return site.SetCredentials(server.Credentials{Username: username, Password: values[1]})
				}, false, io.Discard)
				return tuiResult{err: err}
			})
		}), s.confirmed("Reset WebUI credentials", target, func() {
			s.execute("Resetting credentials…", func(ctx context.Context) error {
				return changeSiteTo(ctx, func(site *server.Site) error { site.ClearCredentials(); return nil }, false, io.Discard)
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
	case "installError", "checkError":
		return name + ": " + s.text("Failed") + " · " + state.Error
	}
	return name + ": " + s.text("No update result")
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
	filled := max(0, percent/10)
	return label + "  " + strings.Repeat("━", filled) + strings.Repeat("─", 10-filled)
}
