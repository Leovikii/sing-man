package main

import (
	"context"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/Leovikii/sing-man/internal/apprelease"
	"github.com/Leovikii/sing-man/internal/corefetch"
	"github.com/Leovikii/sing-man/internal/downloadprogress"
	"github.com/Leovikii/sing-man/internal/winservice"
	"golang.org/x/sys/windows"
)

func (b *Backend) setUpdate(target, state, version, detail string, progress int) {
	b.mu.Lock()
	b.updates[target] = map[string]any{"state": state, "version": version, "progress": progress}
	if state == "available" {
		b.updates[target]["notes"] = detail
	} else if state == "checkError" || state == "installError" {
		b.updates[target]["error"] = detail
	}
	b.mu.Unlock()
	switch state {
	case "checkError", "installError":
		b.recordAppLog("ERROR", "Sing Man update failed ("+target+").")
	case "success":
		b.recordAppLog("INFO", "Sing Man completed the "+target+" update.")
	}
	b.notify()
}

const downloadReportInterval = 200 * time.Millisecond

func (b *Backend) downloadReporter(target, version string, size int64) io.Writer {
	return downloadprogress.New(size, downloadReportInterval, func(value int) {
		b.setUpdate(target, "updating", version, "", value)
	})
}

func (b *Backend) saveUpdateOptions(input Command) (State, string, error) {
	b.mu.Lock()
	next := b.state
	currentCore := b.coreVersion
	b.mu.Unlock()
	if input.Kind == "setUpdatePreview" {
		if input.CorePreview == nil || input.Target != "app" && input.Target != "core" {
			return next, currentCore, errors.New("invalid preview channel")
		}
		if input.Target == "app" {
			next.AppPreview = *input.CorePreview
		} else {
			next.Preview = *input.CorePreview
		}
		if err := b.save("settings.json", next); err != nil {
			return next, currentCore, err
		}
		b.mu.Lock()
		b.state = next
		b.mu.Unlock()
		b.setUpdate(input.Target, "idle", "", "", 0)
		return next, currentCore, nil
	}
	if input.CoreDirect != nil {
		next.Direct = *input.CoreDirect
	}
	if input.CorePreview != nil {
		next.Preview = *input.CorePreview
	}
	if input.Kind == "setCoreDirect" || input.Target == "core" && (input.CoreDirect != nil || input.CorePreview != nil) {
		if err := b.save("settings.json", next); err != nil {
			return next, currentCore, err
		}
		b.mu.Lock()
		b.state = next
		b.mu.Unlock()
	}
	return next, currentCore, nil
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

func (b *Backend) update(ctx context.Context, input Command, next State, currentCore string) error {
	work, err := os.MkdirTemp(b.dir, "update-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	if input.Target == "app" {
		return b.updateApp(ctx, work, input, next.AppPreview)
	}
	client, err := corefetch.New(corefetch.Options{Platform: "windows", Arch: "amd64", Direct: next.Direct, Preview: next.Preview})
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
	service, err := b.serviceConnection(ctx)
	if err != nil {
		return err
	}
	body, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer body.Close()
	result, installErr := service.Upload(ctx, winservice.Request{
		Operation: winservice.InstallCore, Version: asset.Version, Config: candidate.data, Direct: next.Direct, Preview: next.Preview,
	}, body, asset.Size)
	if old != nil && int(result.Status.PID) != old.pid {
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
		return errors.New(publicLog(installErr.Error()))
	}
	b.setUpdate("core", "success", asset.Version, "", 100)
	return nil
}

func fetchWindowsRelease(ctx context.Context, work string, preview bool) (apprelease.Release, error) {
	target := apprelease.Target{
		Arch: "x64", BaseAsset: "sing-man-windows-x64-setup.exe", Extension: "-setup.exe", PublicKey: apprelease.PublicKey, Preview: preview,
	}
	return apprelease.Fetch(ctx, target, version, "", work)
}

func (b *Backend) checkAppInBackground() {
	if !b.download.TryLock() {
		return
	}
	defer b.download.Unlock()
	b.mu.Lock()
	preview := b.state.AppPreview
	eligible := b.updates["app"]["state"] == "idle"
	b.mu.Unlock()
	if !eligible {
		return
	}
	b.setUpdate("app", "checking", "", "", 0)
	defer func() {
		b.mu.Lock()
		checking := b.updates["app"]["state"] == "checking"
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
	release, err := fetchWindowsRelease(ctx, work, preview)
	if errors.Is(err, apprelease.ErrOlderRelease) {
		b.setUpdate("app", "latest", version, "", 0)
		return
	}
	if err != nil {
		log.Printf("automatic application update check: %v", err)
		return
	}
	if !b.action.TryLock() {
		return
	}
	defer b.action.Unlock()
	b.mu.Lock()
	eligible = b.state.AppPreview == preview && b.updates["app"]["state"] == "checking"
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

func (b *Backend) updateApp(ctx context.Context, work string, input Command, preview bool) error {
	install := input.Kind == "installUpdate" && input.ExpectedVersion != ""
	release, err := fetchWindowsRelease(ctx, work, preview)
	if errors.Is(err, apprelease.ErrOlderRelease) && !install {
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
	if _, err := windows.WaitForSingleObject(process, windows.INFINITE); err != nil {
		return err
	}
	var status uint32
	if err := windows.GetExitCodeProcess(process, &status); err != nil {
		return err
	}
	if status != 0 {
		return errors.New("elevated application update failed")
	}
	b.setUpdate("app", "success", release.Version, "", 100)
	return nil
}

func (b *Backend) removeCore() error {
	ctx, cancel := context.WithTimeout(b.context, 15*time.Second)
	defer cancel()
	client, err := b.serviceConnection(ctx)
	if err != nil {
		return err
	}
	result, err := client.Call(ctx, winservice.Request{Operation: winservice.RemoveCore})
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
