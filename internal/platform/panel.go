package platform

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Leovikii/sing-man/internal/platform/openwrt"
)

const panelUnit = "sing-man"
const workerUnit = "sing-man-worker"

type PanelStatus struct {
	WebUI, Worker, Boot string
}

func ReadPanelStatus(ctx context.Context) (PanelStatus, error) {
	status := PanelStatus{Boot: "unknown"}
	var webErr, workerErr error
	status.WebUI, webErr = panelProcessState(ctx, panelUnit)
	status.Worker, workerErr = panelProcessState(ctx, workerUnit)
	if Debian() {
		boot, err := debianEnabled(ctx, panelUnit+".service")
		if err == nil {
			status.Boot = bootState(boot)
		}
		return status, errors.Join(webErr, workerErr, err)
	}
	web, webBootErr := openwrt.Enabled(ctx, "/etc/init.d/"+panelUnit)
	worker, workerBootErr := openwrt.Enabled(ctx, "/etc/init.d/"+workerUnit)
	if webBootErr == nil && workerBootErr == nil {
		status.Boot = bootState(web && worker)
		if web != worker {
			status.Boot = "partial"
		}
	}
	return status, errors.Join(webErr, workerErr, webBootErr, workerBootErr)
}

func bootState(enabled bool) string {
	if enabled {
		return "enabled"
	}
	return "disabled"
}

func panelProcessState(ctx context.Context, unit string) (string, error) {
	if Debian() {
		out, err := Run(ctx, "/usr/bin/systemctl", "show", "--property=ActiveState", "--value", unit+".service")
		state := strings.TrimSpace(string(out))
		if err != nil || state == "" {
			return "unknown", fmt.Errorf("cannot read %s state: %v", unit, err)
		}
		switch state {
		case "active":
			return "running", nil
		case "inactive":
			return "stopped", nil
		default:
			return state, nil
		}
	}
	pid, _, err := openwrt.ServiceState(ctx, unit)
	if err != nil {
		return "unknown", fmt.Errorf("cannot read %s state: %w", unit, err)
	}
	if pid != 0 {
		return "running", nil
	}
	return "stopped", nil
}

func PanelAction(ctx context.Context, action string) error {
	switch action {
	case "start", "stop", "restart", "enable", "disable":
	default:
		return fmt.Errorf("unsupported panel action %q", action)
	}
	if Debian() {
		if action == "stop" || action == "restart" || action == "disable" {
			_, err := Run(ctx, "/usr/bin/systemctl", action, panelUnit+".service", workerUnit+".service")
			return err
		}
		return Service(ctx, panelUnit, action)
	}
	if action == "restart" {
		if err := PanelAction(ctx, "stop"); err != nil {
			return err
		}
		return PanelAction(ctx, "start")
	}
	units := [2]string{workerUnit, panelUnit}
	if action == "stop" || action == "disable" {
		units = [2]string{panelUnit, workerUnit}
	}
	var result error
	for _, unit := range units {
		if action == "start" || action == "stop" {
			pid, registered, err := openwrt.ServiceState(ctx, unit)
			if err != nil && action == "start" {
				return err
			}
			if err == nil && ((action == "start" && pid != 0) || (action == "stop" && !registered)) {
				continue
			}
		}
		if err := Service(ctx, unit, action); err != nil {
			err = fmt.Errorf("%s %s: %w", action, unit, err)
			if action != "stop" && action != "disable" {
				return err
			}
			result = errors.Join(result, err)
		}
	}
	return result
}

func StopCoreBoot(ctx context.Context) error {
	return DisableCoreHelper(ctx, "sing-man-core-boot")
}

func DisableCoreHelper(ctx context.Context, unit string) error {
	running := true
	if !Debian() {
		_, registered, err := openwrt.ServiceState(ctx, unit)
		running = err != nil || registered
	}
	var stopErr error
	if running {
		stopErr = Service(ctx, unit, "stop")
	}
	return errors.Join(stopErr, Service(ctx, unit, "disable"))
}
