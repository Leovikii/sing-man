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

var appCache = StateDir + "/app-current" + platform.Extension()
var appPending = StateDir + "/app.pending"

type appUndo struct {
	Version   string
	Target    string
	Directory string
}

func installApp(ctx context.Context, current string, job updateState) (string, error) {
	if !fileExists(appCache) {
		return "", errors.New("previous verified application package unavailable")
	}
	if err := diskSpace(StateDir, 24<<20); err != nil {
		return "", err
	}
	work, err := os.MkdirTemp(StateDir, "app-update-")
	if err != nil {
		return "", err
	}
	defer func() {
		if !fileExists(appPending) {
			os.RemoveAll(work)
		}
	}()
	record, err := fetchRelease(ctx, current, job.Version, job.Mirror, work)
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
	old, err := appPackageVersion(ctx, work, appCache, "previous")
	if err != nil || old != current {
		return record.Version, errors.New("cached rollback package version mismatch")
	}
	next, err := appPackageVersion(ctx, work, candidate, "candidate")
	if err != nil || next != record.Version {
		return record.Version, errors.New("new application package version did not match its signed manifest")
	}
	if err := store.WriteJSON(appPending, appUndo{Version: current, Target: next, Directory: work}); err != nil {
		return next, err
	}
	if err := applyApp(ctx, candidate, next, false); err != nil {
		return next, errors.Join(err, recoverApp(context.WithoutCancel(ctx)))
	}
	// Commit by renaming on the same filesystem. If the marker remains after a
	// power loss, recovery can distinguish the committed package by version.
	if err := os.Rename(candidate, appCache); err != nil {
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
	_, err := finishAppRecovery(ctx)
	return err
}

func finishAppRecovery(ctx context.Context) (bool, error) {
	undo, err := store.Read[appUndo](appPending)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	cachedVersion, err := appPackageVersion(ctx, undo.Directory, appCache, "recovery")
	if err != nil {
		return false, errors.New("cannot validate rollback package")
	}
	committed := cachedVersion == undo.Target
	if committed {
		if actual, err := binaryAppVersion(ctx, "/usr/bin/sing-man"); err != nil || actual != undo.Target {
			return false, errors.New("committed package and installed application disagree")
		}
	} else {
		if cachedVersion != undo.Version {
			return false, errors.New("rollback package does not match the previous application")
		}
		if err := applyApp(ctx, appCache, undo.Version, true); err != nil {
			return false, fmt.Errorf("application rollback failed: %w", err)
		}
	}
	if err := os.Remove(appPending); err != nil {
		return false, err
	}
	return committed, os.RemoveAll(undo.Directory)
}

func RecoverApp(ctx context.Context) error {
	lock, err := Lock()
	if err != nil {
		return err
	}
	defer lock.Close()
	if !fileExists(appPending) {
		return nil
	}
	defer os.Remove(progressPath("app"))
	job := readUpdate("app")
	committed, err := finishAppRecovery(ctx)
	if err != nil {
		return err
	}
	if committed {
		job.State, job.Error, job.Progress = "success", "", 100
	} else {
		job.State, job.Error = "installError", "interrupted upgrade recovered. Check the installed version"
	}
	return setUpdate("app", job)
}
