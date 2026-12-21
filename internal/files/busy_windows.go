package files

import (
	"errors"

	"golang.org/x/sys/windows"
)

// busy reports whether another program has the file open right now.
func busy(err error) bool { return errors.Is(err, windows.ERROR_SHARING_VIOLATION) }
