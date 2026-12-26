package guard

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/alx-chuong/mcpstet/internal/files"
	"github.com/alx-chuong/mcpstet/internal/release"
)

const (
	// askEvery is how often npm is asked about the packages of a server. The
	// question starts askDelay after the server, so that the two do not slow each
	// other down, and a session looks every askTick whether it is time again.
	askEvery = 24 * time.Hour
	askDelay = 10 * time.Second
	askTick  = 10 * time.Minute
	// askTotal is how long npm may take for all answers. After askLease another
	// session may ask, because the one that began is gone.
	askTotal = 5 * time.Minute
	askLease = 10 * time.Minute

	// maxAnswer limits one answer of npm.
	maxAnswer = 32 << 20
	// maxAsked is how many packages of one command npm is asked about, and
	// maxFixes how many fixes are tried in one day.
	maxAsked, maxFixes = 5, 3
	// maxFixed is how many moves of the start date are remembered, and maxShown
	// how many holes.
	maxFixed, maxShown = 50, 20
)

// Known is what npm last said about the packages of a server. The versions are
// from a registry, but have the form of one.
type Known struct {
	// InUse is the version of the first package that starts with the date, or ""
	// if npm could not work it out.
	InUse string `json:"inUse,omitzero"`
	// Newest is the version that would start without a date, and Released when it
	// came out. Package is its name, if the command has several.
	Newest   string    `json:"newest,omitzero"`
	Released time.Time `json:"released,omitzero"`
	Package  string    `json:"package,omitzero"`
	// Undated means that the registry does not say of each version when it came
	// out, and npm lets such a version through.
	Undated bool `json:"undated,omitzero"`
	// Holes are the known security holes of the packages themselves, and Others
	// is how many packages that they use have one. NoAudit means that npm could
	// not say.
	Holes   []Hole `json:"holes,omitzero"`
	Others  int    `json:"others,omitzero"`
	NoAudit bool   `json:"noAudit,omitzero"`
}

// Hole is a known security hole in the version that is in use.
type Hole struct {
	Version string `json:"version"`
	// Fix is the release that the entry names, if it is out. Waits is why it
	// waits like every other release, or "".
	Fix   string `json:"fix,omitzero"`
	Waits string `json:"waits,omitzero"`
}

// Why a named fix waits.
const (
	WaitsAgain = "again" // the entry moved the start date before
	WaitsOld   = "old"   // the hole is no news for the version in use
	WaitsRival = "rival" // another young release would come in with it
	WaitsTest  = "test"  // a test version is in use, for which not every database gives all entries
)

// Used says which version of each package npm took at the last question that it
// answered in full. Old names the entries that were there already when npm took
// this version for the first time. They never move the start date: somebody who
// took over the package can lead npm to a version with an old hole, by a tag or
// by taking versions back, and then publish the fix that the entry names. Only
// an entry that comes while the version is in use is news, and nobody can make
// one up.
type Used struct {
	Versions map[string]string `json:"versions"`
	Old      []string          `json:"old,omitzero"`
}

func entry(h release.Hole) string { return h.Package + " " + h.ID }

// next returns what is saved after npm took these versions, with these holes.
// was can be nil.
func (was *Used) next(versions map[string]string, holes []release.Hole) *Used {
	now, same := &Used{Versions: versions}, func(name string) bool {
		return was != nil && versions[name] != "" && was.Versions[name] == versions[name]
	}
	if was != nil {
		for _, old := range was.Old {
			// It stays old if the database leaves it out for a day.
			if name, _, _ := strings.Cut(old, " "); same(name) {
				now.Old = append(now.Old, old)
			}
		}
	}
	for _, h := range holes {
		if !same(h.Package) {
			now.Old = append(now.Old, entry(h))
		}
	}
	return now
}

// news reports whether an entry came while the version was in use.
func (u *Used) news(h release.Hole) bool { return !slices.Contains(u.Old, entry(h)) }

// rival reports whether another young release would come in with a fix: a
// version of the same package that nobody named, or any one of another package
// in the command. A tag can name it later. One with the same hole does not
// count.
func rival(published map[string]release.Published, h release.Hole, fix string, date, from time.Time) bool {
	for name, p := range published {
		for _, v := range p.Between(date, from) {
			if name != h.Package || v != fix && !h.In(v) {
				return true
			}
		}
	}
	return false
}

// Fixed is a security fix that moved the start date.
type Fixed struct {
	// ID names the entry about the hole. Each one moves the date once.
	ID       string    `json:"id"`
	Version  string    `json:"version"`
	Released time.Time `json:"released"`
}

// Waiting is a release that is too young to run.
type Waiting struct {
	Version  string
	Package  string
	Released time.Time
	// Until is when it can run.
	Until time.Time
}

// Waiting returns the newest release if it waits.
func (r Releases) Waiting(now time.Time) (Waiting, bool) {
	k := r.Known
	if r.Undated || k == nil || k.Newest == "" || !k.Released.After(release.Date(r.Since, now)) {
		return Waiting{}, false
	}
	return Waiting{k.Newest, k.Package, k.Released, release.Until(k.Released)}, true
}

// Skipped returns the last security fix that did not wait, as long as it would
// still wait otherwise.
func (r Releases) Skipped(now time.Time) (Fixed, bool) {
	if len(r.Fixed) == 0 || r.Undated {
		return Fixed{}, false
	}
	last := r.Fixed[len(r.Fixed)-1]
	return last, now.Before(release.Until(last.Released))
}

// ErrVersion means that not the version waits any more that a person was shown.
var ErrVersion = errors.New("another version waits now, or none; nothing was changed")

// Take lets a release run that waits, and nothing that came out later. It must
// still be the one that the person was shown.
func (s *Store) Take(shown Waiting) error {
	taken := false
	_, err := s.changeReleases(func(r *Releases) (Releases, bool) {
		if r == nil {
			return Releases{}, false
		}
		now, waits := r.Waiting(time.Now())
		if !waits || now.Version != shown.Version || now.Package != shown.Package || !now.Released.Equal(shown.Released) {
			return *r, false
		}
		taken = true
		out := *r
		out.Since, out.Why = release.From(shown.Released), SinceUpdate
		return out, true
	})
	if err == nil && !taken {
		return ErrVersion
	}
	return err
}

// due reports whether it is time to ask npm again. A time that is still to come
// is from a wrong clock.
func (r Releases) due(now time.Time) bool {
	recent := func(at time.Time, within time.Duration) bool {
		return !at.IsZero() && !at.After(now.Add(time.Minute)) && now.Before(at.Add(within))
	}
	return !r.Undated && !recent(r.Asked, askEvery) && !recent(r.Trying, askLease)
}

// askDaily asks npm once a day about the packages of the server, until the
// session is over.
func (s *session) askDaily(l Launch, over <-chan struct{}) {
	wait := s.AskDelay
	if wait == 0 {
		wait = askDelay
	}
	for {
		timer := time.NewTimer(wait)
		select {
		case <-over:
			timer.Stop()
			return
		case <-timer.C:
		}
		s.ask(l, over)
		wait = askTick
	}
}

func (s *session) ask(l Launch, over <-chan struct{}) {
	if l.Private() {
		// A session in another folder can still ask.
		return
	}
	start, now, mine := release.Read(l.Command), time.Now(), false
	var was *Used
	r, err := s.store.changeReleases(func(r *Releases) (Releases, bool) {
		if r == nil || !start.Same(r.Program, r.Packages) || !r.due(now) {
			return Releases{}, false
		}
		mine = true
		out := *r
		was = r.Used
		// Without a full answer, nobody knows which version this session used.
		out.Trying, out.Used = now.UTC().Truncate(time.Second), nil
		return out, true
	})
	if err != nil || !mine {
		return
	}
	r.Used = was
	ctx, cancel := context.WithTimeout(context.Background(), askTotal)
	defer cancel()
	go func() {
		select {
		case <-over:
			cancel()
		case <-ctx.Done():
		}
	}()
	removeOld(projectName, now)
	known, used, fixes := l.lookUp(ctx, start, r, now)
	select {
	case <-over:
		// Another session asks again.
		return
	default:
	}
	began, moved := r.Since, ""
	_, err = s.store.changeReleases(func(r *Releases) (Releases, bool) {
		if moved = ""; r == nil || !start.Same(r.Program, r.Packages) {
			return Releases{}, false
		}
		out := *r
		out.Asked, out.Trying = time.Now().UTC().Truncate(time.Second), time.Time{}
		if out.Known = known; r.Since.Equal(began) {
			out.Used = used
		}
		for _, f := range fixes {
			if out.fixed(f.id) || !f.from.After(release.Date(out.Since, now)) {
				continue
			}
			out.Since, out.Why, moved = f.from, SinceFix, f.version
			out.Fixed = append(slices.Clone(out.Fixed), Fixed{f.id, f.version, f.from})
			out.Fixed = out.Fixed[max(0, len(out.Fixed)-maxFixed):]
		}
		return out, true
	})
	if err == nil && moved != "" {
		s.note("%s: %s fixes a known security hole. It runs from the next start on, without the 14 days", s.ID, moved)
	}
}

func (r Releases) fixed(id string) bool {
	return slices.ContainsFunc(r.Fixed, func(f Fixed) bool { return f.ID == id })
}

// Private reports whether the server's packages can come from elsewhere than
// the user's own settings of npm say, in the folder in which it starts. Asking
// could then tell another registry their names.
func (l Launch) Private() bool {
	start := release.Read(l.Command)
	if start.OtherRegistry || len(start.Options()) > 0 {
		return true
	}
	env := l.Env
	if env == nil {
		env = os.Environ()
	}
	own, _ := os.Stat(filepath.Join(homeOf(env), ".npmrc"))
	dir, err := filepath.Abs(l.Dir)
	if err != nil {
		return true
	}
	for {
		found, err := os.Stat(filepath.Join(dir, ".npmrc"))
		if err == nil && (own == nil || !os.SameFile(found, own)) || err != nil && !errors.Is(err, os.ErrNotExist) {
			return true
		}
		up := filepath.Dir(dir)
		if up == dir {
			return false
		}
		dir = up
	}
}

// fix is a release that an entry about a hole names, and that npm would start
// with the date from.
type fix struct {
	id, version string
	from        time.Time
	hole        release.Hole
}

// lookUp asks npm which versions the server starts now, which holes are known
// in them, and what else was published. It returns nil if npm does not say what
// is new. No server is downloaded, and no code of one runs.
func (l Launch) lookUp(ctx context.Context, start release.Start, r Releases, now time.Time) (*Known, *Used, []fix) {
	q := question{ctx: ctx, program: start.Beside(l.Command, "npm"), env: npmEnv(l.Env)}
	if strings.ContainsAny(q.program, `/\`) {
		q.program = l.path(q.program)
	}
	packages := start.Packages[:min(len(start.Packages), maxAsked)]
	var names []string
	for _, p := range packages {
		names = append(names, start.Name(p))
	}
	known, date := &Known{}, release.Date(r.Since, now)
	published := map[string]release.Published{}
	for i, name := range names {
		answer, err := q.npm("", "view", "--json", "--", name, "time", "dist-tags", "versions")
		if err != nil {
			return nil, nil, nil
		}
		p, err := release.View(answer)
		if err != nil {
			return nil, nil, nil
		}
		published[name] = p
		known.Undated = known.Undated || !p.Dated
		v := p.Newest(start, packages[i])
		// Of several packages, one that waits is worth more.
		if at, ok := p.At(v); ok && (known.Newest == "" || at.After(date) && !known.Released.After(date)) {
			known.Newest, known.Released = v, at
			if len(packages) > 1 {
				known.Package = name
			}
		}
	}

	var own []release.Hole
	used, err := q.locked(packages, names, date, func(folder string) error {
		// It ends with an error if there is a hole.
		answer, _ := q.npm(folder, "audit", "--package-lock-only", "--json")
		var err error
		own, known.Others, err = release.Holes(answer, names)
		return err
	})
	if known.InUse = used[names[0]]; err != nil {
		known.NoAudit = true
		return known, nil, nil
	}
	taken := r.Used.next(used, own)
	var fixes []fix
	for _, h := range own {
		version := used[h.Package]
		if !h.In(version) {
			continue
		}
		hole := Hole{Version: version}
		named := h.Fix(version)
		if at, ok := published[h.Package].At(named); ok && !at.After(now) {
			hole.Fix = named
			loose := slices.ContainsFunc(packages, func(p string) bool { return start.Name(p) == h.Package && !start.Exact(p) })
			if from := release.From(at); loose && from.After(date) {
				switch {
				case r.fixed(h.ID):
					hole.Waits = WaitsAgain
				case release.IsTest(version):
					hole.Waits = WaitsTest
				case !taken.news(h):
					hole.Waits = WaitsOld
				case len(start.Packages) > maxAsked || rival(published, h, named, date, from):
					hole.Waits = WaitsRival
				default:
					fixes = append(fixes, fix{h.ID, named, from, h})
				}
			}
		}
		if len(known.Holes) < maxShown {
			known.Holes = append(known.Holes, hole)
		}
	}
	slices.SortFunc(fixes, func(a, b fix) int { return cmp.Or(a.from.Compare(b.from), strings.Compare(a.id, b.id)) })
	fixes = fixes[:min(len(fixes), maxFixes)]
	// npm picks the version, so a fix counts only if it really comes with this
	// date. The command can name a range without it, for example.
	fixes = slices.DeleteFunc(fixes, func(f fix) bool {
		used, err := q.locked(packages, names, f.from, nil)
		return err != nil || used[f.hole.Package] != f.version
	})
	return known, taken, fixes
}

// question is one run of questions to the user's npm.
type question struct {
	ctx     context.Context
	program string
	env     []string
}

// ownSettings are ours for every question. npm can run itself again for a
// package from Git, which follows only the variables.
var ownSettings = []string{"npm_config_update_notifier=false", "npm_config_ignore_scripts=true", "npm_config_allow_git=none"}

// npm runs npm in a folder, or in a new one, and returns its output. An error
// can come with an output.
func (q question) npm(folder string, args ...string) ([]byte, error) {
	if folder == "" {
		var remove func()
		var err error
		if folder, remove, err = emptyProject(); err != nil {
			return nil, err
		}
		defer remove()
	}
	// Without workspaces npm stays in this folder, which has a package.json.
	// Naming it with --prefix would also hide npm's global settings file, which
	// can name the registry.
	own := []string{q.program, args[0], "--workspaces=false", "--global=false", "--loglevel=error", "--color=false", "--dry-run=false", "--ignore-scripts", "--allow-git=none"}
	p, err := start(launch{command: append(own, args[1:]...), env: q.env, dir: folder})
	if err != nil {
		return nil, err
	}
	p.closeInput()
	stop := context.AfterFunc(q.ctx, p.kill)
	defer stop()
	out, err := io.ReadAll(io.LimitReader(p.out, maxAnswer+1))
	if err != nil || len(out) > maxAnswer {
		p.kill()
	}
	code := p.wait()
	switch {
	case q.ctx.Err() != nil:
		return nil, q.ctx.Err()
	case err != nil:
		return nil, err
	case len(out) > maxAnswer:
		return nil, errors.New("the answer of npm is too long")
	case code != 0:
		return out, fmt.Errorf("npm ended with code %d", code)
	}
	return out, nil
}

// locked lets npm work out the versions of a start with this date, without
// downloading the packages. more can ask about the result.
func (q question) locked(packages, names []string, date time.Time, more func(folder string) error) (map[string]string, error) {
	folder, remove, err := emptyProject()
	if err != nil {
		return nil, err
	}
	defer remove()
	args := []string{"install", "--package-lock-only", "--package-lock=true", "--save=true", "--no-audit", "--no-fund", "--before=" + date.UTC().Format(time.RFC3339), "--"}
	if _, err := q.npm(folder, append(args, packages...)...); err != nil {
		return nil, err
	}
	f, err := os.Open(filepath.Join(folder, "package-lock.json"))
	if err != nil {
		return nil, err
	}
	lock, err := io.ReadAll(io.LimitReader(f, maxAnswer))
	f.Close()
	if err != nil {
		return nil, err
	}
	used, err := release.Locked(lock, names)
	if err == nil && more != nil {
		err = more(folder)
	}
	return used, err
}

const projectName = "mcpstet-npm-"

// removeOld removes the folders of sessions that were killed.
func removeOld(prefix string, now time.Time) {
	old, _ := filepath.Glob(filepath.Join(os.TempDir(), prefix+"*"))
	for _, folder := range old {
		if info, err := os.Lstat(folder); err == nil && info.IsDir() && now.Sub(info.ModTime()) > time.Hour {
			os.RemoveAll(folder)
		}
	}
}

// emptyProject makes a folder that npm takes for a project of its own.
func emptyProject() (folder string, remove func(), err error) {
	if folder, err = os.MkdirTemp("", projectName); err != nil {
		return "", nil, err
	}
	// Windows refuses it while a program that was just ended is still there.
	remove = func() { files.Retry(func() error { return os.RemoveAll(folder) }) }
	if err := os.WriteFile(filepath.Join(folder, "package.json"), []byte(`{"private":true}`), 0o600); err != nil {
		remove()
		return "", nil, err
	}
	return folder, remove, nil
}

// shortEnv are the variables that a program gets which is not the server: where
// things are, and the language. The guard has the environment of the server,
// which can hold its keys.
var shortEnv = []string{
	"PATH", "HOME", "TMPDIR", "TMP", "TEMP", "LANG", "LANGUAGE", "LC_ALL", "LC_CTYPE", "LC_MESSAGES",
	"USERPROFILE", "HOMEDRIVE", "HOMEPATH", "APPDATA", "LOCALAPPDATA", "PROGRAMDATA", "PROGRAMFILES", "PROGRAMFILES(X86)", "PROGRAMW6432",
	"SYSTEMROOT", "SYSTEMDRIVE", "WINDIR", "COMSPEC", "PATHEXT",
}

// npmEnv returns the variables for npm: the short list, and those that are
// settings of npm.
func npmEnv(env []string) []string {
	if env == nil {
		env = os.Environ()
	}
	var out []string
	for _, v := range env {
		name, _, _ := strings.Cut(v, "=")
		setting := strings.HasPrefix(strings.ToLower(name), "npm_config_")
		if runtime.GOOS == "windows" {
			name = strings.ToUpper(name)
		}
		if setting && !slices.ContainsFunc(ownSettings, func(own string) bool {
			ours, _, _ := strings.Cut(own, "=")
			return strings.EqualFold(ours, name)
		}) || slices.Contains(shortEnv, name) {
			out = append(out, v)
		}
	}
	return append(out, ownSettings...)
}
