package display

import (
	"cmp"
	"fmt"
	"io"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/achuong10/mcpstet/internal/ability"
	"github.com/achuong10/mcpstet/internal/catalog"
	"github.com/achuong10/mcpstet/internal/diff"
	"github.com/achuong10/mcpstet/internal/risk"
	"github.com/achuong10/mcpstet/internal/words"
)

// Item is one numbered entry of a review.
type Item struct {
	// Title is MCPstet's own name for the item, or "" for a tool.
	Title string
	// Names are the tool, or all removed ones. They are untrusted.
	Names []string
	// State is "new", "changed", "removed", "missing from the export" or "".
	State string
	// Hint is what a new tool says about itself, or "".
	Hint     string
	Lines    []ability.Line
	Findings []Finding
	// Full shows everything, one long line for each value.
	Full []byte

	// group is what the tools of a first review are grouped by, or "" for an
	// item that is listed on its own.
	group ability.Kind
	rank  int
	// hidden counts hidden characters, and refs schemas that are elsewhere.
	hidden, refs int
}

// Ranks of what is not a line, see [ability.Kind.Rank].
const (
	rankHigh       = 1
	rankLoadsTools = 3
	rankNotice     = 8
	rankLast       = 11
)

func (f Finding) rank() int {
	switch {
	case f.High:
		return rankHigh
	case f.Rule == ruleLoadsTools:
		return rankLoadsTools
	case f.Rule == rulePermissionHint:
		return ability.WeakerHint.Rank()
	}
	return rankNotice
}

// High reports whether the reader has to open the item before approving.
func (it Item) High() bool {
	return slices.ContainsFunc(it.Findings, func(f Finding) bool { return f.High })
}

// NewReview describes list for a person who decides about it. approved is what
// was approved before, or nil for a first review.
func NewReview(server string, approved, list *catalog.Catalog, notes ...Note) (Review, error) {
	r := Review{Server: server, First: approved == nil, Notes: notes}
	b := builder{first: r.First, budget: new(words.Budget)}
	_, err := render(func(w io.Writer) {
		b.screen = w.(*screen)
		b.add(cmp.Or(approved, &catalog.Catalog{}), list)
	})
	if err != nil {
		return Review{}, err
	}
	r.Counts = b.counts
	r.Items = b.items
	// Items on their own come first. Within a rank, the instructions were added
	// first, then the tools by name, then the removed ones.
	slices.SortStableFunc(r.Items, func(a, b Item) int {
		return cmp.Or(boolRank(a.group != "")-boolRank(b.group != ""), a.rank-b.rank, strings.Compare(string(a.group), string(b.group)))
	})
	return r, nil
}

// builder makes the items of one review, under one limit for all their text.
type builder struct {
	*screen
	first  bool
	budget *words.Budget
	counts diff.Counts
	items  []Item
}

func (b *builder) add(approved, list *catalog.Catalog) {
	c := Comparison{Result: diff.Compare(approved, list), Candidate: list}
	b.counts = c.Result.Counts
	b.instructions(c)

	before, after := byName(approved.Tools), byName(list.Tools)
	gone := Item{Title: "gone", rank: rankLast}
	approvedTool := func(name string) *catalog.Tool {
		if was, ok := before[name]; ok {
			return &was
		}
		return nil
	}
	tools := slices.Collect(c.byTool())
	found := make([][]risk.Finding, len(tools))
	sideBySide(len(tools), func(i int) {
		name := tools[i][0].Tool
		if t, ok := after[name]; ok {
			found[i] = risk.Tool(t, approvedTool(name))
		}
	})
	for i, changes := range tools {
		name := changes[0].Tool
		if t, ok := after[name]; ok {
			b.tool(t, approvedTool(name), changes, found[i])
			continue
		}
		// They are printed together, after the others.
		gone.Names = append(gone.Names, name)
	}
	if len(gone.Names) == 0 {
		return
	}
	start := b.Len()
	for _, name := range gone.Names {
		fmt.Fprintf(b, "  %s\n", Quote(name))
		b.printer().tool("-", before[name].Definition)
	}
	gone.Full = b.since(start)
	b.items = append(b.items, gone)
}

// sideBySide calls f with every number below n, on all processors. The search
// for risks takes most of the time of a long review.
func sideBySide(n int, f func(i int)) {
	var next atomic.Int64
	var all sync.WaitGroup
	for range min(n, runtime.GOMAXPROCS(0)) {
		all.Go(func() {
			for i := int(next.Add(1)) - 1; i < n; i = int(next.Add(1)) - 1 {
				f(i)
			}
		})
	}
	all.Wait()
}

func byName(tools []catalog.Tool) map[string]catalog.Tool {
	m := make(map[string]catalog.Tool, len(tools))
	for _, t := range tools {
		m[t.Name] = t
	}
	return m
}

// printer leaves the rows to breakRows, which knows the width. A value goes
// under its label when both would not fit in 80 columns.
func (b *builder) printer() printer { return printer{b.screen, 0, 72} }

// since returns what was printed from start on.
func (b *builder) since(start int) []byte {
	return slices.Clone(b.Bytes()[start:])
}

func (b *builder) instructions(c Comparison) {
	change := c.Result.Instructions
	if change == nil {
		return
	}
	found := risk.Instructions(change.After, change.Before)
	it := Item{
		Title:    labelInstructions,
		Lines:    ability.Instructions(change.After, change.Before, found, b.budget),
		Findings: FromRisk(found),
	}
	switch {
	case change.Before == nil:
		it.State = "new"
	case change.After != nil:
		it.State = "changed"
	case c.instructionsNotInExport():
		it.State = "missing from the export"
	default:
		it.State = "removed"
	}
	hidden := places{bare: true}
	if change.After != nil {
		hidden.addText("the text", change.After)
	}
	b.finish(it, hidden, places{}, func(p printer) { c.printInstructionsText(p, b.budget) })
}

func (b *builder) tool(t catalog.Tool, old *catalog.Tool, changes []change, found []risk.Finding) {
	it := Item{Names: []string{t.Name}, State: "changed"}
	if old == nil {
		it.State = "new"
	}
	for _, l := range ability.Tool(t, old, found, b.budget) {
		switch l.Kind {
		case ability.MayDelete, ability.NotRuledOut, ability.OnlyAdds, ability.OnlyReads:
			it.Hint, it.group, it.rank = l.What, l.Kind, l.Kind.Rank()
			continue
		case ability.Text:
			if b.first {
				// Every tool has one, so it says nothing here.
				continue
			}
		}
		it.Lines = append(it.Lines, l)
	}
	if risk.LoadsTools(t) && (old == nil || !risk.LoadsTools(*old)) {
		found = append(found, risk.Finding{Rule: ruleLoadsTools, Tool: t.Name})
	}
	it.Findings = FromRisk(found)
	if !b.first || len(found) > 0 {
		it.group = ""
	}
	hidden, refs := places{bare: true}, places{bare: true}
	refs.addToolRefs(t)
	if old == nil {
		hidden.addHidden(t.Name, "", t.Definition)
	} else {
		plain := make([]diff.Change, len(changes))
		for i, ch := range changes {
			plain[i] = ch.Change
		}
		hidden.addChanges(plain)
	}
	b.finish(it, hidden, refs, func(p printer) {
		if b.first {
			p.tool(" ", t.Definition)
			return
		}
		textFirst(changes)
		for _, ch := range changes {
			ch.print(p, b.budget)
		}
	})
}

// finish ranks an item and prints it in full: first what needs attention, then
// what print shows.
func (b *builder) finish(it Item, hidden, refs places, print func(printer)) {
	slices.SortStableFunc(it.Findings, func(a, b Finding) int { return a.rank() - b.rank() })
	if it.rank == 0 {
		it.rank = rankLast
	}
	for _, f := range it.Findings {
		it.rank = min(it.rank, f.rank())
	}
	for _, l := range it.Lines {
		it.rank = min(it.rank, l.Kind.Rank())
	}
	it.hidden, it.refs = hidden.total, refs.total

	start := b.Len()
	p := b.printer()
	for _, f := range it.Findings {
		fmt.Fprintf(p, "  %s%s\n", f.level(), f.What)
		if f.Match == "" {
			continue
		}
		label := ""
		if f.Path != "" {
			label = "at " + pathText(f.Path)
		}
		p.lines("   ", label, quoteLines(f.Match, p.wrap))
	}
	for _, s := range []struct {
		label string
		found places
	}{{noteHidden, hidden}, {noteRefs, refs}} {
		if s.found.total == 0 {
			continue
		}
		fmt.Fprintf(p, "  %s: %d\n", s.label, s.found.total)
		for _, where := range s.found.first {
			fmt.Fprintf(p, "      in %s\n", where)
		}
		if more := s.found.found - len(s.found.first); more > 0 {
			fmt.Fprintf(p, "      and in %s\n", plural(more, "more place"))
		}
	}
	if b.Len() > start {
		fmt.Fprintln(p)
	}
	print(p)
	it.Full = b.since(start)
	b.items = append(b.items, it)
}

// level is how a finding starts in a review.
func (f Finding) level() string {
	if f.High {
		return startDanger
	}
	return startNotice
}
