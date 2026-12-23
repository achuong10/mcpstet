package guard

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// install copies the test program into a new folder, as mcpstet.
func install(t *testing.T, folder string) string {
	t.Helper()
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	in, err := os.Open(exe)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	name := "mcpstet"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	file := filepath.Join(folder, name)
	out, err := os.OpenFile(file, os.O_CREATE|os.O_WRONLY, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	return file
}

// link makes a link to a folder. On Windows it is a junction, which needs no
// special rights.
func link(t *testing.T, folder, to string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", folder, to).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return
	}
	if err := os.Symlink(to, folder); err != nil {
		t.Fatal(err)
	}
}

func remove(t *testing.T, path string) {
	t.Helper()
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
}

func starts(file string) bool { return exec.Command(file, "-test.run=^$").Run() == nil }

func TestProgramOutlivesAnUpdate(t *testing.T) {
	home := t.TempDir()
	first := install(t, filepath.Join(home, "versions", "1"))
	current := filepath.Join(home, "current")
	link(t, current, filepath.Dir(first))

	for _, running := range []string{first, filepath.Join(current, filepath.Base(first))} {
		got, err := program(running, filepath.Join(home, "nothing")+string(filepath.ListSeparator)+current, nil)
		if want := filepath.Join(current, filepath.Base(first)); err != nil || got != want {
			t.Fatalf("started as %s: got %s, %v, want %s", running, got, err, want)
		}
	}

	// A package manager puts the next version somewhere else and deletes this one.
	next := install(t, filepath.Join(home, "versions", "2"))
	if err := os.Remove(current); err != nil {
		t.Fatal(err)
	}
	link(t, current, filepath.Dir(next))
	remove(t, filepath.Dir(first))
	if starts(first) {
		t.Error("the old version still starts, so this test shows nothing")
	}
	if got := filepath.Join(current, filepath.Base(first)); !starts(got) {
		t.Errorf("%s does not start", got)
	}
}

func TestAnotherProgramOnThePath(t *testing.T) {
	home := t.TempDir()
	running, other := install(t, filepath.Join(home, "a")), install(t, filepath.Join(home, "b"))
	both := filepath.Dir(other) + string(filepath.ListSeparator) + filepath.Dir(running)
	for _, path := range []string{both, filepath.Dir(other), "", filepath.Join(home, "nothing")} {
		if got, err := program(running, path, nil); err != nil || got != running {
			t.Errorf("PATH %q: got %s, %v, want %s", path, got, err, running)
		}
	}
	// A folder that depends on where the shell is becomes a full path.
	t.Chdir(home)
	if got, err := program(running, "a", nil); err != nil || !filepath.IsAbs(got) || !sameFile(got, running) {
		t.Errorf("got %s, %v", got, err)
	}
}

func TestTemporaryProgram(t *testing.T) {
	home := t.TempDir()
	temporary, tools := filepath.Join(home, "temp"), filepath.Join(home, "tools")
	inTemp := install(t, filepath.Join(temporary, "unpacked"))
	kept, near := install(t, tools), install(t, filepath.Join(home, "temporary"))
	toTemp, toTools := filepath.Join(home, "link"), filepath.Join(home, "temp-link")
	link(t, toTemp, filepath.Dir(inTemp))
	link(t, toTools, temporary)
	shortLived := filepath.Join(temporary, "bin")
	link(t, shortLived, tools)
	for _, tc := range []struct {
		name, running, path, folder string
		refused                     bool
	}{
		{"in it", inTemp, "", temporary, true},
		{"in it, and on the PATH", inTemp, filepath.Dir(inTemp), temporary, true},
		{"behind a link", filepath.Join(toTemp, filepath.Base(inTemp)), "", temporary, runtime.GOOS != "windows"},
		{"behind a link on the PATH", inTemp, toTemp, temporary, true},
		{"the link on the PATH is in it", kept, shortLived, temporary, true},
		{"the folder is a link", inTemp, "", toTools, true},
		{"next to it", near, "", temporary, false},
		{"elsewhere", kept, tools, temporary, false},
	} {
		_, err := program(tc.running, tc.path, []string{filepath.Join(home, "nothing"), tc.folder})
		if errors.Is(err, ErrTemporary) != tc.refused || err != nil && !tc.refused {
			t.Errorf("%s: got %v", tc.name, err)
		}
	}

	// Go keeps this program in the real folder for temporary files.
	if _, err := Program(); !errors.Is(err, ErrTemporary) {
		t.Errorf("got %v for a program that go test made", err)
	}
}
