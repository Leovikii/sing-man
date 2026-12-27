package manager

import (
	"fmt"
	"net"
	"os"
	"strings"
	"testing"

	"github.com/Leovikii/sing-man/internal/configuration"
)

func TestListenerConflict(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	data := []byte(fmt.Sprintf(`{"inbounds":[{"type":"mixed","listen":"127.0.0.1","listen_port":%d}]}`, l.Addr().(*net.TCPAddr).Port))
	if err := configuration.CheckListeners(data, os.Getpid(), listenerProcess, nil); err != nil {
		t.Fatal(err)
	}
	if err := configuration.CheckListeners(data, 0, listenerProcess, nil); err == nil || !strings.Contains(err.Error(), fmt.Sprintf("PID %d", os.Getpid())) {
		t.Fatal(err)
	}
	l.Close()
	if err := configuration.CheckListeners(data, 0, listenerProcess, nil); err != nil {
		t.Fatal(err)
	}
}
