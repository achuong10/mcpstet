package main

// What the page and the recording share: one server that changed, and a real run of
// "guard review" about it. Everything that decides is MCPstet's own code.

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/alx-chuong/mcpstet/internal/catalog"
	"github.com/alx-chuong/mcpstet/internal/clients"
	"github.com/alx-chuong/mcpstet/internal/gate"
	"github.com/alx-chuong/mcpstet/internal/guard"
)

// demoChange is one server before and after a change. The lists are the bytes of saved tool
// lists, in any form that "mcpstet snapshot" reads.
type demoChange struct {
	Server  string `json:"server"`
	Package string `json:"package"`
	// Approved is what a person approved, and Sent what the server says now.
	Approved []byte `json:"approved"`
	Sent     []byte `json:"sent"`
	// Versions are what the server says its version was and is, or "".
	Was string `json:"was"`
	Now string `json:"now"`
}

// demoGets is what the app gets from the guard.
type demoGets struct {
	// State is "passed", "held" or "frozen".
	State string `json:"state"`
	// Tools is the list that the app gets, and Instructions what else it gets.
	Tools        jsontext.Value `json:"tools"`
	Instructions string         `json:"instructions"`
	// Held and Frozen name what waits. Refused are the tools that cannot be called.
	Held    []string `json:"held"`
	Frozen  []string `json:"frozen"`
	Refused []string `json:"refused"`
	// Gone are tools of the first list that the server no longer has. The guard passes that on.
	Gone []string `json:"gone"`
}

type demoSession struct {
	change demoChange
	sent   *catalog.Catalog
	store  *guard.Store
	// first names the tools that were approved at the start.
	first []string

	host, session string
	out           demoText
	over          chan struct{}
	code          int
}

type demoText struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (t *demoText) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.b.Write(p)
}
func (t *demoText) String() string { t.mu.Lock(); defer t.mu.Unlock(); return t.b.String() }

// demoOpen approves the first list and lets the guard see the second one, with the same
// calls as a session of the guard. The home folder has to be an empty one for the demo.
func demoOpen(c demoChange) (*demoSession, demoGets, error) {
	fail := func(what string, err error) (*demoSession, demoGets, error) {
		return nil, demoGets{}, fmt.Errorf("%s: %w", what, err)
	}
	approved, err := catalog.Parse(c.Approved)
	if err != nil {
		return fail("The approved list", err)
	}
	sent, err := catalog.Parse(c.Sent)
	if err != nil {
		return fail("The new list", err)
	}
	// What the guard records, it got from a server that also answered initialize.
	approved.HasServerResult, sent.HasServerResult = true, true
	approved.Version, sent.Version = catalog.AllowedVersion(c.Was), catalog.AllowedVersion(c.Now)

	home, err := os.UserHomeDir()
	if err != nil {
		return fail("The home folder", err)
	}
	folder, err := guard.Folder()
	if err != nil {
		return fail("The home folder", err)
	}
	if err := os.RemoveAll(folder); err != nil {
		return fail("The approvals", err)
	}
	entry, err := jsonv2.Marshal(map[string]any{"mcpServers": map[string]any{c.Server: map[string]any{"command": "npx", "args": []string{"-y", c.Package}}}})
	if err != nil {
		return fail("The settings", err)
	}
	file := filepath.Join(home, ".claude.json")
	if err := os.WriteFile(file, entry, 0o600); err != nil {
		return fail("The settings", err)
	}
	settings, err := clients.Load(file, home)
	if err != nil {
		return fail("The settings", err)
	}
	if len(settings.Servers) != 1 {
		return fail("The settings", errors.New("they do not hold one server"))
	}
	server := settings.Servers[0]
	if err := settings.Protect(server, "mcpstet", clients.Options{Quiet: true}); err != nil {
		return fail("The settings", err)
	}
	store, err := guard.Create(server.ID)
	if err != nil {
		return fail("The approvals", err)
	}
	if err := store.Approve(nil, approved); err != nil {
		return fail("The approvals", err)
	}
	s := &demoSession{change: c, sent: sent, store: store}
	for _, t := range approved.Tools {
		s.first = append(s.first, t.Name)
	}
	gets, err := s.connect()
	if err != nil {
		return fail("The new list", err)
	}
	return s, gets, nil
}

// connect is what happens when the app asks the server for its tools.
func (s *demoSession) connect() (demoGets, error) {
	var gets demoGets
	approved, _, err := s.store.Approved()
	if err != nil {
		return gets, err
	}
	held, err := s.store.Held()
	if err != nil {
		return gets, err
	}
	state := gate.State{Approved: approved, Held: held.Held, Verdicts: gate.Verdicts{}}
	step := func(message string, decide func([]byte) (gate.Outcome, error)) ([]byte, error) {
		out, err := decide([]byte(message))
		if err != nil {
			return nil, err
		}
		before := state.Held
		if state.Held = out.Held; !out.Held.Equal(before) {
			version := s.sent.Version
			if _, err := s.store.MergeHeld(before, state, &version); err != nil {
				return nil, err
			}
		}
		return out.Message, nil
	}

	hello := `{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2025-11-25","capabilities":{"tools":{}},"serverInfo":{"name":"demo","version":"1"}`
	if s.sent.Instructions != nil {
		hello += `,"instructions":` + string(s.sent.Instructions)
	}
	answer, err := step(hello+`}}`, func(b []byte) (gate.Outcome, error) { return state.Server(b) })
	if err != nil {
		return gets, err
	}
	text, err := gate.ReadInstructions(answer)
	if err != nil {
		return gets, err
	}
	if text != nil {
		gets.Instructions = catalog.Text(text)
	}

	var list bytes.Buffer
	list.WriteString(`{"jsonrpc":"2.0","id":2,"result":{"tools":[`)
	for i, t := range s.sent.Tools {
		if i > 0 {
			list.WriteByte(',')
		}
		list.Write(t.Definition)
	}
	list.WriteString(`]}}`)
	if answer, err = step(list.String(), func(b []byte) (gate.Outcome, error) { return state.List(b) }); err != nil {
		return gets, err
	}
	tools, _, err := gate.ReadList(answer)
	if err != nil {
		return gets, err
	}
	if gets.Tools, err = jsonv2.Marshal(tools); err != nil {
		return gets, err
	}
	names := func(h gate.Held) []string {
		out := []string{}
		for _, t := range h.Tools {
			out = append(out, t.Name)
		}
		if h.Instructions != nil {
			out = append(out, "instructions")
		}
		return out
	}
	gets.State, gets.Held, gets.Frozen, gets.Refused = "passed", names(state.Held), names(state.Dangerous()), []string{}
	gets.Gone = []string{}
	for _, name := range s.first {
		if !slices.ContainsFunc(s.sent.Tools, func(t catalog.Tool) bool { return t.Name == name }) {
			gets.Gone = append(gets.Gone, name)
		}
	}
	for _, t := range s.sent.Tools {
		if !state.Allowed(t.Name) {
			gets.Refused = append(gets.Refused, t.Name)
		}
	}
	switch {
	case len(gets.Frozen) > 0:
		gets.State = "frozen"
	case len(gets.Held) > 0:
		gets.State = "held"
	}
	return gets, nil
}

// demoPerson stands for the terminal that waits while the review is in the browser.
type demoPerson struct{}

func (demoPerson) ready() error              { return nil }
func (demoPerson) begin()                    {}
func (demoPerson) size() (int, int)          { return 100, 40 }
func (demoPerson) discard() error            { return nil }
func (demoPerson) answer() (string, error)   { return "", io.EOF }
func (demoPerson) stopped() <-chan os.Signal { return nil }
func (demoPerson) answerUntil(done <-chan struct{}) (string, error) {
	<-done
	return "", errElsewhere
}

// demoClient reaches the page's server. In a browser, both are in the same program.
var demoClient = &http.Client{Transport: &http.Transport{DialContext: (&net.Dialer{}).DialContext}}

// review runs "mcpstet guard review <server>" and opens the page that it serves.
func (s *demoSession) review() error {
	link := make(chan string, 1)
	s.over = make(chan struct{})
	a := app{
		stdin: strings.NewReader(""), stdout: &s.out, stderr: &s.out, confirm: demoPerson{},
		tab: &tab{start: func(url string) error { link <- url; return nil }},
	}
	go func() {
		s.code = a.run([]string{"guard", "review", s.change.Server})
		close(s.over)
	}()
	select {
	case at := <-link:
		var key string
		s.host, key, _ = strings.Cut(strings.TrimPrefix(at, "http://"), "/#")
		status, _, answer, err := s.request("POST", "/api/open", `{"key":"`+key+`"}`)
		if err != nil || status != http.StatusOK {
			return errors.Join(err, fmt.Errorf("the page answered %d", status))
		}
		var opened struct {
			Session string `json:"session"`
		}
		err = jsonv2.Unmarshal(answer, &opened)
		s.session = opened.Session
		return err
	case <-s.over:
		return fmt.Errorf("guard review ended with %d: %s", s.code, s.out.String())
	}
}

// request is what the browser sends to the page's server.
func (s *demoSession) request(method, path, body string) (status int, kind string, answer []byte, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, method, "http://"+s.host+path, strings.NewReader(body))
	if err != nil {
		return 0, "", nil, err
	}
	if method != http.MethodGet {
		r.Header.Set("Origin", "http://"+s.host)
	}
	r.Header.Set("X-Mcpstet", s.session)
	got, err := demoClient.Do(r)
	if err != nil {
		return 0, "", nil, err
	}
	defer got.Body.Close()
	answer, err = io.ReadAll(got.Body)
	return got.StatusCode, got.Header.Get("Content-Type"), answer, err
}
