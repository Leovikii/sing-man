package manager

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/Leovikii/sing-man/cmd/cli/packaging"
	"github.com/Leovikii/sing-man/internal/apprelease"
)

func TestReleasePinTransition(t *testing.T) {
	path := filepath.Join(t.TempDir(), "release.pub")
	for _, saved := range []string{packaging.ReleasePublicKey, string(apprelease.PublicKey), "unrelated"} {
		if err := os.WriteFile(path, []byte(saved), 0600); err != nil {
			t.Fatal(err)
		}
		key, err := releaseKey(path)
		got, readErr := os.ReadFile(path)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if saved == "unrelated" {
			if err == nil || string(got) != saved {
				t.Fatal("replaced or trusted an unknown pin")
			}
		} else if err != nil || !bytes.Equal(got, apprelease.PublicKey) || !bytes.Equal(key, got) {
			t.Fatalf("failed to migrate release key: %v", err)
		}
	}
}
