//go:build !windows

package files

import "os"

// A page has only one program, so nobody else can hold the lock. It takes the
// place of internal/files/lock_other.go, because a browser has no file locks.
func tryLock(*os.File) (bool, error) { return true, nil }
