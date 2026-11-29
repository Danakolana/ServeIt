//go:build windows

package main

import (
	"errors"
	"os"
	"syscall"
	"time"
)

func replaceFile(temporary, destination string) error {
	var err error
	for attempt := 0; attempt < 8; attempt++ {
		err = os.Rename(temporary, destination)
		if err == nil || !isSharingViolation(err) {
			return err
		}
		time.Sleep(time.Duration(20*(attempt+1)) * time.Millisecond)
	}
	return err
}

func isSharingViolation(err error) bool {
	var errno syscall.Errno
	return errors.As(err, &errno) && (errno == 32 || errno == 33)
}
