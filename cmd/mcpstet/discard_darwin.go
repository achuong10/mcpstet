//go:build darwin

package main

import (
	"os"

	"golang.org/x/sys/unix"
)

// discardInput throws away what waits in the terminal's input, also the start
// of a line.
func discardInput(f *os.File) error {
	// tcflush(3) does this. The value is FREAD, for the input.
	return unix.IoctlSetPointerInt(int(f.Fd()), unix.TIOCFLUSH, unix.TCIFLUSH)
}
