package store

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

func Read[T any](name string) (T, error) {
	var value T
	data, err := os.ReadFile(name)
	if err != nil {
		return value, err
	}
	if err := json.Unmarshal(data, &value); err != nil {
		return value, fmt.Errorf("%s: %w", filepath.Base(name), err)
	}
	return value, nil
}

func WriteJSON(name string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return Write(name, append(data, '\n'), 0o600)
}

func Write(name string, data []byte, mode os.FileMode) error {
	return write(name, bytes.NewReader(data), mode, nil)
}

func WriteOwned(name string, data []byte, mode os.FileMode, group int) error {
	if group < 0 || uint64(group) >= 1<<32-1 {
		return fmt.Errorf("invalid group %d", group)
	}
	return write(name, bytes.NewReader(data), mode.Perm(), &syscall.Stat_t{Uid: uint32(os.Geteuid()), Gid: uint32(group)})
}

func CopyFile(source, target string, mode os.FileMode) error {
	file, err := os.Open(source)
	if err != nil {
		return err
	}
	defer file.Close()
	return write(target, file, mode, nil)
}

func Replace(name string, data []byte) error {
	info, err := os.Lstat(name)
	if os.IsNotExist(err) {
		return Write(name, data, 0o600)
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", name)
	}
	owner, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fmt.Errorf("cannot read owner of %s", name)
	}
	return write(name, bytes.NewReader(data), info.Mode().Perm(), owner)
}

func write(name string, data io.Reader, mode os.FileMode, owner *syscall.Stat_t) error {
	dir := filepath.Dir(name)
	file, err := os.CreateTemp(dir, ".sing-man-*")
	if err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			os.Remove(file.Name())
		}
	}()
	defer file.Close()

	if _, err := io.Copy(file, data); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if owner != nil {
		if err := file.Chown(int(owner.Uid), int(owner.Gid)); err != nil {
			return err
		}
	}
	if err := file.Chmod(mode); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := os.Rename(file.Name(), name); err != nil {
		return err
	}
	committed = true
	parent, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer parent.Close()
	return parent.Sync()
}
