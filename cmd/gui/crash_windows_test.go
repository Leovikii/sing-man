package main

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Leovikii/sing-man/internal/winservice"
	"golang.org/x/sys/windows/registry"
)

func TestInstalledStartupFailureAndRollback(t *testing.T) {
	if os.Getenv("SING_MAN_TEST_INSTALLED_SERVICE") != "1" {
		t.Skip("requires a disposable Windows installation with the official kernel")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(time.Second)
		panic(http.ErrAbortHandler)
	}))
	defer server.Close()
	b, err := newBackend(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b.state.AutoConnect = "off"
	b.proxyKey = "Software\\SingManProxyQA-" + newID()
	defer registry.DeleteKey(registry.CURRENT_USER, b.proxyKey)
	defer b.shutdown()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	base := fmt.Sprintf(`{"inbounds":[{"type":"mixed","listen":"127.0.0.1","listen_port":%d,"set_system_proxy":true}]`, port)
	broken := base + `,"route":{"rule_set":[{"type":"remote","tag":"fixture","format":"source","url":"` + server.URL + `/private"}],"rules":[{"rule_set":"fixture","action":"reject"}]}}`
	run := func(input Command, failure bool) map[string]any {
		t.Helper()
		result, err := b.Execute(input)
		if err != nil || (result["notice"] != nil) != failure {
			t.Fatalf("%s: %v, %v", input.Kind, err, result["notice"])
		}
		if failure {
			detail := fmt.Sprint(result["notice"])
			if !strings.Contains(detail, "EOF") || strings.Contains(detail, "/private") || strings.Contains(fmt.Sprint(result["logs"]), "/private") {
				t.Fatalf("missing or unsafe startup error: %s", detail)
			}
		}
		return result
	}
	save := Command{Kind: "saveProfile", Source: "local", Name: "Local", Content: broken}
	save.ID = run(save, false)["activeProfileId"].(string)
	if failed := run(Command{Kind: "start"}, true); !strings.Contains(fmt.Sprint(failed["logs"]), "EOF") {
		t.Fatal("startup diagnostic missing from the application log")
	}
	save.Content = base + "}"
	run(save, false)
	run(Command{Kind: "start"}, false)
	save.Content = broken
	run(save, true)
	b.mu.Lock()
	current := b.core
	b.mu.Unlock()
	if current == nil || !b.serviceOwnsListener(t.Context(), current, current.candidate.proxy) {
		t.Fatal("failed restart did not restore the previous proxy listener")
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, b.proxyKey, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer key.Close()
	if proxy, err := winservice.ReadProxy(key); err != nil || proxy.Server == nil || *proxy.Server != current.candidate.proxy || proxy.Enabled == nil || *proxy.Enabled != 1 {
		t.Fatalf("proxy did not follow the restored listener: %+v %v", proxy, err)
	}
	run(Command{Kind: "stop"}, false)
	if proxy, err := winservice.ReadProxy(key); err != nil || proxy.Server != nil || proxy.Enabled != nil {
		t.Fatalf("temporary proxy values survived stop: %+v %v", proxy, err)
	}
	if _, err := os.Stat(filepath.Join(b.dir, "runtime", "proxy.json")); !os.IsNotExist(err) {
		t.Fatalf("proxy backup not restored: %v", err)
	}
}

func TestServiceRestoresProxyAfterDesktopCrash(t *testing.T) {
	if os.Getenv("SING_MAN_TEST_INSTALLED_SERVICE") != "1" {
		t.Skip("requires a disposable Windows installation with the official kernel")
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, winservice.InternetSettings, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer key.Close()
	before, err := winservice.ReadProxy(key)
	if err != nil {
		t.Fatal(err)
	}
	if before.Enabled != nil && *before.Enabled != 0 {
		t.Skip("the desktop already has a system proxy enabled")
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	port := strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	backup := before
	backup.Owned = address
	defer func() {
		if _, err := winservice.RestoreProxy(registry.CURRENT_USER, winservice.InternetSettings, backup); err != nil {
			t.Error(err)
		}
	}()
	dir := t.TempDir()
	child := exec.Command(os.Args[0], "-test.run=^TestDesktopCrashController$", "-test.v")
	child.Env = append(os.Environ(), "SING_MAN_CRASH_TEST_DIR="+dir, "SING_MAN_CRASH_TEST_PORT="+port)
	child.Stdout, child.Stderr = os.Stdout, os.Stderr
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if child.ProcessState == nil {
			_ = child.Process.Kill()
			_ = child.Wait()
		}
	}()
	var pid int
	for deadline := time.Now().Add(25 * time.Second); time.Now().Before(deadline); {
		if data, err := os.ReadFile(filepath.Join(dir, "crash-ready")); err == nil {
			pid, _ = strconv.Atoi(string(data))
			if pid != 0 {
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if pid == 0 || !winservice.OwnsListener(pid, address) {
		t.Fatalf("desktop controller did not start a kernel on %s", address)
	}
	during, err := winservice.ReadProxy(key)
	if err != nil || during.Server == nil || *during.Server != address || during.Enabled == nil || *during.Enabled != 1 {
		t.Fatalf("desktop controller did not set its system proxy: %+v, %v", during, err)
	}
	if err := child.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = child.Wait()
	for deadline := time.Now().Add(5 * time.Second); ; {
		after, err := winservice.ReadProxy(key)
		if err != nil {
			t.Fatal(err)
		}
		if reflect.DeepEqual(after, before) && !winservice.OwnsListener(pid, address) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("service did not restore the proxy and close %s after its controller was killed", address)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestDesktopCrashController(t *testing.T) {
	dir, port := os.Getenv("SING_MAN_CRASH_TEST_DIR"), os.Getenv("SING_MAN_CRASH_TEST_PORT")
	if dir == "" || port == "" {
		t.Skip("runs only as the crash test subprocess")
	}
	b, err := newBackend(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer b.shutdown()
	config := fmt.Sprintf(`{"inbounds":[{"type":"mixed","listen":"127.0.0.1","listen_port":%s,"set_system_proxy":true}],"outbounds":[{"type":"direct"}]}`, port)
	for _, input := range []Command{{Kind: "saveProfile", Source: "local", Name: "Crash fixture", Content: config}, {Kind: "start"}} {
		result, err := b.Execute(input)
		if err != nil || result["notice"] != nil {
			t.Fatalf("%s: %v %v", input.Kind, result, err)
		}
	}
	b.mu.Lock()
	core := b.core
	b.mu.Unlock()
	if core == nil {
		t.Fatal("kernel exited before the controller was ready")
	}
	if err := os.WriteFile(filepath.Join(dir, "crash-ready"), []byte(strconv.Itoa(core.pid)), 0o600); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Minute)
}
