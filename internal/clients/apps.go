package clients

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// App is a program that starts MCP servers from a settings file.
type App string

const (
	ClaudeCode    App = "claude-code"
	ClaudeDesktop App = "claude-desktop"
	Cursor        App = "cursor"
	// OtherFile stands for a file named with --config that belongs to none of
	// them.
	OtherFile App = "file"
)

// Apps are the ones that Find looks for, in order.
var Apps = []App{ClaudeCode, ClaudeDesktop, Cursor}

func (a App) String() string {
	switch a {
	case ClaudeCode:
		return "Claude Code"
	case ClaudeDesktop:
		return "Claude Desktop"
	case Cursor:
		return "Cursor"
	}
	return "another file"
}

// Place is a settings file that an app may have.
type Place struct {
	App App
	// File can have a * for a folder that was not found.
	File string

	// own marks Claude Code's own settings, which also name projects.
	own bool
	// shared marks a list that a project shares, which guard on leaves alone.
	shared bool
	// pattern means that File is no real path, and left that the app no longer
	// reads it.
	pattern, left bool
	err           error
}

// Problem is a settings file that could not be read.
type Problem struct {
	App  App
	File string
	Err  error
}

// Places returns where Find looks, in order.
func Places(cwd string) []Place {
	home, err := os.UserHomeDir()
	if err != nil {
		err = fmt.Errorf("cannot find your home folder: %w", err)
	}
	folder := os.Getenv("CLAUDE_CONFIG_DIR")
	code := Place{App: ClaudeCode, own: true}
	if folder == "" {
		folder, code.err = home, err
	}
	code.File = filepath.Join(folder, ".claude.json")
	places := append([]Place{code}, desktopPlaces(home, err)...)

	places = append(places, Place{App: Cursor, File: filepath.Join(home, ".cursor", "mcp.json"), err: err})
	if project := cursorProject(cwd, home); project != "" {
		places = append(places, Place{App: Cursor, File: filepath.Join(project, ".cursor", "mcp.json"), shared: true})
	}
	return places
}

const desktopFile = "claude_desktop_config.json"

func desktopPlaces(home string, homeErr error) []Place {
	switch runtime.GOOS {
	case "windows":
		var places []Place
		local, roaming := os.Getenv("LOCALAPPDATA"), os.Getenv("APPDATA")
		if local != "" {
			places = append(places, below(filepath.Join(local, "Claude-Data"), "claude_")...)
		}
		if roaming != "" {
			places = append(places, desktopPlace(filepath.Join(roaming, "Claude")))
		}
		if local != "" {
			places = append(places, below(filepath.Join(local, "Packages"), "Claude_", "LocalCache", "Roaming", "Claude")...)
		}
		return places
	case "darwin":
		return []Place{{App: ClaudeDesktop, File: filepath.Join(home, "Library", "Application Support", "Claude", desktopFile), err: homeErr}}
	}
	if config := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(config) {
		return []Place{{App: ClaudeDesktop, File: filepath.Join(config, "Claude", desktopFile)}}
	}
	return []Place{{App: ClaudeDesktop, File: filepath.Join(home, ".config", "Claude", desktopFile), err: homeErr}}
}

// below returns the place in each folder in parent whose name starts with
// prefix.
func below(parent, prefix string, rest ...string) []Place {
	at := func(name string) string { return filepath.Join(append([]string{parent, name}, rest...)...) }
	var places []Place
	entries, err := os.ReadDir(parent)
	for _, e := range entries {
		if name := e.Name(); len(name) > len(prefix) && strings.EqualFold(name[:len(prefix)], prefix) {
			places = append(places, desktopPlace(at(name)))
		}
	}
	if places == nil {
		p := Place{App: ClaudeDesktop, File: filepath.Join(at(prefix+"*"), desktopFile), pattern: true}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			p.err = err
		}
		places = append(places, p)
	}
	return places
}

// desktopPlace returns the settings in one of Claude Desktop's folders. When it
// moves its data, it leaves a file with a name like this behind.
func desktopPlace(folder string) Place {
	entries, _ := os.ReadDir(folder)
	left := slices.ContainsFunc(entries, func(e fs.DirEntry) bool { return strings.HasPrefix(e.Name(), ".user-data-left.") })
	return Place{App: ClaudeDesktop, File: filepath.Join(folder, desktopFile), left: left}
}

// cursorProject returns the closest folder with .cursor or .git, or "". The
// home folder has a .cursor of its own and is no project, and neither is
// anything above it.
func cursorProject(cwd, home string) string {
	for folder := cwd; ; folder = filepath.Dir(folder) {
		if sameFile(folder, home) {
			return ""
		}
		for _, name := range []string{".cursor", ".git"} {
			if _, err := os.Stat(filepath.Join(folder, name)); err == nil {
				return folder
			}
		}
		if folder == filepath.Dir(folder) {
			return ""
		}
	}
}

func sameFile(a, b string) bool {
	one, err1 := os.Stat(a)
	two, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(one, two)
}

// Find reads the settings of every app on this computer. A file that cannot be
// read is a Problem and does not stop the others.
func Find(cwd string) ([]*Settings, []Problem) {
	var found []*Settings
	var problems []Problem
	desktops := 0
	for _, p := range Places(cwd) {
		err := p.err
		if err == nil {
			if p.pattern || p.left || slices.ContainsFunc(found, func(s *Settings) bool { return s.App == p.App && sameFile(s.File, p.File) }) {
				continue
			}
			_, err = os.Stat(p.File)
		}
		if errors.Is(err, fs.ErrNotExist) {
			if s := neverStarted(p, cwd); s != nil {
				found = append(found, s)
			}
			continue
		}
		var s *Settings
		if err == nil {
			s, err = p.load(cwd)
		}
		if err != nil {
			problems = append(problems, Problem{p.App, p.File, err})
			continue
		}
		if p.App == ClaudeDesktop {
			switch desktops++; desktops {
			case 1:
			case 2:
				s.Title += ", packaged app"
			default:
				s.Title += fmt.Sprintf(", packaged app %d", desktops-1)
			}
		}
		if p.shared {
			s.leaveShared()
		}
		found = append(found, s)
	}
	return found, problems
}

// neverStarted returns the servers that a project shares, if Claude Code has no
// settings yet that could hold a private entry.
func neverStarted(p Place, cwd string) *Settings {
	if !p.own {
		return nil
	}
	root, _ := findProject(cwd)
	shared, err := readShared(root)
	if len(shared) == 0 && err == nil {
		return nil
	}
	s := &Settings{App: p.App, File: p.File, Title: p.App.String(), cwd: cwd}
	if err != nil {
		s.add(Server{Name: sharedFile, Scope: Shared, Project: root, Reason: "MCPstet cannot read this file"})
	}
	for _, name := range sortedKeys(shared) {
		server := s.server(name, Shared, root, shared[name])
		if server.Guard = nil; server.Reason == "" {
			server.Reason = "Claude Code has not been started on this computer, so there is no place for a private entry. Start it once and run this again"
		}
		s.add(server)
	}
	return s
}

// leaveShared marks the servers of a list that a project shares. Cursor has no
// private entry that replaces a shared one, and a guard in this file would
// break the server for everyone without MCPstet.
func (s *Settings) leaveShared() {
	file := s.File
	if short, err := filepath.Rel(s.cwd, file); err == nil {
		file = short
	}
	file = filepath.ToSlash(file)
	if strings.Contains(file, " ") {
		file = `"` + file + `"`
	}
	for i := range s.Servers {
		if v := &s.Servers[i]; v.Guard == nil && v.Reason == "" {
			v.Reason = "it is in the project's shared .cursor/mcp.json; to protect it, move it to ~/.cursor/mcp.json, or run mcpstet guard on --config " + file + " if only you use this file"
		}
	}
}

// Load reads the servers in one settings file. If it is a file that Find looks
// at, it is read as that app's. cwd is the current folder.
func Load(file, cwd string) (*Settings, error) {
	file, err := filepath.Abs(file)
	if err != nil {
		return nil, err
	}
	// Another file can be a project's too.
	p := Place{App: OtherFile, File: file, shared: true}
	root, _ := findProject(cwd)
	known := append(Places(cwd), Place{App: ClaudeCode, File: filepath.Join(filepath.FromSlash(root), sharedFile), shared: true})
	for _, k := range known {
		if !k.pattern && sameFile(k.File, file) {
			p.App, p.own, p.shared = k.App, k.own, k.shared
			break
		}
	}
	return p.load(cwd)
}

// launchFolder returns where the app starts a server that belongs to no
// project of Claude Code, or "" for the current folder.
func (s Server) launchFolder() string {
	home, err := os.UserHomeDir()
	switch {
	case s.app == Cursor && s.workspace != "":
		return s.workspace
	case err == nil && (s.app == Cursor || s.app == ClaudeDesktop):
		return home
	}
	return ""
}

// fill replaces the variables in text as the app does.
func (s Server) fill(text string) (string, error) {
	switch s.app {
	case ClaudeDesktop:
		return text, nil
	case Cursor:
		return expandCursor(text, s.workspace, os.LookupEnv)
	}
	return expand(text, os.LookupEnv)
}
