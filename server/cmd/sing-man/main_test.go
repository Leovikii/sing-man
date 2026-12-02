package main

import (
	"strings"
	"testing"
)

func TestHelpAndInvalidCommands(t *testing.T) {
	for _, args := range [][]string{nil, {"-h"}, {"--help"}, {"start", "-h"}, {"listen", "--help"}, {"update", "-h"}} {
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
