package display

import (
	"encoding/json/jsontext"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/alx-chuong/mcpstet/internal/ability"
)

// NewWords is one text of a changed tool, or the instructions, with the words
// that are new in it and those that went. A summary shows them if there are
// few, because no rule can say what they mean.
type NewWords struct {
	// Label says where the text is. The last one can instead count the words
	// that went and that the row has no room for. It has no pieces.
	Label Sentence
	// Pieces are the new words in order. Around words that went, they also have
	// those and some of the text that stayed. They are untrusted, with hidden
	// characters made visible, and have no line breaks.
	Pieces []Piece

	// added and removed are the new words and those that went alone, for a
	// terminal, which cannot cross words out. They are untrusted and not
	// escaped.
	added, removed string
}

// between stands for text that is left out between two shown stretches.
const between = " … "

// room is how many words a row of new words still has for the ones that went,
// and for the ones around them that stayed. more counts those that went without
// new ones in their place and did not fit.
type room struct{ gone, same, more int }

// newWords returns the words that are new or went in every changed tool and in
// changed instructions, if at most [ability.MaxNew] are new. If none is new, at
// most that many went. A new tool has none, because all of its text is new.
func (r Review) newWords() []NewWords {
	if r.First {
		return nil
	}
	added, gone := 0, 0
	for _, it := range r.Items {
		if it.changed() {
			for l := range it.every() {
				added += l.Words
				gone += l.Gone
			}
		}
	}
	if added > ability.MaxNew || added == 0 && (gone == 0 || gone > ability.MaxNew) {
		return nil
	}
	left := room{gone: ability.MaxNew, same: ability.MaxNew}
	var out []NewWords
	for _, it := range r.Items {
		if !it.changed() {
			continue
		}
		for l := range it.every() {
			for _, t := range l.Texts {
				if w := it.newWords(t, &left); w.Pieces != nil {
					out = append(out, w)
				}
			}
		}
	}
	if left.more > 0 {
		// One number for all of them, so that many small cuts cannot fill the
		// summary.
		out = append(out, NewWords{Label: Sentence{Text: "and " + plural(left.more, "other word") + " removed"}})
	}
	return out
}

// changed reports whether the item is a tool or the instructions with an
// approved version.
func (it Item) changed() bool {
	return it.State == "changed" && (it.Title == "" || it.Title == TitleInstructions)
}

func (it Item) newWords(t ability.ChangedText, left *room) NewWords {
	var spots []spot
	for _, f := range it.source.found {
		if f.Path == t.Path && f.Text == t.After && f.Start < f.End {
			spots = append(spots, spot{f.Start, f.End, riskOf(f)})
		}
	}
	w := NewWords{Label: it.where(t.Path)}
	w.Pieces, w.added, w.removed = left.pieces(t, spots)
	return w
}

// where names the place of a text in fixed words.
func (it Item) where(path jsontext.Pointer) Sentence {
	if it.Title == TitleInstructions {
		return Sentence{Text: "Instructions for your AI"}
	}
	s := Sentence{Text: "%q", Names: []string{it.Names[0]}}
	if path == "" {
		return s // only the tool is known
	}
	switch area, name, _ := place(slices.Collect(path.Tokens())); area {
	case "Description":
	case "Input":
		s.Text += ", input %q"
		s.Names = append(s.Names, name)
	case "All inputs":
		s.Text += ", rules for all inputs"
	case "Title":
		s.Text += ", name that people see"
	case "Output", "Whole output":
		s.Text += ", what it sends back"
	default:
		s.Text += ", other settings"
	}
	return s
}

var (
	blankRuns = regexp.MustCompile(`[ \t\r\n]+`)
	// codeRuns are four or more hidden characters in a row, as Clean writes
	// them. A blank that is not a plain one is among them, and counts as no word.
	codeRuns = regexp.MustCompile(`(?:\\u\{[0-9a-f]+\}){4,}`)
)

// oneLine shows text of a server in one line, with hidden characters visible.
// A long run of them is a number, so that it cannot fill the summary.
func oneLine(s string) string {
	s = codeRuns.ReplaceAllStringFunc(Clean(s), func(run string) string {
		return fmt.Sprintf(" ⟨%d hidden characters⟩ ", strings.Count(run, "{"))
	})
	return blankRuns.ReplaceAllString(s, " ")
}

// pieces cuts a text into what a summary shows of it. A stretch that is only
// new stands alone. A stretch that replaces words comes with them and with a
// little of the text around it, as far as the row has room.
func (left *room) pieces(t ability.ChangedText, spots []spot) (list []Piece, added, removed string) {
	type stretch struct {
		start, end int // in the new text
		old        string
	}
	var all []stretch
	for _, e := range t.Edits {
		s := stretch{e.NewStart, e.NewEnd, t.Before[e.OldStart:e.OldEnd]}
		if !blank(s.old) || !blank(t.After[s.start:s.end]) {
			all = append(all, s)
		}
	}
	// add puts a piece after the others, with one blank between two at most.
	add := func(p Piece) {
		n := len(list)
		if n == 0 || strings.HasSuffix(list[n-1].Text, " ") {
			p.Text = strings.TrimLeft(p.Text, " ")
		}
		switch {
		case p.Text == "":
		case n > 0 && p == (Piece{Text: p.Text}) && list[n-1] == (Piece{Text: list[n-1].Text}):
			list[n-1].Text += p.Text
		default:
			list = append(list, p)
		}
	}
	plain := func(text string) { add(Piece{Text: text}) }
	// trim takes the blanks from the end of what is there.
	trim := func() {
		for n := len(list); n > 0; n = len(list) {
			if list[n-1].Text = strings.TrimRight(list[n-1].Text, " "); list[n-1].Text != "" {
				return
			}
			list = list[:n-1]
		}
	}
	// same returns unchanged text if the row has room for its words.
	same := func(text string) string {
		n := ability.Words(text)
		if n > left.same {
			return ""
		}
		left.same -= n
		return text
	}
	var news, olds []string
	at := 0 // where the text that no piece shows yet starts
	for i, s := range all {
		replaced, text := !blank(s.old), t.After[s.start:s.end]
		if n := ability.Words(s.old); blank(text) && n > left.gone {
			left.more += n
			continue
		}
		switch lead := t.After[at:s.start]; {
		case replaced:
			shown, _ := textBefore(t.After, at, s.start)
			shown = same(shown)
			if !blank(lead[:len(lead)-len(shown)]) && (len(list) > 0 || shown != "") {
				plain(between)
			}
			plain(oneLine(shown))
		case len(list) > 0 && !blank(lead):
			plain(between)
		case len(list) > 0:
			plain(" ")
		}
		if replaced {
			n := ability.Words(s.old)
			old := fmt.Sprintf("⟨%s⟩", plural(n, "word"))
			if n <= left.gone {
				left.gone -= n
				old = oneSpace(s.old)
			}
			if startsBlank(s.old) {
				plain(" ")
			}
			add(Piece{Op: Removed, Text: oneLine(old)})
			olds = append(olds, old)
			if !blank(text) || endsBlank(s.old) {
				plain(" ")
			}
		}
		if !blank(text) {
			// A blank at an end of the stretch is not marked as new.
			if startsBlank(text) {
				plain(" ")
			}
			for _, p := range marked(Added, text, s.start, spots) {
				p.Text = oneLine(p.Text)
				add(p)
			}
			if endsBlank(text) {
				trim()
				plain(" ")
			}
			news = append(news, oneSpace(text))
		}
		at = s.end
		if !replaced {
			continue
		}
		limit := len(t.After)
		if i+1 < len(all) {
			limit = all[i+1].start
		}
		shown, _ := textAfter(t.After, s.end, limit)
		shown = same(shown)
		plain(oneLine(shown))
		at += len(shown)
		if i+1 == len(all) && shown != "" && !blank(t.After[at:]) {
			plain(between)
		}
	}
	trim()
	return list, strings.Join(news, between), strings.Join(olds, between)
}

func blank(s string) bool { return strings.TrimFunc(s, isBlank) == "" }

// oneSpace returns s with one space for every run of blanks, and none around
// it, so that padding cannot push a row of the terminal out of sight.
func oneSpace(s string) string { return strings.Join(strings.FieldsFunc(s, isBlank), " ") }

func startsBlank(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return isBlank(r)
}

func endsBlank(s string) bool {
	r, _ := utf8.DecodeLastRuneInString(s)
	return isBlank(r)
}

// Rest says how many changes Can leaves out, or is "".
func (s Summary) Rest() string {
	if s.More == 0 {
		return ""
	}
	rest := "and " + plural(s.More, "smaller change")
	if n := wordCount(s.MoreWords, s.MoreGone); n != "" {
		rest += ", with " + n
	}
	return rest
}

// wordCount says how many words are new and how many went, or is "".
func wordCount(added, gone int) string {
	switch {
	case added > 0 && gone > 0:
		return fmt.Sprintf("%s, %d removed", plural(added, "new word"), gone)
	case added > 0:
		return plural(added, "new word")
	case gone > 0:
		return plural(gone, "word") + " removed"
	}
	return ""
}

// Adds reports whether Words has a new word, and not only words that went.
func (s Summary) Adds() bool {
	return slices.ContainsFunc(s.Words, func(w NewWords) bool { return w.added != "" })
}

// QuestionWords stands before Words. It is no question, because they answer
// none.
func (s Summary) QuestionWords() string {
	if s.Adds() {
		return "The new words"
	}
	return "The removed words"
}
