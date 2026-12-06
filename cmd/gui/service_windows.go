package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Leovikii/sing-man/internal/winservice"
)

func (b *Backend) watchService(client *winservice.Client) {
	var sequence uint64
	for event := range client.Events() {
		switch event {
		case "logs":
			ctx, cancel := context.WithTimeout(b.context, 8*time.Second)
			result, err := client.Call(ctx, winservice.Request{Operation: winservice.Logs, LogAfter: sequence})
			cancel()
			if err == nil && len(result.Logs) != 0 {
				sequence = result.Logs[len(result.Logs)-1].Sequence
				b.publishServiceLogs(client, result.Logs)
			}
		case "coreExited":
			b.serviceExited(client, false)
		case "resume":
			b.wakeDashboard()
			b.notify()
		}
	}
	b.serviceExited(client, true)
}

func (b *Backend) serviceExited(client *winservice.Client, disconnected bool) {
	b.action.Lock()
	defer b.action.Unlock()
	b.mu.Lock()
	current := b.service == client
	process := b.core
	if current && disconnected {
		b.service = nil
	}
	b.mu.Unlock()
	if !current || process == nil {
		return
	}
	if !disconnected {
		ctx, cancel := context.WithTimeout(b.context, 3*time.Second)
		result, err := client.Call(ctx, winservice.Request{Operation: winservice.Status})
		cancel()
		if err == nil && result.Status.PID != 0 {
			return
		}
	}
	b.setCore(nil)
	restore := b.restoreProxy()
	b.mu.Lock()
	b.status = "error"
	if restore != nil {
		b.status = "recoveryFailed"
	}
	b.mu.Unlock()
	b.notify()
}

func (b *Backend) publishServiceLogs(client *winservice.Client, lines []winservice.Log) {
	b.mu.Lock()
	if client != b.service {
		b.mu.Unlock()
		return
	}
	process := b.core
	for _, item := range lines {
		line := publicLog(item.Text)
		level := "INFO"
		switch {
		case strings.Contains(line, "ERROR"), strings.Contains(line, "FATAL"):
			level = "ERROR"
		case strings.Contains(line, "WARN"):
			level = "WARN"
		}
		if len(b.logs) >= 300 {
			b.logs = b.logs[1:]
		}
		if process != nil {
			if len(process.logs) >= 150 {
				process.logs = process.logs[1:]
			}
			process.logs = append(process.logs, fmt.Sprintf("sing-box[%d]: %s", process.pid, line))
		}
		b.logSequence++
		b.logs = append(b.logs, map[string]any{"sequence": b.logSequence, "time": time.Now().Format(time.RFC3339), "level": level, "message": map[string]string{"text": line}})
	}
	b.mu.Unlock()
	b.notify()
}
