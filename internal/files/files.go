// Package files helps to replace files that other programs may have open.
package files

import (
	"errors"
	"io/fs"
	"os"
	"time"
)

// ErrBusy means that others held the lock all the time that [Lock] waited.
var ErrBusy = errors.New("another program is changing the same file")

// Lock waits up to two seconds until no other program holds the lock on f, or
// returns [ErrBusy]. Those who wait get it in no particular order. Closing f
// gives it back, and so does the end of the program.
func Lock(f *os.File) error {
	for range 200 {
		if ok, err := tryLock(f); ok || err != nil {
			return err
		}
		time.Sleep(10 * time.Millisecond)
	}
	return ErrBusy
}

// Retry repeats a rename or removal that Windows refuses while another program
// reads the file. It gives up after half a second.
func Retry(change func() error) error {
	var err error
	for range 20 {
		if err = change(); err == nil || !errors.Is(err, fs.ErrPermission) && !busy(err) {
			return err
		}
		time.Sleep(25 * time.Millisecond)
	}
	return err
}
