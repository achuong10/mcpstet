package guard

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	jsonv2 "encoding/json/v2"

	"github.com/alx-chuong/mcpstet/internal/baseline"
	"github.com/alx-chuong/mcpstet/internal/display"
	"github.com/alx-chuong/mcpstet/internal/release"
)

const (
	releasesFile   = "releases.json"
	releasesFormat = 1

	// maxSettings is how much of a settings file of npm or uv is read.
	maxSettings = 1 << 20
	// askNPM is how long npm may take to say where its settings are.
	askNPM = 15 * time.Second
)

// The first npm that starts packages with a date, and the first one that knows
// its setting min-release-age.
var datedNPM, agingNPM = [2]int{7, 0}, [2]int{11, 10}

// Why the start date of a server is what it is.
const (
	SinceOn      = "on"      // the guard was put in front
	SinceUpdate  = "update"  // the user asked for a release that waited
	SinceFix     = "fix"     // a security fix of the package came out
	SinceCommand = "command" // another package or version was started
	SinceMissing = "missing" // no date was saved, or it could not be used
)

// Releases says from when on new releases of a server's package wait.
type Releases struct {
	// Program and Packages are what the date is for. No other part of the
	// command is kept, because it can hold secrets.
	Program  string   `json:"program"`
	Packages []string `json:"packages"`
	// Since is the start date, and Why how it came about.
	Since time.Time `json:"since"`
	Why   string    `json:"why"`
	// Undated means that no date is used, because the program or the registry
	// knows none.
	Undated bool `json:"undated,omitzero"`
	// NPM is the version of the npm that starts the packages, Settings are the
	// files in which it looks for settings, and PublicRegistry means that it
	// gets the packages from the registry that says when each release came out.
	// npm lets a release without a date through.
	NPM            string   `json:"npm,omitzero"`
	Settings       []string `json:"settings,omitzero"`
	PublicRegistry bool     `json:"publicRegistry,omitzero"`
	// Asked is when npm was last asked about the packages, and Trying when a
	// session began to. Known is what it said, or nil if it said nothing.
	Asked  time.Time `json:"asked,omitzero"`
	Trying time.Time `json:"trying,omitzero"`
	Known  *Known    `json:"known,omitzero"`
	// Used is what npm took at the last question, if it answered that in full and
	// the start date is still the same.
	Used *Used `json:"used,omitzero"`
	// Fixed are the security fixes that moved the start date, the last one at
	// the end.
	Fixed []Fixed `json:"fixed,omitzero"`
}

type releasesDocument struct {
	FormatVersion int    `json:"formatVersion"`
	Server        string `json:"server"`
	Releases      `json:",inline"`
}

// Releases returns what is saved, or nil without a file.
func (s *Store) Releases() (*Releases, error) {
	raw, err := s.raw(releasesFile)
	if raw == nil || err != nil {
		return nil, err
	}
	var doc releasesDocument
	if err := jsonv2.Unmarshal(raw, &doc, jsonv2.RejectUnknownMembers(true)); err != nil {
		return nil, fmt.Errorf("%s is damaged: %w", releasesFile, err)
	}
	if doc.FormatVersion != releasesFormat || doc.Server != s.id || doc.Since.IsZero() {
		return nil, fmt.Errorf("%s is damaged: it has another format or belongs to another server", releasesFile)
	}
	return &doc.Releases, nil
}

// SetReleases saves from when on new releases wait.
func (s *Store) SetReleases(r Releases) error {
	_, err := s.changeReleases(func(*Releases) (Releases, bool) { return r, true })
	return err
}

// ReviewedReleases saves what counted while a person read the tools. was is what
// was saved when the reading began. A guard update since then stays, and what
// npm said.
func (s *Store) ReviewedReleases(was *Releases, r Releases) error {
	_, err := s.changeReleases(func(now *Releases) (Releases, bool) {
		if now == nil || now.Program != r.Program || !slices.Equal(now.Packages, r.Packages) {
			return r, true
		}
		if moved := was == nil || !now.Since.Equal(was.Since); moved && now.Since.After(r.Since) {
			r.Since, r.Why = now.Since, now.Why
		}
		r.Asked, r.Trying, r.Known, r.Used, r.Fixed = now.Asked, now.Trying, now.Known, now.Used, now.Fixed
		return r, true
	})
	return err
}

// changeReleases replaces what is saved, unless change says that nothing is
// new. It gets nil if there is nothing that can be read.
func (s *Store) changeReleases(change func(now *Releases) (Releases, bool)) (Releases, error) {
	unlock, err := s.lock()
	if err != nil {
		return Releases{}, err
	}
	defer unlock()
	now, _ := s.Releases()
	r, changed := change(now)
	if !changed {
		return r, nil
	}
	if now != nil && !now.Since.Equal(r.Since) {
		// Another date brings other versions, which nobody has seen yet.
		r.Used = nil
	}
	data, err := display.Marshal(releasesDocument{releasesFormat, s.id, r}, baseline.MaxBytes)
	if err != nil {
		return r, err
	}
	return r, s.write(releasesFile, data, nil)
}

// begin returns the releases for a command that is started with this one for
// the first time.
func begin(start release.Start, why string, now time.Time) Releases {
	return Releases{Program: start.Program, Packages: start.Packages, Since: now.UTC().Truncate(time.Second), Why: why}
}

// Follow brings what is saved about a server in line with the command that
// starts now. changed means that it has to be saved.
func Follow(saved *Releases, start release.Start, now time.Time) (r Releases, changed bool) {
	if saved == nil {
		return begin(start, SinceMissing, now), true
	}
	if start.Same(saved.Program, saved.Packages) {
		return *saved, false
	}
	r = begin(start, SinceCommand, now)
	r.NPM, r.Settings = saved.NPM, saved.Settings
	if start.OtherVersion(saved.Program, saved.Packages) {
		// Another package can come from elsewhere, and the person did not agree
		// to do without a date for it.
		r.Undated, r.PublicRegistry = saved.Undated, saved.PublicRegistry
	}
	return r, true
}

// Early reports whether the start date is still to come, because a clock is or
// was wrong. Nothing waits until then. The date stays, since a clock that is
// wrong now would otherwise take the version in use away.
func (r Releases) Early(now time.Time) bool { return r.Since.After(now.Add(24 * time.Hour)) }

// Launch is how a server is started.
type Launch struct {
	Command []string
	// Env is the whole environment, or nil for the one of this process.
	Env []string
	// Dir is the folder that it starts in, or "" for the one of this process.
	Dir string
}

// Dated is a start with the date for its releases.
type Dated struct {
	Command []string
	// Date is zero if new releases do not wait 14 days.
	Date time.Time
	// Own means that the user's own limit counts instead. Ignored means that
	// they have one, but that their npm is too old for it.
	Own, Ignored bool
}

// Dated adds the date to the command, if new releases wait.
func (l Launch) Dated(r Releases, now time.Time) Dated {
	start := release.Read(l.Command)
	if !start.Dated() || r.Undated {
		return Dated{Command: l.Command}
	}
	if limit := l.limit(start, r.Settings); limit != "" {
		// Not ours instead, since a newer npm stops if it finds both.
		ignored := limit == release.MinReleaseAge && older(r.NPM, agingNPM)
		return Dated{Command: l.Command, Own: !ignored, Ignored: ignored}
	}
	date := release.Date(r.Since, now)
	return Dated{Command: start.With(l.Command, date), Date: date}
}

// older reports whether a version is known and from before another one.
func older(version string, than [2]int) bool {
	var v [2]int
	n, _ := fmt.Sscanf(version, "%d.%d", &v[0], &v[1])
	return n == 2 && slices.Compare(v[:], than[:]) < 0
}

// limit returns the name of a limit for releases that the user set in the
// command, a variable or a settings file, or "". npm stops if it finds two
// limits, and uv would use ours alone.
func (l Launch) limit(start release.Start, known []string) string {
	env := l.Env
	if env == nil {
		env = os.Environ()
	}
	found := ""
	// One that every npm knows counts more.
	take := func(name string) {
		if found == "" || name != "" && name != release.MinReleaseAge {
			found = name
		}
	}
	take(start.Limit)
	for _, variable := range env {
		take(start.LimitOf(variable))
	}
	paths := l.uvSettings(env)
	if start.Node() {
		paths = append(l.npmSettings(start, env), known...)
	}
	for _, path := range append(paths, start.Settings...) {
		if f, err := os.Open(l.path(path)); err == nil {
			text, _ := io.ReadAll(io.LimitReader(f, maxSettings))
			f.Close()
			take(start.LimitIn(text))
		}
	}
	return found
}

// path returns a path as the server's folder has it.
func (l Launch) path(name string) string {
	if filepath.IsAbs(name) {
		return name
	}
	return filepath.Join(l.Dir, name)
}

// npmSettings are the files where npm looks for settings, apart from the ones
// that only npm knows.
func (l Launch) npmSettings(start release.Start, env []string) []string {
	var paths []string
	for _, name := range []string{"npm_config_userconfig", "NPM_CONFIG_USERCONFIG", "npm_config_globalconfig", "NPM_CONFIG_GLOBALCONFIG"} {
		if path, ok := lookupEnv(env, name); ok && path != "" {
			paths = append(paths, path)
		}
	}
	if home := homeOf(env); home != "" {
		paths = append(paths, filepath.Join(home, ".npmrc"))
	}
	for _, folder := range l.npmProjects(start) {
		paths = append(paths, filepath.Join(folder, ".npmrc"))
	}
	return paths
}

// npmProjects returns the folder that npm takes for the project, as npm finds
// it: the nearest one with a package.json or node_modules. Those above it that
// have workspaces are there too, since it can be one of them.
func (l Launch) npmProjects(start release.Start) []string {
	if start.Folder != "" {
		return []string{l.path(start.Folder)}
	}
	first, err := filepath.Abs(l.Dir)
	if err != nil {
		return nil
	}
	var out []string
	for dir := first; ; {
		text, err := os.ReadFile(filepath.Join(dir, "package.json"))
		_, modules := os.Stat(filepath.Join(dir, "node_modules"))
		if out == nil && (err == nil || modules == nil) || err == nil && bytes.Contains(text, []byte(`"workspaces"`)) {
			out = append(out, dir)
		}
		up := filepath.Dir(dir)
		if up == dir {
			break
		}
		dir = up
	}
	if out == nil {
		return []string{first}
	}
	return out
}

// uvSettings are the files where uv looks for settings when it runs a tool.
func (l Launch) uvSettings(env []string) []string {
	if path, ok := lookupEnv(env, "UV_CONFIG_FILE"); ok && path != "" {
		return []string{path}
	}
	var paths []string
	in := func(name string, more ...string) {
		if folder, ok := lookupEnv(env, name); ok && folder != "" {
			paths = append(paths, filepath.Join(append(append([]string{folder}, more...), "uv", "uv.toml")...))
		}
	}
	if runtime.GOOS == "windows" {
		in("APPDATA")
		in("PROGRAMDATA")
		return paths
	}
	in("XDG_CONFIG_HOME")
	in("HOME", ".config")
	if folders, ok := lookupEnv(env, "XDG_CONFIG_DIRS"); ok {
		for _, folder := range filepath.SplitList(folders) {
			paths = append(paths, filepath.Join(folder, "uv", "uv.toml"))
		}
	}
	return append(paths, "/etc/xdg/uv/uv.toml", "/etc/uv/uv.toml")
}

func homeOf(env []string) string {
	name := "HOME"
	if runtime.GOOS == "windows" {
		name = "USERPROFILE"
	}
	home, _ := lookupEnv(env, name)
	return home
}

// Begin works out the releases for a server before guard on reads its tools.
// saved is what was saved for it while it was protected, or nil. It asks npm
// where its settings are, which takes a moment.
func (l Launch) Begin(saved *Releases, now time.Time) (Releases, bool) {
	start := release.Read(l.Command)
	if !start.Dated() {
		return Releases{}, false
	}
	r := begin(start, SinceOn, now)
	if saved != nil && !saved.Early(now) {
		if kept, changed := Follow(saved, start, now); !changed {
			r = kept
		}
	}
	// This is the place to find out again whether a date works.
	r.Undated, r.NPM, r.Settings, r.PublicRegistry = false, "", nil, false
	if start.Node() {
		if said, err := l.askNPM(start); err == nil {
			r.NPM, r.Settings, r.PublicRegistry = said.version, said.settings, said.public
			r.Undated = r.NPM == "" || older(r.NPM, datedNPM)
		}
	}
	return r, true
}

// Newest makes the newest releases count from now on.
func (r Releases) Newest(now time.Time) Releases {
	r.Since, r.Why = now.UTC().Truncate(time.Second), SinceUpdate
	return r
}

// NoRelease reports whether a reading failed because no release was old enough,
// or because the registry gives no dates.
func (l Launch) NoRelease(err error) bool {
	failed, ok := errors.AsType[*ReadError](err)
	return ok && release.Read(l.Command).NoRelease(failed.Tail)
}

// npmAnswer is what npm says about itself.
type npmAnswer struct {
	// version is empty for an npm before version 7, which answers only one
	// question at a time.
	version  string
	settings []string
	// public means that all packages come from npm's public registry.
	public bool
}

// askNPM asks the npm of this command. It only reads its settings for that.
func (l Launch) askNPM(r release.Start) (npmAnswer, error) {
	env := l.Env
	if env == nil {
		env = os.Environ()
	}
	command := []string{r.Beside(l.Command, "npm"), "config", "get", "userconfig", "globalconfig", "npm-version", "registry"}
	for _, p := range r.Packages {
		if scope, _, ok := strings.Cut(p, "/"); ok {
			command = append(command, scope+":registry")
		}
	}
	p, err := start(launch{
		command: append(command, r.Options()...),
		// It would ask the registry whether there is a newer npm.
		env: append(slices.Clone(env), "npm_config_update_notifier=false"), dir: l.Dir,
	})
	if err != nil {
		return npmAnswer{}, err
	}
	timer := time.AfterFunc(askNPM, p.kill)
	defer timer.Stop()
	said, registry := npmAnswer{}, false
	said.public = !r.OtherRegistry
	lines := bufio.NewScanner(io.LimitReader(p.out, maxSettings))
	for lines.Scan() {
		key, value, _ := strings.Cut(strings.TrimSpace(lines.Text()), "=")
		switch {
		case key == "userconfig" || key == "globalconfig":
			if filepath.IsAbs(value) {
				said.settings = append(said.settings, value)
			}
		case key == "npm-version":
			said.version = value
		case key == "registry":
			registry = true
			said.public = said.public && release.PublicRegistry(value)
		case strings.HasSuffix(key, ":registry") && value != "undefined":
			said.public = said.public && release.PublicRegistry(value)
		}
	}
	if code := p.wait(); code != 0 {
		return npmAnswer{}, fmt.Errorf("npm ended with code %d", code)
	}
	said.public = said.public && registry
	return said, nil
}

// dated returns the command to start, with the date for its releases. What
// is saved about them follows the command.
func (s *session) dated(l Launch) []string {
	start := release.Read(l.Command)
	if !start.Dated() {
		return l.Command
	}
	saved, err := s.store.Releases()
	if err != nil {
		s.note("%s: %v; new releases wait from now on", s.ID, err)
	}
	now := time.Now()
	r, changed := Follow(saved, start, now)
	if changed {
		// Once more, since another program can have saved it in the meantime.
		again, err := s.store.changeReleases(func(saved *Releases) (Releases, bool) { return Follow(saved, start, now) })
		if err == nil {
			r = again
		} else {
			s.note("%s: cannot save from when on new releases wait, so the newest one starts: %v", s.ID, err)
		}
	}
	if r.Early(now) {
		s.note("%s: new releases do not wait before %s, because a clock was wrong; if that date is not right, run mcpstet guard on %s", s.ID, r.Since.Format("2 January 2006"), s.ID)
	}
	d := l.Dated(r, now)
	if s.date = d.Date; (d.Date.IsZero() || s.NoLookup) && r.Known != nil {
		// Nothing waits any more, or nobody asks any more what does.
		s.store.changeReleases(func(r *Releases) (Releases, bool) {
			if r == nil {
				return Releases{}, false
			}
			out := *r
			out.Known, out.Used, out.Asked = nil, nil, time.Time{}
			return out, true
		})
	}
	return d.Command
}
