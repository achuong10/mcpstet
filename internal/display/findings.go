package display

import (
	"encoding/json/jsontext"

	"github.com/achuong10/mcpstet/internal/risk"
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
