package winservice

import (
	"encoding/binary"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"unsafe"

	"golang.org/x/sys/windows"
)

var tcpTable = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetExtendedTcpTable")

func OwnsListener(pid int, listen string) bool {
	owners := ListenerOwners(listen, true)
	return pid > 0 && len(owners) == 1 && owners[0] == uint32(pid)
}

func ListenerOwners(listen string, includeDualStack bool) []uint32 {
	host, port, err := net.SplitHostPort(listen)
	if host == "" {
		host = "0.0.0.0"
	}
	address, ipErr := netip.ParseAddr(host)
	number, portErr := strconv.ParseUint(port, 10, 16)
	if err != nil || ipErr != nil || portErr != nil || number == 0 {
		return nil
	}
	address = address.Unmap()
	owners := windowsListenersForAddress(address, uint16(number), false)
	if includeDualStack {
		var additional []uint32
		if address.Is4() {
			additional = windowsListenersForAddress(netip.IPv6Unspecified(), uint16(number), true)
		} else if address.IsUnspecified() {
			additional = windowsListenersForAddress(netip.IPv4Unspecified(), uint16(number), false)
		}
		for _, owner := range additional {
			if !slices.Contains(owners, owner) {
				owners = append(owners, owner)
			}
		}
	}
	return owners
}

func windowsListenersForAddress(address netip.Addr, port uint16, wildcardOnly bool) []uint32 {
	family, rowSize := uintptr(windows.AF_INET), 24
	if address.Is6() {
		family, rowSize = windows.AF_INET6, 56
	}
	var size uint32
	tcpTable.Call(0, uintptr(unsafe.Pointer(&size)), 0, family, 3, 0)
	for attempt := 0; size >= 4 && size <= 16<<20 && attempt < 3; attempt++ {
		data := make([]byte, size)
		result, _, _ := tcpTable.Call(uintptr(unsafe.Pointer(&data[0])), uintptr(unsafe.Pointer(&size)), 0, family, 3, 0)
		if result == uintptr(windows.ERROR_INSUFFICIENT_BUFFER) {
			continue
		}
		if result != 0 {
			return nil
		}
		return listenerOwners(data, rowSize, address, port, wildcardOnly)
	}
	return nil
}

func listenerOwners(data []byte, rowSize int, address netip.Addr, port uint16, wildcardOnly bool) []uint32 {
	if len(data) < 4 {
		return nil
	}
	count := int(binary.LittleEndian.Uint32(data[:4]))
	if count > (len(data)-4)/rowSize {
		return nil
	}
	var owners []uint32
	for i := range count {
		row := data[4+i*rowSize : 4+(i+1)*rowSize]
		ip := netip.AddrFrom4([4]byte(row[4:8]))
		portOffset, stateOffset := 8, 0
		if rowSize == 56 {
			ip, portOffset, stateOffset = netip.AddrFrom16([16]byte(row[:16])), 20, 48
		}
		if binary.BigEndian.Uint16(row[portOffset:]) != port || binary.LittleEndian.Uint32(row[stateOffset:]) != 2 || wildcardOnly && !ip.IsUnspecified() ||
			(!address.IsUnspecified() && !ip.IsUnspecified() && ip != address) {
			continue
		}
		owner := binary.LittleEndian.Uint32(row[rowSize-4:])
		if !slices.Contains(owners, owner) {
			owners = append(owners, owner)
		}
	}
	return owners
}
