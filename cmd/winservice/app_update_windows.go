package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/Leovikii/sing-man/internal/apprelease"
	"github.com/Leovikii/sing-man/internal/winservice"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func updateCommandLine(installer, dir string) string {
	// NSIS reads /D as the final, unquoted part of the command line.
	return windows.EscapeArg(installer) + " /S /UPDATE /D=" + dir
}

func installApplicationUpdate(source string) error {
	helper, err := winservice.InstalledHelper()
	if err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil || !strings.EqualFold(self, helper) {
		return errors.New("application update requires the installed Sing Man helper")
	}
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, `Software\Microsoft\Windows\CurrentVersion\Uninstall\Sing Man`, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return err
	}
	defer key.Close()
	dir, _, err := key.GetStringValue("InstallLocation")
	if err != nil || !strings.EqualFold(filepath.Clean(dir), filepath.Dir(helper)) {
		return errors.New("could not verify the Sing Man installation directory")
	}
	version := func() (string, error) {
		current, _, err := key.GetStringValue("DisplayVersion")
		if err != nil || !apprelease.ValidVersion(current) {
			return "", errors.New("could not verify the installed Sing Man version")
		}
		return current, nil
	}
	return winservice.WithStagedApplicationUpdate(source, version, apprelease.PublicKey, func(installer string) error {
		command := exec.Command(installer)
		command.Dir = filepath.Dir(installer)
		command.SysProcAttr = &syscall.SysProcAttr{
			HideWindow: true,
			CmdLine:    updateCommandLine(installer, dir),
		}
		return command.Run()
	})
}
