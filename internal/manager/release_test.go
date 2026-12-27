package manager

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Leovikii/sing-man/internal/platform"
)

func TestAppUpdatesWithoutInstalledKey(t *testing.T) {
	isolatedMaintenance(t)
	id := platform.ID
	t.Cleanup(func() { platform.ID = id })
	platform.ID = "debian"
	m := Manager{Version: "0.1.0"}
	if got := m.updates(platform.Core{}, false, nil)["app"].State; got != "idle" {
		t.Fatalf("app update state = %q", got)
	}
	if err := startUpdate("app", ""); err == nil || err.Error() != "check for an application update first" {
		t.Fatalf("unexpected update precondition: %v", err)
	}
	// An invalid local source exercises the check without contacting GitHub.
	if err := os.WriteFile(filepath.Join(ConfigDir, "release-source"), []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	if !m.backgroundAppUpdate(t.Context()) || m.backgroundAppUpdate(t.Context()) {
		t.Fatal("expected one background check followed by throttling")
	}
	if err := os.WriteFile(filepath.Join(ConfigDir, "release.pub"), []byte("obsolete"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := m.checkUpdate(t.Context(), "app", false); err != nil {
		t.Fatal(err)
	}
	if got := readUpdate("app"); got.State != "checkError" || got.Error != "check release: invalid release source" {
		t.Fatalf("legacy key blocked the release check: %+v", got)
	}
}

func TestUpdateProxyEnvironment(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "http://user:private@localhost:8080")
	t.Setenv("no_proxy", "example.org")
	args := strings.Join(updateUnitArgs("/usr/bin/sing-man", "app", "id"), " ")
	if !strings.Contains(args, "--setenv=HTTPS_PROXY ") || !strings.Contains(args, "--setenv=no_proxy ") || strings.Contains(args, "private") || strings.Contains(args, "example.org") {
		t.Fatal("proxy environment was lost or copied into argv")
	}
}
