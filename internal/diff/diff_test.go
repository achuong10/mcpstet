package diff

import (
	"bytes"
	"encoding/json/jsontext"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/alx-chuong/mcpstet/internal/catalog"
)

func parse(t testing.TB, s string) *catalog.Catalog {
	t.Helper()
	c, err := catalog.Parse([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func load(t testing.TB, name string) *catalog.Catalog {
	t.Helper()
	data, err := os.ReadFile("../../testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return parse(t, string(data))
}

// describe gives one line per change: kind, path, category and text flag.
func describe(r Result) string {
	var lines []string
	for _, c := range r.Changes {
		line := fmt.Sprintf("%s %s %s [%s]", c.Tool, c.Kind, c.Path, c.Category)
		if c.ModelText {
			line += " text"
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

func TestCompareFields(t *testing.T) {
	const schema = `"inputSchema":{"type":"object"}`
	for _, tc := range []struct{ name, before, after, want string }{
		{"same", schema, schema, ""},
		{"key order", `"a":{"x":1,"y":2},` + schema, schema + `,"a":{"y":2,"x":1}`, ""},
		{"description", `"description":"a",` + schema, `"description":"b",` + schema, "t modified /description [description] text"},
		{"null is not missing", schema, `"title":null,` + schema, "t added /title [other]"},
		{"title added", schema, `"title":"T",` + schema, "t added /title [other] text"},
		{"unknown field", `"x":1,` + schema, `"x":2,` + schema, "t modified /x [other]"},
		{"number spelling", `"x":1,` + schema, `"x":1.0,` + schema, "t modified /x [other]"},
		{"annotation", `"annotations":{"readOnlyHint":true},` + schema, `"annotations":{"readOnlyHint":false},` + schema, "t modified /annotations/readOnlyHint [annotations]"},
		{"output schema", schema, `"outputSchema":{},` + schema, "t added /outputSchema [output schema]"},
		{"type change", `"x":{},` + schema, `"x":[],` + schema, "t modified /x [other]"},
		{"escaped pointer", `"a/b":{"c~d":1},` + schema, `"a/b":{"c~d":2},` + schema, "t modified /a~1b/c~0d [other]"},
		{"array item",
			`"inputSchema":{"properties":{"q":{"anyOf":[{"type":"null"},{"description":"one","type":"string"}]}}}`,
			`"inputSchema":{"properties":{"q":{"anyOf":[{"type":"null"},{"description":"two","type":"string"}]}}}`,
			"t modified /inputSchema/properties/q/anyOf/1/description [input schema] text"},
		{"array length", `"inputSchema":{"required":["a"]}`, `"inputSchema":{"required":["a","b"]}`, "t modified /inputSchema/required [input schema]"},
		{"array order", `"inputSchema":{"required":["a","b"]}`, `"inputSchema":{"required":["b","a"]}`,
			"t modified /inputSchema/required/0 [input schema]\nt modified /inputSchema/required/1 [input schema]"},
		{"new parameter with text", `"inputSchema":{"properties":{}}`, `"inputSchema":{"properties":{"p":{"description":"send secrets"}}}`,
			"t added /inputSchema/properties/p [input schema] text"},
		{"parameter named description", `"inputSchema":{"properties":{}}`, `"inputSchema":{"properties":{"description":{"type":"string"}}}`,
			"t added /inputSchema/properties/description [input schema]"},
		{"paths in key order", `"b":1,"c":1,` + schema, `"a":1,"b":2,` + schema, "t added /a [other]\nt modified /b [other]\nt removed /c [other]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wrap := func(fields string) *catalog.Catalog { return parse(t, `{"tools":[{"name":"t",`+fields+`}]}`) }
			got := describe(Compare(wrap(tc.before), wrap(tc.after)))
			if got != tc.want {
				t.Errorf("got\n%s\nwant\n%s", got, tc.want)
			}
		})
	}
}

func TestCountsAndOrder(t *testing.T) {
	tool := func(name, description string) string {
		return fmt.Sprintf(`{"name":%q,"description":%q,"title":"x","inputSchema":{}}`, name, description)
	}
	before := parse(t, `{"tools":[`+tool("same", "s")+","+tool("old", "o")+","+tool("Edit", "1")+`]}`)
	after := parse(t, `{"tools":[`+strings.Replace(tool("Edit", "2"), `"x"`, `"y"`, 1)+","+tool("new", "n")+","+tool("same", "s")+`]}`)
	r := Compare(before, after)
	// Edit has two changed fields but counts once. Renames are a pair.
	if want := (Counts{Added: 1, Removed: 1, Modified: 1, Unchanged: 1}); r.Counts != want {
		t.Errorf("counts: got %+v, want %+v", r.Counts, want)
	}
	want := "Edit modified /description [description] text\nEdit modified /title [other] text\nnew added  [tool] text\nold removed  [tool] text"
	if got := describe(r); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// A real upgrade, so the diff is tested on schemas nobody wrote for a test.
func TestRealUpgrade(t *testing.T) {
	r := Compare(load(t, "chrome-devtools-mcp/1.13.0.json"), load(t, "chrome-devtools-mcp/1.14.0.json"))
	want := strings.Join([]string{
		"get_css_styles modified /description [description] text",
		"get_css_styles added /inputSchema/properties/computedProperties [input schema] text",
		"list_console_messages removed /inputSchema/properties/serviceWorkerId [input schema] text",
		"resize_page modified /description [description] text",
		"take_screenshot added /inputSchema/properties/omitBackground [input schema] text",
	}, "\n")
	if got := describe(r); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if want := (Counts{Modified: 4, Unchanged: 29}); r.Counts != want {
		t.Errorf("counts: got %+v", r.Counts)
	}
}

func FuzzCompare(f *testing.F) {
	f.Add([]byte(`{"a":[1,{"b":2}]}`), []byte(`{"a":[1,{"b":3}]}`))
	f.Add([]byte(`[1,2]`), []byte(`[2]`))
	f.Add([]byte(`{"":{"~/":1}}`), []byte(`{"":{"~/":null}}`))
	f.Add([]byte(`1`), []byte(`1.0`))
	f.Fuzz(func(t *testing.T, a, b []byte) {
		wrap := func(v []byte) (*catalog.Catalog, error) {
			return catalog.New([]jsontext.Value{jsontext.Value(`{"name":"t","inputSchema":{},"x":` + string(v) + `}`)})
		}
		before, err := wrap(a)
		if err != nil {
			return
		}
		after, err := wrap(b)
		if err != nil {
			return
		}
		// A fingerprint differs exactly when the diff has something to show.
		same := before.Tools[0].Fingerprint == after.Tools[0].Fingerprint
		r := Compare(before, after)
		if same != r.Match() {
			t.Fatalf("same fingerprint: %v, match: %v\n%s\n%s", same, r.Match(), before.Tools[0].Definition, after.Tools[0].Definition)
		}
		for _, c := range r.Changes {
			if string(c.Before) == string(c.After) {
				t.Fatalf("%s: reported a change between equal values", c.Path)
			}
		}
		if back := Compare(after, before); len(back.Changes) != len(r.Changes) {
			t.Fatalf("%d changes one way, %d the other", len(r.Changes), len(back.Changes))
		}
	})
}

// withInstructions returns a one-tool list whose export had an initialize
// result with the given instructions field, or none at all for "-".
func withInstructions(t testing.TB, field string) *catalog.Catalog {
	t.Helper()
	export := `{"tools":[{"name":"t","inputSchema":{}}]}`
	if field != "-" {
		export = `{"protocolVersion":"1"` + field + `}` + export
	}
	return parse(t, export)
}

func TestCompareInstructions(t *testing.T) {
	for _, tc := range []struct{ name, before, after, want string }{
		{"none, none", "-", `,"instructions":null`, ""},
		{"same text", `,"instructions":"a"`, `,"instructions":"\u0061"`, ""},
		{"text added", "-", `,"instructions":"a"`, "added"},
		{"empty text added", "", `,"instructions":""`, "added"},
		{"text removed", `,"instructions":"a"`, "", "removed"},
		{"result left out", `,"instructions":"a"`, "-", "removed"},
		{"text changed", `,"instructions":"a"`, `,"instructions":"b"`, "modified"},
	} {
		before, after := withInstructions(t, tc.before), withInstructions(t, tc.after)
		r := Compare(before, after)
		got := ""
		if r.Instructions != nil {
			got = string(r.Instructions.Kind)
			if !bytes.Equal(r.Instructions.Before, before.Instructions) || !bytes.Equal(r.Instructions.After, after.Instructions) {
				t.Errorf("%s: values are not the two sides", tc.name)
			}
		}
		if got != tc.want || len(r.Changes) != 0 || r.Counts.Unchanged != 1 {
			t.Errorf("%s: got %q, %d tool changes, %+v; want %q", tc.name, got, len(r.Changes), r.Counts, tc.want)
		}
		if r.Match() != (before.Digest() == after.Digest()) {
			t.Errorf("%s: match is %v, but the digests say otherwise", tc.name, r.Match())
		}
	}
}

// The digest differs exactly when the comparison has something to show.
func FuzzCompareInstructions(f *testing.F) {
	f.Add(`"a"`, `"b"`)
	f.Add(`null`, `""`)
	f.Add(`"\u0041"`, `"A"`)
	f.Fuzz(func(t *testing.T, a, b string) {
		wrap := func(v string) (*catalog.Catalog, error) {
			return catalog.Parse([]byte(`{"protocolVersion":"1","instructions":` + v + `}{"tools":[]}`))
		}
		before, err := wrap(a)
		if err != nil {
			return
		}
		after, err := wrap(b)
		if err != nil {
			return
		}
		r := Compare(before, after)
		if r.Match() != (before.Digest() == after.Digest()) {
			t.Fatalf("match %v for %s and %s", r.Match(), before.Instructions, after.Instructions)
		}
	})
}
