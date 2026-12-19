package openwrt

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

const Binary = "/usr/bin/sing-box"
const Init = "/etc/init.d/sing-box"
const Fallback = "/etc/init.d/sing-man-core"
const UCI = "/etc/config/sing-box"
const BootInit = "/etc/init.d/sing-man-core-boot"

type Core struct {
	Version  string
	Package  bool
	Fallback bool
	Running  bool
	PID      int
	Config   string
	WorkDir  string
	Boot     bool
}

func Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	budget := 35 * time.Second
	if len(args) > 0 {
		switch name {
		case "/usr/bin/apt-get":
			budget = 4 * time.Minute
		case "/usr/bin/dpkg":
			if args[0] == "--force-confold" || args[0] == "--remove" || args[0] == "--purge" {
				budget = 4 * time.Minute
			}
		case "/usr/bin/apk":
			switch args[0] {
			case "add", "del", "update", "fetch", "extract":
				budget = 4 * time.Minute
			}
		}
	}
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	output, err := cmd.Output()
	if err != nil && ctx.Err() != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(name), ctx.Err())
	}
	return output, err
}

func do(ctx context.Context, name string, args ...string) error {
	_, err := Run(ctx, name, args...)
	return err
}

func Installed(ctx context.Context, name string) bool {
	return do(ctx, "/usr/bin/apk", "info", "--exists", name) == nil
}

func Arch(ctx context.Context) (string, error) {
	output, err := Run(ctx, "/usr/bin/apk", "--print-arch")
	return strings.TrimSpace(string(output)), err
}

// Cache only successful status probes. Candidate validation always runs Version.
type versionProbe struct {
	file    os.FileInfo
	version string
}

var installed atomic.Pointer[versionProbe]

func InstalledVersion(ctx context.Context) (string, error) {
	return installedVersion(ctx, Binary)
}

func installedVersion(ctx context.Context, path string) (string, error) {
	file, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		installed.Store(nil)
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if last := installed.Load(); last != nil && os.SameFile(last.file, file) && last.file.Size() == file.Size() &&
		last.file.Sys().(*syscall.Stat_t).Ctim == file.Sys().(*syscall.Stat_t).Ctim {
		return last.version, nil
	}
	version, err := Version(ctx, path)
	if err == nil {
		installed.Store(&versionProbe{file, version})
	}
	return version, err
}

func Version(ctx context.Context, binary string) (string, error) {
	data, err := Run(ctx, binary, "version")
	if err != nil {
		return "", err
	}
	fields := strings.Fields(strings.SplitN(string(data), "\n", 2)[0])
	if len(fields) < 3 || fields[0] != "sing-box" || fields[1] != "version" {
		return "", errors.New("invalid sing-box version output")
	}
	return fields[2], nil
}

func get(ctx context.Context, key string) (string, error) {
	return readUCI(ctx, "sing-box.main."+key)
}

func readUCI(ctx context.Context, key string) (string, error) {
	const uci = "/sbin/uci"
	value, err := Run(ctx, uci, "get", key)
	if err == nil {
		return strings.TrimSpace(string(value)), nil
	}
	var command *exec.ExitError
	if errors.As(err, &command) && command.ExitCode() == 1 && strings.TrimSpace(string(command.Stderr)) == uci+": Entry not found" {
		return "", nil
	}
	return "", fmt.Errorf("cannot read OpenWrt sing-box setting %s: %w", key, err)
}

func ConfigPaths(ctx context.Context) (config, workdir string, err error) {
	config, err = get(ctx, "conffile")
	if err != nil {
		return "", "", err
	}
	if config == "" {
		config = "/etc/sing-box/config.json"
	}
	workdir, err = get(ctx, "workdir")
	if err != nil {
		return "", "", err
	}
	if workdir == "" {
		workdir = "/usr/share/sing-box"
	}
	for _, path := range []string{config, workdir} {
		if !filepath.IsAbs(path) || filepath.Clean(path) != path || path == "/" {
			return "", "", errors.New("invalid sing-box configuration path")
		}
	}
	return config, workdir, nil
}

func Enabled(ctx context.Context, script string) (bool, error) {
	err := do(ctx, script, "enabled")
	var failure *exec.ExitError
	if errors.As(err, &failure) && failure.ExitCode() == 1 {
		return false, nil
	}
	return err == nil, err
}

func allowsStart(ctx context.Context) (bool, error) {
	value, err := get(ctx, "enabled")
	if err != nil {
		return false, err
	}
	switch value {
	case "1", "on", "true", "yes", "enabled":
		return true, nil
	case "", "0", "off", "false", "no", "disabled":
		return false, nil
	default:
		return false, errors.New("invalid OpenWrt sing-box enabled setting")
	}
}

func fallbackService() bool {
	_, err := os.Lstat(Init)
	return errors.Is(err, os.ErrNotExist)
}

func Action(ctx context.Context, action string) error {
	if fallbackService() {
		return do(ctx, Fallback, action)
	}
	switch action {
	case "start", "restart", "enable":
		section, err := readUCI(ctx, "sing-box.main")
		if err != nil {
			return err
		}
		if section == "" {
			return do(ctx, Init, action)
		}
		allowed, err := allowsStart(ctx)
		if err != nil {
			return err
		}
		if !allowed {
			// A manual start must not restore boot links disabled through UCI.
			if action != "enable" {
				if err := do(ctx, Init, "disable"); err != nil {
					return err
				}
			}
			if err := do(ctx, "/sbin/uci", "set", "sing-box.main.enabled=1"); err != nil {
				return err
			}
			if err := do(ctx, "/sbin/uci", "commit", "sing-box"); err != nil {
				return err
			}
		}
	case "stop", "disable":
	default:
		return errors.New("invalid service action")
	}
	return do(ctx, Init, action)
}

func Status(ctx context.Context) (int, error) {
	pid, _, err := ServiceState(ctx, "sing-box")
	if err != nil || pid != 0 || !fallbackService() {
		return pid, err
	}
	pid, _, err = ServiceState(ctx, "sing-man-core")
	return pid, err
}

func ServiceState(ctx context.Context, name string) (pid int, registered bool, err error) {
	data, err := Run(ctx, "/bin/ubus", "call", "service", "list", fmt.Sprintf(`{"name":%q}`, name))
	if err != nil {
		return 0, false, err
	}
	var services map[string]struct {
		Instances map[string]struct {
			Running bool `json:"running"`
			Pid     int  `json:"pid"`
		} `json:"instances"`
	}
	if err := json.Unmarshal(data, &services); err != nil || services == nil {
		return 0, false, errors.New("invalid procd status")
	}
	service, registered := services[name]
	for _, instance := range service.Instances {
		if instance.Running {
			if instance.Pid < 1 {
				return 0, registered, fmt.Errorf("running %s has no process ID", name)
			}
			return instance.Pid, registered, nil
		}
	}
	return 0, registered, nil
}

func Read(ctx context.Context) (core Core, err error) {
	core.Config, core.WorkDir, err = ConfigPaths(ctx)
	if err != nil {
		return core, err
	}
	core.Package = Installed(ctx, "sing-box")
	core.Version, err = InstalledVersion(ctx)
	if err != nil || core.Version == "" {
		return core, err
	}
	core.PID, err = Status(ctx)
	core.Running = core.PID != 0
	if err != nil {
		return core, err
	}
	core.Fallback = fallbackService()
	if core.Fallback {
		core.Boot, err = Enabled(ctx, Fallback)
		return core, err
	}
	core.Boot, err = Enabled(ctx, Init)
	if err == nil && core.Boot {
		var section string
		section, err = readUCI(ctx, "sing-box.main")
		if err == nil && section != "" {
			core.Boot, err = allowsStart(ctx)
		}
	}
	return core, err
}

func Wait(ctx context.Context, running bool) error {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	previous := 0
	ticker := time.NewTicker(750 * time.Millisecond)
	defer ticker.Stop()
	for {
		pid, err := Status(ctx)
		if err != nil {
			return err
		}
		if running && pid != 0 && pid == previous || !running && pid == 0 {
			return nil
		}
		previous = pid
		select {
		case <-ticker.C:
		case <-ctx.Done():
			return errors.New("sing-box did not reach the requested state")
		}
	}
}

func Check(ctx context.Context, binary, config, workdir string) error {
	if _, err := Run(ctx, binary, "check", "-c", config, "-D", workdir); err != nil {
		return errors.New("sing-box configuration check failed")
	}
	return nil
}

func SetBoot(ctx context.Context, enabled, delayed bool) error {
	if enabled && delayed {
		if err := Action(ctx, "disable"); err != nil {
			return err
		}
		return do(ctx, BootInit, "enable")
	}
	if err := do(ctx, BootInit, "disable"); err != nil {
		return err
	}
	if enabled {
		return Action(ctx, "enable")
	}
	return Action(ctx, "disable")
}

func Logs(ctx context.Context) []string {
	data, err := Run(ctx, "/sbin/logread", "-e", "sing-", "-l", "120")
	if err != nil {
		return nil
	}
	lines := RecentLogLines(data)
	var logs []string
	for _, line := range lines {
		if strings.Contains(line, "sing-box") || strings.Contains(line, "sing-man-core") {
			logs = append(logs, line)
		}
	}
	return logs
}

func RecentLogLines(data []byte) []string {
	if len(data) > 48<<10 {
		start := len(data) - (48 << 10)
		if data[start-1] != '\n' {
			_, rest, found := strings.Cut(string(data[start:]), "\n")
			if !found {
				return nil
			}
			data = []byte(rest)
		} else {
			data = data[start:]
		}
	}
	if trimmed := strings.TrimSpace(string(data)); trimmed != "" {
		return strings.Split(trimmed, "\n")
	}
	return nil
}

func ProcPath(pid int, name string) string {
	return filepath.Join("/proc", strconv.Itoa(pid), name)
}

func Require() error {
	data, err := os.ReadFile("/etc/os-release")
	isOpenWrt := false
	for _, line := range strings.Split(string(data), "\n") {
		if value, ok := strings.CutPrefix(line, "ID="); ok {
			isOpenWrt = strings.Trim(strings.TrimSpace(value), "\"'") == "openwrt"
			break
		}
	}
	if err != nil || !isOpenWrt {
		return errors.New("this operation requires an OpenWrt host")
	}
	for _, path := range []string{"/usr/bin/apk", "/bin/ubus", "/sbin/uci"} {
		if _, err := os.Stat(path); err != nil {
			return fmt.Errorf("required OpenWrt command unavailable: %s", path)
		}
	}
	return nil
}
