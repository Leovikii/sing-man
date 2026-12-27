package configuration

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

func tcpListeners(data []byte) []string {
	type listener struct {
		Type    string `json:"type"`
		Address string `json:"listen"`
		Port    uint16 `json:"listen_port"`
	}
	var config struct {
		Inbounds     []listener `json:"inbounds"`
		Services     []listener `json:"services"`
		Experimental struct {
			Clash struct {
				Address string `json:"external_controller"`
			} `json:"clash_api"`
		} `json:"experimental"`
	}
	if json.Unmarshal(data, &config) != nil {
		return nil
	}
	var addresses []string
	for _, entry := range append(config.Inbounds, config.Services...) {
		if entry.Port == 0 || !slices.Contains([]string{"mixed", "http", "socks", "api"}, entry.Type) {
			continue
		}
		address := entry.Address
		if address == "" {
			address = "0.0.0.0"
		}
		addresses = append(addresses, net.JoinHostPort(address, strconv.Itoa(int(entry.Port))))
	}
	if address := config.Experimental.Clash.Address; address != "" {
		if strings.HasPrefix(address, ":") {
			address = "0.0.0.0" + address
		}
		if _, err := netip.ParseAddrPort(address); err == nil {
			addresses = append(addresses, address)
		}
	}
	return addresses
}

// Probe only numeric addresses. Never open a listening socket or resolve config hostnames.
func CheckListeners(data []byte, own int, owner func(netip.AddrPort, int) (int, string), failure error) error {
	for _, address := range tcpListeners(data) {
		ap, err := netip.ParseAddrPort(address)
		if err != nil || ap.Port() == 0 || ap.Addr().Zone() != "" {
			continue
		}
		if failure != nil && !strings.Contains(failure.Error(), address+":") && !strings.HasSuffix(failure.Error(), address) {
			continue
		}
		err = probeBind(ap)
		if err == nil && failure == nil {
			continue
		}
		probeFailed := err != nil
		if err == nil {
			err = failure
		}
		pid, name := owner(ap, own)
		if pid > 0 && pid == own && failure == nil {
			continue
		}
		var code syscall.Errno
		errors.As(err, &code)
		reason := PublicLog(err.Error())
		if code != 0 {
			reason = fmt.Sprintf("%s (%d)", reason, code)
		}
		if failure != nil && probeFailed {
			reason += "; " + PublicLog(failure.Error())
		}
		prefix := "sing-box cannot listen on " + address + ": "
		switch {
		case pid > 0 && pid != own || errors.Is(err, syscall.EADDRINUSE) || code == 10048 || strings.Contains(reason, "address already in use"):
			by := ""
			if pid > 0 && pid != own {
				by = fmt.Sprintf(" by PID %d", pid)
				if name != "" {
					by = fmt.Sprintf(" by %s (PID %d)", PublicLog(strings.Join(strings.Fields(name), " ")), pid)
				}
			}
			return Problem{Code: "listen", Detail: prefix + "port is in use" + by + ". Close the conflicting program and retry. " + reason}
		case runtime.GOOS != "windows" && errors.Is(err, syscall.EACCES):
			return Problem{Code: "listen", Detail: prefix + "access denied. Check system policy or change the port. " + reason}
		default:
			return Problem{Code: "listen", Detail: prefix + "address unavailable. Check the address, conflicting programs and system policy or change the port. " + reason}
		}
	}
	return failure
}

func probeBind(ap netip.AddrPort) error {
	family := syscall.AF_INET
	var addr syscall.Sockaddr
	if ap.Addr().Is4() {
		addr = &syscall.SockaddrInet4{Addr: ap.Addr().As4(), Port: int(ap.Port())}
	} else {
		family = syscall.AF_INET6
		addr = &syscall.SockaddrInet6{Addr: ap.Addr().As16(), Port: int(ap.Port())}
	}
	return bindSocket(family, addr)
}
