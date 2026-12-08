package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const appContainerMappings = `Software\Classes\Local Settings\Software\Microsoft\Windows\CurrentVersion\AppContainer\Mappings`

var appContainerSID = regexp.MustCompile(`\bS-1-15-2(?:-[0-9]+){1,12}\b`)

type UWPApp struct {
	SID         string `json:"sid"`
	Name        string `json:"name"`
	PackageName string `json:"packageName"`
	Exempt      bool   `json:"exempt"`
}

type UWPChange struct {
	SID    string `json:"sid"`
	Exempt bool   `json:"exempt"`
}

func checkNetIsolation(ctx context.Context, args ...string) ([]byte, error) {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, err
	}
	command := hiddenCommand(ctx, filepath.Join(dir, "CheckNetIsolation.exe"), append([]string{"LoopbackExempt"}, args...)...)
	return command.CombinedOutput()
}

func uwpApps(ctx context.Context) ([]UWPApp, error) {
	apps := []UWPApp{}
	key, err := registry.OpenKey(registry.CURRENT_USER, appContainerMappings, registry.ENUMERATE_SUB_KEYS)
	if errors.Is(err, registry.ErrNotExist) {
		return apps, nil
	}
	if err != nil {
		return nil, err
	}
	defer key.Close()
	names, err := key.ReadSubKeyNames(-1)
	if err != nil {
		return nil, err
	}
	output, err := checkNetIsolation(ctx, "-s")
	if err != nil {
		return nil, fmt.Errorf("read UWP loopback exemptions: %w", err)
	}
	// Parse only SIDs, which are ASCII in localized and UTF-16 console output.
	exempt := appContainerSID.FindAllString(strings.ReplaceAll(string(output), "\x00", ""), -1)
	for _, sid := range names {
		if appContainerSID.FindString(sid) != sid {
			continue
		}
		app, err := registry.OpenKey(key, sid, registry.QUERY_VALUE)
		if errors.Is(err, registry.ErrNotExist) || errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			continue
		}
		if err != nil {
			return nil, err
		}
		name, _, _ := app.GetStringValue("DisplayName")
		pkg, _, _ := app.GetStringValue("Moniker")
		app.Close()
		if name == "" || strings.HasPrefix(name, "@") || strings.HasPrefix(name, "ms-resource:") {
			name = pkg
		}
		if name == "" {
			name = sid
		}
		apps = append(apps, UWPApp{sid, name, pkg, slices.Contains(exempt, sid)})
	}
	return apps, nil
}

func uwpActions(apps []UWPApp, changes []UWPChange) ([]string, error) {
	known := make(map[string]bool, len(apps))
	for _, app := range apps {
		known[app.SID] = app.Exempt
	}
	var actions []string
	for _, change := range changes {
		exempt, exists := known[change.SID]
		if !exists {
			return nil, errors.New("unknown or duplicate UWP application")
		}
		delete(known, change.SID)
		if exempt == change.Exempt {
			continue
		}
		prefix := "-"
		if change.Exempt {
			prefix = "+"
		}
		actions = append(actions, prefix+change.SID)
	}
	return actions, nil
}

func applyUWP(ctx context.Context, actions []string, changes []UWPChange) error {
	for _, action := range actions {
		flag := "-d"
		if action[0] == '+' {
			flag = "-a"
		}
		if _, err := checkNetIsolation(ctx, flag, "-p="+action[1:]); err != nil {
			return fmt.Errorf("update UWP loopback exemption for %s: %w", action[1:], err)
		}
	}
	apps, err := uwpApps(ctx)
	if err != nil {
		return err
	}
	pending, err := uwpActions(apps, changes)
	if err != nil {
		return err
	}
	if len(pending) != 0 {
		return errors.New("Windows did not retain all requested UWP loopback changes")
	}
	return nil
}

func runUWPHelper(args []string) error {
	user, err := sessionUser()
	if err != nil {
		return err
	}
	if len(args) != 2 || args[0] != user || !windows.GetCurrentProcessToken().IsElevated() {
		return errors.New("UWP loopback changes require the same Windows user with elevation")
	}
	path := args[1]
	cache, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(cache, "Sing Man")
	name := filepath.Base(path)
	if !filepath.IsAbs(path) || !strings.EqualFold(filepath.Dir(filepath.Clean(path)), dir) || !strings.HasPrefix(name, "uwp-") || filepath.Ext(name) != ".json" {
		return errors.New("invalid UWP request file")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	file, err := root.Open(name)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return errors.New("invalid UWP request file")
	}
	data, err := io.ReadAll(io.LimitReader(file, (1<<20)+1))
	var changes []UWPChange
	if err != nil || len(data) > 1<<20 || json.Unmarshal(data, &changes) != nil || len(changes) == 0 {
		return errors.New("invalid UWP request file")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	apps, err := uwpApps(ctx)
	if err != nil {
		return err
	}
	actions, err := uwpActions(apps, changes)
	if err != nil {
		return err
	}
	return applyUWP(ctx, actions, changes)
}

func (b *Backend) UWPApps() ([]UWPApp, error) {
	ctx, cancel := context.WithTimeout(b.context, 10*time.Second)
	defer cancel()
	return uwpApps(ctx)
}

func (b *Backend) SetUWPExemptions(changes []UWPChange) error {
	if !b.uwpAction.TryLock() {
		return errors.New("another UWP operation is in progress")
	}
	defer b.uwpAction.Unlock()
	apps, err := b.UWPApps()
	if err != nil {
		return err
	}
	return saveUWPChanges(apps, changes, windows.GetCurrentProcessToken().IsElevated(), func(actions []string) error {
		ctx, cancel := context.WithTimeout(b.context, time.Minute)
		defer cancel()
		return applyUWP(ctx, actions, changes)
	}, func() error {
		return b.runUWPAsAdministrator(changes)
	})
}

func saveUWPChanges(apps []UWPApp, changes []UWPChange, elevated bool, apply func([]string) error, elevate func() error) error {
	actions, err := uwpActions(apps, changes)
	if err != nil || len(actions) == 0 {
		return err
	}
	if elevated {
		return apply(actions)
	}
	return elevate()
}

func (b *Backend) runUWPAsAdministrator(changes []UWPChange) error {
	user, err := sessionUser()
	if err != nil {
		return err
	}
	path, err := os.Executable()
	if err != nil {
		return err
	}
	data, err := json.Marshal(changes)
	if err != nil || len(data) > 1<<20 {
		return errors.New("UWP request is too large")
	}
	file, err := os.CreateTemp(b.dir, "uwp-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(data)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return runElevatedAndWait(path, "--uwp-exemptions "+user+" "+windows.EscapeArg(file.Name()))
}

func runElevatedAndWait(path, args string) error {
	process, err := launchElevatedProcess(path, args, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(process)
	if state, err := windows.WaitForSingleObject(process, 65000); err != nil || state != windows.WAIT_OBJECT_0 {
		if state == uint32(windows.WAIT_TIMEOUT) {
			pid, _ := windows.GetProcessId(process)
			log.Printf("UWP helper PID %d did not exit within 65 seconds", pid)
		}
		return errors.New("could not confirm the UWP loopback change")
	}
	var code uint32
	if err := windows.GetExitCodeProcess(process, &code); err != nil || code != 0 {
		return errors.New("could not apply all UWP loopback changes")
	}
	return nil
}
