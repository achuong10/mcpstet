package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	jsonv2 "encoding/json/v2"

	"github.com/alx-chuong/mcpstet/internal/guard"
)

// rel is a release of the made-up package with a name of its own.
type rel struct {
	name string
	age  time.Duration
}

// publish replaces the releases. The last one is the newest, and all have the
// same tools. One that is there already keeps its date.
func (r registry) publish(versions ...rel) {
	r.t.Helper()
	was, list := fakeReleases(r.folder), []fakeRelease{}
	for _, v := range versions {
		at := time.Now().Add(-v.age).Truncate(time.Millisecond)
		if i := slices.IndexFunc(was, func(r fakeRelease) bool { return r.Version == v.name }); i >= 0 {
			at = was[i].At
		}
		list = append(list, fakeRelease{Version: v.name, At: at})
		r.write(filepath.Join(r.folder, "tools-"+v.name), tool("search", "Find tickets"))
	}
	data, err := jsonv2.Marshal(list)
	if err != nil {
		r.t.Fatal(err)
	}
	r.write(filepath.Join(r.folder, "releases"), string(data))
}

func (r registry) holes(holes ...fakeHole) {
	r.t.Helper()
	data, err := jsonv2.Marshal(holes)
	if err != nil {
		r.t.Fatal(err)
	}
	r.write(filepath.Join(r.folder, "holes"), string(data))
}

// asked returns the questions to npm since the last call.
func (r registry) asked() []fakeQuestion {
	r.t.Helper()
	file := filepath.Join(r.folder, "asked")
	data, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) || err == nil && len(data) == 0 {
		// Without a line, the question is about to be written.
		return nil
	}
	if err != nil {
		r.t.Fatal(err)
	}
	os.Remove(file)
	var out []fakeQuestion
	for line := range bytes.Lines(data) {
		var q fakeQuestion
		if err := jsonv2.Unmarshal(line, &q); err != nil {
			r.t.Fatal(err)
		}
		out = append(out, q)
	}
	return out
}

func (r registry) saved() guard.Releases {
	r.t.Helper()
	saved := releasesOf(filepath.Base(filepath.Dir(r.data("releases.json"))))
	if saved == nil {
		r.t.Fatal("nothing is saved")
	}
	return *saved
}

// change changes what is saved.
func (r registry) change(do func(*guard.Releases)) {
	r.t.Helper()
	saved := r.saved()
	do(&saved)
	store, err := guard.Open(filepath.Base(filepath.Dir(r.data("releases.json"))))
	if err != nil {
		r.t.Fatal(err)
	}
	defer store.Close()
	if err := store.SetReleases(saved); err != nil {
		r.t.Fatal(err)
	}
}

// ask runs a session until npm was asked, as if a day had passed.
func (r registry) ask() outcome {
	r.t.Helper()
	r.change(func(s *guard.Releases) { s.Asked = time.Time{} })
	return r.expect(0, r.session("tickets", time.Millisecond, func() {
		for end := time.Now().Add(20 * time.Second); r.saved().Asked.IsZero(); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				r.t.Fatal("npm was not asked")
			}
		}
	}, hello, listing))
}

// used is as if npm had taken this version at an earlier question, without a
// known hole.
func (r registry) used(version string) {
	r.t.Helper()
	r.change(func(s *guard.Releases) {
		s.Used = &guard.Used{Versions: map[string]string{"tickets-mcp": version}}
	})
}

// asksNothing runs a session in which npm must not be asked.
func (r registry) asksNothing() {
	r.t.Helper()
	r.asked()
	r.expect(0, r.session("tickets", time.Millisecond, func() { time.Sleep(200 * time.Millisecond) }, hello, listing))
	if q := r.asked(); q != nil {
		r.t.Errorf("npm was asked %+v", q)
	}
}

// protected is a server in use for 40 days, with these releases.
func protected(t *testing.T, command string, versions ...rel) registry {
	t.Helper()
	r := newRegistry(t, command)
	r.publish(versions...)
	r.protect()
	r.began(40 * days)
	return r
}

const advisory = "https://advisories.example/1"

// Only a hole in the server itself, with a fix that its entry names, moves the
// start date. A fresh release that passes as a fix is the worst fault here.
func TestOnlyANamedFixDoesNotWait(t *testing.T) {
	old, fix := rel{"1.1.0", 60 * days}, rel{"1.2.0", 26 * hour}
	own := func(in string) fakeHole { return fakeHole{advisory, "tickets-mcp", in} }
	for name, c := range map[string]struct {
		command  string
		versions []rel
		hole     fakeHole
		runs     string
		status   string
	}{
		"named fix":            {"npx tickets-mcp", []rel{old, fix}, own("<1.2.0"), "1.2.0", "1.2.0 did not wait, because it fixes a known security hole"},
		"latest":               {"npx -y tickets-mcp@latest", []rel{old, fix}, own("<1.2.0"), "1.2.0", "1.2.0 did not wait"},
		"npm exec":             {"npm exec tickets-mcp", []rel{old, fix}, own("<1.2.0"), "1.2.0", "1.2.0 did not wait"},
		"a newer one, too":     {"npx tickets-mcp", []rel{old, fix, {"1.2.1", hour}}, own("<1.2.0"), "1.2.0", "1.2.1 waits until "},
		"no fix is named":      {"npx tickets-mcp", []rel{old, fix}, own("<=1.1.0"), "1.1.0", "1.1.0 has a known security hole, and no fixed version is named"},
		"every version":        {"npx tickets-mcp", []rel{old, fix}, own("*"), "1.1.0", "no fixed version is named"},
		"fix is not out":       {"npx tickets-mcp", []rel{old, fix}, own("<1.3.0"), "1.1.0", "no fixed version is named"},
		"in a dependency":      {"npx tickets-mcp", []rel{old, fix}, fakeHole{advisory, "dep", "<1.0.1"}, "1.1.0", "1 package that it uses has a known security hole"},
		"exact version":        {"npx tickets-mcp@1.1.0", []rel{old, fix}, own("<1.2.0"), "1.1.0", "1.2.0 fixes it, but your settings name the version"},
		"range without it":     {"npx tickets-mcp@1.1", []rel{old, fix}, own("<1.2.0"), "1.1.0", "1.2.0 fixes it, but npm does not take it for this command"},
		"not in this version":  {"npx tickets-mcp", []rel{old, fix}, own("<1.1.0"), "1.1.0", "1.2.0 waits until "},
		"another one is young": {"npx tickets-mcp", []rel{old, fix, {"9.9.9", 27 * hour}}, own("<1.2.0"), "1.1.0", "1.2.0 fixes it, but waits, because another new version came out before it"},
		"a young test version": {"npx tickets-mcp", []rel{old, {"2.0.0-beta.1", 27 * hour}, fix}, own("<1.2.0"), "1.2.0", "1.2.0 did not wait"},
		"test version in use":  {"npx tickets-mcp", []rel{{"1.2.0-rc.1", 60 * days}, fix}, own("<1.2.0"), "1.2.0-rc.1", "1.2.0 fixes it, but waits, because 1.2.0-rc.1 is a test version"},
		"a tag can name it":    {"npx tickets-mcp", []rel{old, {"1.9.9", 27 * hour}, fix}, own("<1.2.0"), "1.1.0", "1.2.0 fixes it, but waits, because another new version came out before it"},
	} {
		t.Run(name, func(t *testing.T) {
			r := protected(t, c.command, c.versions...)
			before := r.since()
			r.used(c.versions[0].name)
			r.holes(c.hole)
			got := r.ask()
			moved := c.runs == "1.2.0"
			if note := strings.Contains(got.stderr, "1.2.0 fixes a known security hole. It runs from the next start on"); note != moved || !r.since().Equal(before) != moved {
				t.Errorf("moved to %s: %s", r.since(), got.stderr)
			}
			r.expect(0, r.guard(nil, "status"), c.status)
			r.runs(c.runs)
		})
	}
}

// Somebody who took over the package can lead npm to a version with an old hole,
// and then publish the fix that its entry names. Only a hole that is news for
// the version in use brings a fix.
func TestOldHoleBringsNoFix(t *testing.T) {
	at := func(version string, age time.Duration) fakeRelease {
		return fakeRelease{Version: version, At: time.Now().Add(-age)}
	}
	deprecated := func(r fakeRelease) fakeRelease { r.Deprecated = true; return r }
	gone := func(r fakeRelease) fakeRelease { r.Gone = true; return r }
	old, healthy, fix := at("1.1.0", 300*days), at("3.0.0", 60*days), at("1.2.0", hour)
	low, high, highFix := at("1.5.0", 60*days), at("2.0.0", 300*days), at("2.0.1", hour)
	beta := at("2.0.0-beta.9", 60*days)
	for name, c := range map[string]struct {
		command, in string
		// npm is asked once for each. The last release is the latest.
		published [][]fakeRelease
	}{
		"it was there from the start": {"npx tickets-mcp", "<1.2.0", [][]fakeRelease{{old}, {old, fix}}},
		"at the first question":       {"npx tickets-mcp", "<1.2.0", [][]fakeRelease{{old, fix}}},
		"another tag":                 {"npx tickets-mcp@latest", "<1.2.0", [][]fakeRelease{{old, healthy}, {old, healthy, fix}}},
		"deprecated":                  {"npx tickets-mcp", "<1.2.0", [][]fakeRelease{{old, healthy}, {old, deprecated(healthy), fix}}},
		"taken back":                  {"npx tickets-mcp", "<1.2.0", [][]fakeRelease{{old, healthy}, {old, gone(healthy), fix}}},
		"a test version":              {"npx tickets-mcp", "<1.2.0", [][]fakeRelease{{old, beta}, {deprecated(beta), old, fix}}},
		"a lower version":             {"npx tickets-mcp", ">=2.0.0 <2.0.1", [][]fakeRelease{{high, low}, {deprecated(low), high, highFix}}},
		"first back, then fixed":      {"npx tickets-mcp", "<1.2.0", [][]fakeRelease{{old, healthy}, {gone(healthy), old}, {gone(healthy), old, fix}}},
		"there and back":              {"npx tickets-mcp", ">=2.0.0 <2.0.1", [][]fakeRelease{{low, high}, {high, low}, {low, high, highFix}}},
		"a harmless update first":     {"npx tickets-mcp", "<1.2.0", [][]fakeRelease{{old, beta}, {old, beta, at("1.1.5", 15*days)}, {old, deprecated(beta), at("1.1.5", 15*days), fix}}},
	} {
		t.Run(name, func(t *testing.T) {
			var all []rel
			for _, list := range c.published {
				for _, v := range list {
					all = append(all, rel{v.Version, time.Since(v.At)})
				}
			}
			r := newRegistry(t, c.command)
			// This makes the tools of each version.
			r.publish(all...)
			put := func(list []fakeRelease) {
				data, err := jsonv2.Marshal(list)
				if err != nil {
					t.Fatal(err)
				}
				r.write(filepath.Join(r.folder, "releases"), string(data))
			}
			put(c.published[0][:1])
			r.protect()
			r.began(40 * days)
			r.holes(fakeHole{advisory, "tickets-mcp", c.in})
			before := r.since()
			for _, list := range c.published {
				put(list)
				r.ask()
			}
			if !r.since().Equal(before) || len(r.saved().Fixed) != 0 {
				t.Errorf("%+v", r.saved())
			}
			last := c.published[len(c.published)-1]
			r.expect(0, r.guard(nil, "status"), " has a known security hole; "+last[len(last)-1].Version+" fixes it, but waits, because the hole was known already when MCPstet first saw this version")
		})
	}
}

// After guard update or guard on, another version can be in use.
func TestAnotherDateMakesHolesOld(t *testing.T) {
	for name, again := range map[string]func(registry){
		"guard update": func(r registry) { r.expect(0, r.guard(nil, "update", "tickets")) },
		"off and on": func(r registry) {
			r.expect(0, r.guard(nil, "off", "tickets"))
			r.expect(0, r.guard([]string{"y", "", "tickets"}, "on", "tickets"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := protected(t, "npx tickets-mcp@latest", rel{"1.1.0", 60 * days}, rel{"1.3.0", hour})
			r.ask()
			if used := r.saved().Used; used == nil || used.Versions["tickets-mcp"] != "1.1.0" {
				t.Fatalf("%+v", used)
			}
			again(r)
			r.runs("1.3.0")
			if used := r.saved().Used; used != nil {
				t.Errorf("%+v", used)
			}
			// npm is led back before it is asked again.
			r.holes(fakeHole{advisory, "tickets-mcp", "<1.2.0"})
			r.publish(rel{"1.1.0", 60 * days}, rel{"1.3.0", hour}, rel{"1.2.0", 0})
			r.change(func(s *guard.Releases) { s.Since = s.Since.Add(-time.Minute) })
			before := r.since()
			r.ask()
			r.runs("1.1.0")
			if !r.since().Equal(before) || len(r.saved().Fixed) != 0 {
				t.Errorf("%+v", r.saved())
			}
		})
	}
}

// Each entry moves the date once. It could otherwise be moved again and again.
func TestTheSameHoleTwice(t *testing.T) {
	r := protected(t, "npx tickets-mcp", rel{"1.1.0", 60 * days}, rel{"1.2.0", 50 * hour})
	r.ask()
	r.holes(fakeHole{advisory, "tickets-mcp", "<1.2.0"})
	r.ask()
	r.runs("1.2.0")
	r.publish(rel{"1.1.0", 60 * days}, rel{"1.2.0", 50 * hour}, rel{"1.2.1", hour})
	r.holes(fakeHole{advisory, "tickets-mcp", "<1.2.1"})
	r.ask()
	r.runs("1.2.0")
	r.expect(0, r.guard(nil, "status"), "1.2.0 has a known security hole; 1.2.1 fixes it, but waits, because an earlier fix for the same hole did not")
	// Another entry may.
	r.holes(fakeHole{advisory, "tickets-mcp", "<1.2.1"}, fakeHole{advisory + "2", "tickets-mcp", "<1.2.1"})
	r.ask()
	r.runs("1.2.1")
	if fixed := r.saved().Fixed; len(fixed) != 2 || r.saved().Why != guard.SinceFix {
		t.Errorf("%+v", r.saved())
	}
}

// npm runs with the environment of the guard, which has the keys of the server.
func TestNPMGetsNoVariableOfTheServer(t *testing.T) {
	r := protected(t, "npx tickets-mcp", rel{"1.1.0", 60 * days})
	for name, value := range map[string]string{
		"TICKETS_TOKEN": "secret-1", "NODE_OPTIONS": "--no-warnings", "NODE_AUTH_TOKEN": "secret-2", "HTTPS_PROXY": "http://secret-3",
		"npm_config_fund": "false", "NPM_CONFIG_IGNORE_SCRIPTS": "false", "npm_package_name": "secret-4",
	} {
		t.Setenv(name, value)
	}
	// What a killed session left is removed, but not what may be in use.
	tmp := t.TempDir()
	for _, name := range []string{"TMP", "TEMP", "TMPDIR"} {
		t.Setenv(name, tmp)
	}
	for _, name := range []string{"mcpstet-npm-old", "mcpstet-npm-new", "other"} {
		if err := os.MkdirAll(filepath.Join(tmp, name, "in"), 0o700); err != nil {
			t.Fatal(err)
		}
		if name != "mcpstet-npm-new" {
			if err := os.Chtimes(filepath.Join(tmp, name), time.Now(), time.Now().Add(-2*hour)); err != nil {
				t.Fatal(err)
			}
		}
	}
	r.ask()
	if left, _ := filepath.Glob(filepath.Join(tmp, "*")); len(left) != 2 {
		t.Error(left)
	}
	asked := r.asked()
	if len(asked) != 3 || asked[0].Args[0] != "view" || asked[1].Args[0] != "install" || asked[2].Args[0] != "audit" {
		t.Fatalf("%+v", asked)
	}
	allowed := []string{"PATH", "HOME", "TMPDIR", "TMP", "TEMP", "LANG", "LANGUAGE", "LC_ALL", "LC_CTYPE", "LC_MESSAGES",
		"USERPROFILE", "HOMEDRIVE", "HOMEPATH", "APPDATA", "LOCALAPPDATA", "PROGRAMDATA", "PROGRAMFILES", "PROGRAMFILES(X86)", "PROGRAMW6432",
		"SYSTEMROOT", "SYSTEMDRIVE", "WINDIR", "COMSPEC", "PATHEXT",
		// The shell of the made-up npm adds these.
		"PROMPT", "PWD", "OLDPWD", "SHLVL", "_", "__CF_USER_TEXT_ENCODING"}
	for _, q := range asked {
		settings := map[string]string{}
		for _, v := range q.Env {
			name, value, _ := strings.Cut(v, "=")
			if strings.Contains(value, "secret") {
				t.Errorf("npm gets %s", name)
			}
			if upper := strings.ToUpper(name); strings.HasPrefix(upper, "NPM_CONFIG_") {
				if value != "" {
					settings[upper] = value
				}
			} else if name != "" && !slices.Contains(allowed, upper) {
				t.Errorf("npm gets %s", name)
			}
		}
		if settings["NPM_CONFIG_FUND"] != "false" || settings["NPM_CONFIG_IGNORE_SCRIPTS"] != "true" {
			t.Error(settings)
		}
		// Each runs in a folder of its own, which is gone afterwards.
		if !strings.HasPrefix(filepath.Base(q.Dir), "mcpstet-npm-") || !slices.Contains(q.Files, "package.json") || slices.Contains(q.Files, "node_modules") {
			t.Errorf("in %s with %v", q.Dir, q.Files)
		}
		if _, err := os.Stat(q.Dir); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s is still there", q.Dir)
		}
		// With --prefix, npm would not read its global settings file.
		if !slices.Contains(q.Args, "--ignore-scripts") || !slices.Contains(q.Args, "--workspaces=false") || strings.Contains(strings.Join(q.Args, " "), "--prefix") {
			t.Error(q.Args)
		}
	}
	if !slices.Contains(asked[1].Args, "--package-lock-only") || !slices.ContainsFunc(asked[1].Args, func(a string) bool { return strings.HasPrefix(a, "--before=") }) {
		t.Error(asked[1].Args)
	}
}

// Another registry may not learn the names of private packages, and a limit of
// the user means that nothing is to be moved.
func TestNPMIsNotAsked(t *testing.T) {
	versions := []rel{{"1.1.0", 60 * days}, {"1.2.0", hour}}
	const own = "npm is not asked about security fixes from this folder, because the server has npm settings of its own here"
	for name, c := range map[string]struct {
		command, file, status string
	}{
		"settings in the folder":  {"npx tickets-mcp", "project/.npmrc", own},
		"registry in the command": {"npx --registry=https://npm.example.com tickets-mcp", "", own},
		"settings in the command": {"npx --userconfig=other tickets-mcp", "", own},
	} {
		t.Run(name, func(t *testing.T) {
			r := protected(t, c.command, versions...)
			file := filepath.Join(r.home, filepath.FromSlash(c.file))
			if c.file != "" {
				r.write(file, "@private:registry=https://npm.example.com")
			}
			r.used("1.1.0")
			r.holes(fakeHole{advisory, "tickets-mcp", "<1.2.0"})
			r.asksNothing()
			r.expect(0, r.guard(nil, "status"), c.status)
			r.runs("1.1.0")
			if c.file == "" {
				return
			}
			// It is about this folder only. The next one can ask at once.
			if !r.saved().Asked.IsZero() {
				t.Error("this counts as asked")
			}
			os.Remove(file)
			r.ask()
			r.runs("1.2.0")
		})
	}
	t.Run("the user's own settings", func(t *testing.T) {
		r := protected(t, "npx tickets-mcp", versions...)
		r.write(filepath.Join(r.home, ".npmrc"), "fund=false")
		r.ask()
		if len(r.asked()) == 0 {
			t.Error("npm was not asked")
		}
	})
	t.Run("a limit of the user", func(t *testing.T) {
		r := protected(t, "npx tickets-mcp", versions...)
		r.ask()
		r.write(filepath.Join(r.folder, "user-npmrc"), "before=2020-01-01")
		// Not even before the next start.
		r.expect(0, r.guard(nil, "review"), "Nothing is waiting for a review.")
		r.expect(0, r.guard([]string{"y"}, "agent", "on"))
		if answer := strings.Join(r.asAgent([2]string{"mcpstet_status", `{}`}), ""); !strings.Contains(answer, "tickets-") || strings.Contains(answer, "waits until") {
			t.Error(answer)
		}
		r.change(func(s *guard.Releases) { s.Asked = time.Time{} })
		r.asksNothing()
		if now := r.saved(); now.Known != nil || now.Used != nil {
			t.Errorf("a version still waits: %+v", now)
		}
	})
	t.Run("no-lookup", func(t *testing.T) {
		r := newRegistry(t, "npx tickets-mcp")
		r.publish(versions...)
		got := r.expect(0, r.guard([]string{"y", "", "tickets"}, "on", "--no-lookup"), "tickets is protected")
		if strings.Contains(got.stdout, "your npm asks its") {
			t.Error(got.stdout)
		}
		r.began(40 * days)
		r.asksNothing()
		r.expect(0, r.guard(nil, "status"), "npm is not asked about security fixes, so they wait too")
		// guard on again, which other texts recommend, does not bring it back.
		got = r.expect(0, r.guard([]string{"y", "", "tickets"}, "on", "tickets"), "It keeps --no-lookup from before. To change that, run mcpstet guard off tickets first.\nThe newest version then runs at once, even if it waits now.")
		if strings.Contains(got.stdout, "your npm asks its") {
			t.Error(got.stdout)
		}
		r.asksNothing()
		r.expect(0, r.guard(nil, "off", "tickets"))
		if strings.Contains(r.read(r.settings), "lookup") {
			t.Error(r.read(r.settings))
		}
	})
	t.Run("uvx", func(t *testing.T) {
		protected(t, "uvx tickets-mcp", versions...).asksNothing()
	})
}

func TestNPMIsAskedOnceADay(t *testing.T) {
	r := protected(t, "npx tickets-mcp", rel{"1.1.0", 60 * days})
	r.expect(0, r.guard(nil, "status"), "new versions run after 14 days\n")
	r.ask()
	r.asksNothing()
	for _, c := range []struct {
		asked, trying time.Duration
		asks          bool
	}{
		{23 * hour, 0, false}, {25 * hour, 0, true},
		// Another session asks, or was closed while it did.
		{25 * hour, time.Minute, false}, {25 * hour, hour, true},
		// The clock was wrong.
		{-48 * hour, 0, true},
	} {
		r.change(func(s *guard.Releases) {
			s.Asked, s.Trying = time.Now().Add(-c.asked), time.Time{}
			if c.trying > 0 {
				s.Trying = time.Now().Add(-c.trying)
			}
		})
		r.asked()
		was := r.saved().Asked
		r.expect(0, r.session("tickets", time.Millisecond, func() {
			for end := time.Now().Add(10 * time.Second); c.asks && r.saved().Asked.Equal(was) && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			}
			if !c.asks {
				time.Sleep(200 * time.Millisecond)
			}
		}, hello))
		if got := len(r.asked()) > 0; got != c.asks {
			t.Errorf("%+v: asked %v", c, got)
		}
	}
}

// The server never waits for npm, and what npm does not say is said.
func TestNPMDoesNotAnswer(t *testing.T) {
	versions := []rel{{"1.1.0", 60 * days}, {"1.2.0", hour}}
	for name, c := range map[string]struct{ question, says, status string }{
		"offline":     {"view", "{}", "newest version not known"},
		"no answer":   {"view", "npm error", "newest version not known"},
		"no lock":     {"install", "npm error", "npm could not say whether it has a known security hole, so a fix waits too"},
		"no database": {"audit", `{"message":"404","error":{}}`, "npm could not say whether it has a known security hole"},
	} {
		t.Run(name, func(t *testing.T) {
			r := protected(t, "npx tickets-mcp", versions...)
			r.used("1.1.0")
			r.holes(fakeHole{advisory, "tickets-mcp", "<1.2.0"})
			r.write(filepath.Join(r.folder, "bad-"+c.question), c.says)
			r.ask()
			r.expect(0, r.guard(nil, "status"), c.status)
			r.runs("1.1.0")
			// Another version can have been in use since, so the next answer is a
			// first one again.
			if used := r.saved().Used; used != nil {
				t.Errorf("%+v", used)
			}
			os.Remove(filepath.Join(r.folder, "bad-"+c.question))
			r.ask()
			r.expect(0, r.guard(nil, "status"), "because the hole was known already when MCPstet first saw this version")
			r.runs("1.1.0")
		})
	}
	t.Run("hangs", func(t *testing.T) {
		r := protected(t, "npx tickets-mcp", versions...)
		r.used("1.1.0")
		r.write(filepath.Join(r.folder, "bad-view"), "hangs")
		var folder string
		var ended time.Time
		r.expect(0, r.session("tickets", time.Millisecond, func() {
			for end := time.Now().Add(20 * time.Second); folder == "" && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
				if q := r.asked(); q != nil {
					folder = q[0].Dir
				}
			}
			ended = time.Now()
		}, hello, listing), "Find tickets")
		if took := time.Since(ended); folder == "" || took > 4*time.Second {
			t.Errorf("the session took %s to end", took)
		}
		if _, err := os.Stat(folder); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s is still there", folder)
		}
		if s := r.saved(); !s.Asked.IsZero() || s.Trying.IsZero() || s.Used != nil {
			t.Errorf("%+v", s)
		}
	})
}

func TestRegistryDoesNotSayDates(t *testing.T) {
	r := protected(t, "npx tickets-mcp", rel{"1.1.0", 60 * days})
	r.write(filepath.Join(r.folder, "undated"), "")
	r.ask()
	r.expect(0, r.guard(nil, "status"), "some new versions can run at once, because your npm registry does not say of each one when it came out")
	// With dates, the promise holds for every registry.
	r = protected(t, "npx tickets-mcp", rel{"1.1.0", 60 * days})
	r.change(func(s *guard.Releases) { s.PublicRegistry = false })
	r.expect(0, r.guard(nil, "status"), "run after 14 days, if your npm registry says")
	r.ask()
	r.expect(0, r.guard(nil, "status"), "new versions run after 14 days\n")
}

// What waits, and Update now: exactly the version that was shown, and nothing
// that came out since.
func TestWaitingVersion(t *testing.T) {
	old, next := rel{"1.1.0", 60 * days}, rel{"1.2.0", 5 * days}
	r := protected(t, "npx tickets-mcp", old, next)
	r.ask()
	w, ok := r.saved().Waiting(time.Now())
	if !ok || w.Version != "1.2.0" || w.Until.Before(time.Now().Add(9*days)) || w.Until.After(time.Now().Add(10*days)) {
		t.Fatal(w, ok)
	}
	until := w.Until.Local().Format("2 January")
	r.expect(0, r.guard(nil, "status"), "1.2.0 waits until "+until+"; to take it now, run mcpstet guard update tickets")
	// For the user's AI.
	r.expect(0, r.guard([]string{"y"}, "agent", "on"))
	answer := strings.Join(r.asAgent([2]string{"mcpstet_status", `{}`}), "\n")
	if want := `Version 1.2.0 waits until ` + w.Until.Local().Format("2 January 2006"); !strings.Contains(answer, want) || !strings.Contains(answer, "mcpstet guard update tickets-") {
		t.Errorf("no %s in %s", want, answer)
	}
	r.expect(0, r.guard(nil, "agent", "off"))
	// In the terminal.
	r.expect(0, r.guard(nil, "review"), "Nothing needs you.", "New versions", "1.2.0 waits until "+until, "To take it now: mcpstet guard update tickets")
	// On the page, and closed there.
	b := &browser{pick: func(int, string) map[string]any { return map[string]any{} }}
	r.expect(0, r.guardOnPage(b, newKeys(), "review"), "Nothing needs you.")
	b.shows("Nothing needs you")
	r.runs("1.1.0")

	// An hour later there is another one.
	r.publish(old, next, rel{"1.3.0", hour})
	var l list
	b = &browser{pick: once(t, func(shown list) map[string]any {
		l = shown
		return map[string]any{"update": map[string]string{"row": shown.Versions[0].ID, "version": shown.Versions[0].Version}}
	})}
	r.expect(0, r.guardOnPage(b, newKeys(), "review"), "tickets uses 1.2.0 from its next start on.")
	b.shows("tickets uses 1.2.0 from its next start on")
	if l.Title != "Nothing needs you." || len(l.Groups) != 0 || len(l.Versions) != 1 || !l.Versions[0].Waits || l.Versions[0].Name != "1.2.0" || l.Versions[0].Text != "waits until "+until {
		t.Errorf("%+v", l)
	}
	r.runs("1.2.0")
	r.expect(0, r.guard(nil, "status"))
}

// guard update takes the version that guard status names, and only without one
// whatever is the newest.
func TestUpdateTakesWhatStatusNames(t *testing.T) {
	old, next := rel{"1.1.0", 60 * days}, rel{"1.2.0", 5 * days}
	r := protected(t, "npx tickets-mcp", old, next)
	r.ask()
	r.publish(old, next, rel{"1.3.0", hour})
	r.expect(0, r.guard(nil, "update", "tickets"), "tickets uses 1.2.0 from its next start on. Later ones wait 14 days again.")
	r.runs("1.2.0")
	r.expect(0, r.guard(nil, "update", "tickets"), "tickets takes its newest version at its next start.")
	r.runs("1.3.0")
}

// The version changes between the list and the click.
func TestAnotherVersionThanShown(t *testing.T) {
	old := rel{"1.1.0", 60 * days}
	r := protected(t, "npx tickets-mcp", old, rel{"1.2.0", 5 * days})
	r.ask()
	n := 0
	b := &browser{pick: func(_ int, text string) map[string]any {
		if n++; n > 1 {
			return map[string]any{}
		}
		row := readList(t, text).Versions[0]
		r.publish(old, rel{"1.3.0", hour})
		r.ask()
		return map[string]any{"update": map[string]string{"row": row.ID, "version": row.Version}}
	}}
	got := r.guardOnPage(b, newKeys(), "review")
	if got.code == 0 || !strings.Contains(got.stderr, "tickets: another version waits now, or none; nothing was changed") {
		t.Errorf("%+v", got)
	}
	r.runs("1.1.0")
}

// A version that waits is no decision. One decision opens at once, as without
// it, and a list has it below the decisions, where it can be taken alone.
func TestWaitingVersionBelowDecisions(t *testing.T) {
	r := protected(t, "npx tickets-mcp", rel{"1.1.0", 60 * days}, rel{"1.2.0", 5 * days})
	r.ask()
	offer := func(tools ...string) {
		r.write(filepath.Join(r.folder, "tools-1.1.0"), strings.Join(tools, ","))
		r.write(filepath.Join(r.folder, "tools-1.2.0"), strings.Join(tools, ","))
		r.expect(0, r.connect("tickets", hello, listing))
	}
	offer(tool("search", "Find any ticket"))
	b := &browser{yes: []bool{true}}
	r.expect(0, r.guardOnPage(b, newKeys(), "review"), "Approved.")
	if len(b.lists) != 0 || len(b.reviews) != 1 {
		t.Fatalf("%d lists, %d reviews", len(b.lists), len(b.reviews))
	}

	offer(tool("search", danger), tool("close", "Close a ticket"))
	b = &browser{pick: once(t, func(l list) map[string]any {
		if len(l.Groups) != 2 || len(l.Versions) != 1 {
			t.Errorf("%+v", l)
		}
		return map[string]any{"update": map[string]string{"row": l.Versions[0].ID, "version": l.Versions[0].Version}}
	})}
	r.expect(4, r.guardOnPage(b, newKeys(), "review"), "2 changes wait for your review.", "tickets uses 1.2.0 from its next start on.", "2 changes still wait.")
	after := readList(t, b.lists[1])
	if len(after.Groups) != 2 || len(after.Versions) != 1 || after.Versions[0].Waits || !strings.HasPrefix(after.Versions[0].Decided, "The next start uses 1.2.0.") {
		t.Errorf("%+v", after)
	}
	r.runs("1.2.0")
	r.expect(1, r.guard(nil, "status"), "1 change frozen")
}

// guard on again, such as after an update, keeps what npm said and which holes
// moved the date.
func TestReviewKeepsWhatNPMSaid(t *testing.T) {
	r := protected(t, "npx tickets-mcp", rel{"1.1.0", 60 * days}, rel{"1.2.0", 50 * hour}, rel{"1.3.0", hour})
	r.used("1.1.0")
	r.holes(fakeHole{advisory, "tickets-mcp", "<1.2.0"})
	r.ask()
	before := r.saved()
	r.expect(0, r.guard([]string{"y", "", "tickets"}, "on", "tickets"))
	after := r.saved()
	if len(after.Fixed) != 1 || after.Known == nil || after.Known.Newest != "1.3.0" || !after.Asked.Equal(before.Asked) {
		t.Errorf("before %+v\nafter %+v", before, after)
	}
	// npm answers while the person reads.
	r.ask()
	r.holes(fakeHole{advisory + "2", "tickets-mcp", "<1.3.0"})
	during := &surprise{typist: typist{answers: []string{"y", "", "tickets"}}, at: 2, do: func() { r.ask() }}
	var out, errs bytes.Buffer
	a := app{stdin: strings.NewReader(""), stdout: &out, stderr: &errs, confirm: during, program: r.program}
	if code := a.run([]string{"guard", "on", "tickets"}); code != 0 || !during.done {
		t.Fatal(code, during.done, out.String(), errs.String())
	}
	if after := r.saved(); len(after.Fixed) != 2 || after.Known == nil || after.Asked.IsZero() || after.Why != guard.SinceFix {
		t.Errorf("%+v", after)
	}
	r.runs("1.3.0")
	// Another package is another matter.
	r.expect(0, r.guard(nil, "off", "tickets"))
	r.command("npx other-mcp")
	r.protect()
	if s := r.saved(); s.Fixed != nil || s.Known != nil {
		t.Errorf("%+v", s)
	}
}
