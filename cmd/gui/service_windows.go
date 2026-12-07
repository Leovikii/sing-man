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
		case "resume":
			b.resumeAutomaticConnection()
		}
	}
	b.serviceExited(client, nil, true)
}

func (b *Backend) serviceExited(client *winservice.Client, expected *coreProcess, disconnected bool) {
	b.action.Lock()
	defer b.action.Unlock()
	b.mu.Lock()
	current := b.service == client
	process := b.core
	if current && disconnected {
		b.service = nil
	}
	b.mu.Unlock()
	if !current || process == nil || !disconnected && expected != process {
		return
	}
	b.setCore(nil)
	restore := b.restoreProxy()
	b.mu.Lock()
	b.status = "error"
	if restore != nil {
		b.status = "recoveryFailed"
	}
	recoverOnWake := b.wakingCore == process && time.Since(b.lastResume) <= resumeRecoveryWindow && b.automaticAllowed()
	if recoverOnWake {
		b.wakingCore = nil
		if b.cancelAutomatic != nil {
			b.cancelAutomatic()
			b.cancelAutomatic = nil
			b.autoGeneration++
		}
	}
	b.mu.Unlock()
	b.recordAppLog("ERROR", "Sing Man lost its running kernel.")
	if restore != nil {
		b.recordAppLog("ERROR", "Sing Man could not restore the system proxy.")
	}
	b.notify()
	if recoverOnWake {
		b.startAutomaticConnection(false)
	}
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
	b.notifyFrontend()
}
