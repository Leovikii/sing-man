package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/Leovikii/sing-man/internal/apprelease"
	"github.com/Leovikii/sing-man/internal/configuration"
	"github.com/Leovikii/sing-man/internal/corefetch"
	"github.com/Leovikii/sing-man/internal/downloadprogress"
	"github.com/Leovikii/sing-man/internal/release"
	"github.com/Leovikii/sing-man/internal/winservice"
	"golang.org/x/sys/windows"
)

func (b *Backend) setUpdate(target, state, version, detail string, progress int) {
	b.mu.Lock()
	id := b.updates[target].ID
	update := release.State{State: state, Version: version, Progress: progress}
	if state == "updating" && progress < 100 && b.cancelDownload != nil {
		if id == "" {
			id = rand.Text()
		}
		update.ID = id
	} else {
		b.cancelDownload = nil
	}
	if state == "available" {
		update.Notes = detail
	} else if state == "checkError" || state == "installError" {
		detail = configuration.PublicLog(detail)
		update.Error = detail
	}
	b.updates[target] = update
	b.mu.Unlock()
	switch state {
	case "checkError", "installError":
		b.recordAppLog("ERROR", "Sing Man update failed ("+target+"): "+detail)
	case "success":
		b.recordAppLog("INFO", "Sing Man completed the "+target+" update.")
	}
	b.notifyFrontend()
}

const downloadReportInterval = 500 * time.Millisecond

func (b *Backend) downloadReporter(target, version string, size int64) io.Writer {
	return downloadprogress.New(size, downloadReportInterval, func(value int) {
		b.setUpdate(target, "updating", version, "", value)
	})
}

func (b *Backend) saveUpdateOptions(input Command) error {
	b.mu.Lock()
	next := b.state
	b.mu.Unlock()
	switch input.Kind {
	case "setUpdatePreview":
		if input.CorePreview == nil || input.Target != "app" && input.Target != "core" {
			return errors.New("invalid preview channel")
		}
		if input.Target == "app" {
			next.AppPreview = *input.CorePreview
		} else {
			next.Preview = *input.CorePreview
		}
	case "setAccelerate":
		if input.Accelerate == nil {
			return errors.New("missing acceleration setting")
		}
		next.Accelerate = *input.Accelerate
	}
	if err := b.saveDesktopSettings(next); err != nil {
		return err
	}
	b.mu.Lock()
	b.state = next
	b.mu.Unlock()
	if input.Kind == "setUpdatePreview" {
		b.setUpdate(input.Target, "idle", "", "", 0)
	}
	return nil
}

func (input Command) confirmedUpdate(resolved string, missingCore bool) bool {
	if input.Kind != "installUpdate" || resolved == "" {
		return false
	}
	if input.ExpectedVersion == "" {
		return input.Target == "core" && missingCore
	}
	return resolved == input.ExpectedVersion
}

// A slow download must not consume the service install and adoption budget.
func (b *Backend) installContext(download context.Context, budget time.Duration) (context.Context, context.CancelFunc, error) {
	if err := download.Err(); err != nil {
		return nil, nil, err
	}
	ctx, cancel := context.WithTimeout(b.context, budget)
	return ctx, cancel, nil
}

func (b *Backend) update(ctx context.Context, input Command, next State, currentCore string) error {
	work, err := os.MkdirTemp(b.dir, "update-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	if input.Target == "app" {
		return b.updateApp(ctx, work, input, next.AppPreview, next.Accelerate)
	}
	client, err := corefetch.New(corefetch.Options{Platform: "windows", Arch: "amd64", Accelerate: next.Accelerate, Preview: next.Preview})
	if err != nil {
		return err
	}
	defer client.Close()
	asset, err := client.Resolve(ctx)
	if err != nil {
		return err
	}
	if !input.confirmedUpdate(asset.Version, currentCore == "") {
		status := "available"
		if currentCore != "" && corefetch.Compare(asset.Version, currentCore) <= 0 {
			status = "latest"
			asset.Notes = ""
		}
		b.setUpdate("core", status, asset.Version, asset.Notes, 0)
		return nil
	}
	if currentCore != "" && corefetch.Compare(asset.Version, currentCore) <= 0 {
		b.setUpdate("core", "latest", asset.Version, "", 0)
		return nil
	}
	archive := filepath.Join(work, asset.Name)
	if err := client.Download(ctx, asset, archive, b.downloadReporter("core", asset.Version, asset.Size)); err != nil {
		return err
	}
	b.setUpdate("core", "updating", asset.Version, "", 100)
	ctx, cancel, err := b.installContext(ctx, 2*time.Minute)
	if err != nil {
		return err
	}
	defer cancel()
	b.action.Lock()
	defer b.action.Unlock()
	b.mu.Lock()
	next, old := b.state, b.core
	b.mu.Unlock()
	var candidate coreCandidate
	if old != nil {
		candidate = old.candidate
	} else if profile, configured := next.active(); configured {
		candidate, err = b.coreConfig(profile, next.Overrides)
		if err != nil {
			return err
		}
	}
	body, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer body.Close()
	service, result, installErr := b.idleCall(ctx, winservice.Request{
		Operation: winservice.InstallCore, Version: asset.Version, Config: candidate.data, Accelerate: next.Accelerate, Preview: next.Preview,
	}, body, asset.Size)
	if old != nil && service != nil && (int(result.Status.PID) != old.pid || result.Status.Created != old.created) {
		if result.Status.PID == 0 {
			b.setCore(nil)
			installErr = errors.Join(installErr, b.restoreProxyOrReport())
		} else {
			installErr = errors.Join(installErr, b.adoptCore(ctx, service, result.Status, candidate))
		}
	}
	if result.Status.Version != "" {
		b.mu.Lock()
		b.coreVersion = result.Status.Version
		b.mu.Unlock()
	}
	if installErr != nil {
		return fmt.Errorf("install sing-box: %s", configuration.PublicLog(installErr.Error()))
	}
	b.setUpdate("core", "success", asset.Version, "", 100)
	return nil
}

func fetchWindowsRelease(ctx context.Context, work, expected string, preview, accelerate bool) (apprelease.Release, error) {
	target := apprelease.Target{
		Arch: "x64", BaseAsset: "sing-man-windows-x64-setup.exe", Extension: "-setup.exe", PublicKey: apprelease.PublicKey, Preview: preview, Accelerate: accelerate,
	}
	return apprelease.Fetch(ctx, target, version, expected, work)
}

func (b *Backend) checkAppInBackground() {
	if !b.download.TryLock() {
		return
	}
	defer b.download.Unlock()
	b.mu.Lock()
	preview, accelerate := b.state.AppPreview, b.state.Accelerate
	eligible := b.updates["app"].State == "idle"
	b.mu.Unlock()
	if !eligible {
		return
	}
	b.setUpdate("app", "checking", "", "", 0)
	defer func() {
		b.mu.Lock()
		checking := b.updates["app"].State == "checking"
		b.mu.Unlock()
		if checking {
			b.setUpdate("app", "idle", "", "", 0)
		}
	}()
	work, err := os.MkdirTemp(b.dir, "update-")
	if err != nil {
		return
	}
	defer os.RemoveAll(work)
	ctx, cancel := context.WithTimeout(b.context, 8*time.Second)
	defer cancel()
	release, err := fetchWindowsRelease(ctx, work, "", preview, accelerate)
	if errors.Is(err, apprelease.ErrOlderRelease) {
		b.setUpdate("app", "latest", version, "", 0)
		return
	}
	if err != nil {
		log.Printf("automatic application update check: %s", configuration.PublicLog(err.Error()))
		return
	}
	if !b.action.TryLock() {
		return
	}
	defer b.action.Unlock()
	b.mu.Lock()
	eligible = b.state.AppPreview == preview && b.updates["app"].State == "checking"
	b.mu.Unlock()
	if !eligible {
		return
	}
	if apprelease.Compare(release.Version, version) > 0 {
		b.setUpdate("app", "available", release.Version, release.Notes, 0)
	} else {
		b.setUpdate("app", "latest", release.Version, "", 0)
	}
}

func (b *Backend) updateApp(ctx context.Context, work string, input Command, preview, accelerate bool) error {
	expected := ""
	if input.Kind == "installUpdate" {
		expected = input.ExpectedVersion
	}
	release, err := fetchWindowsRelease(ctx, work, expected, preview, accelerate)
	if errors.Is(err, apprelease.ErrOlderRelease) && expected == "" {
		b.setUpdate("app", "latest", version, "", 0)
		return nil
	}
	if err != nil {
		return err
	}
	if apprelease.Compare(release.Version, version) <= 0 {
		b.setUpdate("app", "latest", release.Version, "", 0)
		return nil
	}
	if !input.confirmedUpdate(release.Version, false) {
		b.setUpdate("app", "available", release.Version, release.Notes, 0)
		return nil
	}
	name := filepath.Join(work, release.Asset)
	if err := release.Download(ctx, name, b.downloadReporter("app", release.Version, release.Size)); err != nil {
		return err
	}
	b.setUpdate("app", "updating", release.Version, "", 100)
	installer, cancel, err := b.installContext(ctx, 5*time.Minute)
	if err != nil {
		return err
	}
	defer cancel()
	if err := b.runInstaller(installer, work); err != nil {
		return fmt.Errorf("install application: %w", err)
	}
	b.setUpdate("app", "success", release.Version, "", 100)
	return nil
}

func (b *Backend) runInstaller(ctx context.Context, work string) error {
	helper, err := winservice.InstalledHelper()
	if err != nil {
		return err
	}
	b.action.Lock()
	if err := ctx.Err(); err != nil {
		b.action.Unlock()
		return err
	}
	process, err := launchElevatedProcess(helper, windows.ComposeCommandLine([]string{"--install-app-update", work}), 0)
	b.action.Unlock()
	if err != nil {
		return err
	}
	defer windows.CloseHandle(process)
	return waitInstaller(ctx, process, func() {
		b.mu.Lock()
		update := b.updates["app"]
		update.AwaitingInstaller = true
		b.updates["app"] = update
		b.mu.Unlock()
		b.notifyFrontend()
	})
}

// Keep ownership of the download lock and staging files until the helper exits.
func waitInstaller(ctx context.Context, process windows.Handle, pending func()) error {
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { defer close(done); pending() })
	_, err := windows.WaitForSingleObject(process, windows.INFINITE)
	if !stop() {
		<-done
	}
	if err != nil {
		return err
	}
	var status uint32
	if err := windows.GetExitCodeProcess(process, &status); err != nil {
		return err
	}
	if status != 0 {
		return errors.New("elevated application update failed")
	}
	return nil
}

func (b *Backend) removeCore() error {
	ctx, cancel := context.WithTimeout(b.context, 15*time.Second)
	defer cancel()
	_, result, err := b.idleCall(ctx, winservice.Request{Operation: winservice.RemoveCore}, nil, 0)
	if !result.ConfirmsStopped(err) {
		if err == nil {
			return errors.New("kernel is still running")
		}
		return err
	}
	b.setCore(nil)
	proxyErr := b.restoreProxyOrReport()
	if err != nil {
		return errors.Join(err, proxyErr)
	}
	b.mu.Lock()
	b.coreVersion = ""
	b.mu.Unlock()
	b.setUpdate("core", "idle", "", "", 0)
	return proxyErr
}
