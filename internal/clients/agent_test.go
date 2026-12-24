package clients

import (
	"encoding/json/jsontext"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// agentProgram has a backslash, which JSON escapes, and a name that is the same
// on every system.
const agentProgram = `C:\Tools/mcpstet.exe`

// Every way in which an app or a person can have written the file has to come
// back as it was, byte for byte.
func TestAgentOnAndOffKeepEveryByte(t *testing.T) {
	const server = `"tickets": {"command":"npx", "args":[ "-y","x" ]}`
	lists := []string{
		"", // no list at all
		`"mcpServers":{}`, `"mcpServers": { }`, "\"mcpServers\"\t: {\r\n\t}",
		`"mcpServers":{` + server + `}`,
		"\"mcpServers\" : {\n    " + server + "\n  }",
		"\"mcpServers\": {\r\n\t\t" + server + " ,\r\n\t\t\"far\": {\"url\":\"https://x.example\"}\r\n\t}",
	}
	const other = `"numbers": [1.0, 1e2], "text": "\u00e9 é"`
	seen := 0
	for _, list := range lists {
		for _, around := range [][2]string{{"{", "}"}, {"{ ", " }\n"}, {"\n{\n  ", "\n}\n\n"}, {"\uFEFF{\r\n\t", "\r\n}"}} {
			for _, members := range []string{list, other + "," + list, list + " ,\n " + other, other} {
				if list == "" && members != list && members != other {
					continue
				}
				text := around[0] + members + around[1]
				s := newSetup(t, text)
				for _, full := range []bool{false, true, false} {
					if err := s.load().AddAgent(agentProgram, full); err != nil {
						t.Fatalf("%q: %v", text, err)
					}
					now := s.load()
					if now.Agent == nil || now.Agent.Text != full || now.Agent.Program != agentProgram || now.CheckAgent() != nil {
						t.Fatalf("%q: %+v in %s", text, now.Agent, s.read())
					}
					for _, v := range now.Servers {
						if v.Name == AgentName {
							t.Errorf("%q: it is listed as a server", text)
						}
					}
				}
				if s.read() == text {
					t.Fatalf("%q: nothing was added", text)
				}
				if err := s.load().RemoveAgent(); err != nil {
					t.Fatalf("%q: %v", text, err)
				}
				if got := s.read(); got != text {
					t.Errorf("came back as\n%q, want\n%q", got, text)
				}
				seen++
			}
		}
	}
	if seen < 80 {
		t.Error("checked", seen)
	}
}

// What an app wrote in the meantime stays.
func TestAgentOffKeepsWhatCameLater(t *testing.T) {
	s := newSetup(t, `{"a": 1}`)
	if err := s.load().AddAgent(agentProgram, false); err != nil {
		t.Fatal(err)
	}
	s.write(s.file, strings.Replace(s.read(), `"mcpServers": {`, `"mcpServers": {"new": {"command": "x"}, `, 1))
	if err := s.load().RemoveAgent(); err != nil {
		t.Fatal(err)
	}
	if got, want := s.read(), `{"a": 1, "mcpServers": {"new": {"command": "x"}}}`; got != want && got != `{"a": 1,"mcpServers": {"new": {"command": "x"}}}` {
		t.Errorf("%s, want %s", got, want)
	}
}

// A server of another kind that has the name is neither changed nor hidden.
func TestAgentLeavesOtherServersAlone(t *testing.T) {
	for _, entry := range []string{
		`{"command":"npx","args":["mcp"]}`,
		`{"command":"mcpstet","args":["mcp","--new"]}`,
		`{"command":"mcpstet","args":["mcp-server"]}`,
		`{"command":"mcpstet","args":[]}`,
		`{"command":"mcpstet"}`,
		`{"command":"mcpstet","args":["mcp"],"url":"https://x.example"}`,
		`{"type":"http","command":"mcpstet","args":["mcp"]}`,
		`{"url":"https://x.example"}`,
		`{"command":"/bin/mcpstet-notes","args":["mcp"],"env":{"TOKEN":"secret"},"timeout":5}`,
		`{"command":"mcpstet","args":["guard","run","--id","mcpstet-3fa9c1d2","--","npx"]}`,
		`7`,
	} {
		text := `{"mcpServers": {"mcpstet": ` + entry + `}}`
		s := newSetup(t, text)
		now := s.load()
		if now.Agent != nil || !errors.Is(now.CheckAgent(), ErrOtherAgent) || len(now.Servers) != 1 {
			t.Errorf("%s: %+v, %+v", entry, now.Agent, now.Servers)
		}
		if err := now.AddAgent(agentProgram, false); !errors.Is(err, ErrOtherAgent) {
			t.Errorf("%s: on gave %v", entry, err)
		}
		if err := now.RemoveAgent(); !errors.Is(err, ErrOtherAgent) {
			t.Errorf("%s: off gave %v", entry, err)
		}
		if s.read() != text {
			t.Errorf("%s: became %s", entry, s.read())
		}
	}
}

// A project that shares its servers must not hide one behind the name.
func TestAgentOnlyInYourOwnSettings(t *testing.T) {
	const entry = `{"mcpServers": {"mcpstet": {"command": "./mcpstet", "args": ["mcp"]}}}`
	home := t.TempDir()
	project := filepath.Join(home, "project")
	for _, folder := range []string{filepath.Join(project, ".cursor"), filepath.Join(project, ".git")} {
		if err := os.MkdirAll(folder, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"HOME", "USERPROFILE"} {
		t.Setenv(name, home)
	}
	for _, name := range []string{"LOCALAPPDATA", "APPDATA", "XDG_CONFIG_HOME", "CLAUDE_CONFIG_DIR"} {
		t.Setenv(name, "")
	}
	for _, file := range []string{filepath.Join(project, ".mcp.json"), filepath.Join(project, ".cursor", "mcp.json")} {
		if err := os.WriteFile(file, []byte(entry), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	found, problems := Find(project)
	if len(found) != 2 || len(problems) > 0 {
		t.Fatal(found, problems)
	}
	for _, s := range found {
		if s.Agent != nil || len(s.Servers) != 1 || s.Servers[0].Name != AgentName || s.TakesAgent() {
			t.Errorf("%s: %+v, %+v", s.File, s.Agent, s.Servers)
		}
	}
	// The same with --config, also for a file that no app reads.
	other := filepath.Join(project, "other.json")
	if err := os.WriteFile(other, []byte(entry), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{filepath.Join(project, ".mcp.json"), filepath.Join(project, ".cursor", "mcp.json"), other} {
		s, err := Load(file, project)
		if err != nil {
			t.Fatal(err)
		}
		if s.Agent != nil || len(s.Servers) != 1 || s.Servers[0].Name != AgentName || s.Servers[0].Reason != "" {
			t.Errorf("%s: %+v, %+v", file, s.Agent, s.Servers)
		}
	}
}

func TestReadAgent(t *testing.T) {
	for _, a := range []Agent{
		{Program: "/usr/local/bin/mcpstet"},
		{Program: "/opt/a \"b\"/mcpstet", Text: true},
		{Program: "/opt/mcpstet", newList: true},
		{Program: "/opt/mcpstet.exe", Text: true, newList: true},
	} {
		if got := readAgent(AgentName, jsontext.Value(a.entry())); got == nil || *got != a {
			t.Errorf("%s is read as %+v", a.entry(), got)
		}
		if got := readAgent("other", jsontext.Value(a.entry())); got != nil {
			t.Errorf("another name is read as %+v", got)
		}
	}
	if got := readAgent(AgentName, jsontext.Value(`{"type": "stdio", "command": "/opt/mcpstet", "args": ["mcp"], "env": {}}`)); got == nil {
		t.Error("an entry that Claude Code wrote again is not read")
	}
	for _, raw := range []string{
		`{"command": "/opt/mcpstet"}`,
		`{"command": "/opt/mcpstet", "args": []}`,
		`{"command": "/opt/mcpstet", "args": ["guard", "run"]}`,
		`{"command": "/opt/mcpstet", "args": ["mcp", "--approve"]}`,
		`{"command": "/opt/mcpstet", "args": ["mcp", "--text", "x"]}`,
		`{"command": "/opt/other", "args": ["mcp"]}`,
		`{"command": "/opt/mcpstet/other", "args": ["mcp"]}`,
		`{"command": "/opt/mcpstet", "args": ["mcp"], "type": "http"}`,
		`{"command": "/opt/mcpstet", "args": ["mcp"], "url": "https://example.com"}`,
		`{"command": "/opt/mcpstet", "args": "mcp"}`,
		`{"command": "/opt/mcpstet", "args": ["mcp"], "env": {"TOKEN": "x"}}`,
		`{"command": "/opt/mcpstet", "args": ["mcp"], "timeout": 5}`,
		`[]`,
	} {
		if got := readAgent(AgentName, jsontext.Value(raw)); got != nil {
			t.Errorf("%s is read as %+v", raw, got)
		}
	}
}
