package display

import (
	"unicode/utf8"

	"github.com/alx-chuong/mcpstet/internal/words"
)

// contextRunes is roughly how much unchanged text to show on each side.
const contextRunes = 40

// hunks groups edits whose unchanged text in between is short enough to show
// in full. Context then never runs into a neighboring edit, so text shown as
// unchanged is always unchanged.
func hunks(edits []words.Edit, after string) [][]words.Edit {
	var out [][]words.Edit
	for i, e := range edits {
		if i > 0 && utf8.RuneCountInString(after[edits[i-1].NewEnd:e.NewStart]) <= 2*contextRunes {
			out[len(out)-1] = append(out[len(out)-1], e)
			continue
		}
		out = append(out, []words.Edit{e})
	}
	return out
}

// textBefore returns whole words ending at end and starting no earlier than
// limit, and whether more text precedes.
func textBefore(s string, limit, end int) (text string, more bool) {
	list := words.Split(s[limit:end])
	at := end
	for i, n := len(list)-1, 0; i >= 0 && n < contextRunes; i-- {
		at -= len(list[i])
		n += utf8.RuneCountInString(list[i])
	}
	return s[at:end], at > 0
}

// textAfter returns whole words from start and ending no later than limit, and
// whether more text follows.
func textAfter(s string, start, limit int) (text string, more bool) {
	at, n := start, 0
	for _, word := range words.Split(s[start:limit]) {
		if n >= contextRunes {
			break
		}
		at += len(word)
		n += utf8.RuneCountInString(word)
	}
	return s[start:at], at < len(s)
}
