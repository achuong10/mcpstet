//go:build windows

package main

import (
	"os"

	"golang.org/x/sys/windows"
)

// discardInput throws away what waits in the terminal's input, also the start
// of a line.
func discardInput(f *os.File) error {
	return windows.FlushConsoleInputBuffer(windows.Handle(f.Fd()))
}
