package guard

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/alx-chuong/mcpstet/internal/release"
)

// An entry is news only if it came while the version was in use.
func TestNews(t *testing.T) {
	type answer struct{ version, holes string }
	for name, c := range map[string]struct {
		answers []answer
		news    string
	}{
		"the first answer":          {[]answer{{"1", "x"}}, ""},
		"it came later":             {[]answer{{"1", ""}, {"1", "x"}}, "x"},
		"it stays news":             {[]answer{{"1", ""}, {"1", "x"}, {"1", "x"}}, "x"},
		"only the second one":       {[]answer{{"1", "x"}, {"1", "xy"}}, "y"},
		"another version":           {[]answer{{"1", ""}, {"2", "x"}}, ""},
		"another version, then":     {[]answer{{"1", ""}, {"2", "x"}, {"2", "xy"}}, "y"},
		"there and back":            {[]answer{{"1", ""}, {"1", "x"}, {"2", ""}, {"1", "x"}}, ""},
		"left out for a day":        {[]answer{{"1", "x"}, {"1", ""}, {"1", "x"}}, ""},
		"left out, another version": {[]answer{{"1", "x"}, {"2", ""}, {"2", "x"}}, "x"},
		"a version that npm hid":    {[]answer{{"", ""}, {"", "x"}}, ""},
	} {
		var u *Used
		var holes []release.Hole
		for i, a := range c.answers {
			holes = nil
			for _, id := range a.holes {
				holes = append(holes, release.Hole{Package: "a", ID: string(id)})
			}
			// The other package changes each time, and always has the same holes.
			other := []release.Hole{{Package: "b", ID: "x"}, {Package: "b", ID: "y"}}
			u = u.next(map[string]string{"a": a.version, "b": string(rune('1' + i))}, append(other, holes...))
			if u.news(other[0]) || u.news(other[1]) {
				t.Errorf("%s: %+v", name, u)
			}
		}
		news := ""
		for _, h := range holes {
			if u.news(h) {
				news += h.ID
			}
		}
		if news != c.news {
			t.Errorf("%s: news %q in %+v", name, news, u)
		}
	}
}

func TestRival(t *testing.T) {
	view := func(text string) release.Published {
		p, err := release.View([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	day := func(n int) time.Time { return time.Date(2026, 12, n, 0, 0, 0, 0, time.UTC) }
	h := release.Hole{Package: "a", Range: "<1.2.0"}
	// Both came out on 5 December, the fix on the 6th.
	fix := view(`{"versions":["1.1.0","1.2.0"],"time":{"1.1.0":"2026-01-01T00:00:00Z","1.2.0":"2026-12-06T00:00:00Z"}}`)
	with := func(v string) release.Published {
		return view(`{"versions":["` + v + `","1.2.0"],"time":{"` + v + `":"2026-12-05T00:00:00Z","1.2.0":"2026-12-06T00:00:00Z"}}`)
	}
	other := view(`{"versions":["1.0.0"],"time":{"1.0.0":"2026-12-05T00:00:00Z"}}`)
	for name, c := range map[string]struct {
		published map[string]release.Published
		date      time.Time
		want      bool
	}{
		"only the fix":               {map[string]release.Published{"a": fix}, day(1), false},
		"one that nobody named":      {map[string]release.Published{"a": with("1.9.9")}, day(1), true},
		"one with the hole":          {map[string]release.Published{"a": with("1.1.9")}, day(1), false},
		"a test version":             {map[string]release.Published{"a": with("1.9.9-beta.1")}, day(1), false},
		"one that is old enough":     {map[string]release.Published{"a": with("1.9.9")}, day(5), false},
		"another package":            {map[string]release.Published{"a": fix, "b": other}, day(1), true},
		"another one, old enough":    {map[string]release.Published{"a": fix, "b": other}, day(5), false},
		"the same number, elsewhere": {map[string]release.Published{"a": fix, "b": fix}, day(1), true},
	} {
		if got := rival(c.published, h, "1.2.0", c.date, day(6)); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestTakeOnlyWhatWasShown(t *testing.T) {
	home(t)
	approve(t, "", def("a", "one"))
	store, err := Create(id)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	now := time.Now().UTC().Truncate(time.Second)
	saved := Releases{Program: "npx", Packages: []string{"a"}, Since: now.AddDate(0, 0, -40), Why: SinceOn, Known: &Known{Newest: "1.3.0", Released: now.Add(-time.Hour)}}
	shown, _ := saved.Waiting(now)
	for name, change := range map[string]func(*Waiting){
		"another version": func(w *Waiting) { w.Version = "1.2.0" },
		"another package": func(w *Waiting) { w.Package = "b" },
		"another time":    func(w *Waiting) { w.Released = w.Released.Add(-time.Minute) },
	} {
		if err := store.SetReleases(saved); err != nil {
			t.Fatal(err)
		}
		other := shown
		change(&other)
		err := store.Take(other)
		if r, _ := store.Releases(); !errors.Is(err, ErrVersion) || !r.Since.Equal(saved.Since) {
			t.Errorf("%s: %v, %+v", name, err, r)
		}
	}
	if err := store.Take(shown); err != nil {
		t.Fatal(err)
	}
	if r, _ := store.Releases(); !r.Since.Equal(shown.Released) || r.Why != SinceUpdate || !slices.Equal(r.Packages, saved.Packages) {
		t.Errorf("%+v", r)
	}
}
