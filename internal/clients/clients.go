// Package clients finds the MCP servers in the settings of Claude Code, Claude
// Desktop and Cursor, and puts the guard in front of them. It changes single entries and leaves every other byte
// of the settings as it was.
package clients

import (
	"bytes"
	"crypto/rand"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/alx-chuong/mcpstet/internal/files"
	"github.com/alx-chuong/mcpstet/internal/jsonedit"
)

// sharedFile is the server list that a project shares through Git.
const sharedFile = ".mcp.json"

// ErrChanged means the settings of a server are not the reviewed ones.
var ErrChanged = errors.New("its settings changed in the meantime; nothing was written")

// Scope is where a server is configured.
type Scope string

const (
	// User servers work in every project.
	User Scope = "user"
	// Local servers are private to the user and to one project.
	Local Scope = "local"
	// Shared servers are in a project's .mcp.json. The guard protects one with
	// a private copy of its entry, which Claude Code uses instead.
	Shared Scope = "shared"
	// File servers are in a file with nothing but a list of servers.
	File Scope = "file"
)

// Server is one configured server.
type Server struct {
	Name  string
	Scope Scope
	// Project is the project folder, with forward slashes, or "".
	Project string
	ID      string

	// Command, Args and Env are the original ones, before any ${NAME} in them
	// is filled in.
	Command string
	Args    []string
	Env     map[string]string

	// Guard is nil if the guard is not in front of the server.
	Guard *Guarded
	// Reason says why MCPstet does not or cannot protect the server.
	Reason string
	// Fixable means that guard on can remove the reason.
	Fixable bool
	// Old is the command that a private copy still runs, if the shared entry
	// has changed since.
	Old []string
	// OldEnv is the environment that copy gives it.
	OldEnv map[string]string
	// Copied means that the settings hold a private copy of a shared entry. The
	// guard may still be missing where Claude Code spells the path differently.
	Copied bool

	// EnvFile is a file with more variables that the app loads, or "". MCPstet
	// does not read it.
	EnvFile string

	raw         jsontext.Value
	fingerprint string
	app         App
	workspace   string
}

// Settings are the servers of one settings file, and of the projects it names.
type Settings struct {
	App  App
	File string
	// Title is what a person knows the file by.
	Title string
	// Servers does not include MCPstet's own, which is Agent, or nil.
	Servers []Server
	Agent   *Agent

	cwd string
	// ofProject marks a list that a project shares, or can share.
	ofProject bool
	// workspace is Cursor's current project, or "".
	workspace string
}

// document is the part of Claude Code's settings that matters here.
type document struct {
	MCPServers map[string]jsontext.Value `json:"mcpServers"`
	Projects   map[string]project        `json:"projects"`
}

type project struct {
	MCPServers       map[string]jsontext.Value `json:"mcpServers"`
	DisabledServers  []string                  `json:"disabledMcpServers"`
	DisabledMCPJSONs []string                  `json:"disabledMcpjsonServers"`
}

// lenient reads settings, which other programs write.
var lenient = jsontext.AllowInvalidUTF8(true)

// load reads the file with its top-level mcpServers and, in Claude Code's own
// settings, the projects.
func (p Place) load(cwd string) (*Settings, error) {
	s := &Settings{App: p.App, File: p.File, Title: p.App.String(), cwd: cwd, ofProject: p.shared}
	switch p.App {
	case OtherFile:
		s.Title = p.File
	case Cursor:
		home, _ := os.UserHomeDir()
		s.workspace = cursorProject(cwd, home)
	}
	_, data, err := readSettings(s.File)
	if err != nil {
		return nil, err
	}
	var doc document
	if err := jsonv2.Unmarshal(data, &doc, lenient); err != nil {
		return nil, fmt.Errorf("cannot read %s: %w", s.File, err)
	}
	scope := File
	if p.own {
		scope = User
	}
	for _, name := range sortedKeys(doc.MCPServers) {
		// A project must not be able to hide a server under this name.
		if a := readAgent(name, doc.MCPServers[name]); a != nil && !p.shared {
			s.Agent = a
			continue
		}
		s.add(s.server(name, scope, "", doc.MCPServers[name]))
	}
	if p.own {
		s.projects(doc.Projects)
	}
	return s, nil
}

func (s *Settings) add(server Server) { s.Servers = append(s.Servers, server) }

func (s *Settings) server(name string, scope Scope, folder string, raw jsontext.Value) Server {
	server := Server{Name: name, Scope: scope, Project: folder, raw: raw, app: s.App, workspace: s.workspace}
	e, g, reason := readEntry(raw)
	server.Command, server.Args, server.Env = e.Command, e.Args, e.Env
	server.Guard, server.Reason = g, reason
	if s.App == Cursor {
		// Anything but a text is Cursor's to complain about.
		jsonv2.Unmarshal(e.EnvFile, &server.EnvFile)
	}
	key := folder
	if scope == Shared {
		key = fold(folder)
	}
	server.ID = newID(name, fold(filepath.ToSlash(s.File)), string(scope), key)
	if g != nil {
		server.ID = g.ID
	}
	return server
}

// projects adds the servers of every project: first the private ones, then
// those in .mcp.json.
func (s *Settings) projects(known map[string]project) {
	root, main := findProject(s.cwd)
	// Claude Code tells apart paths that differ only in case, and Windows
	// programs do not agree on the case of the drive letter.
	spellings := map[string][]string{}
	for _, folder := range sortedKeys(known) {
		spellings[fold(folder)] = append(spellings[fold(folder)], folder)
	}
	if spellings[fold(root)] == nil {
		spellings[fold(root)] = []string{root}
	}
	for _, key := range sortedKeys(spellings) {
		folders := spellings[key]
		shared, err := readShared(folders[0])
		copies := map[string][]Server{}
		own := map[string]int{}
		for _, folder := range folders {
			for _, name := range sortedKeys(known[folder].MCPServers) {
				server := s.server(name, Local, folder, known[folder].MCPServers[name])
				if server.Guard != nil && server.Guard.Shared != "" {
					copies[name] = append(copies[name], server)
					continue
				}
				own[name]++
				s.add(server)
			}
		}
		if key == fold(root) && main != "" {
			// The private entries of the main checkout count here too, and are
			// listed there.
			for folder, p := range known {
				for name := range p.MCPServers {
					if fold(folder) == fold(main) {
						delete(shared, name)
					}
				}
			}
		}
		if err != nil {
			s.add(Server{Name: sharedFile, Scope: Shared, Project: folders[0], Reason: "MCPstet cannot read this file"})
		}
		for _, name := range sortedKeys(shared) {
			s.add(s.shared(name, folders, shared[name], copies[name], own[name], known, key == fold(root), main))
			delete(copies, name)
		}
		for _, name := range sortedKeys(copies) {
			// The shared entry is gone. The copy still runs.
			server := copies[name][0]
			server.Scope, server.Copied = Shared, true
			if err == nil {
				server.Reason = "it is no longer in " + sharedFile + ", but your private copy still runs; guard off removes it"
			}
			s.add(server)
		}
	}
}

// shared describes a server in .mcp.json together with its private copies.
func (s *Settings) shared(name string, folders []string, raw jsontext.Value, copies []Server, own int, known map[string]project, current bool, main string) Server {
	server := s.server(name, Shared, folders[0], raw)
	if server.Guard != nil {
		// Only the user's own settings can say that the guard is in front.
		server.Guard, server.Reason = nil, "the shared entry itself runs mcpstet guard, which works for one person only"
	}
	if server.Reason == "" {
		var err error
		if server.fingerprint, err = fingerprint(raw); err != nil {
			server.Reason = "MCPstet cannot read its settings"
		}
	}
	if server.Reason != "" {
		if len(copies) > 0 {
			reason := server.Reason
			server = copies[0]
			server.Scope, server.Copied = Shared, true
			server.Reason = "its entry in " + sharedFile + " has changed, and the old entry still runs; guard off removes your private copy, but the new entry cannot be protected: " + reason
		}
		return server
	}
	if len(copies) > 0 {
		server.Guard, server.ID, server.Copied = copies[0].Guard, copies[0].ID, true
		server.Fixable = current && main == ""
		for _, c := range copies {
			if c.Guard.Shared != server.fingerprint {
				server.Old, server.OldEnv = append([]string{c.Command}, c.Args...), c.Env
				server.Reason = "its entry in " + sharedFile + " has changed, and the old entry still runs; run mcpstet guard on again in " + folders[0]
			}
		}
		if len(copies)+own < len(folders) {
			server.Guard = nil
			server.Reason = "it is protected only in some sessions, because Claude Code also knows the project under another spelling of its path; run mcpstet guard on again in " + folders[0]
		}
		return server
	}
	switch {
	case own == len(folders):
		server.Reason = "it is not in use: your own server with the same name replaces it"
	case disabled(name, folders, known):
		server.Reason = "it is turned off in Claude Code"
	case current && main != "":
		server.Reason = "this folder is a Git worktree or submodule; run mcpstet guard on in " + main
	case current:
		server.Reason, server.Fixable = "run mcpstet guard on to protect it", true
	default:
		server.Reason = "run mcpstet guard on in " + folders[0]
	}
	return server
}

// disabled reports whether the user turned a shared server off. A private copy
// would turn it on again.
func disabled(name string, folders []string, known map[string]project) bool {
	for _, folder := range folders {
		p := known[folder]
		if slices.Contains(p.DisabledMCPJSONs, name) || slices.Contains(p.DisabledServers, name) {
			return true
		}
	}
	for _, file := range []string{"settings.json", "settings.local.json"} {
		data, err := os.ReadFile(filepath.Join(filepath.FromSlash(folders[0]), ".claude", file))
		var p project
		if err == nil && jsonv2.Unmarshal(bytes.TrimPrefix(data, byteOrderMark), &p, lenient) == nil && slices.Contains(p.DisabledMCPJSONs, name) {
			return true
		}
	}
	return false
}

// CanProtect reports whether guard on can put the guard in front.
func (s Server) CanProtect() bool { return s.Reason == "" || s.Fixable }

// Launch returns how the client starts the original server, with the
// environment of this process.
func (s Server) Launch() (command, env []string, dir string, err error) {
	fill := func(text string) string {
		filled, missing := s.fill(text)
		err = errors.Join(err, missing)
		return filled
	}
	command = append(command, fill(s.Command))
	for _, arg := range s.Args {
		command = append(command, fill(arg))
	}
	env = os.Environ()
	for _, name := range sortedKeys(s.Env) {
		env = append(env, name+"="+fill(s.Env[name]))
	}
	dir = s.launchFolder()
	if s.Project != "" {
		dir = filepath.FromSlash(s.Project)
		if info, statErr := os.Stat(dir); statErr != nil || !info.IsDir() {
			err = errors.Join(err, fmt.Errorf("its project folder %s is gone", dir))
		}
	}
	return command, env, dir, err
}

// Protect puts the guard in front of a server. The entry must still be the one
// that Load returned.
func (s *Settings) Protect(server Server, program string, options Options) error {
	g := Guarded{Program: program, ID: server.ID, Options: options}
	if server.Scope != Shared {
		return s.edit(server, func(data []byte, path []string) ([]byte, error) {
			return change(data, path, server, func(raw []byte) ([]byte, error) {
				if server.Guard != nil {
					var err error
					if raw, err = unwrap(raw); err != nil {
						return nil, err
					}
				}
				return wrap(raw, g)
			})
		})
	}
	shared, err := readShared(server.Project)
	if err != nil {
		return err
	}
	if now, err := fingerprint(shared[server.Name]); err != nil || now != server.fingerprint {
		return ErrChanged
	}
	g.Shared = server.fingerprint
	entry := server.raw.Clone()
	if err := entry.Compact(); err != nil {
		return err
	}
	if entry, err = wrap(entry, g); err != nil {
		return err
	}
	return s.edit(server, func(data []byte, path []string) ([]byte, error) {
		at, exists, err := jsonedit.Find(data, path...)
		if err != nil || exists && !isCopy(at.Of(data)) {
			return data, err // or the user's own entry
		}
		return put(data, entry, path...)
	})
}

// Unprotect takes the guard away and leaves the original entry.
func (s *Settings) Unprotect(server Server) error {
	if server.Scope != Shared {
		return s.edit(server, func(data []byte, path []string) ([]byte, error) { return change(data, path, server, unwrap) })
	}
	return s.edit(server, func(data []byte, path []string) ([]byte, error) {
		at, ok, err := jsonedit.Find(data, path...)
		if err != nil || !ok || !isCopy(at.Of(data)) {
			return data, err // or the user's own entry
		}
		list, _, err := jsonedit.Find(data, path[:len(path)-1]...)
		if err != nil {
			return nil, err
		}
		if data, err = jsonedit.Remove(data, list, server.Name); err != nil {
			return nil, err
		}
		// Protect may have added the project itself.
		folder, _, err := jsonedit.Find(data, path[:2]...)
		if err != nil || !onlyEmptyServers(folder.Of(data)) {
			return data, err
		}
		projects, _, err := jsonedit.Find(data, path[:1]...)
		if err != nil {
			return nil, err
		}
		return jsonedit.Remove(data, projects, path[1])
	})
}

// onlyEmptyServers reports whether a project holds nothing but an empty
// mcpServers.
func onlyEmptyServers(project []byte) bool {
	var members map[string]map[string]jsontext.Value
	err := jsonv2.Unmarshal(project, &members, lenient)
	servers, ok := members["mcpServers"]
	return err == nil && ok && len(members) == 1 && len(servers) == 0
}

// isCopy reports whether a private entry is the guard's copy of a shared one.
func isCopy(raw jsontext.Value) bool {
	_, g, _ := readEntry(raw)
	return g != nil && g.Shared != ""
}

// change edits the entry of a server that is not shared.
func change(data []byte, path []string, server Server, edit func([]byte) ([]byte, error)) ([]byte, error) {
	at, ok, err := jsonedit.Find(data, path...)
	if err != nil {
		return nil, err
	}
	if !ok || !bytes.Equal(at.Of(data), server.raw) {
		return nil, ErrChanged
	}
	entry, err := edit(at.Of(data).Clone())
	if err != nil {
		return nil, err
	}
	return jsonedit.Replace(data, at, entry), nil
}

// put sets a value and adds the objects on the way to it.
func put(data, value []byte, path ...string) ([]byte, error) {
	for i, name := range path {
		at, ok, err := jsonedit.Find(data, path[:i]...)
		if err != nil || !ok {
			return nil, errors.Join(err, fmt.Errorf("%q is missing", path[:i]))
		}
		last := i == len(path)-1
		if _, exists, err := jsonedit.Find(data, path[:i+1]...); err != nil {
			return nil, err
		} else if exists && !last {
			continue
		}
		next := []byte("{}")
		if last {
			next = value
		}
		if data, err = jsonedit.Set(data, at, name, next); err != nil {
			return nil, err
		}
	}
	return data, nil
}

// spellings returns every path under which Claude Code may look up a project.
// On Windows that is each one it already knows, and both cases of the drive
// letter, since a terminal and an editor often differ in it.
func spellings(data []byte, folder string) ([]string, error) {
	folders := []string{folder}
	if runtime.GOOS != "windows" {
		return folders, nil
	}
	var doc document
	if err := jsonv2.Unmarshal(data, &doc, lenient); err != nil {
		return nil, err
	}
	for _, known := range sortedKeys(doc.Projects) {
		if fold(known) == fold(folder) {
			folders = append(folders, known)
		}
	}
	if len(folder) > 1 && folder[1] == ':' {
		folders = append(folders, strings.ToUpper(folder[:1])+folder[1:], strings.ToLower(folder[:1])+folder[1:])
	}
	slices.Sort(folders)
	return slices.Compact(folders), nil
}

// places returns the path of every entry that guard on or off may change for a
// server.
func places(data []byte, server Server) ([][]string, error) {
	var folders []string
	switch server.Scope {
	case Local:
		folders = []string{server.Project}
	case Shared:
		var err error
		if folders, err = spellings(data, server.Project); err != nil {
			return nil, err
		}
	default:
		return [][]string{{"mcpServers", server.Name}}, nil
	}
	var paths [][]string
	for _, folder := range folders {
		paths = append(paths, []string{"projects", folder, "mcpServers", server.Name})
	}
	return paths, nil
}

// sameOutside reports whether two versions of the settings differ only at the
// given paths. Objects that were added on the way to one do not count.
func sameOutside(before, after []byte, paths [][]string) bool {
	below := map[string][][]string{}
	for _, path := range paths {
		if len(path) == 0 {
			return true
		}
		below[path[0]] = append(below[path[0]], path[1:])
	}
	_, old, err1 := object(before)
	_, now, err2 := object(after)
	if err1 != nil || err2 != nil || len(paths) == 0 {
		return bytes.Equal(before, after)
	}
	for _, m := range slices.Concat(old, now) {
		was, inOld := jsonedit.Field(old, m.Name)
		is, inNow := jsonedit.Field(now, m.Name)
		a, b := jsontext.Value("{}"), jsontext.Value("{}")
		if inOld {
			a = was.Of(before)
		}
		if inNow {
			b = is.Of(after)
		}
		if rest, chosen := below[m.Name]; chosen && !sameOutside(a, b, rest) || !chosen && (inOld != inNow || !bytes.Equal(a, b)) {
			return false
		}
	}
	return true
}

// Writable returns an error if MCPstet must not change the settings file.
func (s *Settings) Writable() error {
	info, err := os.Lstat(s.File)
	if err == nil && !info.Mode().IsRegular() {
		err = fmt.Errorf("%s is a link, so MCPstet does not change it", s.File)
	}
	return err
}

// edit changes the entries of a server and replaces the settings file in one
// step. Claude Code can write it at any time, so it is read again here and
// checked once more right before.
func (s *Settings) edit(server Server, change func(data []byte, path []string) ([]byte, error)) error {
	if err := s.Writable(); err != nil {
		return err
	}
	info, err := os.Lstat(s.File)
	if err != nil {
		return err
	}
	mark, before, err := readSettings(s.File)
	if err != nil {
		return err
	}
	paths, err := places(before, server)
	if err != nil {
		return err
	}
	after := slices.Clone(before)
	for _, path := range paths {
		if after, err = change(after, path); err != nil {
			return err
		}
	}
	if bytes.Equal(after, before) {
		return nil
	}
	if _, err := jsonedit.Whole(after); err != nil {
		return fmt.Errorf("the changed settings would not be valid: %w", err)
	}
	if !sameOutside(before, after, paths) {
		return errors.New("the change would reach other settings; nothing was written")
	}
	temporary := s.File + ".mcpstet-" + rand.Text() + ".tmp"
	f, err := os.OpenFile(temporary, os.O_CREATE|os.O_EXCL|os.O_WRONLY, info.Mode().Perm())
	if err != nil {
		return err
	}
	_, err = f.Write(slices.Concat(mark, after))
	err = errors.Join(err, f.Sync(), f.Close())
	if err == nil && runtime.GOOS != "windows" {
		// The mode above is subject to the umask.
		err = os.Chmod(temporary, info.Mode().Perm())
	}
	if err == nil {
		// Windows refuses this while another program has the file open, and
		// that program may be writing it. So every try looks again.
		err = files.Retry(func() error {
			now, err := os.ReadFile(s.File)
			if err != nil {
				return err
			}
			if !bytes.Equal(now, slices.Concat(mark, before)) {
				return fmt.Errorf("%s changed at the same moment; try again", s.File)
			}
			return os.Rename(temporary, s.File)
		})
	}
	if err != nil {
		os.Remove(temporary)
	}
	return err
}

// byteOrderMark can start a file that a Windows program wrote. The apps ignore
// it.
var byteOrderMark = []byte("\uFEFF")

// readSettings returns the byte order mark, if there is one, and the rest.
func readSettings(file string) (mark, data []byte, err error) {
	if data, err = os.ReadFile(file); err != nil {
		return nil, nil, err
	}
	if rest, ok := bytes.CutPrefix(data, byteOrderMark); ok {
		mark, data = byteOrderMark, rest
	}
	if _, err := jsonedit.Whole(data); err != nil {
		return nil, nil, fmt.Errorf("%s is not valid JSON: %w", file, err)
	}
	return mark, data, nil
}

// readShared returns the servers in a project's .mcp.json. A missing file has
// none.
func readShared(folder string) (map[string]jsontext.Value, error) {
	data, err := os.ReadFile(filepath.Join(filepath.FromSlash(folder), sharedFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var doc document
	err = jsonv2.Unmarshal(bytes.TrimPrefix(data, byteOrderMark), &doc)
	return doc.MCPServers, err
}

// findProject returns the folder that Claude Code takes as the project: the
// closest one with .git, or the current one. main is set if .git is a file,
// which is so in a worktree or submodule. Claude Code then uses the entries of
// the main checkout.
func findProject(cwd string) (root, main string) {
	for folder := cwd; ; folder = filepath.Dir(folder) {
		git := filepath.Join(folder, ".git")
		info, err := os.Lstat(git)
		switch {
		case err == nil && info.Mode().IsRegular():
			main = "its main checkout"
			if data, err := os.ReadFile(git); err == nil {
				target := filepath.ToSlash(strings.TrimSpace(strings.TrimPrefix(string(data), "gitdir:")))
				if before, _, ok := strings.Cut(target, "/.git/"); ok && filepath.IsAbs(filepath.FromSlash(before)) {
					main = before
				}
			}
			return filepath.ToSlash(folder), main
		case err == nil:
			return filepath.ToSlash(folder), ""
		case folder == filepath.Dir(folder):
			return filepath.ToSlash(cwd), ""
		}
	}
}

// fold makes paths comparable where the file system ignores case.
func fold(path string) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
