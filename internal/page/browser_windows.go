package page

import (
	"errors"

	"golang.org/x/sys/windows"
)

// startBrowser opens a link.
func startBrowser(url string) error {
	verb, err := windows.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	link, err := windows.UTF16PtrFromString(url)
	if err != nil {
		return err
	}
	if windows.ShellExecute(0, verb, link, nil, nil, windows.SW_SHOWNORMAL) != nil {
		return errors.New("no browser could be started")
	}
	return nil
}
