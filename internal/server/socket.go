package server

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"syscall"
)

type workerListener struct {
	*net.UnixListener
	uid int
}

func WorkerListener(path string, uid, gid int) (net.Listener, error) {
	if uid < 0 || gid < 0 {
		return nil, errors.New("invalid worker socket identity")
	}
	if err := os.Chown(filepath.Dir(path), -1, gid); err != nil {
		return nil, err
	}
	if err := os.Chmod(filepath.Dir(path), 0o750); err != nil {
		return nil, err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, err
	}
	if err := errors.Join(os.Chown(path, -1, gid), os.Chmod(path, 0o660)); err != nil {
		listener.Close()
		return nil, err
	}
	return workerListener{listener, uid}, nil
}

func (listener workerListener) Accept() (net.Conn, error) {
	for {
		connection, err := listener.AcceptUnix()
		if err != nil {
			return nil, err
		}
		socket, err := connection.SyscallConn()
		if err == nil {
			var peer *syscall.Ucred
			err = socket.Control(func(fd uintptr) {
				peer, _ = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
			})
			if err == nil && peer != nil && (peer.Uid == 0 || peer.Uid == uint32(listener.uid)) {
				return connection, nil
			}
		}
		connection.Close()
	}
}
