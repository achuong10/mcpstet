package main

import (
	"errors"
	"slices"

	"github.com/achuong10/mcpstet/internal/clients"
	"github.com/achuong10/mcpstet/internal/display"
)

// The two commands for the tools of the user's AI agent.
const (
	agentCommand = "agent "
	agentOn      = agentCommand + "on"
	agentOff     = agentCommand + "off"
)

// agentOn adds MCPstet's own server to the settings of the apps, after asking.
func (a app) agentOn(c computer, in guardInput) (int, error) {
	program, err := a.lasting()
	if err != nil {
		return 0, failed(err)
	}
	if err := a.confirm.ready(); err != nil {
		return 0, failed(err)
	}
	code := a.unreadable(c.problems)
	if a.noneFound(c) {
		return code, nil
	}
	var chosen []*clients.Settings
	on := false
	for _, s := range c.settings {
		if !s.TakesAgent() {
			continue
		}
		err := s.Writable()
		if err == nil && s.OtherAgent() {
			err = clients.ErrOtherAgent
		}
		switch {
		case err != nil:
			code = a.unreadable([]clients.Problem{{App: s.App, File: s.File, Err: err}})
		case s.Agent != nil && s.Agent.Program == program && s.Agent.Text == in.text:
			on = true
		default:
			chosen = append(chosen, s)
		}
	}
	if len(chosen) == 0 {
		if on {
			a.say("Nothing to do: the tools for your AI are on already.\n")
		} else {
			a.say("Nothing to do: there are no settings that MCPstet can change.\n")
		}
		return code, nil
	}
	a.say("MCPstet adds a small server called mcpstet to these settings:\n\n")
	for _, s := range chosen {
		a.say("  %-16s %s\n", display.Line(s.Title), display.Line(s.File))
	}
	a.say("\nYour AI can then ask what is waiting or frozen and why, and tell you how to\nreview it. It cannot approve anything.\n")
	if in.text {
		a.say("\nWith --text it can also read new texts in full before you have approved them.\nThis is a risk: such a text can hold orders to your AI, and keeping those away\nfrom it is what the guard is for. MCPstet marks the texts as untrusted, but that\ndoes not stop an attack that is made for it.\n")
	} else {
		a.say("It gets names and fixed words, and no new text of a server.\n")
	}
	a.say("\n")
	if err := a.goOn("stopped; nothing was written"); err != nil {
		return 0, err
	}
	var changed []clients.App
	for _, s := range chosen {
		if err := s.AddAgent(program, in.text); err != nil {
			code = a.oneFailed(s.Title, failed(err), code)
			continue
		}
		if !slices.Contains(changed, s.App) {
			changed = append(changed, s.App)
		}
	}
	for _, app := range changed {
		if app == clients.ClaudeCode {
			a.say("To use it, start Claude Code again.\n")
			continue
		}
		a.say("To use it, %s\n", restart(app))
	}
	return code, nil
}

// agentOff takes MCPstet's own server away again.
func (a app) agentOff(c computer) (int, error) {
	code := a.unreadable(c.problems)
	found, done := false, false
	for _, s := range c.settings {
		if s.Agent == nil {
			continue
		}
		found = true
		if err := s.RemoveAgent(); err != nil {
			code = a.oneFailed(s.Title, failed(err), code)
			continue
		}
		done = true
		a.say("%s no longer has the tools for your AI.\n", display.Line(s.Title))
	}
	if !found {
		a.say("Nothing to do: the tools for your AI are not on.\n")
	}
	if done {
		a.say("The change takes effect when you start the app again.\n")
	}
	return code, nil
}

// sayAgent is the line of guard status about MCPstet's own server.
func (a app) sayAgent(agent clients.Agent) {
	state, more := "on", ""
	switch {
	case !exists(agent.Program):
		state, more = "cannot start", "because "+agent.Program+" is gone; run mcpstet guard agent on"
	case agent.Text:
		more = "it can read new texts before you have approved them"
	}
	a.say("  %-16s  tools for your AI\n", state)
	if more != "" {
		a.say("%20s%s\n", "", display.Line(more))
	}
}

// mcpInput reads the arguments that guard agent on wrote.
func mcpInput(args []string) (clients.Agent, error) {
	own, ok := clients.ParseAgent(args)
	if !ok {
		return own, errors.New("mcp is started by your app; run mcpstet guard agent on to set it up")
	}
	return own, nil
}
