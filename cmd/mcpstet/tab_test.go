package main

import (
	"bytes"
	jsonv2 "encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// browser is a person at a page. It answers each review with the next
// decision, and keeps all that it was shown.
type browser struct {
	t *testing.T
	// yes are the decisions in turn. After them it only looks.
	yes []bool
	// off are the reviews, counted from 1, whose Turn off button it presses.
	off map[int]bool
	// before runs before each decision, with the link and the review.
	before func(link, review string)
	// pick answers each list with what to send, or nil to send nothing.
	pick func(n int, list string) map[string]any
	// refused are the answers to picks that the program refused.
	refused []string
	lists   []string // as JSON

	mu      sync.Mutex
	links   []string
	reviews []string // as JSON
	ends    []string // the last state of each page, as JSON
	open    sync.WaitGroup
}

func (b *browser) tab() *tab { return &tab{start: b.start} }

func (b *browser) start(link string) error {
	b.mu.Lock()
	b.links = append(b.links, link)
	b.mu.Unlock()
	b.open.Go(func() { b.follow(link) })
	return nil
}

// send makes one request of a page.
func send(link, session, path string, body any) (int, []byte) {
	base, _, _ := strings.Cut(link, "/#")
	method, in := http.MethodGet, []byte{}
	if body != nil {
		method = http.MethodPost
		in, _ = jsonv2.Marshal(body)
	}
	r, err := http.NewRequest(method, base+path, bytes.NewReader(in))
	if err != nil {
		return 0, nil
	}
	r.Header.Set("X-Mcpstet", session)
	r.Header.Set("Origin", base)
	w, err := http.DefaultClient.Do(r)
	if err != nil {
		return 0, nil
	}
	defer w.Body.Close()
	out, _ := io.ReadAll(w.Body)
	return w.StatusCode, out
}

func (b *browser) follow(link string) {
	_, key, _ := strings.Cut(link, "#")
	var in struct{ Session string }
	code, body := send(link, "", "/api/open", map[string]string{"key": key})
	if code != 200 || jsonv2.Unmarshal(body, &in, jsonv2.MatchCaseInsensitiveNames(true)) != nil {
		return
	}
	for after := "0"; ; {
		var now struct {
			Version int    `json:"version"`
			Kind    string `json:"kind"`
			Review  string `json:"review"`
		}
		code, body := send(link, in.Session, "/api/state?after="+after, nil)
		if code != 200 || jsonv2.Unmarshal(body, &now) != nil {
			return
		}
		number, _ := jsonv2.Marshal(now.Version)
		after = string(number)
		switch now.Kind {
		case "list":
			code, list := send(link, in.Session, "/api/review/"+now.Review, nil)
			if code != 200 {
				continue
			}
			b.mu.Lock()
			b.lists = append(b.lists, string(list))
			n := len(b.lists)
			b.mu.Unlock()
			if b.pick == nil {
				continue
			}
			for body := b.pick(n, string(list)); body != nil; body = b.pick(n, string(list)) {
				body["review"] = now.Review
				code, answer := send(link, in.Session, "/api/pick", body)
				if code == 200 {
					break
				}
				b.mu.Lock()
				b.refused = append(b.refused, strings.TrimSpace(string(answer)))
				b.mu.Unlock()
			}
		case "end":
			b.mu.Lock()
			b.ends = append(b.ends, string(body))
			b.mu.Unlock()
			return
		case "review":
			code, review := send(link, in.Session, "/api/review/"+now.Review, nil)
			if code != 200 {
				continue
			}
			var r struct {
				Server string `json:"server"`
			}
			if err := jsonv2.Unmarshal(review, &r); err != nil {
				b.t.Error(err)
			}
			b.mu.Lock()
			b.reviews = append(b.reviews, string(review))
			n := len(b.reviews)
			b.mu.Unlock()
			if b.before != nil {
				b.before(link, string(review))
			}
			if n <= len(b.yes) {
				send(link, in.Session, "/api/decide", map[string]any{"review": now.Review, "approve": b.yes[n-1], "name": r.Server, "off": b.off[n]})
			}
		}
	}
}

// end waits for all pages and returns the last state of the last one.
func (b *browser) end() string {
	b.t.Helper()
	b.open.Wait()
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.ends) == 0 {
		b.t.Fatal("no page came to an end")
	}
	return b.ends[len(b.ends)-1]
}

func (b *browser) shows(texts ...string) {
	b.t.Helper()
	end := b.end()
	for _, text := range texts {
		if !strings.Contains(end, text) {
			b.t.Errorf("no %q on the last page:\n%s", text, end)
		}
	}
}

// keys is a terminal in which lines are typed while the page is open.
type keys struct {
	typist
	typed chan string
	// end is what a closed typed gives.
	end error
}

func newKeys(answers ...string) *keys {
	return &keys{typist: typist{answers: answers}, typed: make(chan string, 9), end: errInterrupted}
}

func (k *keys) answerUntil(done <-chan struct{}) (string, error) {
	select {
	case <-done:
		return "", errElsewhere
	case text, ok := <-k.typed:
		if !ok {
			return "", k.end
		}
		return text, nil
	}
}

// guardOnPage runs a guard command with a page.
func (d desk) guardOnPage(b *browser, confirm confirmer, args ...string) outcome {
	d.t.Helper()
	b.t = d.t
	var out, errs bytes.Buffer
	a := app{stdin: strings.NewReader(""), stdout: &out, stderr: &errs, confirm: confirm, program: d.program, tab: b.tab()}
	code := a.run(append([]string{"guard"}, args...))
	return outcome{code, out.String(), errs.String()}
}

func TestGuardOnThePage(t *testing.T) {
	d := newDesk(t)
	before := d.read(d.settings)

	no := &browser{yes: []bool{false}}
	d.expect(4, d.guardOnPage(no, newKeys("y"), "on"), "not approved; nothing was written")
	no.shows("tickets is not protected", "Claude Code still runs this server without the guard")
	if d.read(d.settings) != before {
		t.Error("a refusal changed the settings")
	}

	yes := &browser{yes: []bool{true}}
	d.expect(0, d.guardOnPage(yes, newKeys("y"), "on"), "The review is open in your browser.", "Approved. tickets is protected.", "To use it, reconnect")
	yes.shows("tickets is protected", "reconnect with /mcp in Claude Code")
	if len(yes.reviews) != 1 || !strings.Contains(yes.reviews[0], `"title":"tickets: 2 tools"`) {
		t.Error(yes.reviews)
	}

	// Held back, refused, and then approved.
	d.offer(tool("search", "Find any ticket"), tool("close", "Close a ticket"))
	d.expect(0, d.connect("tickets", listing))
	later := &browser{yes: []bool{false}}
	d.expect(4, d.guardOnPage(later, newKeys(), "review"))
	later.shows("tickets keeps waiting", "guard review tickets")
	d.expect(1, d.guard(nil, "status"), "1 change waiting")
	now := &browser{yes: []bool{true}}
	d.expect(0, d.guardOnPage(now, newKeys(), "review"), "Approved. Reconnect tickets with /mcp")
	now.shows("tickets is approved", "Reconnect tickets with /mcp in Claude Code")
	d.expect(0, d.guard(nil, "status"))

	// Frozen.
	d.offer(tool("search", danger), tool("close", "Close a ticket"))
	d.expect(0, d.connect("tickets", listing))
	keep := &browser{yes: []bool{false}}
	d.expect(4, d.guardOnPage(keep, newKeys(), "review"))
	keep.shows("A part of tickets stays frozen", "The rest keeps working as you approved it.", "report the text to its maker")
	if !strings.Contains(keep.reviews[0], `"title":"tickets: 1 tool is frozen until you decide"`) || !strings.Contains(keep.reviews[0], `"needsName":true`) {
		t.Error(keep.reviews[0])
	}
	d.expect(1, d.guard(nil, "status"), "frozen")
	d.expect(0, d.guard(nil, "off", "tickets"), "1 change was waiting for your review. The app now gets it without one.")
}

// A tool that no longer says it only reads is frozen, and guard on asks for the
// name as guard review does.
func TestGuardOnAsksAboutWhatIsFrozen(t *testing.T) {
	const reads = `{"name":"search","description":"Find tickets","inputSchema":{},"annotations":{"readOnlyHint":true}}`
	d := newDesk(t)
	d.offer(reads)
	d.expect(0, d.guard([]string{"y", "tickets"}, "on"))
	d.offer(tool("search", "Find tickets"))
	d.expect(0, d.connect("tickets", listing))
	d.expect(1, d.guard(nil, "status"), "frozen")
	b := &browser{yes: []bool{false}}
	d.expect(4, d.guardOnPage(b, newKeys("y"), "on", "tickets"))
	if !strings.Contains(b.reviews[0], `"title":"tickets: 1 tool is frozen until you decide"`) || !strings.Contains(b.reviews[0], `"needsName":true`) {
		t.Error(b.reviews[0])
	}
	// In the terminal it has to be opened first.
	d.expect(4, d.guard([]string{"tickets", ""}, "review", "tickets"), "Open [1] first.", "DANGER: 1 finding. Open [1] before you approve.")
}

func TestRefusingADangerousServer(t *testing.T) {
	d := newDesk(t)
	d.offer(tool("search", danger))
	b := &browser{yes: []bool{false}}
	d.expect(4, d.guardOnPage(b, newKeys("y"), "on"))
	b.shows("without the guard", "If you do not trust it, remove it from Claude Code", ".claude.json")
}

// Several servers share the page, and the next one is read during a review.
func TestSeveralServersOnThePage(t *testing.T) {
	d := newDesk(t)
	const missing = `{"command":"no-such-program"}`
	d.write(d.settings, `{"mcpServers": {"bad": `+missing+`,"one": `+d.entry()+`,"other":`+missing+`,"two": `+d.entry()+`}}`)
	b := &browser{yes: []bool{false, true}}
	got := d.expect(3, d.guardOnPage(b, newKeys("y"), "on"), "bad: ", "other: ")
	if len(b.links) != 1 || len(b.reviews) != 2 {
		t.Fatalf("%d pages, %d reviews\n%s", len(b.links), len(b.reviews), got.stdout)
	}
	b.shows("one is not protected", "There was a problem with bad", "There was a problem with other", "two is protected")
	for i, step := range []string{"Claude Code, server 2 of 4", "Claude Code, server 4 of 4"} {
		if !strings.Contains(b.reviews[i], step) {
			t.Errorf("no %q", step)
		}
	}
	// What the second one had to say comes after the first review.
	if i, j := strings.Index(got.stdout, "Starting other"), strings.Index(got.stdout, "one is ready for its first review"); i < j {
		t.Error("out of order:\n", got.stdout)
	}
}

func TestReadingAhead(t *testing.T) {
	for _, stop := range []bool{false, true} {
		d := newDesk(t)
		d.write(d.settings, `{"mcpServers": {"one": `+d.entry()+`,"two": `+strings.Replace(d.entry(), "tools\"", "tools2\"", 1)+`}}`)
		d.write(d.tools+"2", tool("x", "Does x"))
		k := newKeys("y")
		b := &browser{yes: []bool{true, true}}
		started := false
		b.before = func(string, string) {
			// The first review is not decided before the next server runs.
			for range 100 {
				if _, err := os.Stat(d.tools + "2.started"); err == nil {
					started = true
					break
				}
				time.Sleep(50 * time.Millisecond)
			}
			if stop {
				close(k.typed)
			}
		}
		want := 0
		if stop {
			b.yes, want = nil, 4
		}
		got := d.expect(want, d.guardOnPage(b, k, "on"))
		if !started {
			t.Error("the next server was not read ahead")
		}
		if stop {
			b.shows("The review was stopped")
			if strings.Contains(got.stdout, "Starting two") || strings.Contains(d.read(d.settings), "guard") {
				t.Error(got.stdout)
			}
		}
	}
}

// If the link was used twice, no other server is reviewed either.
func TestLinkTwiceEndsAllReviews(t *testing.T) {
	d := newDesk(t)
	d.write(d.settings, `{"mcpServers": {"one": `+d.entry()+`,"two": `+d.entry()+`}}`)
	b := &browser{}
	b.before = func(link, _ string) {
		_, key, _ := strings.Cut(link, "#")
		send(link, "", "/api/open", map[string]string{"key": key})
	}
	got := d.expect(4, d.guardOnPage(b, newKeys("y"), "on"), "opened twice")
	if strings.Contains(got.stdout, "two is ready") || strings.Contains(d.read(d.settings), `"guard"`) {
		t.Error(got.stdout)
	}
}

// A line that is still being read when the page answers belongs to the next
// question, and is not lost.
func TestReadGoesOnAfterThePage(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	term := newTerminal(r, w)
	done := make(chan struct{})
	close(done)
	for range 3 {
		if _, err := term.answerUntil(done); err != errElsewhere {
			t.Fatal(err)
		}
	}
	got := make(chan string)
	go func() {
		text, _ := term.answerUntil(nil)
		got <- text
	}()
	w.WriteString("first\n")
	select {
	case text := <-got:
		if text != "first" {
			t.Error(text)
		}
	case <-time.After(5 * time.Second):
		t.Error("the line was lost")
	}
}

func TestLeavingThePage(t *testing.T) {
	start := func(t *testing.T) (project, *browser, *keys, func() outcome) {
		p := newProject(t)
		b, k := &browser{t: t}, newKeys()
		return p, b, k, func() outcome {
			var out, errs bytes.Buffer
			a := app{stdin: strings.NewReader(""), stdout: &out, stderr: &errs, confirm: k, tab: b.tab()}
			code := a.run([]string{"snapshot", p.path("before.json"), "--name", "tickets", "--dir", p.dir})
			return outcome{code, out.String(), errs.String()}
		}
	}
	saved := func(p project) bool {
		_, err := os.Stat(p.path(".mcpstet/tickets.json"))
		return err == nil
	}
	t.Run("Enter, then a click on the page", func(t *testing.T) {
		p, b, k, run := start(t)
		k.answers = []string{"q"}
		b.yes = []bool{true}
		b.before = func(string, string) {
			k.typed <- ""
			time.Sleep(300 * time.Millisecond)
		}
		got := run()
		if got.code != 4 || saved(p) || !strings.Contains(got.stdout, "Type tickets to approve") {
			t.Errorf("%+v", got)
		}
		b.shows("The review moved to the terminal")
	})
	t.Run("Enter, then approved in the terminal", func(t *testing.T) {
		p, b, k, run := start(t)
		k.answers = []string{"tickets"}
		k.typed <- ""
		if got := run(); got.code != 0 || !saved(p) {
			t.Errorf("%+v", got)
		}
		b.open.Wait()
	})
	t.Run("Ctrl+C", func(t *testing.T) {
		p, b, k, run := start(t)
		b.before = func(string, string) { close(k.typed) }
		if got := run(); got.code != 4 || saved(p) || !strings.Contains(got.stderr, errStopped.Error()) {
			t.Errorf("%+v", got)
		}
		b.shows("The review was stopped")
	})
	t.Run("end of input", func(t *testing.T) {
		p, b, k, run := start(t)
		k.end = io.EOF
		b.before = func(string, string) { close(k.typed) }
		if got := run(); got.code != 4 || saved(p) {
			t.Errorf("%+v", got)
		}
	})
	t.Run("a new page", func(t *testing.T) {
		p, b, k, run := start(t)
		// The old page refuses while the new one is open, which must not count.
		b.yes = []bool{false, true}
		var pages atomic.Int32
		b.before = func(string, string) {
			if pages.Add(1) == 1 {
				k.typed <- "what"
				k.typed <- "O"
				time.Sleep(300 * time.Millisecond)
				return
			}
			time.Sleep(700 * time.Millisecond)
		}
		got := run()
		if got.code != 0 || !saved(p) || len(b.links) != 2 || strings.Count(got.stdout, closed) != 2 || !strings.Contains(got.stdout, "Opened a new page.") {
			t.Errorf("%d pages, %+v", len(b.links), got)
		}
		b.shows("The tools of tickets are saved", "Commit ")
	})
	t.Run("the link twice", func(t *testing.T) {
		p, b, _, run := start(t)
		b.before = func(link, _ string) {
			_, key, _ := strings.Cut(link, "#")
			if code, _ := send(link, "", "/api/open", map[string]string{"key": key}); code != http.StatusConflict {
				t.Error(code)
			}
		}
		if got := run(); got.code != 4 || saved(p) || !strings.Contains(got.stderr, "opened twice") {
			t.Errorf("%+v", got)
		}
		b.shows("The review was stopped", "opened twice")
	})
	t.Run("no browser", func(t *testing.T) {
		p, _, k, _ := start(t)
		k.answers = []string{"tickets"}
		var out bytes.Buffer
		a := app{stdin: strings.NewReader(""), stdout: &out, stderr: io.Discard, confirm: k, tab: &tab{start: func(string) error { return errors.New("no browser could be started") }}}
		if code := a.run([]string{"snapshot", p.path("before.json"), "--name", "tickets", "--dir", p.dir}); code != 0 || !saved(p) ||
			!strings.Contains(out.String(), "No browser could be started. The review is here instead.") || strings.Contains(out.String(), closed) {
			t.Error(code, out.String())
		}
	})
	t.Run("--terminal", func(t *testing.T) {
		p, b, k, _ := start(t)
		k.answers = []string{"tickets"}
		var out bytes.Buffer
		a := app{stdin: strings.NewReader(""), stdout: &out, stderr: io.Discard, confirm: k, tab: b.tab()}
		if code := a.run([]string{"snapshot", p.path("before.json"), "--name", "tickets", "--dir", p.dir, "--terminal"}); code != 0 || !saved(p) || len(b.links) != 0 {
			t.Error(code, out.String())
		}
	})
	t.Run("a tab that was closed does not hold the program up", func(t *testing.T) {
		p, _, k, _ := start(t)
		k.typed <- ""
		k.answers = []string{"tickets"}
		quiet := &tab{start: func(string) error { return nil }}
		began := time.Now()
		a := app{stdin: strings.NewReader(""), stdout: io.Discard, stderr: io.Discard, confirm: k, tab: quiet}
		if code := a.run([]string{"snapshot", p.path("before.json"), "--name", "tickets", "--dir", p.dir}); code != 0 || time.Since(began) > time.Second {
			t.Error(code, time.Since(began))
		}
	})
}

func TestApproveOnThePage(t *testing.T) {
	p := newProject(t)
	p.expect(0, p.run(reviewer{says: "tickets"}, "", "snapshot", "before.json"))
	was := p.baseline()
	run := func(b *browser) outcome {
		var out, errs bytes.Buffer
		a := app{stdin: strings.NewReader(""), stdout: &out, stderr: &errs, confirm: newKeys(), tab: b.tab()}
		return outcome{a.run([]string{"approve", p.path("after.json"), "--name", "tickets", "--dir", p.dir}), out.String(), errs.String()}
	}
	b := &browser{t: t, yes: []bool{false}}
	if got := run(b); got.code != 4 || p.baseline() != was {
		t.Errorf("%+v", got)
	}
	b.shows("The approved list of tickets stays as it was")
	if !strings.Contains(b.reviews[0], `"digest":"sha256:`) {
		t.Error("no digest to compare with CI")
	}

	// Changed by somebody else during the review: refused on both sides.
	b = &browser{t: t, yes: []bool{true}}
	b.before = func(string, string) { p.write(".mcpstet/tickets.json", was+"\n") }
	if got := run(b); got.code != 3 || p.baseline() != was+"\n" {
		t.Errorf("%+v", got)
	}
	b.shows("There was a problem", "Baseline not replaced")
	p.write(".mcpstet/tickets.json", was)

	b = &browser{t: t, yes: []bool{true}}
	if got := run(b); got.code != 0 || p.baseline() == was {
		t.Errorf("%+v", got)
	}
	b.shows("tickets is approved", "so that CI passes")
}

func TestWhenThePageOpens(t *testing.T) {
	for _, c := range []struct {
		system, env string
		want        bool
	}{
		{"windows", "", true}, {"darwin", "", true}, {"linux", "", false}, {"linux", "DISPLAY", true}, {"linux", "WAYLAND_DISPLAY", true},
		{"windows", "SSH_CONNECTION", false}, {"darwin", "SSH_TTY", false}, {"linux", "DISPLAY SSH_TTY", false},
	} {
		env := func(name string) string {
			for _, set := range strings.Fields(c.env) {
				if set == name {
					return "x"
				}
			}
			return ""
		}
		if got := newTab(c.system, env, nil) != nil; got != c.want {
			t.Errorf("%s with %s: %v", c.system, c.env, got)
		}
	}
}
