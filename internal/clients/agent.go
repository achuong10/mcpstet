package clients

import (
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/alx-chuong/mcpstet/internal/jsonedit"
)

// Agent is MCPstet's own server in the settings of an app. The app's AI agent
// asks it what waits.
type Agent struct {
	// Program is the mcpstet file that the entry starts.
	Program string
	// Text means that the agent can also read texts that nobody approved.
	Text bool

	// newList means that AddAgent also added the list of servers, so that
	// RemoveAgent takes it away again.
	newList bool
}

// AgentName is the name of the entry.
const AgentName = "mcpstet"

const (
	agentCommand = "mcp"
	agentText    = "--text"
	agentNewList = "--new-list"
)

// ErrOtherAgent means that a server of another kind has the name.
var ErrOtherAgent = errors.New("it already has another server called " + AgentName + "; nothing was written")

// ParseAgent reads the arguments after mcp.
func ParseAgent(args []string) (a Agent, ok bool) {
	for _, arg := range args {
		switch arg {
		case agentText:
			a.Text = true
		case agentNewList:
			a.newList = true
		default:
			return a, false
		}
	}
	return a, true
}

// readAgent returns what an entry says if it is one that AddAgent wrote, and
// else nil. One with anything more in it is not, so nothing of it gets lost.
func readAgent(name string, raw jsontext.Value) *Agent {
	var e entry
	if name != AgentName || jsonv2.Unmarshal(raw, &e) != nil || e.URL != nil || e.Type != "" && e.Type != "stdio" || len(e.Args) == 0 || e.Args[0] != agentCommand {
		return nil
	}
	var members map[string]jsontext.Value
	if jsonv2.Unmarshal(raw, &members) != nil || len(e.Env) > 0 {
		return nil
	}
	for member := range members {
		// Apps write an empty env and the type.
		if !slices.Contains([]string{"command", "args", "type", "env"}, member) {
			return nil
		}
	}
	a, ok := ParseAgent(e.Args[1:])
	if !ok || !strings.HasPrefix(strings.ToLower(filepath.Base(e.Command)), AgentName) {
		return nil
	}
	a.Program = e.Command
	return &a
}

func (a Agent) entry() []byte {
	args := []string{agentCommand}
	if a.Text {
		args = append(args, agentText)
	}
	if a.newList {
		args = append(args, agentNewList)
	}
	raw := append(quoted([]byte(`{"command": `), a.Program), `, "args": [`...)
	for i, arg := range args {
		if i > 0 {
			raw = append(raw, ", "...)
		}
		raw = quoted(raw, arg)
	}
	return append(raw, "]}"...)
}

// agentServer stands for the entry where a server is asked for.
var agentServer = Server{Name: AgentName, Scope: User}

// AddAgent adds MCPstet's own server, or changes the one that is there.
func (s *Settings) AddAgent(program string, text bool) error {
	return s.edit(agentServer, func(data []byte, path []string) ([]byte, error) {
		a := Agent{Program: program, Text: text}
		at, exists, err := jsonedit.Find(data, path...)
		if err != nil {
			return nil, err
		}
		if exists {
			old := readAgent(AgentName, at.Of(data))
			if old == nil {
				return nil, ErrOtherAgent
			}
			a.newList = old.newList
		} else if _, list, err := jsonedit.Find(data, path[0]); err != nil {
			return nil, err
		} else {
			a.newList = !list
		}
		return put(data, a.entry(), path...)
	})
}

// RemoveAgent takes MCPstet's own server away again. Nothing else changes, so
// the settings are as they were before AddAgent.
func (s *Settings) RemoveAgent() error {
	return s.edit(agentServer, func(data []byte, path []string) ([]byte, error) {
		at, exists, err := jsonedit.Find(data, path...)
		if err != nil || !exists {
			return data, err
		}
		a := readAgent(AgentName, at.Of(data))
		if a == nil {
			return nil, ErrOtherAgent
		}
		list, _, err := jsonedit.Find(data, path[0])
		if err != nil {
			return nil, err
		}
		if data, err = jsonedit.Remove(data, list, AgentName); err != nil || !a.newList {
			return data, err
		}
		if list, _, err = jsonedit.Find(data, path[0]); err != nil {
			return nil, err
		}
		whole, _, err := object(data)
		if err != nil {
			return nil, err
		}
		if _, left, err := object(list.Of(data)); err != nil || len(left) > 0 {
			// Another server is in it now.
			return data, err
		}
		return jsonedit.Remove(data, whole, path[0])
	})
}

// TakesAgent reports whether guard agent on adds its entry here: not to a list
// that a project shares, and not to a file that does not exist.
func (s *Settings) TakesAgent() bool {
	_, err := os.Lstat(s.File)
	return !s.ofProject && err == nil
}

// CheckAgent returns why AddAgent cannot work here, so that nobody is asked
// about it.
func (s *Settings) CheckAgent() error {
	if err := s.Writable(); err != nil {
		return err
	}
	if slices.ContainsFunc(s.Servers, func(v Server) bool { return v.Name == AgentName && (v.Scope == User || v.Scope == File) }) {
		return ErrOtherAgent
	}
	_, data, err := readSettings(s.File)
	if err != nil {
		return err
	}
	if list, ok, err := jsonedit.Find(data, "mcpServers"); err != nil {
		return err
	} else if ok && data[list.Start] != '{' {
		return errors.New("its mcpServers is null, and MCPstet does not change that; nothing was written")
	}
	return nil
}
