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

	"github.com/alx-chuong/mcpstet/internal/baseline"
	"github.com/alx-chuong/mcpstet/internal/catalog"
	"github.com/alx-chuong/mcpstet/internal/clients"
	"github.com/alx-chuong/mcpstet/internal/display"
	"github.com/alx-chuong/mcpstet/internal/gate"
	"github.com/alx-chuong/mcpstet/internal/guard"
	"github.com/alx-chuong/mcpstet/internal/page"
	"github.com/alx-chuong/mcpstet/internal/release"
	"github.com/alx-chuong/mcpstet/internal/risk"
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
  mcpstet guard update <server>  Take the newest release now, without the wait
  mcpstet guard off <server...>  Take the guard away (--all for every server)
  mcpstet guard agent on         Let your AI ask what is waiting and why
  mcpstet guard agent off        Take that away again
  mcpstet guard check on [server...] [-- command...]
                                 Let an AI say what it thinks of new texts
  mcpstet guard check off [server...]
                                 Turn that off again

Options:
  --terminal           Review in the terminal, not in the browser (on, review)
  --app <name>         Only claude-code, claude-desktop or cursor (on, off,
                       update, status, agent)
  --config <file>      Use another settings file with mcpServers (on, off,
                       update, status)
  --timeout <seconds>  How long to wait for a server to list its tools (on;
                       default 120)
  --no-notify          Do not send desktop notifications (on)
  --no-lookup          Do not let npm ask its registry about new versions and
                       security holes (on)
  --seen               Review the tools that one server showed only in its
                       results (review)
  --all                Every protected server (off)
  --json               Print one JSON object on standard output (status)
  --text               Also let your AI read new texts in full before you have
                       approved them, which is a risk (agent on)

guard on finds the servers in the settings of Claude Code, Claude Desktop and
Cursor, and in the .mcp.json of the current project. It starts each one to read
its tools, but never calls a tool.
For a protected server that you name, it reads the tools again. That is the way
out when a server with a frozen tool has been fixed.
New releases of a server that starts with npx or uvx wait 14 days, so that others
can find a bad one first. The version that you use keeps running. A limit that
you set in npm or uv yourself is left alone.
Once a day, your npm asks its registry about the versions and known security
holes of the servers that start with npx, and of the packages that they use. A
named fix for a hole in the server itself does not wait.
A project's .mcp.json is not changed: you get a private entry that replaces the
shared one for you only.

Some servers list only a few tools that find and run others. The guard records
the others when it first recognizes them in results, and holds them when they
change.

guard check on lets an AI read new and changed texts before you decide, and
say if one asks for more than using the tool. It runs your Claude Code, or a
program that you name after --, in an empty folder, so give it whole paths.
The question is on its input, the answer belongs on its output, and the prompt
and the form of an answer are in prompt.txt and schema.json next to it. It only gives an opinion: nothing is let through, and you still
approve every change.

guard agent on adds a small server called mcpstet to the settings of your apps.
Your AI gets facts from it in fixed words, and cannot approve anything.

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
	// noLookup keeps npm from asking its registry.
	noLookup bool
	all      bool
	json     bool
	seen     bool
	// terminal keeps the reviews out of the browser.
	terminal bool
	// text lets the agent read texts that nobody approved.
	text bool
}

func (a app) guard(args []string) (int, error) {
	if len(args) == 0 {
		return 0, invalid(errors.New("guard needs on, off, update, review, status, agent or check; run mcpstet guard --help"))
	}
	command, rest := args[0], args[1:]
	switch command {
	case "help", "-h", "-help", "--help":
		return a.print([]byte(guardUsage), exitOK)
	case "run":
		return a.guardRun(rest)
	case "check":
		return a.guardCheck(rest)
	case "on", "off", "update", "review", "status":
	case "agent":
		if len(rest) == 0 {
			return 0, invalid(errors.New("guard agent needs on or off; run mcpstet guard --help"))
		}
		command, rest = agentCommand+rest[0], rest[1:]
		switch command {
		case agentOn, agentOff:
		case agentCommand + "help", agentCommand + "-h", agentCommand + "-help", agentCommand + "--help":
			return a.print([]byte(guardUsage), exitOK)
		default:
			return 0, invalid(fmt.Errorf("unknown command %q; run mcpstet guard --help", "guard "+command))
		}
	default:
		return 0, invalid(fmt.Errorf("unknown command %q; run mcpstet guard --help", "guard "+command))
	}
	in, err := parseGuard(command, rest)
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
	case "update":
		return a.guardUpdate(c, in)
	case agentOn:
		return a.agentOn(c, in)
	case agentOff:
		return a.agentOff(c)
	}
	return a.guardStatus(c, in)
}

func parseGuard(command string, args []string) (guardInput, error) {
	in := guardInput{timeout: defaultTimeout}
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	if command != "review" {
		flags.StringVar(&in.app, "app", "", "")
		if command != agentOn && command != agentOff {
			// The agent is told about the servers of the apps, not of a file.
			flags.StringVar(&in.config, "config", "", "")
		}
	}
	if command == "on" || command == "review" {
		flags.BoolVar(&in.terminal, "terminal", false, "")
	}
	switch command {
	case "on":
		flags.IntVar(&in.timeout, "timeout", defaultTimeout, "")
		flags.BoolVar(&in.quiet, "no-notify", false, "")
		flags.BoolVar(&in.noLookup, "no-lookup", false, "")
	case "off":
		flags.BoolVar(&in.all, "all", false, "")
	case "status":
		flags.BoolVar(&in.json, "json", false, "")
	case "review":
		flags.BoolVar(&in.seen, "seen", false, "")
	case agentOn:
		flags.BoolVar(&in.text, "text", false, "")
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
	case command == "update" && len(in.servers) == 0:
		return in, errors.New("guard update needs the name of a server")
	case slices.Contains([]string{"status", agentOn, agentOff}, command) && len(in.servers) > 0:
		return in, fmt.Errorf("guard %s takes no server name", command)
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
		ID: g.ID, Command: command, Notify: !g.Quiet, NoLookup: g.NoLookup, AskDelay: a.askDelay, CheckDelay: a.checkDelay,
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

// lasting returns the path of this program for the settings of an app.
func (a app) lasting() (string, error) {
	if a.program != nil {
		return a.program()
	}
	return guard.Program()
}

func (a app) guardOn(c computer, in guardInput) (int, error) {
	program, err := a.lasting()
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
	if err := a.goOn("stopped; no server was started"); err != nil {
		return 0, err
	}

	var changed []clients.App
	var protected []configured
	var ahead *reading
	for i, s := range chosen {
		now := ahead
		if ahead = nil; now == nil {
			now = startReading(s, in.timeout, nil)
		}
		if !now.ready() {
			a.tab.wait("Starting "+display.Line(s.Name)+" to read its tools", "The first start can take a while if it has to download the server.")
		}
		err := now.wait(a)
		if now.noRelease() {
			now, err = a.askForNewer(s, now, in.timeout)
		}
		if err == nil {
			// The next one can start while the person reads. What is held for
			// the same server in another app can change with this review.
			if i+1 < len(chosen) && chosen[i+1].ID != s.ID {
				ahead = startReading(chosen[i+1], in.timeout, nil)
			}
			err = a.protect(s, now, program, in, page.About{Command: page.GuardOn, App: appName(s.from.App), Number: i + 1, Of: len(chosen)})
		}
		if err == nil {
			if !slices.Contains(changed, s.from.App) {
				changed = append(changed, s.from.App)
			}
			protected = append(protected, s)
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
	a.sayNewVersions(protected, in.noLookup)
	for _, app := range changed {
		a.say("To use it, %s\n", restart(app))
	}
	return code, nil
}

// goOn asks whether to continue. Without a yes it returns an error that says
// what did not happen.
func (a app) goOn(stopped string) error { return a.agree("Continue?", stopped) }

// agree asks a question, and returns an error unless the answer is yes.
func (a app) agree(question, stopped string) error {
	answer, err := a.prompt(question + " [y/N]: ")
	if err != nil {
		a.say("\n")
	}
	if err != nil && err != io.EOF && !errors.Is(err, errInterrupted) {
		return failed(err)
	}
	if err != nil || !strings.EqualFold(answer, "y") && !strings.EqualFold(answer, "yes") {
		return declined(errors.New(stopped))
	}
	return nil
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
	launch guard.Launch
	// began is right before the server started, and was what was saved about its
	// releases then. releases says from when on new ones wait, if they can, and
	// dated how that was done for this reading.
	began    time.Time
	was      *guard.Releases
	releases guard.Releases
	canWait  bool
	dated    guard.Dated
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
//
// change, if any, is made to what is known about its releases first.
func startReading(s configured, timeout int, change func(r *guard.Releases, now time.Time)) *reading {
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
	r.launch = guard.Launch{Command: command, Env: env, Dir: dir}
	if err == nil {
		r.held, err = heldBefore(s.ID)
	}
	if err != nil {
		r.err = err
		close(r.done)
		return r
	}
	go func() {
		defer close(r.done)
		// Before the server starts, so that no release from after this counts.
		r.began = time.Now()
		r.was = releasesOf(s.ID)
		saved := r.was
		if s.Guard == nil && !s.Copied {
			// After guard off, its newest release counts again.
			saved = nil
		}
		r.releases, r.canWait = r.launch.Begin(saved, r.began)
		if change != nil {
			change(&r.releases, r.began)
		}
		r.dated = r.launch.Dated(r.releases, r.began)
		r.list, r.err = guard.Reader{
			Command: r.dated.Command, Env: env, Dir: dir, Version: version(),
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
	start.Package = risk.Package(read.launch.Command)
	// npm lets every release through that has no date.
	start.Waits, start.OwnLimit = !read.dated.Date.IsZero() && read.datesKnown(), read.dated.Own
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
	if read.canWait {
		if err := store.ReviewedReleases(read.was, read.releases); err != nil {
			return failed(err)
		}
	}
	options := clients.Options{Quiet: in.quiet, NoLookup: in.noLookup}
	if s.Guard != nil {
		// What the user chose before stays. This also runs after an update.
		options.Quiet, options.NoLookup = options.Quiet || s.Guard.Quiet, options.NoLookup || s.Guard.NoLookup
	}
	if err := s.from.Protect(s.Server, program, options); err != nil {
		return failed(fmt.Errorf("the tools are approved, but the guard is not in front yet: %w; run mcpstet guard on again", err))
	}
	title, lines := label+" is protected", []string{"To use it, " + restart(s.from.App)}
	if loaders != nil {
		a.say("Approved. %s is partly protected.\n%s", label, partlyProtected)
		title, lines = label+" is partly protected", append(lines, oneLine(partlyProtected))
	} else {
		a.say("Approved. %s is protected.\n", label)
	}
	if kept := chosenBefore(options, in); kept != "" {
		a.say("It keeps %s from before. To change that, run mcpstet guard off %s first.\nThe newest version then runs at once, even if it waits now.\n", kept, label)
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

// chosenBefore names the options that a server keeps without being told again.
func chosenBefore(options clients.Options, in guardInput) string {
	var kept []string
	if options.Quiet && !in.quiet {
		kept = append(kept, "--no-notify")
	}
	if options.NoLookup && !in.noLookup {
		kept = append(kept, "--no-lookup")
	}
	return strings.Join(kept, " and ")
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

// noRelease reports whether the server could not start because no release of it
// is from before the date. Call it when the reading is over.
func (r *reading) noRelease() bool {
	return r.err != nil && !r.dated.Date.IsZero() && r.launch.NoRelease(r.err)
}

// datesKnown reports whether every release is sure to have a date, or does not
// run without one.
func (r *reading) datesKnown() bool {
	return !release.Read(r.launch.Command).Node() || r.releases.PublicRegistry
}

// askForNewer asks whether a server may start with a newer release than its
// date allows, or without a date, and reads it again.
func (a app) askForNewer(s configured, r *reading, timeout int) (*reading, error) {
	label := labelOf(s.Server)
	a.tab.wait("There is a question about "+label, "Answer it in the terminal.")
	const stopped = "stopped; no release of it is old enough"
	if date := r.dated.Date; date.Before(r.began.Add(-time.Minute)) {
		a.say("\nNo release of %s from before %s could be found.\n", label, day(date))
		err := a.agree("Take its newest release instead? Later ones wait 14 days again.", stopped)
		if err == nil {
			r = startReading(s, timeout, func(r *guard.Releases, now time.Time) { *r = r.Newest(now) })
			err = r.wait(a)
			if !r.noRelease() {
				return r, err
			}
		} else if f, ok := errors.AsType[failure](err); !ok || f.code != exitDeclined {
			return r, err
		}
		a.say("\nIt can also start without a date. New versions of it then run at once.\nThat helps if this happens again and again, as with some servers that only\npublish test versions.\n")
	} else {
		a.say("\nNo release of %s could be found with a date. Some registries do not say when\na release came out. Without a date, new versions of it run at once.\n", label)
	}
	if err := a.agree("Start it without a date?", stopped); err != nil {
		return r, err
	}
	r = startReading(s, timeout, func(r *guard.Releases, _ time.Time) { r.Undated = true })
	return r, r.wait(a)
}

func day(t time.Time) string { return t.Format("2 January 2006") }

// releasesOf returns what is saved about the releases of a server, or nil.
func releasesOf(id string) *guard.Releases {
	store, err := guard.Open(id)
	if err != nil {
		return nil
	}
	defer store.Close()
	saved, _ := store.Releases()
	return saved
}

// tooYoung returns the new version that waits, if any. By a limit of the user's
// own, npm or uv decides, so none is named then.
func (v newVersions) tooYoung() (guard.Waiting, bool) {
	if !v.waits {
		return guard.Waiting{}, false
	}
	return v.releases.Waiting(time.Now())
}

// newVersions says what happens to new versions of a server's package. The
// zero value is a server that fetches none.
type newVersions struct {
	start release.Start
	// waits means that they wait 14 days, own that they wait by a limit of the
	// user's own, and ignored that they have one but their npm does not know it.
	waits, own, ignored bool
	releases            guard.Releases
	// unsaved means that the start date is missing or damaged, noLookup that npm
	// is not asked about its packages, and private that it is not asked from this
	// folder.
	unsaved, noLookup, private bool
}

func newVersionsOf(s configured) newVersions {
	// A variable that is missing here does not matter for this.
	command, env, dir, _ := s.Launch()
	v := newVersions{start: release.Read(command), noLookup: s.Guard != nil && s.Guard.NoLookup}
	if !v.start.Dated() {
		return v
	}
	now := time.Now()
	saved := releasesOf(s.ID)
	v.unsaved = saved == nil
	v.releases, _ = guard.Follow(saved, v.start, now)
	if v.noLookup {
		// What was known before is getting old.
		v.releases.Known = nil
	}
	l := guard.Launch{Command: command, Env: env, Dir: dir}
	d := l.Dated(v.releases, now)
	v.private = v.start.Node() && l.Private()
	v.waits, v.own, v.ignored = !d.Date.IsZero(), d.Own, d.Ignored
	return v
}

// perhaps means that they wait only if the registry says when they came out,
// since npm lets every release without a date through.
func (v newVersions) perhaps() bool {
	if k := v.releases.Known; k != nil {
		return false
	}
	return v.waits && v.start.Node() && (!v.releases.PublicRegistry || v.start.OtherRegistry)
}

// lines are for guard status.
func (v newVersions) lines(id string) []string {
	var out []string
	what := "new versions"
	if v.start.Loose == "" && len(v.start.Packages) > 0 {
		what = "new versions of what it uses"
	}
	switch {
	case v.start.Unclear:
		out = append(out, "MCPstet cannot tell whether this command fetches new versions, which would run at once")
	case !v.start.Fetches():
	case v.ignored:
		out = append(out, what+" run at once, because your npm "+v.releases.NPM+" does not know its setting min-release-age; update npm, then run mcpstet guard on "+id)
	case v.own:
		out = append(out, what+" run as soon as your own limit in npm or uv allows")
	case !v.waits:
		out = append(out, what+" run at once, without the 14 days")
	case v.unsaved:
		out = append(out, "it is not known since when "+what+" wait, so that starts over at its next start")
	case v.releases.Early(time.Now()):
		out = append(out, what+" run at once until "+day(v.releases.Since)+", because a clock was wrong; if that date is not right, run mcpstet guard on "+id)
	case v.releases.Known != nil && v.releases.Known.Undated:
		out = append(out, "some "+what+" can run at once, because your npm registry does not say of each one when it came out")
	case v.perhaps():
		out = append(out, what+" run after 14 days, if your npm registry says when they came out")
	default:
		if w, ok := v.tooYoung(); ok {
			name, text := waits(w)
			out = append(out, name+" "+text+"; to take it now, run mcpstet guard update "+id)
			break
		}
		out = append(out, what+" run after 14 days")
	}
	if v.waits && v.start.Node() {
		out = append(out, v.lookup()...)
	}
	if v.start.Remote {
		out = append(out, "it connects to a remote server, which can change at any time")
	}
	return out
}

// waits says how long a release waits, after its name.
func waits(w guard.Waiting) (name, text string) {
	day := "2 January"
	if until := w.Until.Local(); until.Year() != time.Now().Year() && until.Sub(time.Now()) > 60*24*time.Hour {
		day += " 2006"
	}
	return strings.TrimSpace(w.Package + " " + w.Version), "waits until " + w.Until.Local().Format(day)
}

// skipped says why a security fix did not wait, after its version.
const skipped = "did not wait, because it fixes a known security hole"

// lookup says what npm said about the packages, as far as it matters.
func (v newVersions) lookup() []string {
	var out []string
	r, now := v.releases, time.Now()
	if f, ok := r.Skipped(now); ok {
		out = append(out, f.Version+" "+skipped)
	}
	if v.private && !v.noLookup {
		out = append(out, "npm is not asked about security fixes from this folder, because the server has npm settings of its own here")
	}
	switch k := r.Known; {
	case v.noLookup:
		return append(out, "npm is not asked about security fixes, so they wait too")
	case k == nil && r.Asked.IsZero():
		// It was not asked yet.
	case k == nil:
		out = append(out, "newest version not known, because npm did not say it when it was last asked")
	default:
		if k.NoAudit {
			out = append(out, "npm could not say whether it has a known security hole, so a fix waits too")
		}
		for _, h := range k.Holes {
			switch {
			case h.Waits == guard.WaitsOld:
				out = append(out, h.Version+" has a known security hole; "+h.Fix+" fixes it, but waits, because the hole was known already when MCPstet first saw this version")
			case h.Waits == guard.WaitsTest:
				out = append(out, h.Version+" has a known security hole; "+h.Fix+" fixes it, but waits, because "+h.Version+" is a test version")
			case h.Waits == guard.WaitsRival:
				out = append(out, h.Version+" has a known security hole; "+h.Fix+" fixes it, but waits, because another new version came out before it")
			case h.Waits == guard.WaitsAgain:
				out = append(out, h.Version+" has a known security hole; "+h.Fix+" fixes it, but waits, because an earlier fix for the same hole did not")
			case slices.ContainsFunc(r.Fixed, func(f guard.Fixed) bool { return f.Version == h.Fix }):
				// Said above.
			case h.Fix == "":
				out = append(out, h.Version+" has a known security hole, and no fixed version is named")
			case v.start.Loose == "":
				out = append(out, h.Version+" has a known security hole; "+h.Fix+" fixes it, but your settings name the version")
			default:
				out = append(out, h.Version+" has a known security hole; "+h.Fix+" fixes it, but npm does not take it for this command")
			}
		}
		if k.Others > 0 {
			out = append(out, plural(k.Others, "package")+" that it uses "+map[bool]string{true: "has", false: "have"}[k.Others == 1]+" a known security hole")
		}
	}
	return out
}

// sayNewVersions says what happens from now on to the packages of servers that
// were just protected.
func (a app) sayNewVersions(servers []configured, noLookup bool) {
	var wait, perhaps, atOnce []string
	asks := false
	for _, s := range servers {
		v := newVersionsOf(s)
		label := labelOf(s.Server)
		asks = asks || v.waits && v.start.Node() && !noLookup && !v.noLookup && !v.private
		if v.perhaps() && !slices.Contains(perhaps, label) {
			perhaps = append(perhaps, label)
		}
		switch {
		case v.waits && !slices.Contains(wait, label):
			wait = append(wait, label)
		case (v.start.Fetches() || v.start.Unclear) && !v.waits && !v.own && !slices.Contains(atOnce, label):
			atOnce = append(atOnce, label)
		}
	}
	if len(wait) > 0 {
		a.say("From now on, new versions of %s wait 14 days.\n  To take one sooner: mcpstet guard update <server>\n", together(wait))
	}
	if asks {
		a.say("  A named fix for a security hole does not wait. For that, your npm asks its\n  registry once a day. To leave that out: mcpstet guard on --no-lookup\n")
	}
	if len(perhaps) > 0 {
		a.say("  For %s, this needs a registry that says when each version came out.\n  Yours may not be npm's public one, and MCPstet has not checked it.\n", together(perhaps))
	}
	if len(atOnce) > 0 {
		a.say("MCPstet cannot delay new versions of %s. If a start fetches one, it runs at once.\n", together(atOnce))
	}
}

// together joins names as in a sentence.
func together(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// guardUpdate lets servers take their newest release at the next start.
func (a app) guardUpdate(c computer, in guardInput) (int, error) {
	code := a.unreadable(c.problems)
	chosen, err := pick(c.servers(), in.servers, func(s clients.Server) bool { return s.Guard != nil || s.Copied })
	if err != nil {
		return 0, invalid(err)
	}
	var changed []clients.App
	for _, s := range chosen {
		label, v := labelOf(s.Server), newVersionsOf(s)
		switch {
		case v.start.Unclear:
			a.say("MCPstet cannot tell whether %s fetches new versions, and does not hold any back.\n", label)
			continue
		case !v.start.Fetches():
			a.say("%s does not fetch new versions when it starts, so there is nothing to take.\n", label)
			continue
		case v.own:
			a.say("%s follows your own limit in npm or uv. Change it there to take a newer version.\n", label)
			continue
		case !v.waits:
			a.say("New versions of %s do not wait. It takes the newest one at each start.\n", label)
			continue
		}
		// The version that guard status names, or else the newest one, whatever
		// that is.
		w, known := v.tooYoung()
		if known {
			err = takeVersion(s.ID, w)
		} else {
			err = a.takeNewest(s, v.releases)
		}
		if err != nil {
			code = a.oneFailed(s.Name, failed(err), code)
			continue
		}
		if known {
			name, _ := waits(w)
			a.say("%s uses %s from its next start on. Later ones wait 14 days again.\n", label, name)
		} else if v.start.Loose == "" {
			a.say("%s stays at the version in your settings, and takes the newest versions of what it uses at its next start.\n", label)
		} else {
			a.say("%s takes its newest version at its next start. Later ones wait 14 days again.\n", label)
		}
		if !slices.Contains(changed, s.from.App) {
			changed = append(changed, s.from.App)
		}
	}
	for _, app := range changed {
		a.say("To use it, %s\n", restart(app))
	}
	return code, nil
}

// takeVersion lets a version run that the person was shown.
func takeVersion(id string, w guard.Waiting) error {
	store, err := guard.Open(id)
	if err != nil {
		return err
	}
	defer store.Close()
	return store.Take(w)
}

func (a app) takeNewest(s configured, r guard.Releases) error {
	store, err := guard.Open(s.ID)
	if err != nil {
		return err
	}
	defer store.Close()
	return store.SetReleases(r.Newest(time.Now()))
}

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
	if in.all && slices.ContainsFunc(c.settings, func(s *clients.Settings) bool { return s.Agent != nil }) {
		defer a.say("The tools for your AI stay. To remove them too, run mcpstet guard agent off.\n")
	}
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
		if state, _, err := stateOf(s.ID); err == nil {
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
	SeenNotReviewed int `json:"seenNotReviewed"`
	// ApprovedVersion is what the server said its version was when its tools
	// were approved, and WaitingVersion what it said with the held changes.
	ApprovedVersion string `json:"approvedVersion,omitzero"`
	WaitingVersion  string `json:"waitingVersion,omitzero"`
	Reason          string `json:"reason,omitzero"`
	// AICheck are the lines of the AI check about what waits.
	AICheck []string `json:"aiCheck,omitzero"`

	place string
	tools int
	// newVersions says what happens to new versions of its package.
	newVersions newVersions
	// since is when the oldest of the held changes was first seen, or zero.
	since time.Time
	// full means that later tools in results are not recorded.
	full bool
	// Checked counts the tools that the client has because the AI check let
	// them through, and nobody approved.
	Checked int `json:"checked,omitzero"`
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
			if status.State != stateOpen {
				status.newVersions = newVersionsOf(s)
			}
			if status.State == stateWaiting || status.State == stateFrozen {
				status.AICheck = opinionLines(status.ID)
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
		for _, agent := range g.agents {
			a.sayAgent(agent)
		}
	}
	if line := checkStatus(); line != "" {
		a.say("\n%s\n", display.Line(line))
	}
	if !c.config {
		a.say("\nNot checked: plugin servers, claude.ai connectors, Claude Desktop extensions and other apps.\n")
	}
	return code, nil
}

// details says what the state of a server means for the person.
func (s serverStatus) details() []string {
	lines := append(s.states(), s.AICheck...)
	if s.ID != "" && offDamaged(s.ID) {
		lines = append(lines, "off.json is damaged, so your AI gets only what you approved; delete it to go on")
	}
	if s.State == stateOpen {
		return lines
	}
	return append(lines, s.newVersions.lines(s.ID)...)
}

func (s serverStatus) states() []string {
	var lines []string
	switch s.State {
	case stateProtected:
		what := plural(s.tools, "approved tool")
		if s.Checked > 0 {
			what += fmt.Sprintf(", and %d that an AI checked", s.Checked)
		}
		lines = append(lines, what)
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
	state, held, err := stateOf(s.ID)
	if err != nil {
		status.State = stateFrozen
		status.Reason = "what you approved cannot be read, so it does not start; run mcpstet guard on " + s.ID
		return status
	}
	status.tools, status.Held, status.Frozen = len(state.Approved.Tools), state.Held.Count(), state.Dangerous().Count()
	status.ApprovedVersion, status.WaitingVersion, status.since = state.Approved.Version, held.Version(), held.Since()
	status.Partly = risk.Loaders(state.Approved) != nil
	status.SeenNotReviewed, status.full = len(notReviewed(state.Found)), gate.Full(state.Found)
	status.Checked = len(state.LetThrough().Tools)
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

// deciding reports whether the AI check may let texts through for some server.
func deciding() bool {
	check, err := guard.ReadCheck()
	return err == nil && check.Decides && !check.Off()
}

// holdBack turns off a tool of a server, or its instructions if tool is "", if
// the AI check let it through or could. It can only take back.
func holdBack(id, tool string) (bool, error) {
	check, err := guard.ReadCheck()
	if err != nil || !check.On(id) || !check.Decides {
		return false, err
	}
	state, _, err := stateOf(id)
	if err != nil {
		return false, err
	}
	var there bool
	var tools []string
	if tool == "" {
		there = state.Off.Instructions || state.LetThrough().Instructions != nil || state.Held.Instructions != nil
	} else {
		let := slices.ContainsFunc(state.LetThrough().Tools, func(t catalog.Tool) bool { return t.Name == tool })
		waits, _ := state.Waits(tool)
		there, tools = let || waits || slices.Contains(state.Off.Tools, tool), []string{tool}
	}
	if !there {
		return false, nil
	}
	store, err := guard.Open(id)
	if err != nil {
		return false, err
	}
	defer store.Close()
	return true, store.TurnOff(tools, tool == "")
}

// offDamaged reports whether what was turned off cannot be read, which matters
// only while the AI check may let texts through.
func offDamaged(id string) bool {
	check, err := guard.ReadCheck()
	if err != nil || !check.On(id) || !check.Decides {
		return false
	}
	store, err := guard.Open(id)
	if err != nil {
		return false
	}
	defer store.Close()
	_, err = store.Off()
	return err != nil
}

// opinionsOf returns what the AI check said about the texts that wait for a
// server. It only reads.
func opinionsOf(id string, state gate.State) guard.Opinions {
	check, err := guard.ReadCheck()
	if err != nil || !check.On(id) {
		return guard.Opinions{}
	}
	store, err := guard.Open(id)
	if err != nil {
		return guard.Opinions{}
	}
	defer store.Close()
	return store.Opinions(check, state)
}

// opinionLines is what the AI check said about what waits for a server.
func opinionLines(id string) []string {
	state, _, err := stateOf(id)
	if err != nil {
		return nil
	}
	candidate, err := state.Candidate()
	if err != nil {
		return nil
	}
	said := opinionsOf(id, state)
	if len(said.Answers) == 0 && said.Problem == "" {
		return nil
	}
	review, err := display.Subject{
		Server: id, Approved: state.Approved, List: candidate, Held: true,
		Results:  definitions(state.Found, state.Held.Definitions),
		Opinions: said.Answers, NoOpinion: said.Problem, Decides: decidesFor(id),
	}.Review()
	if err != nil {
		return nil
	}
	var lines []string
	for _, s := range review.Opinions() {
		lines = append(lines, s.Plain())
	}
	return lines
}

// stateOf returns what is approved and held for a server, and what the file
// with the held changes says about them.
func stateOf(id string) (state gate.State, held guard.Held, err error) {
	store, err := guard.Open(id)
	if err != nil {
		return state, held, err
	}
	defer store.Close()
	if state.Approved, _, err = store.Approved(); err != nil {
		return state, held, err
	}
	if held, err = store.Held(); err != nil {
		return state, held, err
	}
	state.Held = held.Held
	state.Found, err = store.Found()
	state.Held.Definitions = state.Waiting()
	if state = store.Passed(state); state.Passing() {
		// What was let through or turned off does not wait for the person.
		state.Held = state.Left()
	}
	return state, held, err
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
