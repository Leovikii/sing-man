//go:build !linux

package configuration

import "os"

// Desktop archives inherit the user's directory ACL.
func privateArchive(os.FileInfo) bool { return true }
