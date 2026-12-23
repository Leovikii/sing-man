package winservice

import (
	"bytes"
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

func TestMain(m *testing.M) {
	if len(os.Args) == 6 && os.Args[1] == "run" && filepath.Base(os.Args[0]) == "sing-box.exe" {
		if filepath.Base(os.Args[3]) == "delayed.json" {
			time.Sleep(time.Second)
		}
		fmt.Fprintln(os.Stderr, "FATAL[0001] ruleset https://example.invalid/private: EOF token=sensitive")
		fmt.Fprintln(os.Stderr, "INFO shutting down")
		os.Exit(1)
	}
	if len(os.Args) == 3 && os.Args[1] == "--interrupt-core" {
		if err := InterruptPrivateConsole(os.Args[2]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	os.Exit(m.Run())
}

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
	t.Run("graceful", func(t *testing.T) { checkPrivateConsoleStop(t, "TestPrivateConsoleChild", true) })
	t.Run("forced", func(t *testing.T) { checkPrivateConsoleStop(t, "TestUnresponsivePrivateConsoleChild", false) })
}

func checkPrivateConsoleStop(t *testing.T, child string, graceful bool) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ready := make(chan struct{}, 1)
	var interrupted bool
	p, err := startProcess(exe, t.TempDir(), []string{"-test.run=^" + child + "$"}, true, func(line []byte) {
		if bytes.Equal(line, []byte("private console ready")) {
			ready <- struct{}{}
		}
		if bytes.Equal(line, []byte("private console interrupted")) {
			interrupted = true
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
	if p.waitErr != nil || interrupted != graceful || graceful && p.exitCode != 0 {
		t.Fatalf("graceful = %t, interrupt handled = %t, exit status %d (%v)", graceful, interrupted, p.exitCode, p.waitErr)
	}
}

func TestPrivateConsoleChild(t *testing.T) {
	privateConsoleChild(t, true)
}

func TestUnresponsivePrivateConsoleChild(t *testing.T) {
	privateConsoleChild(t, false)
}

func privateConsoleChild(t *testing.T, graceful bool) {
	t.Helper()
	if os.Getenv("SING_MAN_TEST_NO_CONSOLE") != "1" {
		t.Skip("private console fixture")
	}
	interrupt := make(chan os.Signal, 1)
	signal.Notify(interrupt, os.Interrupt)
	defer signal.Stop(interrupt)
	fmt.Println("private console ready")
	if !graceful {
		// Stay alive even when the helper delivers the signal.
		time.Sleep(12 * time.Second)
		t.Fatal("job object did not stop the process")
	}
	select {
	case <-interrupt:
		fmt.Println("private console interrupted")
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
	p, err := startProcess(filepath.Join(system, "ping.exe"), system, []string{"-n", "10", "127.0.0.1"}, false, func([]byte) {})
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
