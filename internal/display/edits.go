package display

import (
	"bytes"
	"cmp"
	"encoding/json/jsontext"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/alx-chuong/mcpstet/internal/catalog"
	"github.com/alx-chuong/mcpstet/internal/risk"
	"github.com/alx-chuong/mcpstet/internal/words"
)

// How an input or a piece of text differs.
const (
	Added   = "+"
	Removed = "-"
)

// Edit is what differs in one place, such as an input. All its texts are
// untrusted, with hidden characters made visible.
type Edit struct {
	Area string `json:"area"`
	// Name is the input or output, or "".
	Name string `json:"name"`
	// Op is Added or Removed if the whole input or output is.
	Op     string  `json:"op"`
	Fields []Field `json:"fields"`
}

// Field is one value. Its name is "" if the area says it all.
type Field struct {
	Name string `json:"name"`
	// List is set if each piece is an item of a list.
	List   bool    `json:"list"`
	Pieces []Piece `json:"pieces"`
	Note   string  `json:"note"`
	// Rewritten is set if most of a long text changed, so that the new text is
	// easier to read than the marks in it.
	Rewritten bool `json:"rewritten"`

	leaf leaf
}

// Piece is a part of a value. Risk is "high" or "notice" where a rule matched.
type Piece struct {
	Op   string `json:"op"`
	Text string `json:"text"`
	Risk string `json:"risk"`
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
			others := make(map[string]jsontext.Value, len(new))
			for _, m := range new {
				others[m.Key] = m.Value
			}
			for _, m := range old {
				walk(append(slices.Clip(path), m.Key), from, m.Value, others[m.Key])
				delete(others, m.Key)
			}
			for _, m := range new {
				if _, ok := others[m.Key]; ok {
					walk(append(slices.Clip(path), m.Key), from, nil, m.Value)
				}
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

// Place names where a path is: the area, the input or output, and the rest.
func Place(path []string) (area, name string, rest []string) {
	area, name, rest = place(path)
	return area, Clean(name), rest
}

// place is Place with the name as the server wrote it.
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
	return schema, name, path[at:]
}

// Edits describes everything that differs between two definitions, one edit for
// each value. Either can be nil. The place of what was found is marked.
func Edits(before, after jsontext.Value, found []risk.Finding, budget *words.Budget) []Edit {
	var list []Edit
	for _, l := range leaves(before, after) {
		list = append(list, l.edit(found, budget))
	}
	return list
}

// WholeTool lists what is in a new or removed tool, apart from its name. All of
// it is new or gone, so the edits do not say so.
func WholeTool(definition jsontext.Value, found []risk.Finding) []Edit {
	var list []Edit
	for _, e := range Edits(nil, definition, found, new(words.Budget)) {
		if slices.Equal(e.Fields[0].leaf.path, []string{"name"}) {
			continue
		}
		e.Op = ""
		for i := range e.Fields[0].Pieces {
			e.Fields[0].Pieces[i].Op = ""
		}
		list = append(list, e)
	}
	return list
}

// Join puts together the edits of one place, with the texts first.
func Join(list []Edit) []Edit {
	out := []Edit{}
	type place struct{ area, name, op string }
	at := map[place]int{}
	for _, e := range list {
		i, ok := at[place{e.Area, e.Name, e.Op}]
		if !ok {
			at[place{e.Area, e.Name, e.Op}] = len(out)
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
	slices.SortStableFunc(out, func(a, b Edit) int {
		order := []string{"Description", "Title", "Annotations", "All inputs", "Input", "Whole output", "Output"}
		return cmp.Compare(rank(a.Area, order...), rank(b.Area, order...))
	})
	for _, e := range out {
		slices.SortStableFunc(e.Fields, func(a, b Field) int {
			return cmp.Compare(rank(a.Name, "", "description", "title", "type"), rank(b.Name, "", "description", "title", "type"))
		})
	}
	return out
}

func (l leaf) edit(found []risk.Finding, budget *words.Budget) Edit {
	area, name, rest := Place(l.path)
	e := Edit{Area: area, Name: name}
	if name != "" && l.from < len(l.path)-len(rest) {
		if e.Op = Added; l.after == nil {
			e.Op = Removed
		}
	}
	key := ""
	if len(l.path) > 0 {
		key = l.path[len(l.path)-1]
	}
	f := Field{Name: Clean(strings.Join(rest, ".")), leaf: l}
	switch {
	case (l.before == nil || plainList(l.before)) && (l.after == nil || plainList(l.after)):
		f.List = true
		f.Pieces = listItems(l.before, l.after)
		if l.before != nil && l.after != nil && !slices.ContainsFunc(f.Pieces, func(p Piece) bool { return p.Op != "" }) {
			f.Note = "The same items in another order, or repeated."
		}
		if len(f.Pieces) == 0 {
			f.Note = "An empty list."
		}
		for _, r := range found {
			if parent, item, ok := cutLast(r.Path); ok && parent == catalog.Pointer(l.path) {
				if n, err := strconv.Atoi(item); err == nil && l.after != nil && n < len(catalog.Items(l.after)) {
					markItem(f.Pieces, Clean(string(catalog.Items(l.after)[n])), riskOf(r))
				}
			}
		}
	case l.before != nil && l.after != nil && l.before.Kind() == '"' && l.after.Kind() == '"':
		before, after := text(key, l.before), text(key, l.after)
		f.Pieces, f.Rewritten = compared(before, after, l.places(found, after), budget)
	default:
		if l.before != nil {
			f.Pieces = append(f.Pieces, Piece{Op: Removed, Text: Clean(text(key, l.before))})
		}
		if l.after != nil {
			after := text(key, l.after)
			f.Pieces = append(f.Pieces, marked(Added, after, 0, l.places(found, after))...)
		}
	}
	e.Fields = []Field{f}
	return e
}

// spot is where a rule matched in a text.
type spot struct {
	start, end int
	risk       string
}

func riskOf(f risk.Finding) string {
	if f.High {
		return "high"
	}
	return "notice"
}

// places finds what the rules matched in shown, which is how the new value
// reads. The high ones come first.
func (l leaf) places(found []risk.Finding, shown string) []spot {
	var list []spot
	path := catalog.Pointer(l.path)
	for _, f := range found {
		if f.Path != path || f.Text == "" || f.Start >= f.End {
			continue
		}
		switch shown {
		case f.Text:
			list = append(list, spot{f.Start, f.End, riskOf(f)})
		case string(l.after):
			// It has quotes and escapes, so the places are not the same.
			if l.after.Kind() == '"' && catalog.Text(l.after) == f.Text {
				list = append(list, spot{0, len(shown), riskOf(f)})
			}
		}
	}
	return list
}

func cutLast(p jsontext.Pointer) (parent jsontext.Pointer, last string, ok bool) {
	if p == "" {
		return "", "", false
	}
	return p.Parent(), p.LastToken(), true
}

func markItem(pieces []Piece, item, risk string) {
	for i := range pieces {
		if p := &pieces[i]; p.Op != Removed && p.Text == item && p.Risk != "high" {
			p.Risk = risk
		}
	}
}

// marked splits a stretch of a new text where a rule matched. at is where the
// stretch starts in the text.
func marked(op, s string, at int, spots []spot) []Piece {
	cuts := []int{0, len(s)}
	for _, m := range spots {
		cuts = append(cuts, min(max(m.start-at, 0), len(s)), min(max(m.end-at, 0), len(s)))
	}
	slices.Sort(cuts)
	var list []Piece
	for i := 1; i < len(cuts); i++ {
		if cuts[i-1] == cuts[i] {
			continue
		}
		p := Piece{Op: op, Text: Clean(s[cuts[i-1]:cuts[i]])}
		for _, m := range spots {
			if m.start-at <= cuts[i-1] && cuts[i] <= m.end-at && p.Risk != "high" {
				p.Risk = m.risk
			}
		}
		list = append(list, p)
	}
	return list
}

// text is how a value reads. Quotes stay where "5" and 5 are not the same.
func text(key string, v jsontext.Value) string {
	if v.Kind() == '"' && slices.Contains([]string{"description", "title", "type", "format", "pattern", "$schema", "$ref"}, key) {
		return catalog.Text(v)
	}
	return string(v)
}

// listItems marks which items of a list are new or gone.
func listItems(before, after jsontext.Value) []Piece {
	list := []Piece{}
	var old, new []string
	isOld, isNew := map[string]bool{}, map[string]bool{}
	if before != nil {
		for _, v := range catalog.Items(before) {
			old = append(old, string(v))
			isOld[string(v)] = true
		}
	}
	if after != nil {
		for _, v := range catalog.Items(after) {
			new = append(new, string(v))
			isNew[string(v)] = true
		}
	}
	for _, s := range old {
		if !isNew[s] {
			list = append(list, Piece{Op: Removed, Text: Clean(s)})
		}
	}
	for _, s := range new {
		if isOld[s] {
			list = append(list, Piece{Text: Clean(s)})
		} else {
			list = append(list, Piece{Op: Added, Text: Clean(s)})
		}
	}
	return list
}

// longChange is how many bytes a text needs before it can count as rewritten.
const longChange = 160

// compared marks the words that are new or gone. It also reports whether most
// of a long text did not stay.
func compared(before, after string, spots []spot, budget *words.Budget) (list []Piece, rewritten bool) {
	at, gone, came := 0, 0, 0
	for _, e := range budget.Diff(before, after) {
		list = append(list, marked("", after[at:e.NewStart], at, spots)...)
		if e.OldEnd > e.OldStart {
			list = append(list, Piece{Op: Removed, Text: Clean(before[e.OldStart:e.OldEnd])})
		}
		list = append(list, marked(Added, after[e.NewStart:e.NewEnd], e.NewStart, spots)...)
		at = e.NewEnd
		if slices.Equal(strings.Fields(before[e.OldStart:e.OldEnd]), strings.Fields(after[e.NewStart:e.NewEnd])) {
			continue // Only the spaces differ, so it says the same as before.
		}
		gone += e.OldEnd - e.OldStart
		came += e.NewEnd - e.NewStart
	}
	list = append(list, marked("", after[at:], at, spots)...)
	return list, gone > 0 && came > 0 && len(after) > longChange && 2*(gone+came) > len(before)+len(after)
}

var blanks = regexp.MustCompile(`[ \t\n]{21,}`)

// Clean makes hidden characters visible and keeps padding from pushing text
// out of sight. Line breaks and tabs stay.
func Clean(s string) string {
	s = blanks.ReplaceAllStringFunc(s, func(run string) string { return fmt.Sprintf(" ⟨%d blanks⟩ ", len(run)) })
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		parts := strings.Split(line, "\t")
		for j := range parts {
			parts[j] = Line(parts[j])
		}
		lines[i] = strings.Join(parts, "\t")
	}
	return strings.Join(lines, "\n")
}
