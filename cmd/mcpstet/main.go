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

	"golang.org/x/term"

	"github.com/achuong10/mcpstet/internal/baseline"
	"github.com/achuong10/mcpstet/internal/catalog"
	"github.com/achuong10/mcpstet/internal/diff"
	"github.com/achuong10/mcpstet/internal/display"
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
const exportDocs = "https://github.com/achuong10/mcpstet/blob/main/docs/EXPORT.md"

const usage = `mcpstet shows what changed in an MCP server's tool list and instructions
since you approved them. In a repository it compares saved lists. On your own
computer, mcpstet guard watches Claude Code's local servers while you work.

Usage:
  mcpstet snapshot <export.json> --name <server> [--dir <project>]
  mcpstet verify   <export.json> --name <server> [--dir <project>] [--json]
  mcpstet diff     <export.json> --name <server> [--dir <project>] [--json]
  mcpstet approve  <export.json> --name <server> [--dir <project>]
  mcpstet guard    on | status | review | off
  mcpstet --version

Commands:
  snapshot   Record the first approved list. Asks for confirmation.
  verify     Check a list against the baseline. Prints tool names only.
  diff       Show every change in full.
  approve    Review the changes and replace the baseline. Asks for confirmation.
  guard      Hold back tools that change until you approve them.
             Run mcpstet guard --help for its commands and options.

Options:
  --name     Server name that selects the baseline (required)
  --dir      Project folder that holds .mcpstet (default: current folder)
  --json     Print one JSON object on standard output (verify and diff)

verify and diff read standard input when the file is "-".
A review taller than the terminal is shown a screen at a time.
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
  4  not approved: the answer was not the server name, or the review was stopped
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
}

func main() {
	a := app{
		stdin:    os.Stdin,
		stdout:   os.Stdout,
		stderr:   os.Stderr,
		confirm:  newTerminal(os.Stdin, os.Stdout),
		color:    useColor(os.Stdout),
		errColor: useColor(os.Stderr),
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
		return 0, invalid(errors.New("no command given; run mcpstet --help"))
	}
	name, rest := args[0], args[1:]
	switch name {
	case "help", "-h", "-help", "--help":
		return a.print([]byte(usage), exitOK)
	case "version", "-v", "-version", "--version":
		return a.print([]byte("mcpstet "+version()+"\n"), exitOK)
	case "snapshot", "verify", "diff", "approve":
	case "guard":
		return a.guard(rest)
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
	a.warnings(candidate)

	switch name {
	case "snapshot":
		return a.snapshot(store, in, candidate)
	case "approve":
		return a.approve(store, in, candidate)
	}
	return a.compare(store, in, candidate, name == "diff")
}

// warnings prints what the reviewer should know about an export.
func (a app) warnings(candidate *catalog.Catalog) {
	var b bytes.Buffer
	display.ExternalRefs(&b, candidate)
	for line := range strings.Lines(b.String()) {
		if a.errColor {
			line = display.Warn(strings.TrimSuffix(line, "\n")) + "\n"
		}
		io.WriteString(a.stderr, line)
	}
}

// compare implements verify and diff.
func (a app) compare(store *baseline.Store, in input, candidate *catalog.Catalog, full bool) (int, error) {
	c, _, err := load(store, in, candidate)
	if err != nil {
		return 0, err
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

func (a app) snapshot(store *baseline.Store, in input, candidate *catalog.Catalog) (int, error) {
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

	review, err := display.Inventory(in.server, candidate)
	if err != nil {
		return 0, invalid(err)
	}
	if err := a.ask(review, in.server); err != nil {
		return 0, err
	}
	err = store.Create(in.server, data)
	if errors.Is(err, fs.ErrExist) {
		return 0, failed(exists)
	}
	if err != nil {
		return 0, failed(fmt.Errorf("baseline not written: %w", err))
	}
	return a.print([]byte("Wrote "+baselinePath(in)+"\nCommit it, so that CI checks every later export against it.\n"), exitOK)
}

func (a app) approve(store *baseline.Store, in input, candidate *catalog.Catalog) (int, error) {
	c, reviewed, err := load(store, in, candidate)
	if err != nil {
		return 0, err
	}
	if c.Result.Match() {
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

	review, err := c.Approval()
	if err != nil {
		return 0, invalid(err)
	}
	if err := a.ask(review, in.server); err != nil {
		return 0, err
	}
	if err := store.Replace(in.server, reviewed, data); err != nil {
		return 0, failed(fmt.Errorf("baseline not replaced: %w", err))
	}
	return a.print([]byte("Updated "+baselinePath(in)+"\nCommit it together with the export, so that CI passes.\n"), exitOK)
}

var errStopped = errors.New("the review was stopped; nothing was written")

// ask shows a review and returns nil only if the reviewer accepts it.
func (a app) ask(review display.Printout, server string) error {
	var paint func([]byte) []byte
	if a.color {
		paint = display.Colorize
	}
	err := a.confirm.show(a.stdout, review, paint)
	if errors.Is(err, errInterrupted) || errors.Is(err, io.ErrUnexpectedEOF) {
		return declined(errStopped)
	}
	if err != nil {
		return failed(err)
	}
	if _, err := fmt.Fprintf(a.stdout, "\nType %s to approve this list: ", server); err != nil {
		return failed(err)
	}
	answer, err := a.confirm.answer()
	if err != nil {
		// Closed input and Ctrl+C leave the cursor after the question.
		fmt.Fprintln(a.stdout)
	}
	switch {
	case errors.Is(err, errInterrupted):
		return declined(errStopped)
	case err != nil && err != io.EOF:
		return failed(err)
	case answer == server:
		return nil
	case answer == "":
		return declined(errors.New("not approved; nothing was written"))
	}
	if r := []rune(answer); len(r) > 60 {
		answer = string(r[:60]) + "..."
	}
	return declined(fmt.Errorf("not approved: the answer was %q, not %q; nothing was written", answer, server))
}

// load reads a baseline and compares it with the candidate. It also returns the
// raw baseline, so approve can tell if the file changes during the review.
func load(store *baseline.Store, in input, candidate *catalog.Catalog) (display.Comparison, []byte, error) {
	none := display.Comparison{}
	server := in.server
	raw, err := store.Read(server)
	if errors.Is(err, fs.ErrNotExist) {
		create := commandLine("snapshot", in)
		if in.file == "-" {
			create = "save the export to a file and run " + create
		}
		return none, nil, failed(fmt.Errorf("no baseline at %s yet; create it with %s", baseline.Path(server), create))
	}
	if errors.Is(err, baseline.ErrCorrupt) {
		return none, nil, invalid(err)
	}
	if err != nil {
		return none, nil, failed(err)
	}
	approved, err := baseline.Decode(server, raw)
	if err != nil {
		return none, nil, invalid(fmt.Errorf("%s: %w", baseline.Path(server), err))
	}
	return display.Comparison{
		Server:          server,
		BaselineDigest:  approved.Digest(),
		CandidateDigest: candidate.Digest(),
		Result:          diff.Compare(approved, candidate),
		Candidate:       candidate,
	}, raw, nil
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
