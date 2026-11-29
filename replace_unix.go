//go:build !windows

package main

import "os"

func replaceFile(temporary, destination string) error {
	return os.Rename(temporary, destination)
}
