package winservice

import (
	"fmt"
	"testing"
	"time"

	"golang.org/x/sys/windows/registry"
)

func TestRestoreProxyOwnership(t *testing.T) {
	path := fmt.Sprintf(`Software\SingManProxyTest-%d`, time.Now().UnixNano())
	k, existing, err := registry.CreateKey(registry.CURRENT_USER, path, registry.ALL_ACCESS)
	if err != nil || existing {
		t.Fatal(err)
	}
	defer func() {
		if err := registry.DeleteKey(registry.CURRENT_USER, path); err != nil {
			t.Error(err)
		}
	}()
	defer k.Close()
	if err := k.SetStringValue("ProxyServer", "localhost:9000"); err != nil {
		t.Fatal(err)
	}
	if err := k.SetDWordValue("ProxyEnable", 0); err != nil {
		t.Fatal(err)
	}
	if changed, err := RestoreProxy(registry.CURRENT_USER, path, ProxyBackup{}); err == nil || changed {
		t.Fatal("empty owner")
	}
	if changed, err := RestoreProxy(registry.CURRENT_USER, path, ProxyBackup{Owned: "other"}); err != nil || changed {
		t.Fatal("foreign server")
	}
	enabled := uint32(1)
	if changed, err := RestoreProxy(registry.CURRENT_USER, path, ProxyBackup{Owned: "LOCALHOST:9000", Enabled: &enabled}); err != nil || !changed {
		t.Fatal("owned server", err)
	}
	s, err := ReadProxy(k)
	if err != nil || s.Server != nil || s.Enabled == nil || *s.Enabled != 0 {
		t.Fatal("user disable was lost", err)
	}
}
