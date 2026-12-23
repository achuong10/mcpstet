//go:build !windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"
)

// openConsole starts this test program as mcpstet in a terminal, which the
// script program of the system makes.
func openConsole(t *testing.T, exe string, args ...string) (*console, error) {
	script, err := exec.LookPath("script")
	if err != nil {
		return nil, errors.ErrUnsupported
	}
	// It makes a terminal without a size, which gets another review.
	command := append([]string{"sh", "-c", `stty rows 24 cols 80 && exec "$@"`, "sh", exe}, args...)
	run := append([]string{"-q", "/dev/null"}, command...)
	if runtime.GOOS == "linux" {
		for i, word := range command {
			command[i] = "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
		}
		run = []string{"-q", "-e", "-c", strings.Join(command, " "), "/dev/null"}
	}
	cmd := exec.Command(script, run...)
	cmd.Env = append(os.Environ(), slowly+"=1")
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	c := &console{t: t, in: in}
	done := make(chan struct{})
	go func() {
		c.read(out)
		close(done)
	}()
	timer := time.AfterFunc(60*time.Second, func() { cmd.Process.Kill() })
	c.wait = func() int {
		<-done
		cmd.Wait()
		timer.Stop()
		return cmd.ProcessState.ExitCode()
	}
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			cmd.Process.Kill()
			c.wait()
		}
	})
	return c, nil
}
