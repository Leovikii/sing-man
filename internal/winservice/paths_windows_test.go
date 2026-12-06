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
