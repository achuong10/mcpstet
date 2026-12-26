package main

// guard check turns the AI check on and off, and guard status says what it did.
// Below that is what guard review shows about it: what it let through, which a
// person can look at, approve or turn off, and what is turned off.

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/alx-chuong/mcpstet/internal/catalog"
	"github.com/alx-chuong/mcpstet/internal/display"
	"github.com/alx-chuong/mcpstet/internal/gate"
	"github.com/alx-chuong/mcpstet/internal/guard"
	"github.com/alx-chuong/mcpstet/internal/page"
)

func (a app) guardCheck(args []string) (int, error) {
	usage := errors.New("guard check needs on or off; run mcpstet guard --help")
	if len(args) == 0 {
		return 0, invalid(usage)
	}
	verb, names := args[0], args[1:]
	switch verb {
	case "help", "-h", "-help", "--help":
		return a.print([]byte(guardUsage), exitOK)
	case "on", "off":
	default:
		return 0, invalid(usage)
	}
	var command []string
	if i := slices.Index(names, "--"); i >= 0 {
		names, command = names[:i], names[i+1:]
		if verb == "off" || len(command) == 0 {
			return 0, invalid(errors.New("only guard check on takes a program after --"))
		}
	}
	for _, name := range names {
		switch {
		case name == "-h" || name == "-help" || name == "--help":
			return a.print([]byte(guardUsage), exitOK)
		case strings.HasPrefix(name, "-"):
			return 0, invalid(fmt.Errorf("unknown option %q; run mcpstet guard --help", name))
		}
	}
	ids, err := guard.IDs()
	if err != nil {
		return 0, failed(err)
	}
	var chosen []string
	for _, name := range names {
		found := matching(ids, name)
		switch {
		case len(found) == 0:
			return 0, invalid(fmt.Errorf("no server %q is protected; run mcpstet guard status", name))
		case len(found) > 1:
			return 0, invalid(fmt.Errorf("%d servers are named %s; use one of these instead: %s", len(found), name, strings.Join(found, ", ")))
		}
		chosen = append(chosen, found[0])
	}
	check, err := guard.ReadCheck()
	if err != nil {
		// Starting over is the way out of a file that cannot be read.
		fmt.Fprintf(a.stderr, "mcpstet: %s\n", display.Line(err.Error()))
		check = guard.Check{}
	}
	if verb == "off" {
		return a.checkOff(check, ids, chosen, names)
	}
	return a.checkOn(check, ids, chosen, command)
}

func (a app) checkOff(check guard.Check, ids, chosen, names []string) (int, error) {
	if len(chosen) == 0 {
		check = guard.Check{}
	} else if check.Set() {
		check.Servers = maps.Clone(check.Servers)
		if check.Servers == nil {
			check.Servers = map[string]bool{}
		}
		for _, id := range chosen {
			check.Servers[id] = false
		}
	}
	if err := guard.WriteCheck(check); err != nil {
		return 0, failed(err)
	}
	// Turning it off ends what it let through, so that nothing comes back unread
	// if it is turned on again.
	if len(chosen) > 0 {
		ids = chosen
	}
	if err := endPassing(ids); err != nil {
		return 0, failed(err)
	}
	if len(chosen) == 0 || check.Off() {
		a.say("The AI check is off.\n")
	} else {
		a.say("The AI check is off for %s.\n", display.Line(together(names)))
	}
	return exitOK, nil
}

func endPassing(ids []string) error {
	for _, id := range ids {
		store, err := guard.Open(id)
		if err != nil {
			return err
		}
		err = store.EndPassing()
		store.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func (a app) checkOn(check guard.Check, ids, chosen, command []string) (int, error) {
	if err := a.confirm.ready(); err != nil {
		return 0, failed(err)
	}
	// With no program named, the one in use stays, and else it is Claude Code.
	if len(command) > 0 {
		program, err := guard.Find(command[0])
		if err != nil {
			return 0, failed(fmt.Errorf("%s cannot be started: %w", command[0], err))
		}
		check.Claude, check.Command = "", append([]string{program}, command[1:]...)
	} else if !check.Set() {
		program, err := findClaude()
		if err != nil {
			return 0, failed(errors.New("Claude Code was not found; name another program with mcpstet guard check on -- <command>"))
		}
		if ext := strings.ToLower(filepath.Ext(program)); runtime.GOOS == "windows" && (ext == ".cmd" || ext == ".bat") {
			return 0, failed(fmt.Errorf("%s is a script, which cannot be given the form of an answer; install Claude Code as a program", program))
		}
		check.Claude = program
	}
	// What is asked here is a yes to an opinion, not to letting texts through.
	check.Decides = false
	if len(chosen) == 0 {
		check.All, check.Servers = true, nil
	} else {
		check.Servers = maps.Clone(check.Servers)
		if check.Servers == nil {
			check.Servers = map[string]bool{}
		}
		for _, id := range chosen {
			check.Servers[id] = true
		}
	}
	runs, gets, costs := check.Claude+" (Claude Code)", "Anthropic, or the service that your Claude Code settings name", "It uses your own Claude plan"
	warning := ""
	if len(check.Command) > 0 {
		runs, gets, costs = words(check.Command), "whoever that program sends them to", "It can cost what that program costs"
		warning = "MCPstet cannot take tools away from this program. Name one that has none,\nbecause the texts can tell it what to do.\n\n"
	}
	a.say(`
The AI check reads new and changed texts of your servers before you decide
about them, and says if one asks your AI for more than using the tool.

  Program:  %s
  Reads:    the new texts, the approved ones next to them, and the names of
            the other tools, of %s
  Goes to:  %s
  Cost:     %s, at most 5 runs a day for each server.

It only gives an opinion. Nothing is let through, and you still approve every
change. It can be wrong, and a text can be written to fool it.

%s`, display.Line(runs), display.Line(checkedServers(check, ids)), gets, costs, warning)
	if err := a.agree("Turn the AI check on?", "the AI check was not turned on"); err != nil {
		return 0, err
	}
	if err := guard.WriteCheck(check); err != nil {
		return 0, failed(err)
	}
	a.say("The AI check is on. It reads what waits while your apps run the servers.\nTo turn it off, run mcpstet guard check off.\n")
	return exitOK, nil
}

// checkedServers says which servers a check reads.
func checkedServers(check guard.Check, ids []string) string {
	var on, off []string
	for _, id := range ids {
		if check.On(id) {
			on = append(on, labelAmong(ids, id))
		} else {
			off = append(off, labelAmong(ids, id))
		}
	}
	switch {
	case !check.All && len(on) == 0:
		return "no server that is protected now"
	case !check.All:
		return together(on)
	case len(off) > 0:
		return "every protected server but " + together(off) + ", also those you protect later"
	}
	return "every protected server, also those you protect later"
}

// findClaude returns the path of Claude Code. Its own installer puts it in a
// folder that is not always on the PATH.
func findClaude() (string, error) {
	program, err := guard.Find("claude")
	if err != nil {
		if home, noHome := os.UserHomeDir(); noHome == nil {
			program, err = guard.Find(filepath.Join(home, ".local", "bin", "claude"))
		}
	}
	return program, err
}

// checkStatus is the line about the AI check at the end of guard status, or ""
// if it is off.
func checkStatus() string {
	check, err := guard.ReadCheck()
	if err != nil {
		return "AI check: " + err.Error() + "."
	}
	if check.Off() {
		return ""
	}
	ids, err := guard.IDs()
	if err != nil {
		return ""
	}
	on := slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return !check.On(id) })
	var last time.Time
	for _, id := range on {
		if at := lastCheck(id); at.After(last) {
			last = at
		}
	}
	where := ""
	switch {
	case len(on) == 0 && check.All:
		where = " for new servers only"
	case len(on) == 0:
		where = " for no server that is protected now"
	case !check.All || len(on) < len(ids):
		named := make([]string, len(on))
		for i, id := range on {
			named[i] = labelAmong(ids, id)
		}
		where = " for " + together(named)
	}
	program := "Claude Code"
	if len(check.Command) > 0 {
		program = words(check.Command)
	}
	when := " No run yet."
	if !last.IsZero() {
		when = " Last run " + last.Local().Format("2 January") + "."
	}
	return "AI check: on" + where + ", with " + program + "." + when
}

func lastCheck(id string) time.Time {
	store, err := guard.Open(id)
	if err != nil {
		return time.Time{}
	}
	defer store.Close()
	return store.LastCheck()
}

// decidesFor reports whether the AI check may let texts of a server through.
func decidesFor(id string) bool {
	check, err := guard.ReadCheck()
	return err == nil && check.On(id) && check.Decides
}

// offRow is something of a server that is turned off.
type offRow struct {
	id string
	// tool is "" for the instructions.
	tool string
}

// checkedRows are the rows about the AI check, as they are now.
type checkedRows struct {
	uses, off []page.Checked
	// passed and turned say what the rows stand for.
	passed map[string]decision
	turned map[string]offRow
}

// checkedState is what is known about a server that the AI check may decide
// for.
func checkedState(id string) (state gate.State, raw []byte, says string, err error) {
	store, err := guard.Open(id)
	if err != nil {
		return state, nil, "", err
	}
	defer store.Close()
	approved, raw, err := store.Approved()
	if err != nil {
		return state, nil, "", err
	}
	held, err := store.Held()
	if err != nil {
		return state, nil, "", err
	}
	found, err := store.Found()
	if err != nil {
		return state, nil, "", err
	}
	state = store.Passed(gate.State{Approved: approved, Held: held.Held, Found: found, Verdicts: gate.Verdicts{}})
	return state, raw, cmp.Or(held.Version(), approved.Version), nil
}

// passedOf returns what the client has that only the AI check let through, as
// at most two decisions: what is new, and what changed.
func passedOf(id, label string) ([]decision, error) {
	if !decidesFor(id) {
		return nil, nil
	}
	state, raw, says, err := checkedState(id)
	if err != nil {
		return nil, err
	}
	let := state.LetThrough()
	var fresh, changed gate.Held
	for _, t := range let.Tools {
		if slices.ContainsFunc(state.Approved.Tools, func(a catalog.Tool) bool { return a.Name == t.Name }) {
			changed.Tools = append(changed.Tools, t)
		} else {
			fresh.Tools = append(fresh.Tools, t)
		}
	}
	if i := let.Instructions; i != nil && state.Approved.Instructions == nil {
		fresh.Instructions = i
	} else {
		changed.Instructions = i
	}
	var out []decision
	for i, part := range []gate.Held{fresh, changed} {
		if part.Count() == 0 {
			continue
		}
		old := i == 1
		said, err := saidAbout(id, state, part)
		if err != nil {
			return nil, err
		}
		review, err := display.Subject{Server: label, Approved: state.Approved, List: state.Shown(part), Held: true, Opinions: said, Decides: true}.Review()
		if err != nil {
			return nil, err
		}
		sub := state
		sub.Held = part
		out = append(out, decision{
			id: id, label: label, part: part, shown: state, rawApproved: raw, says: says,
			passed: true, old: old, loaders: newLoaders(sub), review: review, text: spokenAgainst(passedText(part, old), said),
			about: page.About{Command: page.GuardPassed, Old: old, App: appName(appOf(id)), Number: 1, Of: 1, Notes: partlyNote(newLoaders(sub))},
		})
	}
	return out, nil
}

// saidAbout is what the AI check said about texts that it let through.
func saidAbout(id string, state gate.State, part gate.Held) (guard.Answers, error) {
	store, err := guard.Open(id)
	if err != nil {
		return nil, err
	}
	defer store.Close()
	return store.Said(state, part), nil
}

// spokenAgainst adds to the line of a row that a later run of the AI check
// spoke against what it had let through. It stays in use.
func spokenAgainst(line display.Sentence, said guard.Answers) display.Sentence {
	for _, a := range said {
		if a.Raises() {
			line.Text += ". The AI check has spoken against it since"
			line.Level = display.LevelLook
			break
		}
	}
	return line
}

// maxNamed is how many tools a row names.
const maxNamed = 3

// passedText is the line of a row about what was let through. old means that it
// changed what was approved.
func passedText(part gate.Held, old bool) display.Sentence {
	var names, quoted []string
	for _, t := range part.Tools {
		if len(names) < maxNamed {
			names, quoted = append(names, t.Name), append(quoted, "%q")
		}
	}
	list := strings.Join(quoted, ", ")
	if more := len(part.Tools) - len(names); more > 0 {
		list += fmt.Sprintf(" and %d more", more)
	}
	var text string
	switch n := len(part.Tools); {
	case n == 0 && old:
		text = "The instructions changed"
	case n == 0:
		text = "New instructions"
	case n == 1 && old:
		text = list + " changed"
	case n == 1:
		text = "New tool " + list
	case old:
		text = fmt.Sprintf("%d tools changed: %s", n, list)
	default:
		text = fmt.Sprintf("%d new tools: %s", n, list)
	}
	if len(part.Tools) > 0 && part.Instructions != nil {
		text += ", and the instructions"
	}
	return display.Sentence{Text: text, Names: names}
}

// buttons are what a row about what was let through offers.
func buttons(d decision) (look, turn string) {
	look, turn = "Look at it", "Turn off"
	if d.part.Count() > 1 {
		look = "Look at them"
	}
	if d.old {
		turn = "Use the old one"
	}
	return look, turn
}

// checkedNow returns the rows about the AI check, also what was done with them
// in this run.
func (r *reviewing) checkedNow() checkedRows {
	c := checkedRows{passed: map[string]decision{}, turned: map[string]offRow{}}
	for _, id := range r.chosen {
		label := r.labelOf(id)
		ds, err := passedOf(id, label)
		if err != nil && !r.failed[id] {
			r.failed[id] = true
			r.code = r.oneFailed(label, err, r.code)
		}
		for _, d := range ds {
			look, turn := buttons(d)
			c.passed[d.row()] = d
			c.uses = append(c.uses, page.Checked{Row: page.NewRow(d.row(), label, d.text, d.version(), ""), Look: look, Turn: turn})
		}
		if !decidesFor(id) {
			continue
		}
		state, _, _, err := checkedState(id)
		if err != nil {
			continue
		}
		add := func(tool, text string, names ...string) {
			row := versionRow(id, "off", tool)
			if r.turnedOff[row] {
				// It stays where it was turned off.
				return
			}
			c.turned[row] = offRow{id, tool}
			c.off = append(c.off, page.Checked{Row: page.NewRow(row, label, display.Sentence{Text: text, Names: names}, row, ""), Turn: "Turn on"})
		}
		for _, name := range state.Off.Tools {
			add(name, "%q", name)
		}
		if state.Off.Instructions {
			add("", "Its instructions")
		}
	}
	// What was decided keeps its place.
	c.uses = append(c.uses, r.usesDone...)
	c.off = append(c.off, r.offDone...)
	inPlace := func(a, b page.Checked) int {
		return cmp.Or(strings.Compare(a.Server, b.Server), strings.Compare(a.ID, b.ID))
	}
	slices.SortStableFunc(c.uses, inPlace)
	slices.SortStableFunc(c.off, inPlace)
	return c
}

// turnOff turns off what a row about passed texts stands for.
func (r *reviewing) turnOff(d decision) error {
	store, err := guard.Open(d.id)
	if err != nil {
		return failed(err)
	}
	defer store.Close()
	var names []string
	for _, t := range d.part.Tools {
		names = append(names, t.Name)
		r.turnedOff[versionRow(d.id, "off", t.Name)] = true
	}
	if d.part.Instructions != nil {
		r.turnedOff[versionRow(d.id, "off", "")] = true
	}
	if err := store.TurnOff(names, d.part.Instructions != nil); err != nil {
		return failed(err)
	}
	text := "Off until you turn it on"
	switch {
	case d.old:
		text = "Your AI gets the version you approved, until you turn the new one on"
	case d.part.Count() > 1:
		text = "Off until you turn them on"
	}
	r.doneWith(d, text)
	r.say("%s: %s.\n", d.label, text)
	return nil
}

// doneWith keeps the row of a passed decision in the list, with what happened.
func (r *reviewing) doneWith(d decision, text string) {
	r.usesDone = append(r.usesDone, page.Checked{Row: page.NewRow(d.row(), d.label, d.text, d.version(), text)})
}

// turnOn lets the AI check read something again.
func (r *reviewing) turnOn(row page.Checked, what offRow) error {
	store, err := guard.Open(what.id)
	if err != nil {
		return failed(err)
	}
	defer store.Close()
	var tools []string
	if what.tool != "" {
		tools = []string{what.tool}
	}
	if err := store.TurnOn(tools, what.tool == ""); err != nil {
		return failed(err)
	}
	delete(r.turnedOff, row.ID)
	row.Decided, row.Turn = "The AI check reads it first", ""
	r.offDone = append(r.offDone, row)
	r.say("%s: it is on again. The AI check reads it first.\n", row.Server)
	return nil
}

// turn does what the button of a row does.
func (r *reviewing) turn(c checkedRows, id string) error {
	if d, ok := c.passed[id]; ok {
		return r.turnOff(d)
	}
	i := slices.IndexFunc(c.off, func(row page.Checked) bool { return row.ID == id })
	what, ok := c.turned[id]
	if i < 0 || !ok {
		return nil
	}
	return r.turnOn(c.off[i], what)
}

// stoppedText is the line of a row that the AI check asks a person about. The
// second result is false for other rows.
func stoppedText(r display.Review) (display.Sentence, bool) {
	lines := r.Opinions()
	if len(lines) == 0 || lines[0].Level != display.LevelLook {
		return display.Sentence{}, false
	}
	if len(r.Items) != 1 || r.Items[0].Title != "" || r.Items[0].State != "new" || r.Items[0].Opinion() == nil {
		return lines[0], true
	}
	says := strings.TrimPrefix(r.Items[0].Opinion().Sentence(false, 1), "AI opinion: ")
	return display.Sentence{Text: "New tool %q is off. The AI check says: " + says, Names: r.Items[0].Names, Level: display.LevelLook}, true
}
