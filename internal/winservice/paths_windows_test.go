package winservice

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestDataPathMatchesProgramData(t *testing.T) {
	parent, err := windows.KnownFolderPath(windows.FOLDERID_ProgramData, 0)
	if err != nil {
		t.Fatal(err)
	}
	path, err := dataPath()
	if err != nil || !strings.EqualFold(path, filepath.Join(parent, "Sing Man")) {
		t.Fatalf("ProgramData path = %q, %v, expected %q", path, err, parent)
	}
}

func TestProtectedServiceDataRejectsOrdinaryDirectory(t *testing.T) {
	handle, err := openDirectory(t.TempDir(), windows.READ_CONTROL)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(handle)
	expected, err := windows.SecurityDescriptorFromString(dataSDDL)
	if err != nil {
		t.Fatal(err)
	}
	if err := verifyDataACL(handle, expected); err == nil {
		t.Fatal("accepted a directory with the temporary directory's inherited ACL")
	}
}

func TestProtectedServiceDataRejectsReparseDirectory(t *testing.T) {
	link := os.Getenv("SING_MAN_TEST_JUNCTION")
	if link == "" {
		link = filepath.Join(t.TempDir(), "link")
		if err := os.Symlink(t.TempDir(), link); err != nil {
			t.Skipf("directory symlinks are unavailable: %v", err)
		}
	}
	if handle, err := openDirectory(link, 0); err == nil {
		windows.CloseHandle(handle)
		t.Fatal("opened a reparse point as a trusted directory")
	}
	if err := checkNoReparse(filepath.Dir(link)); err == nil {
		t.Fatal("accepted a reparse point within a trusted tree")
	}
}

func TestResetWorkDir(t *testing.T) {
	e := engine{root: t.TempDir(), work: t.TempDir(), core: &process{pid: 1, done: make(chan struct{})}}
	if err := os.Mkdir(filepath.Dir(e.executable()), 0700); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{e.executable(), filepath.Join(e.work, "cache.db")} {
		if err := os.WriteFile(path, []byte("test"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	req := Request{Operation: ResetWorkDir}
	if _, err := e.execute(t.Context(), req); err == nil {
		t.Fatal("accepted running reset")
	}
	if _, err := os.Stat(filepath.Join(e.work, "cache.db")); err != nil {
		t.Fatal(err)
	}
	e.core = nil
	if _, err := e.execute(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(e.work); err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
	if _, err := os.Stat(e.executable()); err != nil {
		t.Fatal(err)
	}
}
