package manager

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/Leovikii/sing-man/server/internal/platform"
	"github.com/Leovikii/sing-man/server/internal/store"
)

type updateState struct {
	ID        string `json:"id,omitempty"`
	State     string `json:"state"`
	Version   string `json:"version,omitempty"`
	Progress  int    `json:"progress,omitempty"`
	Error     string `json:"error,omitempty"`
	Notes     string `json:"notes,omitempty"`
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
	if coreChannel(ctx, core, state) != "" || oneOf(coreUpdate.State, "updating", "success", "installError") {
		updates["core"] = coreUpdate
	}
	return updates
}

func (m Manager) checkUpdate(ctx context.Context, target string, background bool) error {
	if oneOf(target, "app", "core") && readUpdate(target).State == "updating" {
		return nil
	}
	if background {
		previous := readUpdate("app")
		if target != "app" || previous.State == "updating" || time.Since(time.Unix(previous.CheckedAt, 0)) < time.Hour {
			return nil
		}
		previous.CheckedAt = time.Now().Unix()
		if err := setUpdate("app", previous); err != nil {
			return err
		}
		local, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		ctx = local
	}
	var version, current, notes string
	var err error
	switch target {
	case "app":
		directory, tempErr := os.MkdirTemp(StateDir, "release-")
		if tempErr != nil {
			return tempErr
		}
		defer os.RemoveAll(directory)
		record, fetchErr := fetchRelease(ctx, m.Version, directory)
		version, current, err = record.Version, m.Version, fetchErr
		notes = record.Notes
	case "core":
		version, err = coreLatest(ctx)
		if err == nil {
			core, readErr := platform.Read(ctx)
			if readErr != nil {
				return readErr
			}
			state, stateErr := readState()
			if stateErr != nil {
				return stateErr
			}
			channel := coreChannel(ctx, core, state)
			current = coreCurrent(ctx, core, channel)
			if current != "" && (channel == "repository" || channel == "apt") {
				availability := "latest"
				if isNewCore(ctx, channel, current, version) {
					availability = "available"
				}
				return setUpdate("core", updateState{State: availability, Version: version})
			}
		}
	default:
		return errors.New("unsupported update target")
	}
	if err != nil {
		if background {
			log.Printf("automatic application update check: %v", err)
			return nil
		}
		return setUpdate(target, updateState{State: "checkError", Error: err.Error()})
	}
	availability := "available"
	if current != "" && versionOrder(version, current) <= 0 {
		availability = "latest"
	}
	return setUpdate(target, updateState{State: availability, Version: version, Notes: notes, CheckedAt: time.Now().Unix()})
}

func (m Manager) startUpdate(target string) error {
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
		return nil
	}
	if target == "app" && (!fileExists(trustedReleaseKey) || !fileExists(appCache)) {
		return errors.New("reinstall a verified Sing Man package before enabling application updates")
	}
	if fileExists(corePending) || fileExists(configTransaction) || fileExists(appPending) {
		return errors.New("a previous operation needs recovery")
	}
	var bytes [12]byte
	rand.Read(bytes[:])
	current.ID = hex.EncodeToString(bytes[:])
	current.State, current.Error, current.Progress = "updating", "", 0
	if err := setUpdate(target, current); err != nil {
		return err
	}
	executable, err := os.Executable()
	if err != nil {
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
		if err == nil && job.Version == "" {
			job.Version, err = coreLatest(ctx)
		}
		if err == nil {
			channel := coreChannel(ctx, core, state)
			if channel == "" {
				err = errors.New("no supported core update channel")
			} else if current := coreCurrent(ctx, core, channel); current != "" && !isNewCore(ctx, channel, current, job.Version) {
				job.State = "latest"
				return setUpdate(target, job)
			} else {
				err = installCore(ctx, job.Version)
			}
		}
	} else {
		job.Version, err = installApp(ctx, appVersion, job)
	}
	if err != nil {
		job.State, job.Error = "installError", err.Error()
	} else {
		job.State, job.Progress = "success", 100
	}
	return errors.Join(err, setUpdate(target, job))
}

func isNewCore(ctx context.Context, channel, current, target string) bool {
	if channel == "apt" {
		return commandOK(ctx, "/usr/bin/dpkg", "--compare-versions", target, "gt", current) == nil
	}
	if channel == "repository" {
		output, _ := platform.Run(ctx, "/usr/bin/apk", "version", "--test", current, target)
		return strings.TrimSpace(string(output)) == "<"
	}
	return versionOrder(target, current) > 0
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
	for _, service := range []string{"sing-man", "sing-man-worker"} {
		if platform.Service(ctx, service, "running") == nil {
			if err := platform.Service(ctx, service, "stop"); err != nil {
				return err
			}
		}
		if err := platform.Service(ctx, service, "disable"); err != nil {
			return err
		}
	}
	return removePackage(ctx, "sing-man")
}
