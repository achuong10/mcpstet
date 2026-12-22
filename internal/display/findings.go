package display

import (
	"bytes"
	"encoding/json/jsontext"
	"fmt"

	"github.com/achuong10/mcpstet/internal/risk"
)

// Finding is something a risk rule matched.
type Finding struct {
	// Rule is the name of the rule, or "" if it does not matter.
	Rule string
	High bool
	// Where is MCPstet's own name for the place, or "" if it is in Tool.
	Where string
	Tool  string
	Path  jsontext.Pointer
	// What is MCPstet's own text. Match is untrusted.
	What  string
	Match string
}

// FromRisk describes what the risk rules found.
func FromRisk(found []risk.Finding) []Finding {
	out := make([]Finding, len(found))
	for i, f := range found {
		out[i] = Finding{Rule: f.Rule, High: f.High, Tool: f.Tool, Path: f.Path, What: risk.Meaning(f.Rule), Match: f.Match}
		if f.Tool == "" {
			out[i].Where = "the instructions"
		}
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
)

// danger marks a high finding.
const danger = ": DANGER: "

// maxFindings is how many findings a summary lists. High ones come first.
const maxFindings = 12

// Findings prints findings as part of a summary, high ones first. They must
// come sorted. No findings does not mean that a list is safe.
func Findings(found []Finding) []byte {
	var out bytes.Buffer
	high := 0
	for _, f := range found {
		if f.High {
			high++
		}
	}
	switch {
	case len(found) == 0:
		row(&out, labelFindings, noFindings)
		return out.Bytes()
	case high > 0:
		row(&out, labelFindings, fmt.Sprintf("%d, %d of them dangerous", len(found), high))
	default:
		row(&out, labelFindings, fmt.Sprint(len(found)))
	}
	for i, f := range found {
		if i == maxFindings {
			fmt.Fprintf(&out, "    and in %s\n", plural(len(found)-i, "more place"))
			break
		}
		where := f.Where
		if where == "" {
			where = clip(Quote(f.Tool))
			if f.Path != "" {
				where += " at " + clip(pathText(f.Path))
			}
		}
		level := ": "
		if f.High {
			level = danger
		}
		fmt.Fprintf(&out, "    in %s%s%s", where, level, f.What)
		if f.Match != "" {
			fmt.Fprintf(&out, ": %s", clip(Quote(f.Match)))
		}
		out.WriteByte('\n')
	}
	return out.Bytes()
}
