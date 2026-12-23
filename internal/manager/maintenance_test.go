package manager

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCancelDownload(t *testing.T) {
	for _, target := range []string{"app", "core"} {
		t.Run(target, func(t *testing.T) {
			isolatedMaintenance(t)
			lock, err := Lock()
			if err != nil {
				t.Fatal(err)
			}
			defer lock.Close()
			job := updateState{State: "updating", ID: "1234567890abcdef12345678", QueuedAt: time.Now().Unix()}
			if err := setUpdate(target, job); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancelCause(t.Context())
			if err := job.listen(cancel); err != nil {
				cancel(nil)
				t.Fatal(err)
			}
			defer job.stopListening()
			started := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				close(started)
				<-r.Context().Done()
			}))
			defer func() { cancel(nil); server.Close() }()
			req, _ := http.NewRequestWithContext(ctx, "GET", server.URL, nil)
			done := make(chan error, 1)
			go func() {
				_, err := server.Client().Do(req)
				done <- err
			}()
			select {
			case <-started:
			case err := <-done:
				t.Fatal(err)
			}
			m := Manager{}
			input := Command{Kind: "cancelDownload", Target: target, ID: "000000000000000000000000"}
			if m.run(t.Context(), input) == nil || ctx.Err() != nil {
				t.Fatal("stale cancellation accepted")
			}
			input.ID = job.ID
			if err := m.run(t.Context(), input); err != nil {
				t.Fatal(err)
			}
			if err := <-done; !errors.Is(err, errDownloadCanceled) {
				t.Fatal(err)
			}
			if job.beginInstall(ctx, target) == nil || job.Progress == 100 {
				t.Fatal("installation after cancellation")
			}
			install, stop := context.WithCancelCause(t.Context())
			defer stop(nil)
			if err := job.listen(stop); err != nil {
				t.Fatal(err)
			}
			if err := job.beginInstall(install, target); err != nil || m.run(t.Context(), input) == nil {
				t.Fatal("installation must reject cancellation", err)
			}
		})
	}
}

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

func TestUninstallRejectsQueuedUpdate(t *testing.T) {
	isolatedMaintenance(t)
	job := updateState{State: "updating", QueuedAt: time.Now().Unix()}
	if err := setUpdate("app", job); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(StateDir, "cancel-123")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := Recover(nil); err != nil || !fileExists(path) {
		t.Fatal("queued update cleanup", err)
	}
	if err := PrepareUninstall(t.Context()); !IsBusy(err) {
		t.Fatal(err)
	}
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
