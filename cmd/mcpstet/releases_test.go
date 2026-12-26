package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	jsonv2 "encoding/json/v2"

	"github.com/alx-chuong/mcpstet/internal/clients"
	"github.com/alx-chuong/mcpstet/internal/guard"
	"github.com/alx-chuong/mcpstet/internal/release"
)

// fakeRelease is one release in the made-up registry.
type fakeRelease struct {
	Version string    `json:"version"`
	At      time.Time `json:"at"`
	// Deprecated releases are the last choice of npm. One that is Gone was taken
	// back, and only its date is left.
	Deprecated bool `json:"deprecated"`
	Gone       bool `json:"gone"`
}

// number makes versions such as 1.10.0 comparable. Others are all the same.
func number(version string) (n int) {
	if m := regexp.MustCompile(`^(\d+)\.(\d+)\.(\d+)$`).FindStringSubmatch(version); m != nil {
		for _, part := range m[1:] {
			one, _ := strconv.Atoi(part)
			n = n*1000 + one
		}
	}
	return n
}

// fakeStart is what a made-up program was started with.
type fakeStart struct {
	Program string   `json:"program"`
	Args    []string `json:"args"`
	Vars    []string `json:"vars"`
	Version string   `json:"version"`
}

// fakeProgram is a made-up npx, npm, uvx or bunx. It starts the newest release
// from before the date, as the real ones do, and never uses the network.
func fakeProgram(folder, name string, args []string) {
	log := func(s fakeStart) {
		f, err := os.OpenFile(filepath.Join(folder, "starts"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			panic(err)
		}
		defer f.Close()
		line, _ := jsonv2.Marshal(s)
		f.Write(append(line, '\n'))
	}
	var vars []string
	for _, v := range os.Environ() {
		if key, _, _ := strings.Cut(v, "="); regexp.MustCompile(`(?i)before|newer|release.age`).MatchString(key) {
			vars = append(vars, v)
		}
	}
	if name == "npm" && len(args) > 0 && args[0] == "config" {
		log(fakeStart{Program: name, Args: args})
		number, _ := os.ReadFile(filepath.Join(folder, "npm"))
		if strings.HasPrefix(string(number), "6.") {
			fmt.Println(filepath.Join(folder, "user-npmrc"))
			return
		}
		for _, key := range args[2:] {
			value := map[string]string{
				"userconfig": filepath.Join(folder, "user-npmrc"), "globalconfig": filepath.Join(folder, "global-npmrc"),
				"npm-version": string(number), "registry": "https://registry.npmjs.org/",
			}[key]
			if other, err := os.ReadFile(filepath.Join(folder, strings.ReplaceAll(key, ":", "-"))); err == nil {
				value = string(other)
			}
			if strings.HasPrefix(key, "--") {
				continue
			}
			for _, option := range args {
				_, file, _ := strings.Cut(option, "=")
				if strings.HasPrefix(option, "--prefix=") {
					file = filepath.Join(file, ".npmrc")
				}
				if text, err := os.ReadFile(file); key == "registry" && strings.HasPrefix(option, "--") && err == nil {
					value = strings.TrimPrefix(string(text), "registry=")
				}
			}
			if value == "" {
				value = "undefined"
			}
			fmt.Printf("%s=%s\n", key, value)
		}
		return
	}
	if name == "npm" && len(args) > 0 && slices.Contains([]string{"install", "audit", "view"}, args[0]) {
		fakeAnswer(folder, args)
		return
	}
	version := fakePick(folder, name, args)
	log(fakeStart{name, args, vars, version})
	if version == "" {
		if strings.HasPrefix(name, "uv") {
			fmt.Fprintln(os.Stderr, "  × No solution found when resolving tool dependencies:")
		} else {
			fmt.Fprintln(os.Stderr, "npm error code ETARGET")
		}
		os.Exit(1)
	}
	fakeServer(filepath.Join(folder, "tools-"+version))
}

func fakeReleases(folder string) []fakeRelease {
	data, err := os.ReadFile(filepath.Join(folder, "releases"))
	if err != nil {
		panic(err)
	}
	var releases []fakeRelease
	if err := jsonv2.Unmarshal(data, &releases); err != nil {
		panic(err)
	}
	return releases
}

// fakePick returns the version that a made-up program takes, or "".
func fakePick(folder, name string, args []string) string {
	before, known := time.Now(), true
	for _, arg := range args {
		if _, value, ok := strings.Cut(arg, "="); ok && (strings.HasPrefix(arg, "--before=") || strings.HasPrefix(arg, "--exclude-newer=")) {
			at, err := time.Parse(time.RFC3339, value)
			if err != nil {
				panic(err)
			}
			_, err = os.Stat(filepath.Join(folder, "undated"))
			before, known = at, err != nil
			break
		}
	}
	releases := slices.DeleteFunc(fakeReleases(folder), func(r fakeRelease) bool { return r.Gone })
	latest := releases[max(0, len(releases)-1):]
	// A version in the command is an exact one, or the start of one. Tests that
	// are not about versions name one that is not there.
	for _, arg := range args {
		if spec, ok := strings.CutPrefix(arg, "tickets-mcp@"); ok {
			named := func(r fakeRelease) bool { return r.Version == spec || strings.HasPrefix(r.Version, spec+".") }
			if slices.ContainsFunc(releases, named) {
				releases = slices.DeleteFunc(releases, func(r fakeRelease) bool { return !named(r) })
			}
		}
	}
	// npm takes a release without a date for one that is old enough, and uv does
	// not. If the newest one is too young, npm looks for an older one that is no
	// test version. uv takes those too, if there is nothing else.
	npm := !strings.HasPrefix(name, "uv")
	version := ""
	if npm && len(latest) == 1 && latest[0].At.After(before) && known {
		// The latest one is too young, so npm looks for another: the highest that
		// is not deprecated. Instead of the tag latest, it takes only a lower one.
		if slices.Contains(args, "tickets-mcp@latest") {
			releases = slices.DeleteFunc(releases, func(r fakeRelease) bool { return number(r.Version) > number(latest[0].Version) })
		}
		slices.SortStableFunc(releases, func(a, b fakeRelease) int {
			if a.Deprecated != b.Deprecated {
				return map[bool]int{true: -1, false: 1}[a.Deprecated]
			}
			return number(a.Version) - number(b.Version)
		})
	}
	for i, r := range releases {
		old := known && !r.At.After(before) || !known && npm
		if old && (i == len(releases)-1 || !npm || !strings.Contains(r.Version, "-beta")) {
			version = r.Version
		}
	}
	return version
}

// fakeHole is an entry about a hole in the made-up registry.
type fakeHole struct {
	URL   string `json:"url"`
	Name  string `json:"name"`
	Range string `json:"range"`
}

// fakeQuestion is one question to the made-up npm.
type fakeQuestion struct {
	Args  []string `json:"args"`
	Env   []string `json:"env"`
	Dir   string   `json:"dir"`
	Files []string `json:"files"`
}

// fakeAnswer answers as npm does: the versions in a lock file, the holes in
// them, and the releases. The server uses one other package.
func fakeAnswer(folder string, args []string) {
	dir, _ := os.Getwd()
	files, _ := filepath.Glob("*")
	line, _ := jsonv2.Marshal(fakeQuestion{args, os.Environ(), dir, files})
	f, err := os.OpenFile(filepath.Join(folder, "asked"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		panic(err)
	}
	f.Write(append(line, '\n'))
	f.Close()
	if bad, _ := os.ReadFile(filepath.Join(folder, "bad-"+args[0])); string(bad) == "hangs" {
		time.Sleep(time.Minute)
	} else if len(bad) > 0 {
		fmt.Println(string(bad))
		os.Exit(1)
	}
	print := func(v any) {
		out, err := jsonv2.Marshal(v)
		if err != nil {
			panic(err)
		}
		fmt.Println(string(out))
	}
	type object = map[string]any
	switch args[0] {
	case "install":
		version := fakePick(folder, "npm", args)
		if version == "" {
			os.Exit(1)
		}
		lock, _ := jsonv2.Marshal(object{"packages": object{"": object{}, "node_modules/tickets-mcp": object{"version": version}, "node_modules/dep": object{"version": "1.0.0"}}})
		if err := os.WriteFile("package-lock.json", lock, 0o600); err != nil {
			panic(err)
		}
	case "audit":
		lock, err := os.ReadFile("package-lock.json")
		if err != nil {
			panic(err)
		}
		used, err := release.Locked(lock, []string{"tickets-mcp", "dep"})
		if err != nil {
			panic(err)
		}
		var holes []fakeHole
		data, _ := os.ReadFile(filepath.Join(folder, "holes"))
		jsonv2.Unmarshal(data, &holes)
		found, code := object{}, 0
		for _, h := range holes {
			if (release.Hole{Range: h.Range}).In(used[h.Name]) {
				entry, _ := found[h.Name].(object)
				if entry == nil {
					entry = object{"via": []any{}}
				}
				entry["via"], code = append(entry["via"].([]any), object{"source": 1, "name": h.Name, "url": h.URL, "range": h.Range}), 1
				found[h.Name] = entry
			}
		}
		print(object{"auditReportVersion": 2, "vulnerabilities": found})
		os.Exit(code)
	case "view":
		at, versions, latest := object{}, []string{}, ""
		_, undated := os.Stat(filepath.Join(folder, "undated"))
		for _, r := range fakeReleases(folder) {
			if !r.Gone {
				versions, latest = append(versions, r.Version), r.Version
			}
			if undated != nil {
				at[r.Version] = r.At.UTC().Format("2006-01-02T15:04:05.000Z")
			}
		}
		print(object{"time": at, "dist-tags": object{"latest": latest}, "versions": versions})
	}
}

// registry has the releases of one made-up package.
type registry struct {
	desk
	folder string
}

const hour, days = time.Hour, 24 * time.Hour

// newRegistry puts made-up programs in front of the real ones, and starts
// tickets with this command. The releases are named for their age.
func newRegistry(t *testing.T, command string, ages ...time.Duration) registry {
	t.Helper()
	d := newDesk(t)
	r := registry{d, filepath.Join(d.home, "registry")}
	bin := filepath.Join(d.home, "bin")
	for _, folder := range []string{r.folder, bin} {
		if err := os.Mkdir(folder, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"npx", "npm", "uvx", "uv", "bunx"} {
		file, script := name, fmt.Sprintf("#!/bin/sh\nexec '%s' fake-program '%s' %s \"$@\"\n", d.exe, r.folder, name)
		if runtime.GOOS == "windows" {
			file, script = name+".cmd", fmt.Sprintf("@\"%s\" fake-program \"%s\" %s %%*\r\n", d.exe, r.folder, name)
		}
		if err := os.WriteFile(filepath.Join(bin, file), []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(filepath.ListSeparator)+os.Getenv("PATH"))
	for _, v := range os.Environ() {
		// Tests can run under npm themselves.
		if name, _, _ := strings.Cut(v, "="); strings.HasPrefix(strings.ToLower(name), "npm_config_") || name == "UV_EXCLUDE_NEWER" {
			t.Setenv(name, "")
		}
	}
	r.write(filepath.Join(r.folder, "npm"), "11.11.0")
	r.release(ages...)
	r.command(command)
	return r
}

func (r registry) command(command string) {
	r.t.Helper()
	parts := strings.Fields(command)
	entry, err := jsonv2.Marshal(map[string]any{"command": parts[0], "args": parts[1:]}, jsonv2.Deterministic(true))
	if err != nil {
		r.t.Fatal(err)
	}
	r.write(r.settings, `{"mcpServers": {"tickets": `+string(entry)+`}}`)
}

// release replaces the releases by ones of these ages.
func (r registry) release(ages ...time.Duration) { r.t.Helper(); r.releaseAs("", ages...) }

func (r registry) releaseAs(suffix string, ages ...time.Duration) {
	r.t.Helper()
	list := []fakeRelease{}
	for _, age := range ages {
		version := fmt.Sprintf("%dh", age/hour) + suffix
		list = append(list, fakeRelease{Version: version, At: time.Now().Add(-age)})
		r.write(filepath.Join(r.folder, "tools-"+version), tool("search", "Find tickets")+","+tool("from-"+version, "New here"))
	}
	data, err := jsonv2.Marshal(list)
	if err != nil {
		r.t.Fatal(err)
	}
	r.write(filepath.Join(r.folder, "releases"), string(data))
}

// starts returns how the server was started since the last call.
func (r registry) starts() []fakeStart {
	r.t.Helper()
	file := filepath.Join(r.folder, "starts")
	data, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		r.t.Fatal(err)
	}
	os.Remove(file)
	var out []fakeStart
	for line := range bytes.Lines(data) {
		var s fakeStart
		if err := jsonv2.Unmarshal(line, &s); err != nil {
			r.t.Fatal(err)
		}
		if len(s.Args) == 0 || s.Args[0] != "config" {
			out = append(out, s)
		}
	}
	return out
}

// protect puts the guard in front.
func (r registry) protect(texts ...string) outcome {
	r.t.Helper()
	return r.expect(0, r.guard([]string{"y", "", "tickets"}, "on"), append(texts, "tickets is protected")...)
}

// runs starts a session, and checks which version it gets.
func (r registry) runs(want string) {
	r.t.Helper()
	r.starts()
	got := r.connect("tickets", hello, listing)
	starts := r.starts()
	if len(starts) != 1 || starts[0].Version != want {
		r.t.Fatalf("got %+v, want version %s\n%s", starts, want, got.stderr)
	}
}

// began changes the start date to one in the past.
func (r registry) began(ago time.Duration) {
	r.t.Helper()
	store, err := guard.Open(filepath.Base(filepath.Dir(r.data("releases.json"))))
	if err != nil {
		r.t.Fatal(err)
	}
	defer store.Close()
	saved, err := store.Releases()
	if err != nil {
		r.t.Fatal(err)
	}
	saved.Since = time.Now().Add(-ago).UTC().Truncate(time.Second)
	if err := store.SetReleases(*saved); err != nil {
		r.t.Fatal(err)
	}
}

func (r registry) since() time.Time {
	r.t.Helper()
	var doc struct {
		Since time.Time `json:"since"`
	}
	if err := jsonv2.Unmarshal([]byte(r.read(r.data("releases.json"))), &doc); err != nil {
		r.t.Fatal(err)
	}
	return doc.Since
}

// Of releases that are an hour, 13 and 15 days old, only the last one starts.
func TestNewReleaseWaits(t *testing.T) {
	for _, command := range []string{"npx -y tickets-mcp", "npm exec tickets-mcp", "uvx tickets-mcp", "uv tool run tickets-mcp"} {
		t.Run(command, func(t *testing.T) {
			r := newRegistry(t, command, 40*days)
			got := r.protect("New versions run after 14 days", "From now on, new versions of tickets wait 14 days.\n  To take one sooner: mcpstet guard update <server>\n")
			if strings.Contains(got.stdout, "lways runs the newest") {
				t.Error(got.stdout)
			}
			r.began(39 * days)
			r.release(40*days, 15*days, 13*days, hour)
			r.runs("360h")
			r.expect(1, r.guard(nil, "status"), "new versions run after 14 days")
		})
	}
}

// The version in use is an hour old, and keeps running. A newer one waits.
func TestReleaseInUseStays(t *testing.T) {
	r := newRegistry(t, "npx -y tickets-mcp", 40*days, hour)
	r.protect()
	r.runs("1h")
	time.Sleep(1100 * time.Millisecond) // the date has no parts of a second
	list := []fakeRelease{{Version: "960h", At: time.Now().Add(-40 * days)}, {Version: "1h", At: time.Now().Add(-hour)}, {Version: "0h", At: time.Now().Truncate(time.Second)}}
	data, _ := jsonv2.Marshal(list)
	r.write(filepath.Join(r.folder, "tools-0h"), tool("search", "Changed"))
	r.write(filepath.Join(r.folder, "releases"), string(data))
	r.runs("1h")

	// guard on for a protected server keeps the date.
	before := r.since()
	r.expect(0, r.guard([]string{"y", "", "tickets"}, "on", "tickets"))
	if !r.since().Equal(before) {
		t.Errorf("the start date moved from %s to %s", before, r.since())
	}
	r.runs("1h")

	r.expect(0, r.guard(nil, "update", "tickets"), "tickets takes its newest version at its next start. Later ones wait 14 days again.\n", "/mcp")
	r.runs("0h")
	r.expect(1, r.guard(nil, "status"), "waiting", "new versions run after 14 days")
}

// The server gets exactly the arguments and variables that it had before.
func TestServerGetsItsOwnArguments(t *testing.T) {
	r := newRegistry(t, "npx -y tickets-mcp --key s3cret & a|b", 40*days)
	r.protect()
	r.starts()
	r.connect("tickets", hello, listing)
	starts := r.starts()
	if len(starts) != 1 {
		t.Fatal(starts)
	}
	s := starts[0]
	if !strings.HasPrefix(s.Args[0], "--before=") || !slices.Equal(s.Args[1:], []string{"-y", "tickets-mcp", "--key", "s3cret", "&", "a|b"}) {
		t.Errorf("got %q", s.Args)
	}
	for _, v := range s.Vars {
		if _, value, _ := strings.Cut(v, "="); value != "" {
			t.Errorf("a new variable: %s", v)
		}
	}
	// The settings have the command as it was, and no argument is stored.
	if text := r.read(r.settings); strings.Contains(text, "before") {
		t.Error(text)
	}
	if text := r.read(r.data("releases.json")); strings.Contains(text, "s3cret") || strings.Contains(text, "key") {
		t.Error(text)
	}
}

func TestOwnLimitIsLeftAlone(t *testing.T) {
	const npmrc, uvToml = "registry=https://example.com\nmin-release-age=30\n", "exclude-newer = \"30 days\"\n"
	uvFolder := func(r registry) string {
		if runtime.GOOS == "windows" {
			return filepath.Join(os.Getenv("APPDATA"), "uv")
		}
		return filepath.Join(r.home, ".config", "uv")
	}
	for _, c := range []struct {
		name, command string
		set           func(r registry)
	}{
		{"command", "npx --before=2100-01-01T00:00:00Z tickets-mcp", nil},
		{"variable", "npx tickets-mcp", func(r registry) { r.t.Setenv("npm_config_min_release_age", "30") }},
		{"home", "npx tickets-mcp", func(r registry) { r.write(filepath.Join(r.home, ".npmrc"), npmrc) }},
		{"what npm names as the user's", "npx tickets-mcp", func(r registry) { r.write(filepath.Join(r.folder, "user-npmrc"), npmrc) }},
		{"what npm names for all", "npx tickets-mcp", func(r registry) { r.write(filepath.Join(r.folder, "global-npmrc"), npmrc) }},
		{"project", "npx tickets-mcp", func(r registry) { r.write(filepath.Join(r.project, ".npmrc"), npmrc) }},
		{"project above", "npx tickets-mcp", func(r registry) {
			r.write(filepath.Join(r.project, "package.json"), "{}")
			r.write(filepath.Join(r.project, ".npmrc"), npmrc)
			r.below()
		}},
		{"workspace above", "npx tickets-mcp", func(r registry) {
			r.write(filepath.Join(r.project, "package.json"), `{"workspaces":["below"]}`)
			r.write(filepath.Join(r.project, ".npmrc"), npmrc)
			r.write(filepath.Join(r.below(), "package.json"), "{}")
		}},
		{"another project folder", "npx --prefix ../other tickets-mcp", func(r registry) {
			if err := os.Mkdir(filepath.Join(r.home, "other"), 0o700); err != nil {
				r.t.Fatal(err)
			}
			r.write(filepath.Join(r.home, "other", ".npmrc"), npmrc)
		}},
		{"a file in the command", "npx --userconfig other tickets-mcp", func(r registry) { r.write(filepath.Join(r.project, "other"), npmrc) }},
		{"uv variable", "uvx tickets-mcp", func(r registry) { r.t.Setenv("UV_EXCLUDE_NEWER", "2026-01-01") }},
		{"uv settings", "uvx tickets-mcp", func(r registry) {
			if err := os.MkdirAll(uvFolder(r), 0o700); err != nil {
				r.t.Fatal(err)
			}
			r.write(filepath.Join(uvFolder(r), "uv.toml"), uvToml)
		}},
		{"uv file in a variable", "uvx tickets-mcp", func(r registry) {
			r.write(filepath.Join(r.folder, "uv.toml"), uvToml)
			r.t.Setenv("UV_CONFIG_FILE", filepath.Join(r.folder, "uv.toml"))
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRegistry(t, c.command, 40*days)
			if c.set != nil {
				c.set(r)
			}
			got := r.protect("notice: new versions run as soon as your own limit in npm or uv allows")
			if strings.Contains(got.stdout, "14 days") {
				t.Error(got.stdout)
			}
			r.starts()
			r.connect("tickets", hello, listing)
			for _, s := range r.starts() {
				if want := strings.Fields(c.command)[1:]; !slices.Equal(s.Args, want) {
					t.Errorf("got %q, want %q", s.Args, want)
				}
			}
			r.expect(0, r.guard(nil, "status"), "new versions run as soon as your own limit in npm or uv allows")
			r.expect(0, r.guard(nil, "update", "tickets"), "tickets follows your own limit")
		})
	}
}

// Someone who removes the old releases must not bring in a new one.
func TestNoReleaseIsOldEnough(t *testing.T) {
	r := newRegistry(t, "npx -y tickets-mcp", 40*days)
	r.protect()
	r.began(20 * days)
	r.release(hour)
	r.starts()
	got := r.connect("tickets", hello, listing)
	if got.code == 0 || !strings.Contains(got.stderr, "If that is the reason, run mcpstet guard on tickets-") || !strings.Contains(got.stderr, "ETARGET") {
		t.Errorf("exit %d: %s", got.code, got.stderr)
	}
	for _, s := range r.starts() {
		if s.Version != "" || !strings.HasPrefix(s.Args[0], "--before=") {
			t.Errorf("a start without the date: %+v", s)
		}
	}

	// Only guard on may take the new one, after a yes.
	const question = "Take its newest release instead?"
	r.expect(4, r.guard([]string{"y", "n", "n"}, "on", "tickets"), "No release of tickets from before ", question, "Start it without a date?")
	if slices.ContainsFunc(r.starts(), func(s fakeStart) bool { return s.Version != "" }) {
		t.Error("it started without a yes")
	}
	r.expect(0, r.guard([]string{"y", "y", "", "tickets"}, "on", "tickets"), question, "tickets is protected")
	r.runs("1h")
}

func TestRegistryWithoutDates(t *testing.T) {
	r := newRegistry(t, "uvx tickets-mcp", 40*days)
	r.write(filepath.Join(r.folder, "undated"), "")
	const question = "Start it without a date?"
	r.expect(4, r.guard([]string{"y", "n"}, "on"), "Without a date, new versions of it run at once.", question)
	r.expect(0, r.guard(nil, "status"), "not protected")
	r.starts()
	r.expect(0, r.guard([]string{"y", "y", "", "tickets"}, "on"), question, "Always runs the newest version", "MCPstet cannot delay new versions of tickets. If a start fetches one, it runs at once.\n")
	r.runs("960h")
	r.expect(0, r.guard(nil, "status"), "new versions run at once, without the 14 days")
	r.expect(0, r.guard(nil, "update", "tickets"), "New versions of tickets do not wait.")

	// The yes was for this package, in any version, and for no other.
	connected := func(command string) string {
		t.Helper()
		text := r.read(r.settings)
		r.write(r.settings, strings.Replace(text, "tickets-mcp", command, 1))
		r.starts()
		r.connect("tickets", hello, listing)
		r.write(r.settings, text)
		starts := r.starts()
		if len(starts) != 1 {
			t.Fatal(starts)
		}
		return starts[0].Args[0]
	}
	if got := connected("tickets-mcp@1.0.0"); got != "tickets-mcp@1.0.0" {
		t.Error(got)
	}
	if got := connected("other-mcp"); !strings.HasPrefix(got, "--exclude-newer=") {
		t.Error(got)
	}
}

// Only another program, package or version starts the 14 days over.
func TestStartDateFollowsThePackage(t *testing.T) {
	r := newRegistry(t, "npx -y tickets-mcp --folder one", 40*days)
	r.protect()
	r.began(20 * days)
	was := r.since()
	r.write(r.settings, strings.Replace(r.read(r.settings), "one", "two", 1))
	r.runs("960h")
	if !r.since().Equal(was) {
		t.Error("another argument moved the start date")
	}
	r.write(r.settings, strings.Replace(r.read(r.settings), `"tickets-mcp"`, `"tickets-mcp@1.2.3"`, 1))
	r.release(40*days, hour)
	r.runs("1h")
	if time.Since(r.since()) > time.Hour {
		t.Error("another version did not move the start date")
	}
	r.expect(1, r.guard(nil, "status"), "new versions of what it uses run after 14 days")
	r.expect(0, r.guard(nil, "update", "tickets"), "tickets stays at the version in your settings")
}

func TestStartDateAfterGuardOff(t *testing.T) {
	r := newRegistry(t, "npx -y tickets-mcp", 40*days)
	r.protect()
	r.began(20 * days)
	r.release(40*days, hour)
	r.runs("960h")
	r.expect(0, r.guard(nil, "off", "tickets"))
	r.expect(0, r.guard([]string{"y", "", "tickets"}, "on"))
	r.runs("1h")
}

func TestDamagedReleases(t *testing.T) {
	r := newRegistry(t, "npx -y tickets-mcp", 40*days)
	r.protect()
	file := r.data("releases.json")
	for _, damage := range []func(){
		func() { r.write(file, `{"formatVersion":1`) },
		func() { r.write(file, strings.Replace(r.read(file), `"formatVersion":1`, `"formatVersion":2`, 1)) },
		func() {
			r.write(file, strings.Replace(r.read(file), `"formatVersion":1`, `"formatVersion":1,"more":1`, 1))
		},
		func() { os.Remove(file) },
	} {
		damage()
		r.expect(0, r.guard(nil, "status"), "it is not known since when new versions wait, so that starts over at its next start")
		r.runs("960h")
		if time.Since(r.since()) > time.Hour {
			t.Error("the start date is not the one of this start")
		}
		r.expect(0, r.guard(nil, "status"), "new versions run after 14 days")
	}
}

// A clock that is wrong now must not take the version in use away.
func TestStartDateInTheFuture(t *testing.T) {
	r := newRegistry(t, "npx -y tickets-mcp", hour)
	r.protect()
	r.began(-300 * days)
	was := r.since()
	r.runs("1h")
	if !r.since().Equal(was) {
		t.Error("the start date moved")
	}
	r.expect(0, r.guard(nil, "status"), "new versions run at once until ", "because a clock was wrong")
	r.expect(0, r.guard([]string{"y", "", "tickets"}, "on", "tickets"))
	r.expect(0, r.guard(nil, "status"), "new versions run after 14 days")
}

// npm before version 7 starts packages with another program, which knows no
// date.
func TestOldNPM(t *testing.T) {
	r := newRegistry(t, "npx -y tickets-mcp", 40*days)
	r.write(filepath.Join(r.folder, "npm"), "6.14.18")
	r.protect("Always runs the newest version", "MCPstet cannot delay new versions of tickets.")
	r.starts()
	r.connect("tickets", hello, listing)
	if s := r.starts(); len(s) != 1 || s[0].Args[0] != "-y" {
		t.Errorf("%+v", s)
	}
}

// below makes a folder in the project and goes there.
func (r registry) below() string {
	r.t.Helper()
	folder := filepath.Join(r.project, "below")
	if err := os.Mkdir(folder, 0o700); err != nil {
		r.t.Fatal(err)
	}
	r.t.Chdir(folder)
	return folder
}

// npm does not read the settings of a folder above the project, so a limit
// there holds nothing back.
func TestLimitThatNPMDoesNotRead(t *testing.T) {
	r := newRegistry(t, "npx tickets-mcp", 40*days)
	r.write(filepath.Join(r.project, ".npmrc"), "min-release-age=30")
	r.write(filepath.Join(r.below(), "package.json"), "{}")
	r.protect("New versions run after 14 days")
	r.began(39 * days)
	r.release(40*days, hour)
	r.runs("960h")
}

// npm knows min-release-age only from 11.10 on. An older one starts the newest
// release, so the texts must not promise anything.
func TestLimitThatNPMDoesNotKnow(t *testing.T) {
	for _, c := range []struct {
		version, setting string
		own              bool
	}{{"10.9.11", "min-release-age=30", false}, {"11.9.0", "min-release-age=30", false}, {"11.10.0", "min-release-age=30", true}, {"12.0.1", "min-release-age=30", true}, {"10.9.11", "before=2026-01-01", true}} {
		r := newRegistry(t, "npx tickets-mcp", 40*days)
		r.write(filepath.Join(r.folder, "npm"), c.version)
		r.write(filepath.Join(r.home, ".npmrc"), c.setting)
		text := "new versions run as soon as your own limit"
		if !c.own {
			text = "new versions run at once, because your npm " + c.version + " does not know its setting min-release-age; update npm, then run mcpstet guard on tickets-"
		}
		got := r.protect()
		if strings.Contains(got.stdout, "own limit") != c.own {
			t.Errorf("%+v: %s", c, got.stdout)
		}
		r.expect(0, r.guard(nil, "status"), text)
	}
}

// npm lets every release through that has no date, so another registry than the
// public one gets no promise.
func TestOtherRegistry(t *testing.T) {
	for _, c := range []struct {
		command, key, value string
		public              bool
	}{
		{"npx tickets-mcp", "registry", "https://npm.example.com/", false},
		{"npx tickets-mcp", "registry", "https://registry.npmjs.org.example.com/", false},
		{"npx --registry https://npm.example.com tickets-mcp", "", "", false},
		{"npx --userconfig file tickets-mcp", "", "", false},
		{"npx --prefix . tickets-mcp", "", "", false},
		{"npx @scope/tickets-mcp", "@scope:registry", "https://npm.example.com/", false},
		{"npx @scope/tickets-mcp", "@other:registry", "https://npm.example.com/", true},
		{"npx @scope/tickets-mcp", "registry", "https://registry.npmjs.org/", true},
	} {
		r := newRegistry(t, c.command, 40*days)
		if strings.Contains(c.command, "file") {
			r.write(filepath.Join(r.project, "file"), "registry=https://npm.example.com/")
		}
		if strings.Contains(c.command, "prefix") {
			r.write(filepath.Join(r.project, ".npmrc"), "registry=https://npm.example.com/")
		}
		if c.key != "" {
			r.write(filepath.Join(r.folder, strings.ReplaceAll(c.key, ":", "-")), c.value)
		}
		got := r.protect()
		if promised := strings.Contains(got.stdout, "New versions run after 14 days"); promised != c.public {
			t.Errorf("%+v: promised %v", c, promised)
		}
		if said := strings.Contains(got.stdout, "For tickets, this needs a registry that says when each version came out."); said == c.public {
			t.Errorf("%+v: %s", c, got.stdout)
		}
		text := "new versions run after 14 days\n"
		if !c.public {
			text = "new versions run after 14 days, if your npm registry says when they came out\n"
		}
		r.expect(0, r.guard(nil, "status"), text)
		r.runs("960h")
	}
}

// With test versions only, npm finds nothing old enough as soon as a new one
// is out. A person can then do without the date for good.
func TestOnlyTestVersions(t *testing.T) {
	r := newRegistry(t, "npx tickets-mcp")
	r.releaseAs("-beta", 40*days)
	r.protect()
	r.began(20 * days)
	r.runs("960h-beta")
	r.releaseAs("-beta", 40*days, hour)
	r.starts()
	if got := r.connect("tickets", hello, listing); got.code == 0 || !strings.Contains(got.stderr, "run mcpstet guard on tickets-") {
		t.Errorf("exit %d: %s", got.code, got.stderr)
	}
	r.expect(0, r.guard([]string{"y", "n", "y", "", "tickets"}, "on", "tickets"), "only\npublish test versions", "tickets is protected")
	r.runs("1h-beta")
	r.releaseAs("-beta", 40*days, 2*hour, 0)
	r.runs("0h-beta")
}

// A guard update while a review is open must not be undone by it.
func TestUpdateDuringReview(t *testing.T) {
	r := newRegistry(t, "npx tickets-mcp", 40*days)
	r.protect()
	r.began(20 * days)
	r.release(40*days, hour)
	during := &surprise{typist: typist{answers: []string{"y", "", "tickets"}}, at: 2, do: func() {
		r.expect(0, r.guard(nil, "update", "tickets"), "takes its newest version")
	}}
	var out, errs bytes.Buffer
	a := app{stdin: strings.NewReader(""), stdout: &out, stderr: &errs, confirm: during, program: r.program}
	if code := a.run([]string{"guard", "on", "tickets"}); code != 0 || !during.done {
		t.Fatal(code, during.done, out.String(), errs.String())
	}
	r.runs("1h")
}

// surprise does something before one of the answers.
type surprise struct {
	typist
	at   int
	do   func()
	done bool
}

func (s *surprise) answer() (string, error) {
	if s.at--; s.at < 0 && !s.done {
		s.done = true
		s.do()
	}
	return s.typist.answer()
}

func TestNewVersionsInStatus(t *testing.T) {
	newDesk(t)
	const wait, atOnce = "new versions run after 14 days", "new versions run at once, without the 14 days"
	const remote = "it connects to a remote server, which can change at any time"
	for _, c := range []struct {
		command string
		want    []string
	}{
		{"npx tickets", []string{wait}},
		{"npx tickets@1.2.3", []string{"new versions of what it uses run after 14 days"}},
		{"bunx tickets", []string{atOnce}},
		{"bunx tickets@1.2.3", []string{"new versions of what it uses run at once, without the 14 days"}},
		{"pnpm dlx tickets", []string{atOnce}},
		{"npx github:someone/tickets", []string{atOnce}},
		{"npx mcp-remote https://example.com/mcp", []string{wait, remote}},
		{"docker run --pull always tickets", []string{atOnce}},
		{"docker run tickets", nil},
		{"node server.js", nil},
		{"uv run --with tickets server.py", []string{"MCPstet cannot tell whether this command fetches new versions, which would run at once"}},
		{"npx ./server", nil},
	} {
		parts := strings.Fields(c.command)
		v := newVersionsOf(configured{Server: clients.Server{Command: parts[0], Args: parts[1:]}})
		v.unsaved, v.releases.PublicRegistry = false, true
		if got := v.lines("id"); !slices.Equal(got, c.want) {
			t.Errorf("%s: got %q, want %q", c.command, got, c.want)
		}
	}
	if release.Wait != 14*days {
		t.Error("the texts say 14 days")
	}
}
