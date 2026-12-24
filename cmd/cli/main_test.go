package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Leovikii/sing-man/internal/manager"
	"github.com/Leovikii/sing-man/internal/server"
)

func TestMissingStableRelease(t *testing.T) {
	var screen tui
	screen.state.preferences.Language = "zh-Hans"
	screen.state.appUpdate = manager.UpdateProgress{State: "checkError", Error: "No stable release available"}
	if got := screen.updateLine("app", "Sing Man"); got != "Sing Man 暂无正式版" {
		t.Fatal(got)
	}
}

func TestTUISingleColumnProfiles(t *testing.T) {
	s := newTUI(t.Context())
	defer s.cancel()
	s.hasState = true
	s.state.web = true
	s.selectTab(1)
	for _, w := range []int{32, 80, 84, 107, 108, 132, 160} {
		s.state.profiles = nil
		s.selectTab(1)
		draw := func() string {
			var b bytes.Buffer
			if err := s.draw(&b, w, 18); err != nil || s.width != min(w-1, 84) {
				t.Fatal(w, err)
			}
			return b.String()
		}
		if strings.Contains(draw(), s.text("Config override")) {
			t.Fatal("override visible without a profile")
		}
		s.newProfile()
		draw()
		s.modal = nil
		for i := range 40 {
			id := string(rune('A' + i))
			s.state.profiles = append(s.state.profiles, tuiProfile{ID: id, Name: "Item" + id, Source: "local"})
		}
		s.state.profiles[39].Name = "Last"
		s.profile = s.state.profiles[39].ID
		s.focusProfile()
		if !strings.Contains(draw(), "Last") || s.profileStart == 0 {
			t.Fatal("focus lost", w)
		}
		for _, hit := range s.hits {
			if hit.left < 1 || hit.right > w-1 {
				t.Fatal("hit outside viewport", w, hit)
			}
		}
	}
}

func TestTUIManageInactiveProfile(t *testing.T) {
	s := newTUI(t.Context())
	defer s.cancel()
	profiles := make([]tuiProfile, 80)
	for i := range profiles {
		id := string(rune('一' + i))
		profiles[i] = tuiProfile{ID: id, Name: "Profile " + id, Source: "subscription", Address: "https://example.org/" + id}
	}
	s.applySnapshot(tuiSnapshot{profiles: profiles, active: profiles[0].ID, web: true})
	s.selectTab(1)
	key := func(k string) { s.handle(tuiInput{key: k}) }
	draw := func() string {
		var b strings.Builder
		if err := s.draw(&b, 80, 24); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	draw()
	page := s.profilePage
	key("pagedown")
	key("down")
	p := profiles[s.profileIndex]
	if p.ID == s.state.active || s.profileIndex != page+1 {
		t.Fatal("did not page")
	}
	frame := draw()
	if page != s.profilePage || !strings.Contains(frame, p.Name) || !strings.Contains(frame, s.text("New profile")) || strings.Contains(frame, s.text("Config override")) {
		t.Fatal(frame)
	}
	key("right")
	key("right")
	key("right")
	key("right")
	key("enter")
	if s.modal == nil || s.modal.fields[1].value != p.Address || s.modal.canSubmit() {
		t.Fatal("wrong edit target or unchanged form enabled")
	}
	key("escape")
	key("right")
	key("enter")
	if s.modal == nil || s.modal.message != p.Name || s.modal.focus != 0 {
		t.Fatal("wrong delete target")
	}
	key("escape")
	key("escape")
	if s.row != 1 || s.profile != p.ID || s.state.active != profiles[0].ID || s.busy {
		t.Fatal("lost selection")
	}
}

func TestTUIProfileClock(t *testing.T) {
	s := newTUI(t.Context())
	defer s.cancel()
	s.state.preferences.Language = "en"
	s.profileTimes = make([]profileStamp, 1)
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.Local)
	for age, want := range map[time.Duration]string{0: "Just now", time.Minute: "1m ago", time.Hour: "1h ago", 24 * time.Hour: "12/16 12:00", 365 * 24 * time.Hour: "2025/12/17"} {
		if got := s.profileTime(now.Add(-age).Format(time.RFC3339), now, 0); got != want {
			t.Fatal(age, got)
		}
	}
	if !s.nextProfileTime.Equal(now.Add(time.Minute)) || s.profileTime("bad", now, 0) != "" {
		t.Fatal("clock")
	}
}

func TestTUIRequiredFields(t *testing.T) {
	s := newTUI(t.Context())
	defer s.cancel()
	s.newProfile()
	m := s.modal
	if m.canSubmit() || m.fields[0].value != "subscription" || m.fields[2].label != "Subscription URL" || m.fields[1].optional {
		t.Fatal("expected remote configuration with required name and URL")
	}
	m.turnSource(-1)
	m.fields[2].value = "/tmp/config.json"
	if !m.canSubmit() {
		t.Fatal("filename default")
	}
	for range 2 {
		m.turnSource(1)
		m.fields[1].value = "name"
		if m.canSubmit() {
			t.Fatal("missing address")
		}
		m.fields[2].value = "https://example.org"
		if !m.canSubmit() {
			t.Fatal("valid remote form")
		}
	}
	s.profileForm(tuiProfile{ID: "a", Name: "local", Source: "local"})
	s.modal.fields[0].value = "renamed"
	if !s.modal.canSubmit() {
		t.Fatal("rename requires replacement file")
	}
}

func TestTUIPreferenceAfterPendingRead(t *testing.T) {
	path := preferencesFile
	t.Cleanup(func() { preferencesFile = path })
	preferencesFile = filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(preferencesFile, []byte(`{"appearance":{"colorScheme":"pink"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	screen := newTUI(t.Context())
	defer screen.cancel()
	events := make(chan string, 2)
	screen.events = events
	screen.readPending = true
	events <- "preferences"
	screen.collect()
	screen.snapshots <- tuiSnapshot{preferences: manager.Preferences{Theme: "light", Color: "blue"}}
	if !screen.collect() || screen.state.preferences.Color != "pink" || screen.readPending {
		t.Fatal("stale appearance or redundant snapshot")
	}
}

func TestTUIToggle(t *testing.T) {
	s := newTUI(t.Context())
	defer s.cancel()
	for _, lang := range []string{"en", "zh-Hans"} {
		s.state.preferences.Language = lang
		for enabled, want := range map[bool]string{true: "[━●] " + s.text("On"), false: "[○━] " + s.text("Off")} {
			next := enabled
			cell := s.toggle("WebUI", enabled, func(on bool) { next = on }).cells[0]
			cell.action()
			if cell.value != want || next == enabled || (cell.tone == tuiAccent) != enabled {
				t.Fatal(lang, cell.value, next)
			}
		}
	}
}

func TestWebUIBindChangeCanTakeOverRunningPanelPort(t *testing.T) {
	panel, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer panel.Close()
	before := server.Site{Bind: "127.0.0.1:9091", PanelPort: panel.Addr().(*net.TCPAddr).Port}
	after := before
	if err := after.SetListener(panel.Addr().String(), nil); err != nil {
		t.Fatal(err)
	}
	if err := checkWebUIBindChange(before, after, true); err != nil {
		t.Fatalf("running WebUI cannot take over its own panel port: %v", err)
	}
	if err := checkWebUIBindChange(before, after, false); err == nil {
		t.Fatal("an occupied port was accepted when the WebUI was stopped")
	}
}

func TestPrintWebUIAccess(t *testing.T) {
	site := server.Site{Bind: "[::]:9091", Names: []string{"192.0.2.10"}}
	translate := func(s string) string { return s }
	var out bytes.Buffer
	if err := printWebUIAccess(&out, site, translate); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != "\nWebUI address: http://192.0.2.10:9091/\nOpen the WebUI to set your administrator username and password.\n" {
		t.Fatalf("unexpected initialization output: %q", got)
	}
	out.Reset()
	site.Username = "admin"
	if err := printWebUIAccess(&out, site, translate); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); !strings.Contains(got, "sing-man webui passwd") || strings.Contains(got, "WebUI password:") {
		t.Fatalf("unexpected existing-credential output: %q", got)
	}
	r, w := io.Pipe()
	r.Close()
	defer w.Close()
	if err := printWebUIAccess(w, site, translate); err == nil || !strings.Contains(err.Error(), "sing-man webui passwd") {
		t.Fatalf("failed output must leave reset guidance: %v", err)
	}
}

func TestTUIWebUIHasOneSwitch(t *testing.T) {
	for _, lang := range []string{"en", "zh-Hans"} {
		for _, enabled := range []bool{false, true} {
			screen := newTUI(context.Background())
			screen.applySnapshot(tuiSnapshot{web: enabled, preferences: manager.Preferences{Theme: "system", Language: lang}})
			if screen.tab != 0 {
				t.Fatal("expected Kernel on entry")
			}
			screen.selectTab(2)
			if !enabled && len(screen.webRows()) != 3 {
				t.Fatal("inactive controls")
			}
			var frame bytes.Buffer
			if err := screen.draw(&frame, 80, 24); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(frame.String(), "仅使用 CLI") || strings.Contains(frame.String(), "Use CLI without WebUI") || !strings.Contains(frame.String(), screen.text(map[bool]string{true: "On", false: "Off"}[enabled])) {
				t.Fatal(frame.String())
			}
			screen.cancel()
		}
	}
}

func TestTUIReadonlyClose(t *testing.T) {
	screen := newTUI(context.Background())
	defer screen.cancel()
	screen.tab, screen.row, screen.col = 1, 2, 1
	for _, title := range []string{"Working directory", ""} {
		for _, input := range []string{"\x1b", "q", "\x1b[<0;28;5M"} {
			screen.modal = &tuiModal{title: title, pager: true, lines: []string{`"log": {}`}}
			if err := screen.draw(io.Discard, 32, 24); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(screen.lastFrame, `"log": {}`) || strings.Contains(screen.lastFrame, "?1000l") ||
				!strings.Contains(screen.lastFrame, "×") || len(screen.hits) != 1 {
				t.Fatal(screen.lastFrame)
			}
			decoder := tuiDecoder{buffer: []byte(input)}
			event, ok := decoder.next(true)
			screen.handle(event)
			if !ok || screen.modal != nil || screen.quit || screen.tab != 1 || screen.row != 2 || screen.col != 1 {
				t.Fatalf("%q failed to close only %q", input, title)
			}
		}
	}
}

func TestTUILanguageAndNavigation(t *testing.T) {
	locale := map[string]string{"LC_ALL": "en_US.UTF-8", "LC_MESSAGES": "zh_CN.UTF-8"}
	get := func(key string) string { return locale[key] }
	if menuLocale("system", get) != "en" || menuLocale("zh-Hans", get) != "zh-Hans" {
		t.Fatal("explicit language or LC_ALL priority was ignored")
	}
	delete(locale, "LC_ALL")
	if menuLocale("system", get) != "zh-Hans" || menuLocale("system", func(string) string { return "" }) != "en" {
		t.Fatal("system language detection or fallback is incorrect")
	}
	screen := newTUI(context.Background())
	defer screen.cancel()
	screen.hasState = true
	screen.state.preferences = manager.Preferences{Language: "zh-Hans"}
	decoder := tuiDecoder{buffer: []byte("2\t")}
	for range 2 {
		event, ok := decoder.next(false)
		if !ok {
			t.Fatal("expected a navigation key")
		}
		screen.handle(event)
	}
	if screen.tab != 2 {
		t.Fatalf("expected WebUI tab, got %d", screen.tab)
	}
	var frame bytes.Buffer
	if err := screen.draw(&frame, 80, 24); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(frame.String(), "2 配置") || tuiTabs[3] != "App" || screen.text(tuiTabs[3]) != "应用" {
		t.Fatal("Chinese tabs are missing")
	}
	lastTab := screen.hits[3]
	screen.handle(tuiInput{key: "mouse", x: lastTab.left, y: lastTab.y})
	if screen.tab != 3 {
		t.Fatal("mouse did not switch tabs")
	}
	confirmed := false
	screen.confirm("Uninstall Sing Man", "Sing Man", func() { confirmed = true })
	screen.handle(tuiInput{key: "enter"})
	if confirmed || screen.modal != nil {
		t.Fatal("destructive confirmation must default to cancel")
	}
}

func TestTUIBracketedPasteAndGraphemeEditing(t *testing.T) {
	var decoder tuiDecoder
	for _, chunk := range []string{"\x1b[20", "0~q2e", "\u0301\x1b[20", "1~"} {
		decoder.buffer = append(decoder.buffer, chunk...)
		if event, ok := decoder.next(false); ok {
			if chunk != "1~" || event.key != "paste" || event.text != "q2e\u0301" {
				t.Fatalf("paste escaped the input decoder: %+v", event)
			}
			field := tuiField{password: true}
			field.edit(event)
			field.edit(tuiInput{key: "backspace"})
			masked, _ := field.window(5)
			if field.value != "q2" || masked != "••" {
				t.Fatalf("character deletion or masking failed: %q, %q", field.value, masked)
			}
			return
		}
	}
	t.Fatal("no paste event received")
}

func TestTUIRejectsNonInteractiveInput(t *testing.T) {
	in, out, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	defer out.Close()
	if interactiveTerminal(in, out, "vt100") || interactiveTerminal(os.Stdin, os.Stdout, "dumb") {
		t.Fatal("started TUI without two supported terminal streams")
	}
}

func TestTUIDecoderDropsControlStringsAndCancelsPaste(t *testing.T) {
	decoder := tuiDecoder{buffer: []byte("\x1b]ignored q4\x1b")}
	if _, ok := decoder.next(false); ok || !decoder.controlString {
		t.Fatal("partial OSC escaped into normal input")
	}
	decoder.buffer = append(decoder.buffer, []byte("\\\x1bq\x1b[12\x1b[A")...)
	if event, ok := decoder.next(false); !ok || event.key != "up" {
		t.Fatalf("OSC, Alt or malformed CSI consumed the next arrow: %+v", event)
	}
	decoder.buffer = []byte("\x1b[200~q4\x03")
	if event, ok := decoder.next(false); !ok || event.key != "interrupt" || decoder.paste {
		t.Fatalf("Ctrl+C failed to leave paste mode: %+v", event)
	}
	decoder.buffer = []byte("\x1b[200~" + strings.Repeat("q", maxTUIInput+1) + "\x1b[201~4")
	if event, ok := decoder.next(false); !ok || event.key != "pasteCancelled" || decoder.paste {
		t.Fatalf("oversized paste was not discarded: %+v", event)
	}
	if event, ok := decoder.next(false); !ok || event.text != "4" {
		t.Fatalf("input did not resume after the paste: %+v", event)
	}
}

func TestTUILayoutWrapsEqualButtonsAndUsesSharedPalette(t *testing.T) {
	screen := newTUI(context.Background())
	defer screen.cancel()
	rows := []tuiRow{screen.section("Appearance"), screen.buttons(
		tuiCell{label: "操作"}, tuiCell{label: "Long button"}, tuiCell{label: "OK"},
	)}
	lines := tuiCardLines(rows, 25)
	if len(lines) != 4 || lines[1].end != 2 || lines[2].first != 2 ||
		lines[1].buttonWidth != 11 || lines[2].buttonWidth != 11 {
		t.Fatalf("unexpected equal-width button wrap: %+v", lines)
	}
	screen.state.preferences.Color = "mauve"
	screen.trueColor = true
	if got := screen.color(tuiAccent); got != "\x1b[38;2;203;166;247m" {
		t.Fatalf("wrong Mocha accent: %q", got)
	}
	screen.trueColor = false
	if got := screen.color(tuiAccent); got != "\x1b[35m" {
		t.Fatalf("wrong ANSI accent: %q", got)
	}
	for _, right := range []string{"中文", "👋文"} {
		field := tuiField{value: "abc" + right, cursor: len("abc")}
		if text, caret := field.window(5); caret != 2 || text != "bc"+strings.TrimSuffix(right, "文")+"…" {
			t.Fatalf("field caret must be left of the ellipsis: %q at %d", text, caret)
		}
	}
}

func TestTUIControlStringLimitAndInterrupt(t *testing.T) {
	decoder := tuiDecoder{buffer: []byte("\x1b]q\xc2\x9c4\x03")}
	if event, ok := decoder.next(false); !ok || event.key != "interrupt" || decoder.controlString {
		t.Fatalf("control string forwarded payload or swallowed Ctrl+C: %+v", event)
	}
	decoder.buffer = []byte("\x1bP" + strings.Repeat("q", maxTUIInput-1))
	if _, ok := decoder.next(false); ok || !decoder.controlString {
		t.Fatal("expected a pending control string")
	}
	decoder.buffer = []byte("qq4")
	if _, ok := decoder.next(false); ok || decoder.controlString {
		t.Fatal("overlong control string remained active or forwarded payload")
	}
	decoder.buffer = []byte("2")
	if event, ok := decoder.next(false); !ok || event.text != "2" {
		t.Fatal("input did not resume after overlong control string")
	}
}

func TestTUIFormRetryKeepsInputAndAppliesResultSnapshot(t *testing.T) {
	screen := newTUI(context.Background())
	defer screen.cancel()
	screen.hasState, screen.readPending = true, true
	screen.tab = 1
	screen.state.preferences.Language = "en"
	screen.readSnapshot = func(context.Context) tuiSnapshot {
		return tuiSnapshot{active: "new", profiles: []tuiProfile{{ID: "new", Name: "Retained"}}}
	}
	release := make(chan struct{})
	attempts := 0
	screen.form("New profile", "Saving profile…", []tuiField{{label: "Profile name"}},
		func(ctx context.Context, values []string) tuiResult {
			attempts++
			if values[0] != "Retained" {
				return tuiResult{err: errors.New("form lost its input")}
			}
			if attempts == 1 {
				select {
				case <-release:
				case <-ctx.Done():
					return tuiResult{err: ctx.Err()}
				}
				return tuiResult{err: errors.New("test failure")}
			}
			return tuiResult{}
		})
	screen.modal.fields[0].value = "Retained"
	collect := func() {
		t.Helper()
		select {
		case result := <-screen.results:
			screen.results <- result
			screen.collect()
		case <-time.After(time.Second):
			t.Fatal("form result was not delivered")
		}
	}
	screen.modalButton(1)
	screen.modalButton(1)
	screen.handle(tuiInput{key: "escape"})
	var frame bytes.Buffer
	if err := screen.draw(&frame, 60, 20); err != nil || !strings.Contains(frame.String(), "Saving profile…") {
		t.Fatalf("pending form did not render its activity: %v", err)
	}
	close(release)
	collect()
	if screen.modal == nil || screen.modal.pending || screen.modal.err == nil || screen.modal.fields[0].value != "Retained" {
		t.Fatal("failed form was not ready to retry with its original input")
	}
	screen.modalButton(1)
	collect()
	if screen.modal != nil || screen.selectedProfile().Name != "Retained" || attempts != 2 {
		t.Fatalf("form closed without fresh profile data or submitted twice: %+v", screen.state.profiles)
	}
	screen.snapshots <- tuiSnapshot{}
	screen.collect()
	if screen.selectedProfile().ID != "new" {
		t.Fatal("an older periodic snapshot replaced the form result")
	}
}

func TestTUIProfileDetails(t *testing.T) {
	s := newTUI(context.Background())
	defer s.cancel()
	s.state.preferences.Language = "zh-Hans"
	s.profile = "n"
	s.state.profiles = []tuiProfile{{ID: "n", Source: "nodes", UpdatedAt: "2026-12-15T13:20:00Z", Address: "https://example.org/secret"}}
	s.profileTimes = make([]profileStamp, 1)
	p := &s.state.profiles[0]
	total := int64(1 << 30)
	p.NodeCount, p.SkippedCount, p.Total = 3, 1, &total
	rows := s.configurationRows()
	if len(rows) != 3 || !strings.Contains(s.profileLine(0, 70, time.Now()), "远程节点") || strings.Contains(s.profileLine(0, 70, time.Now()), "secret") {
		t.Fatal("incorrect subscription details")
	}
}

func TestTUIProfileFocusAndCardViewport(t *testing.T) {
	screen := newTUI(context.Background())
	defer screen.cancel()
	screen.hasState = true
	screen.state.profiles = []tuiProfile{{ID: "a"}, {ID: "b"}}
	screen.profile = "b"
	screen.selectTab(1)
	rows := screen.activeRows()
	if got := rows[screen.row].cells[0].profile; got != "b" || screen.profile != "b" {
		t.Fatal("entering configuration did not restore the selected profile")
	}
	rows = append(rows, screen.section("Section two"), screen.heading("Introduction"),
		screen.buttons(tuiCell{label: "Control"}), screen.buttons(tuiCell{label: "Last"}))
	lines := tuiCardLines(rows, 54)
	last := len(rows) - 1
	scroll, _ := tuiCardViewport(rows, lines, last, 0, 0, 4)
	if scroll+4 != len(lines) {
		t.Fatal("last button did not reveal the bottom border")
	}
	scroll, _ = tuiCardViewport(rows, lines, last-1, 0, scroll, 4)
	if lines[scroll].title != "Section two" {
		t.Fatal("moving back up did not reveal the section heading")
	}
	scroll, _ = tuiCardViewport(rows, lines, 1, 0, scroll, 4)
	if scroll != 0 {
		t.Fatal("first button did not reveal the top of the page")
	}
}

func TestTUIPreferencesOverlayDefaults(t *testing.T) {
	path := preferencesFile
	t.Cleanup(func() { preferencesFile = path })
	preferencesFile = filepath.Join(t.TempDir(), "preferences.json")
	for _, test := range []struct {
		name, json string
		want       manager.Preferences
	}{
		{"missing fields", `{"language":"zh-Hans"}`, manager.Preferences{Theme: "system", Color: "blue", Language: "zh-Hans"}},
		{"empty theme and color", `{"themeMode":"","colorScheme":"","language":"en"}`, manager.Preferences{Theme: "system", Color: "blue", Language: "en"}},
		{"empty language", `{"themeMode":"dark","colorScheme":"pink","language":""}`, manager.Preferences{Theme: "dark", Color: "pink", Language: "system"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := os.WriteFile(preferencesFile, []byte(`{"appearance":`+test.json+`}`), 0o600); err != nil {
				t.Fatal(err)
			}
			prefs, err := readPreferences()
			if err != nil || prefs != test.want {
				t.Fatalf("preferences = %+v, %v; want %+v", prefs, err, test.want)
			}
		})
	}
}

func TestTUIRequiresConfigurationExceptStop(t *testing.T) {
	var screen tui
	screen.state.coreKnown = true
	screen.state.core.Version = "fixture"
	if screen.serviceButton("toggle").action != nil {
		t.Fatal("start without configuration")
	}
	screen.state.core.Running = true
	if screen.serviceButton("toggle").action == nil || screen.serviceButton("restart").action != nil {
		t.Fatal("only stop should be available")
	}
}

func TestTUIStartupDelayVisibility(t *testing.T) {
	screen := newTUI(context.Background())
	defer screen.cancel()
	screen.hasState, screen.state.coreKnown, screen.state.bootKnown = true, true, true
	screen.state.core.Version = "1.14.8"
	screen.state.preferences.Language = "en"
	screen.state.delay = true
	for _, boot := range []bool{false, true, false} {
		screen.state.boot = boot
		var frame bytes.Buffer
		if err := screen.draw(&frame, 60, 20); err != nil {
			t.Fatal(err)
		}
		if rendered := frame.String(); !strings.Contains(rendered, "Run at startup") ||
			strings.Contains(rendered, "Startup delay") != boot {
			t.Fatalf("unexpected startup controls when autostart is %v", boot)
		}
	}
}

func TestTUIKernelPackageControls(t *testing.T) {
	s := newTUI(t.Context())
	defer s.cancel()
	s.state.coreKnown = true
	s.state.core.Version = "1.14.8"
	standalone := len(s.kernelRows()[1].cells)
	s.state.core.Package = true
	if len(s.kernelRows()[1].cells) != standalone+1 {
		t.Fatal("uninstall requires a package")
	}
	s.state.core.WorkDir = "/var/lib/sing-box"
	s.directory("work").cells[0].action()
	if !strings.Contains(clipTerminal(s.modal.message, 35), s.state.core.WorkDir) {
		t.Fatal(s.modal.message)
	}
}

func TestTUISpinnerIsVisibleOnlyForDisplayedActivity(t *testing.T) {
	screen := newTUI(context.Background())
	defer screen.cancel()
	screen.state.preferences.Language = "en"
	screen.busy, screen.activity = true, "Checking for updates…"
	if err := screen.draw(io.Discard, 80, 24); err != nil || screen.spinnerX == 0 {
		t.Fatalf("visible activity has no spinner: %v", err)
	}
	screen.state.coreUpdate.State = "updating"
	if err := screen.draw(io.Discard, 80, 24); err != nil || screen.spinnerX != 0 {
		t.Fatalf("download progress should replace the spinner: %v", err)
	}
}

func TestTUICancelOnlyDuringDownload(t *testing.T) {
	s := newTUI(t.Context())
	defer s.cancel()
	s.state.preferences.Language = "en"
	for _, target := range []string{"core", "app"} {
		for _, percent := range []int{99, 100} {
			job := manager.UpdateProgress{ID: "job", State: "updating", Percent: percent}
			s.state.coreUpdate, s.state.appUpdate = job, job
			cells := s.updateRow(target, target).cells
			cancel := len(cells) == 1 && cells[0].action != nil && strings.Contains(cells[0].label, "Cancel download")
			if cancel != (percent < 100) {
				t.Fatal(target, percent, cells)
			}
		}
	}
}

func TestTUIUpdateFailureWinsAfterProgressAndSnapshotRecovers(t *testing.T) {
	screen := newTUI(context.Background())
	defer screen.cancel()
	screen.hasState, screen.readPending = true, true
	screen.state.coreUpdate = manager.UpdateProgress{ID: "job", State: "updating", Percent: 72}
	screen.feedback, screen.feedbackErr = "Previous error", true
	if got := screen.statusLine(); !strings.Contains(got, "72%") {
		t.Fatalf("old error obscured download: %q", got)
	}
	screen.snapshots <- tuiSnapshot{coreUpdate: manager.UpdateProgress{ID: "job", State: "installError", Error: "Download failed"}}
	screen.collect()
	if got := screen.statusLine(); !strings.Contains(got, "Download failed") {
		t.Fatalf("terminal job state lost: %q", got)
	}
	screen.feedback, screen.feedbackErr = "", false
	screen.state.err = os.ErrPermission
	screen.snapshots <- tuiSnapshot{}
	screen.collect()
	if got := screen.statusLine(); got != "" {
		t.Fatalf("snapshot error persisted after recovery: %q", got)
	}
}

func TestTUITaskLeavesNavigationOpenAndShowsDownloadProgress(t *testing.T) {
	screen := newTUI(context.Background())
	defer screen.cancel()
	screen.hasState, screen.readPending = true, true
	release := make(chan struct{})
	screen.readSnapshot = func(context.Context) tuiSnapshot { return tuiSnapshot{} }
	screen.task("Checking for updates…", func(ctx context.Context) tuiResult {
		select {
		case <-release:
		case <-ctx.Done():
			return tuiResult{err: ctx.Err()}
		}
		return tuiResult{}
	})
	screen.state.coreUpdate = manager.UpdateProgress{State: "updating", Percent: 67}
	screen.handle(tuiInput{key: "text", text: "4"})
	if screen.tab != 3 || !screen.busy || !strings.Contains(screen.statusLine(), "67%") {
		t.Fatalf("background task blocked navigation or hid progress: tab=%d, %q", screen.tab, screen.statusLine())
	}
	screen.handle(tuiInput{key: "text", text: "q"})
	if screen.quit || !screen.quitWhenReady {
		t.Fatal("normal exit interrupted a pending operation")
	}
	close(release)
	select {
	case result := <-screen.results:
		screen.results <- result
	case <-time.After(time.Second):
		t.Fatal("task result was not delivered")
	}
	screen.collect()
	if !screen.quit || screen.busy {
		t.Fatal("task completion did not release the pending exit")
	}
}

func TestHelpAndInvalidCommands(t *testing.T) {
	for _, args := range [][]string{{"-h"}, {"--help"}, {"init", "-h"}, {"core", "start", "-h"}, {"webui", "listen", "--help"}, {"app", "update", "-h"}, {"config", "-h"}, {"override", "status", "--help"}} {
		if err := run(args); err != nil {
			t.Errorf("run(%q): %v", args, err)
		}
	}
	for _, test := range []struct {
		args []string
		hint string
	}{
		{[]string{"strat"}, "sing-man -h"},
		{[]string{"recover-app"}, "unknown command"},
		{[]string{"recover-core"}, "unknown command"},
		{[]string{"--unknown"}, "sing-man -h"},
		{[]string{"start", "--unknown"}, "unknown command"},
		{[]string{"webui", "start", "--unknown"}, "Usage: sing-man webui start"},
		{[]string{"install-core"}, "unknown command"},
		{[]string{"version", "extra"}, "Usage: sing-man version"},
	} {
		if err := run(test.args); err == nil || !strings.Contains(err.Error(), test.hint) {
			t.Errorf("run(%q) = %v, want %q", test.args, err, test.hint)
		}
	}
}

func TestTUISelectionLayoutAndPaging(t *testing.T) {
	for _, lang := range []string{"en", "zh-Hans"} {
		s := newTUI(t.Context())
		defer s.cancel()
		s.applySnapshot(tuiSnapshot{active: "a", preferences: manager.Preferences{Language: lang, Theme: "system"}, profiles: []tuiProfile{{ID: "a", Name: "A", Source: "local"}, {ID: "b", Name: "B", Source: "nodes", Address: "https://example.org"}}})
		s.selectTab(1)
		s.handle(tuiInput{key: "down"})
		if s.profile != "b" || s.busy || s.state.active != "a" {
			t.Fatal("navigation applied profile")
		}
		for _, w := range []int{32, 80, 84, 107, 108, 132, 160} {
			var buf bytes.Buffer
			if err := s.draw(&buf, w, 24); err != nil {
				t.Fatal(err)
			}
			for _, tab := range []int{0, 2, 3, 4, 1} {
				s.tab = tab
				if err := s.draw(&buf, w, 24); err != nil || s.width != min(w-1, 84) {
					t.Fatal(tab, w, s.width, err)
				}
			}
			buf.Reset()
			if err := s.draw(&buf, w, 24); err != nil || buf.Len() != 0 {
				t.Fatal("unchanged frame redrawn", w)
			}
		}
		s.newProfile()
		for _, source := range []string{"nodes", "local", "subscription"} {
			s.handle(tuiInput{key: "enter"})
			if s.modal.fields[0].value != source || s.modal.fields[2].password || source == "local" && s.modal.fields[2].label != "Configuration file" {
				t.Fatal(source)
			}
		}
		s.handle(tuiInput{key: "tab"})
		s.handle(tuiInput{key: "text", text: "a"})
		s.handle(tuiInput{key: "escape"})
		if s.modal == nil || s.modal.focus != len(s.modal.fields) {
			t.Fatal("unprotected draft")
		}
		s.handle(tuiInput{key: "escape"})
		if s.modal == nil {
			t.Fatal("second escape discarded draft")
		}
		s.handle(tuiInput{key: "enter"})
		if s.modal != nil {
			t.Fatal("discard failed")
		}
		s.selectTab(4)
		s.logPage.lines = make([]string, 100)
		s.handle(tuiInput{key: "down"})
		s.selectTab(0)
		s.selectTab(4)
		if s.logPage.scroll != 1 {
			t.Fatal("log scroll")
		}
	}
}
func TestTUIControlSemantics(t *testing.T) {
	d := tuiDecoder{buffer: []byte{27, 3}}
	if event, ok := d.next(false); !ok || event.key != "interrupt" {
		t.Fatal(event)
	}
	s := newTUI(t.Context())
	defer s.cancel()
	s.state.coreKnown = true
	s.state.canStart = true
	s.state.core.Running = true
	data, work := s.directory("data"), s.directory("work")
	if len(data.cells) != 1 || work.cells[0].action != nil {
		t.Fatal("unsafe clean action")
	}
	data.cells[0].action()
	if s.modal == nil || s.modal.lines[0] != manager.ConfigDir {
		t.Fatal("data path")
	}
	s.modal = nil
	if s.toggle("Enabled", true, nil).cells[0].tone != tuiAccent {
		t.Fatal("switch")
	}
	var selected string
	s.activate(s.selectValue("Source", "a", []string{"a", "b"}, []string{"A", "B"}, func(v string) { selected = v }).cells[0])
	if selected != "b" {
		t.Fatal(selected)
	}
	s.state.core.Version = "1"
	if r := s.updateRow("core", "sing-box"); len(r.cells) != 1 || r.cells[0].label != "[ "+s.text("Check for updates")+" ]" {
		t.Fatal("update actions")
	}
	s.confirm("Delete profile", "a", func() {})
	if s.modal.accept != "Delete" || s.modal.focus != 0 {
		t.Fatal("confirmation")
	}
	s.state.core.Running = false
	if s.serviceButton("restart").action != nil || s.serviceButton("toggle").action == nil {
		t.Fatal("stopped controls")
	}
	s.handle(tuiInput{key: "text", text: "r"})
	if s.busy {
		t.Fatal("stopped shortcut restarted core")
	}
}

func TestTUISubscriptionAddress(t *testing.T) {
	const address = "https://example.org/sub?key=a%2Bb&format=json"
	s := newTUI(t.Context())
	defer s.cancel()
	for _, source := range []string{"subscription", "nodes"} {
		s.newProfile()
		if source == "nodes" {
			s.modal.turnSource(1)
		}
		if s.modal.fields[0].value != source || s.modal.fields[2].label != "Subscription URL" {
			t.Fatal(source)
		}
		s.modal.fields[2].edit(tuiInput{key: "paste", text: address})
		s.modal.turnSource(1)
		s.modal.turnSource(-1)
		if got, _ := s.modal.fields[2].window(80); got != address {
			t.Fatalf("%s draft: %q", source, got)
		}
		s.profileForm(tuiProfile{ID: "a", Source: source, Address: address})
		if got, _ := s.modal.fields[1].window(80); got != address {
			t.Fatalf("%s edit: %q", source, got)
		}
	}
}

func TestPipedSubscriptionAddress(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	prev := os.Stdin
	os.Stdin = r
	defer func() { os.Stdin = prev }()
	const address = "https://example.org/test?key=a%2Bb&format=json"
	if _, err := io.WriteString(w, address+"\n"); err != nil {
		t.Fatal(err)
	}
	w.Close()
	if got, err := readSubscriptionAddress(); err != nil || got != address {
		t.Fatal(got, err)
	}
}

func TestTUIUnknownSourceRequiresReplacement(t *testing.T) {
	s := newTUI(t.Context())
	s.profileForm(tuiProfile{ID: "a", Name: "broken", Source: "invalid", Address: "invalid"})
	fields := s.modal.fields
	if len(fields) != 3 || len(fields[0].choices) != 3 || fields[1].value != "broken" || fields[2].value != "" || fields[2].optional {
		t.Fatal(fields)
	}
}
