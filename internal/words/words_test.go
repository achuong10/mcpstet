package words

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// apply replaces the edited stretches of before with those of after.
func apply(before, after string, edits []Edit) string {
	var out strings.Builder
	at := 0
	for _, e := range edits {
		out.WriteString(before[at:e.OldStart])
		out.WriteString(after[e.NewStart:e.NewEnd])
		at = e.OldEnd
	}
	out.WriteString(before[at:])
	return out.String()
}

// The review shows edits instead of the whole text, so applying them to the old
// text must give exactly the new text.
func FuzzWordEdits(f *testing.F) {
	f.Add("read the file now", "read every file right now")
	f.Add("", "a")
	f.Add("a  b", "a b")
	f.Add("x y z x y z", "z y x")
	f.Add("é \u00a0 a", "é a")
	f.Fuzz(func(t *testing.T, before, after string) {
		if strings.Join(Split(before), "") != before {
			t.Fatal("tokens lost text")
		}
		edits := new(Budget).Diff(before, after)
		if (len(edits) == 0) != (before == after) {
			t.Fatal("edits and equality disagree")
		}
		for i, e := range edits {
			if i > 0 && (e.OldStart <= edits[i-1].OldEnd || e.NewStart <= edits[i-1].NewEnd) {
				t.Fatalf("edits touch or are out of order: %v", edits)
			}
		}
		if got := apply(before, after, edits); got != after {
			t.Fatalf("edits give %q, want %q", got, after)
		}
		parts := new(Budget).DiffParts(before, after)
		if got := apply(before, after, slices.Concat(parts...)); got != after || len(parts) != len(edits) {
			t.Fatalf("%d edits have parts for %d and give %q, want %q", len(edits), len(parts), got, after)
		}
	})
}

func TestHugeTextIsOneEdit(t *testing.T) {
	// With 32,770 words, 65,540 x 65,540 cells wrap to a small number in a
	// 32-bit int.
	for _, count := range []int{3000, 32_770} {
		words := func(prefix string) string {
			return "start " + strings.Repeat(prefix+" ", count) + "end"
		}
		before, after := words("a"), words("b")
		edits := new(Budget).Diff(before, after)
		if len(edits) != 1 {
			t.Errorf("%d words: got %d edits, want 1", count, len(edits))
		}
		if apply(before, after, edits) != after {
			t.Errorf("%d words: the single edit does not give the new text", count)
		}
	}
}

func TestBudgetIsShared(t *testing.T) {
	before, after := "a b c d e f g", "a x c d e f y"
	b := Budget{spent: maxTotal}
	if n := len(b.Diff(before, after)); n != 1 {
		t.Errorf("with nothing left: got %d edits, want 1", n)
	}
	// After the shared "a ", 11 tokens on each side need 12 x 12 cells.
	b = Budget{spent: maxTotal - 1000}
	if n := len(b.Diff(before, after)); n != 2 || b.spent != maxTotal-1000+144 {
		t.Errorf("got %d edits and %d cells spent, want 2 and 144", n, b.spent-(maxTotal-1000))
	}
}

// An edit joins changes with few words between them, and its parts leave those
// words out.
func TestDiffParts(t *testing.T) {
	before, after := "Only read if asked. Return all of its comments.", "read Return all of its comments now."
	var b Budget
	var got []string
	for _, parts := range b.DiffParts(before, after) {
		e := Joined(parts)
		line := fmt.Sprintf("%q %q:", before[e.OldStart:e.OldEnd], after[e.NewStart:e.NewEnd])
		for _, p := range parts {
			line += fmt.Sprintf(" %q %q", before[p.OldStart:p.OldEnd], after[p.NewStart:p.NewEnd])
		}
		got = append(got, line)
	}
	want := []string{
		`"Only read if asked. " "read ": "Only " "" "if asked. " ""`,
		`"comments." "comments now.": "comments." "comments now."`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
