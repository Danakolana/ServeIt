//go:build windows

package main

import "errors"

func makeFIFO(path string) error {
	_ = path
	return errors.New("named pipes are not supported by this FIFO test on Windows")
}
