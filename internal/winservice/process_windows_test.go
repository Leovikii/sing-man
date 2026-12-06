package winservice

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestManagedProcessStopsThroughPrivateConsole(t *testing.T) {
	if os.Getenv("SING_MAN_TEST_NO_CONSOLE") != "1" {
		command := exec.Command(os.Args[0], "-test.run=^TestManagedProcessStopsThroughPrivateConsole$")
		command.Env = append(os.Environ(), "SING_MAN_TEST_NO_CONSOLE=1")
		command.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("detached process test: %v\n%s", err, output)
		}
		return
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ready := make(chan struct{}, 1)
	p, err := startProcess(exe, t.TempDir(), []string{"-test.run=^TestPrivateConsoleChild$"}, true, func(line string) {
		if line == "private console ready" {
			ready <- struct{}{}
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer p.stopAndWait()
	select {
	case <-ready:
	case <-time.After(5 * time.Second):
		t.Fatal("private console child did not start")
	}
	if err := p.stopAndWait(); err != nil {
		t.Fatal(err)
	}
	if p.waitErr != nil || p.exitCode != 0 {
		t.Fatalf("expected a graceful kernel exit, got %d (%v)", p.exitCode, p.waitErr)
	}
}

func TestPrivateConsoleChild(t *testing.T) {
	if os.Getenv("SING_MAN_TEST_NO_CONSOLE") != "1" {
		t.Skip("private console fixture")
	}
	interrupt := make(chan os.Signal, 1)
	signal.Notify(interrupt, os.Interrupt)
	defer signal.Stop(interrupt)
	fmt.Println("private console ready")
	select {
	case <-interrupt:
	case <-time.After(12 * time.Second):
		t.Fatal("did not receive the shutdown interrupt")
	}
}

func TestProcessCapturesOutputInsideJob(t *testing.T) {
	system, err := windows.GetSystemDirectory()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var output strings.Builder
	err = runProcess(ctx, filepath.Join(system, "whoami.exe"), system, []string{"/user"}, func(line string) {
		output.WriteString(line)
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "S-1-") {
		t.Fatalf("missing user SID in output: %s", output.String())
	}
}

func TestPeerWaitReceivesProcessExit(t *testing.T) {
	system, err := windows.GetSystemDirectory()
	if err != nil {
		t.Fatal(err)
	}
	p, err := startProcess(filepath.Join(system, "ping.exe"), system, []string{"-n", "10", "127.0.0.1"}, false, func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	defer p.stopAndWait()
	handle, err := windows.OpenProcess(windows.SYNCHRONIZE, false, p.pid)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(handle)
	exited := make(chan struct{})
	stop, err := watchPeer(handle, func() { close(exited) })
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if err := p.stopAndWait(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-exited:
	case <-time.After(2 * time.Second):
		t.Fatal("process exit did not wake the peer waiter")
	}
}
