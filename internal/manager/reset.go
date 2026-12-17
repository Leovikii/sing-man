package manager

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/Leovikii/sing-man/internal/configuration"
	"github.com/Leovikii/sing-man/internal/platform"
)

// Never recursively remove an arbitrary systemd or UCI working directory.
func resetWork(core platform.Core) error {
	if core.WorkDir != "/var/lib/sing-box" && core.WorkDir != "/usr/share/sing-box" {
		return errors.New("not a dedicated sing-box working directory")
	}
	if strings.HasPrefix(core.Config, core.WorkDir+"/") {
		return errors.New("working directory contains the active configuration")
	}
	if err := checkResetPath(core.WorkDir); err != nil {
		return err
	}
	return configuration.EmptyDirectory(core.WorkDir)
}

func checkResetPath(dir string) error {
	resolved, err := filepath.EvalSymlinks(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if resolved != dir {
		return errors.New("unsafe reset directory")
	}
	mounts, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return err
	}
	for _, line := range strings.Split(string(mounts), "\n") {
		fields := strings.Fields(line)
		if len(fields) > 4 && (fields[4] == dir || strings.HasPrefix(fields[4], dir+"/")) {
			return errors.New("reset directory contains a mount")
		}
	}
	return nil
}

// The caller holds the device lock and has checked pending transactions.
func resetDirectory(ctx context.Context, target string) error {
	if target != "work" {
		return errors.New("unknown directory")
	}
	core, err := platform.Read(ctx)
	if err != nil {
		return err
	}
	if core.Running || core.PID != 0 {
		return errors.New("stop sing-box before cleaning")
	}
	return resetWork(core)
}
