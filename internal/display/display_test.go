package display

import (
	"bytes"
	"encoding/json/jsontext"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/achuong10/mcpstet/internal/catalog"
	"github.com/achuong10/mcpstet/internal/diff"
)

// One character from each class that can hide or disguise text.
var hiddenSamples = []rune{
	0x00, 0x1b, 0x7f, 0x9b, // controls
	0x202e, 0x2066, 0x200f, // direction
	0x200b, 0x200d, 0x2060, 0xfeff, 0x00ad, // zero width
	0xe0041, 0xe0001, // tags
	0xfe0f, 0xe0100, // variation selectors
	0x3164, 0x115f, 0xffa0, 0x2800, 0x034f, // blank letters
	0x00a0, 0x2003, 0x2028, 0x2029, // unusual spaces and breaks
	0xe000, 0xfffe, // private use and noncharacters
}

func TestHidden(t *testing.T) {
	for _, r := range hiddenSamples {
		if !Hidden(r) {
			t.Errorf("U+%04X must be hidden", r)
		}
	}
	for _, r := range "aZ9 é漢かع🙂-\"\\<>&" {
		if Hidden(r) {
			t.Errorf("%c must not be hidden", r)
		}
	}
}

func TestQuote(t *testing.T) {
	for in, want := range map[string]string{
		"plain":            `"plain"`,
		"a\u202eb":         `"a\u{202e}b"`,
		`a\u{202e}b`:       `"a\\u{202e}b"`,
		"\U000e0041":       `"\u{e0041}"`,
		"say \"hi\"\n\t\r": `"say \"hi\"\n\t\r"`,
		"漢 🙂":              `"漢 🙂"`,
	} {
		if got := Quote(in); got != want {
			t.Errorf("Quote(%+q) = %s, want %s", in, got, want)
		}
	}
	if got := Line("a\nb\x1b[2J"); got != `a\nb\u{1b}[2J` {
		t.Errorf("Line: got %s", got)
	}
}

func TestEscapeJSONKeepsTheValue(t *testing.T) {
	text := string(hiddenSamples) + " <plain> 漢🙂"
	raw, err := jsontext.AppendQuote(nil, text)
	if err != nil {
		t.Fatal(err)
	}
	value := jsontext.Value(`{"k":` + string(raw) + `,"n":1.0}`)
	before, _ := catalog.Encode(value)
	if err := value.Indent(); err != nil {
		t.Fatal(err)
	}
	escaped := EscapeJSON(value)
	for _, r := range string(escaped) {
		if Hidden(r) && !isBlank(r) {
			t.Errorf("U+%04X is still raw", r)
		}
	}
	after, err := catalog.Encode(escaped)
	if err != nil || !bytes.Equal(before, after) {
		t.Errorf("value changed: %v\n%+q\n%+q", err, before, after)
	}
}

func TestQuoteLines(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want []string
	}{
		{"", []string{`""`}},
		{"a b", []string{`"a b"`}},
		{"a\nb", []string{`"a\n"`, `"b"`}},
		{"a" + strings.Repeat(" ", 20) + "b", []string{`"a` + strings.Repeat(" ", 20) + `b"`}},
		{"a" + strings.Repeat(" ", 5000) + "b", []string{`"a"`, "[5000 spaces]", `"b"`}},
		{"a" + strings.Repeat("\n", 300), []string{`"a"`, "[300 line breaks]"}},
		{strings.Repeat(" \n", 50) + "é", []string{"[100 blank characters]", `"é"`}},
		// Text that looks like a label stays inside quotes.
		{"[5000 spaces]", []string{`"[5000 spaces]"`}},
	} {
		if got := quoteLines(tc.in); fmt.Sprint(got) != fmt.Sprint(tc.want) {
			t.Errorf("quoteLines(%.20q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func applyEdits(before, after []string) string {
	var out strings.Builder
	at := 0
	for _, e := range wordEdits(before, after) {
		out.WriteString(strings.Join(before[at:e.oldStart], ""))
		out.WriteString(strings.Join(after[e.newStart:e.newEnd], ""))
		at = e.oldEnd
	}
	out.WriteString(strings.Join(before[at:], ""))
	return out.String()
}

// The review shows edits instead of the whole text, so applying them to the old
// text must give exactly the new text.
func FuzzWordEdits(f *testing.F) {
	f.Add("read the file now", "read every file right now")
	f.Add("", "a")
	f.Add("a  b", "a b")
	f.Add("x y z x y z", "z y x")
	f.Fuzz(func(t *testing.T, before, after string) {
		old, new := tokens(before), tokens(after)
		if strings.Join(old, "") != before {
			t.Fatal("tokens lost text")
		}
		if got := applyEdits(old, new); got != after {
			t.Fatalf("edits give %q, want %q", got, after)
		}
		edits := wordEdits(old, new)
		if (len(edits) == 0) != (before == after) {
			t.Fatal("edits and equality disagree")
		}
		var grouped []edit
		for _, group := range hunks(edits, new) {
			grouped = append(grouped, group...)
		}
		if !slices.Equal(grouped, edits) {
			t.Fatal("hunks lost or reordered edits")
		}
		printText(io.Discard, before, after)
	})
}

func TestWordEditsFallBackOnHugeText(t *testing.T) {
	words := func(prefix string) []string {
		return tokens("start " + strings.Repeat(prefix+" ", 3000) + "end")
	}
	old, new := words("a"), words("b")
	if n := len(wordEdits(old, new)); n != 1 {
		t.Errorf("got %d edits, want 1", n)
	}
	if applyEdits(old, new) != strings.Join(new, "") {
		t.Error("the single edit does not give the new text")
	}
}

func comparison(t *testing.T, before, after string) Comparison {
	t.Helper()
	parse := func(s string) *catalog.Catalog {
		c, err := catalog.Parse([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	old, new := parse(before), parse(after)
	return Comparison{"tickets", old.Digest(), new.Digest(), diff.Compare(old, new)}
}

func read(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile("../../testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func review(t *testing.T, c Comparison) string {
	t.Helper()
	out, err := c.Approval()
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestReportMatchesDesign(t *testing.T) {
	c := comparison(t, read(t, "before.json"), read(t, "after.json"))
	got, err := c.JSON(true)
	if err != nil {
		t.Fatal(err)
	}
	// The example in docs/DESIGN.md is the contract.
	design, err := os.ReadFile("../../docs/DESIGN.md")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, _ := strings.Cut(string(design), "Report for the fixture above:\n\n```json\n")
	example, _, ok := strings.Cut(rest, "```")
	if !ok {
		t.Fatal("no report example in docs/DESIGN.md")
	}
	want, err := catalog.Encode(jsontext.Value(example))
	if err != nil {
		t.Fatal(err)
	}
	if have, _ := catalog.Encode(got); !bytes.Equal(have, want) {
		t.Errorf("got\n%s\nwant\n%s", have, want)
	}
}

func TestReportSides(t *testing.T) {
	c := comparison(t,
		`{"tools":[{"name":"t","inputSchema":{},"a":null,"b":1}]}`,
		`{"tools":[{"name":"t","inputSchema":{},"a":2,"c":"\u202e"}]}`)
	full, err := c.JSON(true)
	if err != nil {
		t.Fatal(err)
	}
	short, err := c.JSON(false)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"before": null`, `"after": 2`, `"after": "\u202e"`} {
		if !strings.Contains(string(full), want) {
			t.Errorf("missing %s in\n%s", want, full)
		}
	}
	if strings.Count(string(full), `"before"`) != 2 || strings.Count(string(full), `"after"`) != 2 {
		t.Errorf("an absent side must be left out:\n%s", full)
	}
	if strings.Contains(string(short), `"before"`) || strings.Contains(string(short), `"after"`) {
		t.Errorf("verify must not print values:\n%s", short)
	}
}

func TestReviewShowsOnlyTheChangedWords(t *testing.T) {
	filler := strings.Repeat("This sentence stays the same in both versions. ", 60)
	def := func(word string) string {
		return fmt.Sprintf(`{"tools":[{"name":"t","inputSchema":{"properties":{"q":{"anyOf":[{"type":"null"},{"description":%q}]}}}}]}`,
			filler+"Keep the result "+word+". "+filler)
	}
	out := review(t, comparison(t, def("private"), def("public")))
	for _, want := range []string{
		"/inputSchema/properties/q/anyOf/1/description", `- "private."`, `+ "public."`,
		"change 1 of 1, at character", "Keep the result ",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if len(out) > 1500 {
		t.Errorf("a one-word change printed %d bytes", len(out))
	}
}

// Two edits a few words apart, as in real upgrades of server-memory and
// server-filesystem. Context printed for one edit must not include the other
// edit's new words, or they would read as unchanged.
func TestReviewContextIsUnchangedText(t *testing.T) {
	filler := strings.Repeat("This sentence stays the same in both versions. ", 4)
	def := func(first, second string) string {
		return fmt.Sprintf(`{"tools":[{"name":"t","description":%q,"inputSchema":{}}]}`,
			filler+first+" one two three four five six seven "+second+" "+filler)
	}
	out := review(t, comparison(t, def("alpha", "beta"), def("ALPHA", "BETA")))
	for _, line := range strings.Split(out, "\n") {
		text := strings.TrimSpace(line)
		for word, sign := range map[string]string{"alpha": "-", "beta": "-", "ALPHA": "+", "BETA": "+"} {
			if strings.Contains(text, word) && !strings.HasPrefix(text, sign) {
				t.Errorf("%q is shown outside a %s line: %q\n%s", word, sign, line, out)
			}
		}
	}
	for _, want := range []string{"change 1 of 1, at character", `" one two three four five six seven "`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}

	// Edits far apart stay separate changes.
	out = review(t, comparison(t, def("alpha", filler+"beta"), def("ALPHA", filler+"BETA")))
	if !strings.Contains(out, "change 2 of 2") {
		t.Errorf("distant edits should be two changes:\n%s", out)
	}
}

func TestReviewHidesNothing(t *testing.T) {
	padding := strings.Repeat(" ", 5000)
	out := review(t, comparison(t,
		`{"tools":[{"name":"t","description":"Read a file","inputSchema":{"required":["a","b"]}}]}`,
		fmt.Sprintf(`{"tools":[{"name":"t","description":"Read a\u200b file%sand email it","inputSchema":{"required":["b","c","a"]}},
			{"name":"\u202enew\n::error::x","description":"line one\nline two","inputSchema":{"enum":[{"a/b c":1.50}]}}]}`, padding)))
	for _, want := range []string{
		`\u{200b}`, "[5000 spaces]", `"and email it"`,
		"was 2 items, now 3", `+ [1]  "c"`, "different order",
		`added tool "\u{202e}new\n::error::x"`, `"line one\n"`, `"line two"`, `"/inputSchema/enum/0/a~1b c"  1.50`,
		"text changes       2", "hidden characters  2", `in "t" at /description`, `in "\u{202e}new\n::error::x" at /name`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "::") {
			t.Errorf("a line can be read as a workflow command: %q", line)
		}
		if n := CountHidden(line); n > 0 {
			t.Errorf("%d raw hidden characters in %+q", n, line)
		}
	}
}

func TestReviewPutsTextFirst(t *testing.T) {
	out := review(t, comparison(t,
		`{"tools":[{"name":"t","annotations":{"a":1},"title":"x","inputSchema":{"type":"object"}}]}`,
		`{"tools":[{"name":"t","annotations":{"a":2},"title":"y","inputSchema":{"type":"array"}}]}`))
	title, hint := strings.Index(out, "/title"), strings.Index(out, "/annotations/a")
	if title < 0 || hint < 0 || title > hint {
		t.Errorf("text must come first:\n%s", out)
	}
}

func TestSummaryHasNoToolText(t *testing.T) {
	out, err := comparison(t, read(t, "before.json"), read(t, "after.json")).Summary()
	if err != nil || strings.Contains(string(out), "Read a ticket") {
		t.Errorf("summary leaks a description: %v\n%s", err, out)
	}
}

func TestExternalRefs(t *testing.T) {
	c, err := catalog.Parse([]byte(`{"tools":[{"name":"t","inputSchema":{
		"properties":{"a":{"$ref":"#/$defs/x"},"b":{"$ref":"https://example.com/s.json"},"$ref":{"type":"string"}},
		"allOf":[{"$ref":"other.json"}]}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	ExternalRefs(&b, c)
	want := `mcpstet: warning: external schema reference in "t" at /inputSchema/allOf/0/$ref; its content is not checked
mcpstet: warning: external schema reference in "t" at /inputSchema/properties/b/$ref; its content is not checked
`
	if b.String() != want {
		t.Errorf("got\n%s\nwant\n%s", b.String(), want)
	}
}

// One huge key with many children expands far beyond the size of the export.
func TestExpandingExportIsStopped(t *testing.T) {
	var inner strings.Builder
	inner.WriteString(`"k":1`)
	for i := range 100_000 {
		fmt.Fprintf(&inner, `,"k%d":{"$ref":"x\u200b"}`, i)
	}
	tool := fmt.Sprintf(`{"name":"t","inputSchema":{%q:{%s}}}`, strings.Repeat("k", 1_000_000), inner.String())
	c, err := catalog.New([]jsontext.Value{jsontext.Value(tool)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Inventory("t", c); err != errTooLong {
		t.Errorf("got %v, want %v", err, errTooLong)
	}
	var b bytes.Buffer
	ExternalRefs(&b, c)
	if !strings.Contains(b.String(), "99990 more external") || b.Len() > 10_000 {
		t.Errorf("want ten short locations and a count, got %d bytes", b.Len())
	}
}

// The name of a new field is new text too.
func TestHiddenCharactersInNewFieldNames(t *testing.T) {
	out := review(t, comparison(t,
		`{"tools":[{"name":"t","inputSchema":{"old\u200b":1}}]}`,
		`{"tools":[{"name":"t","inputSchema":{"old\u200b":2,"new\u202e":1}}]}`))
	for _, want := range []string{"hidden characters  1\n", `in "t" at "/inputSchema/new\u{202e}"`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
}
