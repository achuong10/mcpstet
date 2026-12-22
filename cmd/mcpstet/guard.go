package main

import (
	"encoding/json/jsontext"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/achuong10/mcpstet/internal/baseline"
	"github.com/achuong10/mcpstet/internal/catalog"
	"github.com/achuong10/mcpstet/internal/clients"
	"github.com/achuong10/mcpstet/internal/diff"
	"github.com/achuong10/mcpstet/internal/display"
	"github.com/achuong10/mcpstet/internal/gate"
	"github.com/achuong10/mcpstet/internal/guard"
	"github.com/achuong10/mcpstet/internal/risk"
)

// defaultTimeout allows for a server that is downloaded at its first start.
const defaultTimeout = 120

const guardUsage = `mcpstet guard sits between Claude Code and your local MCP servers. Tools you
approved work as before. New and changed ones are held back until you review
them. If a change looks dangerous, the server is stopped.

Usage:
  mcpstet guard on [server...]   Review servers and put the guard in front
  mcpstet guard status           Show what is protected and what is waiting
  mcpstet guard review [server]  Review and approve what is waiting
  mcpstet guard off <server...>  Take the guard away (--all for every server)

Options:
  --config <file>      Use another settings file with mcpServers (on, off, status)
  --timeout <seconds>  How long to wait for a server to list its tools (on;
                       default 120)
  --no-notify          Do not send desktop notifications (on)
  --seen               Review the tools that one server showed only in its
                       results (review)
  --all                Every protected server (off)
  --json               Print one JSON object on standard output (status)

guard on finds the servers in Claude Code's settings and in the .mcp.json of the
current project. It starts each one to read its tools, but never calls a tool.
For a protected server that you name, it reads the tools again. That is the way
out when a blocked server has been fixed.
A project's .mcp.json is not changed: you get a private entry that replaces the
shared one for you only.

Some servers list only a few tools that find and run others. The guard records
the others when it first recognizes them in results, and holds them when they
change.

The guard compares what servers say about their tools. It does not check what
their code does, and it does not cover remote servers.

Exit codes:
  0  done, and for status: nothing is waiting
  1  status: something is held or blocked
  2  invalid arguments
  3  a server could not be started or read, an I/O failure, or no terminal
  4  not approved
`

// guardInput is the parsed command line of a guard command.
type guardInput struct {
	servers []string
	config  string
	timeout int
	quiet   bool
	all     bool
	json    bool
	seen    bool
}

func (a app) guard(args []string) (int, error) {
	if len(args) == 0 {
		return 0, invalid(errors.New("guard needs on, off, review or status; run mcpstet guard --help"))
	}
	command := args[0]
	switch command {
	case "help", "-h", "-help", "--help":
		return a.print([]byte(guardUsage), exitOK)
	case "run":
		return a.guardRun(args[1:])
	case "on", "off", "review", "status":
	default:
		return 0, invalid(fmt.Errorf("unknown command %q; run mcpstet guard --help", "guard "+command))
	}
	in, err := parseGuard(command, args[1:])
	if errors.Is(err, flag.ErrHelp) {
		return a.print([]byte(guardUsage), exitOK)
	}
	if err != nil {
		return 0, invalid(err)
	}
	if command == "review" {
		return a.guardReview(in)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return 0, failed(err)
	}
	settings, err := clients.Load(in.config, cwd)
	if err != nil {
		return 0, failed(err)
	}
	switch command {
	case "on":
		return a.guardOn(settings, in)
	case "off":
		return a.guardOff(settings, in)
	}
	return a.guardStatus(settings, in)
}

func parseGuard(command string, args []string) (guardInput, error) {
	in := guardInput{timeout: defaultTimeout}
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	if command != "review" {
		flags.StringVar(&in.config, "config", "", "")
	}
	switch command {
	case "on":
		flags.IntVar(&in.timeout, "timeout", defaultTimeout, "")
		flags.BoolVar(&in.quiet, "no-notify", false, "")
	case "off":
		flags.BoolVar(&in.all, "all", false, "")
	case "status":
		flags.BoolVar(&in.json, "json", false, "")
	case "review":
		flags.BoolVar(&in.seen, "seen", false, "")
	}
	var known []string
	flags.VisitAll(func(f *flag.Flag) { known = append(known, f.Name) })
	for {
		if err := flags.Parse(args); err != nil {
			return in, flagError("guard "+command, known, err)
		}
		if flags.NArg() == 0 {
			break
		}
		in.servers = append(in.servers, flags.Arg(0))
		args = flags.Args()[1:]
	}
	switch {
	case in.timeout < 1 || in.timeout > 3600:
		return in, errors.New("--timeout must be between 1 and 3600 seconds")
	case command == "off" && in.all == (len(in.servers) > 0):
		return in, errors.New("guard off needs the names of the servers, or --all")
	case command == "status" && len(in.servers) > 0:
		return in, errors.New("guard status takes no server name")
	case command == "review" && len(in.servers) > 1:
		return in, errors.New("guard review takes one server, or none for all of them")
	case in.seen && len(in.servers) == 0:
		return in, errors.New("--seen needs the name of a server")
	}
	return in, nil
}

// guardRun is what the client starts instead of the server. Standard output
// belongs to the protocol.
func (a app) guardRun(args []string) (int, error) {
	g, command, ok := clients.ParseGuarded(args)
	if !ok {
		return 0, invalid(errors.New("guard run is started by the client; run mcpstet guard on to set it up"))
	}
	code, err := guard.Proxy{
		ID: g.ID, Command: command, Notify: !g.Quiet,
		Stdin: a.stdin, Stdout: a.stdout, Stderr: a.stderr,
	}.Run()
	switch {
	case errors.Is(err, guard.ErrBlocked):
		return 0, failure{exitChanged, err}
	case err != nil:
		return 0, failed(err)
	case code < 0:
		// A signal ended the server.
		return exitFailed, nil
	}
	return code, nil
}

func (a app) guardOn(settings *clients.Settings, in guardInput) (int, error) {
	if err := a.confirm.ready(); err != nil {
		return 0, failed(err)
	}
	program, err := os.Executable()
	if err != nil {
		return 0, failed(err)
	}
	var chosen, left []clients.Server
	if len(in.servers) > 0 {
		if chosen, err = pick(settings, in.servers, clients.Server.CanProtect); err != nil {
			return 0, invalid(err)
		}
	} else {
		for _, s := range settings.Servers {
			switch {
			case s.CanProtect() && (s.Guard == nil || s.Reason != "" || !exists(s.Guard.Program)):
				chosen = append(chosen, s)
			case s.Guard == nil:
				left = append(left, s)
			}
		}
	}
	if len(chosen) == 0 {
		a.say("Nothing to do: no server that MCPstet can protect from this folder still needs the guard.\n")
		a.notCovered(left)
		return exitOK, nil
	}

	if err := settings.Writable(); err != nil {
		return 0, failed(err)
	}
	a.say("MCPstet found %s to review:\n\n", plural(len(chosen), "local server"))
	for _, s := range chosen {
		a.say("  %s  (%s)\n      %s\n", display.Line(s.Name), place(settings, s), words(append([]string{s.Command}, s.Args...)))
		if len(s.Env) > 0 {
			// They can make a harmless command run something else.
			a.say("      with the environment variables %s\n", display.Line(strings.Join(slices.Sorted(maps.Keys(s.Env)), ", ")))
		}
		if s.Old != nil {
			a.say("%s\n", restarted(s))
		}
	}
	a.notCovered(left)
	a.say("\nIt starts each server once to read its tools, and never calls a tool. You then\nreview the tools and decide. MCPstet checks what a server says about its tools,\nnot what its code does.\n\n")
	answer, err := a.prompt("Continue? [y/N]: ")
	if err != nil {
		a.say("\n")
	}
	if err != nil && err != io.EOF && !errors.Is(err, errInterrupted) {
		return 0, failed(err)
	}
	if err != nil || !strings.EqualFold(answer, "y") && !strings.EqualFold(answer, "yes") {
		return 0, declined(errors.New("stopped; no server was started"))
	}

	code, done := exitOK, 0
	for _, s := range chosen {
		err := a.protect(settings, s, program, in)
		if err == nil {
			done++
			continue
		}
		code = a.oneFailed(s.Name, err, code)
		if errors.Is(err, errStopped) {
			break
		}
	}
	if done > 0 {
		if in.config == "" {
			a.say("\nTo use it, reconnect with /mcp in Claude Code, or restart Claude Code.\n")
		} else {
			a.say("\nTo use it, restart the program that reads this settings file.\n")
		}
	}
	return code, nil
}

// oneFailed reports a problem with one of several servers. It returns the exit
// code for all of them: a failure counts more than a refusal.
func (a app) oneFailed(name string, err error, code int) int {
	fmt.Fprintf(a.stderr, "mcpstet: %s: %s\n", display.Line(name), display.Line(err.Error()))
	var f failure
	if errors.As(err, &f) && (code == exitOK || f.code == exitFailed) {
		return f.code
	}
	return code
}

// protect reads one server, asks for a review and puts the guard in front.
func (a app) protect(settings *clients.Settings, s clients.Server, program string, in guardInput) error {
	a.say("\nStarting %s to read its tools...\n", display.Line(s.Name))
	command, env, dir, err := s.Launch()
	if err != nil {
		return failed(err)
	}
	rawHeld, err := heldBefore(s.ID)
	if err != nil {
		return failed(err)
	}
	list, err := guard.Reader{
		Command: command, Env: env, Dir: dir, Version: version(),
		Timeout: time.Duration(in.timeout) * time.Second,
		Stop:    a.confirm.stopped(),
		Slow: func() {
			a.say("Still starting. The first start can take a while if it has to download the server.\n")
		},
	}.Read()
	if errors.Is(err, guard.ErrStopped) {
		return declined(errStopped)
	}
	var readError *guard.ReadError
	if errors.As(err, &readError) && len(readError.Tail) > 0 {
		a.say("The end of its error output:\n")
		for _, line := range readError.Tail {
			a.say("  | %s\n", display.Line(strings.TrimRight(line, "\r")))
		}
	}
	if err != nil {
		return failed(err)
	}

	approved, raw, err := approvedBefore(s.ID)
	if err != nil {
		return failed(err)
	}
	label := s.Name
	if !typeable.MatchString(label) {
		label = s.ID
	}
	var review display.Printout
	if approved == nil {
		review, err = display.Inventory(label, list)
	} else {
		review, err = comparison(label, approved, list).Approval()
	}
	if err != nil {
		return invalid(err)
	}
	review.Summary = append(review.Summary, advice(s, command, approved, list)...)
	a.say("\n")
	if err := a.askOnce(review, label); err != nil {
		return err
	}
	store, err := guard.Create(s.ID)
	if err != nil {
		return failed(err)
	}
	defer store.Close()
	if err := store.Approve(raw, list); err != nil {
		return failed(err)
	}
	dropped, err := store.DropHeld(rawHeld)
	if err != nil {
		return failed(err)
	}
	if err := store.ClearFound(); err != nil {
		return failed(err)
	}
	if err := settings.Protect(s, program, in.quiet); err != nil {
		return failed(fmt.Errorf("the tools are approved, but the guard is not in front yet: %w; run mcpstet guard on again", err))
	}
	if risk.Loaders(list) != nil {
		a.say("Approved. %s is partly protected.\n", label)
	} else {
		a.say("Approved. %s is protected.\n", label)
	}
	if !dropped {
		a.say("An open session held more changes while you were reading. Run mcpstet guard review %s\nto see them.\n", label)
	}
	if s.Scope == clients.Shared {
		// Its advice would remove the guard or the project's own entry.
		a.say("Claude Code may now warn that %s is defined in two scopes. That is expected.\nDo not remove either one. To undo this, run mcpstet guard off %s.\n", label, label)
	}
	return nil
}

// typeable matches the names that a person can be asked to type.
var typeable = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// heldBefore returns the held changes as they are now, damaged or not.
func heldBefore(id string) ([]byte, error) {
	store, err := guard.Open(id)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer store.Close()
	return store.RawHeld()
}

// approvedBefore returns what an earlier guard on approved, or nil. Damaged
// approvals count as none, and raw lets them be replaced.
func approvedBefore(id string) (approved *catalog.Catalog, raw []byte, err error) {
	store, err := guard.Open(id)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	defer store.Close()
	if raw, err = store.RawApproved(); err != nil || raw == nil {
		return nil, nil, err
	}
	if approved, err = baseline.Decode(id, raw); err != nil {
		return nil, raw, nil
	}
	return approved, raw, nil
}

func comparison(label string, approved, list *catalog.Catalog) display.Comparison {
	return display.Comparison{
		Server:          label,
		BaselineDigest:  approved.Digest(),
		CandidateDigest: list.Digest(),
		Result:          diff.Compare(approved, list),
		Candidate:       list,
	}
}

// advice is what a reviewer should know about a server besides its tools.
func advice(s clients.Server, command []string, approved, list *catalog.Catalog) []byte {
	if approved == nil {
		approved = &catalog.Catalog{}
	}
	// Everything new or changed is judged the way a held change is.
	state := gate.State{Approved: approved}
	old := map[string]string{}
	for _, t := range approved.Tools {
		old[t.Name] = t.Fingerprint
	}
	for _, t := range list.Tools {
		if old[t.Name] != t.Fingerprint {
			state.Held.Tools = append(state.Held.Tools, t)
		}
	}
	if string(approved.Instructions) != string(list.Instructions) {
		state.Held.Instructions = &gate.Instructions{Text: list.Instructions}
	}
	// Every one is shown, not just new ones: the person decides about the whole
	// server.
	loaders := risk.Loaders(list)
	var found []display.Finding
	if name := risk.Package(command); name != "" {
		found = append(found, display.Finding{Where: "the command", What: risk.Meaning("unpinned-package"), Match: name})
	}
	found = append(found, display.FromRisk(append(loaders, state.Findings()...))...)

	out := findingsText(found)
	if len(loaders) > 0 {
		out = append(out, partlyProtected...)
	}
	if s.Old != nil {
		out = append(out, restarted(s)...)
	}
	if s.Scope == clients.Shared {
		out = append(out, "\n  The project shares this server. Your approval here takes the place of Claude\n  Code's own question about it.\n"...)
	}
	return out
}

const partlyProtected = "\n  Partly protected: this server can offer tools that MCPstet cannot list. If you\n  always allow the tools marked above, you allow every tool behind them. Let\n  Claude Code ask you before each of those calls. MCPstet only holds back the\n  hidden tools that it recognizes in results, and only when they change or look\n  dangerous.\n"

// restarted says what changed in the settings of a shared server. The values
// of environment variables can be secrets, so only their names are shown.
func restarted(s clients.Server) string {
	out := "\n  The project changed how this server is started.\n"
	command := append([]string{s.Command}, s.Args...)
	sameCommand := slices.Equal(s.Old, command)
	if !sameCommand {
		out += "    - " + words(s.Old) + "\n    + " + words(command) + "\n"
	}
	var changed []string
	for name, value := range s.Env {
		if old, ok := s.OldEnv[name]; !ok || old != value {
			changed = append(changed, name)
		}
	}
	for name := range s.OldEnv {
		if _, ok := s.Env[name]; !ok {
			changed = append(changed, name)
		}
	}
	slices.Sort(changed)
	switch {
	case changed != nil:
		out += "    Added, changed or removed environment variables: " + display.Line(strings.Join(changed, ", ")) + "\n"
	case sameCommand:
		out += "    The command is the same, but other settings in its entry differ.\n"
	}
	return out
}

// newLoaders returns the findings for held tools that load other tools and
// were not approved as such.
func newLoaders(state gate.State) []risk.Finding {
	before := map[string]bool{}
	for _, f := range risk.Loaders(state.Approved) {
		before[f.Tool] = true
	}
	return slices.DeleteFunc(risk.Loaders(&catalog.Catalog{Tools: state.Held.Tools}), func(f risk.Finding) bool { return before[f.Tool] })
}

// findingsText lists findings, dangerous ones first.
func findingsText(found []display.Finding) []byte {
	slices.SortStableFunc(found, func(a, b display.Finding) int {
		switch {
		case a.High == b.High:
			return 0
		case a.High:
			return -1
		}
		return 1
	})
	return display.Findings(found)
}

func (a app) guardOff(settings *clients.Settings, in guardInput) (int, error) {
	protected := func(s clients.Server) bool { return s.Guard != nil || s.Copied }
	var chosen []clients.Server
	if in.all {
		for _, s := range settings.Servers {
			if protected(s) {
				chosen = append(chosen, s)
			}
		}
		if len(chosen) == 0 {
			a.say("Nothing to do: the guard is not in front of any server.\n")
			return exitOK, nil
		}
	} else {
		var err error
		if chosen, err = pick(settings, in.servers, protected); err != nil {
			return 0, invalid(err)
		}
	}
	code, done := exitOK, 0
	for _, s := range chosen {
		if err := settings.Unprotect(s); err != nil {
			code = a.oneFailed(s.Name, failed(err), code)
			continue
		}
		done++
		a.say("%s is no longer protected.\n", display.Line(s.Name))
	}
	if done > 0 {
		a.say("Your approvals are kept. The change takes effect when the servers reconnect.\n")
	}
	return code, nil
}

func (a app) guardReview(in guardInput) (int, error) {
	if err := a.confirm.ready(); err != nil {
		return 0, failed(err)
	}
	ids, err := guard.IDs()
	if err != nil {
		return 0, failed(err)
	}
	chosen := ids
	if len(in.servers) == 1 {
		name := in.servers[0]
		if chosen = matching(ids, name); len(chosen) == 0 {
			return 0, invalid(fmt.Errorf("no server %q is protected; run mcpstet guard status", name))
		}
		if len(chosen) > 1 {
			return 0, invalid(fmt.Errorf("%d servers are named %s; use one of these instead: %s", len(chosen), name, strings.Join(chosen, ", ")))
		}
	}
	code, waiting := exitOK, false
	for _, id := range chosen {
		label := id
		if name := shortName(id); len(matching(ids, name)) == 1 {
			label = name
		}
		review := a.reviewHeld
		if in.seen {
			review = a.reviewSeen
		}
		found, err := review(id, label)
		waiting = waiting || found
		if err != nil {
			code = a.oneFailed(label, err, code)
		}
		if errors.Is(err, errStopped) {
			break
		}
	}
	switch {
	case waiting || code != exitOK:
	case in.seen:
		a.say("Every tool seen in its results is reviewed.\n")
	default:
		a.say("Nothing is waiting for a review.\n")
	}
	return code, nil
}

// reviewHeld shows the held changes of one server and approves them if the
// person says so. It reports whether there were any.
func (a app) reviewHeld(id, label string) (bool, error) {
	store, err := guard.Open(id)
	if err != nil {
		return false, failed(err)
	}
	defer store.Close()
	held, rawHeld, err := store.Held()
	if err != nil {
		return false, failed(fmt.Errorf("%w; run mcpstet guard on %s to review it from the start", err, label))
	}
	if held.Count() == 0 {
		return false, nil
	}
	approved, rawApproved, err := store.Approved()
	if err != nil {
		return true, failed(fmt.Errorf("%w; run mcpstet guard on %s to review it from the start", err, label))
	}
	recorded, err := store.Found()
	if err != nil {
		return true, failed(fmt.Errorf("%w; run mcpstet guard on %s to review it from the start", err, label))
	}
	state := gate.State{Approved: approved, Held: held, Found: recorded}
	// A review that was interrupted may have approved some already.
	held.Definitions = state.Waiting()
	state.Held = held
	if held.Count() == 0 {
		if _, err := store.DropHeld(rawHeld); err != nil {
			return false, failed(err)
		}
		return false, nil
	}
	candidate, err := state.Candidate()
	if err != nil {
		return true, invalid(err)
	}
	listed := len(held.Tools) > 0 || held.Instructions != nil
	var review display.Printout
	if listed {
		if review, err = comparison(label, approved, candidate).Approval(); err != nil {
			return true, invalid(err)
		}
	}
	if len(held.Definitions) > 0 {
		more, err := definitions(label+": changed in its results", recorded, held.Definitions)
		if err != nil {
			return true, invalid(err)
		}
		review.Body = append(review.Body, more.Body...)
		review.Summary = append(review.Summary, more.Summary...)
	}
	found := state.Findings()
	loaders := newLoaders(state)
	shown := slices.Concat(loaders, found, state.DefinitionFindings())
	review.Summary = append(review.Summary, findingsText(display.FromRisk(shown))...)
	if len(loaders) > 0 {
		review.Summary = append(review.Summary, partlyProtected...)
	}
	if risk.High(found) {
		review.Summary = append(review.Summary, "\n  Blocked: this server does not start until you approve this list. If you do not\n  trust it, or it has been fixed since, do not approve. To read a fixed server\n  again, run mcpstet guard on "+label+".\n"...)
	}
	if err := a.askOnce(review, label); err != nil {
		return true, err
	}
	// The approvals come last. If this is interrupted, everything is still
	// held and can be reviewed again.
	if err := store.Unchanged(rawApproved); err != nil {
		return true, failed(err)
	}
	if len(held.Definitions) > 0 {
		if err := store.ApproveFound(recorded, held.Definitions); err != nil {
			return true, failed(err)
		}
	}
	if listed {
		if err := store.Approve(rawApproved, candidate); err != nil {
			if len(held.Definitions) > 0 {
				err = fmt.Errorf("%w for its own tools; the ones from its results are approved, so run mcpstet guard review %s again for the rest", err, label)
			}
			return true, failed(err)
		}
	}
	dropped, err := store.DropHeld(rawHeld)
	if err != nil {
		return true, failed(err)
	}
	a.say("Approved. Reconnect %s with /mcp in Claude Code to use it.\n", label)
	if !dropped {
		a.say("It changed again while you were reading. Run mcpstet guard review %s for the rest.\n", label)
	}
	return true, nil
}

// reviewSeen shows the definitions that passed when they were first seen in
// results, and approves them if the person says so. It reports whether there
// were any.
func (a app) reviewSeen(id, label string) (bool, error) {
	store, err := guard.Open(id)
	if err != nil {
		return false, failed(err)
	}
	defer store.Close()
	recorded, err := store.Found()
	if err != nil {
		return false, failed(fmt.Errorf("%w; run mcpstet guard on %s to start again", err, label))
	}
	seen := notReviewed(recorded)
	if len(seen) == 0 {
		return false, nil
	}
	review, err := definitions(label+": seen in its results, not reviewed", nil, seen)
	if err != nil {
		return true, invalid(err)
	}
	found := gate.State{Held: gate.Held{Definitions: seen}}.DefinitionFindings()
	review.Summary = append(review.Summary, findingsText(display.FromRisk(found))...)
	if err := a.askOnce(review, label); err != nil {
		return true, err
	}
	if err := store.ApproveFound(recorded, seen); err != nil {
		return true, failed(err)
	}
	a.say("Approved. Marked %s as reviewed.\n", plural(len(seen), "tool"))
	return true, nil
}

// askOnce shows a review with everything in full, and returns nil only if the
// reviewer accepts it.
func (a app) askOnce(review display.Printout, server string) error {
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
	answer, err := a.prompt("\nType " + server + " to approve this list: ")
	switch {
	case err != nil:
		return a.notAnswered(err)
	case answer == server:
		return nil
	case answer == "":
		return declined(errDeclined)
	}
	if r := []rune(answer); len(r) > 60 {
		answer = string(r[:60]) + "..."
	}
	return declined(fmt.Errorf("not approved: the answer was %q, not %q; nothing was written", answer, server))
}

func notReviewed(recorded []gate.Definition) []gate.Definition {
	return slices.DeleteFunc(slices.Clone(recorded), func(d gate.Definition) bool { return d.Reviewed })
}

// definitions shows a title and compares definitions with the recorded ones, in one section for
// each tool that returned them and each server behind it. Both are in order.
func definitions(title string, recorded, list []gate.Definition) (display.Printout, error) {
	var sections []display.Section
	for len(list) > 0 {
		first := list[0]
		var before, after []jsontext.Value
		for _, d := range list[:min(len(list), catalog.MaxTools)] {
			if d.Via != first.Via || d.Server != first.Server {
				break
			}
			after = append(after, d.Content)
			if old := gate.Lookup(recorded, d); old != nil {
				before = append(before, old.Content)
			}
		}
		list = list[len(after):]
		old, err := catalog.New(before)
		if err != nil {
			return display.Printout{}, err
		}
		new, err := catalog.New(after)
		if err != nil {
			return display.Printout{}, err
		}
		sections = append(sections, display.Section{Via: first.Via, Server: first.Server, Result: diff.Compare(old, new), After: new})
	}
	return display.Definitions(title, sections)
}

// serverStatus is one server in guard status.
type serverStatus struct {
	ID     string `json:"id,omitzero"`
	Name   string `json:"name"`
	State  string `json:"state"`
	Partly bool   `json:"partly"`
	Held   int    `json:"held"`
	// SeenNotReviewed counts tools that passed when they were first seen in a
	// result.
	SeenNotReviewed int    `json:"seenNotReviewed"`
	Reason          string `json:"reason,omitzero"`

	place string
	tools int
	// full means that later tools in results are not recorded.
	full bool
}

const (
	stateProtected = "protected"
	stateHolding   = "holding"
	stateBlocked   = "blocked"
	stateOpen      = "not protected"
)

func (a app) guardStatus(settings *clients.Settings, in guardInput) (int, error) {
	code := exitOK
	list := []serverStatus{}
	for _, s := range settings.Servers {
		status := statusOf(settings, s)
		if status.State == stateHolding || status.State == stateBlocked {
			code = exitChanged
		}
		list = append(list, status)
	}
	if in.json {
		out, err := display.MarshalIndent(struct {
			FormatVersion int            `json:"formatVersion"`
			Servers       []serverStatus `json:"servers"`
		}{1, list}, baseline.MaxBytes)
		if err != nil {
			return 0, failed(err)
		}
		return a.print(out, code)
	}
	if len(list) == 0 {
		a.say("No MCP servers in %s or in this project.\n", display.Line(settings.File))
	}
	for _, s := range list {
		state := s.State
		if s.Partly && state == stateProtected {
			state = "partly protected"
		}
		a.say("%-16s  %s  (%s)\n", state, display.Line(s.Name), s.place)
		for _, line := range s.details() {
			a.say("%18s%s\n", "", display.Line(line))
		}
	}
	if in.config == "" {
		a.say("\nNot checked: plugin servers, claude.ai connectors and other apps.\n")
	}
	return code, nil
}

// details says what the state of a server means for the person.
func (s serverStatus) details() []string {
	var lines []string
	switch s.State {
	case stateProtected:
		lines = append(lines, plural(s.tools, "approved tool"))
		if s.Partly {
			lines = append(lines, "it can offer tools that MCPstet cannot list")
		}
	case stateHolding:
		lines = append(lines, plural(s.Held, "change")+" waiting; run mcpstet guard review "+s.ID)
	case stateBlocked:
		if s.Reason == "" {
			lines = append(lines, "a change looks dangerous; run mcpstet guard review "+s.ID, "if the server is fixed since, run mcpstet guard on "+s.ID+" to read it again")
		}
	}
	if s.SeenNotReviewed > 0 {
		lines = append(lines, plural(s.SeenNotReviewed, "tool")+" in its results seen, not reviewed; run mcpstet guard review "+s.ID+" --seen")
	}
	if s.full {
		lines = append(lines, "its results hold more tools than MCPstet records, so later ones are not checked for changes")
	}
	if s.Reason != "" {
		lines = append(lines, s.Reason)
	}
	return lines
}

func statusOf(settings *clients.Settings, s clients.Server) serverStatus {
	status := serverStatus{Name: s.Name, State: stateOpen, Reason: s.Reason, place: place(settings, s)}
	if s.Guard == nil {
		if status.Reason == "" {
			status.Reason = "run mcpstet guard on to protect it"
		}
		return status
	}
	status.ID = s.ID
	if !exists(s.Guard.Program) {
		status.Reason = "it cannot start, because " + s.Guard.Program + " is gone; run mcpstet guard on"
		return status
	}
	state, err := stateOf(s.ID)
	if err != nil {
		status.State = stateBlocked
		status.Reason = "what you approved cannot be read, so it does not start; run mcpstet guard on " + s.ID
		return status
	}
	status.tools, status.Held = len(state.Approved.Tools), state.Held.Count()
	status.Partly = risk.Loaders(state.Approved) != nil
	status.SeenNotReviewed, status.full = len(notReviewed(state.Found)), gate.Full(state.Found)
	switch {
	case state.Blocked():
		status.State, status.Reason = stateBlocked, ""
	case status.Held > 0:
		status.State = stateHolding
	default:
		status.State = stateProtected
	}
	return status
}

func stateOf(id string) (gate.State, error) {
	store, err := guard.Open(id)
	if err != nil {
		return gate.State{}, err
	}
	defer store.Close()
	approved, _, err := store.Approved()
	if err != nil {
		return gate.State{}, err
	}
	held, _, err := store.Held()
	if err != nil {
		return gate.State{}, err
	}
	found, err := store.Found()
	state := gate.State{Approved: approved, Held: held, Found: found}
	state.Held.Definitions = state.Waiting()
	return state, err
}

// pick finds the servers a person named. can says which ones the command works
// on.
func pick(settings *clients.Settings, names []string, can func(clients.Server) bool) ([]clients.Server, error) {
	var chosen []clients.Server
	for _, name := range names {
		var usable, others []clients.Server
		for _, s := range settings.Servers {
			if name != s.Name && name != s.ID && name != baseline.SafeName(s.Name) {
				continue
			}
			if can(s) {
				usable = append(usable, s)
			} else {
				others = append(others, s)
			}
		}
		switch {
		case len(usable) == 1:
			if !slices.ContainsFunc(chosen, func(s clients.Server) bool { return s.ID == usable[0].ID }) {
				chosen = append(chosen, usable[0])
			}
		case len(usable) > 1:
			var ids []string
			for _, s := range usable {
				ids = append(ids, s.ID+" ("+place(settings, s)+")")
			}
			return nil, fmt.Errorf("%d servers are named %s; use one of these instead: %s", len(usable), name, strings.Join(ids, ", "))
		case len(others) > 0 && others[0].Reason != "":
			return nil, fmt.Errorf("%s: %s", name, others[0].Reason)
		case len(others) > 0:
			return nil, fmt.Errorf("%s is not protected", name)
		default:
			return nil, fmt.Errorf("no server named %q; run mcpstet guard status to see them all", name)
		}
	}
	return chosen, nil
}

func (a app) notCovered(servers []clients.Server) {
	if len(servers) == 0 {
		return
	}
	a.say("\nNot covered:\n")
	for _, s := range servers {
		a.say("  %s: %s\n", display.Line(s.Name), display.Line(s.Reason))
	}
}

// place says where a server is configured.
func place(settings *clients.Settings, s clients.Server) string {
	switch s.Scope {
	case clients.User:
		return "all your projects"
	case clients.Local:
		return "only you, in " + display.Line(s.Project)
	case clients.Shared:
		return "shared by the project " + display.Line(s.Project)
	}
	return display.Line(settings.File)
}

// shortName is an id without the part that tells apart servers with the same
// name.
func shortName(id string) string {
	if i := strings.LastIndexByte(id, '-'); i > 0 && len(id)-i == 9 {
		return id[:i]
	}
	return id
}

func matching(ids []string, name string) []string {
	if slices.Contains(ids, name) {
		return []string{name}
	}
	var found []string
	for _, id := range ids {
		if short := shortName(id); short == name || short == baseline.SafeName(name) {
			found = append(found, id)
		}
	}
	return found
}

func words(command []string) string {
	quoted := make([]string, len(command))
	for i, word := range command {
		quoted[i] = word
		if word == "" || strings.ContainsAny(word, " \t'\"") {
			quoted[i] = shellWord(word)
		}
	}
	return display.Line(strings.Join(quoted, " "))
}

func exists(file string) bool {
	info, err := os.Stat(file)
	return err == nil && info.Mode().IsRegular()
}

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

// say writes to a person. The confirmation or the exit code carries the
// result, so a failed write is not an error of its own.
func (a app) say(format string, args ...any) { fmt.Fprintf(a.stdout, format, args...) }
