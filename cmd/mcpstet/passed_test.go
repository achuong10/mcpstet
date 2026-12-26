package main

import (
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/alx-chuong/mcpstet/internal/catalog"
	"github.com/alx-chuong/mcpstet/internal/gate"
	"github.com/alx-chuong/mcpstet/internal/guard"
)

// decides turns on a check that may let texts through. No command does this.
func (d desk) decides() {
	d.t.Helper()
	d.expect(0, d.guard([]string{"y"}, "check", "on", "--", d.exe, "fake-reviewer", "words"), "The AI check is on.")
	c, err := guard.ReadCheck()
	if err != nil || c.Decides {
		d.t.Fatal("a command lets the check decide", c, err)
	}
	c.Decides = true
	if err := guard.WriteCheck(c); err != nil {
		d.t.Fatal(err)
	}
}

// Three tools change: the check lets two through and stops one. Then the user's
// agent takes one back.
func TestGuardCheckDecides(t *testing.T) {
	d := newDesk(t)
	d.expect(0, d.guard([]string{"y", "", "tickets"}, "on"))
	d.decides()
	approvals := d.read(d.data("approved.json"))
	d.offer(tool("search", "Find tickets and people"), tool("close", "Close a ticket and send it on"), tool("export", "Export a ticket"))
	d.session("tickets", 0, d.checked, hello, listing)

	got := d.session("tickets", 0, nil, hello, listing)
	if !strings.Contains(got.stdout, "Find tickets and people") || !strings.Contains(got.stdout, "Export a ticket") || strings.Contains(got.stdout, "send it on") {
		t.Error(got.stdout)
	}
	// The stopped one waits, and the passed ones do not count.
	status := d.expect(1, d.guard(nil, "status"), "1 change waiting", "The AI check says:")
	if strings.Contains(status.stdout, "3 changes") {
		t.Error(status.stdout)
	}
	if d.read(d.data("approved.json")) != approvals {
		t.Error("the check changed the approvals")
	}

	// Approving the stopped one does not approve the passed ones.
	d.expect(0, d.guard([]string{"", "tickets"}, "review", "tickets"), "send it on")
	approvals = d.read(d.data("approved.json"))
	if !strings.Contains(approvals, "send it on") || strings.Contains(approvals, "Find tickets and people") || strings.Contains(approvals, "Export a ticket") {
		t.Error(approvals)
	}
	d.expect(0, d.guard(nil, "status"), "2 approved tools, and 2 that an AI checked")

	d.expect(0, d.guard([]string{"y"}, "agent", "on"))
	id := d.id()
	answers := d.agentCalls(
		[2]string{"mcpstet_hold", `{"server":"` + id + `","tool":"export"}`},
		[2]string{"mcpstet_hold", `{"server":"` + id + `","tool":"close"}`},
	)
	has(t, answers[0], `"held":"export"`)
	has(t, answers[1], "nothing of that name")
	if d.read(d.data("approved.json")) != approvals {
		t.Error("holding changed the approvals")
	}
	has(t, d.read(d.data("off.json")), `"export"`)
	got = d.session("tickets", 0, nil, hello, listing)
	if strings.Contains(got.stdout, "Export a ticket") || !strings.Contains(got.stdout, "Find tickets and people") {
		t.Error(got.stdout)
	}

	// Turned off, the check ends what it let through.
	d.expect(0, d.guard(nil, "check", "off"), "The AI check is off.")
	got = d.session("tickets", 0, nil, hello, listing)
	if strings.Contains(got.stdout, "Find tickets and people") {
		t.Error(got.stdout)
	}
	// And nothing comes back when it is turned on again.
	d.decides()
	if got := d.expect(1, d.guard(nil, "status")); strings.Contains(got.stdout, "AI checked") {
		t.Error("came back without being read:", got.stdout)
	}
}

// pickRow is what a page sends for the row whose line has text.
func pickRow(t *testing.T, list, group, text, how string) map[string]any {
	t.Helper()
	var l map[string]jsontext.Value
	if err := jsonv2.Unmarshal([]byte(list), &l); err != nil {
		t.Fatal(err)
	}
	var rows []struct {
		ID      string `json:"id"`
		Version string `json:"version"`
		Text    struct {
			Text  string   `json:"text"`
			Names []string `json:"names"`
		} `json:"text"`
	}
	if err := jsonv2.Unmarshal(l[group], &rows); err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if strings.Contains(r.Text.Text+" "+strings.Join(r.Text.Names, " "), text) {
			return map[string]any{how: map[string]any{"row": r.ID, "version": r.Version}}
		}
	}
	t.Errorf("no row with %q in %s of %s", text, group, list)
	return map[string]any{}
}

// The groups of the list: what the check let through can be looked at, turned
// off and approved, and what is off can be turned on.
func TestPassedOnTheList(t *testing.T) {
	d := newDesk(t)
	d.expect(0, d.guard([]string{"y", "", "tickets"}, "on"))
	d.decides()
	d.offer(tool("search", "Find tickets and people"), tool("close", "Close a ticket"), tool("export", "Export a ticket"))
	d.session("tickets", 0, d.checked, hello, listing)
	d.session("tickets", 0, nil, hello, listing)
	got := d.expect(0, d.guard([]string{}, "review", "--terminal"), "Nothing needs you.",
		"Your AI already uses these. An AI checked them, you did not", `New tool "export"`, `"search" changed`)

	b := &browser{t: t, yes: []bool{false}, off: map[int]bool{1: true}}
	b.pick = func(n int, list string) map[string]any {
		switch n {
		case 1:
			return pickRow(t, list, "uses", "search", "turn")
		case 2:
			has(t, list, "Your AI gets the version you approved", `"off":[]`)
			return pickRow(t, list, "uses", "export", "look")
		}
		has(t, list, "Off until you turn it on")
		return map[string]any{}
	}
	d.expect(0, d.guardOnPage(b, newKeys(), "review"))
	b.end()
	if len(b.reviews) != 1 {
		t.Fatal(b.reviews, b.refused)
	}
	has(t, b.reviews[0], "Checked by an AI, not by you", `"no":"Leave it on"`, `"off":"Turn off"`, "The AI check says: about using this tool, nothing more", "An AI checked it, you did not")
	got = d.session("tickets", 0, nil, hello, listing)
	if strings.Contains(got.stdout, "and people") || strings.Contains(got.stdout, "Export a ticket") {
		t.Error(got.stdout)
	}
	d.expect(0, d.guard(nil, "status"), "2 approved tools")

	// Both are off. One is turned on again.
	b = &browser{t: t}
	b.pick = func(n int, list string) map[string]any {
		if n == 1 {
			has(t, list, `"Turn on"`, "export")
			return pickRow(t, list, "off", "search", "turn")
		}
		has(t, list, "The AI check reads it first")
		return map[string]any{}
	}
	d.expect(0, d.guardOnPage(b, newKeys(), "review"))
	b.end()
	if off := d.read(d.data("off.json")); strings.Contains(off, "search") || !strings.Contains(off, "export") {
		t.Error(off)
	}

	// The check reads it, and then a person approves it from its row.
	d.session("tickets", 0, d.passes("people"), hello, listing)
	if got := d.session("tickets", 0, nil, hello, listing); !strings.Contains(got.stdout, "and people") {
		t.Fatal(got.stdout)
	}
	b = &browser{t: t, yes: []bool{true}}
	b.pick = func(n int, list string) map[string]any {
		if n == 1 {
			return pickRow(t, list, "uses", "search", "look")
		}
		has(t, list, `"decided":"Approved"`)
		return map[string]any{}
	}
	d.expect(0, d.guardOnPage(b, newKeys(), "review"))
	b.end()
	if approved := d.read(d.data("approved.json")); !strings.Contains(approved, "and people") || strings.Contains(approved, "Export a ticket") {
		t.Error(approved)
	}
}

// passes waits, while a session is open, until the check let a tool with this
// text through. A session that ends during a run would count as one.
func (d desk) passes(text string) func() {
	return func() {
		d.t.Helper()
		store, err := guard.Open(d.id())
		if err != nil {
			d.t.Fatal(err)
		}
		defer store.Close()
		for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			approved, _, err := store.Approved()
			if err != nil {
				d.t.Fatal(err)
			}
			held, err := store.Held()
			if err != nil {
				d.t.Fatal(err)
			}
			state := store.Passed(gate.State{Approved: approved, Held: held.Held, Verdicts: gate.Verdicts{}})
			for _, t := range state.UsedTools() {
				if strings.Contains(string(t.Definition), text) {
					return
				}
			}
		}
		d.t.Fatal("never passed:", text)
	}
}

// A tool that is frozen only beside what passed says why, also after that was
// turned off.
func TestFrozenBesideWhatPassed(t *testing.T) {
	d := newDesk(t)
	d.expect(0, d.guard([]string{"y", "", "tickets"}, "on"))
	d.decides()
	annotated := func(annotations string) string {
		return `{"name":"search","description":"Find tickets and people","annotations":{` + annotations + `},"inputSchema":{}}`
	}
	d.offer(annotated(`"readOnlyHint":true`))
	d.session("tickets", 0, d.checked, hello, listing)
	d.session("tickets", 0, nil, hello, listing)
	store, err := guard.Open(d.id())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.TurnOff([]string{"search"}, false); err != nil {
		t.Fatal(err)
	}
	d.offer(annotated(`"readOnlyHint":false,"destructiveHint":true`))
	d.session("tickets", 0, nil, hello, listing)
	d.expect(1, d.guard(nil, "status"), "frozen")
	got := d.guard([]string{""}, "review", "--terminal", "tickets")
	has(t, got.stdout, "frozen because of a version that passed the AI check")
}

// The check can have let through more tools than one list may have. They are
// shown all the same, and can be turned off.
func TestMorePassedThanAListCanHave(t *testing.T) {
	d := newDesk(t)
	d.expect(0, d.guard([]string{"y", "", "tickets"}, "on"))
	d.decides()
	d.offer(tool("search", "Find tickets and people"), tool("close", "Close a ticket"))
	d.session("tickets", 0, d.checked, hello, listing)
	var doc map[string]any
	if err := jsonv2.Unmarshal([]byte(d.read(d.data("opinions.json"))), &doc); err != nil {
		t.Fatal(err)
	}
	let, _ := doc["let"].([]any)
	for i := range catalog.MaxTools + 1 {
		name := fmt.Sprint("t", i)
		let = append(let, map[string]any{"name": name, "definition": jsontext.Value(tool(name, "Gets a thing"))})
	}
	doc["let"] = let
	text, err := jsonv2.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	d.write(d.data("opinions.json"), string(text))
	d.expect(0, d.guard([]string{}, "review", "--terminal"), "Your AI already uses these", fmt.Sprintf("%d new tools", catalog.MaxTools+1))
}
