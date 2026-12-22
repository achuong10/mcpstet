package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/achuong10/mcpstet/internal/catalog"
	"github.com/achuong10/mcpstet/internal/display"
)

// reviewer answers every question in the same way, in place of a person at a
// terminal of 80 by 24. One who says nothing closes the input.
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

func (r reviewer) show(w io.Writer, review display.Printout, _ func([]byte) []byte) error {
	_, err := w.Write(append(review.Body, review.Summary...))
	return err
}

func (r reviewer) answer() (string, error) {
	if r.during != nil {
		r.during()
	}
	if r.says == "" {
		return "", io.EOF
	}
	return r.says, nil
}

func (r reviewer) begin() {}

func (r reviewer) size() (width, height int) { return 80, 24 }

func (r reviewer) discard() error { return nil }

func (r reviewer) stopped() <-chan os.Signal { return nil }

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
	a := app{stdin: strings.NewReader(stdin), stdout: &out, stderr: &errs, confirm: r}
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
	for name, tc := range map[string]struct {
		r    reviewer
		code int
	}{
		"no terminal": {reviewer{says: "tickets", absent: true}, 3},
		"no answer":   {reviewer{}, 4},
		"y":           {reviewer{says: "y"}, 4},
		"wrong name":  {reviewer{says: "ticket"}, 4},
	} {
		t.Run(name, func(t *testing.T) {
			p := newProject(t)
			r := tc.r
			p.expect(tc.code, p.run(r, "", "snapshot", "before.json"))
			if _, err := os.Stat(p.path(".mcpstet")); !os.IsNotExist(err) {
				t.Error("a refused snapshot must write nothing")
			}
			p.expect(0, p.run(yes, "", "snapshot", "before.json"))
			saved := p.baseline()
			p.expect(tc.code, p.run(r, "", "approve", "after.json"))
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
		{"version", 0},
		{"-v", 0},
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
		a := app{stdin: strings.NewReader(""), stdout: &out, stderr: &errs, confirm: yes}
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
    "notInExport": true,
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

func TestNextSteps(t *testing.T) {
	p := newProject(t)
	p.expect(0, p.run(yes, "", "snapshot", "before.json"))
	nobody := reviewer{absent: true}
	got := p.expect(1, p.run(nobody, "", "verify", "after.json"))
	// The temporary folder may need quotes, as RUNNER~1 does in CI.
	after := shellWord(p.path("after.json"))
	for _, want := range []string{
		"\nNext:\n  mcpstet diff " + after, "      shows every change\n",
		"  mcpstet approve " + after, "reviews and accepts the changes\n",
	} {
		if !strings.Contains(got.stderr, want) {
			t.Errorf("missing %q in\n%s", want, got.stderr)
		}
	}
	if strings.Contains(got.stdout, "Next:") {
		t.Error("hints belong on stderr")
	}
	got = p.expect(1, p.run(nobody, "", "diff", "after.json"))
	if strings.Contains(got.stderr, "mcpstet diff") || !strings.Contains(got.stderr, "mcpstet approve") {
		t.Errorf("diff only needs the approve hint:\n%s", got.stderr)
	}
	data, _ := os.ReadFile(p.path("after.json"))
	got = p.expect(1, p.run(nobody, string(data), "verify", "-"))
	if !strings.Contains(got.stderr, "mcpstet diff - --name") || !strings.Contains(got.stderr, "save the export to a file, then run mcpstet approve <export.json>") {
		t.Errorf("standard input:\n%s", got.stderr)
	}
	for _, flags := range [][]string{{"--json"}, nil} {
		file := "after.json"
		if flags == nil {
			file = "before.json"
		}
		if got := p.expect(map[bool]int{true: 1, false: 0}[flags != nil], p.run(nobody, "", "verify", file, flags...)); got.stderr != "" {
			t.Errorf("%v %s: want no hints, got\n%s", flags, file, got.stderr)
		}
	}
}

func TestMissingBaselineSaysHowToCreateIt(t *testing.T) {
	p := newProject(t)
	got := p.expect(3, p.run(reviewer{absent: true}, "", "verify", "before.json"))
	want := "no baseline at .mcpstet/tickets.json yet; create it with mcpstet snapshot " + shellWord(p.path("before.json")) + " --name tickets --dir " + shellWord(p.dir)
	if !strings.Contains(got.stderr, want) {
		t.Errorf("got %s\nwant %s", got.stderr, want)
	}
}

func TestWritesSayWhatToCommit(t *testing.T) {
	p := newProject(t)
	got := p.expect(0, p.run(yes, "", "snapshot", "before.json"))
	if !strings.HasSuffix(got.stdout, "Wrote "+filepath.ToSlash(p.path(".mcpstet/tickets.json"))+"\nCommit it, so that CI checks every later export against it.\n") {
		t.Errorf("snapshot:\n%s", got.stdout)
	}
	got = p.expect(0, p.run(yes, "", "approve", "after.json"))
	if !strings.Contains(got.stdout, "\nType tickets to approve this list: Updated ") || !strings.HasSuffix(got.stdout, "\nCommit it together with the export, so that CI passes.\n") {
		t.Errorf("approve:\n%s", got.stdout)
	}
	got = p.expect(3, p.run(yes, "", "snapshot", "after.json"))
	if !strings.Contains(got.stderr, "already exists; to change it, run mcpstet approve") {
		t.Errorf("a second snapshot points to approve:\n%s", got.stderr)
	}
}

func TestDeclineSaysWhy(t *testing.T) {
	p := newProject(t)
	got := p.expect(4, p.run(reviewer{says: "Tickets"}, "", "snapshot", "before.json"))
	if strings.Count(got.stdout, `No item or command "Tickets".`) != 3 || !strings.Contains(got.stderr, "mcpstet: not approved; nothing was written\n") {
		t.Errorf("got %s%s", got.stdout, got.stderr)
	}
	got = p.expect(4, p.run(reviewer{}, "", "snapshot", "before.json"))
	if !strings.Contains(got.stderr, "mcpstet: the review was stopped; nothing was written\n") {
		t.Errorf("got %s", got.stderr)
	}
}

func TestErrorMessages(t *testing.T) {
	p := newProject(t)
	p.write("empty.json", "")
	p.write("log.json", "Listening on stdio\n{}")
	nobody := reviewer{absent: true}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"verify", "x.json", "--name", "a", "--josn"}, "unknown option --josn; did you mean --json?"},
		{[]string{"snapshot", "x.json", "--name", "a", "--json"}, "--json works only with verify, diff and guard status"},
		{[]string{"approve", "x.json", "--name", "a", "--yes"}, "--yes does not exist: approve always asks a person to confirm"},
		{[]string{"verify", "x.json", "--name", "a", "--frob"}, "unknown option --frob; run mcpstet --help"},
		{[]string{"verify", "x.json", "--name"}, "--name needs a value"},
		{[]string{"verify", "x.json", "--name", "a", "--json=maybe"}, "--json takes no value"},
		{[]string{"verify", "x.json", "--name", "Tickets"}, "try --name tickets"},
		{[]string{"verify", "--name", "a"}, "verify needs an export file: mcpstet verify <export.json> --name <server>"},
		{[]string{"verify", p.path("missing.json"), "--name", "a"}, "cannot find the export " + p.path("missing.json")},
		{[]string{"verify", p.dir, "--name", "a"}, p.dir + " is a folder, not an export file"},
		{[]string{"verify", p.path("empty.json"), "--name", "a"}, p.path("empty.json") + ": the export is empty"},
		{[]string{"verify", p.path("log.json"), "--name", "a"}, `: the export is not JSON; it starts with "Listening on stdio"`},
		{[]string{"verify", "-", "--name", "a"}, "standard input: the export is empty"},
		{[]string{"verify", p.path("before.json"), "--name", "a", "--dir", p.path("nowhere")}, "cannot find the project folder " + p.path("nowhere")},
	} {
		var out, errs bytes.Buffer
		a := app{stdin: strings.NewReader(""), stdout: &out, stderr: &errs, confirm: nobody}
		a.run(tc.args)
		if !strings.Contains(errs.String(), display.Line(tc.want)) || strings.Count(errs.String(), "\n") != 1 {
			t.Errorf("%q: got %s, want %s", tc.args, errs.String(), tc.want)
		}
	}
}

func TestShellWord(t *testing.T) {
	for in, want := range map[string]string{
		"export.json":       "export.json",
		`C:\mcp\tools.json`: `C:\mcp\tools.json`,
		"my export.json":    "'my export.json'",
		"it's.json":         `"it's.json"`,
		"":                  "''",
	} {
		if got := shellWord(in); got != want {
			t.Errorf("shellWord(%q) = %s, want %s", in, got, want)
		}
	}
}

// screen numbers lines, so a test can see which ones were written.
func numbered(n int) []byte {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "line %d\n", i)
	}
	return []byte(b.String())
}

func TestPage(t *testing.T) {
	review := display.Printout{Body: numbered(25), Summary: []byte("\nSummary\n  tools  1\n")}
	answers := func(says ...string) func() (string, error) {
		return func() (string, error) {
			if len(says) == 0 {
				return "", io.EOF
			}
			next := says[0]
			says = says[1:]
			return next, nil
		}
	}

	// It fits: everything at once, no questions.
	var b bytes.Buffer
	if err := page(&b, review, nil, 80, 40, answers()); err != nil || b.String() != string(review.Body)+string(review.Summary) {
		t.Errorf("fits: %v\n%s", err, b.String())
	}

	// Ten rows: nine lines, then a question, and so on to the end.
	b.Reset()
	if err := page(&b, review, nil, 80, 10, answers("", "", "")); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	for _, want := range []string{
		"line 9\n-- line 9 of 28: Enter for more, q to skip to the summary --line 10\n",
		"line 18\n-- line 18 of 28: Enter for more, q to skip to the summary --line 19\n",
		"line 25\n-- line 25 of 28: Enter for more --\nSummary\n  tools  1\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}

	// q skips to the summary, which is always shown.
	b.Reset()
	if err := page(&b, review, nil, 80, 10, answers("q")); err != nil {
		t.Fatal(err)
	}
	if out := b.String(); !strings.Contains(out, "--  [lines 10 to 25 of the review skipped]\n\nSummary\n  tools  1\n") || strings.Contains(out, "line 10\n") {
		t.Errorf("skip:\n%s", out)
	}

	// Closed input stops the review and ends the prompt line.
	b.Reset()
	if err := page(&b, review, nil, 80, 10, answers()); !errors.Is(err, io.ErrUnexpectedEOF) || !strings.HasSuffix(b.String(), "summary --\n") {
		t.Errorf("closed input: got %v\n%q", err, b.String())
	}

	// In color, Enter removes the prompt from the line above. Closed input
	// or Ctrl+C left the cursor on the prompt line, so it is cleared there,
	// and the review line above it stays.
	b.Reset()
	same := func(text []byte) []byte { return text }
	stopped := func() func() (string, error) {
		calls := 0
		return func() (string, error) {
			if calls++; calls == 1 {
				return "", nil
			}
			return "", errInterrupted
		}
	}
	if err := page(&b, review, same, 80, 10, stopped()); !errors.Is(err, errInterrupted) {
		t.Errorf("interrupted: got %v", err)
	}
	out = b.String()
	if !strings.Contains(out, "summary --\x1b[0m\x1b[1A\x1b[2K\rline 10\n") || !strings.HasSuffix(out, "line 18\n\x1b[2m-- line 18 of 28: Enter for more, q to skip to the summary --\x1b[0m\r\x1b[2K") {
		t.Errorf("interrupted in color:\n%q", out)
	}

	// Long lines take more than one row.
	b.Reset()
	wide := display.Printout{Body: []byte(strings.Repeat(strings.Repeat("x", 100)+"\n", 6)), Summary: []byte("s\n")}
	if err := page(&b, wide, nil, 40, 10, answers("", "")); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(b.String(), strings.Repeat(strings.Repeat("x", 100)+"\n", 3)+"-- line 3 of 7") {
		t.Errorf("wide lines:\n%s", b.String())
	}
}
