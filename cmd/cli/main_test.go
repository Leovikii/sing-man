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
	if got := out.String(); !strings.Contains(got, "sing-man passwd") || strings.Contains(got, "WebUI password:") {
		t.Fatalf("unexpected existing-credential output: %q", got)
	}
	r, w := io.Pipe()
	r.Close()
	defer w.Close()
	if err := printWebUIAccess(w, site, translate); err == nil || !strings.Contains(err.Error(), "sing-man passwd") {
		t.Fatalf("failed output must leave reset guidance: %v", err)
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
	if !strings.Contains(frame.String(), "2 配置") {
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
		return tuiSnapshot{initialized: true, active: "new", profiles: []tuiProfile{{id: "new", name: "Retained"}}}
	}
	release := make(chan struct{})
	attempts := 0
	screen.form("New profile", "Saving profile…", []tuiField{{label: "Profile name", value: "Retained"}},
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
	if screen.modal != nil || screen.selectedProfile().name != "Retained" || attempts != 2 {
		t.Fatalf("form closed without fresh profile data or submitted twice: %+v", screen.state.profiles)
	}
	screen.snapshots <- tuiSnapshot{}
	screen.collect()
	if screen.selectedProfile().id != "new" {
		t.Fatal("an older periodic snapshot replaced the form result")
	}
}

func TestTUIProfileFocusAndCardViewport(t *testing.T) {
	screen := newTUI(context.Background())
	defer screen.cancel()
	screen.hasState = true
	screen.state.profiles = []tuiProfile{{id: "a"}, {id: "b"}}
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
			if err := os.WriteFile(preferencesFile, []byte(test.json), 0o600); err != nil {
				t.Fatal(err)
			}
			prefs, err := readPreferences()
			if err != nil || prefs != test.want {
				t.Fatalf("preferences = %+v, %v; want %+v", prefs, err, test.want)
			}
		})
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
	for _, args := range [][]string{{"-h"}, {"--help"}, {"init", "-h"}, {"start", "-h"}, {"listen", "--help"}, {"update", "-h"}} {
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
		{[]string{"start", "--unknown"}, "Usage: sing-man start"},
		{[]string{"version", "extra"}, "Usage: sing-man version"},
	} {
		if err := run(test.args); err == nil || !strings.Contains(err.Error(), test.hint) {
			t.Errorf("run(%q) = %v, want %q", test.args, err, test.hint)
		}
	}
}
