package guard

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func running(pid int) bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	var code uint32
	return windows.GetExitCodeProcess(h, &code) == nil && code == 259 // STILL_ACTIVE
}

// emptyGroup is a group that no process belongs to.
func emptyGroup(t testing.TB) group {
	t.Helper()
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { windows.CloseHandle(job) })
	return group{job}
}

// A client can end the guard without warning. The server must not stay.
func TestKilledGuardTakesTheServerAlong(t *testing.T) {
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
	if !running(server) || !running(child) {
		t.Fatal("the test server is not running")
	}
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

// npx is a batch file, and cmd.exe must not read its arguments as commands.
func TestBatchFileArguments(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "with space & more")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "args.txt")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	batch := filepath.Join(dir, "run.cmd")
	if err := os.WriteFile(batch, []byte("@\""+exe+"\" -test.run=TestPrintArguments -- %*\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MCPSTET_TEST_ARGS", out)
	args := []string{"plain", "with space", "a&b", "a|b", "<x>", "^caret", "!bang!", "", "(x)", `C:\end\`, "semi;colon,comma=", "$var"}
	p, err := start(launch{command: append([]string{batch}, args...)})
	if err != nil {
		t.Fatal(err)
	}
	p.wait()
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Split(string(data), "\n"); !slices.Equal(got, args) {
		t.Errorf("got  %q\nwant %q", got, args)
	}
	for _, bad := range []string{`a"b`, "%PATH%", "a\nb"} {
		if _, err := start(launch{command: []string{batch, "x", bad}}); err == nil || !strings.Contains(err.Error(), "argument 2") {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

func TestPrintArguments(t *testing.T) {
	out := os.Getenv("MCPSTET_TEST_ARGS")
	i := slices.Index(os.Args, "--")
	if out == "" || i < 0 {
		t.Skip("runs inside TestBatchFileArguments")
	}
	os.WriteFile(out, []byte(strings.Join(os.Args[i+1:], "\n")), 0o600)
}
