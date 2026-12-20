package display

import (
	"strings"
	"unicode/utf8"
)

const (
	// maxCells bounds the word comparison of one string. Larger edits become
	// one change.
	maxCells = 4_000_000
	// maxReviewCells bounds it for a whole review, so an export full of long
	// strings cannot stall the review. Once it is spent, every further changed
	// string shows as one change.
	maxReviewCells = 64_000_000
	// joinGap is how many unchanged tokens may sit between two edits that are
	// still easier to read as one: a space, a word and a space.
	joinGap = 3
	// contextRunes is roughly how much unchanged text to show on each side.
	contextRunes = 40
)

// edit is one changed stretch, as token ranges in the old and new text.
type edit struct {
	oldStart, oldEnd int
	newStart, newEnd int
}

// tokens splits text into alternating words and blank runs.
func tokens(s string) []string {
	var out []string
	start := 0
	for i := 1; i < len(s); i++ {
		if isBlank(rune(s[i])) != isBlank(rune(s[i-1])) {
			out = append(out, s[start:i])
			start = i
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

// wordEdits finds the changed stretches between two token lists. The
// comparison takes its cells from *cells, and the whole changed stretch
// becomes one edit when they would run out.
func wordEdits(before, after []string, cells *int) []edit {
	start := 0
	for start < len(before) && start < len(after) && before[start] == after[start] {
		start++
	}
	oldEnd, newEnd := len(before), len(after)
	for oldEnd > start && newEnd > start && before[oldEnd-1] == after[newEnd-1] {
		oldEnd--
		newEnd--
	}
	if start == oldEnd && start == newEnd {
		return nil
	}
	rows, cols := oldEnd-start, newEnd-start
	// In 64 bits, because the product overflows a 32-bit int.
	need := int64(rows+1) * int64(cols+1)
	if rows == 0 || cols == 0 || need > maxCells || need > int64(*cells) {
		return []edit{{start, oldEnd, start, newEnd}}
	}
	*cells -= int(need)

	// common[i][j] is the longest common subsequence of before[i:] and after[j:].
	width := cols + 1
	common := make([]int32, (rows+1)*width)
	for i := rows - 1; i >= 0; i-- {
		for j := cols - 1; j >= 0; j-- {
			if before[start+i] == after[start+j] {
				common[i*width+j] = common[(i+1)*width+j+1] + 1
			} else {
				common[i*width+j] = max(common[(i+1)*width+j], common[i*width+j+1])
			}
		}
	}

	var edits []edit
	for i, j := 0, 0; i < rows || j < cols; {
		if i < rows && j < cols && before[start+i] == after[start+j] {
			i++
			j++
			continue
		}
		e := edit{start + i, start + i, start + j, start + j}
		for i < rows || j < cols {
			if i < rows && j < cols && before[start+i] == after[start+j] {
				break
			}
			if j == cols || i < rows && common[(i+1)*width+j] >= common[i*width+j+1] {
				i++
			} else {
				j++
			}
		}
		e.oldEnd, e.newEnd = start+i, start+j
		if n := len(edits); n > 0 && e.oldStart-edits[n-1].oldEnd <= joinGap {
			edits[n-1].oldEnd, edits[n-1].newEnd = e.oldEnd, e.newEnd
		} else {
			edits = append(edits, e)
		}
	}
	return edits
}

// hunks groups edits whose unchanged text in between is short enough to show
// in full. Context then never runs into a neighboring edit, so text shown as
// unchanged is always unchanged.
func hunks(edits []edit, after []string) [][]edit {
	var out [][]edit
	for i, e := range edits {
		if i > 0 && runes(after[edits[i-1].newEnd:e.newStart]) <= 2*contextRunes {
			out[len(out)-1] = append(out[len(out)-1], e)
			continue
		}
		out = append(out, []edit{e})
	}
	return out
}

// textBefore returns whole tokens ending at end and starting no earlier than
// limit, and whether more text precedes.
func textBefore(list []string, limit, end int) (text string, more bool) {
	i, n := end, 0
	for i > limit && n < contextRunes {
		i--
		n += utf8.RuneCountInString(list[i])
	}
	return strings.Join(list[i:end], ""), i > 0
}

// textAfter returns whole tokens from start and ending no later than limit,
// and whether more text follows.
func textAfter(list []string, start, limit int) (text string, more bool) {
	i, n := start, 0
	for i < limit && n < contextRunes {
		n += utf8.RuneCountInString(list[i])
		i++
	}
	return strings.Join(list[start:i], ""), i < len(list)
}

func runes(list []string) int {
	n := 0
	for _, s := range list {
		n += utf8.RuneCountInString(s)
	}
	return n
}
