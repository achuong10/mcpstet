package clients

import (
	"os"
	"strings"
	"testing"
	"time"
)

// Windows refuses to replace a file that Claude Code has open. What Claude Code
// writes in the meantime must survive the next try.
func TestWriteDuringReplaceIsKept(t *testing.T) {
	s := newSetup(t, settings)
	server := s.server("tickets", User)
	changed := strings.Replace(s.read(), "12345678901234567890", "7", 1)
	other, err := os.OpenFile(s.file, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	wrote := make(chan error)
	time.AfterFunc(150*time.Millisecond, func() {
		_, err := other.WriteAt([]byte(changed), 0)
		if err == nil {
			err = other.Truncate(int64(len(changed)))
		}
		other.Close()
		wrote <- err
	})
	err = s.load().Protect(server, program, Options{})
	if err := <-wrote; err != nil {
		t.Fatal(err)
	}
	if s.read() != changed || err == nil || !strings.Contains(err.Error(), "same moment") {
		t.Errorf("err %v, settings:\n%s", err, s.read())
	}
}
