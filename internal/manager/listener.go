package manager

import (
	"bufio"
	"context"
	"encoding/binary"
	"fmt"
	"net/netip"
	"os"
	"strconv"
	"strings"

	"github.com/Leovikii/sing-man/internal/configuration"
	"github.com/Leovikii/sing-man/internal/platform"
)

func listenerProcess(ap netip.AddrPort, own int) (int, string) {
	raw := ap.Addr().AsSlice()
	var want string
	for len(raw) > 0 {
		want += fmt.Sprintf("%08X", binary.NativeEndian.Uint32(raw))
		raw = raw[4:]
	}
	portHex := fmt.Sprintf("%04X", ap.Port())
	inodes := map[string]bool{}
	for _, table := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		f, err := os.Open(table)
		if err != nil {
			continue
		}
		rows := bufio.NewScanner(f)
		for rows.Scan() {
			fields := strings.Fields(rows.Text())
			if len(fields) < 10 || fields[3] != "0A" {
				continue
			}
			ip, port, _ := strings.Cut(fields[1], ":")
			if port != portHex {
				continue
			}
			if ip == want || strings.Trim(ip, "0") == "" || ap.Addr().IsUnspecified() && len(ip) == len(want) {
				inodes[fields[9]] = true
			}
		}
		f.Close()
	}
	if len(inodes) == 0 {
		return 0, ""
	}
	if own > 0 {
		for inode := range socketInodes(own) {
			delete(inodes, inode)
		}
		if len(inodes) == 0 {
			return own, ""
		}
	}
	entries, _ := os.ReadDir("/proc")
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid == own {
			continue
		}
		for inode := range socketInodes(pid) {
			if inodes[inode] {
				name, _ := os.ReadFile(platform.ProcPath(pid, "comm"))
				return pid, strings.TrimSpace(string(name))
			}
		}
	}
	return 0, ""
}

func runCore(ctx context.Context, action string, data []byte, own int) error {
	if err := configuration.CheckListeners(data, own, listenerProcess, nil); err != nil {
		return err
	}
	err := platform.Action(ctx, action)
	if err == nil {
		err = platform.Wait(ctx, true)
	}
	if err == nil {
		return nil
	}
	if conflict := configuration.CheckListeners(data, own, listenerProcess, nil); conflict != nil {
		return conflict
	}
	return fmt.Errorf("could not %s sing-box: %s", action, configuration.PublicLog(err.Error()))
}
