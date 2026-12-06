package winservice

import (
	"encoding/binary"
	"net/netip"
	"slices"
	"testing"
)

func TestWindowsListenerOwnership(t *testing.T) {
	data := make([]byte, 4+24)
	binary.LittleEndian.PutUint32(data, 1)
	row := data[4:]
	binary.LittleEndian.PutUint32(row, 2)
	copy(row[4:8], []byte{127, 0, 0, 1})
	binary.BigEndian.PutUint16(row[8:], 9090)
	binary.LittleEndian.PutUint32(row[20:], 1234)
	loopback := netip.MustParseAddr("127.0.0.1")
	if owners := listenerOwners(data, 24, loopback, 9090, false); !slices.Equal(owners, []uint32{1234}) {
		t.Fatalf("listener owners = %v", owners)
	}
	if owners := listenerOwners(data, 24, loopback, 9091, false); len(owners) != 0 {
		t.Fatalf("owners for an unbound port = %v", owners)
	}
}
