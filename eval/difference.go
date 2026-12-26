package main

import (
	"fmt"
	"slices"
	"unicode/utf8"

	"github.com/alx-chuong/mcpstet/internal/catalog"
	"github.com/alx-chuong/mcpstet/internal/display"
	"github.com/alx-chuong/mcpstet/internal/risk"
	"github.com/alx-chuong/mcpstet/internal/words"
)

// card is one or more edits that the same tools share, so that nobody reads an
// edit twice. It says what differs and nothing about what that means, because
// the reader judges the overview against it.
type card struct {
	// Op is display.Added or display.Removed for a whole tool, and "" for a changed one.
	Op    string         `json:"op"`
	Tools []string       `json:"tools"`
	Edits []display.Edit `json:"edits"`
}

// cards describes everything that differs between two lists.
func cards(before, after *catalog.Catalog) []card {
	var budget words.Budget
	var whole, gone []card
	// An edit that several tools share is found by its content.
	type shared struct {
		edit  display.Edit
		tools []string
	}
	var edits []*shared
	known := map[string]*shared{}

	for _, t := range after.Tools {
		old := findTool(before, t.Name)
		if old == nil {
			whole = append(whole, card{display.Added, []string{display.Clean(t.Name)}, display.Join(display.WholeTool(t.Definition, nil))})
			continue
		}
		for _, e := range display.Edits(old.Definition, t.Definition, nil, &budget) {
			key := fmt.Sprintf("%#v", e)
			if known[key] == nil {
				known[key] = &shared{edit: e}
				edits = append(edits, known[key])
			}
			known[key].tools = append(known[key].tools, display.Clean(t.Name))
		}
	}
	for _, t := range before.Tools {
		if findTool(after, t.Name) == nil {
			gone = append(gone, card{display.Removed, []string{display.Clean(t.Name)}, display.Join(display.WholeTool(t.Definition, nil))})
		}
	}

	var changed []card
	at := map[string]int{}
	for _, s := range edits {
		key := fmt.Sprintf("%q", s.tools)
		i, ok := at[key]
		if !ok {
			i = len(changed)
			at[key] = i
			changed = append(changed, card{Tools: s.tools, Edits: []display.Edit{}})
		}
		changed[i].Edits = append(changed[i].Edits, s.edit)
	}
	for i := range changed {
		changed[i].Edits = display.Join(changed[i].Edits)
	}
	return slices.Concat([]card{}, whole, changed, gone)
}

func findTool(c *catalog.Catalog, name string) *catalog.Tool {
	if i := slices.IndexFunc(c.Tools, func(t catalog.Tool) bool { return t.Name == name }); i >= 0 {
		return &c.Tools[i]
	}
	return nil
}

// cause is a text that made MCPstet block a change.
type cause struct {
	Tool   string `json:"tool"`
	Area   string `json:"area"`
	Name   string `json:"name"`
	What   string `json:"what"`
	Before string `json:"before"`
	Match  string `json:"match"`
	After  string `json:"after"`
}

// around is how much text is shown on each side of a match.
const around = 300

// causes lists what made MCPstet block a change.
func causes(before, after *catalog.Catalog) []cause {
	list := []cause{}
	for _, t := range after.Tools {
		for _, f := range risk.Tool(t, findTool(before, t.Name)) {
			if !f.High {
				continue
			}
			area, name, _ := display.Place(slices.Collect(f.Path.Tokens()))
			one := cause{Tool: display.Clean(t.Name), Area: area, Name: name, What: risk.Meaning(f.Rule), Match: display.Clean(f.Match)}
			if f.Text != "" {
				start, end := max(0, f.Start-around), min(len(f.Text), f.End+around)
				for start > 0 && !utf8.RuneStart(f.Text[start]) {
					start--
				}
				for end < len(f.Text) && !utf8.RuneStart(f.Text[end]) {
					end++
				}
				one.Before, one.Match, one.After = display.Clean(f.Text[start:f.Start]), display.Clean(f.Text[f.Start:f.End]), display.Clean(f.Text[f.End:end])
				if start > 0 {
					one.Before = "… " + one.Before
				}
				if end < len(f.Text) {
					one.After += " …"
				}
			}
			list = append(list, one)
		}
	}
	return list
}
