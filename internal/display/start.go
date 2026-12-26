package display

import (
	"fmt"
	"slices"
	"strings"

	"github.com/alx-chuong/mcpstet/internal/ability"
	"github.com/alx-chuong/mcpstet/internal/risk"
)

// Start is how a server is started. All of it is untrusted.
type Start struct {
	// Command is the program and its arguments, as the settings have them.
	Command []string
	// Env has the names of the environment variables, in order. The values can
	// be secrets, so they are never shown.
	Env []string
	// Package is what the command downloads without an exact version, or "".
	Package string
	// Waits means that new releases of the package wait before they run, and
	// OwnLimit that they do so by a limit of the person's own.
	Waits, OwnLimit bool
	// Before is how it started when it was approved, or nil if its entry is the
	// same. NewValues are the variables in both with another value.
	Before    *Start
	NewValues []string
}

// start adds the item for how the server starts.
func (b *builder) start(s Start) {
	it := Item{Title: TitleStart, Names: s.Command, rank: rankStart, source: source{start: &s}}
	if s.Package != "" {
		rule := "unpinned-package"
		switch {
		case s.OwnLimit:
			rule = "limited-package"
		case s.Waits:
			rule = "waiting-package"
		}
		it.Findings = []Finding{{Rule: rule, What: risk.Meaning(rule), Match: s.Package}}
	}
	old := s
	if s.Before != nil {
		old = *s.Before
		it.State = "changed"
		it.Lines = s.changes(old)
	}
	b.finish(it, places{}, places{}, func(p printer) {
		show := func(sign, label, text string) { p.lines(sign, label, quoteLines(text, p.wrap)) }
		command := func(sign string, words []string) {
			label := "command"
			for _, word := range words {
				show(sign, label, word)
				label = "argument"
			}
		}
		if slices.Equal(old.Command, s.Command) {
			command(" ", s.Command)
		} else {
			command("-", old.Command)
			command("+", s.Command)
		}
		const variable = "environment variable"
		for _, name := range old.Env {
			if !slices.Contains(s.Env, name) {
				show("-", variable, name)
			}
		}
		for _, name := range s.Env {
			switch {
			case !slices.Contains(old.Env, name):
				show("+", variable, name)
			case slices.Contains(s.NewValues, name):
				show("+", variable+", now with another value", name)
			default:
				show(" ", variable, name)
			}
		}
		if len(s.Env)+len(old.Env) > 0 {
			fmt.Fprintln(p, "\n  The values of environment variables can be secrets, so they are not shown.")
		}
	})
}

// changes says in short what is different from old.
func (s Start) changes(old Start) []ability.Line {
	var out []ability.Line
	add := func(what string, names []string) {
		out = append(out, ability.Line{Kind: ability.Other, What: what + strings.Repeat(" %q", len(names)), Names: names})
	}
	if !slices.Equal(old.Command, s.Command) {
		add("before:", old.Command)
	}
	var names []string
	for _, name := range slices.Concat(s.Env, old.Env) {
		if !slices.Contains(s.Env, name) || !slices.Contains(old.Env, name) || slices.Contains(s.NewValues, name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	if names = slices.Compact(names); names != nil {
		add("added, changed or removed environment variables:", names)
	}
	if out == nil {
		add("the command is the same, but other settings in its entry differ", nil)
	}
	return out
}
