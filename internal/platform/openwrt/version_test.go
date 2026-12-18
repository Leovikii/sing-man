package openwrt

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInstalledVersionTracksBinary(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sing-box")
	write := func(file, version string) {
		t.Helper()
		if err := os.WriteFile(file, []byte("#!/bin/sh\necho probe >> \"$0.calls\"\necho sing-box version "+version+"\n"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want string) {
		t.Helper()
		if got, err := installedVersion(t.Context(), path); err != nil || got != want {
			t.Fatalf("version = %q, %v, want %q", got, err, want)
		}
	}
	write(path, "1.0.0")
	check("1.0.0")
	check("1.0.0")
	if calls, err := os.ReadFile(path + ".calls"); err != nil || string(calls) != "probe\n" {
		t.Fatalf("duplicate probe: %q, %v", calls, err)
	}
	write(path, "1.0.10")
	check("1.0.10")
	write(path+".new", "2.0.0")
	if err := os.Rename(path+".new", path); err != nil {
		t.Fatal(err)
	}
	check("2.0.0")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	check("")
	write(path, "3.0.0")
	check("3.0.0")
}
