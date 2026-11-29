//go:build !windows && !darwin

package main

func platformEntryHidden(path string) bool {
	_ = path
	return false
}
