package winservice

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
)

func TestLocalPipeReportsKernelProcessIdentity(t *testing.T) {
	path := fmt.Sprintf("%s-test-%d", Pipe, os.Getpid())
	identity, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	// The test process acts as the LocalSystem listener.
	sddl := pipeDACL + "(A;;GA;;;" + identity.User.Sid.String() + ")" + pipeIntegrity
	listener, err := winio.ListenPipe(path, &winio.PipeConfig{SecurityDescriptor: sddl})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	result := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			result <- err
			return
		}
		defer conn.Close()
		var request Request
		if err := ReadFrame(conn, &request); err != nil {
			result <- err
			return
		}
		peer, err := clientPeer(conn)
		if err != nil {
			result <- err
			return
		}
		defer windows.CloseHandle(peer.process)
		if !peer.user.Equals(identity.User.Sid) {
			err = fmt.Errorf("pipe peer SID does not match the desktop SID")
		}
		result <- err
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	conn, err := winio.DialPipeAccessImpLevel(ctx, path, pipeAccess, winio.PipeImpLevelIdentification)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if pid, err := pipePID(conn, pipeServerPID); err != nil || pid != uint32(os.Getpid()) {
		t.Fatalf("pipe server PID = %d, %v", pid, err)
	}
	if err := WriteFrame(conn, Request{Operation: Handshake, Protocol: Protocol}); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}
