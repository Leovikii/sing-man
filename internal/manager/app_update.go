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

func installApp(ctx context.Context, current string, job *updateState) (result error) {
	if err := diskSpace(StateDir, 24<<20); err != nil {
		return err
	}
	work, err := os.MkdirTemp(StateDir, "app-update-")
	if err != nil {
		return err
	}
	defer func() {
		result = errors.Join(result, os.RemoveAll(work))
	}()
	record, err := fetchRelease(ctx, current, job.Version, work, *job)
	if err != nil {
		return err
	}
	job.Version = record.Version
	if apprelease.Compare(record.Version, current) <= 0 {
		return errors.New("no newer release is available")
	}
	if err := diskSpace(StateDir, record.Size*3); err != nil {
		return err
	}
	candidate := filepath.Join(work, record.Asset)
	if err := record.Download(ctx, candidate, downloadReporter("app", job.ID, record.Size)); err != nil {
		return err
	}
	directory := filepath.Join(work, "candidate")
	if err := os.Mkdir(directory, 0700); err != nil {
		return err
	}
	if err := extractPackage(ctx, candidate, directory, true); err != nil {
		return fmt.Errorf("could not extract application package: %w", packageSpaceError(err))
	}
	next, err := binaryAppVersion(ctx, filepath.Join(directory, "usr/bin/sing-man"))
	if err != nil || next != record.Version {
		return errors.New("new application package version did not match its signed manifest")
	}
	if err := job.beginInstall(ctx, "app"); err != nil {
		return err
	}
	if err := applyApp(ctx, candidate, next); err != nil {
		return fmt.Errorf("install application: %w. To reinstall in place, run sh install-sing-man.sh install --version %s", err, next)
	}
	return nil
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

func applyApp(ctx context.Context, packageFile, version string) error {
	var err error
	if platform.Debian() {
		err = debInstall(ctx, packageFile, false)
	} else {
		err = apk(ctx, "add", "--allow-untrusted", packageFile)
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
		return fmt.Errorf("could not restart the WebUI: %w", err)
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
