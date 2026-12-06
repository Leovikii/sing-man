package main

import (
	"archive/zip"
	"context"
	"errors"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/Leovikii/sing-man/cmd/cli/packaging"
	"github.com/Leovikii/sing-man/internal/apprelease"
	"github.com/Leovikii/sing-man/internal/corefetch"
	"golang.org/x/sys/windows"
)

func (b *Backend) setUpdate(target, state, version, detail string, progress int) {
	b.mu.Lock()
	b.updates[target] = map[string]any{"state": state, "version": version, "progress": progress}
	if state == "available" {
		b.updates[target]["notes"] = detail
	} else if detail != "" {
		b.updates[target]["error"] = detail
	}
	b.mu.Unlock()
	b.notify()
}

type downloadProgress struct {
	written, size int64
	last          int
	report        func(int)
}

func (p *downloadProgress) Write(data []byte) (int, error) {
	p.written += int64(len(data))
	percent := int(100 * p.written / p.size)
	if percent != p.last {
		p.last = percent
		p.report(min(100, percent))
	}
	return len(data), nil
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

func (b *Backend) update(ctx context.Context, input Command, next State, currentCore string) error {
	install := input.Kind == "installUpdate"
	work, err := os.MkdirTemp(b.dir, "update-")
	if err != nil {
		return err
	}
	keep := false
	defer func() {
		if !keep {
			os.RemoveAll(work)
		}
	}()
	if input.Target == "app" {
		keep, err = b.updateApp(ctx, work, install, next.AppPreview)
		return err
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
	if !install {
		status := "available"
		if currentCore != "" && corefetch.Compare(asset.Version, currentCore) <= 0 {
			status = "latest"
		}
		b.setUpdate("core", status, asset.Version, asset.Notes, 0)
		return nil
	}
	if currentCore != "" && corefetch.Compare(asset.Version, currentCore) <= 0 {
		b.setUpdate("core", "latest", asset.Version, "", 0)
		return nil
	}
	archive := filepath.Join(work, asset.Name)
	progress := &downloadProgress{size: asset.Size, report: func(value int) { b.setUpdate("core", "updating", asset.Version, "", value) }}
	if err := client.Download(ctx, asset, archive, progress); err != nil {
		return err
	}
	stage := filepath.Join(work, "staged")
	if err := extractWindowsCore(archive, stage); err != nil {
		return err
	}
	if installed, err := versionAt(ctx, filepath.Join(stage, "sing-box.exe")); err != nil || installed != asset.Version {
		return errors.New("staged sing-box does not match the selected release")
	}
	b.action.Lock()
	defer b.action.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	b.mu.Lock()
	next, running := b.state, b.core != nil
	b.mu.Unlock()
	if err := b.activateCore(ctx, next, stage, asset.Version, running); err != nil {
		return err
	}
	b.setUpdate("core", "success", asset.Version, "", 100)
	return nil
}

func extractWindowsCore(archive, dest string) error {
	reader, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer reader.Close()
	if err := os.Mkdir(dest, 0o700); err != nil {
		return err
	}
	for _, entry := range reader.File {
		var name string
		switch strings.ToLower(filepath.Base(entry.Name)) {
		case "sing-box.exe":
			name = "sing-box.exe"
		case "wintun.dll":
			name = "wintun.dll"
		case "windivert.dll":
			name = "WinDivert.dll"
		case "windivert64.sys":
			name = "WinDivert64.sys"
		default:
			continue
		}
		if !entry.Mode().IsRegular() || entry.UncompressedSize64 > 128<<20 {
			return errors.New("unexpected sing-box archive entry")
		}
		if err := extractCoreFile(entry, filepath.Join(dest, name)); err != nil {
			return err
		}
	}
	return nil
}

func extractCoreFile(entry *zip.File, dest string) error {
	source, err := entry.Open()
	if err != nil {
		return err
	}
	defer source.Close()
	file, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(file, io.LimitReader(source, int64(entry.UncompressedSize64)+1))
	return errors.Join(copyErr, file.Close())
}

func (b *Backend) activateCore(ctx context.Context, state State, stage, version string, running bool) error {
	var candidate coreCandidate
	var err error
	profile, configured := state.active()
	if configured {
		candidate, err = b.checkCore(ctx, profile, state.Overrides, filepath.Join(stage, "sing-box.exe"))
		if err != nil {
			return err
		}
	}
	current := filepath.Dir(b.executable())
	_, currentErr := os.Stat(current)
	if currentErr != nil && !os.IsNotExist(currentErr) {
		return currentErr
	}
	backupDir, err := os.MkdirTemp(b.dir, "core-rollback-")
	if err != nil {
		return err
	}
	backup := filepath.Join(backupDir, "core")
	keepBackup := false
	defer func() {
		if !keepBackup {
			os.RemoveAll(backupDir)
		}
	}()
	if err := b.stopCore(); err != nil {
		return err
	}
	if currentErr == nil {
		if err := renameCore(current, backup); err != nil {
			if running {
				return errors.Join(err, b.restoreCore(profile, state.Overrides))
			}
			return err
		}
	}
	err = renameCore(stage, current)
	if err == nil && running {
		if err = b.startCore(ctx, candidate); err != nil {
			err = errors.Join(err, b.stopCore(), renameCore(current, stage))
		}
	}
	if err != nil {
		if currentErr == nil {
			if rollback := renameCore(backup, current); rollback != nil {
				keepBackup = true
				return errors.Join(err, rollback)
			}
			if running {
				err = errors.Join(err, b.restoreCore(profile, state.Overrides))
			}
		}
		return err
	}
	b.mu.Lock()
	b.coreVersion = version
	b.mu.Unlock()
	return nil
}

func renameCore(from, to string) error {
	for attempt := 0; ; attempt++ {
		err := os.Rename(from, to)
		if attempt == 4 || !(errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_LOCK_VIOLATION) || errors.Is(err, windows.ERROR_ACCESS_DENIED)) {
			return err
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func fetchWindowsRelease(ctx context.Context, work string, preview bool) (apprelease.Release, error) {
	target := apprelease.Target{
		Arch: "x64", BaseAsset: "sing-man-windows-x64-setup.exe", Extension: "-setup.exe", PublicKey: []byte(packaging.ReleasePublicKey), Preview: preview,
	}
	return apprelease.Fetch(ctx, target, version, "", "", work)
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
	work, err := os.MkdirTemp(b.dir, "update-")
	if err != nil {
		return
	}
	defer os.RemoveAll(work)
	ctx, cancel := context.WithTimeout(b.context, 8*time.Second)
	defer cancel()
	release, err := fetchWindowsRelease(ctx, work, preview)
	if err != nil {
		log.Printf("automatic application update check: %v", err)
		return
	}
	if !b.action.TryLock() {
		return
	}
	defer b.action.Unlock()
	b.mu.Lock()
	eligible = b.state.AppPreview == preview && b.updates["app"]["state"] == "idle"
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

func (b *Backend) updateApp(ctx context.Context, work string, install, preview bool) (bool, error) {
	release, err := fetchWindowsRelease(ctx, work, preview)
	if err != nil {
		return false, err
	}
	if apprelease.Compare(release.Version, version) <= 0 {
		b.setUpdate("app", "latest", release.Version, "", 0)
		return false, nil
	}
	if !install {
		b.setUpdate("app", "available", release.Version, release.Notes, 0)
		return false, nil
	}
	name := filepath.Join(work, release.Asset)
	progress := &downloadProgress{size: release.Size, report: func(value int) { b.setUpdate("app", "updating", release.Version, "", value) }}
	if err := release.Download(ctx, name, progress); err != nil {
		return false, err
	}
	b.setUpdate("app", "updating", release.Version, "", 100)
	b.action.Lock()
	defer b.action.Unlock()
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if err := b.stopCore(); err != nil {
		return false, err
	}
	exe, err := os.Executable()
	if err != nil {
		return false, err
	}
	installer := exec.Command(name)
	installer.SysProcAttr = &syscall.SysProcAttr{CmdLine: windows.EscapeArg(name) + " /S /UPDATE /D=" + filepath.Dir(exe)}
	if err := installer.Start(); err != nil {
		return false, err
	}
	installer.Process.Release()
	go b.quit()
	return true, nil
}

func (b *Backend) removeCore() error {
	if err := b.stopCore(); err != nil {
		return err
	}
	current := filepath.Dir(b.executable())
	removed := filepath.Join(b.dir, "removed-core-"+newID())
	if err := renameCore(current, removed); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	b.mu.Lock()
	b.coreVersion = ""
	b.mu.Unlock()
	b.setUpdate("core", "idle", "", "", 0)
	configErr := os.Remove(filepath.Join(b.dir, "running.json"))
	if errors.Is(configErr, os.ErrNotExist) {
		configErr = nil
	}
	return errors.Join(os.RemoveAll(removed), configErr)
}
