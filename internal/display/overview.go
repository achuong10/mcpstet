package display

import (
	"bytes"
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/achuong10/mcpstet/internal/ability"
	"github.com/achuong10/mcpstet/internal/diff"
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
	// Color adds terminal colors.
	Color bool
}

// Note is one entry under the items: a label, tools if it is about some, and
// fixed text. The names of the tools are untrusted.
type Note struct {
	Label string
	Tools []string
	Text  string
}

// BlockedNote is for a server that is stopped because of what it changed.
func BlockedNote(server string) Note {
	return Note{Text: "Blocked until you approve. To read a fixed server again: mcpstet guard on " + server}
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
	// maxItemLines is how many lines of an item the overview shows.
	maxItemLines = 6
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

// Unread lists the items with a high finding that were not opened.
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
	o := overview{Review: r, width: clampWidth(width, maxWidth), lines: maxItemLines, opened: opened}
	if everything {
		o.lines = -1
	}
	groups := o.groups()
	listed := len(r.Items)
	for listed > 0 && r.Items[listed-1].group != "" {
		listed--
	}

	// A page needs room for its tallest title and the row that says what follows.
	least := 5
	for i := range listed {
		least = max(least, len(o.title(i, o.entries(i)))+1)
	}

	heading, findings, notes := o.heading(), o.findings(), o.notes()
	draw := func(paged bool) ([]byte, bool) {
		help := o.help(paged, len(groups) > 0)
		space := height - len(heading) - len(findings) - len(notes) - len(help) - r.QuestionRows(o.width)
		var blank []line
		if everything || space-4 >= least {
			blank = []line{{}}
			space -= 4
		}
		space = max(space, 2)
		end := groups
		if len(groups) > 0 && listed > 0 {
			end = slices.Concat(blank, groups)
		}

		on := pageOf{0, listed, true}
		if paged {
			on = o.page(page, listed, len(end), space)
		} else if !everything && o.titles(0, listed, space)+len(end) > space {
			return nil, true
		}
		if on.start == on.end {
			end = groups
		}
		if !on.last {
			end = []line{{text: plural(len(r.Items)-on.end, "more item") + ". Type more to see them."}}
		}
		items := o.items(on.start, on.end, space-len(end), everything)
		return o.join(heading, blank, findings, blank, items, end, blank, notes, blank, help), !on.last
	}
	if screen, more = draw(false); screen == nil {
		screen, more = draw(true)
	}
	return screen, more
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
	width int
	// lines is how many lines of an item to show at most, or -1 for all.
	lines  int
	opened []bool
}

func (o overview) heading() []line {
	f := newFlow(o.width, 0)
	f.put(o.Server+":", 0)
	n := o.Counts
	if o.First {
		f.words("first review, "+plural(n.Added, "tool"), 1)
		return styled(styleBold, f.done())
	}
	text := counted(n)
	if found := counted(o.Results); found != "" {
		if text != "" {
			text += "; "
		}
		text += found + " in its results"
	}
	f.words(cmp.Or(text, "no tools"), 1)
	return styled(styleBold, f.done())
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

// findings is the row that says what the rules found. It never says "safe",
// since they only know some patterns.
func (o overview) findings() []line {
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
			f.words("Open", 1)
			f.numbers(unread, " before you approve.")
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
		f := newFlow(o.width, itemIndent)
		if n.Label != "" {
			f.words(n.Label+":", 0)
		}
		if n.Label == NoteCandidate {
			// On its own, so it can be compared with the one in CI.
			f.next()
		}
		f.names(n.Tools, 1, nil)
		f.words(n.Text, 1)
		out = append(out, styled("", f.done())...)
	}
	unopened := 0
	for _, was := range o.opened {
		if !was {
			unopened++
		}
	}
	return append(out, line{text: fmt.Sprintf("%s: %d of %d", noteOpened, unopened, len(o.Items))})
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

// pageOf is the part of the listed items on one page. The last page also has
// the groups.
type pageOf struct {
	start, end int
	last       bool
}

// titles counts the rows of the titles from start to end, and stops counting
// above most.
func (o overview) titles(start, end, most int) int {
	rows := 0
	for i := start; i < end && rows <= most; i++ {
		rows += len(o.title(i, o.entries(i)))
	}
	return rows
}

// page finds page n, or the last one if there are not that many. Every item
// gets at least its title, and every page at least one item.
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

// items draws the items from start to end in at most space rows: every title,
// then the lines of dangerous items, and then a line for each of the others in
// turn, as long as there is room.
func (o overview) items(start, end, space int, everything bool) []line {
	type drawn struct {
		entries [][]line
		shown   int
	}
	all := make([]drawn, end-start)
	for k := range all {
		i := start + k
		all[k].entries = o.drawEntries(i)
		if everything {
			all[k].shown = len(all[k].entries)
		} else {
			space -= len(o.title(i, len(all[k].entries)))
		}
	}
	// add shows one more line of an item if it fits.
	add := func(k int) bool {
		d := &all[k]
		if d.shown == len(d.entries) || d.shown == o.lines {
			return false
		}
		left := len(d.entries) - d.shown
		// The title gets shorter when it no longer says that lines are left.
		cost := len(d.entries[d.shown]) + len(o.title(start+k, left-1)) - len(o.title(start+k, left))
		if cost > space {
			return false
		}
		space -= cost
		d.shown++
		return true
	}
	if !everything {
		for k := range all {
			for o.Items[start+k].High() && add(k) {
			}
		}
		for turn := range o.lines {
			for k := range all {
				if !o.Items[start+k].High() && all[k].shown == turn {
					add(k)
				}
			}
		}
	}
	var out []line
	for k, d := range all {
		out = append(out, o.title(start+k, len(d.entries)-d.shown)...)
		for _, rows := range d.entries[:d.shown] {
			out = append(out, rows...)
		}
	}
	return out
}

// title draws the first row of an item, which says how many of its lines are
// left out.
func (o overview) title(i, left int) []line {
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
	if left > 0 {
		f.words("(+"+plural(left, "line")+")", 2)
	}
	return styled(styleBold, f.done())
}

func (it Item) state() string {
	if it.Hint != "" {
		return it.State + ", " + it.Hint
	}
	return it.State
}

// names adds as many names as fit in the row, and "+<n>" for the others.
// before, if any, returns what comes right before a name.
func (f *flow) names(names []string, gap int, before func(k int) string) {
	prefix := func(k int) string {
		if before == nil {
			return ""
		}
		return before(k) + " "
	}
	left, shown := len(names), false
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
}

// entry is what the overview shows about an item: findings with the same
// meaning, or one line.
type entry struct {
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
	for k := range it.Lines {
		out = append(out, entry{line: &it.Lines[k]})
	}
	return out
}

// entries counts the lines of an item.
func (o overview) entries(i int) int { return len(o.list(i)) }

func (o overview) drawEntries(i int) [][]line {
	var out [][]line
	for _, e := range o.list(i) {
		f := indented(o.width, itemIndent)
		if e.line != nil {
			f.ability(*e.line)
			out = append(out, styled("", f.done()))
			continue
		}
		f.words(e.finding.level()+e.finding.What, 0)
		if e.places > 1 {
			f.words(fmt.Sprintf("in %d places", e.places), 1)
		}
		style := styleYellow
		if e.finding.High {
			style = styleRed
		}
		out = append(out, styled(style, f.done()))
	}
	return out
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

// ability adds what a tool can newly do. The excerpt gets what is left of the
// row, and earlier words of the text fill it up.
func (f *flow) ability(l ability.Line) {
	f.fill(l.What, l.Names, 1)
	if l.Detail != "" {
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
	}
	f.words(l.Rest, 1)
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
		out = append(out, o.title(i, 0)...)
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
