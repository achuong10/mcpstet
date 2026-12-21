//go:build !windows

package guard

import (
	"os"
	"os/exec"
	"os/signal"
	"syscall"
)

// group is a process group.
type group struct{ leader int }

func (g group) kill() { syscall.Kill(-g.leader, syscall.SIGKILL) }

func command(path string, args []string) (*exec.Cmd, error) { return exec.Command(path, args...), nil }

func startGroup(cmd *exec.Cmd) (group, error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return group{}, err
	}
	return group{cmd.Process.Pid}, nil
}

// watchSignals passes on the signals with which the client ends this process,
// and stops the server. The server is in its own group, so it does not get them
// by itself, and the client may kill this process before stop is done waiting.
func watchSignals(p *process) {
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	// Without this, writing to a client that is gone would end this process at
	// once and leave the server behind.
	signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)
	go func() {
		for s := range signals {
			syscall.Kill(-p.group.leader, s.(syscall.Signal))
			go p.stop()
		}
	}()
}
