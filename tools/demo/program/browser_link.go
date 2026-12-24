package page

import (
	"errors"
	"os"
)

// Browser hands the link to record.mjs instead of opening the default browser.
// It takes the place of internal/page/browser_windows.go for the recording.
func Browser(url string) error {
	file := os.Getenv("MCPSTET_DEMO_LINK")
	if file == "" {
		return errors.New("no browser could be started")
	}
	return os.WriteFile(file, []byte(url), 0o600)
}
