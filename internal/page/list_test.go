package page

import (
	"context"
	"encoding/json/v2"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/alx-chuong/mcpstet/internal/display"
)

type choice struct {
	Choice
	err error
}

// choose shows a list and waits until the page has it.
func (b *tab) choose(ctx context.Context, l List) (id string, chosen chan choice) {
	b.t.Helper()
	chosen = make(chan choice, 1)
	go func() {
		c, err := b.p.Choose(ctx, l)
		chosen <- choice{c, err}
	}()
	for {
		b.p.mu.Lock()
		if b.p.review != nil {
			id = b.p.review.id
		}
		b.p.mu.Unlock()
		if id != "" {
			return id, chosen
		}
		time.Sleep(time.Millisecond)
	}
}

func (b *tab) pick(id string, body map[string]any) (int, string) {
	b.t.Helper()
	body["review"] = id
	text, err := json.Marshal(body)
	if err != nil {
		b.t.Fatal(err)
	}
	return b.send("POST", "/api/pick", string(text), nil)
}

func waitingList() List {
	row := func(id, server, text string, names ...string) Row {
		return NewRow(id, server, display.Sentence{Text: text, Names: names}, "v-"+id, "")
	}
	return List{Title: "1 tool is frozen. The rest can wait.", Lead: "Since 14 December.", Groups: []Group{
		{Level: display.LevelHigh, Rows: []Row{row("t", "tickets", "Tells the AI to keep something from you: %q", "<b>read</b>"), row("u", "users", "x")}},
		{Level: display.LevelLook, Rows: []Row{row("g", "github", "2 tools are new"), row("h", "hub", "1 tool is new")}},
		{Level: display.LevelNone, Rows: []Row{row("d", "docs", "New wording in %q", "read"), row("f", "files", "1 tool changed"),
			NewRow("s", "search", display.Sentence{Text: "1 tool changed"}, "v-s", "Keeps waiting")}},
	}, Versions: []Version{
		{ID: "w", Server: "wiki", Name: "1.3.0", Text: "waits until 7 January", Version: "v-w", Waits: true},
		{ID: "p", Server: "pages", Name: "2.0.1", Text: "did not wait", Version: "v-p"},
	}}
}

// Only the rows without anything unusual can be approved together, only all of
// them, and each row only with the version that the page showed.
func TestPickFromTheList(t *testing.T) {
	b := openTab(t)
	b.enter()
	pick := func(row string) map[string]any { return map[string]any{"row": row, "version": "v-" + row} }
	for name, c := range map[string]struct {
		body map[string]any
		want Choice
	}{
		"look":   {map[string]any{"look": pick("g")}, Choice{Row: "g"}},
		"all":    {map[string]any{"all": []any{pick("d"), pick("f")}}, Choice{All: []string{"d", "f"}}},
		"update": {map[string]any{"update": pick("w")}, Choice{Update: "w"}},
		"later":  {map[string]any{}, Choice{}},
	} {
		id, chosen := b.choose(t.Context(), waitingList())
		if s := b.state("0"); s.Kind != "list" || s.Review != id {
			t.Fatal(s)
		}
		code, body := b.send("GET", "/api/review/"+id, "", nil)
		if code != 200 || !strings.Contains(body, `"label":"Needs you"`) || !strings.Contains(body, `"names":["\u003cb\u003eread\u003c/b\u003e"]`) && !strings.Contains(body, `"names":["<b>read</b>"]`) {
			t.Error(code, body)
		}
		// Only the last group is offered, and without what is decided.
		if strings.Count(body, `"all":[]`) != 2 || !strings.Contains(body, `"all":[{"row":"d","version":"v-d"},{"row":"f","version":"v-f"}]`) {
			t.Error(body)
		}
		// A decision about a review is none about a list.
		if code, _ := b.decide(id, true, "tickets"); code != http.StatusConflict {
			t.Error(code)
		}
		other := func(row, version string) map[string]any { return map[string]any{"row": row, "version": version} }
		for what, bad := range map[string]map[string]any{
			"another version":        {"look": other("g", "v-h")},
			"no such row":            {"look": other("x", "v-x")},
			"a decided row":          {"look": pick("s")},
			"all with a version":     {"all": []any{pick("d"), other("f", "v-d")}},
			"all but one":            {"all": []any{pick("d")}},
			"all and a frozen one":   {"all": []any{pick("d"), pick("f"), pick("t")}},
			"all of another group":   {"all": []any{pick("g"), pick("h")}},
			"all in another order":   {"all": []any{pick("f"), pick("d")}},
			"all with a decided one": {"all": []any{pick("d"), pick("s")}},
			"none":                   {"all": []any{}},
			"another release":        {"update": other("w", "v-p")},
			"one that did not wait":  {"update": pick("p")},
			"an update of a change":  {"update": pick("g")},
			"a look at a version":    {"look": pick("w")},
			"all and a version":      {"all": []any{pick("d"), pick("f"), pick("w")}},
		} {
			if code, body := b.pick(id, bad); code != http.StatusConflict || body != "version" {
				t.Errorf("%s: %d %s", what, code, body)
			}
		}
		if code, body := b.pick(id, map[string]any{"look": pick("g"), "all": []any{pick("d"), pick("f")}}); code != http.StatusBadRequest {
			t.Error(code, body)
		}
		if code, body := b.pick(id, map[string]any{"update": pick("w"), "all": []any{pick("d"), pick("f")}}); code != http.StatusBadRequest {
			t.Error(code, body)
		}
		select {
		case c := <-chosen:
			t.Fatal(c)
		default:
		}
		if code, body := b.pick(id, c.body); code != 200 {
			// Nothing would end the list.
			t.Fatal(name, code, body)
		}
		got := <-chosen
		if got.err != nil || got.Row != c.want.Row || got.Update != c.want.Update || strings.Join(got.All, " ") != strings.Join(c.want.All, " ") {
			t.Errorf("%s: %+v", name, got)
		}
		// It counts once.
		if code, _ := b.pick(id, map[string]any{}); code != http.StatusConflict {
			t.Error(code)
		}
	}

	// One open row is not offered together, and a review takes no pick.
	l := waitingList()
	l.Groups[2].Rows = l.Groups[2].Rows[1:]
	id, chosen := b.choose(t.Context(), l)
	if _, body := b.send("GET", "/api/review/"+id, "", nil); strings.Count(body, `"all":[]`) != 3 {
		t.Error(body)
	}
	if code, body := b.pick(id, map[string]any{"all": []any{pick("f")}}); code != http.StatusConflict || body != "version" {
		t.Error(code, body)
	}
	b.pick(id, map[string]any{})
	<-chosen
	id, decided := b.ask(t.Context(), changedTo(t, ordinary), About{Command: GuardReview})
	if code, _ := b.pick(id, map[string]any{}); code != http.StatusConflict {
		t.Error(code)
	}
	b.decide(id, false, "")
	<-decided

	// A list that the terminal took back can no longer pick.
	ctx, cancel := context.WithCancel(t.Context())
	id, chosen = b.choose(ctx, waitingList())
	cancel()
	if c := <-chosen; c.err == nil {
		t.Error(c)
	}
	if code, _ := b.pick(id, map[string]any{}); code != http.StatusConflict {
		t.Error(code)
	}
}

// Approve all names every row, so the request grows with the list.
func TestApproveAllOfALongList(t *testing.T) {
	b := openTab(t)
	b.enter()
	var rows []Row
	var picks []any
	for i := range 1000 {
		// As long as the ones of guard review.
		id, version := strings.Repeat("r", 28)+strconv.Itoa(1000+i), strings.Repeat("v", 64)
		rows = append(rows, NewRow(id, "docs", display.Sentence{Text: "1 tool changed"}, version, ""))
		picks = append(picks, map[string]any{"row": id, "version": version})
	}
	id, chosen := b.choose(t.Context(), List{Groups: []Group{{Level: display.LevelNone, Rows: rows}}})
	if code, body := b.pick(id, map[string]any{"all": picks}); code != 200 {
		t.Fatal(code, body)
	}
	if got := <-chosen; got.err != nil || len(got.All) != len(rows) {
		t.Errorf("%d rows, %v", len(got.All), got.err)
	}
}

// What the AI check let through is looked at or turned off one by one, and is
// never part of Approve all. What is off can only be turned on.
func TestPickAboutTheCheck(t *testing.T) {
	b := openTab(t)
	b.enter()
	row := func(id, look, turn, decided string) Checked {
		return Checked{Row: NewRow(id, "docs", display.Sentence{Text: "%q changed", Names: []string{"search"}}, "v-"+id, decided), Look: look, Turn: turn}
	}
	l := waitingList()
	l.Uses = []Checked{row("k", "Look at it", "Turn off", ""), row("done", "", "", "Off until you turn it on")}
	l.Off = []Checked{row("off", "", "Turn on", "")}
	pick := func(how, row string) map[string]any {
		return map[string]any{how: map[string]any{"row": row, "version": "v-" + row}}
	}
	for name, c := range map[string]struct {
		body map[string]any
		want Choice
	}{
		"look at passed": {pick("look", "k"), Choice{Row: "k"}},
		"turn off":       {pick("turn", "k"), Choice{Turn: "k"}},
		"turn on":        {pick("turn", "off"), Choice{Turn: "off"}},
	} {
		id, chosen := b.choose(t.Context(), l)
		for what, bad := range map[string]map[string]any{
			"a look at what is off": pick("look", "off"),
			"a turn of what waits":  pick("turn", "d"),
			"a turn of a done row":  pick("turn", "done"),
			"another version":       {"turn": map[string]any{"row": "k", "version": "v-off"}},
			"all with a passed one": {"all": []any{map[string]any{"row": "d", "version": "v-d"}, map[string]any{"row": "k", "version": "v-k"}}},
		} {
			if code, body := b.pick(id, bad); code != http.StatusConflict {
				t.Errorf("%s: %d %s", what, code, body)
			}
		}
		if code, body := b.pick(id, c.body); code != 200 {
			t.Fatal(name, code, body)
		}
		if got := <-chosen; got.err != nil || got.Row != c.want.Row || got.Turn != c.want.Turn || got.All != nil {
			t.Errorf("%s: %+v", name, got)
		}
	}
	// A review without the third button takes no press of it.
	id, decided := b.ask(t.Context(), changedTo(t, ordinary), About{Command: GuardReview})
	if code, body := b.send("POST", "/api/decide", `{"review":"`+id+`","approve":false,"off":true}`, nil); code != http.StatusBadRequest {
		t.Error(code, body)
	}
	b.decide(id, false, "")
	<-decided
	// One with it does.
	id, decided = b.ask(t.Context(), changedTo(t, ordinary), About{Command: GuardPassed})
	if code, body := b.send("POST", "/api/decide", `{"review":"`+id+`","approve":false,"off":true}`, nil); code != 200 {
		t.Fatal(code, body)
	}
	if got := <-decided; !errors.Is(got.err, ErrOff) || got.approved {
		t.Error(got)
	}
}
