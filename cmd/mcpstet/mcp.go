package main

import (
	"github.com/alx-chuong/mcpstet/internal/agent"
	"github.com/alx-chuong/mcpstet/internal/display"
)

// mcp is MCPstet's own MCP server, for the user's AI agent. It only reads, but
// for holding back what the AI check let through: TestAgentCannotWrite checks
// all that this file can reach.
func (a app) mcp(args []string) (int, error) {
	in, err := mcpInput(args)
	if err != nil {
		return 0, invalid(err)
	}
	s := agent.Service{Facts: facts{}, Version: version(), Text: in.Text, Hold: deciding()}
	if err := s.Serve(a.stdin, a.stdout); err != nil {
		return 0, failed(err)
	}
	return exitOK, nil
}

// facts reads what the agent asks for.
type facts struct{}

func (facts) Servers() ([]agent.Server, []string, error) {
	c, err := look(guardInput{})
	if err != nil {
		return nil, nil, err
	}
	var list []agent.Server
	for _, s := range c.servers() {
		status := statusOf(s)
		w, _ := newVersionsOf(s).tooYoung()
		list = append(list, agent.Server{
			ID: s.ID, App: s.from.App.String(), State: status.State,
			Protected:  status.State != stateOpen,
			Unreadable: status.State == stateFrozen && status.Held == 0,
			Waiting:    status.Held - status.Frozen, Frozen: status.Frozen,
			Seen: status.SeenNotReviewed, Since: status.since,
			Partly: status.Partly, Full: status.full, More: status.Reason != "",
			Version: w.Version, Until: w.Until,
		})
	}
	var unread []string
	for _, p := range c.problems {
		unread = append(unread, p.App.String())
	}
	return list, unread, nil
}

func (facts) Hold(id, tool string) (bool, error) { return holdBack(id, tool) }

func (facts) Changes(id string) (display.Review, error) {
	state, _, err := stateOf(id)
	if err != nil {
		return display.Review{}, err
	}
	candidate, err := state.Candidate()
	if err != nil {
		return display.Review{}, err
	}
	return display.Subject{
		Server: id, Approved: state.Approved, List: candidate,
		Results: definitions(state.Found, state.Held.Definitions), Held: true,
		Opinions: opinionsOf(id, state).Answers,
	}.Review()
}
