package main

import (
	"time"

	"github.com/Leovikii/sing-man/internal/winservice"
)

func (b *Backend) watchService(client *winservice.Client) {
	for event := range client.Events() {
		switch event.Event {
		case "dashboard":
			b.updateDashboardDownload(client, event.Status)
		case "coreExited":
			b.mu.Lock()
			process := b.core
			b.mu.Unlock()
			b.checkServiceCore(b.context, client, process)
		case "suspend":
			b.suspendAutomaticConnection()
		case "resume":
			b.resumeAutomaticConnection()
		}
	}
	b.serviceExited(client, nil, true)
}

func (b *Backend) serviceExited(client *winservice.Client, expected *coreProcess, disconnected bool) {
	b.action.Lock()
	defer b.action.Unlock()
	b.serviceExitedLocked(client, expected, disconnected)
}

func (b *Backend) serviceExitedLocked(client *winservice.Client, expected *coreProcess, disconnected bool) {
	b.mu.Lock()
	current := b.service == client
	process := b.core
	if current && disconnected {
		b.service = nil
	}
	if !current || process == nil || !disconnected && expected != process {
		b.mu.Unlock()
		return
	}
	pausedAt := process.pause.PausedAt()
	b.mu.Unlock()
	b.setCore(nil)
	restore := b.restoreProxy()
	b.mu.Lock()
	if pausedAt == 0 {
		b.status = "coreExited"
	}
	if restore != nil {
		b.status = "recoveryFailed"
	}
	if b.automaticAllowed() {
		if pausedAt != 0 && (pausedAt > b.lastManual || -pausedAt > b.lastManual) {
			b.pausedAt = pausedAt
		} else if pausedAt == 0 && b.wakingCore == process && winservice.UptimeMillis()-b.lastResume <= resumeRecoveryWindow.Milliseconds() {
			b.pausedAt = b.lastResume
		}
	}
	b.wakingCore = nil
	b.cancelAutomaticLocked()
	b.mu.Unlock()
	if pausedAt != 0 {
		b.recordAppLog("INFO", "Sing Man paused sing-box during sleep or network loss.")
	} else {
		b.recordAppLog("ERROR", "Sing Man lost its running kernel.")
	}
	if restore != nil {
		b.recordAppLog("ERROR", "Sing Man could not restore the system proxy.")
	}
	b.notifyFrontend()
	b.startAutomaticConnection(false)
}

func (b *Backend) updateDashboardDownload(client *winservice.Client, status winservice.Snapshot) {
	b.action.Lock()
	defer b.action.Unlock()
	b.mu.Lock()
	process := b.core
	changed := client == b.service && process != nil && int(status.PID) == process.pid &&
		status.Created == process.created && status.DashboardRevision > process.dashboardRevision
	if changed {
		process.dashboardDownload, process.dashboardRevision = status.Dashboard, status.DashboardRevision
	}
	b.mu.Unlock()
	if changed {
		b.wakeDashboard()
	}
}

// The enclosing command returns a snapshot or notifies after all state changes.
func (b *Backend) recordAppLog(level, message string) {
	b.mu.Lock()
	if len(b.logs) == 300 {
		copy(b.logs, b.logs[1:])
		b.logs[len(b.logs)-1] = nil
		b.logs = b.logs[:len(b.logs)-1]
	}
	b.logSequence++
	b.logs = append(b.logs, map[string]any{
		"sequence": b.logSequence, "time": time.Now().Format(time.RFC3339),
		"level": level, "message": map[string]string{"text": message},
	})
	b.mu.Unlock()
}
