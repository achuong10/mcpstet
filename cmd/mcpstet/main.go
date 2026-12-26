// Command mcpstet shows what changed in an MCP server's tool list and
// instructions since a person last approved them.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/alx-chuong/mcpstet/internal/baseline"
	"github.com/alx-chuong/mcpstet/internal/catalog"
	"github.com/alx-chuong/mcpstet/internal/diff"
	"github.com/alx-chuong/mcpstet/internal/display"
	"github.com/alx-chuong/mcpstet/internal/page"
)

// Exit codes. CI must treat everything except exitOK as a failure.
const (
	exitOK       = 0
	exitChanged  = 1
	exitInvalid  = 2
	exitFailed   = 3
	exitDeclined = 4
)

// exportDocs explains how to save a server's tool list.
const exportDocs = "https://github.com/alx-chuong/mcpstet/blob/main/docs/EXPORT.md"

const usage = `mcpstet shows what changed in an MCP server's tool list and instructions
since you approved them. In a repository it compares saved lists. On your own
computer, mcpstet guard watches your apps' local servers while you work.

Usage:
  mcpstet demo
  mcpstet guard    on | status | review | off | agent
  mcpstet snapshot <export.json> --name <server> [--dir <project>]
  mcpstet verify   <export.json> --name <server> [--dir <project>] [--json]
  mcpstet diff     <export.json> --name <server> [--dir <project>] [--json]
  mcpstet approve  <export.json> --name <server> [--dir <project>]
  mcpstet --version

On your computer:
  demo       See how the guard works. Changes nothing.
  guard      Hold back tools that change until you approve them.
             Run mcpstet guard --help for its commands and options.

In a repository and in CI:
  snapshot   Record the first approved list. Asks for confirmation.
  verify     Check a list against the baseline. Prints tool names only.
  diff       Show every change in full.
  approve    Review the changes and replace the baseline. Asks for confirmation.

Options:
  --name     Server name that selects the baseline (required)
  --dir      Project folder that holds .mcpstet (default: current folder)
  --json     Print one JSON object on standard output (verify and diff)
  --terminal Review in the terminal, not in the browser (snapshot and approve)

verify and diff read standard input when the file is "-".
snapshot and approve open the review in your browser. Without one, over SSH or
with --terminal, it is in the terminal.
Colors are used in a terminal unless NO_COLOR is set.

The export:
  These commands never contact a server, so save its tool list first, with
  scripts/export.sh or scripts/export.ps1 from the MCPstet repository:
  ` + exportDocs + `

Exit codes:
  0  match, or the write is complete
  1  the tool list or instructions changed
  2  invalid arguments, export or baseline
  3  missing file, I/O failure, conflicting write or no terminal to confirm
  4  not approved, or the review was stopped
`

// firstUse is for somebody who does not know the commands yet.
const firstUse = `MCPstet holds back changes to your AI's tools until you approve them.

  mcpstet demo       See it work. Changes nothing
  mcpstet guard on   Protect the servers on this computer
  mcpstet --help     Everything else, including checks for CI
`

// failure is an error with an exit code.
type failure struct {
	code int
	err  error
}

func (f failure) Error() string { return f.err.Error() }
func (f failure) Unwrap() error { return f.err }

func invalid(err error) error  { return failure{exitInvalid, err} }
func failed(err error) error   { return failure{exitFailed, err} }
func declined(err error) error { return failure{exitDeclined, err} }

// app holds everything a command touches outside its arguments.
type app struct {
	stdin   io.Reader
	stdout  io.Writer
	stderr  io.Writer
	confirm confirmer
	// color and errColor are set when stdout and stderr take terminal colors.
	color, errColor bool
	// program finds the path that the settings of an app get. It is nil outside
	// of tests, which run from a temporary folder.
	program func() (string, error)
	// tab shows the reviews in the browser. It is nil if they are in the
	// terminal.
	tab *tab
	// askDelay is when a session asks npm the first time. It is zero outside of
	// tests.
	askDelay time.Duration
	// checkDelay is when a session first runs the AI check, or zero.
	checkDelay time.Duration
}

func main() {
	a := app{
		stdin:    os.Stdin,
		stdout:   os.Stdout,
		stderr:   os.Stderr,
		confirm:  newTerminal(os.Stdin, os.Stdout),
		color:    useColor(os.Stdout),
		errColor: useColor(os.Stderr),
		tab:      defaultTab(os.Getenv),
	}
	os.Exit(a.run(os.Args[1:]))
}

// useColor reports whether f is a terminal that shows colors, and the user
// has not turned them off.
func useColor(f *os.File) bool {
	if os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" || !term.IsTerminal(int(f.Fd())) {
		return false
	}
	return enableColor(f)
}

func (a app) run(args []string) int {
	code, err := a.command(args)
	if err != nil {
		a.tab.problem("There was a problem", err)
	}
	// Without a wait for the page, so that the text below comes at once.
	defer a.tab.close()
	if err == nil {
		return code
	}
	// Errors can quote untrusted tool data.
	fmt.Fprintf(a.stderr, "mcpstet: %s\n", display.Line(err.Error()))
	var f failure
	if errors.As(err, &f) {
		return f.code
	}
	return exitFailed
}

func (a app) command(args []string) (int, error) {
	if len(args) == 0 {
		// Not 0, or a CI step with a missing command would pass.
		io.WriteString(a.stderr, firstUse)
		return exitInvalid, nil
	}
	name, rest := args[0], args[1:]
	switch name {
	case "help", "-h", "-help", "--help":
		return a.print([]byte(usage), exitOK)
	case "version", "-v", "-version", "--version":
		return a.print([]byte("mcpstet "+version()+"\n"), exitOK)
	case "snapshot", "verify", "diff", "approve":
	case "demo":
		return a.demo(rest)
	case "guard":
		return a.guard(rest)
	case "mcp":
		return a.mcp(rest)
	default:
		return 0, invalid(fmt.Errorf("unknown command %q; run mcpstet --help", name))
	}

	in, err := parse(name, rest)
	if errors.Is(err, flag.ErrHelp) {
		return a.print([]byte(usage), exitOK)
	}
	if err != nil {
		return 0, invalid(err)
	}
	candidate, err := a.readExport(in.file)
	if err != nil {
		return 0, err
	}
	store, err := baseline.Open(in.dir)
	if err != nil {
		return 0, failed(pathError("project folder", in.dir, err))
	}
	defer store.Close()
	warnings := a.warnings(candidate)
	if in.terminal {
		a.tab = nil
	}

	switch name {
	case "snapshot":
		return a.snapshot(store, in, candidate, warnings)
	case "approve":
		return a.approve(store, in, candidate, warnings)
	}
	return a.compare(store, in, candidate, name == "diff")
}

// warnings prints what the reviewer should know about an export, and returns it
// for the page.
func (a app) warnings(candidate *catalog.Catalog) []display.Note {
	var notes []display.Note
	var b bytes.Buffer
	display.ExternalRefs(&b, candidate)
	for line := range strings.Lines(b.String()) {
		notes = append(notes, display.Note{Label: "Warning", Text: strings.TrimPrefix(strings.TrimSpace(line), "mcpstet: warning: ")})
		if a.errColor {
			line = display.Warn(strings.TrimSuffix(line, "\n")) + "\n"
		}
		io.WriteString(a.stderr, line)
	}
	return notes
}

// compare implements verify and diff.
func (a app) compare(store *baseline.Store, in input, candidate *catalog.Catalog, full bool) (int, error) {
	approved, _, err := load(store, in)
	if err != nil {
		return 0, err
	}
	c := display.Comparison{
		Server:          in.server,
		BaselineDigest:  approved.Digest(),
		CandidateDigest: candidate.Digest(),
		Result:          diff.Compare(approved, candidate),
		Candidate:       candidate,
	}
	var out []byte
	switch {
	case in.json:
		out, err = c.JSON(full)
	case full:
		out, err = c.Review()
	default:
		out, err = c.Summary()
	}
	if err != nil {
		return 0, invalid(err)
	}
	if in.json {
		code := exitOK
		if !c.Result.Match() {
			code = exitChanged
		}
		return a.print(out, code)
	}
	if c.Result.Match() {
		return a.report(out, exitOK)
	}
	code, err := a.report(out, exitChanged)
	if err == nil {
		a.nextSteps(in, full)
	}
	return code, err
}

// nextSteps tells the reader of a failed check what to run next.
func (a app) nextSteps(in input, full bool) {
	var b strings.Builder
	b.WriteString("\nNext:\n")
	if !full {
		fmt.Fprintf(&b, "  %s\n      shows every change\n", commandLine("diff", in))
	}
	if in.file == "-" {
		fmt.Fprintf(&b, "  save the export to a file, then run %s\n      to review and accept the changes\n", commandLine("approve", in))
	} else {
		fmt.Fprintf(&b, "  %s\n      reviews and accepts the changes\n", commandLine("approve", in))
	}
	text := b.String()
	if a.errColor {
		text = display.Dim(text)
	}
	io.WriteString(a.stderr, text)
}

func (a app) snapshot(store *baseline.Store, in input, candidate *catalog.Catalog, warnings []display.Note) (int, error) {
	exists := fmt.Errorf("%s already exists; to change it, run %s", baseline.Path(in.server), commandLine("approve", in))
	switch _, err := store.Read(in.server); {
	case err == nil:
		return 0, failed(exists)
	case !errors.Is(err, fs.ErrNotExist):
		return 0, failed(err)
	}
	data, err := baseline.Encode(in.server, candidate)
	if err != nil {
		return 0, invalid(err)
	}
	if err := a.confirm.ready(); err != nil {
		return 0, failed(err)
	}

	notes := []display.Note{digestNote(candidate)}
	if candidate.Instructions == nil && !candidate.HasServerResult {
		notes = append(notes, display.Note{Label: "Instructions", Text: "not in the export, so they will not be checked"})
	}
	review, err := display.NewReview(in.server, nil, candidate, notes...)
	if err != nil {
		return 0, invalid(err)
	}
	if err := a.ask(review, page.About{Command: page.Snapshot, Notes: warnings}); err != nil {
		if errors.Is(err, errDeclined) {
			a.tab.say("The tools of "+in.server+" were not saved", "Nothing was written.")
		}
		return 0, err
	}
	err = store.Create(in.server, data)
	if errors.Is(err, fs.ErrExist) {
		return 0, failed(exists)
	}
	if err != nil {
		return 0, failed(fmt.Errorf("baseline not written: %w", err))
	}
	a.tab.say("The tools of "+in.server+" are saved", "Commit "+display.Line(baselinePath(in))+", so that CI checks every later export against it.")
	return a.print([]byte("Wrote "+baselinePath(in)+"\nCommit it, so that CI checks every later export against it.\n"), exitOK)
}

func (a app) approve(store *baseline.Store, in input, candidate *catalog.Catalog, warnings []display.Note) (int, error) {
	approved, reviewed, err := load(store, in)
	if err != nil {
		return 0, err
	}
	if diff.Compare(approved, candidate).Match() {
		return a.print([]byte(in.server+": match, nothing to approve\n"), exitOK)
	}
	// Encode the list that is about to be shown. The file is not read again.
	data, err := baseline.Encode(in.server, candidate)
	if err != nil {
		return 0, invalid(err)
	}
	if err := a.confirm.ready(); err != nil {
		return 0, failed(err)
	}

	review, err := display.NewReview(in.server, approved, candidate, digestNote(candidate))
	if err != nil {
		return 0, invalid(err)
	}
	if err := a.ask(review, page.About{Command: page.Approve, Notes: warnings}); err != nil {
		if errors.Is(err, errDeclined) {
			a.tab.say("The approved list of "+in.server+" stays as it was", "Nothing was written. CI reports these changes until somebody approves them or the server is as before.")
		}
		return 0, err
	}
	if err := store.Replace(in.server, reviewed, data); err != nil {
		return 0, failed(fmt.Errorf("baseline not replaced: %w", err))
	}
	a.tab.say(in.server+" is approved", "Commit "+display.Line(baselinePath(in))+" together with the export, so that CI passes.")
	return a.print([]byte("Updated "+baselinePath(in)+"\nCommit it together with the export, so that CI passes.\n"), exitOK)
}

// digestNote lets the reader compare the list under review with the one in CI.
func digestNote(candidate *catalog.Catalog) display.Note {
	return display.Note{Label: display.NoteCandidate, Text: candidate.Digest(), Detail: true}
}

// load reads a baseline. It also returns it as it was in the file, so approve
// can tell if that changes during the review.
func load(store *baseline.Store, in input) (*catalog.Catalog, []byte, error) {
	server := in.server
	raw, err := store.Read(server)
	if errors.Is(err, fs.ErrNotExist) {
		create := commandLine("snapshot", in)
		if in.file == "-" {
			create = "save the export to a file and run " + create
		}
		return nil, nil, failed(fmt.Errorf("no baseline at %s yet; create it with %s", baseline.Path(server), create))
	}
	if errors.Is(err, baseline.ErrCorrupt) {
		return nil, nil, invalid(err)
	}
	if err != nil {
		return nil, nil, failed(err)
	}
	approved, err := baseline.Decode(server, raw)
	if err != nil {
		return nil, nil, invalid(fmt.Errorf("%s: %w", baseline.Path(server), err))
	}
	return approved, raw, nil
}

func (a app) readExport(path string) (*catalog.Catalog, error) {
	in, name := a.stdin, "standard input"
	if path != "-" {
		f, err := os.Open(path)
		if err != nil {
			return nil, failed(pathError("export", path, err))
		}
		defer f.Close()
		if info, err := f.Stat(); err == nil && info.IsDir() {
			return nil, failed(fmt.Errorf("%s is a folder, not an export file", path))
		}
		in, name = f, path
	}
	data, err := io.ReadAll(io.LimitReader(in, catalog.MaxExportBytes+1))
	if err != nil {
		return nil, failed(fmt.Errorf("cannot read %s: %w", name, err))
	}
	c, err := catalog.Parse(data)
	if err != nil {
		return nil, invalid(fmt.Errorf("%s: %w", name, err))
	}
	return c, nil
}

// pathError says what could not be opened, without the operating system's
// restatement of the path.
func pathError(what, path string, err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("cannot find the %s %s", what, path)
	}
	var pe *fs.PathError
	if errors.As(err, &pe) {
		err = pe.Err
	}
	return fmt.Errorf("cannot open the %s %s: %w", what, path, err)
}

// commandLine spells out a command for the same export and project, ready to
// paste into the shell the user typed the first one in.
func commandLine(command string, in input) string {
	file := in.file
	if file == "-" && !reads(command) {
		file = "<export.json>"
	} else {
		file = shellWord(file)
	}
	line := "mcpstet " + command + " " + file + " --name " + in.server
	if in.dir != "." {
		line += " --dir " + shellWord(in.dir)
	}
	// The path is the user's own, but it could still hold a line break.
	return display.Line(line)
}

// shellWord quotes a word for POSIX shells and PowerShell when it needs it.
func shellWord(s string) string {
	plain := s != ""
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./\\:", r)) {
			plain = false
			break
		}
	}
	switch {
	case plain:
		return s
	case !strings.Contains(s, "'"):
		return "'" + s + "'"
	}
	return `"` + s + `"`
}

// baselinePath is where the baseline of in is, as the user would type it.
func baselinePath(in input) string {
	if in.dir == "." {
		return baseline.Path(in.server)
	}
	return filepath.ToSlash(filepath.Join(in.dir, baseline.Path(in.server)))
}

// report prints review output, in color on a terminal.
func (a app) report(out []byte, code int) (int, error) {
	if a.color {
		out = display.Colorize(out)
	}
	return a.print(out, code)
}

func (a app) print(out []byte, code int) (int, error) {
	if _, err := a.stdout.Write(out); err != nil {
		return 0, failed(err)
	}
	return code, nil
}

func version() string {
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "(devel)"
}
