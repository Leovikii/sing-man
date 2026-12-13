package platform

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDebianPaths(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "config.json")
	const command = "argv[]=/usr/bin/sing-box run "
	for _, args := range []string{"-C " + dir, "--config " + config, "-c " + config} {
		got, work, err := debianPaths(command+args+" -D /var/lib/sing-box", config, "/tmp")
		if err != nil || got != config || work != "/var/lib/sing-box" {
			t.Fatalf("%s: %s %s %v", args, got, work, err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "other.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range []string{"-C " + dir, "-c relative", "-c /a -c /b", "-c /a -D /", "-c /x/../a", "-C /wrong", ""} {
		if _, _, err := debianPaths(command+args, config, dir); err == nil {
			t.Errorf("accepted %q", args)
		}
	}
}
