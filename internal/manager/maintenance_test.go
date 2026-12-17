package manager

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func isolatedMaintenance(t *testing.T) {
	settings, configDir := SettingsPath, ConfigDir
	t.Cleanup(func() { SettingsPath, ConfigDir = settings, configDir })
	ConfigDir = t.TempDir()
	SettingsPath = filepath.Join(ConfigDir, "settings.json")
	oldLock, dir, app, core, config, dispatch := lockPath, StateDir, appPending, corePending, configTransaction, dispatchAppRecovery
	t.Cleanup(func() {
		lockPath, StateDir, appPending, corePending, configTransaction, dispatchAppRecovery = oldLock, dir, app, core, config, dispatch
	})
	StateDir = t.TempDir()
	lockPath = filepath.Join(StateDir, "lock")
	appPending = filepath.Join(StateDir, "app.pending")
	corePending = filepath.Join(StateDir, "core.pending")
	configTransaction = filepath.Join(StateDir, "configuration.pending")
}

func TestLiveWorkerOwnsSlowUpdate(t *testing.T) {
	isolatedMaintenance(t)
	job := updateState{State: "updating", QueuedAt: time.Now().Add(-3 * updateLockWait).Unix()}
	if err := setUpdate("core", job); err != nil {
		t.Fatal(err)
	}
	lock, err := Lock()
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := (Manager{}).run(t.Context(), command{Kind: "checkUpdate", Target: "core"}); !IsBusy(err) {
		t.Fatal(err)
	}
	if err := (&Command{Kind: "update"}).prepareSubscription(t.Context()); !IsBusy(err) {
		t.Fatal(err)
	}
	refreshQueuedUpdates()
	if readUpdate("core") != job {
		t.Fatal("active job overwritten")
	}
	lock.Close()
	refreshQueuedUpdates()
	if readUpdate("core").State != "installError" {
		t.Fatal("orphaned job not reconciled")
	}
}

func TestPendingRecoveryUnderLock(t *testing.T) {
	isolatedMaintenance(t)
	for _, path := range []string{appPending, corePending, configTransaction} {
		if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
			t.Fatal(err)
		}
		if lock, err := Lock(); err == nil || IsBusy(err) {
			if lock != nil {
				lock.Close()
			}
			t.Fatalf("did not attempt recovery of %s: %v", path, err)
		}
		if !fileExists(path) {
			t.Fatal("lost recovery data")
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	calls := 0
	if err := Recover(func() error {
		lock, err := lockDevice()
		if err != nil {
			return err
		}
		defer lock.Close()
		calls++
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(appPending, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	refreshQueuedUpdates()
	if calls != 1 || !fileExists(appPending) {
		t.Fatal("live worker did not delegate pending application recovery")
	}
}
