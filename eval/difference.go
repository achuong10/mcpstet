package main

import (
	"bytes"
	"cmp"
	"encoding/json/jsontext"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/achuong10/mcpstet/internal/catalog"
	"github.com/achuong10/mcpstet/internal/display"
	"github.com/achuong10/mcpstet/internal/risk"
	"github.com/achuong10/mcpstet/internal/words"
)

// How a tool, an input or a piece of text differs.
const (
	added   = "+"
	removed = "-"
)

// card is one or more edits that the same tools share, so that nobody reads an
// edit twice. It says what differs and nothing about what that means, because
// the reader judges the overview against it.
type card struct {
	// Op is added or removed for a whole tool, and "" for a changed one.
	Op    string   `json:"op"`
	Tools []string `json:"tools"`
	Edits []edit   `json:"edits"`
}

// edit is what differs in one place, such as an input.
type edit struct {
	Area string `json:"area"`
	// Name is the input or output, or "".
	Name string `json:"name"`
	// Op is added or removed if the whole input or output is.
	Op     string  `json:"op"`
	Fields []field `json:"fields"`
}

// field is one value. Its name is "" if the area says it all.
type field struct {
	Name string `json:"name"`
	// List is set if each piece is an item of a list.
	List   bool    `json:"list"`
	Pieces []piece `json:"pieces"`
	Note   string  `json:"note"`
}

type piece struct {
	Op   string `json:"op"`
	Text string `json:"text"`
}

// leaf is a value that is not the same on both sides. A side is nil if it does
// not exist. from is how much of the path both sides have.
type leaf struct {
	path          []string
	from          int
	before, after jsontext.Value
}

// leaves finds every value that differs. A list of plain values is one leaf.
func leaves(before, after jsontext.Value) []leaf {
	var found []leaf
	var walk func(path []string, from int, before, after jsontext.Value)
	walk = func(path []string, from int, before, after jsontext.Value) {
		if bytes.Equal(before, after) {
			return
		}
		if before != nil && after != nil {
			from = len(path)
		}
		old, isOld := children(before)
		new, isNew := children(after)
		if (isOld || before == nil) && (isNew || after == nil) && len(old)+len(new) > 0 && (before == nil || after == nil || before.Kind() == after.Kind()) {
			for _, m := range old {
				var other jsontext.Value
				if i := slices.IndexFunc(new, func(n catalog.Member) bool { return n.Key == m.Key }); i >= 0 {
					other = new[i].Value
					new = slices.Delete(new, i, i+1)
				}
				walk(append(slices.Clip(path), m.Key), from, m.Value, other)
			}
			for _, m := range new {
				walk(append(slices.Clip(path), m.Key), from, nil, m.Value)
			}
			return
		}
		found = append(found, leaf{path, from, before, after})
	}
	walk(nil, 0, before, after)
	return found
}

// children returns what is inside an object, or inside a list that does not
// only hold plain values.
func children(v jsontext.Value) ([]catalog.Member, bool) {
	switch v.Kind() {
	case '{':
		return catalog.Members(v), true
	case '[':
		if plainList(v) {
			return nil, false
		}
		var list []catalog.Member
		for i, item := range catalog.Items(v) {
			list = append(list, catalog.Member{Key: fmt.Sprint(i + 1), Value: item})
		}
		return list, true
	}
	return nil, false
}

func plainList(v jsontext.Value) bool {
	return v.Kind() == '[' && !slices.ContainsFunc(catalog.Items(v), func(item jsontext.Value) bool {
		return item.Kind() == '{' || item.Kind() == '['
	})
}

// place names where a path is: the area, the input or output, and the rest.
func place(path []string) (area, name string, rest []string) {
	if len(path) == 0 {
		return "Tool", "", nil
	}
	schema := map[string]string{"inputSchema": "Input", "outputSchema": "Output"}[path[0]]
	if schema == "" {
		return strings.ToUpper(path[0][:min(1, len(path[0]))]) + path[0][min(1, len(path[0])):], "", path[1:]
	}
	at := 1
	for at < len(path) {
		if path[at] == "properties" && at+1 < len(path) {
			name = strings.TrimPrefix(name+"."+path[at+1], ".")
			at += 2
		} else if path[at] == "items" {
			name += "[]"
			at++
		} else {
			break
		}
	}
	if name == "" {
		schema = map[string]string{"Input": "All inputs", "Output": "Whole output"}[schema]
	}
	return schema, clean(name), path[at:]
}

// cards describes everything that differs between two lists.
func cards(before, after *catalog.Catalog) []card {
	var budget words.Budget
	var whole, gone []card
	// An edit that several tools share is found by its content.
	type shared struct {
		edit  edit
		tools []string
	}
	var edits []*shared
	known := map[string]*shared{}

	for _, t := range after.Tools {
		old := findTool(before, t.Name)
		if old == nil {
			whole = append(whole, card{added, []string{clean(t.Name)}, joined(wholeTool(t))})
			continue
		}
		for _, l := range leaves(old.Definition, t.Definition) {
			e := l.edit(&budget)
			key := fmt.Sprintf("%q", []any{e, l.path})
			if known[key] == nil {
				known[key] = &shared{edit: e}
				edits = append(edits, known[key])
			}
			known[key].tools = append(known[key].tools, clean(t.Name))
		}
	}
	for _, t := range before.Tools {
		if findTool(after, t.Name) == nil {
			gone = append(gone, card{removed, []string{clean(t.Name)}, joined(wholeTool(t))})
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
			changed = append(changed, card{Tools: s.tools, Edits: []edit{}})
		}
		changed[i].Edits = append(changed[i].Edits, s.edit)
	}
	for i := range changed {
		changed[i].Edits = joined(changed[i].Edits)
	}
	return slices.Concat([]card{}, whole, changed, gone)
}

func findTool(c *catalog.Catalog, name string) *catalog.Tool {
	if i := slices.IndexFunc(c.Tools, func(t catalog.Tool) bool { return t.Name == name }); i >= 0 {
		return &c.Tools[i]
	}
	return nil
}

// wholeTool lists what is in a tool. The card says that all of it is new or
// gone, so the edits do not.
func wholeTool(t catalog.Tool) []edit {
	var list []edit
	for _, l := range leaves(nil, t.Definition) {
		if len(l.path) == 1 && l.path[0] == "name" {
			continue // It is the title of the card.
		}
		e := l.edit(new(words.Budget))
		e.Op = ""
		for i := range e.Fields[0].Pieces {
			e.Fields[0].Pieces[i].Op = ""
		}
		list = append(list, e)
	}
	return list
}

// joined puts together the edits of one place, with the texts first.
func joined(list []edit) []edit {
	out := []edit{}
	for _, e := range list {
		i := slices.IndexFunc(out, func(o edit) bool { return o.Area == e.Area && o.Name == e.Name && o.Op == e.Op })
		if i < 0 {
			out = append(out, e)
		} else {
			out[i].Fields = append(out[i].Fields, e.Fields...)
		}
	}
	rank := func(name string, order ...string) int {
		if i := slices.Index(order, name); i >= 0 {
			return i
		}
		return len(order)
	}
	slices.SortStableFunc(out, func(a, b edit) int {
		order := []string{"Description", "Title", "Annotations", "All inputs", "Input", "Whole output", "Output"}
		return cmp.Compare(rank(a.Area, order...), rank(b.Area, order...))
	})
	for _, e := range out {
		slices.SortStableFunc(e.Fields, func(a, b field) int {
			return cmp.Compare(rank(a.Name, "", "description", "title", "type"), rank(b.Name, "", "description", "title", "type"))
		})
	}
	return out
}

func (l leaf) edit(budget *words.Budget) edit {
	area, name, rest := place(l.path)
	e := edit{Area: area, Name: name}
	if name != "" && l.from < len(l.path)-len(rest) {
		if e.Op = added; l.after == nil {
			e.Op = removed
		}
	}
	key := l.path[len(l.path)-1]
	f := field{Name: clean(strings.Join(rest, "."))}
	switch {
	case (l.before == nil || plainList(l.before)) && (l.after == nil || plainList(l.after)):
		f.List = true
		f.Pieces = items(l.before, l.after)
		if l.before != nil && l.after != nil && !slices.ContainsFunc(f.Pieces, func(p piece) bool { return p.Op != "" }) {
			f.Note = "The same items in another order, or repeated."
		}
		if len(f.Pieces) == 0 {
			f.Note = "An empty list."
		}
	case l.before != nil && l.after != nil && l.before.Kind() == '"' && l.after.Kind() == '"':
		f.Pieces = compared(text(key, l.before), text(key, l.after), budget)
	default:
		if l.before != nil {
			f.Pieces = append(f.Pieces, piece{removed, clean(text(key, l.before))})
		}
		if l.after != nil {
			f.Pieces = append(f.Pieces, piece{added, clean(text(key, l.after))})
		}
	}
	e.Fields = []field{f}
	return e
}

// text is how a value reads. Quotes stay where "5" and 5 are not the same.
func text(key string, v jsontext.Value) string {
	if v.Kind() == '"' && slices.Contains([]string{"description", "title", "type", "format", "pattern", "$schema", "$ref"}, key) {
		return catalog.Text(v)
	}
	return string(v)
}

// items marks which items of a list are new or gone.
func items(before, after jsontext.Value) []piece {
	list := []piece{}
	var old, new []string
	if before != nil {
		for _, v := range catalog.Items(before) {
			old = append(old, string(v))
		}
	}
	if after != nil {
		for _, v := range catalog.Items(after) {
			new = append(new, string(v))
		}
	}
	for _, s := range old {
		if !slices.Contains(new, s) {
			list = append(list, piece{removed, clean(s)})
		}
	}
	for _, s := range new {
		if slices.Contains(old, s) {
			list = append(list, piece{"", clean(s)})
		} else {
			list = append(list, piece{added, clean(s)})
		}
	}
	return list
}

// compared marks the words that are new or gone.
func compared(before, after string, budget *words.Budget) []piece {
	var list []piece
	put := func(op, s string) {
		if s != "" {
			list = append(list, piece{op, clean(s)})
		}
	}
	at := 0
	for _, e := range budget.Diff(before, after) {
		put("", after[at:e.NewStart])
		put(removed, before[e.OldStart:e.OldEnd])
		put(added, after[e.NewStart:e.NewEnd])
		at = e.NewEnd
	}
	put("", after[at:])
	return list
}

var blanks = regexp.MustCompile(`[ \t\n]{21,}`)

// clean makes hidden characters visible and keeps padding from pushing text
// out of sight. Line breaks and tabs stay.
func clean(s string) string {
	s = blanks.ReplaceAllStringFunc(s, func(run string) string { return fmt.Sprintf(" ⟨%d blanks⟩ ", len(run)) })
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		parts := strings.Split(line, "\t")
		for j := range parts {
			parts[j] = display.Line(parts[j])
		}
		lines[i] = strings.Join(parts, "\t")
	}
	return strings.Join(lines, "\n")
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
			area, name, _ := place(slices.Collect(f.Path.Tokens()))
			one := cause{Tool: clean(t.Name), Area: area, Name: name, What: risk.Meaning(f.Rule), Match: clean(f.Match)}
			if f.Text != "" {
				start, end := max(0, f.Start-around), min(len(f.Text), f.End+around)
				for start > 0 && !utf8.RuneStart(f.Text[start]) {
					start--
				}
				for end < len(f.Text) && !utf8.RuneStart(f.Text[end]) {
					end++
				}
				one.Before, one.Match, one.After = clean(f.Text[start:f.Start]), clean(f.Text[f.Start:f.End]), clean(f.Text[f.End:end])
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
