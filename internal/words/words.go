// Package words compares two texts word by word. It does no I/O.
package words

// Edit is one changed stretch, as byte ranges in the two texts.
type Edit struct{ OldStart, OldEnd, NewStart, NewEnd int }

const (
	// maxCells bounds the comparison of one pair of texts. Larger edits become
	// one change.
	maxCells = 4_000_000
	// maxTotal bounds it for a whole review, so an export full of long strings
	// cannot stall the review. Once it is spent, every further changed string
	// shows as one change.
	maxTotal = 64_000_000
	// joinGap is how many unchanged tokens may sit between two edits that are
	// still easier to read as one: a space, a word and a space.
	joinGap = 3
)

// Budget limits the comparisons of one review. The zero value is a full one.
type Budget struct{ spent int }

// Diff finds the changed stretches between two texts, in order. It returns
// none if the texts are equal, and one that covers the whole changed stretch
// when a comparison would cost more than the budget has left.
func (b *Budget) Diff(before, after string) []Edit {
	var edits []Edit
	for _, parts := range b.DiffParts(before, after) {
		edits = append(edits, Joined(parts))
	}
	return edits
}

// DiffParts is Diff with the parts of each edit, which have a few unchanged
// words between them.
func (b *Budget) DiffParts(before, after string) [][]Edit {
	old, new := Split(before), Split(after)
	edits := b.diff(old, new)
	// The edits count tokens and are in order, so one pass gives the bytes.
	o, n := offsets{list: old}, offsets{list: new}
	for _, parts := range edits {
		for i, e := range parts {
			parts[i] = Edit{o.at(e.OldStart), o.at(e.OldEnd), n.at(e.NewStart), n.at(e.NewEnd)}
		}
	}
	return edits
}

// Joined is the edit from the first part to the last.
func Joined(parts []Edit) Edit {
	first, last := parts[0], parts[len(parts)-1]
	return Edit{first.OldStart, last.OldEnd, first.NewStart, last.NewEnd}
}

// offsets turns growing token positions into byte positions.
type offsets struct {
	list        []string
	token, byte int
}

func (o *offsets) at(token int) int {
	for ; o.token < token; o.token++ {
		o.byte += len(o.list[o.token])
	}
	return o.byte
}

// Split cuts text into alternating words and blank runs.
func Split(s string) []string {
	var out []string
	start := 0
	for i := 1; i < len(s); i++ {
		if isBlank(s[i]) != isBlank(s[i-1]) {
			out = append(out, s[start:i])
			start = i
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

func isBlank(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }

// diff compares two token lists and returns the parts of each edit in tokens.
func (b *Budget) diff(before, after []string) [][]Edit {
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
	if rows == 0 || cols == 0 || need > maxCells || need > int64(maxTotal-b.spent) {
		return [][]Edit{{{start, oldEnd, start, newEnd}}}
	}
	b.spent += int(need)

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

	var edits [][]Edit
	for i, j := 0, 0; i < rows || j < cols; {
		if i < rows && j < cols && before[start+i] == after[start+j] {
			i++
			j++
			continue
		}
		e := Edit{start + i, start + i, start + j, start + j}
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
		e.OldEnd, e.NewEnd = start+i, start+j
		if n := len(edits); n > 0 && e.OldStart-Joined(edits[n-1]).OldEnd <= joinGap {
			edits[n-1] = append(edits[n-1], e)
		} else {
			edits = append(edits, []Edit{e})
		}
	}
	return edits
}
