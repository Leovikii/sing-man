package winservice

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Leovikii/sing-man/internal/corefetch"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
)

func TestCommittedBackupLocked(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "core.previous")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "locked")
	name, _ := windows.UTF16PtrFromString(path)
	handle, err := windows.CreateFile(name, windows.GENERIC_WRITE, 0, nil, windows.CREATE_ALWAYS, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if handle != 0 {
			windows.CloseHandle(handle)
		}
	}()
	if err := recoverCore(root); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { time.Sleep(125 * time.Millisecond); done <- windows.CloseHandle(handle) }()
	cleanCommittedBackup(dir)
	err = <-done
	handle = 0
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("backup cleanup: %v", err)
	}
}

func TestCleanStages(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"core-update-12", "core-remove-8", "app-update-31", "core-update-manual", "other"} {
		if err := os.Mkdir(filepath.Join(root, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	cleanStages(root, entries, "core-update-", "core-remove-")
	if _, err := os.Stat(filepath.Join(root, "app-update-31")); err != nil {
		t.Fatal(err)
	}
	cleanStages(root, entries, "app-update-")
	entries, err = os.ReadDir(root)
	if err != nil || len(entries) != 2 || entries[0].Name() != "core-update-manual" || entries[1].Name() != "other" {
		t.Fatalf("remaining: %v %v", entries, err)
	}
}

func TestInstalledServiceAcceptsOfficialKernel(t *testing.T) {
	if os.Getenv("SING_MAN_TEST_INSTALLED_SERVICE") != "1" {
		t.Skip("requires a disposable installed Sing Man Windows service")
	}
	if windows.GetCurrentProcessToken().IsElevated() {
		t.Fatal("run this test as the ordinary desktop user")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	source, err := corefetch.New(corefetch.Options{Platform: "windows", Arch: "amd64", Accelerate: false})
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	asset, err := source.Resolve(ctx)
	if err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), asset.Name)
	if err := source.Download(ctx, asset, archive, nil); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	client, err := Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	result, err := client.Call(ctx, Request{Operation: Status})
	if err != nil {
		t.Fatal(err)
	}
	if result.Status.PID != 0 {
		t.Fatal("the disposable service must have no running kernel")
	}
	if result.Status.Version != asset.Version {
		result, err = client.Upload(ctx, Request{Operation: InstallCore, Version: asset.Version}, file, asset.Size)
		if err != nil || result.Status.Version != asset.Version {
			t.Fatalf("install official kernel: %+v, %v", result, err)
		}
	}
	if version, err := InstalledVersion(); err != nil || version != asset.Version {
		t.Fatalf("version visible to the standard user: %q, %v", version, err)
	}
	select {
	case <-client.Done():
	case <-time.After(20 * time.Second):
		t.Fatal("SCM service did not close the idle controller connection")
	}
	waitForInstalledServiceStop(t)
}

func TestInstalledServiceIdleAfterCoreStop(t *testing.T) {
	if os.Getenv("SING_MAN_TEST_INSTALLED_SERVICE") != "1" {
		t.Skip("requires a disposable installed Windows service and official kernel")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	client, err := Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	config := []byte(`{"inbounds":[{"type":"mixed","listen":"127.0.0.1","listen_port":0}],"outbounds":[{"type":"direct"}]}`)
	result, err := client.Call(ctx, Request{Operation: Start, Mode: "mixed", Config: config})
	if err != nil || result.Status.PID == 0 {
		t.Fatalf("start: %+v, %v", result, err)
	}
	result, err = client.Call(ctx, Request{Operation: Stop})
	if err != nil || result.Status.PID != 0 {
		t.Fatalf("stop: %+v, %v", result, err)
	}
	start := time.Now()
	select {
	case <-client.Done():
		elapsed := time.Since(start)
		t.Logf("controller closed after %s", elapsed)
		if elapsed < idleDelay-time.Second || elapsed > idleDelay+4*time.Second {
			t.Fatalf("unexpected idle duration: %v", elapsed)
		}
	case <-ctx.Done():
		t.Fatal("controller remained open after stop")
	}
	waitForInstalledServiceStop(t)
}

func TestInstalledServiceTUNAndDisconnect(t *testing.T) {
	if os.Getenv("SING_MAN_TEST_INSTALLED_SERVICE") != "1" {
		t.Skip("requires a disposable installed Windows service and official kernel")
	}
	if windows.GetCurrentProcessToken().IsElevated() {
		t.Fatal("run this test as the ordinary desktop user")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	client, err := Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	address := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("SingManQA-%d", os.Getpid())
	tun := fmt.Sprintf(`{"type":"tun","interface_name":%q,"address":["172.29.232.1/30"],"auto_route":false}`, name)
	mixed := fmt.Sprintf(`{"type":"mixed","listen":"127.0.0.1","listen_port":%d}`, port)
	config := func(inbounds string) []byte {
		return fmt.Appendf(nil, `{"inbounds":[%s],"outbounds":[{"type":"direct","tag":"accelerate"}]}`, inbounds)
	}
	result, err := client.Call(ctx, Request{Operation: Start, Mode: "tun", Config: config(tun)})
	if err != nil || result.Status.PID == 0 || result.Status.Mode != "tun" {
		t.Fatalf("start TUN: %+v, %v", result, err)
	}
	checkInterface := func() {
		t.Helper()
		for deadline := time.Now().Add(4 * time.Second); ; {
			if _, err := net.InterfaceByName(name); err == nil {
				return
			} else if time.Now().After(deadline) {
				t.Fatalf("TUN interface %s did not appear: %v", name, err)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	checkInterface()
	result, err = client.Call(ctx, Request{Operation: Restart, Mode: "mixed", Config: config(tun + "," + mixed)})
	if err != nil || result.Status.PID == 0 || result.Status.Mode != "mixed" {
		t.Fatalf("restart in combined mode: %+v, %v", result, err)
	}
	checkInterface()
	pid := int(result.Status.PID)
	if !OwnsListener(pid, address) {
		t.Fatalf("combined mode did not create the loopback proxy %s", address)
	}
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
	waitForInstalledServiceStop(t)
	if OwnsListener(pid, address) {
		t.Fatal("the proxy listener survived the controller disconnect")
	}
	if _, err := net.InterfaceByName(name); err == nil {
		t.Fatal("the TUN interface survived the controller disconnect")
	}
}

func waitForInstalledServiceStop(t *testing.T) {
	t.Helper()
	service, err := openService(windows.SERVICE_QUERY_STATUS)
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	for deadline := time.Now().Add(5 * time.Second); ; {
		status, err := service.Query()
		if err != nil {
			t.Fatal(err)
		}
		if status.State == svc.Stopped {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("SCM service remained in state %v", status.State)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestOfficialWindowsCoreLifecycle(t *testing.T) {
	if os.Getenv("SING_MAN_TEST_OFFICIAL_KERNEL") != "1" {
		t.Skip("requires access to GitHub's official sing-box releases")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	client, err := corefetch.New(corefetch.Options{Platform: "windows", Arch: "amd64", Accelerate: false})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	asset, err := client.Resolve(ctx)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	download := filepath.Join(root, asset.Name)
	if err := client.Download(ctx, asset, download, nil); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(root, "verified.zip")
	err = receiveCoreArchive(archive, asset, func(size int64, out io.Writer) error {
		file, err := os.Open(download)
		if err != nil {
			return err
		}
		defer file.Close()
		_, err = io.CopyN(out, file, size)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	e := engine{root: root, run: root, work: root, notify: func(string) {}}
	if err := extractCore(archive, filepath.Dir(e.executable())); err != nil {
		t.Fatal(err)
	}
	if err := checkVersion(ctx, e.executable(), asset.Version); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	port := listener.Addr().(*net.TCPAddr).Port
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	raw := fmt.Appendf(nil, `{"inbounds":[{"type":"mixed","listen":"127.0.0.1","listen_port":%d}],"outbounds":[{"type":"direct","tag":"accelerate"}]}`, port)
	checked, err := e.check(ctx, e.executable(), raw)
	if err != nil {
		t.Fatal(err)
	}
	defer e.stop()
	if err := e.start(ctx, checked, "proxy"); err != nil {
		t.Fatal(err)
	}
	snapshot := e.snapshot()
	for deadline := time.Now().Add(3 * time.Second); snapshot.PID != 0 && !OwnsListener(int(snapshot.PID), address) && time.Now().Before(deadline); {
		time.Sleep(25 * time.Millisecond)
		snapshot = e.snapshot()
	}
	if snapshot.PID == 0 || !OwnsListener(int(snapshot.PID), address) {
		t.Fatalf("kernel did not own loopback listener %s: %+v", address, snapshot)
	}
	if err := e.stop(); err != nil {
		t.Fatal(err)
	}
	if stopped := e.snapshot(); stopped.PID != 0 || OwnsListener(int(snapshot.PID), address) {
		t.Fatalf("kernel PID %d or its loopback listener survived stop", snapshot.PID)
	}
	t.Logf("verified official sing-box %s for Windows amd64", asset.Version)
}

func TestCoreArchiveRequiresOfficialSizeAndDigest(t *testing.T) {
	asset := corefetch.Asset{Size: 8, SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("official")))}
	for _, tc := range []struct {
		body  string
		valid bool
	}{{"official", true}, {"modified", false}, {"off", false}} {
		receive := func(_ int64, out io.Writer) error {
			_, err := io.Copy(out, strings.NewReader(tc.body))
			return err
		}
		err := receiveCoreArchive(filepath.Join(t.TempDir(), "archive.zip"), asset, receive)
		if (err == nil) != tc.valid {
			t.Errorf("archive %q: %v", tc.body, err)
		}
	}
}

func TestRecoverInterruptedKernelReplacement(t *testing.T) {
	for _, state := range []struct {
		name      string
		journal   bool
		candidate bool
		want      string
	}{
		{"crashed after backup", true, false, "previous"},
		{"crashed before commit", true, true, "previous"},
		{"committed with stale backup", false, true, "candidate"},
		{"uninstalled with stale backup", false, false, ""},
	} {
		t.Run(state.name, func(t *testing.T) {
			root := t.TempDir()
			create := func(dir, version string) {
				t.Helper()
				path := filepath.Join(root, dir)
				if err := os.Mkdir(path, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(path, "version"), []byte(version), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			create("core.previous", "previous")
			if state.candidate {
				create("core", "candidate")
			}
			if state.journal {
				if err := createCoreJournal(root, true); err != nil {
					t.Fatal(err)
				}
			}
			if state.journal && state.candidate {
				name, err := windows.UTF16PtrFromString(filepath.Join(root, "core", "version"))
				if err != nil {
					t.Fatal(err)
				}
				handle, err := windows.CreateFile(name, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, 0, 0)
				if err != nil {
					t.Fatal(err)
				}
				time.AfterFunc(125*time.Millisecond, func() { windows.CloseHandle(handle) })
			}
			if err := recoverCore(root); err != nil {
				t.Fatal(err)
			}
			version, err := os.ReadFile(filepath.Join(root, "core", "version"))
			if state.want == "" && !errors.Is(err, os.ErrNotExist) ||
				state.want != "" && (err != nil || string(version) != state.want) {
				t.Fatalf("restored version %q, error %v", version, err)
			}
			for _, name := range []string{"core.previous", "core.pending"} {
				if _, err := os.Stat(filepath.Join(root, name)); !os.IsNotExist(err) {
					t.Fatalf("%s not cleared: %v", name, err)
				}
			}
		})
	}
}
