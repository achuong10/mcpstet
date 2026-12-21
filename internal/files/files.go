// Package files helps to replace files that other programs may have open.
package files

import (
	"errors"
	"io/fs"
	"time"
)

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
