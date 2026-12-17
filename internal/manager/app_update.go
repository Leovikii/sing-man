package manager

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Leovikii/sing-man/internal/apprelease"
	"github.com/Leovikii/sing-man/internal/platform"
	"github.com/Leovikii/sing-man/internal/server"
	"github.com/Leovikii/sing-man/internal/store"
)

var appPending = StateDir + "/app.pending"

type appUndo struct {
	Version   string
	Directory string
}

func (u appUndo) packagePath() string {
	return filepath.Join(u.Directory, "previous"+platform.Extension())
}

func installApp(ctx context.Context, current string, job updateState) (_ string, result error) {
	if err := diskSpace(StateDir, 24<<20); err != nil {
		return "", err
	}
	work, err := os.MkdirTemp(StateDir, "app-update-")
	if err != nil {
		return "", err
	}
	defer func() {
		if !fileExists(appPending) {
			result = errors.Join(result, os.RemoveAll(work))
		}
	}()
	record, err := fetchRelease(ctx, current, job.Version, work, job)
	if err != nil {
		return "", err
	}
	if apprelease.Compare(record.Version, current) <= 0 {
		return record.Version, errors.New("no newer release is available")
	}
	if err := diskSpace(StateDir, record.Size*3); err != nil {
		return record.Version, err
	}
	candidate := filepath.Join(work, record.Asset)
	if err := record.Download(ctx, candidate, downloadReporter("app", job.ID, record.Size)); err != nil {
		return record.Version, err
	}
	job.Progress, job.Version = 100, record.Version
	if err := setUpdate("app", job); err != nil {
		return record.Version, err
	}
	// Stage the exact installed release before modifying the package database.
	undo := appUndo{Version: current, Directory: work}
	previous, err := fetchRelease(ctx, current, current, work, job)
	if err != nil {
		return record.Version, err
	}
	if err := previous.Download(ctx, undo.packagePath(), nil); err != nil {
		return record.Version, err
	}
	old, err := appPackageVersion(ctx, work, undo.packagePath(), "previous")
	if err != nil || old != current {
		return record.Version, errors.New("installed application version mismatch")
	}
	next, err := appPackageVersion(ctx, work, candidate, "candidate")
	if err != nil || next != record.Version {
		return record.Version, errors.New("new application package version did not match its signed manifest")
	}
	if err := store.WriteJSON(appPending, undo); err != nil {
		return next, err
	}
	if err := applyApp(ctx, candidate, next, false); err != nil {
		return next, errors.Join(err, recoverApp(context.WithoutCancel(ctx)))
	}
	return next, os.Remove(appPending)
}

func appPackageVersion(ctx context.Context, work, packageFile, stage string) (string, error) {
	directory := filepath.Join(work, stage)
	if err := os.RemoveAll(directory); err != nil {
		return "", err
	}
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return "", err
	}
	if err := extractPackage(ctx, packageFile, directory, true); err != nil {
		return "", err
	}
	return binaryAppVersion(ctx, filepath.Join(directory, "usr/bin/sing-man"))
}

func binaryAppVersion(ctx context.Context, name string) (string, error) {
	output, err := platform.Run(ctx, name, "version")
	if err != nil {
		return "", err
	}
	version, ok := strings.CutPrefix(strings.TrimSpace(string(output)), "Sing Man ")
	if !ok || !apprelease.ValidVersion(version) {
		return "", errors.New("unexpected executable version")
	}
	return version, nil
}

func applyApp(ctx context.Context, packageFile, version string, offline bool) error {
	args := []string{"add", "--allow-untrusted"}
	if offline {
		args = append(args, "--network=no")
	}
	var err error
	if platform.Debian() {
		err = debInstall(ctx, packageFile, offline)
	} else {
		err = apk(ctx, append(args, packageFile)...)
	}
	if err != nil {
		return fmt.Errorf("Sing Man package installation failed: %w", err)
	}
	if actual, err := binaryAppVersion(ctx, "/usr/bin/sing-man"); err != nil || actual != version {
		return errors.New("installed application version mismatch")
	}
	if !WebUIEnabled() {
		return nil
	}
	if err := platform.PanelAction(ctx, "restart"); err != nil {
		return err
	}
	return WaitApp(ctx, version)
}

func WaitApp(ctx context.Context, desired string) error {
	site, err := store.Read[server.Site](filepath.Join(ConfigDir, "host.json"))
	if err != nil {
		return err
	}
	authority, dialAddress, err := site.Access()
	if err != nil {
		return err
	}
	dialer := net.Dialer{}
	client := http.Client{
		Timeout: 2 * time.Second,
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return dialer.DialContext(ctx, network, dialAddress)
			},
		},
	}
	defer client.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(ctx, 18*time.Second)
	defer cancel()
	var lastErr error
	for {
		request, err := http.NewRequestWithContext(ctx, "GET", "http://"+authority+"/api/v1/health", nil)
		if err != nil {
			return err
		}
		if response, err := client.Do(request); err == nil {
			var payload struct {
				Version string `json:"version"`
			}
			if response.StatusCode == http.StatusOK {
				if err := json.NewDecoder(io.LimitReader(response.Body, 4096)).Decode(&payload); err != nil {
					lastErr = errors.New("invalid management health response")
				} else if payload.Version != desired {
					lastErr = fmt.Errorf("management expected version %s, got %s", desired, payload.Version)
				} else {
					response.Body.Close()
					return nil
				}
			} else {
				body, _ := io.ReadAll(io.LimitReader(response.Body, 128))
				switch strings.TrimSpace(string(body)) {
				case "worker unavailable", "worker version unavailable", "frontend unavailable":
					lastErr = errors.New(strings.TrimSpace(string(body)))
				default:
					lastErr = fmt.Errorf("management health returned HTTP %d", response.StatusCode)
				}
			}
			response.Body.Close()
		} else if ctx.Err() == nil || lastErr == nil {
			lastErr = err
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("management service did not become ready: %w", lastErr)
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func recoverApp(ctx context.Context) error {
	undo, err := store.Read[appUndo](appPending)
	if err != nil {
		return err
	}
	if filepath.Dir(undo.Directory) != StateDir || !strings.HasPrefix(filepath.Base(undo.Directory), "app-update-") {
		return errors.New("invalid update directory")
	}
	if err := applyApp(ctx, undo.packagePath(), undo.Version, true); err != nil {
		return err
	}
	if err := os.Remove(appPending); err != nil {
		return err
	}
	return os.RemoveAll(undo.Directory)
}

// FinishAppUpdate runs outside the worker because package installation can restart it.
func FinishAppUpdate(ctx context.Context) error {
	lock, err := lockDevice()
	if err != nil {
		return err
	}
	defer lock.Close()
	return finishAppUpdateLocked(ctx)
}

func finishAppUpdateLocked(ctx context.Context) error {
	if !fileExists(appPending) {
		return nil
	}
	if err := recoverApp(ctx); err != nil {
		return err
	}
	defer os.Remove(progressPath("app"))
	job := readUpdate("app")
	job.State, job.Error, job.Progress = "installError", "Application update interrupted", 0
	return setUpdate("app", job)
}
