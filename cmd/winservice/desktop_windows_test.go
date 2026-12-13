package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestDesktopMaintenanceTimeout(t *testing.T) {
	if os.Getenv("SING_MAN_SLEEP_CHILD") == "1" {
		time.Sleep(10 * time.Second)
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestDesktopMaintenanceTimeout$")
	cmd.Env = append(os.Environ(), "SING_MAN_SLEEP_CHILD=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	if err := waitDesktopMaintenance(h, 50*time.Millisecond); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	if result, err := windows.WaitForSingleObject(h, 2000); err != nil || result != windows.WAIT_OBJECT_0 {
		t.Fatal("maintenance child still running")
	}
	if cmd.Wait() == nil {
		t.Fatal("expected termination")
	}
}

func TestDesktopIntegrityPolicy(t *testing.T) {
	for _, tc := range []struct {
		integrity uint32
		elevated  bool
		medium    bool
		high      bool
	}{
		{0x1000, false, false, false},
		{mediumRID, false, true, false},
		{0x2100, false, true, false},
		{mediumRID, true, false, false},
		{highRID, false, false, false},
		{highRID, true, false, true},
		{systemRID, true, false, false},
	} {
		if got := mediumDesktop(tc.integrity, tc.elevated); got != tc.medium {
			t.Errorf("integrity %#x elevated=%t: medium=%t, want %t", tc.integrity, tc.elevated, got, tc.medium)
		}
		if got := highDesktop(tc.integrity, tc.elevated); got != tc.high {
			t.Errorf("integrity %#x elevated=%t: high=%t, want %t", tc.integrity, tc.elevated, got, tc.high)
		}
	}
	token := windows.GetCurrentProcessToken()
	level, err := tokenIntegrity(token)
	if err != nil {
		t.Fatal(err)
	}
	if got := sameElevatedDesktop(token, level); got != highDesktop(level, token.IsElevated()) {
		t.Fatalf("same-user fallback=%t for integrity %#x", got, level)
	}
}
