package display

import (
	"bytes"
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/alx-chuong/mcpstet/internal/ability"
	"github.com/alx-chuong/mcpstet/internal/diff"
)

// Review is what a reader decides about: a first screen that says what is new,
// and every item in full behind it. All rows that it returns fit the width.
type Review struct {
	Server string
	// First means that nothing was approved before.
	First  bool
	Items  []Item // by rank
	Notes  []Note
	Counts diff.Counts
	// Results counts the tools found in results.
	Results diff.Counts
	// Version is what the server says its version is, and Approved the one that
	// was approved. Both have the form of [catalog.AllowedVersion], or are "".
	Version, Approved string
	// NoOpinion says why the AI check did not read one of the items, or is "".
	NoOpinion string
	// Color adds terminal colors.
	Color bool
}

// Note is one entry under the items: a label, tools if it is about some, and
// fixed text. The names of the tools are untrusted.
type Note struct {
	Label string
	Tools []string
	Text  string
	// Detail leaves it out of the summary, because it only helps later.
	Detail bool
}

// FrozenNote is for a server with a change that can be dangerous.
func FrozenNote(server string) Note {
	return Note{Detail: true, Text: "Frozen until you approve. To read a fixed server again: mcpstet guard on " + server}
}

// NoteCandidate is the label of the digest of the list under review.
const NoteCandidate = "Candidate"

// Labels of the notes that Overview writes itself.
const (
	noteHidden = "Hidden characters"
	noteRefs   = "External references"
	noteOpened = "Not opened yet"
)

// How findings start. No other row of a review starts like this.
const (
	startDanger = "DANGER: "
	startNotice = "notice: "
)

const (
	// maxWidth is the widest row of an overview, and maxFullWidth of an item
	// in full.
	maxWidth     = 100
	maxFullWidth = 80
	// Smaller screens get the overview in full, to be paged.
	minWidth, minHeight = 60, 20
	// MinColumns is the width that rows are made for on any smaller screen.
	MinColumns = 20
	// maxItemLines is how many lines of an item the overview shows before all
	// others have theirs.
	maxItemLines = 6
	// maxBlanks is how many blank rows an overview has.
	maxBlanks = 4
	// itemIndent is where the lines of an item start.
	itemIndent = 6
)

// clampWidth returns the width to use. An unknown one counts as 80 columns. The
// last column stays free, since some consoles start a new row once it is used.
func clampWidth(width, most int) int {
	if width <= 0 {
		width = 80
	}
	return max(min(width-1, most), MinColumns)
}

// ApproveWord is what the reader types to approve. A server that is named like
// a command needs more than its name.
func (r Review) ApproveWord() string {
	switch strings.ToLower(r.Server) {
	case "more", "list", "all", "q", "n", "no":
		return "approve " + r.Server
	}
	if strings.Trim(r.Server, "0123456789") == "" {
		return "approve " + r.Server
	}
	return r.Server
}

// Question is what the reader answers under an overview.
func (r Review) Question() string { return "Type " + r.ApproveWord() + " to approve this list: " }

// QuestionRows is how many rows the question takes, with room for the cursor.
func (r Review) QuestionRows(width int) int {
	if width <= 0 {
		return 1
	}
	return columns(r.Question())/width + 1
}

// Unread lists the items that have to be opened and were not.
func (r Review) Unread(opened []bool) []int {
	return r.which(func(i int) bool { return r.Items[i].High() && !opened[i] })
}

func (r Review) which(match func(i int) bool) []int {
	var found []int
	for i := range r.Items {
		if match(i) {
			found = append(found, i)
		}
	}
	return found
}

// Numbers writes items as the reader sees them, such as "[1] [5]", and ends in
// "+<n>" after the first few.
func Numbers(items []int) string {
	const most = 8
	f := newFlow(maxWidth, 0)
	f.numbers(items[:min(len(items), most)], "")
	f.row.WriteString(missing(len(items) - min(len(items), most)))
	return strings.Join(f.done(), " ")
}

// number is how an item is called.
func number(i int) string { return "[" + strconv.Itoa(i+1) + "]" }

// numbers adds as many items as fit in the row together with after, and "+<n>"
// for the rest.
func (f *flow) numbers(items []int, after string) {
	for k, i := range items {
		left := len(items) - k - 1
		if f.room(1) < columns(number(i))+columns(missing(left))+columns(after) {
			f.put(strings.TrimSpace(missing(left+1))+after, 1)
			return
		}
		if left == 0 {
			f.put(number(i)+after, 1)
			return
		}
		f.put(number(i), 1)
	}
}

// Overview draws page 0, 1, ... of the first screen without the question, and
// reports whether there is another one. opened has one entry for each item. On
// a small screen, and if the size is unknown, it returns everything at once.
func (r Review) Overview(width, height, page int, opened []bool) (screen []byte, more bool) {
	everything := width < minWidth || height < minHeight
	o := overview{Review: r, width: clampWidth(width, maxWidth), opened: opened}
	groups := o.groups()
	o.blocks = r.blocks()
	listed := len(o.blocks)

	heading, findings, notes := o.heading(), o.findings(), o.notes()
	draw := func(paged bool) ([]byte, bool) {
		// A page needs room for its tallest title and the row that says what
		// follows.
		least, cut := 5, false
		for b := range listed {
			least = max(least, len(o.title(b, o.entries(b)))+1)
			cut = cut || o.leavesNamesOut(b)
		}
		help := o.help(paged, len(groups) > 0 || cut)
		space := height - len(heading) - len(findings) - len(notes) - len(help) - r.QuestionRows(o.width)
		blanks := 0
		if everything || space-maxBlanks >= least {
			blanks = maxBlanks
		}
		end := groups
		if len(groups) > 0 && listed > 0 {
			end = slices.Concat([]line{{}}, groups)
		}
		if !everything && !paged {
			// Titles are worth more than blank rows.
			for titles := o.titles(0, listed, space) + len(end); max(space-blanks, 2) < titles; blanks-- {
				if blanks == 0 {
					return nil, true
				}
			}
		}
		room := func() int { return max(space-blanks, 2) }

		on := pageOf{0, listed, true}
		if paged {
			on = o.page(page, listed, len(end), room())
		}
		if on.start == on.end {
			end = groups
		}
		if !on.last {
			// The groups alone can be on the next page.
			shown := 0
			if on.end > 0 {
				shown = o.blocks[on.end-1].end
			}
			end = []line{{text: plural(len(r.Items)-shown, "more item") + ". Type more to see them."}}
		}
		items, all := o.items(on.start, on.end, room()-len(end), everything)
		if !all && !everything {
			// So are texts, if all of them fit then.
			for was := blanks; blanks > 0; {
				blanks--
				if more, all := o.items(on.start, on.end, room()-len(end), false); all {
					items, was = more, blanks
					break
				}
				if blanks == 0 {
					blanks = was
					break
				}
			}
		}
		// The last ones to go stand around the items.
		blank := func(n int) []line {
			if blanks < n {
				return nil
			}
			return []line{{}}
		}
		return o.join(heading, blank(3), findings, blank(1), items, end, blank(2), notes, blank(4), help), !on.last
	}
	// Every name is there if there is room. Else tools with the same change get
	// fewer rows for their names, so that the whole list stays on one screen,
	// and so that the names leave room for the change itself.
	o.nameRows = maxRow
	if everything {
		return draw(false)
	}
	for o.nameRows = o.mostNameRows(height); o.nameRows > 0; o.nameRows-- {
		o.bare = false
		if screen, more = draw(false); screen != nil && (!o.bare || o.nameRows == 1) {
			return screen, more
		}
	}
	o.nameRows = 1
	return draw(true)
}

// block is a part of the list with one title: one item, or all tools with the
// same change.
type block struct{ start, end int }

// blocks returns those of all items that are not in a group.
func (r Review) blocks() []block {
	var out []block
	for i, it := range r.Items {
		switch {
		case it.group != "":
			return out
		case it.twin > 0 && i > 0 && r.Items[i-1].twin == it.twin:
			out[len(out)-1].end++
		default:
			out = append(out, block{i, i + 1})
		}
	}
	return out
}

// mostNameRows is how many rows the names of one block take, up to most.
func (o overview) mostNameRows(most int) int {
	o.nameRows = most
	rows := 1
	for b, at := range o.blocks {
		if at.end-at.start > 1 {
			rows = max(rows, len(o.title(b, 0))-1)
		}
	}
	return min(rows, most)
}

// line is one row of a review.
type line struct{ text, style string }

func styled(style string, rows []string) []line {
	out := make([]line, len(rows))
	for i, text := range rows {
		out[i] = line{text, style}
	}
	return out
}

func (r Review) join(blocks ...[]line) []byte {
	var out bytes.Buffer
	for _, block := range blocks {
		for _, l := range block {
			if r.Color && l.style != "" {
				out.WriteString(l.style + l.text + styleReset + "\n")
			} else {
				out.WriteString(l.text + "\n")
			}
		}
	}
	return out.Bytes()
}

// overview draws one screen.
type overview struct {
	Review
	width  int
	opened []bool
	blocks []block
	// nameRows is how many rows the names of one block may take.
	nameRows int
	// bare is set if tools with the same change got too few lines for it.
	bare bool
}

func (o overview) heading() []line {
	f := newFlow(o.width, 0)
	f.put(o.Server+":", 0)
	f.words(o.CountText(), 1)
	return styled(styleBold, f.done())
}

// CountText says how many tools are new, changed, gone and the same.
func (r Review) CountText() string {
	if r.First {
		return "first review, " + plural(r.Counts.Added, "tool")
	}
	text := counted(r.Counts)
	if found := counted(r.Results); found != "" {
		if text != "" {
			text += "; "
		}
		text += found + " in its results"
	}
	return cmp.Or(text, "no tools")
}

// counted lists the counts that are not zero.
func counted(n diff.Counts) string {
	var parts []string
	for _, c := range []struct {
		n    int
		what string
	}{{n.Modified, "changed"}, {n.Added, "new"}, {n.Removed, "gone"}, {n.Unchanged, "the same"}} {
		if c.n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", c.n, c.what))
		}
	}
	return strings.Join(parts, ", ")
}

// findings says what the rules found, and then which items the AI check warns
// about.
func (o overview) findings() []line {
	out := o.rulesFound()
	if raised := o.which(func(i int) bool { return o.Items[i].raised() }); len(raised) > 0 {
		f := newFlow(o.width, 0)
		f.words("AI opinion: look at", 0)
		f.numbers(raised, ".")
		out = append(out, styled(styleYellow, f.done())...)
	}
	return out
}

// rulesFound is the row that says what the rules found. It never says "safe",
// since they only know some patterns.
func (o overview) rulesFound() []line {
	high, others := 0, 0
	for _, it := range o.Items {
		for _, f := range it.Findings {
			if f.High {
				high++
			} else {
				others++
			}
		}
	}
	f := newFlow(o.width, 0)
	switch {
	case high > 0:
		f.words(startDanger+plural(high, "finding"), 0)
		if unread := o.Unread(o.opened); len(unread) > 0 {
			f.row.WriteString(".")
			f.used++
			const open, after = "Open", " before you approve."
			// Only a title may start with a number, so both words move to the
			// next row if there is no room for one number between them.
			if f.room(1) < len(open)+1+columns(number(unread[0]))+columns(missing(len(unread)-1))+len(after) {
				f.next()
			}
			f.words(open, 1)
			f.numbers(unread, after)
		} else {
			f.row.WriteString(",")
			f.used++
			f.words("in", 1)
			f.numbers(o.which(func(i int) bool { return o.Items[i].High() }), ".")
		}
		return styled(styleRed, f.done())
	case others > 0:
		f.words(fmt.Sprintf("Notices: %d, in", others), 0)
		f.numbers(o.which(func(i int) bool { return len(o.Items[i].Findings) > 0 }), "")
		return styled(styleYellow, f.done())
	}
	f.words("No known risks found.", 0)
	return styled("", f.done())
}

func (o overview) notes() []line {
	var out []line
	count := func(label string, of func(Item) int) {
		total := 0
		for _, it := range o.Items {
			total += of(it)
		}
		if total == 0 {
			return
		}
		f := newFlow(o.width, 0)
		f.words(fmt.Sprintf("%s: %d, in", label, total), 0)
		f.numbers(o.which(func(i int) bool { return of(o.Items[i]) > 0 }), "")
		out = append(out, styled(styleYellow, f.done())...)
	}
	count(noteHidden, func(it Item) int { return it.hidden })
	count(noteRefs, func(it Item) int { return it.refs })
	for _, n := range o.Notes {
		out = append(out, n.rows(o.width)...)
	}
	unopened := 0
	for _, was := range o.opened {
		if !was {
			unopened++
		}
	}
	return append(out, line{text: fmt.Sprintf("%s: %d of %d", noteOpened, unopened, len(o.Items))})
}

func (n Note) rows(width int) []line {
	f := newFlow(width, itemIndent)
	if n.Label != "" {
		f.words(n.Label+":", 0)
	}
	if n.Label == NoteCandidate {
		// On its own, so it can be compared with the one in CI.
		f.next()
	}
	f.names(n.Tools, 1, nil)
	f.words(n.Text, 1)
	return styled("", f.done())
}

func (o overview) help(paged, groups bool) []line {
	text := "Type a number to read an item in full, "
	if paged {
		text += "more for the next page, "
	}
	if paged || groups {
		text += "list for all names, "
	}
	f := newFlow(o.width, 0)
	f.words(text+"all for everything, q to stop.", 0)
	return styled(styleDim, f.done())
}

// pageOf is the part of the blocks on one page. The last page also has
// the groups.
type pageOf struct {
	start, end int
	last       bool
}

// titles counts the rows of the titles of the blocks from start to end, and
// stops counting above most.
func (o overview) titles(start, end, most int) int {
	rows := 0
	for b := start; b < end && rows <= most; b++ {
		rows += len(o.title(b, o.entries(b)))
	}
	return rows
}

// page finds page n, or the last one if there are not that many. Every block
// gets at least its title, and every page at least one block.
func (o overview) page(n, listed, groups, space int) pageOf {
	start := 0
	for ; ; n-- {
		if o.titles(start, listed, space)+groups <= space || start == listed {
			return pageOf{start, listed, true}
		}
		end, used := start, 0
		for end < listed {
			// The last row says how many more there are.
			used += len(o.title(end, o.entries(end)))
			if used > space-1 && end > start {
				break
			}
			end++
		}
		if n <= 0 {
			return pageOf{start, end, false}
		}
		start = end
	}
}

// drawn is a block with the lines that it shows so far.
type drawn struct {
	list []entry
	rows [][]line // of each entry
	// whole says for each entry that more rows would show no more of it.
	whole []bool
	shown int
	high  bool
}

// items draws the blocks from start to end in at most space rows: every title,
// then the lines of dangerous items, and then a line for each of the others in
// turn, as long as there is room. What is left goes to texts that are cut and
// to the lines of long items. all reports whether nothing is missing.
func (o *overview) items(start, end, space int, everything bool) (out []line, all bool) {
	blocks := make([]drawn, end-start)
	for k := range blocks {
		d := &blocks[k]
		first := o.blocks[start+k].start
		d.list, d.high = o.list(first), o.Items[first].High()
		for _, e := range d.list {
			rows, whole := o.drawEntry(e, 1)
			d.rows, d.whole = append(d.rows, rows), append(d.whole, whole)
		}
		if everything {
			d.shown = len(d.list)
			for _, rows := range d.rows {
				space -= len(rows)
			}
		}
		space -= len(o.title(start+k, len(d.list)-d.shown))
	}
	// add shows one more line of a block if it fits.
	add := func(k, most int) bool {
		d := &blocks[k]
		if d.shown == len(d.list) || d.shown == most {
			return false
		}
		left := len(d.list) - d.shown
		// The title gets shorter when it no longer says that lines are left.
		cost := len(d.rows[d.shown]) + len(o.title(start+k, left-1)) - len(o.title(start+k, left))
		if cost > space {
			return false
		}
		space -= cost
		d.shown++
		return true
	}
	// longer gives the space that is left to texts that are cut, but only to
	// those that then show everything if onlyWhole is set.
	longer := func(high, onlyWhole bool) {
		for k := range blocks {
			d := &blocks[k]
			for n := 0; d.high == high && n < d.shown && space > 0; n++ {
				if d.whole[n] {
					continue
				}
				rows, whole := o.drawEntry(d.list[n], len(d.rows[n])+space)
				if cost := len(rows) - len(d.rows[n]); cost <= space && (whole || !onlyWhole && cost > 0) {
					space -= cost
					d.rows[n], d.whole[n] = rows, whole
				}
			}
		}
	}
	if everything {
		longer(true, false)
		longer(false, true)
		longer(false, false)
	} else {
		for k := range blocks {
			for blocks[k].high && add(k, maxItemLines) {
			}
		}
		for turn := range maxItemLines {
			for k := range blocks {
				if !blocks[k].high && blocks[k].shown == turn {
					add(k, maxItemLines)
				}
			}
		}
		longer(true, false)
		longer(false, true)
		for k := range blocks {
			for blocks[k].high && add(k, len(blocks[k].list)) {
			}
		}
		for added := true; added; {
			added = false
			for k := range blocks {
				added = add(k, len(blocks[k].list)) || added
			}
		}
		longer(false, false)
	}
	all, o.bare = true, false
	for k, d := range blocks {
		at := o.blocks[start+k]
		o.bare = o.bare || at.end-at.start > 1 && d.shown < min(len(d.list), maxItemLines)
		all = all && d.shown == len(d.list) && !slices.Contains(d.whole[:d.shown], false)
		out = append(out, o.title(start+k, len(d.list)-d.shown)...)
		for _, rows := range d.rows[:d.shown] {
			out = append(out, rows...)
		}
	}
	return out, all
}

// title draws the first row of a block, which says how many of its lines are
// left out. Tools with the same change have their names in the next rows.
func (o overview) title(b, left int) []line {
	at := o.blocks[b]
	if at.end-at.start == 1 {
		return o.itemTitle(at.start, left)
	}
	f := newFlow(o.width, itemIndent)
	f.words(fmt.Sprintf("The same change in %d tools:", at.end-at.start), 0)
	f.linesLeft(left)
	rows, _ := o.twinNames(at)
	return append(styled(styleBold, f.done()), styled("", rows)...)
}

// twinNames draws the numbers and names of tools with the same change, and says
// how many are left out.
func (o overview) twinNames(at block) (rows []string, left int) {
	f := indented(o.width, itemIndent)
	names := make([]string, at.end-at.start)
	for k := range names {
		names[k] = o.Items[at.start+k].Names[0]
	}
	for k, name := range names {
		before := number(at.start+k) + " "
		text := shortName(name, o.width-itemIndent-len(before))
		if !f.empty() && f.room(1) < len(before)+text.columns() {
			f.next()
		}
		if len(f.rows)+1 >= o.nameRows {
			left = f.names(names[k:], 1, func(n int) string { return number(at.start + k + n) })
			break
		}
		f.quote(before, text, "", 1)
	}
	return f.done(), left
}

func (o overview) leavesNamesOut(b int) bool {
	at := o.blocks[b]
	if at.end-at.start == 1 {
		return false
	}
	_, left := o.twinNames(at)
	return left > 0
}

// linesLeft says how many lines are not shown.
func (f *flow) linesLeft(left int) {
	if left > 0 {
		f.words("(+"+plural(left, "line")+")", 2)
	}
}

// itemTitle draws the title of one item.
func (o overview) itemTitle(i, left int) []line {
	it := o.Items[i]
	f := newFlow(o.width, itemIndent)
	f.put(number(i), 0)
	gap := 1
	if it.Title != "" {
		f.words(it.Title, 1)
		gap = 2
	}
	f.names(it.Names, gap, nil)
	if it.Via != "" {
		f.fill("from %q", []string{it.Via}, 1)
	}
	if it.Behind != "" {
		f.fill("on %q", []string{it.Behind}, 1)
	}
	f.words(it.state(), 2)
	f.linesLeft(left)
	return styled(styleBold, f.done())
}

func (it Item) state() string {
	if it.Hint != "" {
		return it.State + ", " + it.Hint
	}
	return it.State
}

// names adds as many names as fit in the row, and "+<n>" for the others, which
// it counts. before, if any, returns what comes right before a name.
func (f *flow) names(names []string, gap int, before func(k int) string) (left int) {
	prefix := func(k int) string {
		if before == nil {
			return ""
		}
		return before(k) + " "
	}
	left = len(names)
	shown := false
	for k, name := range names {
		if hasRightToLeft(name) && left > 1 {
			// Nothing could follow it, not even the count.
			continue
		}
		before, text := prefix(k), shortName(name, f.width)
		if f.room(gap) < len(before)+text.columns()+columns(missing(left-1)) {
			if shown {
				break
			}
			// A shorter one may fit.
			continue
		}
		f.quote(before, text, "", gap)
		gap, shown = 1, true
		left--
	}
	if !shown && len(names) > 0 {
		// At least a part of the first one.
		rest := columns(missing(len(names) - 1))
		if start := prefix(0); f.room(gap) >= len(start)+rest+minName && (len(names) == 1 || !hasRightToLeft(names[0])) {
			f.quote(start, shortName(names[0], f.room(gap)-len(start)-rest), "", gap)
			gap = 1
			left--
		}
	}
	if left > 0 {
		f.put(strings.TrimSpace(missing(left)), gap)
	}
	return left
}

// entry is what the overview shows about an item: findings with the same
// meaning, one line, or what the AI check says.
type entry struct {
	opinion string
	finding *Finding
	places  int
	line    *ability.Line
}

func (o overview) list(i int) []entry {
	it := &o.Items[i]
	var out []entry
	for k := range it.Findings {
		f := &it.Findings[k]
		if f.Rule == rulePermissionHint {
			// It has a line that says more.
			continue
		}
		same := slices.IndexFunc(out, func(e entry) bool { return e.finding.High == f.High && e.finding.What == f.What })
		if same >= 0 {
			out[same].places++
			continue
		}
		out = append(out, entry{finding: f, places: 1})
	}
	if it.raised() {
		out = append(out, entry{opinion: it.opinionSays()})
	}
	for k := range it.Lines {
		out = append(out, entry{line: &it.Lines[k]})
	}
	return out
}

// entries counts the lines of a block.
func (o overview) entries(b int) int { return len(o.list(o.blocks[b].start)) }

// drawEntry draws a line. Its text, if any, takes up to most rows. whole
// reports whether more of them would show no more of it.
func (o overview) drawEntry(e entry, most int) (rows []line, whole bool) {
	f := indented(o.width, itemIndent)
	if e.line != nil {
		if len(e.line.Whole) > 0 {
			all := f.clone()
			if all.wholeText(*e.line, most) {
				return styled("", all.done()), true
			}
		}
		whole = f.ability(*e.line, most) && len(e.line.Whole) == 0
		return styled("", f.done()), whole
	}
	if e.opinion != "" {
		f.words(e.opinion, 0)
		return styled(styleYellow, f.done()), true
	}
	f.words(e.finding.level()+e.finding.What, 0)
	if e.places > 1 {
		f.words(fmt.Sprintf("in %d places", e.places), 1)
	}
	style := styleYellow
	if e.finding.High {
		style = styleRed
	}
	return styled(style, f.done()), true
}

const (
	// minExcerpt is the least room for an excerpt. With less, it gets a new
	// row.
	minExcerpt = 24
	// minName is the least room for a part of a name.
	minName = 12
	// maxRow is more than fits in any row.
	maxRow = 2 * maxWidth
)

// wholeText adds a line with every part of its text, in at most most rows. If
// that is not enough, it returns false.
func (f *flow) wholeText(l ability.Line, most int) bool {
	f.fill(l.What, l.Names, 1)
	if l.Rest != "" {
		f.words(l.Rest+":", 1)
	}
	for _, part := range l.Whole {
		if left := most - len(f.rows); left < 1 || !f.quoteRows(part, 0, left, 1) {
			return false
		}
	}
	return len(f.rows) < most
}

// ability adds what a tool can newly do. The excerpt gets what is left of the
// row, or most rows, and earlier words of the text fill it up. It reports
// whether more rows would show no more of the excerpt.
func (f *flow) ability(l ability.Line, most int) (whole bool) {
	f.fill(l.What, l.Names, 1)
	if l.Detail == "" {
		f.words(l.Rest, 1)
		return true
	}
	before := l.Lead
	hidden := func() int { return max(l.Hidden-utf8.RuneCountInString(before), 0) }
	if most > 1 {
		// As many of the words before it as still leave room for all of it.
		quote := func(f *flow) bool { return f.quoteRows(before+l.Detail, hidden(), most, 1) }
		for before != "" && !quote(f.clone()) {
			_, before, _ = strings.Cut(before, " ")
		}
		whole = quote(f) && before == l.Lead
		f.words(l.Rest, 1)
		return whole
	}
	if f.room(1) < minExcerpt && f.room(1) < excerpt(l.Detail, l.Hidden, minExcerpt).columns() {
		f.next()
	}
	room := f.room(1)
	if after := columns(l.Rest) + 1; l.Rest != "" && room-after >= minExcerpt {
		room -= after
	}
	text := excerpt(l.Detail, l.Hidden, room)
	for start := len(l.Lead); start > 0; {
		// One more word of what comes before, if all of it still fits.
		start = strings.LastIndexByte(strings.TrimRight(l.Lead[:start], " "), ' ') + 1
		lead := l.Lead[start:]
		longer := excerpt(lead+l.Detail, max(l.Hidden-utf8.RuneCountInString(lead), 0), maxRow)
		if longer.columns() > room {
			break
		}
		text = longer
	}
	f.quote("", text, "", 1)
	f.words(l.Rest, 1)
	return text.hidden == hidden()
}

// groupName turns what one tool says about itself into the name of a group.
func groupName(hint string) string { return strings.ToUpper(hint[:1]) + hint[1:] }

// groups draws the tools of a first review that have no findings, by what they
// say about themselves.
func (o overview) groups() []line {
	type group struct {
		name  string
		items []int
	}
	var all []group
	others, listed := 0, false
	for i, it := range o.Items {
		if it.group == "" {
			listed = listed || it.Title == ""
			continue
		}
		others++
		if name := groupName(it.Hint); len(all) == 0 || all[len(all)-1].name != name {
			all = append(all, group{name: name})
		}
		g := &all[len(all)-1]
		g.items = append(g.items, i)
	}
	if len(all) == 0 {
		return nil
	}
	heading := "All " + plural(others, "tool") + ":"
	switch {
	case listed && others == 1:
		heading = "The other tool:"
	case listed:
		heading = fmt.Sprintf("The other %d tools:", others)
	case others == 1:
		heading = "The only tool:"
	}
	names, digits := 0, 0
	for _, g := range all {
		names = max(names, len(g.name))
		digits = max(digits, len(strconv.Itoa(len(g.items))))
	}
	out := []line{{text: heading}}
	for _, g := range all {
		f := newFlow(o.width, itemIndent)
		f.put(fmt.Sprintf("%-*s  %*d", names, g.name, digits, len(g.items)), 0)
		tools := make([]string, len(g.items))
		for k, i := range g.items {
			tools[k] = o.Items[i].Names[0]
		}
		f.names(tools, 2, func(k int) string { return number(g.items[k]) })
		out = append(out, styled("", f.done())...)
	}
	return out
}

// List names every item.
func (r Review) List(width int) []byte {
	o := overview{Review: r, width: clampWidth(width, maxWidth)}
	var out []line
	for i := range r.Items {
		out = append(out, o.itemTitle(i, 0)...)
	}
	for i := range out {
		out[i].style = ""
	}
	return r.join(out)
}

// Read shows an item in full. Rows that hold text from the server are
// indented, so none of them looks like a heading, a note or the question.
func (r Review) Read(i, width int) []byte {
	it := r.Items[i]
	width = clampWidth(width, maxFullWidth)
	about := it.Title
	if it.State != "" {
		if about != "" {
			about += ", "
		}
		about += it.State
	}
	head := newFlow(width, 0)
	head.words(fmt.Sprintf("Item %d of %d: %s", i+1, len(r.Items), about), 0)
	out := styled(styleBold, head.done())
	if it.Title == "" {
		out = append(out, styled(styleBold, breakRows("  "+Quote(it.Names[0]), width))...)
		if it.Via != "" {
			out = append(out, styled("", breakRows("  from "+Quote(it.Via), width))...)
		}
		if it.Behind != "" {
			out = append(out, styled("", breakRows("  on "+Quote(it.Behind), width))...)
		}
		if it.Hint != "" {
			out = append(out, styled("", breakRows("  "+it.Hint, width))...)
		}
		out = append(out, line{})
	}
	for text := range strings.Lines(string(it.Full)) {
		text = strings.TrimSuffix(text, "\n")
		out = append(out, styled(fullStyle(text), breakRows(text, width))...)
	}
	return r.join(out)
}

// fullStyle picks the style of a line in a full view by how it starts, which
// is always MCPstet's own.
func fullStyle(text string) string {
	trimmed := strings.TrimLeft(text, " ")
	for _, s := range []struct{ start, style string }{
		{"- ", styleRed}, {"+ ", styleGreen}, {startDanger, styleRed}, {startNotice, styleYellow},
		{noteHidden + ": ", styleYellow}, {noteRefs + ": ", styleYellow},
	} {
		if strings.HasPrefix(trimmed, s.start) {
			return s.style
		}
	}
	return ""
}
