package winservice

import (
	"errors"
	"strings"

	"github.com/Leovikii/sing-man/internal/release"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const InternetSettings = release.InternetSettings

var internetOption = windows.NewLazySystemDLL("wininet.dll").NewProc("InternetSetOptionW")

func RefreshProxy() {
	internetOption.Call(0, 39, 0, 0)
	internetOption.Call(0, 37, 0, 0)
}

func ReadProxy(key registry.Key) (ProxyBackup, error) {
	var snapshot ProxyBackup
	if value, _, err := key.GetStringValue("ProxyServer"); err == nil {
		snapshot.Server = &value
	} else if !errors.Is(err, registry.ErrNotExist) {
		return snapshot, err
	}
	if enabled, _, err := key.GetIntegerValue("ProxyEnable"); err == nil {
		value := uint32(enabled)
		snapshot.Enabled = &value
	} else if !errors.Is(err, registry.ErrNotExist) {
		return snapshot, err
	}
	return snapshot, nil
}

func RestoreProxy(root registry.Key, path string, snapshot ProxyBackup) (bool, error) {
	if strings.TrimSpace(snapshot.Owned) == "" {
		return false, errors.New("system proxy backup has no owned address")
	}
	key, err := registry.OpenKey(root, path, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return false, err
	}
	defer key.Close()
	current, err := ReadProxy(key)
	if err != nil || current.Server == nil || !strings.EqualFold(*current.Server, snapshot.Owned) {
		return false, err
	}
	if current.Enabled != nil && *current.Enabled == 1 {
		if snapshot.Enabled == nil {
			err = key.DeleteValue("ProxyEnable")
		} else {
			err = key.SetDWordValue("ProxyEnable", *snapshot.Enabled)
		}
		if err != nil {
			return false, err
		}
	}
	if snapshot.Server == nil {
		err = key.DeleteValue("ProxyServer")
	} else {
		err = key.SetStringValue("ProxyServer", *snapshot.Server)
	}
	return err == nil, err
}

func restorePeerProxy(user *windows.SID, snapshot ProxyBackup) error {
	changed, err := RestoreProxy(registry.USERS, user.String()+`\`+InternetSettings, snapshot)
	if changed {
		RefreshProxy()
	}
	return err
}
