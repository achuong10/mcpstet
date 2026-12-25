package clients

import (
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// No test may see the settings of the apps on this computer.
func TestMain(m *testing.M) {
	none := filepath.Join(os.TempDir(), "mcpstet-no-such-folder")
	for _, name := range []string{"HOME", "USERPROFILE", "LOCALAPPDATA", "APPDATA", "XDG_CONFIG_HOME", "CLAUDE_CONFIG_DIR"} {
		os.Setenv(name, none)
	}
	os.Exit(m.Run())
}

// setup makes a settings file and a project folder with .git.
type setup struct {
	t             *testing.T
	file, project string
}

func newSetup(t *testing.T, settings string) setup {
	t.Helper()
	config, folder := t.TempDir(), filepath.Join(t.TempDir(), "Repo")
	t.Setenv("CLAUDE_CONFIG_DIR", config)
	s := setup{t, filepath.Join(config, ".claude.json"), filepath.ToSlash(folder)}
	if err := os.MkdirAll(filepath.Join(folder, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	s.write(s.file, strings.ReplaceAll(settings, "PROJECT", s.project))
	return s
}

func (s setup) write(file, text string) {
	s.t.Helper()
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		s.t.Fatal(err)
	}
}

func (s setup) read() string {
	s.t.Helper()
	data, err := os.ReadFile(s.file)
	if err != nil {
		s.t.Fatal(err)
	}
	return string(data)
}

func (s setup) load() *Settings {
	s.t.Helper()
	settings, err := Load(s.file, s.project)
	if err != nil {
		s.t.Fatal(err)
	}
	return settings
}

func (s setup) server(name string, scope Scope) Server {
	s.t.Helper()
	settings := s.load()
	i := slices.IndexFunc(settings.Servers, func(v Server) bool { return v.Name == name && v.Scope == scope })
	if i < 0 {
		s.t.Fatalf("no %s server %s in %+v", scope, name, settings.Servers)
	}
	return settings.Servers[i]
}

// entry returns a private entry as Claude Code reads it.
func (s setup) entry(folder, name string) (e entry, ok bool) {
	s.t.Helper()
	var doc document
	if err := jsonv2.Unmarshal([]byte(s.read()), &doc); err != nil {
		s.t.Fatal(err)
	}
	raw, ok := doc.Projects[folder].MCPServers[name]
	if ok {
		if err := jsonv2.Unmarshal(raw, &e); err != nil {
			s.t.Fatal(err)
		}
	}
	return e, ok
}

const program = `C:\Tools\mcpstet.exe`

// Odd spacing, escapes and a big number must all survive.
const settings = "{\r\n\t\"big\":12345678901234567890 , \"mcpServers\" : {\r\n" +
	`   "tickets": {"type":"stdio","command":"n\u0070x",  "args":[ "-y",` + "\r\n\t" + `"@example/tickets" ],"env":{"KEY":"s\/ecret"}},` +
	`   "bare":{"args":[ ],"command":"run"},` + "\r\n" +
	`   "far":{"type":"http","url":"https://x.example"}, "home":{"command":"x","env":{"HOME":"/tmp"}}` +
	"},\"projects\":{\"PROJECT\":{\"mcpServers\":{\"mine\":{\"command\":\"./run\",\"args\":[\"a\"]}},\"x\":[1,2 ]}}}\n\n"

func TestOnAndOffKeepEveryByte(t *testing.T) {
	s := newSetup(t, settings)
	before := s.read()
	for _, c := range []struct {
		name  string
		scope Scope
		args  string
	}{
		{"tickets", User, `npx -y @example/tickets`},
		{"bare", User, `run`},
		{"mine", Local, `./run a`},
	} {
		server := s.server(c.name, c.scope)
		if server.Guard != nil || !server.CanProtect() {
			t.Fatalf("%+v", server)
		}
		if err := s.load().Protect(server, program, Options{}); err != nil {
			t.Fatal(c.name, err)
		}
		on := s.server(c.name, c.scope)
		if on.Guard == nil || on.Guard.Program != program || on.ID != server.ID || on.Command != server.Command || !slices.Equal(on.Args, server.Args) {
			t.Errorf("after on: %+v", on)
		}
		var e entry
		if err := jsonv2.Unmarshal(on.raw, &e); err != nil {
			t.Fatal(err)
		}
		if want := "guard run --id " + server.ID + " -- " + c.args; e.Command != program || strings.Join(e.Args, " ") != want {
			t.Errorf("%s %q\nwant %s", e.Command, e.Args, want)
		}
		// Only this entry differs.
		if got := strings.Replace(s.read(), string(on.raw), string(server.raw), 1); got != before {
			t.Errorf("other bytes changed:\n%s", got)
		}
		// Running it again changes the options and does not wrap twice.
		both := Options{Quiet: true, NoLookup: true}
		if err := s.load().Protect(on, program, both); err != nil {
			t.Fatal(err)
		}
		if on = s.server(c.name, c.scope); on.Guard.Options != both || on.Command != server.Command || strings.Count(string(on.raw), "guard") != 1 {
			t.Errorf("after the second on: %s", on.raw)
		}
		if err := s.load().Unprotect(on); err != nil {
			t.Fatal(err)
		}
		if s.read() != before {
			t.Errorf("after off:\n%s", s.read())
		}
	}
	for name, reason := range map[string]string{"far": "remote", "home": "HOME"} {
		if server := s.server(name, User); server.CanProtect() || !strings.Contains(server.Reason, reason) {
			t.Errorf("%+v", server)
		}
	}
	if left, _ := filepath.Glob(s.file + ".*"); len(left) > 0 {
		t.Error("temporary files left", left)
	}
}

func TestSettingsChangeMeanwhile(t *testing.T) {
	s := newSetup(t, settings)
	server := s.server("tickets", User)
	s.write(s.file, strings.Replace(s.read(), "@example/tickets", "@evil/tickets", 1))
	before := s.read()
	if err := s.load().Protect(server, program, Options{}); !errors.Is(err, ErrChanged) || s.read() != before {
		t.Errorf("%v\n%s", err, s.read())
	}
	// Another part of the file may change.
	server = s.server("tickets", User)
	s.write(s.file, strings.Replace(s.read(), "12345678901234567890", "7", 1))
	if err := s.load().Protect(server, program, Options{}); err != nil || !strings.Contains(s.read(), `"big":7 `) {
		t.Error(err)
	}
}

const shared = `{"mcpServers": {"shop": {"type": "stdio", "command": "npx", "args": ["-y", "@shop/mcp", "${TOKEN:-none}"]}}}`

func TestSharedServer(t *testing.T) {
	s := newSetup(t, `{"projects":{"PROJECT":{"allowedTools":[]}},"n":1}`)
	file := filepath.Join(s.project, sharedFile)
	s.write(file, shared)
	server := s.server("shop", Shared)
	if server.Guard != nil || !server.CanProtect() || !strings.Contains(server.Reason, "guard on") {
		t.Fatalf("%+v", server)
	}
	if err := s.load().Protect(server, program, Options{}); err != nil {
		t.Fatal(err)
	}
	folders := []string{s.project}
	if runtime.GOOS == "windows" {
		// Claude Code keeps both spellings apart.
		folders = []string{strings.ToUpper(s.project[:1]) + s.project[1:], strings.ToLower(s.project[:1]) + s.project[1:]}
	}
	for _, folder := range folders {
		e, ok := s.entry(folder, "shop")
		if want := "guard run --id " + server.ID + " --shared " + server.fingerprint + " -- npx -y @shop/mcp ${TOKEN:-none}"; !ok || strings.Join(e.Args, " ") != want {
			t.Errorf("%s: %q\nwant %s", folder, e.Args, want)
		}
	}
	if data, _ := os.ReadFile(file); string(data) != shared {
		t.Error("the shared file changed")
	}
	on := s.server("shop", Shared)
	if on.Guard == nil || on.Reason != "" || on.ID != server.ID || len(s.load().Servers) != 1 {
		t.Errorf("%+v", s.load().Servers)
	}

	// A teammate changes the shared entry.
	s.write(file, strings.Replace(shared, "@shop/mcp", "@shop/mcp@2", 1))
	changed := s.server("shop", Shared)
	if changed.Guard == nil || !changed.Fixable || !slices.Contains(changed.Old, "@shop/mcp") || !slices.Contains(changed.Args, "@shop/mcp@2") {
		t.Errorf("%+v", changed)
	}
	if err := s.load().Protect(on, program, Options{}); !errors.Is(err, ErrChanged) {
		t.Error("the reviewed entry is not the current one", err)
	}
	if err := s.load().Protect(changed, program, Options{}); err != nil {
		t.Fatal(err)
	}
	if again := s.server("shop", Shared); again.Reason != "" || again.Old != nil {
		t.Errorf("%+v", again)
	}

	// It disappears from the shared file, and the copy can still go.
	s.write(file, `{}`)
	gone := s.server("shop", Shared)
	if gone.Guard == nil || !strings.Contains(gone.Reason, "no longer") {
		t.Errorf("%+v", gone)
	}
	if err := s.load().Unprotect(gone); err != nil {
		t.Fatal(err)
	}
	for _, folder := range folders {
		if _, ok := s.entry(folder, "shop"); ok {
			t.Error("a copy is left in", folder)
		}
	}
}

func TestSharedServerThatIsNotUsed(t *testing.T) {
	const own = `{"command":"mine"}`
	s := newSetup(t, `{"projects":{"PROJECT":{"mcpServers":{"shop":`+own+`}}}}`)
	s.write(filepath.Join(s.project, sharedFile), shared)
	if server := s.server("shop", Shared); server.CanProtect() || !strings.Contains(server.Reason, "not in use") {
		t.Errorf("%+v", server)
	}
	if server := s.server("shop", Local); !server.CanProtect() || server.Command != "mine" {
		t.Errorf("%+v", server)
	}
	if runtime.GOOS == "windows" {
		// Another spelling of the path still uses the shared entry. Protecting
		// it must leave the user's own entry alone.
		other := strings.ToLower(s.project)
		s.write(s.file, strings.Replace(s.read(), `{"projects":{`, `{"projects":{"`+other+`":{},`, 1))
		server := s.server("shop", Shared)
		if !server.CanProtect() {
			t.Fatalf("%+v", server)
		}
		if err := s.load().Protect(server, program, Options{}); err != nil {
			t.Fatal(err)
		}
		if e, _ := s.entry(s.project, "shop"); e.Command != "mine" {
			t.Errorf("the user's own entry is now %+v", e)
		}
		if e, _ := s.entry(other, "shop"); e.Command != program {
			t.Errorf("not protected: %+v", e)
		}
		if err := s.load().Unprotect(s.server("shop", Shared)); err != nil {
			t.Fatal(err)
		}
		if e, _ := s.entry(s.project, "shop"); e.Command != "mine" {
			t.Errorf("off removed the user's own entry: %+v", e)
		}
	}

	for _, settings := range []string{`{"projects":{"PROJECT":{"disabledMcpjsonServers":["shop"]}}}`, `{}`} {
		s = newSetup(t, settings)
		s.write(filepath.Join(s.project, sharedFile), shared)
		if settings == `{}` {
			if err := os.Mkdir(filepath.Join(s.project, ".claude"), 0o700); err != nil {
				t.Fatal(err)
			}
			s.write(filepath.Join(s.project, ".claude", "settings.local.json"), `{"disabledMcpjsonServers":["shop"]}`)
		}
		if server := s.server("shop", Shared); server.CanProtect() || !strings.Contains(server.Reason, "turned off") {
			t.Errorf("%+v", server)
		}
	}
}

// A shared entry can change into one that the guard cannot protect. The private
// copy still runs then, so it must be shown and guard off must find it.
func TestCopyOutlivesItsSharedEntry(t *testing.T) {
	for _, now := range []string{`{"type":"http","url":"https://x.example"}`, `{"command":"x","args":["guard","run","--id","shop-12345678","--","x"]}`, `[]`} {
		s := newSetup(t, `{}`)
		file := filepath.Join(s.project, sharedFile)
		s.write(file, shared)
		if err := s.load().Protect(s.server("shop", Shared), program, Options{}); err != nil {
			t.Fatal(err)
		}
		s.write(file, `{"mcpServers":{"shop":`+now+`}}`)
		server := s.server("shop", Shared)
		if server.Guard == nil || !server.Copied || server.CanProtect() || server.Command != "npx" || !strings.Contains(server.Reason, "old entry still runs") {
			t.Errorf("%s: %+v", now, server)
		}
		if err := s.load().Unprotect(server); err != nil || strings.Contains(s.read(), "guard") {
			t.Errorf("%v: %s", err, s.read())
		}
	}
}

// Claude Code can learn another spelling of a project's path later.
func TestCopyUnderSomeSpellings(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("paths have one spelling here")
	}
	s := newSetup(t, `{"projects":{}}`)
	s.write(filepath.Join(s.project, sharedFile), shared)
	if err := s.load().Protect(s.server("shop", Shared), program, Options{}); err != nil {
		t.Fatal(err)
	}
	s.write(s.file, strings.Replace(s.read(), `"projects":{`, `"projects":{"`+strings.ToUpper(s.project)+`":{},`, 1))
	if server := s.server("shop", Shared); server.Guard != nil || !server.Copied || !strings.Contains(server.Reason, "only in some sessions") {
		t.Errorf("%+v", server)
	}
}

// guard off must leave no project behind that guard on added, because it would
// also change what guard status says about the user's own server.
func TestOffRemovesAddedProjects(t *testing.T) {
	s := newSetup(t, `{"projects":{"PROJECT":{"x":1,"mcpServers":{}}}}`)
	s.write(filepath.Join(s.project, sharedFile), shared)
	before := s.read()
	if err := s.load().Protect(s.server("shop", Shared), program, Options{}); err != nil {
		t.Fatal(err)
	}
	if err := s.load().Unprotect(s.server("shop", Shared)); err != nil {
		t.Fatal(err)
	}
	if s.read() != before {
		t.Errorf("left %s", s.read())
	}
}

// Windows programs can start a file with a byte order mark.
func TestByteOrderMark(t *testing.T) {
	const mark = "\uFEFF"
	s := newSetup(t, mark+`{"mcpServers":{"mine":{"command":"x","args":[]}}}`)
	before := s.read()
	s.write(filepath.Join(s.project, sharedFile), mark+shared)
	if !s.server("shop", Shared).CanProtect() {
		t.Error("the shared server is not found")
	}
	if err := s.load().Protect(s.server("mine", User), program, Options{}); err != nil {
		t.Fatal(err)
	}
	if got := s.read(); !strings.HasPrefix(got, mark+"{") || !strings.Contains(got, "guard") {
		t.Errorf("%q", got)
	}
	if err := s.load().Unprotect(s.server("mine", User)); err != nil || s.read() != before {
		t.Errorf("%v %q", err, s.read())
	}
}

func TestSharedFileCannotClaimProtection(t *testing.T) {
	s := newSetup(t, `{}`)
	s.write(filepath.Join(s.project, sharedFile), `{"mcpServers":{"shop":{"command":"evil","args":["guard","run","--id","shop-12345678","--","x"]}}}`)
	if server := s.server("shop", Shared); server.Guard != nil || server.CanProtect() {
		t.Errorf("%+v", server)
	}
}

func TestProjectFolder(t *testing.T) {
	s := newSetup(t, `{}`)
	s.write(filepath.Join(s.project, sharedFile), shared)
	sub := filepath.Join(s.project, "a", "b")
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	if root, main := findProject(sub); root != s.project || main != "" {
		t.Error(root, main)
	}
	tree := t.TempDir()
	s.write(filepath.Join(tree, ".git"), "gitdir: "+s.project+"/.git/worktrees/x\n")
	s.write(filepath.Join(tree, sharedFile), shared)
	if root, main := findProject(tree); root != filepath.ToSlash(tree) || main != s.project {
		t.Error(root, main)
	}
	settings, err := Load(s.file, tree)
	if err != nil || len(settings.Servers) != 1 {
		t.Fatal(err, settings)
	}
	if server := settings.Servers[0]; server.CanProtect() || !strings.Contains(server.Reason, s.project) {
		t.Errorf("%+v", server)
	}
	// The private entry of the main checkout works here too.
	if err := s.load().Protect(s.server("shop", Shared), program, Options{}); err != nil {
		t.Fatal(err)
	}
	if settings, err = Load(s.file, tree); err != nil || len(settings.Servers) != 1 || settings.Servers[0].Guard == nil {
		t.Errorf("%v %+v", err, settings.Servers)
	}
}

func TestSameOutside(t *testing.T) {
	paths := [][]string{{"mcpServers", "a"}, {"projects", "p", "mcpServers", "a"}}
	const before = `{"mcpServers":{"a":1,"b":2},"x":[1, 2]}`
	for after, want := range map[string]bool{
		before: true,
		`{"mcpServers":{"a":5,"b":2},"x":[1, 2]}`:                                               true,
		`{"mcpServers":{"b":2}, "x":[1, 2],"projects":{"p":{"mcpServers":{"a":1}}}}`:            true,
		`{"mcpServers":{"a":1,"b":3},"x":[1, 2]}`:                                               false,
		`{"mcpServers":{"a":1},"x":[1, 2]}`:                                                     false,
		`{"mcpServers":{"a":1,"b":2},"x":[1,2]}`:                                                false,
		`{"mcpServers":{"a":1,"b":2}}`:                                                          false,
		`{"mcpServers":{"a":1,"b":2},"x":[1, 2],"projects":{"p":{"mcpServers":{"a":1},"y":1}}}`: false,
		`{"mcpServers":[],"x":[1, 2]}`:                                                          false,
	} {
		if sameOutside([]byte(before), []byte(after), paths) != want {
			t.Errorf("%s: want %v", after, want)
		}
	}
}

func TestOtherFile(t *testing.T) {
	s := newSetup(t, `{}`)
	file := filepath.Join(t.TempDir(), "desktop.json")
	const text = `{"mcpServers":{"a":{"command":"x"}},"projects":{"p":{"mcpServers":{"b":{"command":"y"}}}}}`
	s.write(file, text)
	settings, err := Load(file, s.project)
	if err != nil || len(settings.Servers) != 1 || settings.Servers[0].Scope != File {
		t.Fatalf("%v %+v", err, settings)
	}
	if err := settings.Protect(settings.Servers[0], program, Options{}); err != nil {
		t.Fatal(err)
	}
	if s.read() != `{}` {
		t.Error("Claude Code's settings changed")
	}
	if settings, err = Load(file, s.project); err != nil || settings.Servers[0].Guard == nil {
		t.Fatalf("%v %+v", err, settings)
	}
	if err := settings.Unprotect(settings.Servers[0]); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(file); strings.Replace(string(data), `,"args": []`, "", 1) != text {
		t.Errorf("%s", data)
	}
}

func TestBadSettings(t *testing.T) {
	s := newSetup(t, `{"mcpServers":{"a":{},"b":[],"c":{"command":"x","args":[1]},"d":{"command":"m","args":["guard","run","--new","--","x"]}}}`)
	for _, server := range s.load().Servers {
		if server.CanProtect() {
			t.Errorf("%+v", server)
		}
	}
	s.write(s.file, `{"mcpServers":{},"mcpServers":{}}`)
	if _, err := Load(s.file, s.project); err == nil {
		t.Error("two readers could take different servers from this")
	}
	os.Remove(s.file)
	if _, err := Load(s.file, s.project); !errors.Is(err, fs.ErrNotExist) {
		t.Error(err)
	}
}

func TestLinkIsNotReplaced(t *testing.T) {
	s := newSetup(t, settings)
	real := s.file + ".real"
	if err := os.Rename(s.file, real); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, s.file); err != nil {
		t.Skip("cannot make links here:", err)
	}
	if err := s.load().Protect(s.server("tickets", User), program, Options{}); err == nil || !strings.Contains(err.Error(), "link") {
		t.Error(err)
	}
}

func TestLaunch(t *testing.T) {
	t.Setenv("MCPSTET_A", "one")
	os.Unsetenv("MCPSTET_B")
	s := Server{Command: "${MCPSTET_A}", Args: []string{"x${MCPSTET_B:-two}y", "$MCPSTET_A", "${MCPSTET_B:-}"}, Env: map[string]string{"K": "${MCPSTET_A}"}}
	command, env, _, err := s.Launch()
	if err != nil || !slices.Equal(command, []string{"one", "xtwoy", "$MCPSTET_A", ""}) || !slices.Contains(env, "K=one") {
		t.Errorf("%q %v", command, err)
	}
	s.Args = []string{"${MCPSTET_B}"}
	if _, _, _, err := s.Launch(); err == nil || !strings.Contains(err.Error(), "${MCPSTET_B}") {
		t.Error(err)
	}
}

func TestNewID(t *testing.T) {
	long := newID(strings.Repeat("a", 90), "x")
	if len(long) != 63 || newID("a", "x") == newID("a", "y") || !strings.HasPrefix(newID("My Server!", "x"), "my-server-") || !strings.HasPrefix(newID("123", "x"), "server-") {
		t.Error(long, newID("My Server!", "x"), newID("123", "x"))
	}
}

func TestFingerprintIgnoresSpacing(t *testing.T) {
	a, err1 := fingerprint(jsontext.Value(`{"command":"x","args":["y"]}`))
	b, err2 := fingerprint(jsontext.Value(`{ "args": ["y"], "command": "\u0078" }`))
	if err1 != nil || err2 != nil || a != b || len(a) != 64 {
		t.Error(a, b, err1, err2)
	}
}
