package winservice

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"runtime"
	"unsafe"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
)

// FILE_READ_DATA, FILE_WRITE_DATA, FILE_READ_ATTRIBUTES, SYNCHRONIZE.
// GENERIC_WRITE also grants FILE_CREATE_PIPE_INSTANCE on named pipes.
const pipeAccess = 0x100083

const pipeDACL = "D:P(D;;GA;;;NU)(D;;GA;;;S-1-5-14)(A;;GA;;;SY)(A;;GA;;;BA)(A;;0x100083;;;IU)"
const pipeIntegrity = "S:(ML;;NW;;;ME)"
const pipeSDDL = pipeDACL + pipeIntegrity

var (
	kernel          = windows.NewLazySystemDLL("kernel32.dll")
	pipeClientPID   = kernel.NewProc("GetNamedPipeClientProcessId")
	pipeServerPID   = kernel.NewProc("GetNamedPipeServerProcessId")
	impersonatePipe = windows.NewLazySystemDLL("advapi32.dll").NewProc("ImpersonateNamedPipeClient")
)

func listen() (net.Listener, error) {
	// Readers keep their byte-stream API, while each event Write is a pipe message.
	return winio.ListenPipe(Pipe, &winio.PipeConfig{
		SecurityDescriptor: pipeSDDL, MessageMode: true, OutputBufferSize: 8 << 10,
	})
}

func pipePID(conn net.Conn, query *windows.LazyProc) (uint32, error) {
	var pid uint32
	handle := conn.(interface{ Fd() uintptr }).Fd()
	ok, _, err := query.Call(handle, uintptr(unsafe.Pointer(&pid)))
	if ok == 0 {
		return 0, err
	}
	return pid, nil
}

func dial(ctx context.Context, servicePID uint32) (net.Conn, error) {
	conn, err := winio.DialPipeAccessImpLevel(ctx, Pipe, pipeAccess, winio.PipeImpLevelIdentification)
	if err != nil {
		return nil, err
	}
	pid, err := pipePID(conn, pipeServerPID)
	if err != nil {
		conn.Close()
		return nil, err
	}
	if pid == 0 || pid != servicePID {
		conn.Close()
		return nil, errors.New("named pipe does not belong to the Sing Man service")
	}
	return conn, nil
}

type peer struct {
	process windows.Handle
	user    *windows.SID
}

func clientPeer(conn net.Conn) (result peer, err error) {
	pid, err := pipePID(conn, pipeClientPID)
	if err != nil {
		return result, err
	}
	process, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return result, err
	}
	defer func() {
		if err != nil {
			windows.CloseHandle(process)
		}
	}()
	token, err := pipeClientToken(conn)
	if err != nil {
		return result, err
	}
	defer token.Close()
	var session, processSession, size uint32
	if err := windows.GetTokenInformation(token, windows.TokenSessionId, (*byte)(unsafe.Pointer(&session)), 4, &size); err != nil {
		return result, err
	}
	if err := windows.ProcessIdToSessionId(pid, &processSession); err != nil || session == 0 || processSession != session {
		return result, errors.New("Sing Man requires a local interactive desktop session")
	}
	if err := windows.GetTokenInformation(token, windows.TokenIntegrityLevel, nil, 0, &size); !errors.Is(err, windows.ERROR_INSUFFICIENT_BUFFER) || size == 0 {
		return result, errors.New("cannot read pipe client integrity level")
	}
	label := make([]byte, size)
	if err := windows.GetTokenInformation(token, windows.TokenIntegrityLevel, &label[0], size, &size); err != nil {
		return result, err
	}
	integrity := (*windows.Tokenmandatorylabel)(unsafe.Pointer(&label[0])).Label.Sid
	if count := integrity.SubAuthorityCount(); count == 0 || integrity.SubAuthority(uint32(count-1)) < 0x2000 {
		return result, errors.New("pipe client has low integrity")
	}
	groups, err := token.GetTokenGroups()
	if err != nil {
		return result, err
	}
	interactive := false
	for _, group := range groups.AllGroups() {
		if group.Attributes&windows.SE_GROUP_ENABLED == 0 {
			continue
		}
		switch {
		case group.Sid.IsWellKnown(windows.WinNetworkSid), group.Sid.IsWellKnown(windows.WinRemoteLogonIdSid):
			return result, errors.New("remote sessions cannot manage the Sing Man service")
		case group.Sid.IsWellKnown(windows.WinInteractiveSid):
			interactive = true
		}
	}
	if !interactive {
		return result, errors.New("client has no interactive logon token")
	}
	user, err := token.GetTokenUser()
	if err != nil {
		return result, err
	}
	sid, err := user.User.Sid.Copy()
	if err != nil {
		return result, fmt.Errorf("copy interactive user SID: %w", err)
	}
	return peer{process: process, user: sid}, nil
}

func pipeClientToken(conn net.Conn) (windows.Token, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	handle := conn.(interface{ Fd() uintptr }).Fd()
	if ok, _, err := impersonatePipe.Call(handle); ok == 0 {
		return 0, err
	}
	defer func() {
		if err := windows.RevertToSelf(); err != nil {
			log.Print(err)
			os.Exit(1)
		}
	}()
	var token windows.Token
	err := windows.OpenThreadToken(windows.CurrentThread(), windows.TOKEN_QUERY, true, &token)
	return token, err
}
