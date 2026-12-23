//go:build !windows

package page

import (
	"errors"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// startBrowser opens a link. Other people on this computer can see the
// arguments of a program, so the link is not one where the system allows it.
func startBrowser(url string) error {
	cmd := exec.Command("xdg-open", url)
	if runtime.GOOS == "darwin" {
		cmd = exec.Command("/usr/bin/osascript", "-")
		// The link has nothing that needs quoting.
		cmd.Stdin = strings.NewReader(`open location "` + url + `"`)
	}
	if err := cmd.Start(); err != nil {
		return errors.New("no browser could be started")
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			return errors.New("no browser could be started")
		}
	case <-time.After(2 * time.Second):
		// It can go on for as long as the browser is open.
	}
	return nil
}
