package configuration

import (
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"strconv"
)

type inbound map[string]json.RawMessage

func jsonString(raw json.RawMessage) string {
	var value string
	_ = json.Unmarshal(raw, &value)
	return value
}

func desktopInboundTypes(top map[string]json.RawMessage) ([]inbound, int, int, error) {
	var inbounds []inbound
	if json.Unmarshal(top["inbounds"], &inbounds) != nil {
		return nil, -1, -1, errors.New("configuration has no editable inbounds")
	}
	proxy, tun := -1, -1
	for i, in := range inbounds {
		switch jsonString(in["type"]) {
		case "mixed", "http":
			if proxy >= 0 {
				return nil, -1, -1, errors.New("configuration has multiple proxy inbounds")
			}
			proxy = i
		case "tun":
			if tun >= 0 {
				return nil, -1, -1, errors.New("configuration has multiple TUN inbounds")
			}
			tun = i
		}
	}
	return inbounds, proxy, tun, nil
}

func desktopModes(proxy, tun int) []string {
	var modes []string
	if proxy >= 0 {
		modes = append(modes, "proxy")
	}
	if tun >= 0 {
		modes = append(modes, "tun")
	}
	if proxy >= 0 && tun >= 0 {
		modes = append(modes, "mixed")
	}
	return modes
}

const desktopIPv6 = "fdfe:dcba:9876::1/126"

func desktopIPv6Available(original []inbound, tun int) bool {
	if tun < 0 {
		return false
	}
	var addresses []string
	if json.Unmarshal(original[tun]["address"], &addresses) != nil {
		return false
	}
	var preset, other bool
	for _, address := range addresses {
		if address == desktopIPv6 {
			preset = true
		} else if address != "" {
			other = true
		}
	}
	return preset && other
}

func DesktopInbounds(raw []byte, mode string, disableIPv6 bool) ([]byte, error) {
	var top map[string]json.RawMessage
	if json.Unmarshal(raw, &top) != nil {
		return nil, errors.New("configuration has no editable inbounds")
	}
	original, proxy, tun, err := desktopInboundTypes(top)
	if err != nil {
		return nil, err
	}
	if (mode == "proxy" || mode == "mixed") && proxy < 0 || (mode == "tun" || mode == "mixed") && tun < 0 {
		return nil, errors.New("the profile does not provide the inbounds for this connection mode")
	}
	if mode != "proxy" && mode != "tun" && mode != "mixed" {
		return nil, errors.New("unsupported connection mode")
	}
	var next []inbound
	for i, in := range original {
		if (i == proxy && mode == "tun") || (i == tun && mode == "proxy") {
			continue
		}
		if i == proxy {
			in["set_system_proxy"] = json.RawMessage(`true`)
		}
		if i == tun && disableIPv6 {
			var originalAddresses []string
			if json.Unmarshal(in["address"], &originalAddresses) == nil {
				addresses := make([]string, 0, len(originalAddresses))
				for _, address := range originalAddresses {
					if address != desktopIPv6 {
						addresses = append(addresses, address)
					}
				}
				if len(addresses) > 0 && len(addresses) != len(originalAddresses) {
					in["address"], _ = json.Marshal(addresses)
				}
			}
		}
		next = append(next, in)
	}
	top["inbounds"], _ = json.Marshal(next)
	return json.Marshal(top)
}

// WindowsCoreConfig identifies privileged features and leaves current-user proxy ownership to the host.
func WindowsCoreConfig(raw []byte) (candidate []byte, elevate bool, proxy string, err error) {
	var top map[string]json.RawMessage
	if json.Unmarshal(raw, &top) != nil || top == nil {
		return nil, false, "", errors.New("configuration is not a JSON object")
	}
	var inbounds, outbounds []inbound
	if (top["inbounds"] != nil && json.Unmarshal(top["inbounds"], &inbounds) != nil) ||
		(top["outbounds"] != nil && json.Unmarshal(top["outbounds"], &outbounds) != nil) {
		return nil, false, "", errors.New("invalid inbound or outbound list")
	}
	for _, outbound := range outbounds {
		elevate = elevate || jsonString(outbound["type"]) == "bridge"
	}
	for _, in := range inbounds {
		kind := jsonString(in["type"])
		elevate = elevate || kind == "tun"
		if string(in["set_system_proxy"]) != "true" {
			continue
		}
		var port uint16
		var listen string
		if proxy != "" || (kind != "mixed" && kind != "http") || json.Unmarshal(in["listen_port"], &port) != nil || port == 0 {
			return nil, false, "", errors.New("system proxy requires one HTTP or mixed inbound with a valid port")
		}
		if in["listen"] != nil && json.Unmarshal(in["listen"], &listen) != nil {
			return nil, false, "", errors.New("invalid system proxy listener")
		}
		if listen == "" {
			listen = "127.0.0.1"
		}
		ip, err := netip.ParseAddr(listen)
		if err != nil || ip.Zone() != "" {
			return nil, false, "", errors.New("system proxy listener must be an IP address")
		}
		if ip.IsUnspecified() {
			listen = "::1"
			if ip.Is4() {
				listen = "127.0.0.1"
			}
		}
		proxy = net.JoinHostPort(listen, strconv.Itoa(int(port)))
		delete(in, "set_system_proxy")
	}
	if proxy == "" {
		return raw, elevate, "", nil
	}
	top["inbounds"], _ = json.Marshal(inbounds)
	candidate, err = json.Marshal(top)
	return candidate, elevate, proxy, err
}
