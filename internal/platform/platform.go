package platform

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Leovikii/sing-man/internal/platform/openwrt"
)

const Binary = openwrt.Binary

type Core = openwrt.Core

var ID = func() string {
	data, _ := os.ReadFile("/etc/os-release")
	marker, err := os.Stat("/etc/openwrt_release")
	return family(string(data), err == nil && marker.Mode().IsRegular())
}()

func family(release string, openwrtRelease bool) string {
	if openwrtRelease {
		return "openwrt"
	}
	id := ""
	for line := range strings.SplitSeq(release, "\n") {
		key, value, _ := strings.Cut(line, "=")
		if key != "ID" && key != "ID_LIKE" {
			continue
		}
		for _, name := range strings.Fields(strings.Trim(strings.TrimSpace(value), "\"'")) {
			switch name {
			case "openwrt":
				return "openwrt"
			case "debian", "ubuntu":
				id = "debian"
			}
		}
	}
	return id
}

func Debian() bool { return ID == "debian" }

func Require() error {
	var tools []string
	switch ID {
	case "openwrt":
		tools = []string{"/usr/bin/apk", "/bin/ubus", "/sbin/uci", "/sbin/procd"}
	case "debian":
		tools = []string{"/usr/bin/dpkg", "/usr/bin/apt-get", "/usr/bin/systemctl"}
		if info, err := os.Stat("/run/systemd/system"); err != nil || !info.IsDir() {
			return errors.New("Debian requires a running systemd")
		}
	default:
		return errors.New("this operation requires an OpenWrt or Debian based system")
	}
	for _, path := range tools {
		if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() || info.Mode()&0111 == 0 {
			return fmt.Errorf("required %s command unavailable: %s", Label(), path)
		}
	}
	return nil
}
func Label() string {
	if Debian() {
		return "Debian"
	}
	return "OpenWrt"
}
func StateDir() string {
	if Debian() {
		return "/var/lib/sing-man"
	}
	return "/usr/lib/sing-man/state"
}
func Extension() string {
	if Debian() {
		return ".deb"
	}
	return ".apk"
}
func Asset(arch string) string { return "sing-man-" + ID + "-" + arch + Extension() }
func Arch(ctx context.Context) (string, error) {
	if !Debian() {
		return openwrt.Arch(ctx)
	}
	output, err := Run(ctx, "/usr/bin/dpkg", "--print-architecture")
	return strings.TrimSpace(string(output)), err
}
func Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return openwrt.Run(ctx, name, args...)
}
func Service(ctx context.Context, service, action string) error {
	if Debian() {
		_, err := Run(ctx, "/usr/bin/systemctl", action, service+".service")
		return err
	}
	_, err := Run(ctx, "/etc/init.d/"+service, action)
	return err
}
func CoreBootDelayed(ctx context.Context) (bool, error) {
	if Debian() {
		return debianEnabled(ctx, "sing-man-core-boot.service")
	}
	return openwrt.Enabled(ctx, openwrt.BootInit)
}

const FallbackService = "sing-man-core"

func debianCoreService(ctx context.Context) string {
	out, _ := Run(ctx, "/usr/bin/systemctl", "show", "--property=LoadState", "--value", "sing-box.service")
	if strings.TrimSpace(string(out)) == "not-found" {
		return FallbackService
	}
	return "sing-box"
}

func Action(ctx context.Context, action string) error {
	if Debian() {
		return Service(ctx, debianCoreService(ctx), action)
	}
	return openwrt.Action(ctx, action)
}
func SetBoot(ctx context.Context, enabled, delayed bool) error {
	if !Debian() {
		return openwrt.SetBoot(ctx, enabled, delayed)
	}
	if enabled && delayed {
		if err := Action(ctx, "disable"); err != nil {
			return err
		}
		return Service(ctx, "sing-man-core-boot", "enable")
	}
	if err := Service(ctx, "sing-man-core-boot", "disable"); err != nil {
		return err
	}
	if enabled {
		return Action(ctx, "enable")
	}
	return Action(ctx, "disable")
}
func debianEnabled(ctx context.Context, unit string) (bool, error) {
	out, err := Run(ctx, "/usr/bin/systemctl", "is-enabled", unit)
	switch strings.TrimSpace(string(out)) {
	case "enabled", "enabled-runtime":
		return true, nil
	case "disabled", "static", "indirect", "masked", "masked-runtime", "not-found":
		return false, nil
	}
	return false, fmt.Errorf("cannot read %s startup state (%s): %v", unit, strings.TrimSpace(string(out)), err)
}
func Installed(ctx context.Context, name string) bool {
	if !Debian() {
		return openwrt.Installed(ctx, name)
	}
	out, err := Run(ctx, "/usr/bin/dpkg-query", "-W", "-f=$"+"{Status}", name)
	return err == nil && string(out) == "install ok installed"
}
func ConfigPaths(ctx context.Context) (string, string, error) {
	if !Debian() {
		return openwrt.ConfigPaths(ctx)
	}
	return debianConfigPaths(ctx, debianCoreService(ctx))
}

func debianConfigPaths(ctx context.Context, service string) (string, string, error) {
	const defaultConfig = "/etc/sing-box/config.json"
	const defaultWorkDir = "/var/lib/sing-box"
	if service == FallbackService {
		return defaultConfig, defaultWorkDir, nil
	}
	out, err := Run(ctx, "/usr/bin/systemctl", "show", "--property=ExecStart", "--value", "sing-box.service")
	if err != nil {
		return "", "", err
	}
	return debianPaths(string(out), defaultConfig, defaultWorkDir)
}

func debianPaths(start, defaultConfig, workdir string) (string, string, error) {
	// The SagerNet service normally uses -C /etc/sing-box. Only single-file
	// configurations can be safely replaced by the panel.
	fields := strings.Fields(start)
	config := ""
	for i := 0; i+1 < len(fields); i++ {
		switch fields[i] {
		case "-C", "--config-directory":
			if config != "" || fields[i+1] != filepath.Dir(defaultConfig) {
				return "", "", errors.New("unsupported sing-box configuration directory")
			}
			config = defaultConfig
			entries, err := os.ReadDir(filepath.Dir(config))
			if err != nil {
				return "", "", err
			}
			for _, entry := range entries {
				if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".json") && entry.Name() != filepath.Base(config) {
					return "", "", errors.New("sing-box configuration directory contains multiple files")
				}
			}
		case "-c", "--config":
			if config != "" {
				return "", "", errors.New("multiple sing-box configuration inputs")
			}
			config = fields[i+1]
		case "-D", "--directory":
			workdir = fields[i+1]
		}
	}
	valid := func(path string) bool { return filepath.IsAbs(path) && filepath.Clean(path) == path && path != "/" }
	if !strings.Contains(start, "argv[]=/usr/bin/sing-box ") || !valid(config) || !valid(workdir) {
		return "", "", errors.New("unsupported sing-box systemd command")
	}
	return config, workdir, nil
}
func Status(ctx context.Context) (int, error) {
	if !Debian() {
		return openwrt.Status(ctx)
	}
	return debianStatus(ctx, debianCoreService(ctx))
}

func debianStatus(ctx context.Context, service string) (int, error) {
	out, err := Run(ctx, "/usr/bin/systemctl", "show", "--property=MainPID", "--value", service+".service")
	if err != nil {
		return 0, err
	}
	return parseCorePID(strings.TrimSpace(string(out)))
}

func parseCorePID(value string) (int, error) {
	pid, err := strconv.Atoi(value)
	if err != nil || pid < 0 {
		return 0, errors.New("invalid systemd core status")
	}
	return pid, nil
}

func debianCoreState(ctx context.Context) (service, config, workdir string, pid int, err error) {
	const defaultConfig = "/etc/sing-box/config.json"
	const defaultWorkDir = "/var/lib/sing-box"
	service = "sing-box"
	out, err := Run(ctx, "/usr/bin/systemctl", "show", "--property=LoadState,MainPID,ExecStart", service+".service")
	fields := make(map[string]string, 3)
	for _, line := range strings.Split(string(out), "\n") {
		if field, value, ok := strings.Cut(line, "="); ok {
			fields[field] = value
		}
	}
	if fields["LoadState"] == "not-found" {
		service, config, workdir = FallbackService, defaultConfig, defaultWorkDir
		pid, err = debianStatus(ctx, service)
		return
	}
	if err != nil {
		return
	}
	config, workdir, err = debianPaths(fields["ExecStart"], defaultConfig, defaultWorkDir)
	if err != nil {
		return
	}
	pid, err = parseCorePID(fields["MainPID"])
	return
}

func DashboardTarget(ctx context.Context) (int, string, error) {
	if Debian() {
		_, config, _, pid, err := debianCoreState(ctx)
		return pid, config, err
	}
	pid, err := Status(ctx)
	if err != nil || pid == 0 {
		return pid, "", err
	}
	config, _, err := ConfigPaths(ctx)
	return pid, config, err
}
func Read(ctx context.Context) (core Core, err error) {
	if !Debian() {
		return openwrt.Read(ctx)
	}
	core.Package = Installed(ctx, "sing-box")
	service, config, workdir, pid, err := debianCoreState(ctx)
	core.Fallback = service == FallbackService
	core.Config, core.WorkDir = config, workdir
	if err != nil {
		return core, err
	}
	core.Version, err = openwrt.InstalledVersion(ctx)
	if err != nil || core.Version == "" {
		return core, err
	}
	core.PID = pid
	core.Running = core.PID != 0
	core.Boot, err = debianEnabled(ctx, service+".service")
	return core, err
}
func Wait(ctx context.Context, running bool) error {
	if !Debian() {
		return openwrt.Wait(ctx, running)
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	ticker := time.NewTicker(750 * time.Millisecond)
	defer ticker.Stop()
	previous := 0
	for {
		pid, err := Status(ctx)
		if err != nil {
			return err
		}
		if running && pid > 0 && pid == previous || !running && pid == 0 {
			return nil
		}
		previous = pid
		select {
		case <-ctx.Done():
			return errors.New("sing-box did not reach the requested state")
		case <-ticker.C:
		}
	}
}
func Check(ctx context.Context, binary, config, workdir string) error {
	return openwrt.Check(ctx, binary, config, workdir)
}
func Version(ctx context.Context, binary string) (string, error) { return openwrt.Version(ctx, binary) }
func ProcPath(pid int, name string) string                       { return openwrt.ProcPath(pid, name) }
func Logs(ctx context.Context) []string {
	if !Debian() {
		return openwrt.Logs(ctx)
	}
	data, err := Run(ctx, "/usr/bin/journalctl", "-u", "sing-box.service", "-u", FallbackService+".service", "-n", "120", "--no-pager")
	if err != nil {
		return nil
	}
	return openwrt.RecentLogLines(data)
}
