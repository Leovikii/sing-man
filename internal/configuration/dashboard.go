package configuration

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"strconv"

	"github.com/Leovikii/sing-man/internal/dashboard"
)

const managedDashboardPath = "sing-man-dashboard"

// PrepareDesktopDashboard adds the official dashboard only when the profile has no dashboard settings.
// The desktop host checks the candidate and verifies the listener belongs to the started core.
func PrepareDesktopDashboard(raw []byte) (candidate []byte, address, secret string, err error) {
	var document map[string]json.RawMessage
	if err := json.Unmarshal(raw, &document); err != nil || document == nil {
		return nil, "", "", errors.New("configuration is not a JSON object")
	}
	var config struct {
		Services []struct {
			Type      string
			Dashboard json.RawMessage
		}
		Experimental struct {
			Clash struct {
				UI string `json:"external_ui"`
			} `json:"clash_api"`
		}
	}
	if err := json.Unmarshal(raw, &config); err != nil {
		return nil, "", "", err
	}
	for _, service := range config.Services {
		if service.Type == "api" && len(service.Dashboard) != 0 && !bytes.Equal(service.Dashboard, []byte("null")) {
			return raw, "", "", nil
		}
	}
	if config.Experimental.Clash.UI != "" {
		return raw, "", "", nil
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, "", "", err
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	address = net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	var random [24]byte
	if _, err := rand.Read(random[:]); err != nil {
		return nil, "", "", err
	}
	secret = base64.RawURLEncoding.EncodeToString(random[:])
	service, err := json.Marshal(map[string]any{
		"type": "api", "tag": dashboard.ManagedTag, "listen": "127.0.0.1", "listen_port": port, "secret": secret,
		"dashboard": map[string]any{"enabled": true, "path": managedDashboardPath},
	})
	if err != nil {
		return nil, "", "", err
	}
	var services []json.RawMessage
	if len(document["services"]) != 0 {
		if err := json.Unmarshal(document["services"], &services); err != nil {
			return nil, "", "", err
		}
	}
	document["services"], err = json.Marshal(append(services, service))
	if err != nil {
		return nil, "", "", err
	}
	candidate, err = json.Marshal(document)
	return candidate, address, secret, err
}
