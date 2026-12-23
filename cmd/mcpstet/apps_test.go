package main

import (
	jsonv2 "encoding/json/v2"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// put writes a file and the folders on the way to it.
func (d desk) put(text string, path ...string) string {
	d.t.Helper()
	file := filepath.Join(append([]string{d.home}, path...)...)
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		d.t.Fatal(err)
	}
	d.write(file, text)
	return file
}

func (d desk) list(name string) string { return `{"mcpServers": {"` + name + `": ` + d.entry() + `}}` }

// desktop writes the settings of Claude Desktop.
func (d desk) desktop(text string) string {
	switch runtime.GOOS {
	case "windows":
		return d.put(text, "AppData", "Local", "Claude-Data", "claude_x1", "claude_desktop_config.json")
	case "darwin":
		return d.put(text, "Library", "Application Support", "Claude", "claude_desktop_config.json")
	}
	return d.put(text, ".config", "Claude", "claude_desktop_config.json")
}

func TestGuardInThreeApps(t *testing.T) {
	d := newDesk(t)
	desktop := d.desktop(d.list("files"))
	cursor := d.put(`{"mcpServers": {"notes": `+d.entry()+`, "linear": {"url": "https://x.example"}}}`, ".cursor", "mcp.json")
	files := []string{d.settings, desktop, cursor}
	var before []string
	for _, file := range files {
		before = append(before, d.read(file))
	}
	got := d.expect(0, d.guard([]string{"y", "tickets", "files", "notes"}, "on"),
		"MCPstet found 3 local servers to review:\n\nClaude Code\n  tickets          ", "\nClaude Desktop\n  files            ", "\nCursor\n  notes            ",
		"Not covered:\n  Claude Code, far: it is remote", "\n  Cursor, linear: it is remote",
		"Starting files (Claude Desktop) to read its tools...",
		"\nTo use it, reconnect with /mcp in Claude Code, or restart Claude Code.\nTo use it, quit Claude Desktop completely and open it again.\nTo use it, restart Cursor.\n",
		"Same list as \"tickets\" in Claude Code, which you approved.\n")
	// The first one has no other to compare with.
	if n := strings.Count(got.stdout, "Same list as"); n != 2 {
		t.Errorf("the note is there %d times", n)
	}
	d.expect(0, d.guard(nil, "status"), "Claude Code\n  not protected     far  (all your projects)\n", "  protected         tickets  (all your projects)\n                    2 approved tools\n",
		"Claude Desktop\n  protected         files  (", "Cursor\n  not protected     linear", "  protected         notes  (",
		"\nNot checked: plugin servers, claude.ai connectors, Claude Desktop extensions and other apps.\n")

	var report struct {
		Servers []struct {
			App  string `json:"app"`
			Name string `json:"name"`
		} `json:"servers"`
	}
	if err := jsonv2.Unmarshal([]byte(d.expect(0, d.guard(nil, "status", "--json")).stdout), &report); err != nil {
		t.Fatal(err)
	}
	apps := map[string]string{}
	for _, s := range report.Servers {
		apps[s.Name] = s.App
	}
	if len(apps) != 5 || apps["tickets"] != "claude-code" || apps["files"] != "claude-desktop" || apps["notes"] != "cursor" {
		t.Error(apps)
	}

	d.expect(0, d.guard(nil, "on"), "Nothing to do")
	d.expect(0, d.guard(nil, "off", "--all"), "tickets is no longer", "files is no longer", "notes is no longer")
	for i, file := range files {
		if now := d.read(file); now != before[i] {
			t.Errorf("%s is not as before:\n%s", file, now)
		}
	}
}

func TestSameListNote(t *testing.T) {
	d := newDesk(t)
	d.put(d.list("tickets"), ".cursor", "mcp.json")
	d.expect(0, d.guard([]string{"y", "tickets"}, "on", "--app", "claude-code"))
	d.offer(tool("search", "Find ticket"), tool("close", "Close a ticket"))
	if got := d.expect(4, d.guard([]string{"y"}, "on", "--app", "cursor")); strings.Contains(got.stdout, "Same list") {
		t.Errorf("one word differs: %s", got.stdout)
	}
	d.offer(tool("search", "Find tickets"), tool("close", "Close a ticket"))
	d.expect(0, d.guard([]string{"y", "tickets"}, "on", "--app", "cursor"), `Same list as "tickets" in Claude Code, which you approved.`, "To use it, restart Cursor.")

	// The same tools from another command, or with a variable that can change
	// what runs, are not the same server.
	d.put(d.read(d.tools), "tools2")
	for name, entry := range map[string]string{
		"other":    strings.Replace(d.entry(), "tools\"", "tools2\"", 1),
		"variable": strings.Replace(d.entry(), `{"args"`, `{"env":{"A":"b"},"args"`, 1),
	} {
		file := d.put(`{"mcpServers": {"`+name+`": `+entry+`}}`, "other.json")
		if got := d.expect(4, d.guard([]string{"y", ""}, "on", "--config", file), "first review, 2 tools"); strings.Contains(got.stdout, "Same list") {
			t.Errorf("%s: %s", name, got.stdout)
		}
	}

	// The name alone is not enough now.
	got := d.expect(2, d.guard(nil, "off", "tickets"), "2 servers are named tickets; use one of these instead: tickets-", " (Claude Code, all your projects), tickets-", " (Cursor, ")
	if got.stdout != "" {
		t.Error(got.stdout)
	}
	d.expect(0, d.guard(nil, "off", "tickets", "--app", "cursor"), "tickets is no longer protected")
	d.expect(0, d.guard(nil, "status", "--app", "claude-code"), "protected         tickets")
	if got := d.expect(0, d.guard(nil, "status", "--app", "cursor"), "not protected     tickets"); strings.Contains(got.stdout, "Claude Code\n") {
		t.Error(got.stdout)
	}
}

func TestAppOption(t *testing.T) {
	d := newDesk(t)
	for _, command := range []string{"on", "status"} {
		d.expect(2, d.guard(nil, command, "--app", "vim"), "--app must be claude-code, claude-desktop or cursor")
		d.expect(2, d.guard(nil, command, "--app", "cursor", "--config", d.settings), "cannot be used together")
		d.expect(0, d.guard(nil, command, "--app", "cursor"), "No settings of Cursor on this computer. MCPstet looked for:\n", filepath.Join(d.home, ".cursor", "mcp.json"))
	}
	d.expect(0, d.guard(nil, "status"), "Claude Desktop\n  not found\nCursor\n  not found\n")
	d.expect(2, d.guard(nil, "review", "--app", "cursor"))
}

func TestNoAppAtAll(t *testing.T) {
	d := newDesk(t)
	if err := os.Remove(d.settings); err != nil {
		t.Fatal(err)
	}
	for _, command := range []string{"on", "status"} {
		d.expect(0, d.guard(nil, command), "No settings of Claude Code, Claude Desktop or Cursor on this computer. MCPstet looked for:\n", d.settings, "claude_desktop_config.json")
	}
	d.expect(0, d.guard(nil, "status", "--json"), `"servers": []`)
	d.write(filepath.Join(d.project, ".mcp.json"), d.list("team"))
	d.expect(0, d.guard(nil, "on"), "Nothing to do", "Claude Code, team: Claude Code has not been started on this computer")
}

// One file that is damaged or a link does not stop the others.
func TestGuardGoesOnAfterAProblem(t *testing.T) {
	d := newDesk(t)
	desktop := d.desktop("{")
	d.expect(3, d.guard([]string{"y", "tickets"}, "on"), "mcpstet: Claude Desktop: "+desktop+" is not valid JSON", "tickets is protected")
	d.expect(3, d.guard(nil, "status"), "Claude Desktop\n  cannot be read\n", "protected         tickets")
	d.expect(0, d.guard(nil, "status", "--app", "claude-code"))
	d.expect(3, d.guard(nil, "off", "--all"), "tickets is no longer protected")
	if d.read(desktop) != "{" {
		t.Error("the damaged file changed")
	}

	d.desktop(d.list("files"))
	real := desktop + ".real"
	if err := os.Rename(desktop, real); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, desktop); err != nil {
		t.Skip("cannot make links here:", err)
	}
	got := d.expect(3, d.guard([]string{"y", "tickets"}, "on"), "is a link", "found 1 local server", "tickets is protected")
	if strings.Contains(got.stdout, "Starting files") {
		t.Error(got.stdout)
	}
}

func TestReviewNamesTheApp(t *testing.T) {
	for app, want := range map[string]string{
		"claude-desktop": "Approved. Quit Claude Desktop completely and open it again to use it.\n",
		"cursor":         "Approved. Restart Cursor to use it.\n",
		"other":          "Approved. Restart the program that uses tickets.\n",
	} {
		t.Run(app, func(t *testing.T) {
			d := newDesk(t)
			args := []string{"on", "--app", app}
			var file string
			switch app {
			case "claude-desktop":
				file = d.desktop(d.list("tickets"))
			case "cursor":
				file = d.put(d.list("tickets"), ".cursor", "mcp.json")
			default:
				file = d.put(d.list("tickets"), "other.json")
				args = []string{"on", "--config", file}
			}
			d.write(d.settings, "{}")
			d.expect(0, d.guard([]string{"y", "tickets"}, args...))
			d.settings = file
			d.offer(tool("search", "Find tickets and people"), tool("close", "Close a ticket"))
			d.expect(0, d.connect("tickets", listing))
			d.expect(0, d.guard([]string{"tickets"}, "review"), want)

			// The app writes its own copy of the settings again.
			d.write(file, d.list("tickets"))
			d.expect(0, d.guard(nil, append([]string{"status"}, args[1:]...)...), "not protected     tickets")
			d.expect(0, d.guard([]string{"y", "", "tickets"}, args...), "tickets: 2 the same\n", "[1] how it starts", "Not opened yet: 1 of 1")
		})
	}
}

func TestSharedCursorServer(t *testing.T) {
	d := newDesk(t)
	d.write(d.settings, "{}")
	file := d.put(d.list("team"), "project", ".cursor", "mcp.json")
	d.expect(0, d.guard(nil, "on"), "Nothing to do", "Cursor, team: it is in the project's shared .cursor/mcp.json; to protect it, move it to ~/.cursor/mcp.json, or run mcpstet guard on --config .cursor/mcp.json if only you use this file")
	d.expect(0, d.guard(nil, "status"), "Cursor\n  not protected     team")
	d.expect(2, d.guard(nil, "on", "team"), "shared .cursor/mcp.json")
	before := d.read(file)
	d.expect(0, d.guard([]string{"y", "team"}, "on", "--config", ".cursor/mcp.json"), "team is protected", "restart Cursor")
	d.expect(0, d.guard(nil, "status"), "  protected         team")
	d.expect(0, d.guard(nil, "off", "team"), "no longer protected")
	if now := d.read(file); now != before {
		t.Error(now)
	}
}

func TestEnvFile(t *testing.T) {
	d := newDesk(t)
	d.write(d.settings, "{}")
	d.put(strings.Replace(d.list("tickets"), `{"args"`, `{"envFile":"${workspaceFolder}/.env","args"`, 1), ".cursor", "mcp.json")
	d.put("SECRET=very secret", "project", ".env")
	if err := os.Mkdir(filepath.Join(d.project, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	got := d.expect(0, d.guard([]string{"y", "tickets"}, "on"), "This server also loads ${workspaceFolder}/.env, which MCPstet did not read.")
	if strings.Contains(got.stdout, "very secret") {
		t.Error(got.stdout)
	}
}

func TestMissingCursorVariable(t *testing.T) {
	d := newDesk(t)
	os.Unsetenv("MCPSTET_NONE")
	d.put(strings.Replace(d.list("bad"), `"fake-server"`, `"fake-server","${env:MCPSTET_NONE}"`, 1), ".cursor", "mcp.json")
	d.expect(3, d.guard([]string{"y", "tickets"}, "on"), "tickets is protected", "bad: its settings use ${env:MCPSTET_NONE}, which is not set here")
}
