//go:build !windows

package guard

import (
	"errors"
	"os/exec"
)

// A page cannot start programs. This takes the place of
// internal/guard/launch_other.go, which needs process groups and signals.
type group struct{}

func (group) kill() {}

func command(path string, args []string) (*exec.Cmd, error) { return exec.Command(path, args...), nil }

func startGroup(*exec.Cmd) (group, error) {
	return group{}, errors.New("a web page cannot start programs")
}

func watchSignals(*process) {}
