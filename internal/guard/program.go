package guard

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// ErrTemporary means that the program is somewhere that is emptied now and
// then, so an app could not start it for long.
var ErrTemporary = errors.New("Install mcpstet first. This copy is in a temporary folder and would disappear.")

// Program returns the path of this program to write into the settings of an
// app. Package managers put each version in a folder of its own and delete the
// old one, so if the PATH leads to this program, it is the path from there.
func Program() (string, error) {
	running, err := os.Executable()
	if err != nil {
		return "", err
	}
	temporary := []string{os.TempDir()}
	if runtime.GOOS != "windows" {
		// On macOS, os.TempDir is another folder.
		temporary = append(temporary, "/tmp", "/var/tmp")
	}
	return program(running, os.Getenv("PATH"), temporary)
}

func program(running, path string, temporary []string) (string, error) {
	file := running
	if found := onPath(path); found != "" && sameFile(found, running) {
		file = found
	}
	file, err := filepath.Abs(file)
	if err != nil {
		return "", err
	}
	for _, folder := range temporary {
		// A link that stays is no use once the program behind it is gone.
		if inside(folder, file) || inside(folder, running) {
			return "", ErrTemporary
		}
	}
	return file, nil
}

// onPath returns the first mcpstet on the PATH, or "". Unlike exec.LookPath it
// does not look in the current folder first on Windows.
func onPath(path string) string {
	for _, folder := range filepath.SplitList(path) {
		folder, err := filepath.Abs(folder)
		if err != nil {
			continue
		}
		if file, err := exec.LookPath(filepath.Join(folder, "mcpstet")); err == nil {
			return file
		}
	}
	return ""
}

func sameFile(a, b string) bool {
	x, err := os.Stat(a)
	if err != nil {
		return false
	}
	y, err := os.Stat(b)
	return err == nil && os.SameFile(x, y)
}

// inside reports whether file is below folder, as written or after links are
// followed. On Windows a junction to a folder further down is not followed.
func inside(folder, file string) bool {
	top, err := os.Stat(folder)
	if err != nil {
		return false
	}
	paths := []string{file}
	if real, err := filepath.EvalSymlinks(file); err == nil {
		paths = append(paths, real)
	}
	for _, path := range paths {
		for up := filepath.Dir(path); ; up = filepath.Dir(up) {
			// Comparing the folders themselves also covers short names and the
			// case of letters on Windows.
			if info, err := os.Stat(up); err == nil && os.SameFile(info, top) {
				return true
			}
			if up == filepath.Dir(up) {
				break
			}
		}
	}
	return false
}
