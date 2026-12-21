//go:build !windows

package guard

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func running(pid int) bool { return syscall.Kill(pid, 0) == nil }

// emptyGroup is a group that no process belongs to.
func emptyGroup(t testing.TB) group {
	t.Helper()
	// Larger than any process id.
	return group{1 << 30}
}

// A client that gets no answer to its signal kills the guard soon after. The
// server must have had the signal by then.
func TestSignalReachesTheServer(t *testing.T) {
	home(t)
	approve(t, "")
	pids := filepath.Join(t.TempDir(), "pids")
	command := play(t, scenario{Stubborn: true, PIDs: pids})
	proxy := exec.Command(command[0], "proxy")
	in, err := proxy.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	if err := proxy.Start(); err != nil {
		t.Fatal(err)
	}
	var server, child int
	for range 100 {
		data, _ := os.ReadFile(pids)
		if n, _ := fmt.Sscan(string(data), &server, &child); n == 2 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if server == 0 || !running(server) || !running(child) {
		proxy.Process.Kill()
		proxy.Wait()
		t.Fatal("the test server is not running")
	}
	proxy.Process.Signal(syscall.SIGTERM)
	time.Sleep(500 * time.Millisecond)
	proxy.Process.Kill()
	proxy.Wait()
	for range 40 {
		if !running(server) && !running(child) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Error("a process is still running")
}
