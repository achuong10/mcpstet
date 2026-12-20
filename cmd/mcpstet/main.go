// Command mcpstet shows what changed in an MCP server's tool list and
// instructions since a person last approved them.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"runtime/debug"

	"github.com/achuong10/mcpstet/internal/baseline"
	"github.com/achuong10/mcpstet/internal/catalog"
	"github.com/achuong10/mcpstet/internal/diff"
	"github.com/achuong10/mcpstet/internal/display"
)

// Exit codes. CI must treat everything except exitOK as a failure.
const (
	exitOK      = 0
	exitChanged = 1
	exitInvalid = 2
	exitFailed  = 3
)

const usage = `mcpstet shows what changed in an MCP server's tool list and instructions
since you approved them.

Usage:
  mcpstet snapshot <export.json> --name <server> [--dir <project>]
  mcpstet verify   <export.json> --name <server> [--dir <project>] [--json]
  mcpstet diff     <export.json> --name <server> [--dir <project>] [--json]
  mcpstet approve  <export.json> --name <server> [--dir <project>]

Commands:
  snapshot   Record the first approved list. Asks for confirmation.
  verify     Check a list against the baseline. Prints tool names only.
  diff       Show every change in full.
  approve    Review the changes and replace the baseline. Asks for confirmation.

Options:
  --name     Server name that selects the baseline (required)
  --dir      Project folder that holds .mcpstet (default: current folder)
  --json     Print one JSON object on standard output

verify and diff read standard input when the file is "-".

Exit codes:
  0  match, or the write is complete
  1  the tool list or instructions changed
  2  invalid arguments, export or baseline
  3  missing file, I/O failure, conflicting write or no confirmation
`

// failure is an error with an exit code.
type failure struct {
	code int
	err  error
}

func (f failure) Error() string { return f.err.Error() }
func (f failure) Unwrap() error { return f.err }

func invalid(err error) error { return failure{exitInvalid, err} }
func failed(err error) error  { return failure{exitFailed, err} }

// app holds everything a command touches outside its arguments.
type app struct {
	stdin   io.Reader
	stdout  io.Writer
	stderr  io.Writer
	confirm confirmer
}

func main() {
	a := app{stdin: os.Stdin, stdout: os.Stdout, stderr: os.Stderr, confirm: terminal{os.Stdin, os.Stdout}}
	os.Exit(a.run(os.Args[1:]))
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
	case "-version", "--version":
		return a.print([]byte("mcpstet "+version()+"\n"), exitOK)
	case "snapshot", "verify", "diff", "approve":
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
		return 0, failed(fmt.Errorf("cannot open the project folder: %w", err))
	}
	defer store.Close()
	display.ExternalRefs(a.stderr, candidate)

	switch name {
	case "snapshot":
		return a.snapshot(store, in, candidate)
	case "approve":
		return a.approve(store, in, candidate)
	}
	return a.compare(store, in, candidate, name == "diff")
}

// compare implements verify and diff.
func (a app) compare(store *baseline.Store, in input, candidate *catalog.Catalog, full bool) (int, error) {
	c, _, err := load(store, in.server, candidate)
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
	code := exitOK
	if !c.Result.Match() {
		code = exitChanged
	}
	return a.print(out, code)
}

func (a app) snapshot(store *baseline.Store, in input, candidate *catalog.Catalog) (int, error) {
	exists := fmt.Errorf("%s already exists; use approve to change it", baseline.Path(in.server))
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
	if err := a.ask(review, in.server, candidate.Digest()); err != nil {
		return 0, err
	}
	err = store.Create(in.server, data)
	if errors.Is(err, fs.ErrExist) {
		return 0, failed(exists)
	}
	if err != nil {
		return 0, failed(fmt.Errorf("baseline not written: %w", err))
	}
	return a.print([]byte("Wrote "+baseline.Path(in.server)+"\n"), exitOK)
}

func (a app) approve(store *baseline.Store, in input, candidate *catalog.Catalog) (int, error) {
	c, reviewed, err := load(store, in.server, candidate)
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
	if err := a.ask(review, in.server, c.CandidateDigest); err != nil {
		return 0, err
	}
	if err := store.Replace(in.server, reviewed, data); err != nil {
		return 0, failed(fmt.Errorf("baseline not replaced: %w", err))
	}
	return a.print([]byte("Updated "+baseline.Path(in.server)+"\n"), exitOK)
}

// ask shows a review and returns nil only if the reviewer accepts it.
func (a app) ask(review []byte, server, digest string) error {
	review = fmt.Appendf(review, "  candidate          %s\n\nType %s to approve this list: ", digest, server)
	if _, err := a.stdout.Write(review); err != nil {
		return failed(err)
	}
	answer, err := a.confirm.answer()
	if err != nil && err != io.EOF {
		return failed(err)
	}
	if answer != server {
		return failed(errors.New("not approved; nothing was written"))
	}
	return nil
}

// load reads a baseline and compares it with the candidate. It also returns the
// raw baseline, so approve can tell if the file changes during the review.
func load(store *baseline.Store, server string, candidate *catalog.Catalog) (display.Comparison, []byte, error) {
	none := display.Comparison{}
	raw, err := store.Read(server)
	if errors.Is(err, fs.ErrNotExist) {
		return none, nil, failed(fmt.Errorf("no baseline at %s; create it with snapshot", baseline.Path(server)))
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
		Server:                server,
		BaselineDigest:        approved.Digest(),
		CandidateDigest:       candidate.Digest(),
		Result:                diff.Compare(approved, candidate),
		ExportHasServerResult: candidate.HasServerResult,
	}, raw, nil
}

func (a app) readExport(path string) (*catalog.Catalog, error) {
	in := a.stdin
	if path != "-" {
		f, err := os.Open(path)
		if err != nil {
			return nil, failed(err)
		}
		defer f.Close()
		in = f
	}
	data, err := io.ReadAll(io.LimitReader(in, catalog.MaxExportBytes+1))
	if err != nil {
		return nil, failed(fmt.Errorf("cannot read the export: %w", err))
	}
	c, err := catalog.Parse(data)
	if err != nil {
		return nil, invalid(err)
	}
	return c, nil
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
