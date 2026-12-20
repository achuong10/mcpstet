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
)

const (
	// maxPlaces is how many locations to list for one kind of finding.
	maxPlaces = 10
	// maxReviewBytes stops an export that expands into endless output.
	maxReviewBytes = 64 << 20
)

// errTooLong means no person could review the output anyway.
var errTooLong = fmt.Errorf("the review would be larger than %d MiB", maxReviewBytes>>20)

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

// Approval is the review followed by what deserves attention right before a
// decision.
func (c Comparison) Approval() ([]byte, error) {
	return render(func(w io.Writer) {
		c.printReview(w)
		c.printTotals(w)
	})
}

// Inventory lists a whole tool list for a first approval.
func Inventory(server string, c *catalog.Catalog) ([]byte, error) {
	return render(func(w io.Writer) { printInventory(w, server, c) })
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
		if change.After == nil && !c.ExportHasServerResult {
			note = ", not in the export"
		}
		fmt.Fprintf(w, "  %-9s  instructions%s\n", change.Kind, note)
	}
	for tool := range c.byTool() {
		fmt.Fprintf(w, "  %-9s  %s\n", tool[0].toolKind(), Quote(tool[0].Tool))
	}
}

func (c Comparison) printReview(w io.Writer) {
	cells := maxReviewCells
	c.printSummary(w)
	c.printInstructions(w, &cells)
	for tool := range c.byTool() {
		fmt.Fprintf(w, "\n%s tool %s\n", tool[0].toolKind(), Quote(tool[0].Tool))
		slices.SortStableFunc(tool, func(a, b change) int {
			return boolRank(b.ModelText) - boolRank(a.ModelText)
		})
		for _, ch := range tool {
			ch.print(w, &cells)
		}
	}
}

// printInstructions shows the instructions as a tool description is shown.
// cells is what is left for word comparison in this review.
func (c Comparison) printInstructions(w io.Writer, cells *int) {
	change := c.Result.Instructions
	if change == nil {
		return
	}
	fmt.Fprintf(w, "\n%s instructions\n", change.Kind)
	switch {
	case change.Before == nil:
		printLeaves(w, "  +", "", change.After)
	case change.After == nil:
		printLeaves(w, "  -", "", change.Before)
		if !c.ExportHasServerResult {
			fmt.Fprintln(w, "    the export has no initialize or server/discover result; check how it was made")
		}
	default:
		printText(w, catalog.Text(change.Before), catalog.Text(change.After), cells)
	}
}

func (c Comparison) printTotals(w io.Writer) {
	n := c.Result.Counts
	text := 0
	var hidden places
	if change := c.Result.Instructions; change != nil {
		text++
		if change.After != nil {
			hidden.addText("instructions", change.After)
		}
	}
	for _, ch := range c.Result.Changes {
		if ch.ModelText {
			text++
		}
		if ch.After != nil {
			if n := CountHidden(ch.Path.LastToken()); n > 0 && ch.Before == nil {
				hidden.add(ch.Tool, slices.Collect(ch.Path.Tokens()), n)
			}
			hidden.addHidden(ch.Tool, ch.Path, ch.After)
		}
	}
	fmt.Fprintf(w, "\nSummary for %s\n", c.Server)
	fmt.Fprintf(w, "  tools              %d added, %d removed, %d modified, %d unchanged\n", n.Added, n.Removed, n.Modified, n.Unchanged)
	if change := c.Result.Instructions; change != nil {
		fmt.Fprintf(w, "  instructions       %s\n", change.Kind)
	}
	fmt.Fprintf(w, "  text changes       %d\n", text)
	hidden.printHidden(w)
}

func printInventory(w io.Writer, server string, c *catalog.Catalog) {
	fmt.Fprintf(w, "%s: new baseline\n", server)
	var hidden places
	instructions := "none"
	switch {
	case c.Instructions != nil:
		text := catalog.Text(c.Instructions)
		instructions = plural(utf8.RuneCountInString(text), "character")
		fmt.Fprintf(w, "\ninstructions\n")
		printLines(w, " ", "", quoteLines(text))
		hidden.addText("instructions", c.Instructions)
	case !c.HasServerResult:
		instructions = "not in the export, so they will not be checked"
	}
	for _, tool := range c.Tools {
		fmt.Fprintf(w, "\ntool %s\n", Quote(tool.Name))
		printLeaves(w, " ", "", tool.Definition)
		hidden.addHidden(tool.Name, "", tool.Definition)
	}
	fmt.Fprintf(w, "\nSummary for %s\n", server)
	fmt.Fprintf(w, "  tools              %d\n", len(c.Tools))
	fmt.Fprintf(w, "  instructions       %s\n", instructions)
	hidden.printHidden(w)
}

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

// print shows one change. cells is what is left for word comparison in this
// review.
func (c change) print(w io.Writer, cells *int) {
	if c.Path == "" {
		if c.Before != nil {
			printLeaves(w, "-", "", c.Before)
		} else {
			printLeaves(w, "+", "", c.After)
		}
		return
	}
	fmt.Fprintf(w, "  %s  (%s)\n", pathText(c.Path), c.Kind)
	switch {
	case c.Before == nil:
		printLeaves(w, "  +", "", c.After)
	case c.After == nil:
		printLeaves(w, "  -", "", c.Before)
	case c.Before.Kind() == '"' && c.After.Kind() == '"':
		printText(w, catalog.Text(c.Before), catalog.Text(c.After), cells)
	case c.Before.Kind() == '[' && c.After.Kind() == '[':
		printItems(w, catalog.Items(c.Before), catalog.Items(c.After))
	default:
		printLeaves(w, "  -", "", c.Before)
		printLeaves(w, "  +", "", c.After)
	}
}

// printText shows the changed words of a string. Short strings are shown whole.
// The word comparison takes its cells from *cells.
func printText(w io.Writer, before, after string, cells *int) {
	oldRunes, newRunes := utf8.RuneCountInString(before), utf8.RuneCountInString(after)
	fmt.Fprintf(w, "    was %s, now %d\n", plural(oldRunes, "character"), newRunes)
	if isShort(before) && isShort(after) {
		printLines(w, "  -", "", quoteLines(before))
		printLines(w, "  +", "", quoteLines(after))
		return
	}
	old, new := tokens(before), tokens(after)
	groups := hunks(wordEdits(old, new, cells), new)
	for i, group := range groups {
		first, last := group[0], group[len(group)-1]
		fmt.Fprintf(w, "    change %d of %d, at character %d\n", i+1, len(groups), runes(new[:first.newStart])+1)
		limit := 0
		if i > 0 {
			limit = groups[i-1][len(groups[i-1])-1].newEnd
		}
		if text, more := textBefore(new, limit, first.newStart); text != "" {
			printContext(w, text, more, false)
		}
		for j, e := range group {
			if j > 0 {
				printContext(w, strings.Join(new[group[j-1].newEnd:e.newStart], ""), false, false)
			}
			if e.oldStart < e.oldEnd {
				printLines(w, "  -", "", quoteLines(strings.Join(old[e.oldStart:e.oldEnd], "")))
			}
			if e.newStart < e.newEnd {
				printLines(w, "  +", "", quoteLines(strings.Join(new[e.newStart:e.newEnd], "")))
			}
		}
		limit = len(new)
		if i+1 < len(groups) {
			limit = groups[i+1][0].newStart
		}
		if text, more := textAfter(new, last.newEnd, limit); text != "" {
			printContext(w, text, false, more)
		}
	}
}

func isShort(s string) bool {
	return utf8.RuneCountInString(s) <= 100 && len(quoteLines(s)) == 1
}

// printContext shows unchanged text. The dots are outside the quotes.
func printContext(w io.Writer, text string, dotsBefore, dotsAfter bool) {
	lines := quoteLines(text)
	if dotsBefore {
		lines[0] = "... " + lines[0]
	}
	if dotsAfter {
		lines[len(lines)-1] += " ..."
	}
	printLines(w, "   ", "", lines)
}

// printItems compares arrays of different lengths by content.
func printItems(w io.Writer, before, after []jsontext.Value) {
	fmt.Fprintf(w, "    was %s, now %d\n", plural(len(before), "item"), len(after))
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
			printItem(w, sign, i, item)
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
		fmt.Fprintf(w, "    the %d other items are in a different order\n", len(sameAfter))
	}
}

func printItem(w io.Writer, sign string, index int, item jsontext.Value) {
	label := "[" + strconv.Itoa(index) + "]"
	if lines, ok := inline(item); ok {
		printLines(w, sign, label, lines)
		return
	}
	fmt.Fprintf(w, "  %s %s\n", sign, label)
	printLeaves(w, sign+"  ", "", item)
}

// printLeaves lists every value inside v with its path, so nothing in a new or
// removed definition is summarized away.
func printLeaves(w io.Writer, sign string, path jsontext.Pointer, v jsontext.Value) {
	if lines, ok := inline(v); ok {
		label := ""
		if path != "" {
			label = pathText(path)
		}
		printLines(w, sign, label, lines)
		return
	}
	if v.Kind() == '{' {
		for _, m := range catalog.Members(v) {
			printLeaves(w, sign, path.AppendToken(m.Key), m.Value)
		}
		return
	}
	for i, item := range catalog.Items(v) {
		printLeaves(w, sign, path.AppendToken(strconv.Itoa(i)), item)
	}
}

// inline returns the display lines of a value with nothing left to expand:
// scalars, empty containers and lists of short scalars.
func inline(v jsontext.Value) ([]string, bool) {
	switch v.Kind() {
	case '"':
		return quoteLines(catalog.Text(v)), true
	case '{':
		return []string{"{}"}, len(catalog.Members(v)) == 0
	case '[':
		var parts []string
		for _, item := range catalog.Items(v) {
			if k := item.Kind(); k == '{' || k == '[' {
				return nil, false
			}
			lines, _ := inline(item)
			if len(lines) != 1 {
				return nil, false
			}
			parts = append(parts, lines[0])
		}
		return []string{"[" + strings.Join(parts, ", ") + "]"}, true
	}
	return []string{string(v)}, true
}

// printLines prints one labeled value. Several lines go under the label.
func printLines(w io.Writer, sign, label string, lines []string) {
	if label != "" && len(lines) > 1 {
		fmt.Fprintf(w, "  %s %s\n", sign, label)
		sign += "  "
		label = ""
	}
	if label != "" {
		label += "  "
	}
	for _, line := range lines {
		fmt.Fprintf(w, "  %s %s%s\n", sign, label, line)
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
}

func (p *places) add(tool string, path []string, count int) {
	p.note(count, func() string { return clip(Quote(tool)) + " at " + clip(pathText(catalog.Pointer(path))) })
}

// addText counts hidden characters in a string outside any tool.
func (p *places) addText(where string, v jsontext.Value) {
	if count := CountHidden(catalog.Text(v)); count > 0 {
		p.note(count, func() string { return where })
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
		count := 0
		if len(path) > 0 {
			count = CountHidden(path[len(path)-1])
		}
		if v.Kind() == '"' {
			count += CountHidden(catalog.Text(v))
		}
		if count > 0 {
			p.add(tool, slices.Concat(prefix, path), count)
		}
	})
}

func (p *places) printHidden(w io.Writer) {
	fmt.Fprintf(w, "  hidden characters  %d\n", p.total)
	for _, text := range p.first {
		fmt.Fprintf(w, "    in %s\n", text)
	}
	if more := p.found - len(p.first); more > 0 {
		fmt.Fprintf(w, "    and in %s\n", plural(more, "more place"))
	}
}

// ExternalRefs warns about schemas whose real content lives somewhere else and
// can change while the export stays the same.
func ExternalRefs(w io.Writer, c *catalog.Catalog) {
	var refs places
	for _, tool := range c.Tools {
		catalog.Walk(tool.Definition, func(path []string, v jsontext.Value) {
			if v.Kind() != '"' || len(path) == 0 {
				return
			}
			key := path[len(path)-1]
			if (key == "$ref" || key == "$dynamicRef") && !strings.HasPrefix(catalog.Text(v), "#") {
				refs.add(tool.Name, path, 1)
			}
		})
	}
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
