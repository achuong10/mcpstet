package clients

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// computer is a home folder with a project below it.
type computer struct {
	t             *testing.T
	home, project string
}

func newComputer(t *testing.T) computer {
	t.Helper()
	c := computer{t: t, home: t.TempDir()}
	c.project = filepath.Join(c.home, "code", "shop")
	for name, value := range map[string]string{
		"HOME": c.home, "USERPROFILE": c.home, "CLAUDE_CONFIG_DIR": "", "XDG_CONFIG_HOME": "",
		"LOCALAPPDATA": filepath.Join(c.home, "AppData", "Local"), "APPDATA": filepath.Join(c.home, "AppData", "Roaming"),
	} {
		t.Setenv(name, value)
	}
	c.write(filepath.Join(c.project, ".git", "HEAD"), "")
	return c
}

func (c computer) write(file, text string) string {
	c.t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		c.t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		c.t.Fatal(err)
	}
	return file
}

// desktop returns the settings file of Claude Desktop on this system.
func (c computer) desktop() string {
	switch runtime.GOOS {
	case "windows":
		return filepath.Join(c.home, "AppData", "Local", "Claude-Data", "claude_x1", desktopFile)
	case "darwin":
		return filepath.Join(c.home, "Library", "Application Support", "Claude", desktopFile)
	}
	return filepath.Join(c.home, ".config", "Claude", desktopFile)
}

func (c computer) cursor() string { return filepath.Join(c.home, ".cursor", "mcp.json") }

func one(name string) string {
	return `{"mcpServers": {"` + name + `": {"command": "run", "args": ["` + name + `"]}}}`
}

// names returns what Find finds, as title:server.
func names(found []*Settings) []string {
	var out []string
	for _, s := range found {
		for _, server := range s.Servers {
			out = append(out, s.Title+":"+server.Name)
		}
	}
	return out
}

func (c computer) finds(cwd string, want ...string) []*Settings {
	c.t.Helper()
	found, problems := Find(cwd)
	if got := names(found); !slices.Equal(got, want) || problems != nil {
		c.t.Errorf("found %q, want %q; problems %v", got, want, problems)
	}
	return found
}

func TestFindEveryApp(t *testing.T) {
	c := newComputer(t)
	c.finds(c.project)
	files := []string{
		c.write(filepath.Join(c.home, ".claude.json"), `{"mcpServers": {"a": {"command": "run"}}}`),
		c.write(c.desktop(), one("b")),
		c.write(c.cursor(), one("c")),
	}
	before := map[string]string{}
	for _, file := range files {
		data, _ := os.ReadFile(file)
		before[file] = string(data)
	}
	found := c.finds(c.project, "Claude Code:a", "Claude Desktop:b", "Cursor:c")
	apps := []App{ClaudeCode, ClaudeDesktop, Cursor}
	for i, s := range found {
		if s.App != apps[i] {
			t.Errorf("%s has app %s", s.Title, s.App)
		}
		if err := s.Protect(s.Servers[0], program, Options{}); err != nil {
			t.Fatal(err)
		}
	}
	for _, s := range c.finds(c.project, "Claude Code:a", "Claude Desktop:b", "Cursor:c") {
		if s.Servers[0].Guard == nil {
			t.Errorf("%s is not protected", s.Title)
		}
		if err := s.Unprotect(s.Servers[0]); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range files[1:] {
		if data, _ := os.ReadFile(file); string(data) != before[file] {
			t.Errorf("%s is now %s", file, data)
		}
	}
}

func TestFindGoesOnAfterAProblem(t *testing.T) {
	c := newComputer(t)
	c.write(filepath.Join(c.home, ".claude.json"), one("a"))
	damaged := c.write(c.desktop(), `{"mcpServers": `)
	c.write(c.cursor(), one("c"))
	found, problems := Find(c.project)
	if got := names(found); !slices.Equal(got, []string{"Claude Code:a", "Cursor:c"}) {
		t.Error(got)
	}
	if len(problems) != 1 || problems[0].App != ClaudeDesktop || problems[0].File != damaged || !strings.Contains(problems[0].Err.Error(), "not valid JSON") {
		t.Errorf("%+v", problems)
	}
}

// The id of a server in a file with a plain list depends on the file only, so
// approvals from before the apps were known still count.
func TestIDsStayTheSame(t *testing.T) {
	c := newComputer(t)
	for _, file := range []string{c.write(c.desktop(), one("b")), c.write(c.cursor(), one("c")), c.write(filepath.Join(c.project, ".cursor", "mcp.json"), one("d"))} {
		name := map[string]string{c.desktop(): "b", c.cursor(): "c"}[file]
		if name == "" {
			name = "d"
		}
		want := newID(name, fold(filepath.ToSlash(file)), "file", "")
		s, err := Load(file, c.project)
		if err != nil || s.Servers[0].ID != want || s.Servers[0].Scope != File || !s.Servers[0].CanProtect() {
			t.Errorf("%v %+v, want id %s", err, s, want)
		}
		found, _ := Find(c.project)
		if !slices.ContainsFunc(found, func(s *Settings) bool { return s.File == file && s.Servers[0].ID == want }) {
			t.Errorf("Find gives %s another id", file)
		}
	}
}

func TestLoadKnowsTheApps(t *testing.T) {
	c := newComputer(t)
	for file, want := range map[string]App{
		c.write(filepath.Join(c.home, ".claude.json"), `{"projects":{"/x":{"mcpServers":{"p":{"command":"run"}}}}}`): ClaudeCode,
		c.write(filepath.Join(c.project, ".mcp.json"), one("m")):                                                     ClaudeCode,
		c.write(c.desktop(), one("b")):                                     ClaudeDesktop,
		c.write(c.cursor(), one("c")):                                      Cursor,
		c.write(filepath.Join(c.project, ".cursor", "mcp.json"), one("d")): Cursor,
		c.write(filepath.Join(c.home, "other.json"), one("e")):             OtherFile,
	} {
		s, err := Load(file, c.project)
		if err != nil || s.App != want || len(s.Servers) == 0 {
			t.Errorf("%s: %v %+v, want %s", file, err, s, want)
		}
	}
}

func TestSharedCursorServers(t *testing.T) {
	c := newComputer(t)
	c.write(c.cursor(), one("own"))
	file := c.write(filepath.Join(c.project, ".cursor", "mcp.json"), `{"mcpServers": {"team": {"command": "run"}, "far": {"url": "https://x.example"}}}`)
	below := filepath.Join(c.project, "web")
	c.write(filepath.Join(below, "x"), "")
	for cwd, path := range map[string]string{c.project: "--config .cursor/mcp.json if", below: "--config ../.cursor/mcp.json if"} {
		found := c.finds(cwd, "Cursor:own", "Cursor:far", "Cursor:team")
		if s := found[0].Servers[0]; !s.CanProtect() {
			t.Errorf("%+v", s)
		}
		if s := found[1].Servers[0]; s.CanProtect() || !strings.Contains(s.Reason, "remote") {
			t.Errorf("%+v", s)
		}
		if s := found[1].Servers[1]; s.CanProtect() || !strings.Contains(s.Reason, path) || !strings.Contains(s.Reason, "it is in the project's shared .cursor/mcp.json") {
			t.Errorf("%+v", s)
		}
	}
	// The home folder has a .cursor, but is no project.
	c.finds(c.home, "Cursor:own")
	c.finds(filepath.Join(c.home, "code"), "Cursor:own")

	// One that runs the guard already has its real state, and can be undone.
	s, err := Load(file, c.project)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Protect(s.Servers[1], program, Options{}); err != nil {
		t.Fatal(err)
	}
	found := c.finds(c.project, "Cursor:own", "Cursor:far", "Cursor:team")
	if s := found[1].Servers[1]; s.Guard == nil || s.Reason != "" {
		t.Errorf("%+v", s)
	}
	if err := found[1].Unprotect(found[1].Servers[1]); err != nil {
		t.Error(err)
	}
}

func TestSharedServersWithoutClaudeCode(t *testing.T) {
	c := newComputer(t)
	c.write(filepath.Join(c.project, ".mcp.json"), `{"mcpServers": {"team": {"command": "run"}, "far": {"url": "https://x.example"}}}`)
	found := c.finds(c.project, "Claude Code:far", "Claude Code:team")
	for i, want := range []string{"remote", "Claude Code has not been started on this computer"} {
		if s := found[0].Servers[i]; s.CanProtect() || s.Guard != nil || !strings.Contains(s.Reason, want) {
			t.Errorf("%+v", s)
		}
	}
}

func TestCursorVariables(t *testing.T) {
	c := newComputer(t)
	t.Setenv("MCPSTET_A", "one")
	os.Unsetenv("MCPSTET_B")
	sep := string(filepath.Separator)
	c.write(c.cursor(), `{"mcpServers": {"s": {"command": "${userHome}${/}run", "args": ["${workspaceFolder}${pathSeparator}x", "${workspaceFolderBasename}", "a${env:MCPSTET_A}b", "$MCPSTET_A"], "env": {"K": "${env:MCPSTET_A}"}, "envFile": ".env"}}}`)
	server := c.finds(c.project, "Cursor:s")[0].Servers[0]
	command, env, dir, err := server.Launch()
	if want := []string{c.home + sep + "run", c.project + sep + "x", "shop", "aoneb", "$MCPSTET_A"}; err != nil || !slices.Equal(command, want) || !slices.Contains(env, "K=one") || !sameFile(dir, c.project) {
		t.Errorf("%q in %q, want %q (%v)", command, dir, want, err)
	}
	if server.EnvFile != ".env" {
		t.Errorf("envFile is %q", server.EnvFile)
	}

	// Without a project there is no workspace, and the home folder is used.
	if _, _, dir, err := c.finds(c.home, "Cursor:s")[0].Servers[0].Launch(); err == nil || !strings.Contains(err.Error(), "its settings use ${workspaceFolder}, which is not set here") || !sameFile(dir, c.home) {
		t.Error(dir, err)
	}
	for _, name := range []string{"${env:MCPSTET_B}", "${HOME}", "${}", "${file}", "${env:}"} {
		c.write(c.cursor(), `{"mcpServers": {"s": {"command": "run", "args": ["`+name+`"]}}}`)
		s := c.finds(c.project, "Cursor:s")[0]
		if _, _, _, err := s.Servers[0].Launch(); err == nil || !strings.Contains(err.Error(), "its settings use "+name+", which is not set here") {
			t.Errorf("%s: %v", name, err)
		}
		// The settings keep the text for Cursor to fill in.
		if err := s.Protect(s.Servers[0], program, Options{}); err != nil {
			t.Fatal(err)
		}
		if data, _ := os.ReadFile(c.cursor()); !strings.Contains(string(data), `"`+name+`"`) {
			t.Errorf("%s is gone: %s", name, data)
		}
	}
}

func TestDesktopFillsInNothing(t *testing.T) {
	c := newComputer(t)
	c.write(c.desktop(), `{"mcpServers": {"s": {"command": "run", "args": ["${HOME}", "${env:HOME}"], "env": {"K": "${HOME}"}, "envFile": ".env"}}}`)
	server := c.finds(c.project, "Claude Desktop:s")[0].Servers[0]
	command, env, dir, err := server.Launch()
	if err != nil || !slices.Equal(command, []string{"run", "${HOME}", "${env:HOME}"}) || !slices.Contains(env, "K=${HOME}") || !sameFile(dir, c.home) || server.EnvFile != "" {
		t.Errorf("%q in %q, %v, %q", command, dir, err, server.EnvFile)
	}
}
