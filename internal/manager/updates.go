package manager

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"github.com/Leovikii/sing-man/internal/apprelease"
	"github.com/Leovikii/sing-man/internal/change"
	"github.com/Leovikii/sing-man/internal/configuration"
	"github.com/Leovikii/sing-man/internal/corefetch"
	"github.com/Leovikii/sing-man/internal/downloadprogress"
	"github.com/Leovikii/sing-man/internal/platform"
	"github.com/Leovikii/sing-man/internal/release"
	"github.com/Leovikii/sing-man/internal/store"
)

type updateState struct {
	download   *download
	ID         string `json:"id,omitempty"`
	State      string `json:"state"`
	Version    string `json:"version,omitempty"`
	Progress   int    `json:"progress,omitempty"`
	Error      string `json:"error,omitempty"`
	Notes      string `json:"notes,omitempty"`
	Preview    bool   `json:"preview,omitempty"`
	Accelerate bool   `json:"accelerate,omitempty"`
	CheckedAt  int64  `json:"checkedAt,omitempty"`
	QueuedAt   int64  `json:"queuedAt,omitempty"`
}

const updateLockWait = 30 * time.Second

func updatePath(target string) string {
	return filepath.Join(StateDir, "update-"+target+".json")
}

func readUpdate(target string) updateState {
	if target == "app" || target == "core" {
		if cfg, err := configuration.ReadSettings(SettingsPath); err == nil {
			return readUpdateWithSettings(target, &cfg)
		}
	}
	return readUpdateWithSettings(target, nil)
}

func readUpdateWithSettings(target string, cfg *configuration.Settings) updateState {
	update, err := store.Read[updateState](updatePath(target))
	if err != nil {
		update = updateState{State: "idle"}
	}
	if target == "app" || target == "core" {
		if cfg != nil && update.State != "updating" {
			preview := cfg.Updates.AppPreview
			if target == "core" {
				preview = cfg.Updates.CorePreview
			}
			if preview != update.Preview {
				update = updateState{State: "idle", Preview: preview}
			}
			update.Accelerate = cfg.Updates.Accelerate
		}
		return mergeDownloadProgress(progressPath(target), update)
	}
	return update
}

type progressRecord struct {
	ID       string `json:"id"`
	Progress int    `json:"progress"`
}

func progressPath(target string) string {
	return filepath.Join(RunDir, "progress-"+target+".json")
}

func mergeDownloadProgress(path string, job updateState) updateState {
	if job.ID != "" && job.State == "updating" && job.Progress < 100 {
		progress, err := store.Read[progressRecord](path)
		if err == nil && progress.ID == job.ID && progress.Progress > job.Progress && progress.Progress < 100 {
			job.Progress = progress.Progress
		}
	}
	return job
}

func downloadReporter(target, id string, size int64) io.Writer {
	if err := os.MkdirAll(RunDir, 0o750); err != nil {
		return nil
	}
	path := progressPath(target)
	return downloadprogress.New(size, time.Second, func(percent int) {
		_ = writeDownloadProgress(path, progressRecord{ID: id, Progress: percent})
	})
}

func writeDownloadProgress(path string, progress progressRecord) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".progress-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err := errors.Join(json.NewEncoder(file).Encode(progress), file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

func setUpdateOption(name string, enabled bool) error {
	cfg, err := configuration.ReadSettings(SettingsPath)
	if err != nil {
		return err
	}
	switch name {
	case "accelerate":
		cfg.Updates.Accelerate = enabled
	case "app":
		cfg.Updates.AppPreview = enabled
	case "core":
		cfg.Updates.CorePreview = enabled
	default:
		return errors.New("invalid update option")
	}
	if err := store.WriteJSON(SettingsPath, cfg); err != nil {
		return err
	}
	if name != "accelerate" {
		return setUpdate(name, updateState{State: "idle", Preview: enabled})
	}
	return nil
}

func setUpdate(target string, update updateState) error {
	update.Error = configuration.PublicLog(update.Error)
	if err := store.WriteJSON(updatePath(target), update); err != nil {
		return err
	}
	change.Notify(change.State)
	return nil
}

func UpdateOptions(target string) (preview, accelerate bool) {
	update := readUpdate(target)
	return update.Preview, update.Accelerate
}

// Check before network I/O, then recheck under the mutation lock before commit.
func checkBeforeDownload() error {
	lock, err := Lock()
	if err != nil {
		return err
	}
	defer lock.Close()
	return CheckMaintenance()
}

// CheckMaintenance requires the device lock.
func CheckMaintenance() error {
	if fileExists(corePending) || fileExists(configTransaction) {
		return errBusy
	}
	if err := reconcileQueuedUpdates(); err != nil {
		return err
	}
	for _, target := range []string{"app", "core", "remove-core"} {
		if readUpdate(target).State == "updating" {
			return errBusy
		}
	}
	return nil
}

// A live worker owns the device lock for the whole update. With the lock
// held here, only a recently queued worker can still be about to start.
func reconcileQueuedUpdates() error {
	for _, target := range []string{"app", "core", "remove-core"} {
		job := readUpdate(target)
		if !staleUpdate(job) {
			continue
		}
		job.State, job.Error, job.Progress = "installError", "update worker stopped before completing the update", 0
		if target == "app" {
			job.Error += ". To reinstall in place, run sh install-sing-man.sh install"
		}
		if err := setUpdate(target, job); err != nil {
			return err
		}
	}
	return nil
}

func staleUpdate(job updateState) bool {
	return job.State == "updating" && time.Since(time.Unix(job.QueuedAt, 0)) >= 2*updateLockWait
}

func refreshQueuedUpdates() {
	if !fileExists(corePending) && !fileExists(configTransaction) &&
		!staleUpdate(readUpdateWithSettings("app", nil)) && !staleUpdate(readUpdateWithSettings("core", nil)) && !staleUpdate(readUpdate("remove-core")) {
		return
	}
	lock, err := Lock()
	if err != nil {
		return
	}
	defer lock.Close()
	if err := reconcileQueuedUpdates(); err != nil {
		log.Print(err)
	}
}

func (u updateState) public() release.State {
	return release.State{ID: u.ID, State: u.State, Version: u.Version, Progress: u.Progress, Error: configuration.PublicLog(u.Error), Notes: u.Notes, Preview: u.Preview}
}

func (m Manager) updates(core platform.Core, readable bool, cfg *configuration.Settings) map[string]release.State {
	refreshQueuedUpdates()
	updates := map[string]release.State{"app": readUpdateWithSettings("app", cfg).public()}
	coreUpdate := readUpdateWithSettings("core", cfg)
	if readable && canInstallCore(core) || slices.Contains([]string{"updating", "success", "installError"}, coreUpdate.State) {
		updates["core"] = coreUpdate.public()
	}
	return updates
}

func (m Manager) backgroundAppUpdate(ctx context.Context) bool {
	if !reserveBackgroundCheck() {
		return false
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
	defer cancel()
	return m.checkUpdate(ctx, "app", true) == nil
}

func reserveBackgroundCheck() bool {
	lock, err := Lock()
	if err != nil {
		return false
	}
	defer lock.Close()
	if CheckMaintenance() != nil {
		return false
	}
	previous := readUpdate("app")
	if time.Since(time.Unix(previous.CheckedAt, 0)) < time.Hour {
		return false
	}
	previous.CheckedAt = time.Now().Unix()
	return setUpdate("app", previous) == nil
}

func (m Manager) checkUpdate(ctx context.Context, target string, background bool) error {
	if !slices.Contains([]string{"app", "core"}, target) {
		return errors.New("unsupported update target")
	}
	previous := readUpdate(target)
	preview := previous.Preview
	if previous.State == "updating" {
		return nil
	}
	var version, current, notes string
	var err error
	switch target {
	case "app":
		lookup, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		directory, tempErr := os.MkdirTemp(StateDir, "release-")
		if tempErr != nil {
			return tempErr
		}
		defer os.RemoveAll(directory)
		record, fetchErr := fetchRelease(lookup, m.Version, "", directory, previous)
		if errors.Is(fetchErr, apprelease.ErrOlderRelease) {
			record.Version, fetchErr = m.Version, nil
		}
		version, current, err = record.Version, m.Version, fetchErr
		notes = record.Notes
	case "core":
		core, readErr := platform.Read(ctx)
		if err = readErr; err == nil {
			if !canInstallCore(core) {
				return errors.New("installed sing-box version could not be verified")
			}
			var release corefetch.Asset
			release, err = coreLatest(ctx, preview)
			version, notes, current = release.Version, release.Notes, core.Version
		}
	default:
		return errors.New("unsupported update target")
	}
	if err != nil && background {
		log.Printf("automatic application update check: %s", configuration.PublicLog(err.Error()))
		return nil
	}
	lock, lockErr := Lock()
	if lockErr != nil {
		return lockErr
	}
	defer lock.Close()
	if err := CheckMaintenance(); err != nil {
		return errBusy
	}
	latest := readUpdate(target)
	previous.Accelerate = latest.Accelerate
	if latest != previous {
		return errBusy
	}
	if err != nil {
		if target == "core" {
			return setUpdate("core", updateState{State: "checkError", Error: err.Error(), Accelerate: previous.Accelerate, Preview: preview})
		}
		previous.State, previous.Error = "checkError", err.Error()
		return setUpdate(target, previous)
	}
	availability := "available"
	if target == "core" {
		if current != "" && corefetch.Compare(version, current) <= 0 {
			availability = "latest"
		}
		return setUpdate("core", updateState{State: availability, Version: version, Notes: notes, Accelerate: previous.Accelerate, Preview: preview})
	}
	if current != "" && apprelease.Compare(version, current) <= 0 {
		availability = "latest"
	}
	return setUpdate(target, updateState{State: availability, Version: version, Notes: notes, Preview: preview, Accelerate: previous.Accelerate, CheckedAt: time.Now().Unix()})
}

func RequestAppUpdate(current, version string) error {
	if os.Geteuid() != 0 {
		return errors.New("run the installer as root")
	}
	if !apprelease.ValidVersion(version) || !apprelease.ValidVersion(current) || apprelease.Compare(version, current) <= 0 {
		return errors.New("the target must be newer than the installed version")
	}
	lock, err := Lock()
	if err != nil {
		return err
	}
	defer lock.Close()
	return startUpdate("app", version)
}

func WriteUpdateStatus(w io.Writer, target string) error {
	if !slices.Contains([]string{"app", "core"}, target) {
		return errors.New("unsupported update target")
	}
	refreshQueuedUpdates()
	return json.NewEncoder(w).Encode(readUpdate(target))
}

type UpdateProgress struct {
	ID, State, Version, Error string
	Percent                   int
}

func ReadUpdateProgress(target string) UpdateProgress {
	if !slices.Contains([]string{"app", "core"}, target) {
		return UpdateProgress{}
	}
	refreshQueuedUpdates()
	job := readUpdate(target)
	return UpdateProgress{ID: job.ID, State: job.State, Version: job.Version, Error: job.Error, Percent: job.Progress}
}

func startUpdate(target, version string) error {
	if !slices.Contains([]string{"app", "core"}, target) {
		return errors.New("unsupported update target")
	}
	if err := reconcileQueuedUpdates(); err != nil {
		return err
	}
	if readUpdate("remove-core").State == "updating" {
		return errBusy
	}
	for _, other := range []string{"app", "core"} {
		if other != target && readUpdate(other).State == "updating" {
			return errBusy
		}
	}
	current := readUpdate(target)
	if current.State == "updating" {
		if version != "" && current.Version != version {
			return errBusy
		}
		return nil
	}
	if fileExists(corePending) || fileExists(configTransaction) {
		return errBusy
	}
	if version != "" {
		current = updateState{Version: version, Preview: current.Preview, Accelerate: current.Accelerate}
	} else if target == "app" && (current.State != "available" || current.Version == "") {
		return errors.New("check for an application update first")
	}
	if target == "core" {
		// A failed download can leave an old version in the status file.
		// Only a checked release or an explicit target pins the next job.
		if version == "" && current.State != "available" {
			current.Version = ""
		}
	}
	return launchUpdate(target, current)
}

// systemd-run imports named variables from its environment without putting proxy credentials in argv.
func updateUnitArgs(executable, target, id string) []string {
	args := []string{"--quiet", "--collect", "--unit=sing-man-update-" + id}
	for _, name := range []string{"HTTPS_PROXY", "https_proxy", "NO_PROXY", "no_proxy"} {
		if _, ok := os.LookupEnv(name); ok {
			args = append(args, "--setenv="+name)
		}
	}
	return append(args, executable, "apply-update", target, id)
}

func launchUpdate(target string, current updateState) error {
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	var bytes [12]byte
	rand.Read(bytes[:])
	current.ID = hex.EncodeToString(bytes[:])
	current.State, current.Error, current.Progress = "updating", "", 0
	current.QueuedAt = time.Now().Unix()
	if err := setUpdate(target, current); err != nil {
		return err
	}
	cmd := exec.Command(executable, "apply-update", target, current.ID)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if platform.Debian() {
		ctx, cancel := context.WithTimeout(context.Background(), updateLockWait/2)
		defer cancel()
		cmd = exec.CommandContext(ctx, "/usr/bin/systemd-run", updateUnitArgs(executable, target, current.ID)...)
		if err := cmd.Run(); err != nil {
			current.State, current.Error = "installError", err.Error()
			return errors.Join(err, setUpdate(target, current))
		}
		return nil
	}
	if err := cmd.Start(); err != nil {
		current.State, current.Error = "installError", err.Error()
		return errors.Join(err, setUpdate(target, current))
	}
	go cmd.Wait()
	return nil
}

func RunUpdate(ctx context.Context, target, id, appVersion string) error {
	if !slices.Contains([]string{"app", "core", "remove-core"}, target) {
		return errors.New("unsupported update target")
	}
	var lock *os.File
	var err error
	lockCtx, cancelLock := context.WithTimeout(ctx, updateLockWait)
	defer cancelLock()
	retry := time.NewTicker(100 * time.Millisecond)
	defer retry.Stop()
	for {
		lock, err = Lock()
		if err == nil {
			break
		}
		if !errors.Is(err, errBusy) {
			return err
		}
		select {
		case <-lockCtx.Done():
			return lockCtx.Err()
		case <-retry.C:
		}
	}
	retry.Stop()
	cancelLock()
	defer lock.Close()
	job := readUpdate(target)
	if job.ID != id || job.State != "updating" {
		return errors.New("unknown update job")
	}
	requested := job.Version
	if target != "remove-core" {
		defer os.Remove(progressPath(target))
		job.Progress = 0
		var cancel context.CancelCauseFunc
		ctx, cancel = context.WithCancelCause(ctx)
		defer cancel(nil)
		if err = job.listen(cancel); err != nil {
			job.State, job.Error = "installError", err.Error()
			return errors.Join(err, setUpdate(target, job))
		}
	}
	if target == "core" {
		core, readErr := platform.Read(ctx)
		err = readErr
		if err == nil {
			if !canInstallCore(core) {
				err = errors.New("installed sing-box version could not be verified")
			} else {
				err = installCorePackage(ctx, core, &job)
			}
		}
	} else if target == "remove-core" {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
		defer cancel()
		err = uninstallCoreLocked(ctx, job.Accelerate)
	} else {
		err = installApp(ctx, appVersion, &job)
	}
	job.stopListening()
	if errors.Is(context.Cause(ctx), errDownloadCanceled) {
		job.State, job.Error, job.Progress, job.Version = "idle", "", 0, requested
		if requested != "" {
			job.State = "available"
		}
		return setUpdate(target, job)
	}
	if err != nil {
		job.State, job.Error, job.Progress = "installError", configuration.PublicLog(err.Error()), 0
		err = errors.New(job.Error)
		log.Printf("%s update failed: %s", target, job.Error)
	} else if job.State != "latest" {
		job.State, job.Progress = "success", 100
	}
	return errors.Join(err, setUpdate(target, job))
}

func (m Manager) job(w http.ResponseWriter, r *http.Request) {
	refreshQueuedUpdates()
	id := r.PathValue("id")
	for _, target := range []string{"app", "core", "remove-core"} {
		update := readUpdate(target)
		if update.ID != "" && update.ID == id {
			reply(w, update.public())
			return
		}
	}
	http.NotFound(w, r)
}

func PrepareUninstall(ctx context.Context) error {
	lock, err := Lock()
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := CheckMaintenance(); err != nil {
		return err
	}
	defer os.Remove(progressPath("app"))
	defer os.Remove(progressPath("core"))
	return errors.Join(platform.PanelAction(ctx, "stop"), platform.PanelAction(ctx, "disable"),
		platform.DisableCoreHelper(ctx, platform.FallbackService), restoreNativeCore(ctx), platform.StopCoreBoot(ctx))
}

func restoreNativeCore(ctx context.Context) error {
	state, err := readState()
	if err != nil {
		return err
	}
	origin, err := store.Read[coreOrigin](coreOriginPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	core, err := platform.Read(ctx)
	if err != nil {
		if origin.Path == "" && state.Hash == "" {
			return nil
		}
		return err
	}
	if core.Version == "" {
		if origin.Path != "" && origin.Path == core.Config && origin.Content == nil {
			active, err := readConfig(core.Config)
			if err != nil {
				return err
			}
			if bytes.Equal(active, []byte(defaultCoreConfig)) {
				return restoreFile(core.Config, nil)
			}
		}
		return nil
	}
	var removed bool
	if origin.Path == core.Config {
		removed, err = restoreCoreConfigOnUninstall(ctx, core, state, origin)
		if err != nil {
			return err
		}
	} else if origin.Path == "" && core.Package && WebUIEnabled() {
		active, err := readConfig(core.Config)
		if err != nil {
			return err
		}
		if state.Hash == configDigest(active) {
			if err := ApplyWebUIModeLocked(ctx, false); err != nil {
				return err
			}
		}
	}
	if !core.Fallback {
		if removed {
			return platform.SetBoot(ctx, false, false)
		}
		delayed, err := platform.CoreBootDelayed(ctx)
		if err != nil {
			return err
		}
		if delayed {
			if err := platform.SetBoot(ctx, true, false); err != nil {
				return fmt.Errorf("restore native autostart: %w", err)
			}
		}
	}
	return nil
}

func restoreCoreConfigOnUninstall(ctx context.Context, core platform.Core, state State, origin coreOrigin) (bool, error) {
	original := origin.Content
	active, err := readConfig(core.Config)
	if err != nil || bytes.Equal(active, original) {
		return active == nil && original == nil, err
	}
	if !(active == nil && state.needsConfiguration()) && configDigest(active) != state.Hash && !bytes.Equal(active, []byte(defaultCoreConfig)) {
		return false, nil
	}
	if original == nil && core.Running {
		if err := platform.Action(ctx, "stop"); err != nil {
			return false, err
		}
		if err := platform.Wait(ctx, false); err != nil {
			return false, err
		}
	}
	if original != nil {
		if err := store.WriteOwned(core.Config, original, origin.Mode, origin.Group); err != nil {
			return false, err
		}
	} else if err := restoreFile(core.Config, nil); err != nil {
		return false, err
	}
	if original != nil && core.Running {
		restart := func(ctx context.Context) error {
			if err := platform.Action(ctx, "restart"); err != nil {
				return err
			}
			return platform.Wait(ctx, true)
		}
		if err := restart(ctx); err != nil {
			if rollback := store.Write(core.Config, active, 0600); rollback != nil {
				return false, errors.Join(err, rollback)
			}
			rollback, cancel := context.WithTimeout(context.WithoutCancel(ctx), 45*time.Second)
			defer cancel()
			return false, errors.Join(err, restart(rollback))
		}
	}
	return original == nil, nil
}

func Uninstall(ctx context.Context) error {
	var err error
	if platform.Debian() {
		err = commandOK(ctx, "/usr/bin/dpkg", "--purge", "sing-man")
	} else {
		if err := PrepareUninstall(ctx); err != nil {
			return err
		}
		err = removePackage(ctx, "sing-man")
	}
	if err != nil {
		return err
	}
	for _, path := range []string{ConfigDir, StateDir, RunDir, lockPath} {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("uninstall did not clear %s", path)
		}
	}
	return nil
}
