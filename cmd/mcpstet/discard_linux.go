//go:build linux

package main

import (
	"os"

	"golang.org/x/sys/unix"
)

// discardInput throws away what waits in the terminal's input, also the start
// of a line.
func discardInput(f *os.File) error {
	return unix.IoctlSetInt(int(f.Fd()), unix.TCFLSH, unix.TCIFLUSH)
}
