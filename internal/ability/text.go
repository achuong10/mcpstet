package ability

import (
	"encoding/json/jsontext"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/alx-chuong/mcpstet/internal/catalog"
	"github.com/alx-chuong/mcpstet/internal/diff"
	"github.com/alx-chuong/mcpstet/internal/words"
)

const (
	// longText is how long a string may be before it counts as text whatever
	// is in it.
	longText = 40
	// maxPaths limits the paths of texts inside parts that were added or
	// removed as a whole. Another line explains those parts.
	maxPaths = 200
	// maxLead limits the words kept from before an excerpt. A row has no room
	// for more.
	maxLead = 100
	// maxWhole limits the characters of all parts of a text together.
	maxWhole = 2000
)

// place is one text that was added, removed or changed.
type place struct {
	path jsontext.Pointer
	// listed reports whether path is set. The empty path is the whole tool.
	listed bool
	// own marks the description of the tool itself.
	own           bool
	before, after string
	// added and removed are the stretches of after and before that the other
	// one lacks.
	added, removed []stretch
}

// stretch is a byte range. It neither starts nor ends with a blank.
type stretch struct{ start, end int }

// isText reports whether a change is only about text, which the text lines
// explain in full.
func (c *comparison) isText(change diff.Change) bool {
	key := change.Path.LastToken()
	counts := false
	for _, v := range []jsontext.Value{change.Before, change.After} {
		if v == nil {
			continue
		}
		if v.Kind() != '"' {
			return false
		}
		counts = counts || CountsAsText(key, catalog.Text(v))
	}
	return counts
}

// CountsAsText reports whether a model may read a string as text. key is the
// name of the field that holds it.
func CountsAsText(key, s string) bool {
	return key == "description" || key == "title" || key == "$comment" || looksLikeText(s)
}

// looksLikeText reports whether a string or a name holds words. Some languages
// write whole sentences without blanks.
func looksLikeText(s string) bool {
	n := 0
	for _, r := range s {
		n++
		if n > longText || isBlank(r) || r > unicode.MaxASCII && unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

func isBlank(r rune) bool { return unicode.IsSpace(r) || unicode.Is(unicode.Z, r) }

// addTexts notes every text that differs between the two versions of the value
// at path. Either can be nil.
func (c *comparison) addTexts(path jsontext.Pointer, before, after jsontext.Value) {
	key := path.LastToken()
	if before != nil && after != nil && before.Kind() == '"' && after.Kind() == '"' {
		p := place{path: path, listed: true, own: path == "/description", before: catalog.Text(before), after: catalog.Text(after)}
		if CountsAsText(key, p.before) || CountsAsText(key, p.after) {
			c.texts = append(c.texts, p)
		}
		return
	}
	if (before == nil) != (after == nil) && path != "" && looksLikeText(key) {
		p := place{path: path, listed: true}
		if before == nil {
			p.after = key
		} else {
			p.before = key
		}
		c.texts = append(c.texts, p)
	}
	was, is := textsIn(path, key, before), textsIn(path, key, after)
	// The same text on both sides, such as in a longer list, is not new.
	count := map[string]int{}
	for _, p := range was {
		count[p.after]++
	}
	kept := map[string]int{}
	for _, p := range is {
		if count[p.after] > 0 {
			count[p.after]--
			kept[p.after]++
			continue
		}
		c.texts = append(c.texts, p)
	}
	for _, p := range was {
		if kept[p.after] > 0 {
			kept[p.after]--
			continue
		}
		p.before, p.after = p.after, ""
		c.texts = append(c.texts, p)
	}
}

// textsIn returns every text in v, each as the after of a place.
func textsIn(path jsontext.Pointer, key string, v jsontext.Value) []place {
	var out []place
	if v == nil {
		return nil
	}
	catalog.Walk(v, func(below []string, v jsontext.Value) {
		at := func(names ...string) place {
			var p place
			if len(out) < maxPaths {
				p.path, p.listed = path, true
				for _, name := range append(below[:len(below):len(below)], names...) {
					p.path = p.path.AppendToken(name)
				}
			}
			return p
		}
		switch v.Kind() {
		case '{':
			for _, m := range catalog.Members(v) {
				if looksLikeText(m.Key) {
					p := at(m.Key)
					p.after = m.Key
					out = append(out, p)
				}
			}
		case '"':
			name := key
			if len(below) > 0 {
				name = below[len(below)-1]
			}
			if s := catalog.Text(v); CountsAsText(name, s) {
				p := at()
				p.after = s
				p.own = path == "" && len(below) == 1 && name == "description" || path == "/description" && len(below) == 0
				out = append(out, p)
			}
		}
	})
	return out
}

// describeTexts turns the noted texts into one line about new text, one about
// removed text, or both.
func (c *comparison) describeTexts() {
	if len(c.texts) == 0 {
		return
	}
	var paths, removedPaths []jsontext.Pointer
	added, removed := 0, 0
	new, gone := -1, -1 // the texts to quote
	byText := map[string]int{}
	// changed are the texts with other words, while at most MaxNew are new.
	count, lost := 0, 0
	var changed []ChangedText
	for i := range c.texts {
		p := &c.texts[i]
		var other []words.Edit
		for _, parts := range c.budget.DiffParts(p.before, p.after) {
			e := words.Joined(parts)
			p.added = appendStretch(p.added, p.after, e.NewStart, e.NewEnd)
			p.removed = appendStretch(p.removed, p.before, e.OldStart, e.OldEnd)
			other = append(other, otherWords(p.before, p.after, parts)...)
		}
		for _, e := range other {
			fresh := p.after[e.NewStart:e.NewEnd]
			count += Words(fresh)
			c.fresh.add(fresh)
			lost += Words(p.before[e.OldStart:e.OldEnd])
		}
		if len(other) > 0 && count <= MaxNew {
			t := ChangedText{Before: p.before, After: p.after, Edits: other}
			if p.listed {
				t.Path = p.path
			}
			changed = append(changed, t)
		}
		if p.listed {
			paths = append(paths, p.path)
		}
		if len(p.added) > 0 {
			added++
			if new < 0 || p.own {
				new = i
			}
			if _, ok := byText[p.after]; !ok {
				byText[p.after] = i
			}
		}
		if len(p.removed) > 0 {
			removed++
			if gone < 0 || p.own {
				gone = i
			}
			if p.listed {
				removedPaths = append(removedPaths, p.path)
			}
		}
	}
	for _, text := range c.first {
		if i, ok := byText[text]; ok {
			new = i
			break
		}
	}
	places := func(n int) string {
		if n < 2 {
			return ""
		}
		return fmt.Sprintf("in %d places", n)
	}
	if count > MaxNew {
		changed = nil
	}
	if new >= 0 {
		l := line{Line: Line{Kind: Text, Tool: c.tool, Paths: paths, What: "new text", Rest: places(added), Words: count, Gone: lost, Texts: changed}}
		c.quote(&l, c.texts[new].after, c.texts[new].added)
		l.Whole = whole(c.texts, new, func(p place) (string, []stretch) { return p.after, p.added })
		c.lines = append(c.lines, l)
		paths = removedPaths
	}
	if gone >= 0 {
		l := line{Line: Line{Kind: Text, Tool: c.tool, Paths: paths, What: "removed text", Rest: places(removed)}}
		if new < 0 {
			// Otherwise the line about new text has them.
			l.Gone, l.Texts = lost, changed
		}
		// Findings are about new text only.
		quoteFrom(&l.Line, c.texts[gone].before, c.texts[gone].removed, c.texts[gone].removed[0].start, 0)
		l.Whole = whole(c.texts, gone, func(p place) (string, []stretch) { return p.before, p.removed })
		c.lines = append(c.lines, l)
	}
	if new < 0 && gone < 0 {
		c.add(Text, paths, "only blank text changed")
	}
}

// whole returns the stretches of all texts, those of the first one first, or
// nil if they are too long together.
func whole(texts []place, first int, of func(place) (string, []stretch)) []string {
	var out []string
	seen := map[string]bool{}
	left := maxWhole
	add := func(p place) bool {
		text, stretches := of(p)
		for _, s := range stretches {
			part := single(text[s.start:s.end])
			if seen[part] {
				continue
			}
			if left -= utf8.RuneCountInString(part); left < 0 {
				return false
			}
			seen[part] = true
			out = append(out, part)
		}
		return true
	}
	if !add(texts[first]) {
		return nil
	}
	for i, p := range texts {
		if i != first && !add(p) {
			return nil
		}
	}
	return out
}

// otherWords returns what an edit changes about the words, from its parts. If
// they only add words, or only take them away, the words between them are
// neither new nor gone. Else the edit replaces words and reads better as one.
func otherWords(before, after string, parts []words.Edit) []words.Edit {
	var out []words.Edit
	added, gone := false, false
	for _, e := range parts {
		if e, ok := narrow(before, after, e); ok {
			out = append(out, e)
			added = added || e.NewStart < e.NewEnd
			gone = gone || e.OldStart < e.OldEnd
		}
	}
	if !added || !gone {
		return out
	}
	if e, ok := narrow(before, after, words.Joined(parts)); ok {
		return []words.Edit{e}
	}
	return nil
}

// narrow leaves out the words at both ends of an edit that are the same before
// and after, such as around a line break that moved. A side without another
// word is empty then, whatever blanks it had. It reports false if both are.
func narrow(before, after string, e words.Edit) (words.Edit, bool) {
	old, new := before[e.OldStart:e.OldEnd], after[e.NewStart:e.NewEnd]
	was, is := fields(old), fields(new)
	word := func(s string, at [2]int) string { return s[at[0]:at[1]] }
	first := 0
	for first < len(was) && first < len(is) && word(old, was[first]) == word(new, is[first]) {
		first++
	}
	last := 0
	for last < len(was)-first && last < len(is)-first && word(old, was[len(was)-1-last]) == word(new, is[len(is)-1-last]) {
		last++
	}
	if first+last == len(was) && first+last == len(is) {
		return e, false
	}
	if first > 0 {
		e.OldStart += was[first-1][1]
		e.NewStart += is[first-1][1]
	}
	if last > 0 {
		e.OldEnd -= len(old) - was[len(was)-last][0]
		e.NewEnd -= len(new) - is[len(is)-last][0]
	}
	if first+last == len(was) {
		e.OldEnd = e.OldStart
	}
	if first+last == len(is) {
		e.NewEnd = e.NewStart
	}
	return e, true
}

// fields returns where each word of s starts and ends. As in Words, a letter of
// a script without blanks is a word.
func fields(s string) [][2]int {
	var out [][2]int
	start := -1
	end := func(at int) {
		if start >= 0 {
			out = append(out, [2]int{start, at})
			start = -1
		}
	}
	for i, r := range s {
		switch {
		case isBlank(r):
			end(i)
		case alone(r):
			end(i)
			out = append(out, [2]int{i, i + utf8.RuneLen(r)})
		case start < 0:
			start = i
		}
	}
	end(len(s))
	return out
}

func appendStretch(list []stretch, s string, start, end int) []stretch {
	part := strings.TrimLeftFunc(s[start:end], isBlank)
	start = end - len(part)
	end = start + len(strings.TrimRightFunc(part, isBlank))
	if start == end {
		return list
	}
	return append(list, stretch{start, end})
}

// quote sets the excerpt of l to the part of a new text that matters: the
// finding in it, or else its first added word.
func (c *comparison) quote(l *line, text string, added []stretch) {
	f, ok := c.found[text]
	if !ok {
		quoteFrom(&l.Line, text, added, added[0].start, 0)
		return
	}
	l.finding = notice
	if f.High {
		l.finding = high
	}
	end := f.End
	// Up to the end of the word.
	if i := strings.IndexFunc(text[end:], isBlank); i >= 0 {
		end += i
	} else {
		end = len(text)
	}
	start := f.Start
	if single(text[start:end]) == "" {
		// Blanks at the end of the text, which show as nothing.
		start, end = added[0].start, 0
	}
	quoteFrom(&l.Line, text, added, start, end)
}

// quoteFrom quotes the stretch that start is in, from there on and at least up
// to end. Text between the stretches is not new, so it is neither quoted nor
// counted.
func quoteFrom(l *Line, text string, stretches []stretch, start, end int) {
	found := false
	for _, s := range stretches {
		if found || s.end <= start || s.start >= max(end, start+1) {
			l.Hidden += length(text[s.start:s.end])
			continue
		}
		found = true
		end = max(end, s.end)
		if s.start < start {
			// With the blank between the two, if there is one.
			l.Hidden += length(text[s.start:end]) - length(text[start:end])
			l.Lead = lead(text[s.start:start])
		}
	}
	l.Detail = single(text[start:end])
}

// lead returns the last words of s. It ends in a space if s ends in a blank.
func lead(s string) string {
	start, n := len(s), 0
	// From the end, because s can be megabytes long.
	for rest := strings.TrimRightFunc(s, isBlank); rest != ""; {
		i := strings.LastIndexFunc(rest, isBlank)
		word := rest
		if i >= 0 {
			_, size := utf8.DecodeRuneInString(rest[i:])
			word = rest[i+size:]
		}
		if n += utf8.RuneCountInString(word) + 1; n > maxLead {
			break
		}
		start = len(rest) - len(word)
		rest = strings.TrimRightFunc(rest[:start], isBlank)
	}
	words := single(s[start:])
	if last, _ := utf8.DecodeLastRuneInString(s); isBlank(last) && words != "" {
		words += " "
	}
	return words
}

// single returns s with every run of blanks as one space, and none around it.
func single(s string) string { return strings.Join(strings.FieldsFunc(s, isBlank), " ") }

func length(s string) int { return utf8.RuneCountInString(single(s)) }

// value returns a JSON value for a line, and the name to quote if it is not
// safe to show among fixed words.
func value(v jsontext.Value) (text string, names []string) {
	switch {
	case v == nil:
		return "none", nil
	case v.Kind() == '"':
		return "%q", []string{catalog.Text(v)}
	case v.Kind() == 't', v.Kind() == 'f', v.Kind() == 'n', v.Kind() == '0' && len(v) <= 20:
		return string(v), nil
	}
	return "%q", []string{string(v)}
}

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return strconv.Itoa(n) + " " + what + "s"
}
