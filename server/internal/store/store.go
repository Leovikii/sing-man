package store

import (
	"encoding/json"
	"fmt"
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
	return write(name, data, mode, nil)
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
	return write(name, data, info.Mode().Perm(), info.Sys().(*syscall.Stat_t))
}

func write(name string, data []byte, mode os.FileMode, owner *syscall.Stat_t) error {
	dir := filepath.Dir(name)
	file, err := os.CreateTemp(dir, ".sing-man-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()

	if owner != nil {
		if err := file.Chown(int(owner.Uid), int(owner.Gid)); err != nil {
			return err
		}
	}
	if err := file.Chmod(mode); err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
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
	parent, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer parent.Close()
	return parent.Sync()
}
