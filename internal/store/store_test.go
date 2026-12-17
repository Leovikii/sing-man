package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAtomicStorage(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "config")
	if err := WriteOwned(p, []byte("a"), 0640, os.Getegid()); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := Replace(p, []byte("b")); err != nil {
		t.Fatal(err)
	}
	if WriteOwned(p, nil, 0600, -1) == nil {
		t.Fatal("negative gid")
	}
	old := make([]byte, 1)
	if _, err := f.Read(old); err != nil || string(old) != "a" {
		t.Fatal("modified original")
	}
	data, err := os.ReadFile(p)
	if err != nil || string(data) != "b" {
		t.Fatal(string(data), err)
	}
	st, err := os.Stat(p)
	if err != nil || st.Mode().Perm() != 0640 {
		t.Fatal(st, err)
	}
	if Write(d, nil, 0600) == nil {
		t.Fatal("replaced directory")
	}
	files, err := os.ReadDir(filepath.Dir(d))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if strings.HasPrefix(file.Name(), ".sing-man-") {
			t.Fatal(file.Name())
		}
	}
}
