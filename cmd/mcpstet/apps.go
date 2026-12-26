package main

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/alx-chuong/mcpstet/internal/catalog"
	"github.com/alx-chuong/mcpstet/internal/clients"
	"github.com/alx-chuong/mcpstet/internal/display"
)

// computer is what guard on, off and status work on: the settings of the apps
// they were asked about.
type computer struct {
	cwd  string
	apps []clients.App // empty with --config
	// config means that one file was named.
	config   bool
	settings []*clients.Settings
	problems []clients.Problem
}

// configured is a server and the settings it is in.
type configured struct {
	clients.Server
	from *clients.Settings
}

func look(in guardInput) (computer, error) {
	c := computer{config: in.config != "", apps: clients.Apps}
	var err error
	if c.cwd, err = os.Getwd(); err != nil {
		return c, err
	}
	if c.config {
		s, err := clients.Load(in.config, c.cwd)
		c.apps, c.settings = nil, []*clients.Settings{s}
		return c, err
	}
	c.settings, c.problems = clients.Find(c.cwd)
	if in.app != "" {
		c.apps = []clients.App{clients.App(in.app)}
		c.settings = slices.DeleteFunc(c.settings, func(s *clients.Settings) bool { return s.App != c.apps[0] })
		c.problems = slices.DeleteFunc(c.problems, func(p clients.Problem) bool { return p.App != c.apps[0] })
	}
	return c, nil
}

func (c computer) servers() []configured {
	var out []configured
	for _, s := range c.settings {
		for _, server := range s.Servers {
			out = append(out, configured{server, s})
		}
	}
	return out
}

// unreadable prints what could not be read. It returns the exit code so far.
func (a app) unreadable(problems []clients.Problem) int {
	for _, p := range problems {
		text := p.Err.Error()
		if !strings.Contains(text, p.File) {
			text = p.File + ": " + text
		}
		fmt.Fprintf(a.stderr, "mcpstet: %s: %s\n", p.App, display.Line(text))
	}
	if len(problems) > 0 {
		return exitFailed
	}
	return exitOK
}

// noneFound says so if there are no settings at all.
func (a app) noneFound(c computer) bool {
	if len(c.settings) > 0 || len(c.problems) > 0 {
		return false
	}
	names := make([]string, len(c.apps))
	for i, app := range c.apps {
		names[i] = app.String()
	}
	last := len(names) - 1
	text := names[last]
	if last > 0 {
		text = strings.Join(names[:last], ", ") + " or " + text
	}
	a.say("No settings of %s on this computer. MCPstet looked for:\n", text)
	for _, p := range clients.Places(c.cwd) {
		if slices.Contains(c.apps, p.App) {
			a.say("  %s\n", display.Line(p.File))
		}
	}
	return true
}

// group is what one heading stands for.
type group struct {
	title   string
	servers []configured
	agents  []clients.Agent
	found   bool // its settings exist
	broken  bool // some of them cannot be read
}

// groups sorts the servers by where a person knows them from, and names every
// app that was looked for.
func (c computer) groups() []group {
	var out []group
	at := func(title string) *group {
		for i := range out {
			if out[i].title == title {
				return &out[i]
			}
		}
		out = append(out, group{title: title})
		return &out[len(out)-1]
	}
	add := func(s *clients.Settings) {
		g := at(s.Title)
		g.found = true
		for _, server := range s.Servers {
			g.servers = append(g.servers, configured{server, s})
		}
		if s.Agent != nil {
			g.agents = append(g.agents, *s.Agent)
		}
	}
	for _, app := range c.apps {
		at(app.String())
		for _, s := range c.settings {
			if s.App == app {
				add(s)
			}
		}
		for _, p := range c.problems {
			if p.App == app {
				at(app.String()).broken = true
			}
		}
	}
	if c.config {
		add(c.settings[0])
	}
	return out
}

// sayServers lists the servers that guard on is about to start.
func (a app) sayServers(c computer, chosen []configured, named bool) {
	for _, g := range c.groups() {
		servers := slices.DeleteFunc(slices.Clone(g.servers), func(s configured) bool {
			return !slices.ContainsFunc(chosen, s.is)
		})
		if len(servers) == 0 && (named || !g.found) {
			continue
		}
		a.say("%s\n", display.Line(g.title))
		if len(servers) == 0 {
			if slices.ContainsFunc(g.servers, func(s configured) bool { return s.Guard != nil }) {
				a.say("  nothing new to protect\n")
			} else {
				a.say("  nothing to protect\n")
			}
		}
		for _, s := range servers {
			a.say("  %-16s %s\n", display.Line(s.Name), words(append([]string{s.Command}, s.Args...)))
			if s.Scope == clients.Local || s.Scope == clients.Shared {
				a.say("      %s\n", place(s))
			}
			if len(s.Env) > 0 {
				// They can make a harmless command run something else.
				a.say("      with the environment variables %s\n", display.Line(strings.Join(slices.Sorted(maps.Keys(s.Env)), ", ")))
			}
			if s.Old != nil {
				a.say("%s\n", restarted(s.Server))
			}
		}
	}
}

// is reports whether both are the same entry. An entry that was copied from one
// app to another has the same id in both.
func (s configured) is(other configured) bool {
	return s.ID == other.ID && s.Name == other.Name && s.from.File == other.from.File && s.Scope == other.Scope && s.Project == other.Project
}

// restart says how an app gets to use the guard.
func restart(app clients.App) string {
	switch app {
	case clients.ClaudeCode:
		return "reconnect with /mcp in Claude Code, or restart Claude Code."
	case clients.ClaudeDesktop:
		return "quit Claude Desktop completely and open it again."
	case clients.Cursor:
		return "restart Cursor."
	}
	return "restart the program that reads this settings file."
}

// appOf finds the app that uses a protected server.
func appOf(id string) clients.App {
	for _, s := range protectedHere() {
		if s.ID == id {
			return s.from.App
		}
	}
	return clients.OtherFile
}

// protectedHere returns the protected servers in the settings that are found
// from here, each once.
func protectedHere() []configured {
	cwd, err := os.Getwd()
	if err != nil {
		return nil
	}
	settings, _ := clients.Find(cwd)
	var out []configured
	for _, s := range (computer{settings: settings}).servers() {
		if s.Guard != nil && !slices.ContainsFunc(out, func(o configured) bool { return o.ID == s.ID }) {
			out = append(out, s)
		}
	}
	return out
}

// useReviewed says how to get the tools that were just approved.
func useReviewed(id, label string) string {
	switch appOf(id) {
	case clients.ClaudeCode:
		return "Reconnect " + label + " with /mcp in Claude Code to use it."
	case clients.ClaudeDesktop:
		return "Quit Claude Desktop completely and open it again to use it."
	case clients.Cursor:
		return "Restart Cursor to use it."
	}
	return "Restart the program that uses " + label + "."
}

// sameList returns a note if the same server with the same list is approved in
// another place.
func sameList(s clients.Server, list *catalog.Catalog) []display.Note {
	cwd, err := os.Getwd()
	if err != nil {
		return nil
	}
	settings, _ := clients.Find(cwd)
	names := slices.Sorted(maps.Keys(s.Env))
	for _, other := range (computer{settings: settings}).servers() {
		if other.Guard == nil || other.ID == s.ID || other.Command != s.Command || !slices.Equal(other.Args, s.Args) ||
			!slices.Equal(slices.Sorted(maps.Keys(other.Env)), names) {
			continue
		}
		approved, _, err := approvedBefore(other.ID)
		if err == nil && approved != nil && approved.Digest() == list.Digest() {
			return []display.Note{{Text: fmt.Sprintf("Same list as %q in %s, which you approved.", labelOf(other.Server), other.from.App)}}
		}
	}
	return nil
}

// labelOf is the name of a server if a person can be asked to type it, or else
// its id.
func labelOf(s clients.Server) string {
	if typeable.MatchString(s.Name) {
		return s.Name
	}
	return s.ID
}

// checkApp checks the value of --app.
func checkApp(in guardInput) error {
	switch {
	case in.app == "":
		return nil
	case !slices.Contains(clients.Apps, clients.App(in.app)):
		return errors.New("--app must be claude-code, claude-desktop or cursor")
	case in.config != "":
		return errors.New("--app and --config cannot be used together")
	}
	return nil
}
