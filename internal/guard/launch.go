package guard

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// stopGrace is how long a server may take to end after its input closes. Tests
// shorten it.
var stopGrace = 5 * time.Second

// launch says how to start a server.
type launch struct {
	command []string
	// env is the whole environment, or nil for the one of this process.
	env    []string
	dir    string
	stderr io.Writer
}

// process is a running server and everything it started.
type process struct {
	cmd *exec.Cmd
	in  io.WriteCloser
	out io.ReadCloser
	// group ends every process the server started.
	group group

	closing sync.Once
	killing sync.Once
	done    chan struct{}
}

func start(l launch) (*process, error) {
	if len(l.command) == 0 || l.command[0] == "" {
		return nil, errors.New("there is no server command to start")
	}
	path, err := lookPath(l.command[0], l.env, l.dir)
	if err != nil {
		return nil, err
	}
	cmd, err := command(path, l.command[1:])
	if err != nil {
		return nil, err
	}
	cmd.Env, cmd.Dir, cmd.Stderr = l.env, l.dir, l.stderr
	// Something the server started may keep its error output open.
	cmd.WaitDelay = time.Second
	p := &process{cmd: cmd, done: make(chan struct{})}
	if p.in, err = cmd.StdinPipe(); err != nil {
		return nil, err
	}
	if p.out, err = cmd.StdoutPipe(); err != nil {
		return nil, err
	}
	if p.group, err = startGroup(cmd); err != nil {
		return nil, err
	}
	return p, nil
}

// closeInput tells the server that no more messages come.
func (p *process) closeInput() { p.closing.Do(func() { p.in.Close() }) }

// kill ends the server and everything it started at once.
func (p *process) kill() {
	p.killing.Do(func() {
		p.group.kill()
		// Something that left the group could keep the output open for ever.
		p.out.Close()
	})
}

// stop closes the server's input and ends it if it does not end by itself.
func (p *process) stop() {
	p.closeInput()
	select {
	case <-p.done:
	case <-time.After(stopGrace):
		p.kill()
	}
}

// wait returns the exit code. Call it once, after reading all output.
func (p *process) wait() int {
	p.closeInput()
	timer := time.AfterFunc(stopGrace, p.kill)
	p.cmd.Wait()
	timer.Stop()
	// What the server started must not outlive it.
	p.kill()
	close(p.done)
	return p.cmd.ProcessState.ExitCode()
}

// lookPath finds a program with the PATH the server gets, and a relative path
// in the folder the server starts in.
func lookPath(name string, env []string, dir string) (string, error) {
	if strings.ContainsRune(name, '/') || strings.ContainsRune(name, filepath.Separator) {
		if dir != "" && !filepath.IsAbs(name) {
			name = filepath.Join(dir, name)
		}
	} else if path, ok := lookupEnv(env, "PATH"); ok && path != os.Getenv("PATH") {
		// The standard library only searches the PATH of this process.
		old := os.Getenv("PATH")
		os.Setenv("PATH", path)
		defer os.Setenv("PATH", old)
	}
	path, err := exec.LookPath(name)
	if err != nil {
		return "", err
	}
	return filepath.Abs(path)
}

// lookupEnv returns the last value of a variable, which is the one that counts.
func lookupEnv(env []string, name string) (string, bool) {
	for i := len(env) - 1; i >= 0; i-- {
		key, value, _ := strings.Cut(env[i], "=")
		if key == name || runtime.GOOS == "windows" && strings.EqualFold(key, name) {
			return value, true
		}
	}
	return "", false
}
