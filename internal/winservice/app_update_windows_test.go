package winservice

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestStageAppUpdateRevalidatesSignedBytes(t *testing.T) {
	source, stage := t.TempDir(), t.TempDir()
	const asset = "sing-man-windows-x64-0.1.1-setup.exe"
	data := []byte("verified installer bytes")
	manifest := []byte(fmt.Sprintf("0.1.1 x64 %s %x %d\n", asset, sha256.Sum256(data), len(data)))
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(public)
	if err != nil {
		t.Fatal(err)
	}
	key := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})
	write := func(name string, content []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(source, name), content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("release.manifest", manifest)
	write("release.manifest.ed25519", ed25519.Sign(private, manifest))
	write(asset, data)
	if _, err := stageAppUpdate(source, stage, "0.1.1", key); err == nil {
		t.Fatal("accepted the installed version")
	}
	target, err := stageLocalAppUpdate(source, stage, "0.1.0", key)
	if err != nil || target != filepath.Join(stage, asset) {
		t.Fatalf("staged update = %q, %v", target, err)
	}
	write(asset, []byte("changed installer bytes!"))
	if got, err := os.ReadFile(target); err != nil || string(got) != string(data) {
		t.Fatalf("changing source affected the staged installer: %q, %v", got, err)
	}
	rejectedStage := t.TempDir()
	if _, err := stageAppUpdate(source, rejectedStage, "0.1.0", key); err == nil {
		t.Fatal("accepted an installer that did not match the signed manifest")
	}
	if _, err := os.Stat(filepath.Join(rejectedStage, asset)); !os.IsNotExist(err) {
		t.Fatalf("rejected installer was left in staging: %v", err)
	}
}
