//go:build !windows

package main

import "os"

// enableColor reports whether a terminal shows colors. Other systems' terminals
// always read escape sequences.
func enableColor(*os.File) bool { return true }
