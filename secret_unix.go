//go:build !windows

package main

import (
	"fmt"
	"os"
)

func passwordFilePermitted(path string, info os.FileInfo) error {
	if info.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("password file %s is accessible by other users", path)
	}
	return nil
}
