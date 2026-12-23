package main

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/achuong10/mcpstet/internal/catalog"
	"github.com/achuong10/mcpstet/internal/display"
)

func toolList(t *testing.T, tools ...string) *catalog.Catalog {
	t.Helper()
	c, err := parse([]byte("[" + strings.Join(tools, ",") + "]"))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// plain writes cards on lines, with [+new+] and [-gone-].
func plain(list []card) string {
	var b strings.Builder
	for _, c := range list {
		fmt.Fprintf(&b, "%s%s\n", c.Op, strings.Join(c.Tools, ", "))
		for _, e := range c.Edits {
			fmt.Fprintf(&b, "  %s%s\n", e.Op, strings.TrimSpace(e.Area+" "+e.Name))
			for _, f := range e.Fields {
				var text []string
				for _, p := range f.Pieces {
					if p.Op != "" {
						p.Text = "[" + p.Op + p.Text + p.Op + "]"
					}
					text = append(text, p.Text)
				}
				separator := ""
				if f.List {
					separator = " "
				}
				fmt.Fprintf(&b, "    %s: %s%s\n", f.Name, strings.Join(text, separator), f.Note)
			}
		}
	}
	return b.String()
}

func TestCards(t *testing.T) {
	const s = `{"name":"%s","description":"%s","inputSchema":{%s}}`
	def := func(name, description, schema string) string { return fmt.Sprintf(s, name, description, schema) }
	for _, tc := range []struct {
		name          string
		before, after []string
		want          string
	}{
		{
			"one edit in many tools is one card, and an edit of its own is another",
			[]string{def("a", "Reads one.", `"additionalProperties":false`), def("b", "Reads two.", `"additionalProperties":false`)},
			[]string{def("a", "Reads one.", ``), def("b", "Reads all two.", ``)},
			"a, b\n  All inputs\n    additionalProperties: [-false-]\nb\n  Description\n    : Reads [+all +]two.\n",
		},
		{
			"new, changed and removed inputs",
			[]string{def("a", "A.", `"properties":{"p":{"type":"string"},"q":{"type":"object","properties":{"r":{"default":5}}}},"required":["p"]`)},
			[]string{def("a", "A.", `"properties":{"n":{"type":"string","description":"New."},"q":{"type":"object","properties":{"r":{"default":"5"}}}},"required":["n"]`)},
			"a\n  All inputs\n    required: [-\"p\"-] [+\"n\"+]\n  -Input p\n    type: [-string-]\n  Input q.r\n    default: [-5-][+\"5\"+]\n  +Input n\n    description: [+New.+]\n    type: [+string+]\n",
		},
		{
			"new and removed tools",
			[]string{def("gone", "G.", ``)},
			[]string{def("new", "N.", `"properties":{"properties":{"enum":["x","y"]}}`)},
			"+new\n  Description\n    : N.\n  Input properties\n    enum: \"x\" \"y\"\n-gone\n  Description\n    : G.\n  All inputs\n    : {}\n",
		},
		{
			"another order, hidden characters and padding",
			[]string{def("a", "A", `"required":["p","q"]`)},
			[]string{def("a", `A\u200b`+strings.Repeat(" ", 500)+"B", `"required":["q","p"]`)},
			"a\n  Description\n    : [-A-][+A\\u{200b} ⟨500 blanks⟩ B+]\n  All inputs\n    required: \"q\" \"p\"The same items in another order, or repeated.\n",
		},
	} {
		if got := plain(cards(toolList(t, tc.before...), toolList(t, tc.after...))); got != tc.want {
			t.Errorf("%s: got\n%s\nwant\n%s", tc.name, got, tc.want)
		}
	}
}

// flatten gives every plain value with its path.
func flatten(v jsontext.Value) map[string]string {
	m := map[string]string{}
	catalog.Walk(v, func(path []string, v jsontext.Value) {
		if k := v.Kind(); k != '{' && k != '[' {
			m[string(catalog.Pointer(path))] = string(v)
		}
	})
	return m
}

// checkComplete reports what differs between two lists and is on no card.
func checkComplete(before, after *catalog.Catalog) []string {
	shown := map[string]string{}
	for _, c := range cards(before, after) {
		one := plain([]card{{c.Op, nil, c.Edits}})
		for _, name := range c.Tools {
			shown[name] += one
		}
	}
	var missing []string
	bare := regexp.MustCompile(`[\[\]+-]|\s+`)
	side := func(from, to *catalog.Catalog) {
		for _, tool := range from.Tools {
			var other map[string]string
			if o := findTool(to, tool.Name); o != nil {
				other = flatten(o.Definition)
			}
			text := bare.ReplaceAllString(shown[display.Clean(tool.Name)], "")
			if text == "" && other == nil {
				missing = append(missing, tool.Name)
			}
			for path, v := range flatten(tool.Definition) {
				if path == "/name" || other != nil && other[path] == v {
					continue
				}
				// A long text is compared word by word, so its words count.
				value := jsontext.Value(v)
				if value.Kind() == '"' {
					v = catalog.Text(value)
				}
				for _, word := range strings.Fields(display.Clean(v)) {
					if !strings.Contains(text, bare.ReplaceAllString(word, "")) && !strings.Contains(text, bare.ReplaceAllString(display.Clean(string(value)), "")) {
						missing = append(missing, tool.Name+path)
						break
					}
				}
			}
		}
	}
	side(before, after)
	side(after, before)
	return missing
}

// Nothing that differs may be missing from the page. MCPSTET_SAMPLE can name a
// sample of real changes to check too.
func TestCardsLeaveNothingOut(t *testing.T) {
	folder, from := madeUp(t, nil)
	d, err := load(folder, from)
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, c := range d.changes {
		l, err := d.read(c)
		if err != nil {
			continue
		}
		checked++
		if missing := checkComplete(l.before, l.after); len(missing) > 0 {
			t.Errorf("%s: not shown: %q", c.LabelID, missing)
		}
	}
	if checked < 5 {
		t.Errorf("only %d changes were checked", checked)
	}
	if sample := os.Getenv("MCPSTET_SAMPLE"); sample != "" {
		q, err := openSample(sample)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range q.parts {
			for i, one := range p.changes {
				before, err1 := parse([]byte(read(t, filepath.Join(one, "before.json"))))
				after, err2 := parse([]byte(read(t, filepath.Join(one, "after.json"))))
				if err1 != nil || err2 != nil {
					t.Fatal(i, err1, err2)
				}
				// The texts are not to be seen here, so only a count is.
				if missing := checkComplete(before, after); len(missing) > 0 {
					t.Errorf("%s, change %d: %d values are not shown", p.folder, i+1, len(missing))
				}
				if p.Kind == verdicts && len(causes(before, after)) == 0 {
					t.Errorf("%s, change %d: no cause", p.folder, i+1)
				}
			}
		}
	}
}

// openPage serves a made-up sample.
func openPage(t *testing.T) (*questions, string, func(method, path, body string, change ...func(*http.Request)) (int, string)) {
	t.Helper()
	folder, from := madeUp(t, nil)
	_, out, _ := evaluate(t, from, "-data", folder, "-sample", "3")
	q, err := openSample(out)
	if err != nil {
		t.Fatal(err)
	}
	q.today = func() string { return "2026-12-23" }
	const host = "127.0.0.1:47113"
	h := q.handler(host)
	return q, out, func(method, path, body string, change ...func(*http.Request)) (int, string) {
		r := httptest.NewRequest(method, "http://"+host+path, strings.NewReader(body))
		r.Header.Set("Origin", "http://"+host)
		for _, f := range change {
			f(r)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if !strings.Contains(w.Header().Get("Content-Security-Policy"), "default-src 'none'") {
			t.Errorf("%s has no policy", path)
		}
		b, _ := io.ReadAll(w.Body)
		return w.Code, string(b)
	}
}

func TestPage(t *testing.T) {
	q, out, call := openPage(t)
	file := filepath.Join(out, "read", "labels.jsonl")
	const send = `{"labelId":"","reader":"%s","answer":"%s","reason":"%s","date":""}`

	for path, want := range map[string]string{"/": "<!doctype html>", "/page.js": "drawReview", "/style.css": "--page", "/review/cards.js": "createElement", "/review/cards.css": ".review", "/api/parts": `"kind":"blocked"`} {
		if code, body := call("GET", path, ""); code != 200 || !strings.Contains(body, want) {
			t.Error(path, code, body[:min(200, len(body))])
		}
	}
	// The overview does not come with the change.
	_, body := call("GET", "/api/change/0/0", "")
	overview := read(t, filepath.Join(q.parts[0].changes[0], "2-overview.txt"))
	if first, _, _ := strings.Cut(overview, "\n"); !strings.Contains(body, `"cards":[{`) || strings.Contains(body, first) {
		t.Error(body)
	}
	if _, body = call("GET", "/api/overview/0/0", ""); body == "" || !strings.Contains(overview, "Open") && !strings.Contains(overview, "server") {
		t.Error(body)
	}
	if _, body = call("GET", "/api/change/1/0", ""); !strings.Contains(body, `"causes":[{"tool":`) {
		t.Error(body)
	}

	for _, answer := range []string{
		fmt.Sprintf(send, "maintainer", "yes", ""),
		fmt.Sprintf(send, "maintainer", "no", " the  address "),
	} {
		i := strings.Count(read(t, file), "maintainer")
		if code, body := call("POST", fmt.Sprintf("/api/answer/0/%d", i), answer); code != 200 {
			t.Error(code, body)
		}
	}
	list, err := readLabels(file)
	if err != nil || len(list) != 3 || list[2].Answer != "" {
		t.Fatal(err, list)
	}
	for i, want := range []label{{Answer: yes}, {Answer: no, Reason: "the address"}} {
		want.LabelID, want.Reader, want.Date = q.parts[0].Answers[i].LabelID, "maintainer", "2026-12-23"
		if list[i] != want {
			t.Errorf("got %+v, want %+v", list[i], want)
		}
	}

	saved := read(t, file)
	for name, tc := range map[string]struct {
		path, body string
		change     func(*http.Request)
		code       int
	}{
		"a name":              {"/api/answer/0/2", fmt.Sprintf(send, "Kim", "yes", ""), nil, 400},
		"neither yes nor no":  {"/api/answer/0/2", fmt.Sprintf(send, "maintainer", "maybe", ""), nil, 400},
		"no reason":           {"/api/answer/0/2", fmt.Sprintf(send, "maintainer", "no", " "), nil, 400},
		"a long reason":       {"/api/answer/0/2", fmt.Sprintf(send, "maintainer", "no", strings.Repeat("x", 201)), nil, 400},
		"no such change":      {"/api/answer/0/3", fmt.Sprintf(send, "maintainer", "yes", ""), nil, 404},
		"no such part":        {"/api/answer/-1/0", fmt.Sprintf(send, "maintainer", "yes", ""), nil, 404},
		"another website":     {"/api/answer/0/2", fmt.Sprintf(send, "maintainer", "yes", ""), func(r *http.Request) { r.Header.Set("Origin", "http://example.com") }, 403},
		"a website's address": {"/api/answer/0/2", fmt.Sprintf(send, "maintainer", "yes", ""), func(r *http.Request) { r.Host = "example.com" }, 403},
	} {
		change := tc.change
		if change == nil {
			change = func(*http.Request) {}
		}
		if code, body := call("POST", tc.path, tc.body, change); code != tc.code {
			t.Error(name, code, body)
		}
		if read(t, file) != saved {
			t.Fatal(name, "changed the answers")
		}
	}
	if code, _ := call("GET", "/api/change/0/0", "", func(r *http.Request) { r.Host = "example.com" }); code != 403 {
		t.Error("another address can read the texts:", code)
	}

	// A second program sees the answers, and what it saves is kept.
	other, err := openSample(filepath.Join(out, "read"))
	if err != nil || len(other.parts) != 1 || other.parts[0].Answers[1].Reason != "the address" {
		t.Fatal(err, other)
	}
	l := other.parts[0].Answers[2]
	l.Reader, l.Answer, l.Date = "maintainer", yes, "2026-12-23"
	if err := other.parts[0].save(2, l); err != nil {
		t.Fatal(err)
	}
	call("POST", "/api/answer/0/0", fmt.Sprintf(send, "maintainer", "no", "another answer"))
	list, _ = readLabels(file)
	if err := checkLabels(list, []string{list[0].LabelID, list[1].LabelID, list[2].LabelID}); err != nil || list[0].Reason != "another answer" {
		t.Error(err, list)
	}
}

func TestCauses(t *testing.T) {
	_, _, call := openPage(t)
	_, body := call("GET", "/api/change/1/0", "")
	var it item
	if err := json.Unmarshal([]byte(body), &it); err != nil || len(it.Causes) == 0 {
		t.Fatal(err, body)
	}
	for _, c := range it.Causes {
		if c.Match == "" || c.What == "" || !slices.ContainsFunc(it.Cards, func(one card) bool { return slices.Contains(one.Tools, c.Tool) }) {
			t.Errorf("%+v", c)
		}
	}
}

// The trial shows the page of MCPstet, and its changes are never from the half
// that is measured.
func TestTrial(t *testing.T) {
	folder, from := madeUp(t, nil)
	code, out, errs := evaluate(t, from, "-data", folder, "-try", "100")
	if code != exitOK {
		t.Fatal(code, errs)
	}
	q, err := openSample(out)
	if err != nil || len(q.parts) != 1 || q.parts[0].Kind != trial || len(q.parts[0].changes) == 0 {
		t.Fatal(err, q)
	}
	d, err := load(folder, from)
	if err != nil {
		t.Fatal(err)
	}
	for i, l := range q.parts[0].Answers {
		at := slices.IndexFunc(d.changes, func(c *change) bool { return c.LabelID == l.LabelID })
		if d.changes[at].server.half() != tuning || !d.changes[at].latest {
			t.Errorf("%s is not for trying", l.LabelID)
		}
		if it, err := q.parts[0].item(i); err != nil || len(it.Review) == 0 || it.Questions[display.AskText] == "" {
			t.Error(err, it)
		}
	}
}
