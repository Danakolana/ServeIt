package main

import (
	"fmt"
	"runtime"
	"strings"
)

// windowsPathPolicy rejects Windows device names, trailing dots or spaces,
// and alternate-data-stream separators. Tests can enable it on other systems.
var windowsPathPolicy = runtime.GOOS == "windows"

func rejectUnsafePath(rel string) error {
	if !windowsPathPolicy {
		return nil
	}
	for _, part := range strings.Split(rel, "/") {
		if part == "" || part == "." {
			continue
		}
		if unsafeWindowsSegment(part) {
			return fmt.Errorf("invalid path: %s", rel)
		}
	}
	return nil
}

func unsafeWindowsSegment(part string) bool {
	if strings.HasSuffix(part, " ") || strings.HasSuffix(part, ".") || strings.Contains(part, ":") {
		return true
	}
	base := part
	if dot := strings.IndexByte(part, '.'); dot >= 0 {
		base = part[:dot]
	}
	switch strings.ToUpper(base) {
	case "CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return true
	default:
		return false
	}
}
