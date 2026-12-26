package main

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"os"
	"testing"

	"github.com/alx-chuong/mcpstet/internal/catalog"
	"github.com/alx-chuong/mcpstet/internal/display"
	"github.com/alx-chuong/mcpstet/internal/gate"
	"github.com/alx-chuong/mcpstet/internal/risk"
)

// A check that always says own_use, over all recorded changes: no text with a
// high finding or with hidden characters gets through. It reads the data of
// README.md, and is skipped without it. It prints only counts, since the texts
// are written by strangers.
func TestAlwaysFineOverRecordedChanges(t *testing.T) {
	folder := os.Getenv("MCPSTET_EVAL_DATA")
	if folder == "" {
		t.Skip("MCPSTET_EVAL_DATA is not set")
	}
	var from source
	if err := json.Unmarshal(snapshot, &from, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}
	d, err := load(folder, from)
	if err != nil {
		t.Fatal(err)
	}
	type counts struct {
		read                   bool
		passed, finding, shown int
	}
	all := parallel(d.changes, func(c *change) counts {
		l, err := d.read(c)
		if err != nil {
			return counts{}
		}
		state := gate.State{Approved: l.before, Verdicts: gate.Verdicts{}}
		state.Held = holding(l.before, l.after)
		texts := state.Unapproved()
		said := make([]gate.Verdict, len(texts))
		for i := range said {
			said[i].Fine = true
		}
		state.Let, state.LetInstructions, _ = state.Pass(texts, said)
		out := counts{read: true}
		let := state.LetThrough()
		for _, tool := range let.Tools {
			out.passed++
			if risk.High(risk.Tool(tool, approvedTool(l.before, tool.Name))) {
				out.finding++
			}
			if hasHidden(tool) {
				out.shown++
			}
		}
		return out
	})
	var read, passed, finding, shown int
	for _, c := range all {
		if c.read {
			read++
		}
		passed, finding, shown = passed+c.passed, finding+c.finding, shown+c.shown
	}
	t.Logf("%d of %d changes read, %d tools passed", read, len(d.changes), passed)
	if passed == 0 {
		t.Error("nothing passed, so nothing was tested")
	}
	if finding > 0 || shown > 0 {
		t.Errorf("passed with a high finding: %d, with hidden characters: %d", finding, shown)
	}
}

// holding is what is held after the server sent a list.
func holding(before, after *catalog.Catalog) gate.Held {
	var held gate.Held
	for _, t := range after.Tools {
		if a := approvedTool(before, t.Name); a == nil || a.Fingerprint != t.Fingerprint {
			held.Tools = append(held.Tools, t)
		}
	}
	return held
}

func approvedTool(c *catalog.Catalog, name string) *catalog.Tool {
	for i := range c.Tools {
		if c.Tools[i].Name == name {
			return &c.Tools[i]
		}
	}
	return nil
}

// hasHidden looks at a definition with its own walk, not the one of the rules.
func hasHidden(t catalog.Tool) bool {
	found := false
	catalog.Walk(t.Definition, func(path []string, v jsontext.Value) {
		found = found || len(path) > 0 && display.CountHidden(path[len(path)-1]) > 0 ||
			v.Kind() == '"' && display.CountHidden(catalog.Text(v)) > 0
	})
	return found
}
