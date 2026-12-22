package display

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A row that wraps, or that starts with text from a server, could look like
// one of MCPstet's own. So the new review breaks every row itself, counts
// letters as wide as a terminal could draw them, and starts no row in the first
// column with server text.

// columns is the most columns a terminal could need for s. Outside ASCII, a
// character can take two.
func columns(s string) int {
	n := 0
	for i := range len(s) {
		if s[i] < utf8.RuneSelf {
			n++
		}
	}
	return n + 2*(utf8.RuneCountInString(s)-n)
}

// rightToLeft holds the blocks that Unicode reserves for letters that run from
// right to left. A terminal can move what follows them in a row.
var rightToLeft = &unicode.RangeTable{
	R16: []unicode.Range16{{Lo: 0x0590, Hi: 0x08ff, Stride: 1}, {Lo: 0xfb1d, Hi: 0xfdff, Stride: 1}, {Lo: 0xfe70, Hi: 0xfeff, Stride: 1}},
	R32: []unicode.Range32{{Lo: 0x10800, Hi: 0x10fff, Stride: 1}, {Lo: 0x1e800, Hi: 0x1efff, Stride: 1}},
}

func isRightToLeft(r rune) bool { return r >= 0x0590 && unicode.Is(rightToLeft, r) }

func hasRightToLeft(s string) bool { return strings.ContainsFunc(s, isRightToLeft) }

// glyphs returns the characters of s as the overview shows them inside quotes.
// Combining marks are escaped too, since they change how wide a letter is. It
// stops after limit characters and says how many it left out.
func glyphs(s string, limit int) (shown []string, more int) {
	for i, r := range s {
		if len(shown) == limit {
			return shown, utf8.RuneCountInString(s[i:])
		}
		if unicode.Is(unicode.M, r) {
			shown = append(shown, escapeCode(r))
		} else {
			shown = append(shown, escapeRune(s[:i], r, true))
		}
	}
	return shown, 0
}

// excerpt quotes as much of s as fits in room columns, and says after the
// quote how many characters are missing. hidden are missing already.
func excerpt(s string, hidden, room int) quoted {
	// Every character takes a column, so no more than room can fit.
	shown, more := glyphs(s, max(room, 0))
	return fit(shown, hidden+more, room)
}

// fit quotes as many of the characters as fit in room columns.
func fit(shown []string, hidden, room int) quoted {
	width := 2
	for _, g := range shown {
		width += columns(g)
	}
	for len(shown) > 0 && width+columns(missing(hidden)) > room {
		last := shown[len(shown)-1]
		shown = shown[:len(shown)-1]
		width -= columns(last)
		hidden++
	}
	return quoted{`"` + strings.Join(shown, "") + `"`, hidden}
}

// quoted is a text in quotes, and how many of its characters are missing.
type quoted struct {
	text   string
	hidden int
}

func (q quoted) columns() int { return columns(q.text) + columns(missing(q.hidden)) }

func missing(n int) string {
	if n == 0 {
		return ""
	}
	return " +" + strconv.Itoa(n)
}

// maxNameRunes is the longest name in the overview.
const maxNameRunes = 40

// shortName quotes a name, cut after maxNameRunes characters.
func shortName(name string, room int) quoted {
	n := 0
	for i := range name {
		if n == maxNameRunes {
			return excerpt(name[:i], utf8.RuneCountInString(name[i:]), room)
		}
		n++
	}
	return excerpt(name, 0, room)
}

// flow fills rows of width columns from left to right. All rows but the first
// start with indent blanks.
type flow struct {
	width, indent int
	rows          []string
	row           strings.Builder
	used          int
	// blank is how many blanks the row starts with.
	blank int
	// full means that nothing may follow in this row.
	full bool
}

func newFlow(width, indent int) *flow { return &flow{width: width, indent: indent} }

// indented starts the first row with indent blanks too.
func indented(width, indent int) *flow {
	f := newFlow(width, indent)
	f.start()
	return f
}

func (f *flow) start() {
	f.row.WriteString(strings.Repeat(" ", f.indent))
	f.used, f.blank = f.indent, f.indent
}

func (f *flow) next() {
	f.rows = append(f.rows, f.row.String())
	f.row.Reset()
	f.full = false
	f.start()
}

// empty reports whether the row holds nothing yet.
func (f *flow) empty() bool { return f.row.Len() == f.blank }

// clone returns a flow that goes on where f is.
func (f *flow) clone() *flow {
	c := &flow{width: f.width, indent: f.indent, rows: slices.Clone(f.rows), used: f.used, blank: f.blank, full: f.full}
	c.row.WriteString(f.row.String())
	return c
}

// room is how many columns are left after gap blanks.
func (f *flow) room(gap int) int {
	if f.full {
		return 0
	}
	if f.empty() {
		gap = 0
	}
	return f.width - f.used - gap
}

// put adds s after gap blanks, in the next row if it does not fit in this one.
// Only a single piece that is wider than a whole row is broken.
func (f *flow) put(s string, gap int) {
	if f.full || !f.empty() && f.room(gap) < columns(s) {
		f.next()
	}
	if !f.empty() {
		f.row.WriteString(strings.Repeat(" ", gap))
		f.used += gap
	}
	for _, r := range s {
		w := columns(string(r))
		if f.used+w > f.width && !f.empty() {
			f.next()
		}
		f.row.WriteRune(r)
		f.used += w
	}
	f.full = hasRightToLeft(s)
}

// quote adds a quoted text between two fixed ones, all in one row. If its
// letters run from right to left, what comes after goes to the next row.
func (f *flow) quote(before string, q quoted, after string, gap int) {
	after = missing(q.hidden) + after
	if !hasRightToLeft(q.text) {
		f.put(before+q.text+after, gap)
		return
	}
	f.put(before+q.text, gap)
	f.words(strings.TrimLeft(after, " ,;"), 1)
}

// quoteRows adds a quoted text that can go on in the next rows, up to most rows
// in all. In every row the quote is closed and opened again, so no row starts
// with the text. It reports whether all of s is shown.
func (f *flow) quoteRows(s string, hidden, most, gap int) bool {
	shown, more := glyphs(s, max(most, 1)*f.width)
	if f.room(gap) < minExcerpt && fit(shown, hidden+more, f.room(gap)).hidden != hidden {
		f.next()
	}
	for ; most > 1; most-- {
		if q := fit(shown, hidden+more, f.room(gap)); q.hidden == hidden {
			break // the rest fits in this row
		}
		// As much as fits, up to the last blank unless that is far away.
		n, width, room := 0, 2, f.room(gap)
		for n < len(shown) && width+columns(shown[n]) <= room {
			width += columns(shown[n])
			n++
		}
		for k := n; k > n*2/3; k-- {
			if shown[k-1] == " " {
				n = k
				break
			}
		}
		if n > 0 {
			f.put(`"`+strings.Join(shown[:n], "")+`"`, gap)
			shown = shown[n:]
		}
		f.next()
	}
	q := fit(shown, hidden+more, f.room(gap))
	f.quote("", q, "", gap)
	return q.hidden == hidden
}

// words adds fixed text, which can go on in the next row at every blank.
func (f *flow) words(s string, gap int) {
	for word := range strings.FieldsSeq(s) {
		f.put(word, gap)
		gap = 1
	}
}

// fill adds fixed text that has a %q for each of names.
func (f *flow) fill(format string, names []string, gap int) {
	limit := f.width - f.indent - 1 // for a comma after it
	for len(format) > 0 {
		word, rest, _ := strings.Cut(format, " ")
		format = rest
		before, after, found := strings.Cut(word, "%q")
		switch {
		case found && len(names) > 0:
			f.quote(before, shortName(names[0], limit-len(before)-len(after)), after, gap)
			names = names[1:]
		case word != "":
			f.put(word, gap)
		default:
			continue
		}
		gap = 1
	}
}

// done returns the rows.
func (f *flow) done() []string {
	if f.row.Len() > 0 {
		f.rows = append(f.rows, f.row.String())
		f.row.Reset()
	}
	return f.rows
}

// breakRows breaks one line of a full view into rows of width columns. The
// line quotes all server text. A quoted text that goes on in the next row is
// closed and opened again, as quoteLines does it, so a blank at the break shows.
// Every row after the first is indented.
func breakRows(line string, width int) []string {
	if len(line) <= width && isASCII(line) {
		return []string{line}
	}
	indent := 0
	for indent < len(line) && line[indent] == ' ' {
		indent++
	}
	if rest := line[indent:]; strings.HasPrefix(rest, "+ ") || strings.HasPrefix(rest, "- ") {
		indent += 2
	}
	indent = min(max(indent, 2), width/2)
	margin := strings.Repeat(" ", indent)

	var rows []string
	// The pieces of the row so far. A break may come after any of them.
	var row []string
	used, inQuotes, turned := 0, false, false
	breakAt := func(at int) {
		rest := slices.Clone(row[at:])
		text := strings.Join(row[:at], "")
		// Is the break inside quotes? Count from the start of the row.
		open := false
		for _, p := range row[:at] {
			if p == `"` {
				open = !open
			}
		}
		if open {
			text += `"`
		} else {
			for len(rest) > 0 && rest[0] == " " {
				rest = rest[1:]
			}
			text = strings.TrimRight(text, " ")
		}
		rows = append(rows, text)
		row = append(row[:0], margin)
		if open {
			row = append(row, `"`)
		}
		row = append(row, rest...)
		used = 0
		for _, p := range row {
			used += columns(p)
		}
	}
	for i := 0; i < len(line); {
		piece := nextPiece(line[i:], inQuotes)
		i += len(piece)
		if turned && !inQuotes {
			// Nothing may follow a quoted text with such letters.
			if piece == " " {
				continue
			}
			breakAt(len(row))
			turned = false
		}
		reserve := 0
		if inQuotes && piece != `"` {
			reserve = 1 // for the closing quote
		}
		if used+columns(piece)+reserve > width && len(row) > 1 {
			at := len(row)
			// Prefer to break after a blank in the last quarter.
			sum := used
			for k := len(row); k > 1 && sum > width*3/4; k-- {
				if row[k-1] == " " {
					at = k
					break
				}
				sum -= columns(row[k-1])
			}
			breakAt(at)
			if piece == " " && !inQuotes {
				continue
			}
		}
		row = append(row, piece)
		used += columns(piece)
		if piece == `"` {
			inQuotes = !inQuotes
			if !inQuotes {
				turned = slices.ContainsFunc(row, hasRightToLeft)
			}
		}
	}
	if len(row) > 0 {
		rows = append(rows, strings.Join(row, ""))
	}
	return rows
}

// nextPiece returns the next character, or a whole escape inside quotes.
func nextPiece(s string, inQuotes bool) string {
	if inQuotes && s[0] == '\\' && len(s) > 1 {
		if strings.HasPrefix(s, `\u{`) {
			if end := strings.IndexByte(s, '}'); end > 0 {
				return s[:end+1]
			}
		}
		return s[:2]
	}
	_, n := utf8.DecodeRuneInString(s)
	return s[:n]
}

func isASCII(s string) bool {
	for i := range len(s) {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}
