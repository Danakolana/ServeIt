//go:build windows

package main

import "os"

// Windows reports synthetic permission bits that do not describe ACLs.
// Access to a password file is controlled by its filesystem ACL.
func passwordFilePermitted(path string, info os.FileInfo) error {
	_ = path
	_ = info
	return nil
}
