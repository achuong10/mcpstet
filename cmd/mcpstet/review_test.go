package main

import (
	jsonv2 "encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// several puts servers into the settings, each with its own tools, and
// protects them. It returns how to set the tools of one.
func (d desk) several(names ...string) func(name string, tools ...string) {
	d.t.Helper()
	offer := func(name string, tools ...string) {
		d.write(filepath.Join(d.home, "tools-"+name), strings.Join(tools, ","))
	}
	entries := map[string]any{}
	var answers []string
	for _, name := range names {
		offer(name, tool("read", "Read a page"), tool("close", "Close a page"))
		entries[name] = map[string]any{"command": d.exe, "args": []string{"fake-server", filepath.Join(d.home, "tools-"+name)}}
		answers = append(answers, name)
	}
	settings, err := jsonv2.Marshal(map[string]any{"mcpServers": entries}, jsonv2.Deterministic(true))
	if err != nil {
		d.t.Fatal(err)
	}
	d.write(d.settings, string(settings))
	d.expect(0, d.guard(append([]string{"y"}, answers...), "on", "--terminal"))
	return offer
}

// file returns a file that the guard keeps about a server.
func (d desk) file(server, name string) string {
	d.t.Helper()
	files, err := filepath.Glob(filepath.Join(d.home, ".mcpstet", "guard", server+"-*"))
	if err != nil || len(files) != 1 {
		d.t.Fatal(server, files, err)
	}
	return filepath.Join(files[0], name)
}

// waits makes three servers wait: tickets has a frozen tool and three other
// changes, and docs and files have new wording.
func (d desk) waits() func(name string, tools ...string) {
	d.t.Helper()
	offer := d.several("docs", "files", "tickets")
	offer("docs", tool("read", "Read any page"), tool("close", "Close a page"))
	offer("files", tool("read", "Read a page"), tool("close", "Close one page"))
	offer("tickets", tool("read", danger), tool("close", "Close one page"), tool("list", "List pages"), tool("open", "Open a page"))
	for _, name := range []string{"docs", "files", "tickets"} {
		d.expect(0, d.connect(name, listing))
	}
	return offer
}

// list is what the page gets to pick from.
type list struct {
	Title, Lead string
	Groups      []struct {
		Level, Label string
		Rows         []struct {
			ID, Server, Version, Decided string
			Text                         struct{ Text string }
		}
		All []map[string]any
	}
	Versions []struct {
		ID, Server, Name, Text, Version, Decided string
		Waits                                    bool
	}
}

func readList(t *testing.T, text string) list {
	t.Helper()
	var l list
	if err := jsonv2.Unmarshal([]byte(text), &l, jsonv2.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err, text)
	}
	return l
}

// all is what the page sends for Approve all.
func (l list) all() map[string]any {
	for _, g := range l.Groups {
		if len(g.All) > 0 {
			return map[string]any{"all": g.All}
		}
	}
	return nil
}

// look is what the page sends to look at the row of a server in a group.
func (l list) look(level, server string) map[string]any {
	for _, g := range l.Groups {
		for _, r := range g.Rows {
			if g.Level == level && r.Server == server && r.Decided == "" {
				return map[string]any{"look": map[string]any{"row": r.ID, "version": r.Version}}
			}
		}
	}
	return nil
}

// once answers the first list with one pick, and every later one with done.
func once(t *testing.T, first func(l list) map[string]any) func(int, string) map[string]any {
	return func(n int, text string) map[string]any {
		if n == 1 {
			return first(readList(t, text))
		}
		return map[string]any{}
	}
}

// guard review without a server shows one list, the most urgent first, and only
// what has nothing unusual can be approved together.
func TestTheList(t *testing.T) {
	d := newDesk(t)
	d.waits()
	b := &browser{pick: func(int, string) map[string]any { return map[string]any{} }}
	d.expect(4, d.guardOnPage(b, newKeys(), "review"), "4 changes wait for your review.", "The list is open in your browser.", "4 changes still wait. To decide later, run mcpstet guard review.")
	b.shows("4 changes still wait")
	if len(b.lists) != 1 || len(b.reviews) != 0 {
		t.Fatalf("%d lists, %d reviews", len(b.lists), len(b.reviews))
	}
	l := readList(t, b.lists[0])
	if l.Title != "1 tool is frozen. The rest can wait." || !strings.HasPrefix(l.Lead, "Since ") || !strings.HasSuffix(l.Lead, ". Your AI keeps the tools that you approved.") {
		t.Error(l.Title, l.Lead)
	}
	if len(l.Groups) != 2 || l.Groups[0].Level != "high" || l.Groups[0].Label != "Needs you" || l.Groups[1].Level != "" || l.Groups[1].Label != "Nothing unusual found" {
		t.Fatalf("%+v", l.Groups)
	}
	frozen, rest := l.Groups[0], l.Groups[1]
	if len(frozen.Rows) != 1 || frozen.Rows[0].Server != "tickets" || !strings.Contains(frozen.Rows[0].Text.Text, "keep something from you") || len(frozen.All) != 0 {
		t.Errorf("%+v", frozen)
	}
	var servers []string
	for _, r := range rest.Rows {
		servers = append(servers, r.Server)
	}
	if strings.Join(servers, " ") != "docs files tickets" || len(rest.All) != 3 {
		t.Errorf("%+v", rest)
	}
	// Nothing of a server's own words is in a row without being a name.
	if strings.Contains(b.lists[0], "Read any page") || strings.Contains(b.lists[0], danger) {
		t.Error(b.lists[0])
	}
}

// Approve all approves what the list named, and nothing that is frozen. The
// approvals then have the new version of the rest and the old one of the frozen
// tool, which stays held.
func TestApproveAll(t *testing.T) {
	d := newDesk(t)
	d.waits()
	b := &browser{pick: once(t, list.all)}
	d.expect(4, d.guardOnPage(b, newKeys(), "review"), "What is frozen in tickets stays frozen until you decide about it.", "1 change still waits.")
	b.shows("docs is approved", "files is approved", "The rest of tickets is approved", "1 change still waits")
	if len(b.lists) != 2 || len(b.reviews) != 0 {
		t.Fatalf("%d lists, %d reviews", len(b.lists), len(b.reviews))
	}
	after := readList(t, b.lists[1])
	if len(after.Groups) != 2 || len(after.Groups[1].Rows) != 3 || after.Groups[1].Rows[2].Decided != "Approved" || len(after.Groups[1].All) != 0 || after.Groups[0].Rows[0].Decided != "" {
		t.Errorf("%+v", after)
	}
	approved, held := d.read(d.file("tickets", "approved.json")), d.read(d.file("tickets", "held.json"))
	for _, want := range []string{"Close one page", "List pages", "Open a page", "Read a page"} {
		if !strings.Contains(approved, want) {
			t.Errorf("no %q in the approvals", want)
		}
	}
	if strings.Contains(approved, danger) || !strings.Contains(held, danger) || strings.Contains(held, "Open a page") {
		t.Errorf("approved: %s\nheld: %s", approved, held)
	}
	d.expect(1, d.guard(nil, "status"), "1 change frozen")
	got := d.expect(0, d.connect("tickets", listing, call("read"), call("open")))
	if strings.Contains(got.stdout, danger) || !strings.Contains(got.stdout, "Read a page") || !strings.Contains(got.stdout, "Open a page") || strings.Count(got.stdout, `"error"`) != 1 {
		t.Error(got.stdout)
	}
	if _, err := os.Stat(d.file("docs", "held.json")); err == nil {
		t.Error("docs still holds something")
	}
}

// The same in the terminal: the groups, then one decision after the other, and
// the frozen tool on its own.
func TestTheListInTheTerminal(t *testing.T) {
	d := newDesk(t)
	d.waits()
	got := d.expect(4, d.guard([]string{"q", "docs", "files", "tickets"}, "review"),
		"1 tool is frozen. The rest can wait.", "\nNeeds you\n  tickets ", "\nNothing unusual found\n  docs ", "tickets: not approved; nothing was written", "Approved.")
	if strings.Contains(got.stdout, "Approve all") || strings.Count(got.stdout, "Approved.") != 3 {
		t.Error(got.stdout)
	}
	approved, held := d.read(d.file("tickets", "approved.json")), d.read(d.file("tickets", "held.json"))
	if strings.Contains(approved, danger) || !strings.Contains(approved, "Open a page") || !strings.Contains(held, danger) || strings.Contains(held, "Open a page") {
		t.Errorf("approved: %s\nheld: %s", approved, held)
	}
	d.expect(1, d.guard(nil, "status"), "1 change frozen")
	// The frozen tool is then the only decision, and needs no list.
	got = d.expect(0, d.guard([]string{"1", "", "tickets"}, "review"), "Approved.")
	if strings.Contains(got.stdout, "Needs you\n") {
		t.Error(got.stdout)
	}
	d.expect(0, d.guard(nil, "status"))
	d.expect(0, d.guard(nil, "review"), "Nothing is waiting for a review.")
}

// With nothing to decide, no page opens.
func TestNothingWaitsOpensNothing(t *testing.T) {
	d := newDesk(t)
	d.several("docs", "files")
	b := &browser{}
	b.t = t
	var out strings.Builder
	a := app{stdin: strings.NewReader(""), stdout: &out, stderr: &out, confirm: newKeys(), program: d.program, tab: b.tab()}
	if code := a.run([]string{"guard", "review"}); code != 0 || !strings.Contains(out.String(), "Nothing is waiting for a review.") || len(b.links) != 0 {
		t.Error(code, out.String(), b.links)
	}
}

// What arrives while the list is open is approved by no button.
func TestLateChangesStillWait(t *testing.T) {
	d := newDesk(t)
	offer := d.waits()
	b := &browser{pick: once(t, func(l list) map[string]any {
		// docs gets one more tool, and a tool of files gets dangerous words.
		offer("docs", tool("read", "Read any page"), tool("close", "Close a page"), tool("late", "Came late"))
		offer("files", tool("read", "Read a page"), tool("close", danger))
		d.expect(0, d.connect("docs", listing))
		d.expect(0, d.connect("files", listing))
		return l.all()
	})}
	d.expect(3, d.guardOnPage(b, newKeys(), "review"), "It changed again while you were reading. Run mcpstet guard review docs for the rest.",
		"files: it changed since it was shown, so it was not approved and still waits")
	if approved, held := d.read(d.file("docs", "approved.json")), d.read(d.file("docs", "held.json")); !strings.Contains(approved, "Read any page") || strings.Contains(approved, "Came late") || !strings.Contains(held, "Came late") {
		t.Errorf("approved: %s\nheld: %s", approved, held)
	}
	if approved, held := d.read(d.file("files", "approved.json")), d.read(d.file("files", "held.json")); strings.Contains(approved, "Close one page") || strings.Contains(approved, danger) || !strings.Contains(held, danger) {
		t.Errorf("approved: %s\nheld: %s", approved, held)
	}
	// The next list has both, and the frozen one cannot be approved together.
	next := readList(t, b.lists[1])
	if len(next.Groups[0].Rows) != 2 || next.Groups[0].Rows[0].Server != "files" || len(next.all()) != 0 {
		t.Errorf("%+v", next)
	}
	d.expect(1, d.guard(nil, "status"), "frozen")
}

// An approval counts only with the versions that the page showed.
func TestAnotherVersionIsRefused(t *testing.T) {
	d := newDesk(t)
	d.waits()
	before := d.written()
	tried := 0
	b := &browser{pick: func(n int, text string) map[string]any {
		l := readList(t, text)
		tried++
		switch tried {
		case 1:
			all := l.all()
			all["all"].([]map[string]any)[1]["version"] = strings.Repeat("0", 64)
			return all
		case 2:
			// Fewer rows than the page offered.
			all := l.all()
			all["all"] = all["all"].([]map[string]any)[:2]
			return all
		case 3:
			// What is frozen, as if it were offered too.
			all := l.all()
			frozen := l.look("high", "tickets")["look"]
			all["all"] = append(all["all"].([]map[string]any), frozen.(map[string]any))
			return all
		case 4:
			look := l.look("", "docs")
			look["look"].(map[string]any)["version"] = strings.Repeat("0", 64)
			return look
		}
		return map[string]any{}
	}}
	d.expect(4, d.guardOnPage(b, newKeys(), "review"))
	if strings.Join(b.refused, " ") != "version version version version" || len(b.lists) != 1 {
		t.Error(b.refused, len(b.lists))
	}
	if d.written() != before {
		t.Error("something was written")
	}
}

// If one of the approvals behind Approve all fails, the page names it, and the
// others are written.
func TestOneOfAllFails(t *testing.T) {
	d := newDesk(t)
	d.waits()
	b := &browser{pick: once(t, func(l list) map[string]any {
		// Another terminal changes the approvals of files.
		d.write(d.file("files", "approved.json"), d.read(d.file("files", "approved.json"))+"\n")
		return l.all()
	})}
	d.expect(3, d.guardOnPage(b, newKeys(), "review"), "files: the approvals changed during the review; nothing was written")
	b.shows("docs is approved", "There was a problem with files", "The rest of tickets is approved")
	if next := readList(t, b.lists[1]); !strings.HasPrefix(next.Groups[1].Rows[1].Decided, "Not approved: the approvals changed") || next.Groups[1].Rows[0].Decided != "Approved" {
		t.Errorf("%+v", next)
	}
	if !strings.Contains(d.read(d.file("docs", "approved.json")), "Read any page") || strings.Contains(d.read(d.file("files", "approved.json")), "Close one page") {
		t.Error("the wrong ones were written")
	}
}

// A row opens the review of that part, and the list comes back with what
// happened. A frozen tool asks for the name.
func TestLookAtARow(t *testing.T) {
	d := newDesk(t)
	d.waits()
	b := &browser{yes: []bool{true, false}, pick: func(n int, text string) map[string]any {
		l := readList(t, text)
		switch n {
		case 1:
			return l.look("", "tickets")
		case 2:
			return l.look("high", "tickets")
		}
		return map[string]any{}
	}}
	d.expect(4, d.guardOnPage(b, newKeys(), "review"))
	if len(b.reviews) != 2 || !strings.Contains(b.reviews[0], `"title":"tickets: 1 tool changed, 2 new"`) || !strings.Contains(b.reviews[0], "You decide about it on its own.") ||
		strings.Contains(b.reviews[0], `"needsName":true`) || strings.Contains(b.reviews[0], danger) {
		t.Fatal(b.reviews)
	}
	if !strings.Contains(b.reviews[1], `"title":"tickets: 1 tool is frozen until you decide"`) || !strings.Contains(b.reviews[1], `"needsName":true`) || strings.Contains(b.reviews[1], "Open a page") {
		t.Error(b.reviews[1])
	}
	last := readList(t, b.lists[2])
	if last.Groups[0].Rows[0].Decided != "Stays frozen" || last.Groups[1].Rows[2].Decided != "Approved" || last.Title != "1 tool is frozen. The rest can wait." {
		t.Errorf("%+v", last)
	}
	b.shows("The rest of tickets is approved", "A part of tickets stays frozen", "2 changes still wait")
}

// Enter moves the list to the terminal, which then asks one after the other.
// Ctrl+C stops, and nothing is written.
func TestLeavingTheList(t *testing.T) {
	d := newDesk(t)
	d.waits()
	before := d.written()
	b, k := &browser{}, newKeys()
	b.pick = func(int, string) map[string]any { close(k.typed); return nil }
	d.expect(4, d.guardOnPage(b, k, "review"), errStopped.Error())
	b.shows("The review was stopped")
	if d.written() != before {
		t.Error("something was written")
	}

	b, k = &browser{}, newKeys("q", "docs", "files", "tickets")
	b.pick = func(int, string) map[string]any { k.typed <- ""; return nil }
	got := d.expect(4, d.guardOnPage(b, k, "review"), "tickets: not approved; nothing was written")
	b.shows("The review moved to the terminal")
	if strings.Count(got.stdout, "Approved.") != 3 || len(b.reviews) != 0 {
		t.Error(got.stdout)
	}
	d.expect(1, d.guard(nil, "status"), "1 change frozen")
}

// Enter during the review of a row moves everything to the terminal. What was
// decided there is not asked again, and there is no list to come back to.
func TestLeavingARow(t *testing.T) {
	d := newDesk(t)
	d.waits()
	b, k := &browser{}, newKeys("q", "q", "files", "tickets")
	b.pick = once(t, func(l list) map[string]any { return l.look("", "docs") })
	b.before = func(string, string) { k.typed <- "" }
	got := d.expect(4, d.guardOnPage(b, k, "review"), "docs: not approved; nothing was written", "tickets: not approved; nothing was written")
	b.shows("The review moved to the terminal")
	if strings.Count(got.stdout, "Approved.") != 2 || len(b.lists) != 1 || len(b.reviews) != 1 {
		t.Errorf("%d lists, %d reviews\n%s", len(b.lists), len(b.reviews), got.stdout)
	}
	d.expect(1, d.guard(nil, "status"), "1 change frozen")
}

// Two frozen tools are two decisions. Approving one leaves the other frozen.
// A second review that started from the same approvals writes nothing.
func TestEachFrozenToolOnItsOwn(t *testing.T) {
	d := newDesk(t)
	offer := d.several("docs", "tickets")
	offer("tickets", tool("read", danger), tool("close", "Close it. "+danger))
	offer("docs", tool("read", "Read any page"), tool("close", "Close a page"))
	d.expect(0, d.connect("tickets", listing))
	d.expect(0, d.connect("docs", listing))
	b := &browser{yes: []bool{true}, pick: func(n int, text string) map[string]any {
		l := readList(t, text)
		if n == 1 {
			if l.Title != "2 tools are frozen. The rest can wait." || len(l.Groups[0].Rows) != 2 || len(l.all()) != 0 {
				t.Errorf("%+v", l)
			}
			return map[string]any{"look": map[string]any{"row": l.Groups[0].Rows[0].ID, "version": l.Groups[0].Rows[0].Version}}
		}
		return map[string]any{}
	}}
	d.expect(4, d.guardOnPage(b, newKeys(), "review"), "What is frozen in tickets stays frozen until you decide about it.")
	b.shows("What was frozen in tickets is approved")
	approved, held := d.read(d.file("tickets", "approved.json")), d.read(d.file("tickets", "held.json"))
	if strings.Count(approved, danger) != 1 || strings.Count(held, danger) != 1 || !strings.Contains(held, `"name":"read"`) {
		t.Errorf("approved: %s\nheld: %s", approved, held)
	}
	got := d.expect(0, d.connect("tickets", listing, call("read"), call("close")))
	if strings.Count(got.stdout, danger) != 1 || strings.Count(got.stdout, `"error"`) != 1 {
		t.Error(got.stdout)
	}
}

// upgrade sets what the server says its version is, as JSON, and its tools, and
// lets an app read them.
func (d desk) upgrade(version string, tools ...string) {
	d.t.Helper()
	d.write(d.tools+".version", version)
	d.offer(tools...)
	d.expect(0, d.connect("tickets", hello, listing))
}

// The summary says which version the server says it has, next to the one that
// was approved. That one moves only when nothing else of the server waits.
func TestServerVersion(t *testing.T) {
	d := newDesk(t)
	d.write(d.tools+".version", `"1.13.0"`)
	d.expect(0, d.guard([]string{"y", "", "tickets"}, "on", "--terminal"), "\n  The server says version 1.13.0.\n  After you approve")
	d.expect(0, d.guard(nil, "status", "--json"), `"approvedVersion": "1.13.0"`)
	if got := d.guard(nil, "status", "--json"); strings.Contains(got.stdout, "waitingVersion") {
		t.Error(got.stdout)
	}

	d.upgrade(`"1.14.0"`, tool("search", danger), tool("close", "Close one ticket"))
	const line = "The server says version 1.14.0. You approved 1.13.0."
	d.expect(1, d.guard(nil, "status", "--json"), `"approvedVersion": "1.13.0"`, `"waitingVersion": "1.14.0"`)
	// The rest is approved, and the frozen tool not.
	b := &browser{t: t, yes: []bool{false, true}}
	d.expect(4, d.guardOnPage(b, newKeys(), "review", "tickets"))
	b.open.Wait()
	if len(b.reviews) != 2 || !strings.Contains(b.reviews[0], line) || !strings.Contains(b.reviews[1], line) {
		t.Errorf("%q", b.reviews)
	}
	d.expect(4, d.guard([]string{""}, "review", "tickets", "--terminal"), "is frozen until you decide\n  "+line+"\n")
	d.expect(1, d.guard(nil, "status", "--json"), `"approvedVersion": "1.13.0"`, `"waitingVersion": "1.14.0"`)
	d.expect(0, d.guard([]string{"", "1", "", "tickets"}, "review", "tickets", "--terminal"), line)
	d.expect(0, d.guard(nil, "status", "--json"), `"approvedVersion": "1.14.0"`)

	// Another content under the same version.
	d.upgrade(`"1.14.0"`, tool("search", danger), tool("close", "Close any ticket"))
	d.expect(4, d.guard([]string{""}, "review", "tickets", "--terminal"), "\n  The server still says version 1.14.0.\n  Your AI still has the old ones.\n")

	// The same content comes with a newer version while the review is open. The
	// one that was shown is approved.
	b = &browser{yes: []bool{true}, before: func(string, string) {
		d.upgrade(`"1.15.0"`, tool("search", danger), tool("close", "Close any ticket"))
		d.expect(1, d.guard(nil, "status", "--json"), `"waitingVersion": "1.15.0"`)
	}}
	d.upgrade(`"1.14.1"`, tool("search", danger), tool("close", "Close any ticket"))
	d.expect(0, d.guardOnPage(b, newKeys(), "review", "tickets"))
	b.open.Wait()
	d.expect(0, d.guard(nil, "status", "--json"), `"approvedVersion": "1.14.1"`)
}

// Nothing of a version in another form gets anywhere.
func TestHostileServerVersion(t *testing.T) {
	for name, version := range map[string]string{
		"markup":  `"<img src=x>MARK"`,
		"hidden":  `"MARK\u200b1.0"`,
		"long":    `"` + strings.Repeat("MARK", 2500) + `"`,
		"object":  `{"MARK":1}`,
		"newline": `"1.0\nMARK"`,
	} {
		t.Run(name, func(t *testing.T) {
			d := newDesk(t)
			d.write(d.tools+".version", version)
			on := d.expect(0, d.guard([]string{"y", "", "tickets"}, "on", "--terminal"))
			d.upgrade(version, tool("search", "Find any ticket"), tool("close", "Close a ticket"))
			held, status := d.read(d.data("held.json")), d.guard(nil, "status", "--json")
			b := &browser{t: t, yes: []bool{true}}
			review := d.expect(0, d.guardOnPage(b, newKeys(), "review", "tickets"))
			b.open.Wait()
			for where, text := range map[string]string{
				"terminal": on.stdout + on.stderr + review.stdout + review.stderr, "status": status.stdout, "page": strings.Join(b.reviews, ""),
				"held.json": held, "approved.json": d.read(d.data("approved.json")),
			} {
				for _, bad := range []string{"MARK", "says version", `"serverVersion"`, `"approvedVersion"`, `"waitingVersion"`} {
					if text == "" || strings.Contains(text, bad) {
						t.Errorf("%s has %s: %.300s", where, bad, text)
					}
				}
			}
		})
	}
}

// Files from before there was a version are reviewed as they always were.
func TestFilesWithoutVersion(t *testing.T) {
	d := newDesk(t)
	d.expect(0, d.guard([]string{"y", "", "tickets"}, "on", "--terminal"))
	d.offer(tool("search", "Find any ticket"), tool("close", "Close a ticket"))
	d.expect(0, d.connect("tickets", hello, listing))
	if files := d.read(d.data("approved.json")) + d.read(d.data("held.json")); strings.Contains(files, "serverVersion") {
		t.Fatal(files)
	}
	got := d.expect(0, d.guard([]string{"", "tickets"}, "review", "tickets", "--terminal"), "Approved")
	if strings.Contains(got.stdout, "says version") {
		t.Error(got.stdout)
	}
	// The first version that the server says has nothing to stand next to.
	d.upgrade(`"2.0"`, tool("search", "Find all tickets"), tool("close", "Close a ticket"))
	d.expect(0, d.guard([]string{"", "tickets"}, "review", "tickets", "--terminal"), "\n  The server says version 2.0.\n", "Approved")
	d.expect(0, d.guard(nil, "status", "--json"), `"approvedVersion": "2.0"`)
}
