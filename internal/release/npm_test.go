package release

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	jsonv2 "encoding/json/v2"
)

func readFile(t testing.TB, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// ranges.json was made with the semver package of npm 11.11, with the options
// that npm audit uses.
func TestRanges(t *testing.T) {
	var table struct {
		Versions []string `json:"versions"`
		Ranges   []struct {
			Range string   `json:"range"`
			In    []string `json:"in"`
		} `json:"ranges"`
	}
	if err := jsonv2.Unmarshal(readFile(t, "ranges.json"), &table); err != nil {
		t.Fatal(err)
	}
	sorted := slices.Clone(table.Versions)
	slices.Reverse(sorted)
	slices.SortFunc(sorted, func(a, b string) int {
		v, _ := readVersion(a)
		w, _ := readVersion(b)
		return v.compare(w)
	})
	if !slices.Equal(sorted, table.Versions) {
		t.Errorf("order %v\nnpm has %v", sorted, table.Versions)
	}
	for _, r := range table.Ranges {
		var in []string
		for _, v := range table.Versions {
			if (Hole{Range: r.Range}).In(v) {
				in = append(in, v)
			}
		}
		slices.Sort(in)
		slices.Sort(r.In)
		if !slices.Equal(in, r.In) {
			t.Errorf("%s has %v\nnpm says %v", r.Range, in, r.In)
		}
	}
}

func TestOnlyANamedFixCounts(t *testing.T) {
	for _, c := range []struct{ in, used, want string }{
		{"<1.2.0", "1.1.0", "1.2.0"},
		{"< 1.2.0", "1.1.0", "1.2.0"},
		{">=1.0.0 <1.2.0", "1.1.0", "1.2.0"},
		{"<1.2.0-beta.3", "1.1.0", "1.2.0-beta.3"},
		{"<1.0.5 || >=2.0.0 <2.1.3", "2.0.0", "2.1.3"},
		{"<1.0.5 || >=2.0.0 <2.1.3", "1.0.0", "1.0.5"},
		{"<1.2.0 || <1.3.0", "1.1.0", "1.3.0"},
		{"<1.3.0 <1.2.0", "1.1.0", "1.2.0"},
		// These name none.
		{"<=1.1.0", "1.1.0", ""},
		{"<1.3.0 <=1.1.0", "1.1.0", ""},
		{"1.1.0", "1.1.0", ""},
		{"=1.1.0 <1.2.0", "1.1.0", ""},
		{">=1.0.0", "1.1.0", ""},
		{"*", "1.1.0", ""},
		{"", "1.1.0", ""},
		{"<1.2.0 || <=1.1.0", "1.1.0", ""},
		// The fix has the hole itself.
		{"<1.2.0 || 1.2.0", "1.1.0", ""},
		{"<1.2.0 || >=1.2.0 <1.2.1", "1.1.0", ""},
		// The version in use is not affected.
		{"<1.2.0", "1.2.0", ""},
		{"<1.0.5 || >=2.0.0 <2.1.3", "1.1.0", ""},
		// Forms that are not understood.
		{"<1.2", "1.1.0", ""},
		{"<1.2.x", "1.1.0", ""},
		{"<1.2.0,>1.0.0", "1.1.0", ""},
		{"^1.0.0", "1.1.0", ""},
		{"<1.2.0 || nonsense", "1.1.0", ""},
		{"<1.2.0", "newest", ""},
		{"<" + strings.Repeat("9", 100) + ".0.0", "1.1.0", ""},
	} {
		if got := (Hole{Range: c.in}).Fix(c.used); got != c.want {
			t.Errorf("%s with %s in use: got %q, want %q", c.in, c.used, got, c.want)
		}
	}
}

// audit.json is what npm 11.11 said about a made-up hole.
func TestHoles(t *testing.T) {
	own, others, err := Holes(readFile(t, "audit.json"), []string{"zz-server"})
	if want := []Hole{{"https://advisories.example/1", "zz-server", "<1.2.0"}}; err != nil || others != 0 || !slices.Equal(own, want) {
		t.Errorf("%v, %d, %v", own, others, err)
	}
	own, others, err = Holes(readFile(t, "audit.json"), []string{"other"})
	if err != nil || others != 1 || own != nil {
		t.Errorf("in a dependency: %v, %d, %v", own, others, err)
	}
	// The server uses a package with a hole, which is no hole of its own.
	const uses = `{"auditReportVersion":2,"vulnerabilities":{"server":{"via":["dep"]},"dep":{"via":[{"source":7,"name":"dep","range":"<2.0.0"}]}}}`
	if own, others, err = Holes([]byte(uses), []string{"server"}); err != nil || others != 1 || own != nil {
		t.Errorf("of a dependency: %v, %d, %v", own, others, err)
	}
	if own, _, err = Holes([]byte(uses), []string{"dep"}); err != nil || len(own) != 1 || own[0].ID != "7" {
		t.Errorf("without an address: %v, %v", own, err)
	}
	for _, bad := range []string{
		``, `[]`, `{}`, `{"message":"no such endpoint","error":{}}`, `{"auditReportVersion":3,"vulnerabilities":{}}`,
		`{"auditReportVersion":2,"vulnerabilities":{"a":{"via":[{"name":"b","url":"x","range":"<1.0.0"}]}}}`,
		`{"auditReportVersion":2,"vulnerabilities":{"a":{"via":[{"name":"a","range":"<1.0.0"}]}}}`,
		`{"auditReportVersion":2,"vulnerabilities":{"a":{"via":[{"name":"a","url":7,"range":"<1.0.0"}]}}}`,
	} {
		if own, _, err := Holes([]byte(bad), []string{"a"}); err == nil {
			t.Errorf("%s gave %v", bad, own)
		}
	}
}

func TestView(t *testing.T) {
	const said = `{"time":{"created":"2026-11-25T07:43:58.982Z","1.0.0":"2026-11-25T07:43:58.982Z","1.1.0":"2026-12-23T07:43:58.982Z","1.2.0":"2026-12-24T07:43:58.982Z"},
		"dist-tags":{"latest":"1.1.0","next":"1.2.0","gone":"1.3.0"},"versions":["1.0.0","1.1.0"]}`
	p, err := View([]byte(said))
	if err != nil || !p.Dated {
		t.Fatal(p, err)
	}
	if at, ok := p.At("1.1.0"); !ok || !at.Equal(time.Date(2026, 12, 23, 7, 43, 58, 982e6, time.UTC)) {
		t.Error(at, ok)
	}
	if _, ok := p.At("1.2.0"); ok {
		t.Error("a version that was taken back counts")
	}
	for name, want := range map[string]string{
		"tickets": "1.1.0", "@scope/tickets": "1.1.0", "tickets@latest": "1.1.0", "@scope/tickets@latest": "1.1.0",
		"tickets@next": "", "tickets@gone": "", "tickets@^1.0.0": "", "tickets@1.0.0": "",
	} {
		if got := p.Newest(Read([]string{"npx", name}), name); got != want {
			t.Errorf("%s: newest %q, want %q", name, got, want)
		}
	}
	for text, dated := range map[string]bool{
		`{"time":{"1.0.0":"2026-11-25T07:43:58Z"},"versions":"1.0.0","dist-tags":{}}`:           true,
		`{"time":{"1.0.0":"2026-11-25T07:43:58Z"},"versions":["1.0.0","1.1.0"],"dist-tags":{}}`: false,
		`{"time":{"1.0.0":"yesterday"},"versions":["1.0.0"]}`:                                   false,
		`{"versions":["1.0.0"]}`: false,
		`{"versions":[]}`:        false,
	} {
		if p, err := View([]byte(text)); err != nil || p.Dated != dated {
			t.Errorf("%s: %v, %v", text, p, err)
		}
	}
	for _, bad := range []string{``, `[]`, `{}`, `{"error":{"code":"E404"}}`, `{"versions":7}`} {
		if p, err := View([]byte(bad)); err == nil {
			t.Errorf("%s gave %v", bad, p)
		}
	}
}

func TestBetween(t *testing.T) {
	p, err := View([]byte(`{"versions":["1.0.0","1.1.0","1.2.0","1.2.1","1.3.0-beta.1"],"time":{"1.0.0":"2026-12-01T00:00:00Z","1.1.0":"2026-12-01T00:00:01Z",` +
		`"1.1.1":"2026-12-02T00:00:00Z","1.2.0":"2026-12-03T00:00:00Z","1.2.1":"2026-12-03T00:00:01Z","1.3.0-beta.1":"2026-12-02T00:00:00Z"}}`))
	if err != nil {
		t.Fatal(err)
	}
	// 1.1.1 was taken back.
	got := p.Between(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC))
	if !slices.Equal(got, []string{"1.1.0", "1.2.0"}) {
		t.Error(got)
	}
}

func TestLocked(t *testing.T) {
	const lock = `{"packages":{"":{"dependencies":{"@s/a":"^1.0.0"}},"node_modules/@s/a":{"version":"1.1.0"},"node_modules/b":{"version":"2.0.0"},"node_modules/c":{"version":"git"}}}`
	got, err := Locked([]byte(lock), []string{"@s/a", "b"})
	if err != nil || got["@s/a"] != "1.1.0" || got["b"] != "2.0.0" {
		t.Error(got, err)
	}
	for _, name := range []string{"c", "d", ""} {
		if got, err := Locked([]byte(lock), []string{name}); err == nil {
			t.Errorf("%q: %v", name, got)
		}
	}
	if _, err := Locked([]byte("{"), nil); err == nil {
		t.Error("not JSON")
	}
}

// A date that is a moment too early would leave the release out, and npm gets
// it in whole seconds.
func TestReleaseCountsFromItsDate(t *testing.T) {
	released := time.Date(2026, 12, 23, 7, 43, 58, 982e6, time.UTC)
	if from := From(released); from.Before(released) || from.Sub(released) >= time.Second || from.Nanosecond() != 0 {
		t.Error(from)
	}
	even := released.Truncate(time.Second)
	if !From(even).Equal(even) {
		t.Error(From(even))
	}
	for _, at := range []time.Time{released, time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 24, 23, 59, 59, 0, time.UTC)} {
		until := Until(at)
		if Date(time.Time{}, until).Before(at) {
			t.Errorf("%s still waits at %s", at, until)
		}
		if !Date(time.Time{}, until.Add(-time.Second)).Before(at) {
			t.Errorf("%s runs before %s", at, until)
		}
	}
}

// Whatever the entry says, a release counts as a fix only if the entry names it
// and does not have it on its list.
func FuzzFix(f *testing.F) {
	for _, s := range []string{"<1.2.0", "<=1.1.0", "<1.0.5 || >=2.0.0 <2.1.3", ">=1.0.0-a.1 <1.2.0", "*", "= 1.0.0"} {
		f.Add(s, "1.1.0")
	}
	f.Fuzz(func(t *testing.T, in, used string) {
		h := Hole{Range: in}
		fix := h.Fix(used)
		if fix == "" {
			return
		}
		if !IsVersion(fix) || h.In(fix) || !h.In(used) {
			t.Errorf("%q in %q has the fix %q", used, in, fix)
		}
		if plain := strings.Join(strings.Fields(in), ""); !strings.Contains(plain, "<"+fix) {
			t.Errorf("%q does not name %q", in, fix)
		}
		v, _ := readVersion(used)
		if w, _ := readVersion(fix); w.compare(v) <= 0 {
			t.Errorf("%q is no newer than %q", fix, used)
		}
	})
}

// No answer may break the reader, or give a version that cannot be shown.
func FuzzAnswers(f *testing.F) {
	f.Add(readFile(f, "audit.json"))
	f.Add([]byte(`{"time":{"1.0.0":"2026-11-25T07:43:58Z"},"versions":"1.0.0","dist-tags":{"latest":"1.0.0"}}`))
	f.Add([]byte(`{"packages":{"node_modules/a":{"version":"1.1.0"}}}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		if own, _, err := Holes(data, []string{"zz-server", "a"}); err == nil {
			for _, h := range own {
				if h.ID == "" || len(own) > maxHoles {
					t.Error(own)
				}
			}
		}
		if got, err := Locked(data, []string{"a"}); err == nil && !IsVersion(got["a"]) {
			t.Error(got)
		}
		if p, err := View(data); err == nil {
			if v := p.Newest(Read([]string{"npx", "a"}), "a"); v != "" && !IsVersion(v) {
				t.Error(fmt.Sprintf("%q", v))
			}
		}
	})
}
