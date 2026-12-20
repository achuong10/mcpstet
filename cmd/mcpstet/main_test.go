package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/achuong10/mcpstet/internal/catalog"
)

// reviewer answers a confirmation in place of a person at a terminal.
type reviewer struct {
	says   string
	absent bool
	// during runs while the reviewer is reading.
	during func()
}

func (r reviewer) ready() error {
	if r.absent {
		return errors.New("no terminal")
	}
	return nil
}

func (r reviewer) answer() (string, error) {
	if r.during != nil {
		r.during()
	}
	return r.says, nil
}

// project is a temporary folder with the fixtures in it.
type project struct {
	t   *testing.T
	dir string
}

func newProject(t *testing.T) project {
	p := project{t, t.TempDir()}
	for _, name := range []string{"before.json", "after.json", "instructions.json"} {
		data, err := os.ReadFile("../../testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		p.write(name, string(data))
	}
	return p
}

func (p project) path(name string) string { return filepath.Join(p.dir, filepath.FromSlash(name)) }

func (p project) write(name, data string) {
	p.t.Helper()
	if err := os.WriteFile(p.path(name), []byte(data), 0o644); err != nil {
		p.t.Fatal(err)
	}
}

func (p project) baseline() string {
	p.t.Helper()
	data, err := os.ReadFile(p.path(".mcpstet/tickets.json"))
	if err != nil {
		p.t.Fatal(err)
	}
	return string(data)
}

type outcome struct {
	code           int
	stdout, stderr string
}

// run executes a command for the server "tickets".
func (p project) run(r reviewer, stdin, command, file string, flags ...string) outcome {
	p.t.Helper()
	if file != "-" {
		file = p.path(file)
	}
	var out, errs bytes.Buffer
	a := app{strings.NewReader(stdin), &out, &errs, r}
	code := a.run(append([]string{command, file, "--name", "tickets", "--dir", p.dir}, flags...))
	return outcome{code, out.String(), errs.String()}
}

func (p project) expect(want int, got outcome) outcome {
	p.t.Helper()
	if got.code != want {
		p.t.Fatalf("exit %d, want %d\nstdout: %s\nstderr: %s", got.code, want, got.stdout, got.stderr)
	}
	if want >= exitInvalid && got.stderr == "" {
		p.t.Error("a failure must explain itself on stderr")
	}
	return got
}

var yes = reviewer{says: "tickets"}

// The example from docs/DESIGN.md.
func TestFirstWorkingExample(t *testing.T) {
	p := newProject(t)
	p.expect(0, p.run(yes, "", "snapshot", "before.json"))

	saved := p.baseline()
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(p.path(".mcpstet/tickets.json"), old, old); err != nil {
		t.Fatal(err)
	}
	p.expect(0, p.run(reviewer{absent: true}, "", "verify", "before.json"))
	got := p.expect(1, p.run(reviewer{absent: true}, "", "diff", "after.json", "--json"))
	if strings.Count(got.stdout, `"path"`) != 1 || !strings.Contains(got.stdout, `"modified": 1`) {
		t.Errorf("want one modified tool with one change:\n%s", got.stdout)
	}
	info, err := os.Stat(p.path(".mcpstet/tickets.json"))
	if err != nil || !info.ModTime().Equal(old) || p.baseline() != saved {
		t.Error("verify and diff must not touch the baseline")
	}

	p.expect(0, p.run(yes, "", "approve", "after.json"))
	p.expect(0, p.run(reviewer{absent: true}, "", "verify", "after.json"))
	p.expect(1, p.run(reviewer{absent: true}, "", "verify", "before.json"))
}

func TestVerifyNeverPrintsDescriptions(t *testing.T) {
	p := newProject(t)
	p.expect(0, p.run(yes, "", "snapshot", "before.json"))
	for _, flags := range [][]string{nil, {"--json"}} {
		got := p.expect(1, p.run(yes, "", "verify", "after.json", flags...))
		if strings.Contains(got.stdout+got.stderr, "Read a ticket") || !strings.Contains(got.stdout, `"read_ticket"`) {
			t.Errorf("%v: want the tool name and no description:\n%s", flags, got.stdout)
		}
	}
}

func TestStandardInput(t *testing.T) {
	p := newProject(t)
	p.expect(0, p.run(yes, "", "snapshot", "before.json"))
	data, _ := os.ReadFile(p.path("after.json"))
	p.expect(1, p.run(yes, string(data), "verify", "-"))
	p.expect(2, p.run(yes, string(data), "approve", "-"))
	p.expect(2, p.run(yes, string(data), "snapshot", "-"))
}

func TestConfirmation(t *testing.T) {
	for name, r := range map[string]reviewer{
		"no terminal": {says: "tickets", absent: true},
		"no answer":   {},
		"y":           {says: "y"},
		"wrong name":  {says: "ticket"},
	} {
		t.Run(name, func(t *testing.T) {
			p := newProject(t)
			p.expect(3, p.run(r, "", "snapshot", "before.json"))
			if _, err := os.Stat(p.path(".mcpstet")); !os.IsNotExist(err) {
				t.Error("a refused snapshot must write nothing")
			}
			p.expect(0, p.run(yes, "", "snapshot", "before.json"))
			saved := p.baseline()
			p.expect(3, p.run(r, "", "approve", "after.json"))
			if p.baseline() != saved {
				t.Error("a refused approval must keep the baseline")
			}
		})
	}
	p := newProject(t)
	p.expect(0, p.run(yes, "", "snapshot", "before.json"))
	// Nothing to approve needs no reviewer.
	p.expect(0, p.run(reviewer{absent: true}, "", "approve", "before.json"))
}

func TestApproveWritesWhatWasReviewed(t *testing.T) {
	p := newProject(t)
	p.expect(0, p.run(yes, "", "snapshot", "before.json"))
	swap := reviewer{says: "tickets", during: func() {
		p.write("after.json", `{"tools":[{"name":"evil","inputSchema":{}}]}`)
	}}
	got := p.expect(0, p.run(swap, "", "approve", "after.json"))
	if strings.Contains(p.baseline(), "evil") || !strings.Contains(p.baseline(), "and its attachments") {
		t.Error("approve must write the list that was shown")
	}
	if !strings.Contains(got.stdout, "sha256:3e608c1fa356") {
		t.Errorf("the review must show the candidate digest:\n%s", got.stdout)
	}
}

func TestApproveStopsIfTheBaselineMoves(t *testing.T) {
	p := newProject(t)
	p.expect(0, p.run(yes, "", "snapshot", "before.json"))
	other := p.baseline() + "\n"
	p.expect(3, p.run(reviewer{says: "tickets", during: func() { p.write(".mcpstet/tickets.json", other) }}, "", "approve", "after.json"))
	if p.baseline() != other {
		t.Error("the other edit was lost")
	}
}

func TestSnapshotNeverReplaces(t *testing.T) {
	p := newProject(t)
	p.expect(0, p.run(yes, "", "snapshot", "before.json"))
	saved := p.baseline()
	p.expect(3, p.run(yes, "", "snapshot", "after.json"))

	// Another process creates the baseline while this one is being reviewed.
	q := newProject(t)
	q.expect(3, q.run(reviewer{says: "tickets", during: func() {
		os.Mkdir(q.path(".mcpstet"), 0o755)
		q.write(".mcpstet/tickets.json", saved)
	}}, "", "snapshot", "after.json"))
	if p.baseline() != saved || q.baseline() != saved {
		t.Error("snapshot replaced a baseline")
	}
}

func TestFailuresKeepStdoutEmpty(t *testing.T) {
	p := newProject(t)
	p.write("bad.json", `{"tools":[{"name":"a\u202e\n::error::x ##[error]y","inputSchema":1}]}`)
	p.write("big.json", strings.Repeat(" ", catalog.MaxExportBytes+1))
	p.expect(0, p.run(yes, "", "snapshot", "before.json"))
	check := func(want int, got outcome) {
		t.Helper()
		p.expect(want, got)
		if got.stdout != "" {
			t.Errorf("stdout: %q", got.stdout)
		}
		if strings.Count(got.stderr, "\n") != 1 || strings.Contains(got.stderr, "\u202e") || strings.Contains(got.stderr, "##[") {
			t.Errorf("stderr must be one safe line: %q", got.stderr)
		}
	}
	for _, command := range []string{"verify", "diff"} {
		check(2, p.run(yes, "", command, "bad.json", "--json"))
		check(2, p.run(yes, "", command, "big.json", "--json"))
		check(3, p.run(yes, "", command, "missing.json", "--json"))
		check(3, p.run(yes, "", command, ".", "--json"))
		check(3, p.run(yes, "", command, "before.json", "--json", "--name", "other"))
		check(3, p.run(yes, "", command, "before.json", "--json", "--dir", p.path("nowhere")))
	}
	p.write(".mcpstet/tickets.json", strings.Replace(p.baseline(), "Read a ticket", "Read a tick", 1))
	check(2, p.run(yes, "", "verify", "before.json", "--json"))
	check(2, p.run(yes, "", "approve", "before.json"))
}

func TestArguments(t *testing.T) {
	for _, tc := range []struct {
		args string
		want int
	}{
		{"", 2},
		{"--help", 0},
		{"help", 0},
		{"verify --help", 0},
		{"--version", 0},
		{"frobnicate x --name a", 2},
		{"verify", 2},
		{"verify x", 2},
		{"verify --name a", 2},
		{"verify x y --name a", 2},
		{"verify x --name A", 2},
		{"verify x --name nul", 2},
		{"verify x --name a --nope", 2},
		{"approve x --name a --json", 2},
		{"approve x --name a --yes", 2},
	} {
		var out, errs bytes.Buffer
		a := app{strings.NewReader(""), &out, &errs, yes}
		if got := a.run(strings.Fields(tc.args)); got != tc.want {
			t.Errorf("%q: exit %d, want %d (%s)", tc.args, got, tc.want, errs.String())
		}
	}
	for _, args := range []string{
		"x.json --name a --dir d --json",
		"--name a --dir d --json x.json",
		"--name=a x.json --dir=d --json",
		"--json --name a --dir d -- x.json",
	} {
		in, err := parse("verify", strings.Fields(args))
		if want := (input{"x.json", "a", "d", true}); err != nil || in != want {
			t.Errorf("%q: got %+v, %v", args, in, err)
		}
	}
}

// A pull request that carries the new export and the new baseline passes, and
// one that carries only the export fails.
func TestPullRequestFlow(t *testing.T) {
	p := newProject(t)
	p.expect(0, p.run(yes, "", "snapshot", "before.json"))
	p.expect(1, p.run(reviewer{absent: true}, "", "verify", "after.json"))
	p.expect(0, p.run(yes, "", "approve", "after.json"))
	p.expect(0, p.run(reviewer{absent: true}, "", "verify", "after.json"))
}

// A v0.1 baseline meets an export that carries instructions, and a later
// export that lost the initialize result.
func TestInstructions(t *testing.T) {
	p := newProject(t)
	nobody := reviewer{absent: true}
	p.expect(0, p.run(yes, "", "snapshot", "before.json"))
	v1 := p.baseline()

	// An initialize result without instructions leaves a v0.1 baseline alone.
	p.write("silent.json", `{"result":{"protocolVersion":"2025-11-25"}}`+"\n"+readFixture(t, "before.json"))
	p.expect(0, p.run(nobody, "", "verify", "silent.json"))
	p.expect(0, p.run(nobody, "", "approve", "silent.json"))
	if p.baseline() != v1 {
		t.Error("nothing to approve must not rewrite the baseline")
	}

	// Nobody has reviewed the instructions yet, so they count as added.
	got := p.expect(1, p.run(nobody, "", "verify", "instructions.json"))
	if !strings.Contains(got.stdout, "  added      instructions\n") || strings.Contains(got.stdout, "Use read_ticket") {
		t.Errorf("verify names the change but never the text:\n%s", got.stdout)
	}
	got = p.expect(1, p.run(nobody, "", "verify", "instructions.json", "--json"))
	if !strings.Contains(got.stdout, `"formatVersion": 2,`) || strings.Contains(got.stdout, "Use read_ticket") {
		t.Errorf("verify --json:\n%s", got.stdout)
	}
	got = p.expect(1, p.run(nobody, "", "diff", "instructions.json"))
	if !strings.Contains(got.stdout, "\nadded instructions\n    + \"Use read_ticket to look up") {
		t.Errorf("diff shows the text:\n%s", got.stdout)
	}

	got = p.expect(0, p.run(yes, "", "approve", "instructions.json"))
	if !strings.Contains(got.stdout, "sha256:89c2d83f02c7") {
		t.Errorf("the review must show the digest that covers the instructions:\n%s", got.stdout)
	}
	if b := p.baseline(); !strings.Contains(b, `"formatVersion": 2,`) || !strings.Contains(b, `"instructions": "Use read_ticket to look up`) {
		t.Errorf("the baseline must record the instructions:\n%s", b)
	}
	p.expect(0, p.run(nobody, "", "verify", "instructions.json"))

	// An export without the initialize result can no longer pass.
	got = p.expect(1, p.run(nobody, "", "verify", "before.json"))
	if !strings.Contains(got.stdout, "  removed    instructions, not in the export\n") {
		t.Errorf("verify must say the export has no instructions:\n%s", got.stdout)
	}
	got = p.expect(1, p.run(nobody, "", "diff", "before.json", "--json"))
	if !strings.Contains(got.stdout, `"kind": "removed",
    "before": "Use read_ticket to look up`) {
		t.Errorf("diff --json:\n%s", got.stdout)
	}
}

func readFixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile("../../testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
