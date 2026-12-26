package main

import (
	"bytes"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alx-chuong/mcpstet/internal/display"
)

// playDemo runs the demo in an empty home folder and fails if a file is there
// afterwards.
func playDemo(t *testing.T, confirm confirmer, args ...string) outcome {
	t.Helper()
	home := t.TempDir()
	for _, name := range []string{"HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME"} {
		t.Setenv(name, home)
	}
	t.Chdir(home)
	var out, errs bytes.Buffer
	a := app{stdin: strings.NewReader(""), stdout: &out, stderr: &errs, confirm: confirm}
	code := a.run(append([]string{"demo"}, args...))
	filepath.WalkDir(home, func(path string, _ fs.DirEntry, err error) error {
		if path != home {
			t.Errorf("the demo made %s (%v)", path, err)
		}
		return nil
	})
	return outcome{code, out.String(), errs.String()}
}

// stopper presses Ctrl+C after its answers.
type stopper struct{ typist }

func (s *stopper) answer() (string, error) {
	if len(s.answers) == 0 {
		return "", errInterrupted
	}
	return s.typist.answer()
}

func TestDemo(t *testing.T) {
	const approved, refused, left = "You approved the change.", "You did not approve.", "You left the demo. Nothing was changed."
	for name, tc := range map[string]struct {
		confirm confirmer
		want    []string
		not     []string
	}{
		"approved":             {&typist{answers: []string{"", "", "", "", "1", "", "tickets"}}, []string{approved, protectYourOwn, "Item 1 of 1: changed"}, []string{refused, left}},
		"refused":              {&typist{answers: []string{"", "", "", "", "q"}}, []string{refused, protectYourOwn}, []string{approved, "Item 1"}},
		"not opened":           {&typist{answers: []string{"", "", "", "", "tickets", "q"}}, []string{"Open [1] first. It has a dangerous finding.", refused}, []string{approved}},
		"left at first":        {&typist{answers: []string{"q"}}, []string{left}, []string{"2. The server"}},
		"Ctrl+C in the story":  {&stopper{typist{answers: []string{"", ""}}}, []string{"3. Without a guard", left}, []string{"4. With"}},
		"Ctrl+C in the review": {&stopper{typist{answers: []string{"", "", "", ""}}}, []string{refused, protectYourOwn}, []string{approved}},
		"end of input":         {&typist{answers: []string{"", "", "", ""}}, []string{refused}, []string{approved}},
		"no terminal":          {reviewer{absent: true}, []string{"1. You approved this", "5. You decide", "Item 1 of 1: changed", "DANGER: 1 finding.", protectYourOwn}, []string{"Type ", "Press Enter", approved, refused, left}},
	} {
		t.Run(name, func(t *testing.T) {
			got := playDemo(t, tc.confirm)
			if got.code != exitOK || got.stderr != "" {
				t.Errorf("exit %d, %s", got.code, got.stderr)
			}
			for _, text := range tc.want {
				if !strings.Contains(got.stdout, text) {
					t.Errorf("no %q in\n%s", text, got.stdout)
				}
			}
			for _, text := range tc.not {
				if strings.Contains(got.stdout, text) {
					t.Errorf("%q in\n%s", text, got.stdout)
				}
			}
			for row := range strings.Lines(got.stdout) {
				if len(row) > 81 && !strings.Contains(row, "Press Enter") {
					t.Errorf("%d columns: %s", len(row)-1, row)
				}
			}
			if !strings.HasPrefix(got.stdout, "This demo is about a made-up server") {
				t.Error("the first line must say that the server is made up")
			}
		})
	}
	for _, args := range [][]string{{"x"}, {"--json"}, {"--help"}} {
		if got := playDemo(t, reviewer{}, args...); got.code != exitInvalid || got.stdout != "" || !strings.Contains(got.stderr, "takes no options") {
			t.Errorf("%q: %+v", args, got)
		}
	}
}

// Colors change nothing else.
func TestDemoColors(t *testing.T) {
	var out bytes.Buffer
	a := app{stdout: &out, stderr: &out, color: true, confirm: reviewer{absent: true}}
	if code := a.run([]string{"demo"}); code != exitOK {
		t.Fatal(code)
	}
	if got := out.String(); !strings.Contains(got, strings.TrimSuffix(string(display.Colorize([]byte("2. The server changes it\n"))), "\n")) {
		t.Errorf("headings are not bold:\n%q", got)
	}
}

func TestFirstUse(t *testing.T) {
	for _, confirm := range []confirmer{reviewer{}, reviewer{absent: true}} {
		var out, errs bytes.Buffer
		a := app{stdout: &out, stderr: &errs, confirm: confirm}
		if code := a.run(nil); code != exitInvalid || out.Len() > 0 || errs.String() != `MCPstet holds back changes to your AI's tools until you approve them.

  mcpstet demo       See it work. Changes nothing
  mcpstet guard on   Protect the servers on this computer
  mcpstet --help     Everything else, including checks for CI
` {
			t.Errorf("exit %d, %q, %q", code, out.String(), errs.String())
		}
	}
	demo, guard, snapshot := strings.Index(usage, "\n  demo "), strings.Index(usage, "\n  guard "), strings.Index(usage, "\n  snapshot ")
	if demo < 0 || demo > guard || guard > snapshot {
		t.Error("--help must list demo and guard first")
	}
}
