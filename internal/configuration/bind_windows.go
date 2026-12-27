package configuration

import "syscall"

func bindSocket(family int, addr syscall.Sockaddr) error {
	fd, err := syscall.Socket(family, syscall.SOCK_STREAM, 0)
	if err != nil {
		return err
	}
	defer syscall.Closesocket(fd)
	return syscall.Bind(fd, addr)
}
