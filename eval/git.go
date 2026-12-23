package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// gitBatch is how many changes one run of git compares.
const gitBatch = 200

// pair is one tool list before and after, as indented JSON.
type pair struct{ before, after []byte }

// gitRows returns how many rows "git diff --no-index" prints for each pair.
func gitRows(pairs []pair) ([]int, error) {
	folder, err := os.MkdirTemp("", "mcpstet-eval-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(folder)
	for _, side := range []string{"a", "b"} {
		if err := os.Mkdir(filepath.Join(folder, side), 0o700); err != nil {
			return nil, err
		}
	}
	for i, p := range pairs {
		if p.before == nil {
			continue
		}
		name := strconv.Itoa(i) + ".json"
		if err := os.WriteFile(filepath.Join(folder, "a", name), p.before, 0o600); err != nil {
			return nil, err
		}
		if err := os.WriteFile(filepath.Join(folder, "b", name), p.after, 0o600); err != nil {
			return nil, err
		}
	}
	cmd := exec.Command("git", "-c", "core.quotePath=true", "diff", "--no-index", "--no-ext-diff", "--no-textconv", "--no-color",
		"--no-renames", "--text", "--diff-algorithm=myers", "--unified=3", "--src-prefix=", "--dst-prefix=", "a", "b")
	cmd.Dir = folder
	// The settings of this computer must not change the result.
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_DIR="+filepath.Join(folder, "none"))
	var errs bytes.Buffer
	cmd.Stderr = &errs
	out, err := cmd.Output()
	// It exits 1 when there are differences.
	if exit, ok := errors.AsType[*exec.ExitError](err); err != nil && (!ok || exit.ExitCode() != 1) {
		return nil, fmt.Errorf("git diff: %w: %s", err, bytes.TrimSpace(errs.Bytes()))
	}

	const start = "diff --git a/"
	counts := make([]int, len(pairs))
	at := -1
	for line := range bytes.Lines(out) {
		// Lines of the files start with " ", "+", "-" or "\".
		if rest, ok := strings.CutPrefix(string(line), start); ok {
			name, _, _ := strings.Cut(rest, ".json")
			if at, err = strconv.Atoi(name); err != nil || at >= len(counts) {
				return nil, fmt.Errorf("git diff printed %q", line)
			}
		}
		if at < 0 {
			return nil, fmt.Errorf("git diff printed %q", line)
		}
		counts[at] += rows(line)
	}
	return counts, nil
}
