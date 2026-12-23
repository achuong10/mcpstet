package main

import (
	"bytes"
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
	"sync"
	"time"

	"github.com/achuong10/mcpstet/internal/baseline"
	"github.com/achuong10/mcpstet/internal/catalog"
	"github.com/achuong10/mcpstet/internal/clients"
	"github.com/achuong10/mcpstet/internal/display"
	"github.com/achuong10/mcpstet/internal/gate"
	"github.com/achuong10/mcpstet/internal/guard"
	"github.com/achuong10/mcpstet/internal/page"
	"github.com/achuong10/mcpstet/internal/risk"
)

// defaultTimeout allows for a server that is downloaded at its first start.
const defaultTimeout = 120

const guardUsage = `mcpstet guard sits between your apps and your local MCP servers. Tools you
approved work as before, also when the server changes them. The change waits
until you review it, and so do new tools. If a change looks dangerous, that tool
is frozen.

Usage:
  mcpstet guard on [server...]   Review servers and put the guard in front
  mcpstet guard status           Show what is protected and what is waiting
  mcpstet guard review [server]  Review and approve what is waiting
  mcpstet guard off <server...>  Take the guard away (--all for every server)

Options:
  --terminal           Review in the terminal, not in the browser (on, review)
  --app <name>         Only claude-code, claude-desktop or cursor (on, off,
                       status)
  --config <file>      Use another settings file with mcpServers (on, off, status)
  --timeout <seconds>  How long to wait for a server to list its tools (on;
                       default 120)
  --no-notify          Do not send desktop notifications (on)
  --seen               Review the tools that one server showed only in its
                       results (review)
  --all                Every protected server (off)
  --json               Print one JSON object on standard output (status)

guard on finds the servers in the settings of Claude Code, Claude Desktop and
Cursor, and in the .mcp.json of the current project. It starts each one to read
its tools, but never calls a tool.
For a protected server that you name, it reads the tools again. That is the way
out when a server with a frozen tool has been fixed.
A project's .mcp.json is not changed: you get a private entry that replaces the
shared one for you only.

Some servers list only a few tools that find and run others. The guard records
the others when it first recognizes them in results, and holds them when they
change.

The guard compares what servers say about their tools. It does not check what
their code does, and it does not cover remote servers.

Exit codes:
  0  done, and for status: nothing is waiting
  1  status: something is waiting or frozen
  2  invalid arguments
  3  a server could not be started or read, an I/O failure, or no terminal
  4  not approved
`

// guardInput is the parsed command line of a guard command.
type guardInput struct {
	servers []string
	config  string
	app     string
	timeout int
	quiet   bool
	all     bool
	json    bool
	seen    bool
	// terminal keeps the reviews out of the browser.
	terminal bool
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
	if in.terminal {
		a.tab = nil
	}
	if command == "review" {
		return a.guardReview(in)
	}
	c, err := look(in)
	if err != nil {
		return 0, failed(err)
	}
	switch command {
	case "on":
		return a.guardOn(c, in)
	case "off":
		return a.guardOff(c, in)
	}
	return a.guardStatus(c, in)
}

func parseGuard(command string, args []string) (guardInput, error) {
	in := guardInput{timeout: defaultTimeout}
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	if command != "review" {
		flags.StringVar(&in.config, "config", "", "")
		flags.StringVar(&in.app, "app", "", "")
	}
	if command == "on" || command == "review" {
		flags.BoolVar(&in.terminal, "terminal", false, "")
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
	return in, checkApp(in)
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
	case err != nil:
		return 0, failed(err)
	case code < 0:
		// A signal ended the server.
		return exitFailed, nil
	}
	return code, nil
}

func (a app) guardOn(c computer, in guardInput) (int, error) {
	find := a.program
	if find == nil {
		find = guard.Program
	}
	program, err := find()
	if err != nil {
		return 0, failed(err)
	}
	if err := a.confirm.ready(); err != nil {
		return 0, failed(err)
	}
	code := a.unreadable(c.problems)
	if a.noneFound(c) {
		return code, nil
	}
	var chosen, left []configured
	if len(in.servers) > 0 {
		if chosen, err = pick(c.servers(), in.servers, clients.Server.CanProtect); err != nil {
			return 0, invalid(err)
		}
	} else {
		for _, s := range c.servers() {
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
		return code, nil
	}

	for _, settings := range c.settings {
		in := func(s configured) bool { return s.from == settings }
		if !slices.ContainsFunc(chosen, in) {
			continue
		}
		if err := settings.Writable(); err != nil {
			code = a.unreadable([]clients.Problem{{App: settings.App, File: settings.File, Err: err}})
			chosen = slices.DeleteFunc(chosen, in)
		}
	}
	if len(chosen) == 0 {
		return code, nil
	}
	a.say("MCPstet found %s to review:\n\n", plural(len(chosen), "local server"))
	a.sayServers(c, chosen, len(in.servers) > 0)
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

	var changed []clients.App
	var ahead *reading
	for i, s := range chosen {
		now := ahead
		if ahead = nil; now == nil {
			now = startReading(s, in.timeout)
		}
		if !now.ready() {
			a.tab.wait("Starting "+display.Line(s.Name)+" to read its tools", "The first start can take a while if it has to download the server.")
		}
		err := now.wait(a)
		if err == nil {
			// The next one can start while the person reads. What is held for
			// the same server in another app can change with this review.
			if i+1 < len(chosen) && chosen[i+1].ID != s.ID {
				ahead = startReading(chosen[i+1], in.timeout)
			}
			err = a.protect(s, now, program, in, page.About{Command: page.GuardOn, App: appName(s.from.App), Number: i + 1, Of: len(chosen)})
		}
		if err == nil {
			if !slices.Contains(changed, s.from.App) {
				changed = append(changed, s.from.App)
			}
			continue
		}
		code = a.oneFailed(s.Name, err, code)
		if over(err) {
			a.tab.stopped()
			break
		}
	}
	if ahead != nil {
		ahead.end()
	}
	if len(changed) > 0 {
		a.say("\n")
	}
	for _, app := range changed {
		a.say("To use it, %s\n", restart(app))
	}
	return code, nil
}

// oneFailed reports a problem with one of several servers. It returns the exit
// code for all of them: a failure counts more than a refusal.
func (a app) oneFailed(name string, err error, code int) int {
	fmt.Fprintf(a.stderr, "mcpstet: %s: %s\n", display.Line(name), display.Line(err.Error()))
	a.tab.problem("There was a problem with "+display.Line(name), err)
	var f failure
	if errors.As(err, &f) && (code == exitOK || f.code == exitFailed) {
		return f.code
	}
	return code
}

// reading is one server that is started to read its tools. guard on reads the
// next server while the person reviews the one before, so what this has to say
// waits for its turn.
type reading struct {
	command []string
	// held is what was held before the server started.
	held []byte

	stop chan os.Signal
	done chan struct{}
	// list and err are set when done is closed.
	list *catalog.Catalog
	err  error

	mu    sync.Mutex
	early bytes.Buffer
	to    io.Writer // nil before its turn
}

func (r *reading) say(format string, args ...any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.to != nil {
		fmt.Fprintf(r.to, format, args...)
		return
	}
	fmt.Fprintf(&r.early, format, args...)
}

// startReading starts a server and reads it in the background.
func startReading(s configured, timeout int) *reading {
	r := &reading{stop: make(chan os.Signal, 1), done: make(chan struct{})}
	from := ""
	if s.from.App != clients.OtherFile {
		from = " (" + s.from.App.String() + ")"
	}
	r.say("\nStarting %s%s to read its tools...\n", display.Line(s.Name), from)
	if s.EnvFile != "" {
		r.say("This server also loads %s, which MCPstet did not read. If it fails or lists\nfewer tools, set those variables in this terminal and run mcpstet guard on again.\n", display.Line(s.EnvFile))
	}
	command, env, dir, err := s.Launch()
	if err == nil {
		r.command = command
		r.held, err = heldBefore(s.ID)
	}
	if err != nil {
		r.err = err
		close(r.done)
		return r
	}
	go func() {
		defer close(r.done)
		r.list, r.err = guard.Reader{
			Command: command, Env: env, Dir: dir, Version: version(),
			Timeout: time.Duration(timeout) * time.Second,
			Stop:    r.stop,
			Slow: func() {
				r.say("Still starting. The first start can take a while if it has to download the server.\n")
			},
		}.Read()
		if e, ok := errors.AsType[*guard.ReadError](r.err); ok && len(e.Tail) > 0 {
			r.say("The end of its error output:\n")
			for _, line := range e.Tail {
				r.say("  | %s\n", display.Line(strings.TrimRight(line, "\r")))
			}
		}
	}()
	return r
}

// end stops the server if it still runs.
func (r *reading) end() {
	r.stop <- os.Interrupt
	<-r.done
}

// ready reports whether the server was read.
func (r *reading) ready() bool {
	select {
	case <-r.done:
		return true
	default:
		return false
	}
}

// wait gives the reading its turn in the terminal and waits for its end.
// Ctrl+C stops it.
func (r *reading) wait(a app) error {
	r.mu.Lock()
	r.to = a.stdout
	a.stdout.Write(r.early.Bytes())
	r.mu.Unlock()
	select {
	case <-r.done:
	case <-a.confirm.stopped():
		r.end()
		return declined(errStopped)
	}
	switch {
	case errors.Is(r.err, guard.ErrStopped):
		return declined(errStopped)
	case r.err != nil:
		return failed(r.err)
	}
	return nil
}

// protect asks for a review of a server that was read, and puts the guard in
// front.
func (a app) protect(s configured, read *reading, program string, in guardInput, about page.About) error {
	list := read.list
	approved, raw, err := approvedBefore(s.ID)
	if err != nil {
		return failed(err)
	}
	label := labelOf(s.Server)
	loaders := risk.Loaders(list)
	var notes []display.Note
	if approved == nil && raw != nil {
		notes = append(notes, display.Note{Text: "The saved approvals could not be read, so everything is shown as new."})
	}
	if approved == nil && raw == nil {
		notes = append(notes, sameList(s.Server, list)...)
	}
	notes = append(notes, partlyNote(loaders)...)
	if s.Scope == clients.Shared {
		notes = append(notes, display.Note{Text: "Your approval takes the place of Claude Code's own question."})
	}
	start := startOf(s.Server)
	// The command itself, since it can hold what the settings only refer to.
	start.Package = risk.Package(read.command)
	// Open sessions freeze what is dangerous, if the guard is in front already.
	held := approved != nil && s.Guard != nil
	review, err := display.Subject{Server: label, Approved: approved, List: list, Start: &start, Notes: notes, Held: held}.Review()
	if err != nil {
		return invalid(err)
	}
	a.say("\n")
	if s.EnvFile != "" {
		about.Notes = append(about.Notes, display.Note{Text: "This server also loads " + display.Line(s.EnvFile) + ", which MCPstet did not read. If tools are missing here, set those variables in the terminal and run mcpstet guard on again."})
	}
	if err := a.ask(review, about); err != nil {
		if errors.Is(err, errDeclined) {
			a.refusedOnPage(s, label, dangerous(review))
		}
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
	dropped, err := store.DropHeld(read.held)
	if err != nil {
		return failed(err)
	}
	if err := store.ClearFound(); err != nil {
		return failed(err)
	}
	if err := s.from.Protect(s.Server, program, in.quiet); err != nil {
		return failed(fmt.Errorf("the tools are approved, but the guard is not in front yet: %w; run mcpstet guard on again", err))
	}
	title, lines := label+" is protected", []string{"To use it, " + restart(s.from.App)}
	if loaders != nil {
		a.say("Approved. %s is partly protected.\n%s", label, partlyProtected)
		title, lines = label+" is partly protected", append(lines, oneLine(partlyProtected))
	} else {
		a.say("Approved. %s is protected.\n", label)
	}
	if !dropped {
		a.say("An open session held more changes while you were reading. Run mcpstet guard review %s\nto see them.\n", label)
		lines = append(lines, "An open session held more changes while you were reading. Run mcpstet guard review "+label+" to see them.")
	}
	if s.Scope == clients.Shared {
		// Its advice would remove the guard or the project's own entry.
		a.say("The project shares this server. Your approval here took the place of Claude Code's\nown question about it.\nClaude Code may now warn that %s is defined in two scopes. That is expected.\nDo not remove either one. To undo this, run mcpstet guard off %s.\n", label, label)
		lines = append(lines, "The project shares this server. Claude Code may now warn that "+label+" is defined in two scopes. That is expected. Do not remove either one. To undo this, run mcpstet guard off "+label+".")
	}
	a.tab.say(title, lines...)
	return nil
}

// refusedOnPage says what is true after a server was not approved.
func (a app) refusedOnPage(s configured, label string, dangerous bool) {
	app := appName(s.from.App)
	if s.Guard != nil {
		a.tab.say(label+" stays as it was", "Nothing was written. What you approved before is still in place.")
		return
	}
	user := app
	if app == "" {
		app, user = "its settings", "Your app"
	}
	lines := []string{"Nothing was written. " + user + " still runs this server without the guard."}
	if dangerous {
		lines = append(lines, "If you do not trust it, remove it from "+app+". It is set up in "+display.Line(s.from.File)+".")
	}
	a.tab.say(label+" is not protected", lines...)
}

// oneLine is a text for the terminal without its line breaks.
func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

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

// partlyProtected explains the note after an approval.
const partlyProtected = `It has tools that can offer others, which MCPstet cannot list. If you always allow
such a tool, you allow every tool behind it, so let Claude Code ask you before each
call. MCPstet only holds back the hidden tools that it recognizes in results, and
only when they change or look dangerous.
`

// partlyNote names the tools that load others, if there are any.
func partlyNote(loaders []risk.Finding) []display.Note {
	if len(loaders) == 0 {
		return nil
	}
	n := display.Note{Label: "Partly protected", Text: "can offer tools that MCPstet cannot list"}
	for _, f := range loaders {
		n.Tools = append(n.Tools, f.Tool)
	}
	return []display.Note{n}
}

// startOf describes how a server starts, and how it did when its entry was
// approved if that changed since.
func startOf(s clients.Server) display.Start {
	start := display.Start{
		Command: append([]string{s.Command}, s.Args...),
		Env:     slices.Sorted(maps.Keys(s.Env)),
	}
	if s.Old == nil {
		return start
	}
	start.Before = &display.Start{Command: s.Old, Env: slices.Sorted(maps.Keys(s.OldEnv))}
	for _, name := range start.Env {
		if old, ok := s.OldEnv[name]; ok && old != s.Env[name] {
			start.NewValues = append(start.NewValues, name)
		}
	}
	return start
}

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

func (a app) guardOff(c computer, in guardInput) (int, error) {
	code := a.unreadable(c.problems)
	protected := func(s clients.Server) bool { return s.Guard != nil || s.Copied }
	var chosen []configured
	if in.all {
		for _, s := range c.servers() {
			if protected(s.Server) {
				chosen = append(chosen, s)
			}
		}
		if len(chosen) == 0 {
			a.say("Nothing to do: the guard is not in front of any server.\n")
			return code, nil
		}
	} else {
		var err error
		if chosen, err = pick(c.servers(), in.servers, protected); err != nil {
			return 0, invalid(err)
		}
	}
	done := 0
	for _, s := range chosen {
		waiting := 0
		if state, err := stateOf(s.ID); err == nil {
			waiting = state.Held.Count()
		}
		if err := s.from.Unprotect(s.Server); err != nil {
			code = a.oneFailed(s.Name, failed(err), code)
			continue
		}
		done++
		a.say("%s is no longer protected.\n", display.Line(s.Name))
		switch {
		case waiting == 1:
			a.say("  1 change was waiting for your review. The app now gets it without one.\n")
		case waiting > 1:
			a.say("  %d changes were waiting for your review. The app now gets them without one.\n", waiting)
		}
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
	var asking []string
	for _, id := range chosen {
		if state, err := stateOf(id); err == nil && state.Held.Count() > 0 {
			asking = append(asking, id)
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
		about := page.About{Command: page.GuardReview, App: appName(appOf(id)), Number: 1, Of: len(asking)}
		if i := slices.Index(asking, id); i > 0 {
			about.Number = i + 1
		}
		found, err := review(id, label, about)
		waiting = waiting || found
		if err != nil {
			code = a.oneFailed(label, err, code)
		}
		if over(err) {
			a.tab.stopped()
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
func (a app) reviewHeld(id, label string, about page.About) (bool, error) {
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
	loaders := newLoaders(state)
	notes := partlyNote(loaders)
	frozen := state.Dangerous().Count() > 0
	if frozen {
		notes = append(notes, display.FrozenNote(label))
	}
	review, err := display.Subject{
		Server: label, Approved: approved, List: candidate,
		Results: definitions(recorded, held.Definitions), Notes: notes, Held: true,
	}.Review()
	if err != nil {
		return true, invalid(err)
	}
	if err := a.ask(review, about); err != nil {
		switch {
		case !errors.Is(err, errDeclined):
		case frozen:
			a.tab.say("A part of "+label+" stays frozen", "Your AI cannot use what may be dangerous. The rest keeps working as you approved it.", "Use an earlier version of the server, remove it, or report the text to its maker. If the server is fixed, run mcpstet guard on "+label+" to read it again.")
		default:
			a.tab.say(label+" keeps waiting", "Your AI does not get these changes. Its tools work as you approved them.", "To decide later, run mcpstet guard review "+label+".")
		}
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
	lines := []string{useReviewed(id, label)}
	a.say("Approved. %s\n", lines[0])
	if len(loaders) > 0 {
		a.say("%s is now partly protected.\n%s", label, partlyProtected)
		lines = append(lines, "It is now partly protected. "+oneLine(partlyProtected))
	}
	if !dropped {
		again := "It changed again while you were reading. Run mcpstet guard review " + label + " for the rest."
		a.say("%s\n", again)
		lines = append(lines, again)
	}
	a.tab.say(label+" is approved", lines...)
	return true, nil
}

// reviewSeen shows the definitions that passed when they were first seen in
// results, and approves them if the person says so. It reports whether there
// were any.
func (a app) reviewSeen(id, label string, about page.About) (bool, error) {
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
	// Nothing on its own list is new, so this is not a first review.
	none := &catalog.Catalog{}
	review, err := display.Subject{Server: label, Approved: none, List: none, Results: definitions(nil, seen)}.Review()
	if err != nil {
		return true, invalid(err)
	}
	about.Command = page.GuardSeen
	if err := a.ask(review, about); err != nil {
		if errors.Is(err, errDeclined) {
			a.tab.say("The tools in the results of "+label+" are not approved", "Nothing was written. Your AI can still use them.")
		}
		return true, err
	}
	if err := store.ApproveFound(recorded, seen); err != nil {
		return true, failed(err)
	}
	a.say("Approved. Marked %s as reviewed.\n", plural(len(seen), "tool"))
	a.tab.say("The tools in the results of "+label+" are approved", "MCPstet tells you if they change.")
	return true, nil
}

func notReviewed(recorded []gate.Definition) []gate.Definition {
	return slices.DeleteFunc(slices.Clone(recorded), func(d gate.Definition) bool { return d.Reviewed })
}

// definitions puts next to each definition the one that was recorded before.
func definitions(recorded, list []gate.Definition) []display.Definition {
	out := make([]display.Definition, len(list))
	for i, d := range list {
		out[i] = display.Definition{Via: d.Via, Server: d.Server, Content: d.Content}
		if old := gate.Lookup(recorded, d); old != nil {
			out[i].Approved = old.Content
		}
	}
	return out
}

// serverStatus is one server in guard status.
type serverStatus struct {
	App    clients.App `json:"app"`
	ID     string      `json:"id,omitzero"`
	Name   string      `json:"name"`
	State  string      `json:"state"`
	Partly bool        `json:"partly"`
	Held   int         `json:"held"`
	// Frozen counts those of the held changes that can be dangerous.
	Frozen int `json:"frozen"`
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
	stateWaiting   = "waiting"
	stateFrozen    = "frozen"
	stateOpen      = "not protected"
)

func (a app) guardStatus(c computer, in guardInput) (int, error) {
	code := a.unreadable(c.problems)
	statuses := func(servers []configured) []serverStatus {
		list := []serverStatus{}
		for _, s := range servers {
			status := statusOf(s)
			if code == exitOK && (status.State == stateWaiting || status.State == stateFrozen) {
				code = exitChanged
			}
			list = append(list, status)
		}
		return list
	}
	if in.json {
		list := statuses(c.servers())
		out, err := display.MarshalIndent(struct {
			FormatVersion int            `json:"formatVersion"`
			Servers       []serverStatus `json:"servers"`
		}{1, list}, baseline.MaxBytes)
		if err != nil {
			return 0, failed(err)
		}
		return a.print(out, code)
	}
	if a.noneFound(c) {
		return code, nil
	}
	for _, g := range c.groups() {
		a.say("%s\n", display.Line(g.title))
		switch {
		case g.broken:
			a.say("  cannot be read\n")
		case !g.found:
			a.say("  not found\n")
		case len(g.servers) == 0:
			a.say("  no servers\n")
		}
		for _, s := range statuses(g.servers) {
			state := s.State
			if s.Partly && state == stateProtected {
				state = "partly protected"
			}
			where := "  (" + s.place + ")"
			if s.place == display.Line(g.title) {
				where = ""
			}
			a.say("  %-16s  %s%s\n", state, display.Line(s.Name), where)
			for _, line := range s.details() {
				a.say("%20s%s\n", "", display.Line(line))
			}
		}
	}
	if !c.config {
		a.say("\nNot checked: plugin servers, claude.ai connectors, Claude Desktop extensions and other apps.\n")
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
	case stateWaiting:
		lines = append(lines, plural(s.Held, "change")+" waiting; run mcpstet guard review "+s.ID)
	case stateFrozen:
		if s.Reason == "" {
			what := plural(s.Frozen, "change") + " frozen, because it can be dangerous"
			if s.Frozen > 1 {
				what = plural(s.Frozen, "change") + " frozen, because they can be dangerous"
			}
			if waiting := s.Held - s.Frozen; waiting > 0 {
				what += "; " + plural(waiting, "other change") + " waiting"
			}
			lines = append(lines, what+"; run mcpstet guard review "+s.ID, "the rest keeps working as you approved it", "if the server is fixed since, run mcpstet guard on "+s.ID+" to read it again")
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

func statusOf(s configured) serverStatus {
	status := serverStatus{App: s.from.App, Name: s.Name, State: stateOpen, Reason: s.Reason, place: place(s)}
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
		status.State = stateFrozen
		status.Reason = "what you approved cannot be read, so it does not start; run mcpstet guard on " + s.ID
		return status
	}
	status.tools, status.Held, status.Frozen = len(state.Approved.Tools), state.Held.Count(), state.Dangerous().Count()
	status.Partly = risk.Loaders(state.Approved) != nil
	status.SeenNotReviewed, status.full = len(notReviewed(state.Found)), gate.Full(state.Found)
	switch {
	case status.Frozen > 0:
		status.State, status.Reason = stateFrozen, ""
	case status.Held > 0:
		status.State = stateWaiting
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
func pick(servers []configured, names []string, can func(clients.Server) bool) ([]configured, error) {
	var chosen []configured
	for _, name := range names {
		var usable, others []configured
		for _, s := range servers {
			if name != s.Name && name != s.ID && name != baseline.SafeName(s.Name) {
				continue
			}
			if can(s.Server) {
				usable = append(usable, s)
			} else {
				others = append(others, s)
			}
		}
		switch {
		case len(usable) == 1:
			if !slices.ContainsFunc(chosen, usable[0].is) {
				chosen = append(chosen, usable[0])
			}
		case len(usable) > 1:
			var ids []string
			for _, s := range usable {
				ids = append(ids, s.ID+" ("+withApp(s)+place(s)+")")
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

func (a app) notCovered(servers []configured) {
	if len(servers) == 0 {
		return
	}
	a.say("\nNot covered:\n")
	for _, s := range servers {
		a.say("  %s%s: %s\n", withApp(s), display.Line(s.Name), display.Line(s.Reason))
	}
}

// withApp starts a text about a server with its app, if it is known.
func withApp(s configured) string {
	if s.from.App == clients.OtherFile {
		return ""
	}
	return s.from.Title + ", "
}

// place says where a server is configured.
func place(s configured) string {
	switch s.Scope {
	case clients.User:
		return "all your projects"
	case clients.Local:
		return "only you, in " + display.Line(s.Project)
	case clients.Shared:
		return "shared by the project " + display.Line(s.Project)
	}
	return display.Line(s.from.File)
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
