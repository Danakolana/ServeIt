//go:build darwin

package main

import (
	"os"
	"syscall"
)

func platformEntryHidden(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return false
	}
	return stat.Flags&0x8000 != 0 // UF_HIDDEN
}
