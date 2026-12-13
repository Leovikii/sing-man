// Command sign signs release manifests with the release environment's PKCS#8 key.
package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/Leovikii/sing-man/internal/apprelease"
)

func main() {
	review := flag.String("review-public-key", "", "public key for CI review artifacts only")
	flag.Parse()
	public := apprelease.PublicKey
	if *review != "" {
		var err error
		public, err = os.ReadFile(*review)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	if err := sign(public, []byte(os.Getenv("RELEASE_SIGNING_PRIVATE_KEY")), flag.Args()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func sign(public, secret []byte, paths []string) error {
	if len(paths) == 0 {
		return errors.New("expected at least one manifest")
	}
	pub, err := apprelease.ParsePublicKey(public)
	if err != nil {
		return err
	}
	block, rest := pem.Decode(secret)
	if block == nil || block.Type != "PRIVATE KEY" || len(bytes.TrimSpace(rest)) != 0 {
		return errors.New("set RELEASE_SIGNING_PRIVATE_KEY to a PKCS#8 PEM key")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	key, ok := parsed.(ed25519.PrivateKey)
	if err != nil || !ok || !pub.Equal(key.Public()) {
		return errors.New("signing key does not match the Ed25519 release public key")
	}
	for _, path := range paths {
		if !strings.HasSuffix(path, ".manifest") {
			return fmt.Errorf("unexpected manifest path: %s", path)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if len(data) == 0 || len(data) > 4096 {
			return fmt.Errorf("invalid manifest size: %s", path)
		}
		sig := ed25519.Sign(key, data)
		if !ed25519.Verify(pub, data, sig) {
			return errors.New("signature verification failed")
		}
		if err := os.WriteFile(path+".ed25519", sig, 0644); err != nil {
			return err
		}
	}
	return nil
}
