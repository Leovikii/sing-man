package manager

import (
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
	"syscall"
	"time"

	"github.com/Leovikii/sing-man/internal/apprelease"
	"github.com/Leovikii/sing-man/internal/corefetch"
	"github.com/Leovikii/sing-man/internal/platform"
	"github.com/Leovikii/sing-man/internal/store"
)

type updateState struct {
	ID        string `json:"id,omitempty"`
	State     string `json:"state"`
	Version   string `json:"version,omitempty"`
	Progress  int    `json:"progress,omitempty"`
	Error     string `json:"error,omitempty"`
	Notes     string `json:"notes,omitempty"`
	Mirror    string `json:"mirror,omitempty"`
	Preview   bool   `json:"preview,omitempty"`
	Direct    bool   `json:"direct,omitempty"`
	CheckedAt int64  `json:"checkedAt,omitempty"`
}

func updatePath(target string) string {
	return filepath.Join(StateDir, "update-"+target+".json")
}

func readUpdate(target string) updateState {
	update, err := store.Read[updateState](updatePath(target))
	if err != nil {
		return updateState{State: "idle"}
	}
	return update
}

func setUpdate(target string, update updateState) error {
	return store.WriteJSON(updatePath(target), update)
}

func UpdateOptions(target string) (preview, direct bool) {
	update := readUpdate(target)
	return update.Preview, update.Direct
}

func setCoreDirect(direct bool) error {
	current := readUpdate("core")
	if current.Direct == direct {
		return nil
	}
	return setUpdate("core", updateState{State: "idle", Direct: direct, Preview: current.Preview})
}

func CheckMaintenance() error {
	if fileExists(corePending) || fileExists(configTransaction) || fileExists(appPending) ||
		readUpdate("app").State == "updating" || readUpdate("core").State == "updating" {
		return errBusy
	}
	return nil
}

func (m Manager) updates(ctx context.Context, core platform.Core, state State) map[string]updateState {
	updates := make(map[string]updateState)
	if fileExists(trustedReleaseKey) {
		updates["app"] = readUpdate("app")
	}
	coreUpdate := readUpdate("core")
	if canManageCore(core, state) || oneOf(coreUpdate.State, "updating", "success", "installError") {
		updates["core"] = coreUpdate
	}
	return updates
}

func (m Manager) backgroundAppUpdate(ctx context.Context) bool {
	if !fileExists(trustedReleaseKey) || !reserveBackgroundCheck() {
		return false
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
	defer cancel()
	return m.checkUpdate(ctx, "app", true, false, false) == nil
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

func (m Manager) checkUpdate(ctx context.Context, target string, background, direct, preview bool) error {
	if !oneOf(target, "app", "core") {
		return errors.New("unsupported update target")
	}
	previous := readUpdate(target)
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
		record, fetchErr := fetchRelease(lookup, m.Version, "", "", directory)
		version, current, err = record.Version, m.Version, fetchErr
		notes = record.Notes
	case "core":
		core, readErr := platform.Read(ctx)
		state, stateErr := readState()
		if err = errors.Join(readErr, stateErr); err == nil {
			if !canManageCore(core, state) {
				return errors.New("existing sing-box installation needs to be managed before updating")
			}
			var release corefetch.Asset
			release, err = coreLatest(ctx, direct, preview)
			version, notes, current = release.Version, release.Notes, core.Version
		}
	default:
		return errors.New("unsupported update target")
	}
	if err != nil {
		if background {
			log.Printf("automatic application update check: %v", err)
			return nil
		}
		if target == "core" {
			return setUpdate("core", updateState{State: "checkError", Error: err.Error(), Direct: direct, Preview: preview})
		}
		previous := readUpdate(target)
		return setUpdate(target, updateState{State: "checkError", Error: err.Error(), Version: previous.Version, Notes: previous.Notes, Preview: previous.Preview})
	}
	availability := "available"
	if target == "core" {
		if current != "" && corefetch.Compare(version, current) <= 0 {
			availability = "latest"
		}
		return setUpdate("core", updateState{State: availability, Version: version, Notes: notes, Direct: direct, Preview: preview})
	}
	if current != "" && apprelease.Compare(version, current) <= 0 {
		availability = "latest"
	}
	if background {
		lock, err := Lock()
		if err != nil {
			return err
		}
		defer lock.Close()
		if CheckMaintenance() != nil || readUpdate(target) != previous {
			return errBusy
		}
	}
	return setUpdate(target, updateState{State: availability, Version: version, Notes: notes, Preview: previous.Preview, CheckedAt: time.Now().Unix()})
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
	return startUpdate("app", version, "", nil, nil)
}

func WriteUpdateStatus(w io.Writer, target string) error {
	if !oneOf(target, "app", "core") {
		return errors.New("unsupported update target")
	}
	return json.NewEncoder(w).Encode(readUpdate(target))
}

func startUpdate(target, version, mirror string, preview, direct *bool) error {
	if !oneOf(target, "app", "core") {
		return errors.New("unsupported update target")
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
	if target == "app" && (!fileExists(trustedReleaseKey) || !fileExists(appCache)) {
		return errors.New("reinstall a verified Sing Man package before enabling application updates")
	}
	if fileExists(corePending) || fileExists(configTransaction) || fileExists(appPending) {
		return errors.New("a previous operation needs recovery")
	}
	if version != "" {
		current = updateState{Version: version, Mirror: mirror, Preview: current.Preview}
	} else if target == "app" && (current.State != "available" || current.Version == "") {
		return errors.New("check for an application update first")
	}
	if target == "core" {
		nextDirect, nextPreview := current.Direct, current.Preview
		if direct != nil {
			nextDirect = *direct
		}
		if preview != nil {
			nextPreview = *preview
		}
		if current.Direct != nextDirect || current.Preview != nextPreview {
			current = updateState{Direct: nextDirect, Preview: nextPreview}
		}
	}
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	var bytes [12]byte
	rand.Read(bytes[:])
	current.ID = hex.EncodeToString(bytes[:])
	current.State, current.Error, current.Progress = "updating", "", 0
	if err := setUpdate(target, current); err != nil {
		return err
	}
	cmd := exec.Command(executable, "apply-update", target, current.ID)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if platform.Debian() {
		cmd = exec.Command("/usr/bin/systemd-run", "--quiet", "--collect", "--unit=sing-man-update-"+current.ID, executable, "apply-update", target, current.ID)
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
	if !oneOf(target, "app", "core") {
		return errors.New("unsupported update target")
	}
	start := time.Now()
	var lock *os.File
	var err error
	for lock == nil {
		lock, err = Lock()
		if err != nil && (!errors.Is(err, errBusy) || time.Since(start) > 6*time.Second) {
			job := readUpdate(target)
			if job.ID == id {
				job.State, job.Error = "installError", err.Error()
				setUpdate(target, job)
			}
			return err
		}
		time.Sleep(100 * time.Millisecond)
	}
	defer lock.Close()
	job := readUpdate(target)
	if job.ID != id || job.State != "updating" {
		return errors.New("unknown update job")
	}
	if target == "core" {
		state, stateErr := readState()
		core, readErr := platform.Read(ctx)
		err = errors.Join(stateErr, readErr)
		if err == nil {
			if !canManageCore(core, state) {
				err = errors.New("existing sing-box installation needs to be managed before updating")
			} else if job.Version == "" || core.Version == "" {
				var release corefetch.Asset
				release, err = coreLatest(ctx, job.Direct, job.Preview)
				job.Version = release.Version
			}
			if err == nil {
				if core.Version != "" && corefetch.Compare(job.Version, core.Version) <= 0 {
					job.State = "latest"
					return setUpdate(target, job)
				}
				err = installCorePackage(ctx, job.Version, job.Direct, job.Preview)
			}
		}
	} else {
		job.Version, err = installApp(ctx, appVersion, job)
		job.Mirror = ""
	}
	if err != nil {
		job.State, job.Error = "installError", err.Error()
	} else {
		job.State, job.Progress = "success", 100
	}
	return errors.Join(err, setUpdate(target, job))
}

func (m Manager) job(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	for _, target := range []string{"app", "core"} {
		update := readUpdate(target)
		if update.ID != "" && update.ID == id {
			reply(w, update)
			return
		}
	}
	http.NotFound(w, r)
}

func Relinquish(ctx context.Context) error {
	lock, err := Lock()
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := CheckMaintenance(); err != nil {
		return err
	}
	return relinquish(ctx)
}

func relinquish(ctx context.Context) error {
	if WebUIEnabled() {
		if err := ApplyWebUIModeLocked(ctx, false); err != nil {
			return err
		}
	}
	state, err := readState()
	if err != nil {
		return err
	}
	if !state.Adopted {
		return nil
	}
	core, err := platform.Read(ctx)
	if err != nil {
		return err
	}
	if core.Package {
		delayed, err := platform.CoreBootDelayed(ctx)
		if err != nil {
			return err
		}
		if err := platform.SetBoot(ctx, core.Boot || delayed, false); err != nil {
			return fmt.Errorf("restore native autostart: %w", err)
		}
	}
	state.Adopted, state.Delayed = false, false
	state.Boot = nil
	return saveState(state)
}

func Uninstall(ctx context.Context) error {
	if platform.Debian() {
		return removePackage(ctx, "sing-man")
	}
	lock, err := Lock()
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := CheckMaintenance(); err != nil {
		return err
	}
	if err := relinquish(ctx); err != nil {
		return err
	}
	if err := platform.PanelAction(ctx, "stop"); err != nil {
		return err
	}
	if err := platform.PanelAction(ctx, "disable"); err != nil {
		return err
	}
	return removePackage(ctx, "sing-man")
}
