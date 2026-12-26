// Package ability says what a new or changed tool can newly do, in lines that
// a person can read. It uses fixed rules, does no I/O and never decides what is
// held or frozen.
package ability

import (
	"bytes"
	"cmp"
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"

	"github.com/alx-chuong/mcpstet/internal/catalog"
	"github.com/alx-chuong/mcpstet/internal/diff"
	"github.com/alx-chuong/mcpstet/internal/risk"
	"github.com/alx-chuong/mcpstet/internal/words"
)

// Kind is what a line is about.
type Kind string

const (
	// What a tool without an approved version says about itself.
	MayDelete   Kind = "may-delete"
	NotRuledOut Kind = "not-ruled-out"
	OnlyAdds    Kind = "only-adds"
	OnlyReads   Kind = "only-reads"

	// What changed in the others.
	WeakerHint  Kind = "weaker-hint"
	Text        Kind = "text"
	NewInput    Kind = "new-input"
	MustSend    Kind = "must-send"
	AcceptsMore Kind = "accepts-more"
	Unclear     Kind = "unclear"
	AcceptsLess Kind = "accepts-less"
	Other       Kind = "other"
)

// order lists the kinds by rank, and those of one rank in the order in which
// they are shown. The missing ranks belong to findings and to the server.
var order = []struct {
	kind Kind
	rank int
}{
	{MayDelete, 4},
	{WeakerHint, 5},
	{Text, 6},
	{NewInput, 7}, {MustSend, 7},
	{NotRuledOut, 9},
	{AcceptsMore, 10}, {Unclear, 10},
	{OnlyAdds, 11}, {OnlyReads, 11}, {AcceptsLess, 11}, {Other, 11},
}

func (k Kind) place() int {
	for i, o := range order {
		if o.kind == k {
			return i
		}
	}
	panic("mcpstet: unknown kind " + string(k))
}

// Rank is the place of a line in a review, from 1, the first, to 11.
func (k Kind) Rank() int { return order[k.place()].rank }

// maxLines limits the lines of one tool.
const maxLines = 200

// Line is one thing that a tool can newly do. What and Rest hold fixed words.
// Names, Lead and Detail hold untrusted text, not escaped.
//
// It reads as What, Detail in quotes if there is any, and Rest.
type Line struct {
	Kind Kind
	Tool string // "" for the server instructions
	// Paths are what the line explains: everything at or below them.
	Paths []jsontext.Pointer
	// What has a %q for each of Names, and no other %.
	What  string
	Names []string
	// Detail is an excerpt that starts at the part that matters. Blanks in it
	// are single spaces.
	Detail string
	// Lead is what comes right before Detail in the same new text, for a row
	// with room to spare.
	Lead string
	// Hidden counts the characters of the text that Detail leaves out,
	// including those in Lead.
	Hidden int
	Rest   string
	// Whole is every part of the new or removed text, of all places, for a
	// screen with rows to spare. It is nil if that is more than a screen holds.
	// The same part is in it once.
	Whole []string
	// Others are the lines that this one only counts, without their Tool.
	Others []Line
	// Words counts the new words that the line stands for, and Gone the words
	// that are no longer there.
	Words, Gone int
	// Texts are the texts with those words, or nil if more than MaxNew are new.
	Texts []ChangedText
	// NotEnglish is set on the first line with new words of a tool or of the
	// instructions, if their new words together are in another language.
	NotEnglish bool
}

// line is a Line with what decides its place among others of its kind.
type line struct {
	Line
	finding strength
}

// strength says how strong the finding in a text is.
type strength int

const (
	none strength = iota
	notice
	high
)

// comparison gathers the lines of one tool or of the instructions.
type comparison struct {
	tool   string
	budget *words.Budget
	// found is the strongest finding in each text that has one, and first
	// lists those texts, the strongest first.
	found map[string]risk.Finding
	first []string
	texts []place
	lines []line
	// fresh holds the first new words, to tell their language.
	fresh sample
}

func newComparison(tool string, found []risk.Finding, b *words.Budget) *comparison {
	c := &comparison{tool: tool, budget: b, found: map[string]risk.Finding{}}
	for _, f := range found { // high ones come first
		if _, ok := c.found[f.Text]; !ok && f.Text != "" {
			c.found[f.Text] = f
			c.first = append(c.first, f.Text)
		}
	}
	return c
}

func (c *comparison) add(kind Kind, paths []jsontext.Pointer, what string, names ...string) {
	c.lines = append(c.lines, line{Line: Line{Kind: kind, Tool: c.tool, Paths: paths, What: what, Names: names}})
}

// Tool describes a new or changed tool. approved is nil for a new one, and
// found is what [risk.Tool] says about the two.
func Tool(t catalog.Tool, approved *catalog.Tool, found []risk.Finding, b *words.Budget) []Line {
	c := newComparison(t.Name, found, b)
	if approved == nil {
		kind, what := Says(t.Definition)
		c.add(kind, []jsontext.Pointer{""}, what)
		c.addTexts("", nil, t.Definition)
		return c.finish()
	}

	hints := map[jsontext.Pointer]bool{}
	for _, f := range found {
		if f.Rule == "permission-hint" {
			hints[f.Path] = true
			c.add(WeakerHint, []jsontext.Pointer{f.Path}, weaker(f.Match))
		}
	}
	compared := false
	for _, change := range diff.Values("", approved.Definition, t.Definition) {
		if under(change.Path, "/inputSchema") {
			// All of them at once, because they can depend on each other.
			if !compared {
				c.addSchema(field(approved.Definition, "inputSchema"), field(t.Definition, "inputSchema"))
				compared = true
			}
			continue
		}
		for _, change := range members(change) {
			c.addTexts(change.Path, change.Before, change.After)
			if !hints[change.Path] && !c.isText(change) {
				c.changed(Other, "also changed: ", change.Path, change.After)
			}
		}
	}
	return c.finish()
}

// Instructions describes new, changed or removed server instructions. Both are
// encoded strings, or nil for none. found is what [risk.Instructions] says
// about the two.
func Instructions(text, approved jsontext.Value, found []risk.Finding, b *words.Budget) []Line {
	if bytes.Equal(text, approved) && (text == nil) == (approved == nil) {
		return nil
	}
	c := newComparison("", found, b)
	p := place{listed: true}
	if approved != nil {
		p.before = catalog.Text(approved)
	}
	if text != nil {
		p.after = catalog.Text(text)
	}
	c.texts = append(c.texts, p)
	return c.finish()
}

// finish adds the lines about text and puts all lines in order.
func (c *comparison) finish() []Line {
	c.describeTexts()
	if NotEnglish(c.fresh.text.String()) {
		for i := range c.lines {
			if c.lines[i].Words > 0 {
				c.lines[i].NotEnglish = true
				break
			}
		}
	}
	slices.SortStableFunc(c.lines, func(a, b line) int {
		return cmp.Or(
			cmp.Compare(a.Kind.Rank(), b.Kind.Rank()),
			// So that many harmless lines cannot push out the one that matters.
			cmp.Compare(b.finding, a.finding),
			cmp.Compare(a.Kind.place(), b.Kind.place()),
		)
	})
	lines := make([]Line, 0, min(len(c.lines), maxLines))
	for i, l := range c.lines {
		if i == maxLines-1 && len(c.lines) > maxLines {
			last := Line{Kind: Other, Tool: c.tool, What: fmt.Sprintf("%d more changes", len(c.lines)-i)}
			for _, l := range c.lines[i:] {
				last.Paths = append(last.Paths, l.Paths...)
				l.Tool = ""
				last.Others = append(last.Others, l.Line)
			}
			return append(lines, last)
		}
		lines = append(lines, l.Line)
	}
	return lines
}

// changed adds a line that names a path, and its new value if that is one
// string.
func (c *comparison) changed(kind Kind, what string, path jsontext.Pointer, after jsontext.Value) {
	names := []string{string(path)}
	what += "%q"
	if after != nil && after.Kind() == '"' {
		what += ", now %q"
		names = append(names, catalog.Text(after))
	}
	c.add(kind, []jsontext.Pointer{path}, what, names...)
}

// Says returns what a tool claims about itself. A hint that is not true or
// false counts as missing.
func Says(definition jsontext.Value) (Kind, string) {
	hint := func(name string) jsontext.Kind {
		annotations := field(definition, "annotations")
		if annotations == nil || annotations.Kind() != '{' {
			return 0
		}
		if v := field(annotations, name); v != nil {
			return v.Kind()
		}
		return 0
	}
	deletes, reads := hint("destructiveHint"), hint("readOnlyHint") == 't'
	switch {
	case deletes == 't':
		return MayDelete, "says it can delete or overwrite"
	case reads:
		return OnlyReads, "says it only reads"
	case deletes == 'f':
		return OnlyAdds, "says it only adds"
	}
	return NotRuledOut, "does not rule out deleting"
}

func weaker(hint string) string {
	switch hint {
	case "readOnlyHint":
		return "no longer says it only reads"
	case "destructiveHint":
		return "no longer says that it deletes nothing"
	case "idempotentHint":
		return "no longer says that repeating it is harmless"
	case "openWorldHint":
		return "no longer says that it stays away from outside systems"
	}
	panic("mcpstet: unknown hint " + hint)
}

// members splits annotations that were added or removed as a whole, so that
// each hint gets the line it would get alone.
func members(c diff.Change) []diff.Change {
	whole := c.After
	if c.After == nil {
		whole = c.Before
	}
	if c.Path != "/annotations" || c.Kind == diff.Modified || whole.Kind() != '{' {
		return []diff.Change{c}
	}
	var out []diff.Change
	for _, m := range catalog.Members(whole) {
		one := diff.Change{Kind: c.Kind, Path: c.Path.AppendToken(m.Key)}
		if c.After == nil {
			one.Before = m.Value
		} else {
			one.After = m.Value
		}
		out = append(out, one)
	}
	if out == nil {
		return []diff.Change{c}
	}
	return out
}

// under reports whether path is at or below parent.
func under(path, parent jsontext.Pointer) bool {
	rest, ok := strings.CutPrefix(string(path), string(parent))
	return ok && (rest == "" || rest[0] == '/')
}

// field returns a field of an object, or nil.
func field(object jsontext.Value, name string) jsontext.Value {
	for _, m := range catalog.Members(object) {
		if m.Key == name {
			return m.Value
		}
	}
	return nil
}
