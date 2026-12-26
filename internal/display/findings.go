package display

import (
	"encoding/json/jsontext"

	"github.com/alx-chuong/mcpstet/internal/ability"
	"github.com/alx-chuong/mcpstet/internal/catalog"
	"github.com/alx-chuong/mcpstet/internal/risk"
)

// Finding is something a risk rule matched.
type Finding struct {
	// Rule is the name of the rule, or "" if it does not matter.
	Rule string
	High bool
	Path jsontext.Pointer
	// What is MCPstet's own text. Match is untrusted.
	What  string
	Match string
}

// FromRisk describes what the risk rules found.
func FromRisk(found []risk.Finding) []Finding {
	out := make([]Finding, len(found))
	for i, f := range found {
		out[i] = Finding{Rule: f.Rule, High: f.High, Path: f.Path, What: risk.Meaning(f.Rule), Match: f.Match}
		if f.Rule == ruleLoadsTools {
			// The match is the name, which is there already.
			out[i].Match = ""
		}
	}
	return out
}

// Rules that the overview treats in their own way.
const (
	ruleLoadsTools     = "loads-tools"
	rulePermissionHint = "permission-hint"
	ruleHiddenText     = "hidden-text"
)

// Notices that come from a name or from the language of a text, and not from a
// pattern. They are never high, so they freeze nothing.
const (
	ruleNotEnglish = "not-english"
	ruleReadsName  = "reads-named-deleting"
	ruleAddsName   = "adds-named-deleting"
)

// notEnglish reports whether the new words that the lines stand for are in a
// language that the rules do not know.
func notEnglish(lines []ability.Line) bool {
	for _, l := range lines {
		if l.NotEnglish || notEnglish(l.Others) {
			return true
		}
	}
	return false
}

// nameRule returns the notice for a tool that is named for deleting and newly
// says that it does not delete, or "". approved is nil for a new tool.
func nameRule(t catalog.Tool, approved *catalog.Tool) string {
	if !ability.NamedForDeleting(t.Name) {
		return ""
	}
	says, _ := ability.Says(t.Definition)
	if approved != nil {
		if before, _ := ability.Says(approved.Definition); before == says {
			return ""
		}
	}
	switch says {
	case ability.OnlyReads:
		return ruleReadsName
	case ability.OnlyAdds:
		return ruleAddsName
	}
	return ""
}
