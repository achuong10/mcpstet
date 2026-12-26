package main

// guard check turns the AI check on and off, and guard status says what it did.

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/alx-chuong/mcpstet/internal/display"
	"github.com/alx-chuong/mcpstet/internal/guard"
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
		return a.checkOff(check, chosen, names)
	}
	return a.checkOn(check, ids, chosen, command)
}

func (a app) checkOff(check guard.Check, chosen, names []string) (int, error) {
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
	if len(chosen) == 0 || check.Off() {
		a.say("The AI check is off.\n")
	} else {
		a.say("The AI check is off for %s.\n", display.Line(together(names)))
	}
	return exitOK, nil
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
