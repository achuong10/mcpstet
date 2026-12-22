package display

import (
	"bytes"
	"encoding/json/jsontext"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/achuong10/mcpstet/internal/catalog"
	"github.com/achuong10/mcpstet/internal/diff"
	"github.com/achuong10/mcpstet/internal/words"
)

const (
	// maxPlaces is how many locations to list for one kind of finding.
	maxPlaces = 10
	// maxReviewBytes stops an export that expands into endless output.
	maxReviewBytes = 64 << 20
	// maxLabeledLine is the longest line that keeps a label and its value
	// together. A longer value goes on the lines under its label.
	maxLabeledLine = 100
)

// Rows of the summary that comes right before a decision.
const (
	labelTools        = "tools"
	labelInstructions = "instructions"
	labelText         = "model text changes"
	labelHidden       = "hidden characters"
	labelRefs         = "external references"
	labelFindings     = "risk findings"
	labelCandidate    = "candidate"
	labelWidth        = len(labelRefs) + 2
)

// noFindings avoids "safe" and "clean". The rules only know some patterns.
const noFindings = "no known risks found"

// errTooLong means no person could review the output anyway.
var errTooLong = fmt.Errorf("the review would be larger than %d MiB", maxReviewBytes>>20)

// Printout is the review that the guard still shows: the body, which can be
// long, and the summary, which is always shown in full right before the
// question.
type Printout struct {
	Body, Summary []byte
}

// render collects output up to the limit. The panic keeps every print below
// free of error plumbing and never leaves this function.
func render(print func(w io.Writer)) (out []byte, err error) {
	var s screen
	defer func() {
		if r := recover(); r != nil {
			if r != errTooLong {
				panic(r)
			}
			out, err = nil, errTooLong
		}
	}()
	print(&s)
	return s.Bytes(), nil
}

// renderReview renders a body and a summary under one limit.
func renderReview(body, summary func(w io.Writer)) (Printout, error) {
	split := 0
	out, err := render(func(w io.Writer) {
		body(w)
		split = w.(*screen).Len()
		summary(w)
	})
	if err != nil {
		return Printout{}, err
	}
	// Appending to the body must not reach the summary.
	return Printout{Body: out[:split:split], Summary: out[split:]}, nil
}

type screen struct{ bytes.Buffer }

func (s *screen) Write(p []byte) (int, error) {
	if s.Len()+len(p) > maxReviewBytes {
		panic(errTooLong)
	}
	return s.Buffer.Write(p)
}

// Summary gives the outcome and the changed tool names, but no tool text.
func (c Comparison) Summary() ([]byte, error) { return render(c.printSummary) }

// Review gives every change in full. Text a model reads comes first in each
// tool.
func (c Comparison) Review() ([]byte, error) { return render(c.printReview) }

// Approval is the review, and then what deserves attention right before a
// decision.
func (c Comparison) Approval() (Printout, error) {
	return renderReview(c.printReview, c.printTotals)
}

// Inventory lists a whole tool list for a first approval.
func Inventory(server string, c *catalog.Catalog) (Printout, error) {
	return renderReview(
		func(w io.Writer) { printInventory(w, server, c) },
		func(w io.Writer) { printInventoryTotals(w, server, c) })
}

func (c Comparison) printSummary(w io.Writer) {
	n := c.Result.Counts
	fmt.Fprintf(w, "%s: %s\n", c.Server, c.Status())
	fmt.Fprintf(w, "  tools      %d added, %d removed, %d modified, %d unchanged\n", n.Added, n.Removed, n.Modified, n.Unchanged)
	fmt.Fprintf(w, "  baseline   %s\n", c.BaselineDigest)
	fmt.Fprintf(w, "  candidate  %s\n", c.CandidateDigest)
	if change := c.Result.Instructions; change != nil {
		// Unquoted, unlike a tool name, so no tool can pose as it.
		note := ""
		if c.instructionsNotInExport() {
			note = ", not in the export"
		}
		fmt.Fprintf(w, "  %-9s  instructions%s\n", change.Kind, note)
	}
	for tool := range c.byTool() {
		fmt.Fprintf(w, "  %-9s  %s\n", tool[0].toolKind(), Quote(tool[0].Tool))
	}
}

// instructionsNotInExport reports whether the instructions only look removed
// because the export cannot hold any.
func (c Comparison) instructionsNotInExport() bool {
	change := c.Result.Instructions
	return change != nil && change.After == nil && c.Candidate != nil && !c.Candidate.HasServerResult
}

func (c Comparison) printReview(w io.Writer) {
	budget := new(words.Budget)
	c.printSummary(w)
	c.printInstructions(wrapped(w), budget)
	c.printTools(wrapped(w), budget)
}

// printTools shows every changed tool. budget is for the word comparisons of
// the whole review.
func (c Comparison) printTools(p printer, budget *words.Budget) {
	for tool := range c.byTool() {
		fmt.Fprintf(p, "\n%s tool %s\n", tool[0].toolKind(), Quote(tool[0].Tool))
		textFirst(tool)
		for _, ch := range tool {
			ch.print(p, budget)
		}
	}
}

// textFirst puts what a model reads before the other changes of a tool.
func textFirst(changes []change) {
	slices.SortStableFunc(changes, func(a, b change) int {
		return boolRank(b.ModelText) - boolRank(a.ModelText)
	})
}

// printInstructions shows the instructions as a tool description is shown.
// budget is for the word comparisons of the whole review.
func (c Comparison) printInstructions(p printer, budget *words.Budget) {
	change := c.Result.Instructions
	if change == nil {
		return
	}
	fmt.Fprintf(p, "\n%s instructions\n", change.Kind)
	c.printInstructionsText(p, budget)
}

func (c Comparison) printInstructionsText(p printer, budget *words.Budget) {
	change := c.Result.Instructions
	switch {
	case change.Before == nil:
		p.leaves("  +", change.After)
	case change.After == nil:
		p.leaves("  -", change.Before)
		if c.instructionsNotInExport() {
			fmt.Fprintln(p, "    the export has no initialize or server/discover result; check how it was made")
		}
	default:
		p.text(catalog.Text(change.Before), catalog.Text(change.After), budget)
	}
}

func (c Comparison) printTotals(w io.Writer) {
	n := c.Result.Counts
	text := 0
	var hidden places
	if change := c.Result.Instructions; change != nil {
		text++
		if change.After != nil {
			hidden.addText(labelInstructions, change.After)
		}
	}
	text += hidden.addChanges(c.Result.Changes)
	fmt.Fprintf(w, "\nSummary for %s\n", c.Server)
	row(w, labelTools, fmt.Sprintf("%d added, %d removed, %d modified, %d unchanged", n.Added, n.Removed, n.Modified, n.Unchanged))
	if change := c.Result.Instructions; change != nil {
		row(w, labelInstructions, string(change.Kind))
	}
	row(w, labelText, strconv.Itoa(text))
	hidden.print(w, labelHidden, true)
	if c.Candidate != nil {
		refs := externalRefs(c.Candidate)
		refs.print(w, labelRefs, false)
	}
	row(w, labelCandidate, c.CandidateDigest)
}

func printInventory(w io.Writer, server string, c *catalog.Catalog) {
	fmt.Fprintf(w, "%s: new baseline\n", server)
	if c.Instructions != nil {
		fmt.Fprintf(w, "\ninstructions\n")
		wrapped(w).lines(" ", "", quoteLines(catalog.Text(c.Instructions), wrapRunes))
	}
	for _, tool := range c.Tools {
		fmt.Fprintf(w, "\ntool %s\n", Quote(tool.Name))
		wrapped(w).tool(" ", tool.Definition)
	}
}

func printInventoryTotals(w io.Writer, server string, c *catalog.Catalog) {
	var hidden places
	instructions := "none"
	switch {
	case c.Instructions != nil:
		instructions = plural(utf8.RuneCountInString(catalog.Text(c.Instructions)), "character")
		hidden.addText(labelInstructions, c.Instructions)
	case !c.HasServerResult:
		instructions = "not in the export, so they will not be checked"
	}
	for _, tool := range c.Tools {
		hidden.addHidden(tool.Name, "", tool.Definition)
	}
	fmt.Fprintf(w, "\nSummary for %s\n", server)
	row(w, labelTools, strconv.Itoa(len(c.Tools)))
	row(w, labelInstructions, instructions)
	hidden.print(w, labelHidden, true)
	refs := externalRefs(c)
	refs.print(w, labelRefs, false)
	row(w, labelCandidate, c.Digest())
}

// row prints one line of a summary.
func row(w io.Writer, label, value string) {
	fmt.Fprintf(w, "  %-*s%s\n", labelWidth, label, value)
}

// printer writes tool data for a reader.
type printer struct {
	io.Writer
	// wrap is the longest piece of text on one line, or 0 if the rows are
	// broken later.
	wrap int
	// beside is the longest line that keeps a label and its value together.
	beside int
}

// wrapped is for output that keeps its lines however wide the terminal is.
func wrapped(w io.Writer) printer { return printer{w, wrapRunes, maxLabeledLine} }

type change struct{ diff.Change }

func (c change) toolKind() diff.Kind {
	if c.Path == "" {
		return c.Kind
	}
	return diff.Modified
}

// byTool groups changes. Compare already lists them by tool.
func (c Comparison) byTool() func(yield func([]change) bool) {
	return func(yield func([]change) bool) {
		for start := 0; start < len(c.Result.Changes); {
			var group []change
			for _, ch := range c.Result.Changes[start:] {
				if ch.Tool != c.Result.Changes[start].Tool {
					break
				}
				group = append(group, change{ch})
			}
			if !yield(group) {
				return
			}
			start += len(group)
		}
	}
}

// print shows one change. budget is for the word comparisons of the whole
// review.
func (c change) print(p printer, budget *words.Budget) {
	if c.Path == "" {
		if c.Before != nil {
			p.tool("-", c.Before)
		} else {
			p.tool("+", c.After)
		}
		return
	}
	fmt.Fprintf(p, "  %s  (%s)\n", pathText(c.Path), c.Kind)
	switch {
	case c.Before == nil:
		p.leaves("  +", c.After)
	case c.After == nil:
		p.leaves("  -", c.Before)
	case c.Before.Kind() == '"' && c.After.Kind() == '"':
		p.text(catalog.Text(c.Before), catalog.Text(c.After), budget)
	case c.Before.Kind() == '[' && c.After.Kind() == '[':
		p.items(catalog.Items(c.Before), catalog.Items(c.After))
	default:
		p.leaves("  -", c.Before)
		p.leaves("  +", c.After)
	}
}

// printText shows the changed words of a string. Short strings are shown whole.
func (p printer) text(before, after string, budget *words.Budget) {
	oldRunes, newRunes := utf8.RuneCountInString(before), utf8.RuneCountInString(after)
	fmt.Fprintf(p, "    was %s, now %d\n", plural(oldRunes, "character"), newRunes)
	if isShort(before) && isShort(after) {
		p.lines("  -", "", quoteLines(before, p.wrap))
		p.lines("  +", "", quoteLines(after, p.wrap))
		return
	}
	groups := hunks(budget.Diff(before, after), after)
	for i, group := range groups {
		first, last := group[0], group[len(group)-1]
		at := utf8.RuneCountInString(after[:first.NewStart]) + 1
		if len(groups) == 1 {
			fmt.Fprintf(p, "    at character %d of the new text\n", at)
		} else {
			fmt.Fprintf(p, "    change %d of %d, at character %d of the new text\n", i+1, len(groups), at)
		}
		limit := 0
		if i > 0 {
			limit = groups[i-1][len(groups[i-1])-1].NewEnd
		}
		if text, more := textBefore(after, limit, first.NewStart); text != "" {
			p.context(text, more, false)
		}
		for j, e := range group {
			if j > 0 {
				p.context(after[group[j-1].NewEnd:e.NewStart], false, false)
			}
			if e.OldStart < e.OldEnd {
				p.lines("  -", "", quoteLines(before[e.OldStart:e.OldEnd], p.wrap))
			}
			if e.NewStart < e.NewEnd {
				p.lines("  +", "", quoteLines(after[e.NewStart:e.NewEnd], p.wrap))
			}
		}
		limit = len(after)
		if i+1 < len(groups) {
			limit = groups[i+1][0].NewStart
		}
		if text, more := textAfter(after, last.NewEnd, limit); text != "" {
			p.context(text, false, more)
		}
	}
}

func isShort(s string) bool {
	return utf8.RuneCountInString(s) <= 100 && len(quoteLines(s, wrapRunes)) == 1
}

// printContext shows unchanged text. The dots are outside the quotes.
func (p printer) context(text string, dotsBefore, dotsAfter bool) {
	lines := quoteLines(text, p.wrap)
	if dotsBefore {
		lines[0] = "... " + lines[0]
	}
	if dotsAfter {
		lines[len(lines)-1] += " ..."
	}
	p.lines("   ", "", lines)
}

// printItems compares arrays of different lengths by content.
func (p printer) items(before, after []jsontext.Value) {
	fmt.Fprintf(p, "    was %s, now %d\n", plural(len(before), "item"), len(after))
	kept := make(map[string]int)
	for _, item := range after {
		kept[string(item)]++
	}
	split := func(items []jsontext.Value, available map[string]int, sign string) (same []string) {
		for i, item := range items {
			if available[string(item)] > 0 {
				available[string(item)]--
				same = append(same, string(item))
				continue
			}
			p.item(sign, i, item)
		}
		return same
	}
	sameBefore := split(before, kept, "  -")
	remaining := make(map[string]int)
	for _, item := range sameBefore {
		remaining[item]++
	}
	sameAfter := split(after, remaining, "  +")
	if !slices.Equal(sameBefore, sameAfter) {
		fmt.Fprintf(p, "    the %d other items are in a different order\n", len(sameAfter))
	}
}

func (p printer) item(sign string, index int, item jsontext.Value) {
	label := "[" + strconv.Itoa(index) + "]"
	if lines, ok := p.inline(item); ok {
		p.lines(sign, label, lines)
		return
	}
	fmt.Fprintf(p, "  %s %s\n", sign, label)
	p.leaves(sign+"  ", item)
}

// printTool lists a whole tool definition. Text a model reads comes first, as
// in a review of changes. The name is left out: the heading shows it, quoted
// the same way. Both passes print as they go, so the size limit stops an
// export that expands into endless output early.
func (p printer) tool(sign string, definition jsontext.Value) {
	catalog.Walk(definition, func(path []string, v jsontext.Value) {
		if isModelText(path, v) {
			p.lines(sign, pathText(catalog.Pointer(path)), quoteLines(catalog.Text(v), p.wrap))
		}
	})
	p.eachLeaf(nil, definition, func(path []string, v jsontext.Value, lines []string) {
		if isModelText(path, v) || len(path) == 1 && path[0] == "name" {
			return
		}
		p.lines(sign, pathText(catalog.Pointer(path)), lines)
	})
}

// isModelText reports whether v is a string under a description or title key,
// which a model reads wherever it sits.
func isModelText(path []string, v jsontext.Value) bool {
	if len(path) == 0 || v.Kind() != '"' {
		return false
	}
	key := path[len(path)-1]
	return key == "description" || key == "title"
}

// printLeaves lists every value inside v with its path, so nothing in a new or
// removed definition is summarized away.
func (p printer) leaves(sign string, v jsontext.Value) {
	p.eachLeaf(nil, v, func(path []string, _ jsontext.Value, lines []string) {
		label := ""
		if len(path) > 0 {
			label = pathText(catalog.Pointer(path))
		}
		p.lines(sign, label, lines)
	})
}

// eachLeaf calls found for every value inside v that inline can show, in key
// and index order. The path is reused between calls, as in catalog.Walk.
func (p printer) eachLeaf(path []string, v jsontext.Value, found func(path []string, v jsontext.Value, lines []string)) {
	if lines, ok := p.inline(v); ok {
		found(path, v, lines)
		return
	}
	if v.Kind() == '{' {
		for _, m := range catalog.Members(v) {
			p.eachLeaf(append(path, m.Key), m.Value, found)
		}
		return
	}
	for i, item := range catalog.Items(v) {
		p.eachLeaf(append(path, strconv.Itoa(i)), item, found)
	}
}

// inline returns the display lines of a value with nothing left to expand:
// scalars, empty containers and lists of short scalars.
func (p printer) inline(v jsontext.Value) ([]string, bool) {
	switch v.Kind() {
	case '"':
		return quoteLines(catalog.Text(v), p.wrap), true
	case '{':
		return []string{"{}"}, len(catalog.Members(v)) == 0
	case '[':
		var parts []string
		for _, item := range catalog.Items(v) {
			if k := item.Kind(); k == '{' || k == '[' {
				return nil, false
			}
			lines, _ := p.inline(item)
			if len(lines) != 1 {
				return nil, false
			}
			parts = append(parts, lines[0])
		}
		return []string{"[" + strings.Join(parts, ", ") + "]"}, true
	}
	return []string{string(v)}, true
}

// printLines prints one labeled value. Several lines, or one that would be
// too long beside its label, go under the label.
func (p printer) lines(sign, label string, lines []string) {
	long := len(lines) == 1 && utf8.RuneCountInString(label)+utf8.RuneCountInString(lines[0]) > p.beside
	if label != "" && (len(lines) > 1 || long) {
		fmt.Fprintf(p, "  %s %s\n", sign, label)
		sign += "  "
		label = ""
	}
	if label != "" {
		label += "  "
	}
	for _, line := range lines {
		fmt.Fprintf(p, "  %s %s%s\n", sign, label, line)
	}
}

// pathText quotes a path unless it is plain, because keys are untrusted.
func pathText(path jsontext.Pointer) string {
	for _, r := range string(path) {
		plain := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("/_-.$~", r)
		if !plain {
			return Quote(string(path))
		}
	}
	return string(path)
}

// places counts findings and keeps the first few locations.
type places struct {
	found int
	total int
	first []string
	// bare leaves out the tool, for a list that is about one.
	bare bool
}

// add notes a finding inside a tool. texts are where the hidden characters
// are, so they can be named.
func (p *places) add(tool string, path []string, count int, texts ...string) {
	p.note(count, func() string {
		where := clip(pathText(catalog.Pointer(path))) + hiddenKinds(texts...)
		if p.bare {
			return where
		}
		return clip(Quote(tool)) + " at " + where
	})
}

// addText counts hidden characters in a string outside any tool.
func (p *places) addText(where string, v jsontext.Value) {
	text := catalog.Text(v)
	if count := CountHidden(text); count > 0 {
		p.note(count, func() string { return where + hiddenKinds(text) })
	}
}

// note builds a location only when it will be listed. Keys can be megabytes
// long.
func (p *places) note(count int, where func() string) {
	p.found++
	p.total += count
	if len(p.first) < maxPlaces {
		p.first = append(p.first, where())
	}
}

// addHidden counts hidden characters in the keys and strings of v, which sits
// at base inside the tool.
func (p *places) addHidden(tool string, base jsontext.Pointer, v jsontext.Value) {
	prefix := slices.Collect(base.Tokens())
	catalog.Walk(v, func(path []string, v jsontext.Value) {
		count, key, text := 0, "", ""
		if len(path) > 0 {
			key = path[len(path)-1]
			count = CountHidden(key)
		}
		if v.Kind() == '"' {
			text = catalog.Text(v)
			count += CountHidden(text)
		}
		if count > 0 {
			p.add(tool, slices.Concat(prefix, path), count, key, text)
		}
	})
}

// addChanges counts hidden characters in what is new, and returns how many
// changes are in text that a model reads.
func (p *places) addChanges(changes []diff.Change) (text int) {
	for _, ch := range changes {
		if ch.ModelText {
			text++
		}
		if ch.After != nil {
			key := ch.Path.LastToken()
			if n := CountHidden(key); n > 0 && ch.Before == nil {
				p.add(ch.Tool, slices.Collect(ch.Path.Tokens()), n, key)
			}
			p.addHidden(ch.Tool, ch.Path, ch.After)
		}
	}
	return text
}

// print shows the count and the first locations. A zero count is shown only
// when always is set.
func (p *places) print(w io.Writer, label string, always bool) {
	if p.total == 0 && !always {
		return
	}
	row(w, label, strconv.Itoa(p.total))
	for _, text := range p.first {
		fmt.Fprintf(w, "    in %s\n", text)
	}
	if more := p.found - len(p.first); more > 0 {
		fmt.Fprintf(w, "    and in %s\n", plural(more, "more place"))
	}
}

// externalRefs finds schemas whose real content lives somewhere else and can
// change while the export stays the same.
func externalRefs(c *catalog.Catalog) places {
	var refs places
	refs.addRefs(c)
	return refs
}

func (p *places) addRefs(c *catalog.Catalog) {
	for _, tool := range c.Tools {
		p.addToolRefs(tool)
	}
}

func (p *places) addToolRefs(tool catalog.Tool) {
	catalog.Walk(tool.Definition, func(path []string, v jsontext.Value) {
		if v.Kind() != '"' || len(path) == 0 {
			return
		}
		key := path[len(path)-1]
		if (key == "$ref" || key == "$dynamicRef") && !strings.HasPrefix(catalog.Text(v), "#") {
			p.add(tool.Name, path, 1)
		}
	})
}

// ExternalRefs warns about schemas whose real content lives somewhere else and
// can change while the export stays the same.
func ExternalRefs(w io.Writer, c *catalog.Catalog) {
	refs := externalRefs(c)
	for _, text := range refs.first {
		fmt.Fprintf(w, "mcpstet: warning: external schema reference in %s; its content is not checked\n", text)
	}
	if more := refs.found - len(refs.first); more > 0 {
		fmt.Fprintf(w, "mcpstet: warning: %s\n", plural(more, "more external schema reference"))
	}
}

// clip shortens a location. The full path is in the review itself.
func clip(s string) string {
	const limit = 200
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	return string([]rune(s)[:limit]) + " ... (shortened)"
}

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

func boolRank(b bool) int {
	if b {
		return 1
	}
	return 0
}
