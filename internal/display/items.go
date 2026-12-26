package display

import (
	"cmp"
	"crypto/sha256"
	"encoding/json/jsontext"
	"fmt"
	"io"
	"iter"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/alx-chuong/mcpstet/internal/ability"
	"github.com/alx-chuong/mcpstet/internal/catalog"
	"github.com/alx-chuong/mcpstet/internal/diff"
	"github.com/alx-chuong/mcpstet/internal/reviewer"
	"github.com/alx-chuong/mcpstet/internal/risk"
	"github.com/alx-chuong/mcpstet/internal/words"
)

// Item is one numbered entry of a review.
type Item struct {
	// Title is MCPstet's own name for the item, or "" for a tool.
	Title string
	// Names are the tool, or all removed ones. They are untrusted.
	Names []string
	// Via is the tool whose results hold this one, and Behind the server behind
	// it, if any. They are untrusted.
	Via, Behind string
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
	// twin is the same number, above 0, for all tools with exactly the same
	// change. They stand next to each other and share one title.
	twin int
	// claims is what a new tool says about itself, or "".
	claims ability.Kind
	// named is set for a new tool that does not say whether it can delete, and
	// whose name says that it does. first is set in a first review, where that
	// is counted and raises no level.
	named, first bool
	// frozen is set if the guard keeps it from being used until a person decides.
	frozen bool
	// hidden counts hidden characters, and refs schemas that are elsewhere.
	hidden, refs int
	// opinion is what the AI check said, or nil, and decides that it may let
	// texts through.
	opinion *reviewer.Answer
	decides bool
	// source is what [Review.Cards] makes a card from.
	source source
}

// Ranks of what is not a line, see [ability.Kind.Rank].
const (
	rankHigh       = 1
	rankStart      = 2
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

// every returns all lines, also those that one line only counts.
func (it Item) every() iter.Seq[ability.Line] {
	return func(yield func(ability.Line) bool) {
		for _, l := range it.Lines {
			if l.Others == nil && !yield(l) {
				return
			}
			for _, other := range l.Others {
				if !yield(other) {
					return
				}
			}
		}
	}
}

// Kinds are what the lines of the item are about, each one once. What a new
// tool says about itself comes first.
func (it Item) Kinds() []ability.Kind {
	var kinds []ability.Kind
	if it.claims != "" {
		kinds = append(kinds, it.claims)
	}
	for l := range it.every() {
		if !slices.Contains(kinds, l.Kind) {
			kinds = append(kinds, l.Kind)
		}
	}
	return kinds
}

// Versions are the approved and the new content of the item, as the server sent
// it. Either is nil if there is none.
func (it Item) Versions() (approved, now jsontext.Value) {
	return it.source.before, it.source.after
}

// saysDeleting reports whether an approved tool newly says that it can delete.
func (it Item) saysDeleting() bool {
	if it.Title != "" || it.source.before == nil || it.source.after == nil {
		return false
	}
	before, _ := ability.Says(it.source.before)
	after, _ := ability.Says(it.source.after)
	return after == ability.MayDelete && before != after
}

// Frozen reports whether the item cannot be used until a person decides.
func (it Item) Frozen() bool { return it.frozen }

// Subject is what a person decides about in one review.
type Subject struct {
	Server string
	// Approved is what was approved before, or nil for a first review.
	Approved, List *catalog.Catalog
	// Start is how the server starts, or nil in a review that starts nothing.
	// With it, a changed tool that loads others always gets a finding, and else
	// only if it did not do so before.
	Start *Start
	// Results are the definitions found in results, in order.
	Results []Definition
	Notes   []Note
	// Held means that the guard holds these changes, so the dangerous ones are
	// frozen.
	Held bool
	// Opinions are what the AI check said about these texts, and NoOpinion why
	// it said nothing about one of them, or "".
	Opinions  map[reviewer.Key]reviewer.Answer
	NoOpinion string
	// Decides means that the AI check may let texts through, so that what it
	// says is not called an opinion.
	Decides bool
}

// Titles of the items that are not about one tool.
const (
	TitleInstructions = "instructions"
	TitleStart        = "how it starts"
	TitleGone         = "gone"
)

// Definition is a tool that another tool returned in its results.
type Definition struct {
	Via string
	// Server is the server behind that has it, or "".
	Server string
	// Content is the definition, and Approved the approved one or nil.
	Content, Approved jsontext.Value
}

// NewReview is the review of a list on its own.
func NewReview(server string, approved, list *catalog.Catalog, notes ...Note) (Review, error) {
	return Subject{Server: server, Approved: approved, List: list, Notes: notes}.Review()
}

// Review describes everything that is new for the person who decides about it.
func (s Subject) Review() (Review, error) {
	r := Review{Server: s.Server, First: s.Approved == nil, Notes: s.Notes, Version: s.List.Version}
	if s.Approved != nil {
		r.Approved = s.Approved.Version
	}
	results, err := inResults(s.Results)
	if err != nil {
		return Review{}, err
	}
	b := builder{first: r.First, allLoaders: s.Start != nil, held: s.Held, said: s.Opinions, decides: s.Decides, budget: new(words.Budget)}
	_, err = render(func(w io.Writer) {
		b.screen = w.(*screen)
		if s.Start != nil {
			b.start(*s.Start)
		}
		b.add(cmp.Or(s.Approved, &catalog.Catalog{}), s.List, results)
	})
	if err != nil {
		return Review{}, err
	}
	r.Counts = b.counts
	r.Items = b.items
	if slices.ContainsFunc(r.Items, func(it Item) bool { _, read := it.key(); return read && it.opinion == nil }) {
		r.NoOpinion = s.NoOpinion
	}
	for _, t := range results {
		if t.old == nil {
			r.Results.Added++
		} else {
			r.Results.Modified++
		}
	}
	// Items on their own come first. Within a rank, the instructions were added
	// first, then the tools by name, those from results, and the removed ones.
	// Tools with the same change stand where the first of them does.
	places := findTwins(r.Items)
	order := make([]int, len(r.Items))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(i, j int) int {
		a, b := r.Items[i], r.Items[j]
		return cmp.Or(boolRank(a.group != "")-boolRank(b.group != ""), a.rank-b.rank, strings.Compare(string(a.group), string(b.group)), places[i]-places[j])
	})
	sorted := make([]Item, len(order))
	for k, i := range order {
		sorted[k] = r.Items[i]
	}
	r.Items = sorted
	return r, nil
}

// findTwins marks the changed tools that have exactly the same change, and
// returns the place of every item: its own, or that of its first twin. A tool
// with a high finding about its text always stands alone, and so does one from a result.
func findTwins(items []Item) []int {
	places := make([]int, len(items))
	first := map[[sha256.Size]byte]int{}
	for i := range items {
		places[i] = i
		it := &items[i]
		alone := func(f Finding) bool { return f.High && f.Rule != rulePermissionHint }
		if it.Title != "" || it.State != "changed" || it.Via != "" || slices.ContainsFunc(it.Findings, alone) {
			continue
		}
		key := it.sameness()
		k, found := first[key]
		if !found {
			first[key] = i
			continue
		}
		places[i] = k
		items[k].twin, it.twin = k+1, k+1
	}
	return places
}

// sameness is equal for two tools if a review shows the same for both, in the
// overview and in full, apart from their names.
func (it *Item) sameness() [sha256.Size]byte {
	h := sha256.New()
	fmt.Fprintf(h, "%q %q %d %d", it.Hint, it.Full, it.hidden, it.refs)
	for _, l := range it.Lines {
		l.Tool = ""
		fmt.Fprintf(h, " %#v", l)
	}
	for _, f := range it.Findings {
		fmt.Fprintf(h, " %#v", f)
	}
	return [sha256.Size]byte(h.Sum(nil))
}

// builder makes the items of one review, under one limit for all their text.
type builder struct {
	*screen
	first bool
	// allLoaders points out every tool that loads others.
	allLoaders bool
	// held means that what can be dangerous is frozen.
	held bool
	said map[reviewer.Key]reviewer.Answer
	// decides is [Subject.Decides].
	decides bool
	budget  *words.Budget
	counts  diff.Counts
	items   []Item
}

// toolChange is one new or changed tool.
type toolChange struct {
	tool    catalog.Tool
	old     *catalog.Tool
	changes []change
	found   []risk.Finding
	// via and behind say where it was found, if it was in a result.
	via, behind string
}

// inResults compares each definition with its approved version.
func inResults(list []Definition) ([]toolChange, error) {
	var out []toolChange
	for _, d := range list {
		t := toolChange{via: d.Via, behind: d.Server}
		after, err := catalog.New([]jsontext.Value{d.Content})
		if err != nil {
			return nil, err
		}
		t.tool = after.Tools[0]
		before := &catalog.Catalog{}
		if d.Approved != nil {
			if before, err = catalog.New([]jsontext.Value{d.Approved}); err != nil {
				return nil, err
			}
			t.old = &before.Tools[0]
		}
		for changes := range (Comparison{Result: diff.Compare(before, after)}).byTool() {
			t.changes = append(t.changes, changes...)
		}
		out = append(out, t)
	}
	return out, nil
}

func (b *builder) add(approved, list *catalog.Catalog, results []toolChange) {
	c := Comparison{Result: diff.Compare(approved, list), Candidate: list}
	b.counts = c.Result.Counts
	b.instructions(c)

	before, after := byName(approved.Tools), byName(list.Tools)
	gone := Item{Title: TitleGone, rank: rankLast}
	var tools []toolChange
	for changes := range c.byTool() {
		name := changes[0].Tool
		now, ok := after[name]
		if !ok {
			// They are printed together, after the others.
			gone.Names = append(gone.Names, name)
			continue
		}
		t := toolChange{tool: now, changes: changes}
		if was, ok := before[name]; ok {
			t.old = &was
		}
		tools = append(tools, t)
	}
	tools = append(tools, results...)
	sideBySide(len(tools), func(i int) { tools[i].found = risk.Tool(tools[i].tool, tools[i].old) })
	for _, t := range tools {
		b.tool(t)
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
		source:   source{before: change.Before, after: change.After, found: found},
		Title:    TitleInstructions,
		Lines:    ability.Instructions(change.After, change.Before, found, b.budget),
		Findings: FromRisk(found),
		frozen:   b.held && risk.Freezes(found),
	}
	if notEnglish(it.Lines) {
		it.Findings = append(it.Findings, Finding{Rule: ruleNotEnglish, What: risk.Meaning(ruleNotEnglish)})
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

func (b *builder) tool(c toolChange) {
	t, old, changes, found := c.tool, c.old, c.changes, c.found
	it := Item{Names: []string{t.Name}, Via: c.via, Behind: c.behind, State: "changed", source: source{after: t.Definition, found: found}}
	// The guard refuses what differs in a result in another way.
	it.frozen = b.held && c.via == "" && risk.Freezes(found)
	if old == nil {
		it.State = "new"
	} else {
		it.source.before = old.Definition
	}
	lines := ability.Tool(t, old, found, b.budget)
	for _, l := range lines {
		switch l.Kind {
		case ability.MayDelete, ability.NotRuledOut, ability.OnlyAdds, ability.OnlyReads:
			it.Hint, it.claims, it.group, it.rank = l.What, l.Kind, l.Kind, l.Kind.Rank()
			continue
		case ability.Text:
			if b.first {
				// Every tool has one, so it says nothing here.
				continue
			}
		}
		it.Lines = append(it.Lines, l)
	}
	if risk.LoadsTools(t) && (b.allLoaders || old == nil || !risk.LoadsTools(*old)) {
		found = append(found, risk.Finding{Rule: ruleLoadsTools, Tool: t.Name})
	}
	it.Findings = FromRisk(found)
	for i, f := range it.Findings {
		// It is as dangerous as a high one where it freezes the tool.
		it.Findings[i].High = f.High || it.frozen && f.Rule == rulePermissionHint
	}
	if notEnglish(lines) {
		it.Findings = append(it.Findings, Finding{Rule: ruleNotEnglish, What: risk.Meaning(ruleNotEnglish)})
	}
	if rule := nameRule(t, old); rule != "" {
		it.Findings = append(it.Findings, Finding{Rule: rule, What: risk.Meaning(rule)})
	}
	it.first = b.first
	if it.named = it.claims == ability.NotRuledOut && ability.NamedForDeleting(t.Name); it.named {
		it.Hint += ", and is named for deleting"
	}
	if !b.first || len(it.Findings) > 0 || it.named {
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
	if key, read := it.key(); read {
		if a, ok := b.said[key]; ok {
			it.opinion, it.decides = &a, b.decides
			if a.Raises() {
				it.rank = min(it.rank, rankNotice)
			}
		}
	}

	start := b.Len()
	p := b.printer()
	it.printOpinion(p)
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
