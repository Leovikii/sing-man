package main

import (
	"bufio"
	"bytes"
	"io"
	"net"
	"strings"
	"testing"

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

func TestMenuLanguageAndNavigation(t *testing.T) {
	locale := map[string]string{"LC_ALL": "en_US.UTF-8", "LC_MESSAGES": "zh_CN.UTF-8"}
	get := func(key string) string { return locale[key] }
	if menuLocale("system", get) != "en" || menuLocale("zh-Hans", get) != "zh-Hans" {
		t.Fatal("explicit language or LC_ALL priority was ignored")
	}
	delete(locale, "LC_ALL")
	if menuLocale("system", get) != "zh-Hans" || menuLocale("system", func(string) string { return "" }) != "en" {
		t.Fatal("system language detection or fallback is incorrect")
	}
	for _, input := range []string{"2\n999\n0\n3\n0\n4\n0\n5\n0\n0\n", "2\n"} {
		if err := (console{input: bufio.NewScanner(strings.NewReader(input))}).mainMenu(); err != nil {
			t.Fatal(err)
		}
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
		{[]string{"--unknown"}, "sing-man -h"},
		{[]string{"start", "--unknown"}, "Usage: sing-man start"},
		{[]string{"version", "extra"}, "Usage: sing-man version"},
	} {
		if err := run(test.args); err == nil || !strings.Contains(err.Error(), test.hint) {
			t.Errorf("run(%q) = %v, want %q", test.args, err, test.hint)
		}
	}
}
