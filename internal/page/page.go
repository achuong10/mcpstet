// Package page shows a review in the browser and gets the decision.
//
// It serves this computer only, and only while a command waits for a person.
// It never opens a connection, and it cannot write approvals: it only answers
// what the terminal would have asked.
package page

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/alx-chuong/mcpstet/internal/display"
)

// Files are the pages, scripts and styles, in the folder files.
//
//go:embed files
var Files embed.FS

// ErrTwice means that a second program used the link, so somebody else may
// have the page.
var ErrTwice = errors.New("the link to the page was opened twice, so the review was stopped; nothing more was approved")

const (
	// patience is how long a request waits for something new, and goodbye how
	// long the last page has to arrive.
	patience = 25 * time.Second
	goodbye  = 2 * time.Second
	// header carries the second value.
	header = "X-Mcpstet"
	// maxBody is more than any request of the page needs. Approve all needs
	// about 120 bytes for each row.
	maxBody = 1 << 20
)

// Message is something the reader gets to know, such as what happened after a
// decision.
type Message struct {
	Title string   `json:"title"`
	Lines []string `json:"lines"`
}

// Page is one tab that shows reviews, one after the other.
type Page struct {
	host   string
	server *http.Server
	start  func(url string) error

	mu sync.Mutex
	// key opens the page once. used has the ones that did.
	key  string
	used []string
	// session is the second value, or "" before the page was opened.
	session string
	now     state
	// changed is closed when now is another one.
	changed chan struct{}
	review  *review
	twice   bool
	// told is closed when the page got the last state.
	told chan struct{}
	// waiting is how many requests wait for a new state, and seen when the page
	// last asked for anything.
	waiting int
	seen    time.Time
}

// state is what the page shows. A new one has a higher version.
type state struct {
	Version int `json:"version"`
	// Kind is "wait", "review", "list" or "end".
	Kind string `json:"kind"`
	// Review is the id of the one to show.
	Review string `json:"review"`
	Message
	// Results are the messages so far, one for each server.
	Results []Message `json:"results"`
}

// review is one that waits for a decision.
type review struct {
	id   string
	ctx  context.Context
	body []byte
	// name has to come with an approval, unless it is "".
	name string
	// decided is closed after approved is set.
	decided  chan struct{}
	approved bool
	// off means that the review offers to turn something off, and turned that
	// the person did.
	off, turned bool
	// list is set if this is a list to pick from, and choice is the pick.
	list   *List
	choice Choice
}

// Open serves the page and opens its link with start, which is Browser outside
// of tests.
func Open(start func(url string) error) (*Page, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	p := &Page{
		host: listener.Addr().String(), start: start,
		now:     state{Version: 1, Kind: "wait"},
		changed: make(chan struct{}), told: make(chan struct{}),
	}
	p.server = &http.Server{
		Handler:           p.handler(),
		ReadHeaderTimeout: 10 * time.Second,
		MaxHeaderBytes:    1 << 14,
		// The terminal belongs to the review.
		ErrorLog: log.New(io.Discard, "", 0),
	}
	go p.server.Serve(listener)
	if err := p.Reopen(); err != nil {
		p.server.Close()
		return nil, err
	}
	return p, nil
}

// Reopen starts the browser with a new link. A page that is open already can
// no longer do anything.
func (p *Page) Reopen() error {
	p.mu.Lock()
	p.key, p.session = secret(), ""
	link := "http://" + p.host + "/#" + p.key
	// Requests of the old page that still wait get told.
	p.wake()
	p.mu.Unlock()
	return p.start(link)
}

// secret makes 256 random bits for a link or a header.
func secret() string {
	b := make([]byte, 32)
	rand.Read(b) // never fails
	return base64.RawURLEncoding.EncodeToString(b)
}

func same(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

// wake tells every waiting request to look again. It needs the lock.
func (p *Page) wake() {
	close(p.changed)
	p.changed = make(chan struct{})
}

// set shows something else. It needs the lock. The last state stays.
func (p *Page) set(kind, review string, m Message) {
	if p.now.Kind == "end" {
		return
	}
	p.now = state{p.now.Version + 1, kind, review, m, p.now.Results}
	p.wake()
}

// ErrOff means that the person chose to turn off what the review is about.
var ErrOff = errors.New("turned off")

// Ask shows a review and waits for the decision. If ctx ends first, the page
// can no longer decide, and Ask returns its error.
func (p *Page) Ask(ctx context.Context, r display.Review, about About) (approved bool, err error) {
	c := describe(r, about)
	body, err := json.Marshal(c)
	if err != nil {
		return false, err
	}
	w := &review{id: secret(), ctx: ctx, body: body, decided: make(chan struct{}), off: c.Off != ""}
	if c.NeedsName {
		w.name = r.Server
	}
	p.mu.Lock()
	if p.twice {
		p.mu.Unlock()
		return false, ErrTwice
	}
	p.review = w
	p.set("review", w.id, Message{})
	p.mu.Unlock()

	select {
	case <-w.decided:
	case <-ctx.Done():
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.review = nil
	select {
	case <-w.decided:
		// Also if ctx ended after it.
	default:
		p.set("wait", "", Message{})
		return false, ctx.Err()
	}
	if p.twice {
		return false, ErrTwice
	}
	if w.turned {
		return false, ErrOff
	}
	return w.approved, nil
}

// Wait says what happens while there is nothing to decide.
func (p *Page) Wait(m Message) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.set("wait", "", m)
}

// Say keeps a message, such as what happened after a decision, for the page
// that ends the reviews.
func (p *Page) Say(m Message) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.now.Kind != "end" {
		p.now.Results = append(p.now.Results[:len(p.now.Results):len(p.now.Results)], m)
	}
}

// Close shows the last page and stops serving. An empty message leaves it to
// the ones from Say.
func (p *Page) Close(m Message) {
	p.mu.Lock()
	p.set("end", "", m)
	// Nobody is there if the tab was closed.
	there := p.waiting > 0 || time.Since(p.seen) < goodbye
	p.mu.Unlock()
	if there {
		select {
		case <-p.told:
		case <-time.After(goodbye):
		}
	}
	ctx, stop := context.WithTimeout(context.Background(), goodbye)
	defer stop()
	if p.server.Shutdown(ctx) != nil {
		p.server.Close()
	}
}

func (p *Page) handler() http.Handler {
	mux := http.NewServeMux()
	for path, kind := range map[string]string{
		"index.html": "text/html", "page.js": "text/javascript", "page.css": "text/css",
		"cards.js": "text/javascript", "cards.css": "text/css",
	} {
		b, err := Files.ReadFile("files/" + path)
		if err != nil {
			panic(err) // It is part of the program.
		}
		if path == "index.html" {
			path = "{$}"
		}
		mux.HandleFunc("GET /"+path, func(w http.ResponseWriter, r *http.Request) {
			// Not looked up, because Windows can be set to another type.
			w.Header().Set("Content-Type", kind+"; charset=utf-8")
			w.Write(b)
		})
	}
	mux.HandleFunc("POST /api/open", p.opened)
	mux.HandleFunc("GET /api/state", p.state)
	mux.HandleFunc("GET /api/review/{id}", p.show)
	mux.HandleFunc("POST /api/decide", p.decide)
	mux.HandleFunc("POST /api/pick", p.pick)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		// The texts are from strangers. The page only ever shows them as text,
		// and these rules hold even if it had a fault.
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src data:; base-uri 'none'; form-action 'none'; frame-ancestors 'none'; require-trusted-types-for 'script'; trusted-types 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Cache-Control", "no-store")
		if !p.fromPage(r) {
			http.Error(w, "This page belongs to MCPstet.", http.StatusForbidden)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		mux.ServeHTTP(w, r)
	})
}

// fromPage refuses requests that another website makes, also one that points
// its own name at this computer.
func (p *Page) fromPage(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	switch {
	case r.Host != p.host:
		return false
	case origin != "" && origin != "http://"+p.host:
		return false
	case origin == "" && r.Method != http.MethodGet:
		return false
	}
	switch r.Header.Get("Sec-Fetch-Site") {
	case "", "none", "same-origin":
		return true
	}
	return false
}

// refuse answers with a short code that the page knows.
func refuse(w http.ResponseWriter, status int, code string) { http.Error(w, code, status) }

func read(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.UnmarshalRead(r.Body, v, json.RejectUnknownMembers(true)); err != nil {
		refuse(w, http.StatusBadRequest, "unreadable")
		return false
	}
	return true
}

func write(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.MarshalWrite(w, v)
}

// opened trades the key of the link for the second value.
func (p *Page) opened(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Key string `json:"key"`
	}
	if !read(w, r, &in) {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, old := range p.used {
		if same(in.Key, old) {
			p.stopTwice()
			refuse(w, http.StatusConflict, "twice")
			return
		}
	}
	if p.key == "" || !same(in.Key, p.key) {
		refuse(w, http.StatusForbidden, "old")
		return
	}
	p.used = append(p.used, p.key)
	p.key, p.session = "", secret()
	write(w, map[string]string{"session": p.session})
}

// stopTwice ends everything, because two programs have the link. It needs the
// lock.
func (p *Page) stopTwice() {
	p.twice = true
	if w := p.review; w != nil && !w.done() {
		close(w.decided)
	}
	p.set("end", "", Message{Title: "The review was stopped", Lines: []string{
		"This link was opened twice, so another program may have it. Nothing more was approved.",
		"Run the command again to go on. With --terminal, the review stays in the terminal.",
	}})
}

func (w *review) done() bool {
	select {
	case <-w.decided:
		return true
	default:
		return false
	}
}

// allowed checks the second value. It needs the lock.
func (p *Page) allowed(w http.ResponseWriter, r *http.Request) bool {
	if p.session != "" && same(r.Header.Get(header), p.session) {
		p.seen = time.Now()
		return true
	}
	refuse(w, http.StatusForbidden, "old")
	return false
}

// state answers once there is something newer than what the page has.
func (p *Page) state(w http.ResponseWriter, r *http.Request) {
	after, _ := strconv.Atoi(r.URL.Query().Get("after"))
	late := time.After(patience)
	count := func(n int) {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.waiting += n
		p.seen = time.Now()
	}
	for waiting := true; ; {
		p.mu.Lock()
		if !p.allowed(w, r) {
			p.mu.Unlock()
			return
		}
		now, changed := p.now, p.changed
		p.mu.Unlock()
		if now.Version > after || !waiting {
			write(w, now)
			if now.Kind == "end" {
				p.mu.Lock()
				select {
				case <-p.told:
				default:
					close(p.told)
				}
				p.mu.Unlock()
			}
			return
		}
		count(1)
		select {
		case <-changed:
		case <-late:
			waiting = false
		case <-r.Context().Done():
			// The tab was closed, or the browser with it.
			p.mu.Lock()
			p.waiting, p.seen = p.waiting-1, time.Time{}
			p.mu.Unlock()
			return
		}
		count(-1)
	}
}

// show sends the review that waits.
func (p *Page) show(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.allowed(w, r) {
		return
	}
	if p.review == nil || !same(r.PathValue("id"), p.review.id) {
		refuse(w, http.StatusConflict, "over")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(p.review.body)
}

// decide takes the decision about the review that waits, once.
func (p *Page) decide(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Review  string `json:"review"`
		Approve bool   `json:"approve"`
		Name    string `json:"name"`
		// Off is the third button, which only some reviews have.
		Off bool `json:"off"`
	}
	if !read(w, r, &in) {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.allowed(w, r) {
		return
	}
	now := p.review
	switch {
	case now == nil || now.list != nil || !same(in.Review, now.id) || now.done() || now.ctx.Err() != nil:
		refuse(w, http.StatusConflict, "over")
		return
	case in.Off && (!now.off || in.Approve):
		refuse(w, http.StatusBadRequest, "unreadable")
		return
	case in.Approve && now.name != "" && in.Name != now.name:
		refuse(w, http.StatusForbidden, "name")
		return
	}
	now.approved, now.turned = in.Approve, in.Off
	close(now.decided)
	p.set("wait", "", Message{})
	write(w, struct{}{})
}

// pick takes what the person picked on the list that waits, once. A row counts
// only with the version that the page showed, and rows are approved together
// only as the page offered it.
func (p *Page) pick(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Review string `json:"review"`
		// Look is the row to look at.
		Look *Pick `json:"look"`
		// All are the rows to approve together.
		All []Pick `json:"all"`
		// Update is the version to take now.
		Update *Pick `json:"update"`
		// Turn is the row to turn off or on.
		Turn *Pick `json:"turn"`
	}
	if !read(w, r, &in) {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.allowed(w, r) {
		return
	}
	now := p.review
	if now == nil || now.list == nil || !same(in.Review, now.id) || now.done() || now.ctx.Err() != nil {
		refuse(w, http.StatusConflict, "over")
		return
	}
	var choice Choice
	switch {
	case in.Look != nil && in.All != nil, in.Update != nil && (in.Look != nil || in.All != nil),
		in.Turn != nil && (in.Look != nil || in.All != nil || in.Update != nil):
		refuse(w, http.StatusBadRequest, "unreadable")
		return
	case in.Turn != nil:
		if !now.list.turns(*in.Turn) {
			refuse(w, http.StatusConflict, "version")
			return
		}
		choice.Turn = in.Turn.Row
	case in.Update != nil:
		if !now.list.waits(*in.Update) {
			refuse(w, http.StatusConflict, "version")
			return
		}
		choice.Update = in.Update.Row
	case in.Look != nil:
		if !now.list.open(*in.Look) {
			refuse(w, http.StatusConflict, "version")
			return
		}
		choice.Row = in.Look.Row
	case in.All != nil:
		offered := now.list.together()
		if len(offered) == 0 || len(in.All) != len(offered) {
			refuse(w, http.StatusConflict, "version")
			return
		}
		for i, pick := range in.All {
			if !same(pick.Row, offered[i].Row) || !same(pick.Version, offered[i].Version) {
				refuse(w, http.StatusConflict, "version")
				return
			}
			choice.All = append(choice.All, pick.Row)
		}
	}
	now.choice = choice
	close(now.decided)
	p.set("wait", "", Message{})
	write(w, struct{}{})
}
