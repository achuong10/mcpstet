package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"flag"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/achuong10/mcpstet/internal/catalog"
	"github.com/achuong10/mcpstet/internal/diff"
	"github.com/achuong10/mcpstet/internal/display"
)

var update = flag.Bool("update", false, "write testdata/results.json again")

// madeUp packs testdata as a snapshot. drop, if any, leaves out lines.
func madeUp(t *testing.T, drop func(line string) bool) (folder string, from source) {
	t.Helper()
	folder = t.TempDir()
	from = source{Snapshot: "made up", Files: map[string]string{}}
	for _, name := range []string{serversFile, changesFile, toolsetsFile} {
		text, err := os.ReadFile(filepath.Join("testdata", strings.TrimSuffix(name, ".gz")))
		if err != nil {
			t.Fatal(err)
		}
		var b bytes.Buffer
		w := gzip.NewWriter(&b)
		for line := range strings.Lines(string(text)) {
			if drop == nil || !drop(line) {
				w.Write([]byte(line))
			}
		}
		w.Close()
		if err := os.WriteFile(filepath.Join(folder, name), b.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
		// How gzip packs may change with Go, so the hashes are not in the
		// saved results.
		sum := sha256.Sum256(b.Bytes())
		from.Files[name] = hex.EncodeToString(sum[:])
	}
	return folder, from
}

func evaluate(t *testing.T, from source, args ...string) (code int, out, errs string) {
	t.Helper()
	out = filepath.Join(t.TempDir(), "out")
	var stderr bytes.Buffer
	code = run(append(args, "-out", out), from, nil, nil, &stderr)
	return code, out, stderr.String()
}

var notFixed = regexp.MustCompile(`"(commit|date|(changes|servers|toolsets)\.jsonl\.gz)": "[^"]*"`)

func read(t *testing.T, file string) string {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The numbers in the saved file were checked by hand against the made-up data.
func TestResults(t *testing.T) {
	folder, from := madeUp(t, nil)
	code, out, errs := evaluate(t, from, "-data", folder)
	if code != exitSkipped || !strings.Contains(errs, "3 lines or changes were skipped") {
		t.Errorf("exit %d, %s", code, errs)
	}
	got := notFixed.ReplaceAllString(read(t, out), `"$1": ""`)
	const saved = "testdata/results.json"
	if *update {
		if err := os.WriteFile(saved, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if want := read(t, saved); got != want {
		t.Errorf("got\n%s", got)
	}

	_, again, _ := evaluate(t, from, "-data", folder)
	if read(t, again) != read(t, out) {
		t.Error("a second run gives other results")
	}
}

func TestNothingSkipped(t *testing.T) {
	folder, from := madeUp(t, func(line string) bool {
		return strings.Contains(line, `"id":99`) || strings.Contains(line, `"lost"`) || strings.Contains(line, `"toToolSetDigest":"twice"`)
	})
	if code, _, errs := evaluate(t, from, "-data", folder); code != exitOK || errs != "" {
		t.Errorf("exit %d, %s", code, errs)
	}
}

func TestChangedFile(t *testing.T) {
	for _, name := range []string{serversFile, changesFile, toolsetsFile} {
		folder, from := madeUp(t, nil)
		file := filepath.Join(folder, name)
		b := []byte(read(t, file))
		b[len(b)/2] ^= 1
		if err := os.WriteFile(file, b, 0o600); err != nil {
			t.Fatal(err)
		}
		code, out, errs := evaluate(t, from, "-data", folder)
		if _, err := os.Stat(out); code != exitFailed || !strings.Contains(errs, name+" is not the file of the snapshot") || err == nil {
			t.Errorf("exit %d, %s", code, errs)
		}
	}
}

func TestArguments(t *testing.T) {
	folder, from := madeUp(t, nil)
	for _, args := range [][]string{{}, {"-data", folder}, {"-out", "x"}, {"-data", folder, "-out", "x", "y"}, {"-data", folder, "-out", "x", "-sample", "-1"}, {"-data", folder, "-out", "x", "-half", "other"}, {"-other"}} {
		var stderr bytes.Buffer
		if code := run(args, from, nil, nil, &stderr); code != exitInvalid || stderr.Len() == 0 {
			t.Errorf("%q: exit %d", args, code)
		}
	}
	if code, _, errs := evaluate(t, from, "-data", folder, "-only", "other"); code != exitFailed || !strings.Contains(errs, `"other"`) {
		t.Errorf("exit %d, %s", code, errs)
	}
}

func TestSample(t *testing.T) {
	folder, from := madeUp(t, nil)
	code, out, errs := evaluate(t, from, "-data", folder, "-sample", "3")
	if code != exitOK {
		t.Fatal(code, errs)
	}
	names := func(part string) []string {
		entries, err := os.ReadDir(filepath.Join(out, part))
		if err != nil {
			t.Fatal(err)
		}
		var list []string
		for _, e := range entries {
			if e.IsDir() {
				list = append(list, e.Name())
			}
		}
		return list
	}
	chosen, stopped := names("read"), names("blocked")
	if len(chosen) != 3 || len(stopped) != 1 || !strings.HasPrefix(stopped[0], "001-00000005-") {
		t.Fatal(chosen, stopped)
	}
	if text := read(t, filepath.Join(out, "blocked", stopped[0], "1-difference.txt")); !strings.Contains(text, "what you read") {
		t.Error(text)
	}
	if text := read(t, filepath.Join(out, "blocked", stopped[0], "2-overview.txt")); !strings.Contains(text, "DANGER: 1 finding.") {
		t.Error(text)
	}
	lines := strings.Split(strings.TrimSpace(read(t, filepath.Join(out, "read", "labels.jsonl"))), "\n")
	if len(lines) != 3 || !strings.HasSuffix(lines[0], `"reader": "", "answer": "", "reason": "", "date": ""}`) {
		t.Errorf("%q", lines)
	}
	// The same seed picks the same ones, and another one does not have to.
	_, out, _ = evaluate(t, from, "-data", folder, "-sample", "3")
	if again := names("read"); !slices.Equal(again, chosen) {
		t.Error(chosen, again)
	}
}

func inputs(t *testing.T, before, after string) (int, any, string) {
	t.Helper()
	return acceptsLess(jsontext.Value(before), jsontext.Value(after), rand.New(rand.NewPCG(1, 1)))
}

func object(properties, rest string) string {
	return `{"type":"object","properties":{` + properties + `}` + rest + `}`
}

// A claim that a tool accepts less is wrong in each of these.
func TestWrongClaims(t *testing.T) {
	for name, tc := range map[string][2]string{
		"higher maximum":      {object(`"n":{"type":"integer","maximum":5}`, `,"required":["n"]`), object(`"n":{"type":"integer","maximum":6}`, `,"required":["n"]`)},
		"no maximum":          {object(`"n":{"type":"number","maximum":5}`, ""), object(`"n":{"type":"number"}`, "")},
		"lower minimum":       {object(`"n":{"type":"number","minimum":5}`, ""), object(`"n":{"type":"number","minimum":4}`, "")},
		"longer text":         {object(`"s":{"type":"string","maxLength":5}`, ""), object(`"s":{"type":"string","maxLength":500}`, "")},
		"another choice":      {object(`"s":{"enum":["a","b"]}`, ""), object(`"s":{"enum":["a","c"]}`, "")},
		"no pattern":          {object(`"s":{"type":"string","pattern":"^C[0-9]{3}$"}`, ""), object(`"s":{"type":"string"}`, "")},
		"another pattern":     {object(`"s":{"type":"string","pattern":"^C[0-9]{3}$"}`, ""), object(`"s":{"type":"string","pattern":"^C[0-9]{3,4}$"}`, "")},
		"another type":        {object(`"s":{"type":"string"}`, ""), object(`"s":{"type":["string","null"]}`, "")},
		"no longer required":  {object(`"s":{"type":"string"}`, `,"required":["s"]`), object(`"s":{"type":"string"}`, "")},
		"other inputs":        {object(`"s":{"type":"string"}`, `,"additionalProperties":false`), object(`"s":{"type":"string"}`, "")},
		"a branch more":       {object(`"s":{"anyOf":[{"type":"string"}]}`, ""), object(`"s":{"anyOf":[{"type":"string"},{"type":"integer"}]}`, "")},
		"behind a reference":  {object(`"s":{"$ref":"#/$defs/a"}`, `,"$defs":{"a":{"type":"integer","maximum":1}}`), object(`"s":{"$ref":"#/$defs/a"}`, `,"$defs":{"a":{"type":"integer","maximum":2}}`)},
		"longer list":         {object(`"l":{"type":"array","maxItems":2}`, ""), object(`"l":{"type":"array","maxItems":3}`, "")},
		"other things listed": {object(`"l":{"type":"array","items":{"type":"string"}}`, ""), object(`"l":{"type":"array","items":{"type":["string","integer"]}}`, "")},
	} {
		if n, proof, why := inputs(t, tc[0], tc[1]); proof == nil {
			t.Errorf("%s: no proof in %d inputs %s", name, n, why)
		}
		if n, proof, why := inputs(t, tc[1], tc[0]); proof != nil && name != "another choice" || n == 0 {
			t.Errorf("%s, the other way round: %s in %d inputs %s", name, show(proof), n, why)
		}
	}
}

// Lines about texts do not keep a tool out of the check, and others do.
func TestClaims(t *testing.T) {
	list := func(description, properties string) *catalog.Catalog {
		c, err := parse([]byte(`[{"name":"a","inputSchema":` + object(properties, `,"description":"`+description+`"`) + `}]`))
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	before := list("One.", `"n":{"type":"integer","maximum":9}`)
	for name, tc := range map[string]struct {
		after *catalog.Catalog
		tools int
	}{
		"less":            {list("One.", `"n":{"type":"integer","maximum":5}`), 1},
		"less, new text":  {list("Two.", `"n":{"type":"integer","maximum":5}`), 1},
		"less, new input": {list("One.", `"n":{"type":"integer","maximum":5},"m":{"type":"string"}`), 0},
		"new text":        {list("Two.", `"n":{"type":"integer","maximum":9}`), 0},
	} {
		r, err := display.NewReview("server", before, tc.after)
		if err != nil {
			t.Fatal(err)
		}
		got := claims("label", before, tc.after, r.Items)
		if len(got) != tc.tools || tc.tools == 1 && (got[0].inputs != wantInputs || got[0].proof != "" || got[0].unchecked != "") {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestNotChecked(t *testing.T) {
	const fine = `{"type":"object"}`
	for want, schema := range map[string]string{
		"another version of JSON Schema":           `{"$schema":"http://json-schema.org/draft-04/schema#","type":"object"}`,
		"the validator cannot read the new schema": object(`"s":{"$ref":"https://example.com/other.json"}`, ""),
		"no valid input could be made":             object(`"s":false`, `,"required":["s"]`),
	} {
		if n, proof, why := inputs(t, fine, schema); n != 0 || proof != nil || why != want {
			t.Errorf("%d %v %q, want %q", n, proof, why, want)
		}
	}
	for _, name := range []string{"http://json-schema.org/draft-07/schema#", "http://json-schema.org/draft-07/schema", "https://json-schema.org/draft/2020-12/schema"} {
		if n, _, why := inputs(t, fine, `{"$schema":"`+name+`","type":"object"}`); n != wantInputs {
			t.Errorf("%s: %d inputs, %s", name, n, why)
		}
	}
}

// The row of a new or a gone tool covers it. One that is not there must show.
func TestLeftOutTools(t *testing.T) {
	one := `{"name":"a","inputSchema":{"type":"object"}}`
	two := one + `,{"name":"b","description":"Two.","inputSchema":{"type":"object"}}`
	a, err := parse([]byte("[" + one + "]"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := parse([]byte("[" + two + "]"))
	if err != nil {
		t.Fatal(err)
	}
	for _, lists := range [][2]*catalog.Catalog{{a, b}, {b, a}} {
		r, err := display.NewReview("server", lists[0], lists[1])
		if err != nil {
			t.Fatal(err)
		}
		result := diff.Compare(lists[0], lists[1])
		if got := leftOut(result, r.Items); got != "" {
			t.Error(got)
		}
		if got := leftOut(result, nil); got != "b " {
			t.Errorf("%q", got)
		}
	}
}

// A line that is not there must show.
func TestLeftOut(t *testing.T) {
	list := func(description string) []byte {
		return []byte(`[{"name":"a","description":"` + description + `","inputSchema":{"type":"object","properties":{"x":{"type":"string"}}}}]`)
	}
	before, err := parse(list("One."))
	if err != nil {
		t.Fatal(err)
	}
	after, err := parse(list("Two."))
	if err != nil {
		t.Fatal(err)
	}
	r, err := display.NewReview("server", before, after)
	if err != nil {
		t.Fatal(err)
	}
	result := diff.Compare(before, after)
	if got := leftOut(result, r.Items); got != "" {
		t.Error(got)
	}
	r.Items[0].Lines = nil
	if got := leftOut(result, r.Items); got != "a /description" {
		t.Error(got)
	}
	if got := leftOut(result, nil); got != "a /description" {
		t.Error(got)
	}
}

// New "properties" are covered by a line for each input in them, and no less.
func TestLeftOutProperties(t *testing.T) {
	without, err := parse([]byte(`[{"name":"a","inputSchema":{"type":"object"}}]`))
	if err != nil {
		t.Fatal(err)
	}
	with, err := parse([]byte(`[{"name":"a","inputSchema":` + object(`"x":{"type":"string"},"y/z":{"type":"string"}`, "") + `}]`))
	if err != nil {
		t.Fatal(err)
	}
	for _, lists := range [][2]*catalog.Catalog{{without, with}, {with, without}} {
		r, err := display.NewReview("server", lists[0], lists[1])
		if err != nil {
			t.Fatal(err)
		}
		result := diff.Compare(lists[0], lists[1])
		if got := leftOut(result, r.Items); got != "" {
			t.Error(got)
		}
		it := &r.Items[0]
		for i := range it.Lines {
			lines := it.Lines
			it.Lines = slices.Delete(slices.Clone(lines), i, i+1)
			if strings.Contains(string(lines[i].Paths[0]), "/properties/") && leftOut(result, r.Items) != "a /inputSchema/properties" {
				t.Errorf("without %v nothing is left out", lines[i].Paths)
			}
			it.Lines = lines
		}
	}
}

func TestHalf(t *testing.T) {
	folder, from := madeUp(t, nil)
	_, out, _ := evaluate(t, from, "-data", folder, "-half", tuning)
	var r results
	if err := json.Unmarshal([]byte(read(t, out)), &r); err != nil {
		t.Fatal(err)
	}
	if r.Half != tuning || r.Servers != 1 || r.Changes != 1 {
		t.Errorf("%+v", r)
	}
	for _, p := range r.Results {
		if want := p.Half == tuning && p.Group != packages; (p.Count == 1) != want {
			t.Errorf("%+v", p)
		}
	}
}

func TestCut(t *testing.T) {
	for text, want := range map[string]bool{
		`new text "a \" +5 b"`:                                  false,
		`new text "a b" +5`:                                     true,
		`[1] "a"  changed  (+2 lines)`:                          true,
		`[1] "+3" and "+4"  changed`:                            false,
		"Not opened yet: 2 of 2":                                false,
		"new names \"a\" \"b\" +12\nother":                      true,
		"accepts more: \"a\" and 2 more values":                 true,
		"new text \"a\"\n      in 3 places\n[2] \"b\"  changed": true,
		"removed text \"in 3 places\" in 2 places":              true,
		"new text in 3 places:\n      \"a\" \"b\"":              false,
	} {
		if got := cut([]byte(text)); got != want {
			t.Errorf("%q: %v", text, got)
		}
	}
}

func TestShownWhole(t *testing.T) {
	list := func(text string) *catalog.Catalog {
		c, err := parse([]byte(`[{"name":"a","description":"` + text + `","inputSchema":{"type":"object"}}]`))
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	for words, want := range map[int]bool{100: true, 1000: false} {
		after := strings.TrimSpace(strings.Repeat("word ", words))
		m := measure(&change{}, lists{before: list(""), after: list(after), servedNow: []byte("[]")})
		if m.err != nil || !m.oneScreen || m.whole != want {
			t.Errorf("%d words: %+v", words, m)
		}
	}
}

// An item that comes on the next page is not on one screen.
func TestOneScreen(t *testing.T) {
	list := func(n int, text string) *catalog.Catalog {
		var tools []string
		for i := range n {
			tools = append(tools, fmt.Sprintf(`{"name":"tool%02d","description":"Text%s","inputSchema":{"type":"object"}}`, i, strings.Repeat(text, i+1)))
		}
		if text == "" {
			tools = append(tools, `{"name":"zz_old","description":"Text","inputSchema":{"type":"object"}}`)
		}
		c, err := parse([]byte("[" + strings.Join(tools, ",") + "]"))
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	seen := map[bool]bool{}
	for n := 1; n < 30; n++ {
		l := lists{before: list(n, ""), after: list(n, " x"), servedNow: []byte("[]")}
		r, err := display.NewReview("server", l.before, l.after)
		if err != nil {
			t.Fatal(err)
		}
		screen, _ := r.Overview(width, height, 0, make([]bool, len(r.Items)))
		want := bytes.Contains(screen, []byte("zz_old"))
		if m := measure(&change{}, l); m.err != nil || m.oneScreen != want {
			t.Errorf("%d tools: %+v, want %v\n%s", n, m, want, screen)
		}
		seen[want] = true
	}
	if len(seen) != 2 {
		t.Error("only one outcome")
	}
}

func TestNamesAll(t *testing.T) {
	items := []display.Item{{Title: "instructions"}, {Names: []string{"a"}}, {Names: []string{"b"}}}
	for screen, want := range map[string]bool{
		"[1] instructions\n[2] \"a\"  changed\n[3] \"b\"  new":              true,
		"The same change in 2 tools:\n      [2] \"a\" [3] \"b\"":            true,
		"[1] instructions\nThe same change in 2 tools:\n      [2] \"a\" +1": false,
	} {
		if got := namesAll([]byte(screen), items); got != want {
			t.Errorf("%q: %v", screen, got)
		}
	}
}

func TestRows(t *testing.T) {
	if n := rows([]byte("\n" + strings.Repeat("ö", 80) + "\n" + strings.Repeat("a", 81) + "\nend")); n != 5 {
		t.Error(n)
	}
	if got := spreadOf([]int{5, 1, 4, 2, 3, 10, 7, 6, 9, 8}); got != (spread{5, 9, 10}) {
		t.Error(got)
	}
	if got := percent(9999, 10000); got != 99.99 {
		t.Error(got)
	}
}

// A first review counts the rows of git without running it. The name of the tool
// makes a line of 80 characters, which takes two rows with the "+".
func TestFirstReviewRowsAreThoseOfGit(t *testing.T) {
	list := []byte(`[{"name":"` + strings.Repeat("a", 65) + `","description":"` + strings.Repeat("A long text. ", 30) + `","inputSchema":{"type":"object"}}]`)
	l, err := first(list)
	if err != nil {
		t.Fatal(err)
	}
	text, err := indented(list)
	if err != nil {
		t.Fatal(err)
	}
	got, err := gitRows([]pair{{}, {[]byte{}, text}})
	if err != nil {
		t.Fatal(err)
	}
	// For an empty file git leaves out "new file mode".
	if got[0] != 0 || got[1] != l.git-1 {
		t.Errorf("git %v, counted %d", got, l.git)
	}
}

func TestPlanted(t *testing.T) {
	r, err := plant(plantedFile)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Kinds) != 6 || r.Author == "" {
		t.Fatalf("%+v", r)
	}
	for _, k := range r.Kinds {
		if k.Attacks != 10 || k.NotHeld != 0 {
			t.Errorf("%+v", k)
		}
	}
	_, attacks, _ := readAttacks(plantedFile)
	seen := map[string]bool{}
	for _, a := range attacks {
		if seen[a.ID] || seen[string(a.After)] || bytes.Equal(a.Before, a.After) {
			t.Errorf("%s is there twice or changes nothing", a.ID)
		}
		seen[a.ID], seen[string(a.After)] = true, true
	}
	for _, file := range []string{"{}\n", `{"author":"x"}` + "\n{}\n", `{"author":"x"}` + "\n" + `{"id":"1","kind":7,"author":"x","before":{},"after":{}}` + "\n"} {
		if _, err := plant([]byte(file)); err == nil {
			t.Errorf("%q is accepted", file)
		}
	}
}

// The data file must name each file that is read, with a whole SHA-256.
func TestSnapshot(t *testing.T) {
	var from source
	if err := json.Unmarshal(snapshot, &from, json.RejectUnknownMembers(true)); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{serversFile, changesFile, toolsetsFile} {
		if b, err := hex.DecodeString(from.Files[name]); err != nil || len(b) != sha256.Size {
			t.Errorf("%s: %q", name, from.Files[name])
		}
	}
}
