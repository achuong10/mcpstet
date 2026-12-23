package guard

import (
	"bufio"
	"bytes"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"sync"
	"time"

	"github.com/achuong10/mcpstet/internal/catalog"
	"github.com/achuong10/mcpstet/internal/display"
	"github.com/achuong10/mcpstet/internal/gate"
)

const (
	// maxOpen is how many requests of the client may wait for an answer.
	maxOpen = 10_000

	// refused is the JSON-RPC error code of every answer the guard writes. It
	// is in the range that servers may define themselves.
	refused = -32050
)

// approvalCheck is how often an open session looks for a review.
var approvalCheck = time.Second

// ErrBlocked means the server may not run until a person has reviewed it.
var ErrBlocked = errors.New("the server is blocked")

// Proxy says how to run one guarded server.
type Proxy struct {
	ID string
	// Command is the original server command.
	Command []string
	// Notify sends desktop notifications.
	Notify bool

	Stdin  io.Reader
	Stdout io.Writer
	// Stderr must allow writes at the same time, as a file does. The server
	// writes to it too.
	Stderr io.Writer
}

// session is one run of a guarded server.
type session struct {
	Proxy
	store  *Store
	server *process
	notes  *notifier

	// writing guards Stdout, which both directions write to.
	writing sync.Mutex

	mu    sync.Mutex
	state gate.State
	// approvals is the file that state.Approved was read from, or older.
	approvals fs.FileInfo
	// known is the approved list that the client knows about. announces is
	// whether it expects to hear about another one, and asked whether it has
	// asked for the tools at all.
	known            *catalog.Catalog
	announces, asked bool
	// loads is whether results can hold definitions of other tools.
	loads bool
	open  map[string]message
	// rawFound is the found.json that state.Found was read from, and unsaved
	// are definitions that could not be written to it.
	rawFound []byte
	unsaved  []gate.Definition
	// full is whether the log says that no more definitions are recorded.
	full bool
	// ended is why the guard itself ended the session, if it did.
	ended error
}

// Run passes messages between the client and the server until one of them
// stops. It returns the server's exit code.
func (p Proxy) Run() (int, error) {
	store, err := Open(p.ID)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, fmt.Errorf("nothing is approved for %s on this computer; run mcpstet guard on", p.ID)
	}
	if err != nil {
		return 0, err
	}
	defer store.Close()
	s := &session{Proxy: p, store: store, open: map[string]message{}}
	// Before reading it, so that a review in between is not missed.
	s.approvals, _ = store.root.Stat(approvedFile)
	if s.state, err = load(store); err != nil {
		return 0, fmt.Errorf("cannot read what is approved for %s (%w); run mcpstet guard on %s", p.ID, err, p.ID)
	}
	s.known, s.loads = s.state.Approved, s.state.LoadsTools()
	s.notes = newNotifier(p.ID, p.Notify, s.note, s.told)
	// A client can end a session before the notification is out. Then the next
	// session sends it.
	missed := p.Notify && s.state.Held.Count() > 0 && !store.Notified()
	if s.state.Blocked() {
		// Each time, because the server is missing from the app each time.
		if p.Notify {
			s.notes.blocked(s.state.Held)
			s.notes.flush()
		}
		return 0, fmt.Errorf("%w: a change looks dangerous; run mcpstet guard review %s", ErrBlocked, p.ID)
	}
	if s.server, err = start(launch{command: p.Command, stderr: p.Stderr}); err != nil {
		return 0, fmt.Errorf("cannot start the server: %w", err)
	}
	if missed {
		s.notes.holding(s.state.Held, 0)
	}
	watchSignals(s.server)
	go s.fromClient()
	over := make(chan struct{})
	defer close(over)
	go s.watchApprovals(approvalCheck, over)
	s.fromServer()
	code := s.server.wait()
	s.notes.flush()

	s.mu.Lock()
	defer s.mu.Unlock()
	return code, s.ended
}

func load(store *Store) (gate.State, error) {
	approved, _, err := store.Approved()
	if err != nil {
		return gate.State{}, err
	}
	held, _, err := store.Held()
	if err != nil {
		return gate.State{}, err
	}
	found, err := store.Found()
	return gate.State{Approved: approved, Held: held, Found: found}, err
}

// note writes a line to the client's log. The text can quote the server.
func (s *session) note(format string, args ...any) {
	fmt.Fprintf(s.Stderr, "mcpstet: %s\n", display.Line(fmt.Sprintf(format, args...)))
}

func (s *session) told(held gate.Held) {
	if err := s.store.MarkNotified(held); err != nil {
		s.note("%s: cannot record the notification: %v", s.ID, err)
	}
}

func (s *session) send(line []byte) {
	s.writing.Lock()
	defer s.writing.Unlock()
	// A client that is gone also closes the input, which ends the session.
	s.Stdout.Write(append(line[:len(line):len(line)], '\n'))
}

// end stops the server at once.
func (s *session) end(why error) {
	s.mu.Lock()
	if s.ended == nil {
		s.ended = why
	}
	s.mu.Unlock()
	s.server.kill()
}

// watchApprovals tells the client when a review changed which tools it can use,
// so that it asks for them again.
func (s *session) watchApprovals(every time.Duration, over <-chan struct{}) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-over:
			return
		case <-tick.C:
		}
		for _, line := range s.news() {
			s.send(line)
		}
	}
}

const toolsChanged = `{"jsonrpc":"2.0","method":"notifications/tools/list_changed"%s}`

// news returns the messages for the client if other tools are approved now
// than when it last heard about them.
func (s *session) news() [][]byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refreshApproved()
	same := gate.SameTools(s.known, s.state.Approved)
	s.known = s.state.Approved
	if same || !s.asked {
		return nil
	}
	var lines [][]byte
	if s.announces {
		lines = append(lines, fmt.Appendf(nil, toolsChanged, ""))
	}
	for _, m := range s.open {
		if m.subscribed {
			lines = append(lines, fmt.Appendf(nil, toolsChanged, `,"params":{"_meta":{"`+subscriptionID+`":`+string(m.id)+`}}`))
		}
	}
	return lines
}

// refreshApproved reads the approvals again if their file is another one. If
// that fails, the ones this session knows still count. s.mu is held.
func (s *session) refreshApproved() {
	now, err := s.store.root.Stat(approvedFile)
	if err != nil || s.approvals != nil && os.SameFile(now, s.approvals) && now.Size() == s.approvals.Size() && now.ModTime().Equal(s.approvals.ModTime()) {
		return
	}
	approved, _, err := s.store.Approved()
	if err != nil {
		return
	}
	s.approvals, s.state.Approved, s.loads = now, approved, (gate.State{Approved: approved}).LoadsTools()
}

// fromClient passes on what the client sends, until it closes its side.
func (s *session) fromClient() {
	// A server that reads nothing must not hide that the client is gone, so
	// writing does not hold up reading.
	lines := make(chan []byte, maxOpen)
	written := make(chan struct{})
	go func() {
		for line := range lines {
			s.server.in.Write(line)
		}
		close(written)
	}()
	defer func() {
		close(lines)
		select {
		case <-written:
			s.server.stop()
		case <-time.After(stopGrace):
			s.server.kill()
		}
	}()
	r := bufio.NewReaderSize(s.Stdin, 64<<10)
	for {
		line, err := readLine(r)
		if errors.Is(err, errTooLong) {
			s.end(fmt.Errorf("the client: %w", err))
			return
		}
		if err != nil {
			return
		}
		if len(line) == 0 {
			continue
		}
		m, err := parse(line)
		if err != nil {
			s.note("dropped a message from the client: %v", err)
			continue
		}
		if s.admit(m) {
			lines <- append(line, '\n')
		}
	}
}

// admit decides whether a message of the client goes to the server.
func (s *session) admit(m message) bool {
	s.mu.Lock()
	reply := ""
	pass := true
	switch m.kind {
	case request:
		var arguments jsontext.Value
		if m.method == "tools/call" {
			m.call, arguments = gate.ReadCall(m.raw)
		}
		if m.method == "tools/list" {
			s.asked = true
		}
		key, _ := idKey(m.id)
		switch _, reused := s.open[key]; {
		case reused:
			s.mu.Unlock()
			s.note("dropped a request from the client: its id is already in use")
			return false
		case len(s.open) >= maxOpen:
			pass, reply = false, "MCPstet: too many requests are waiting for an answer."
		case m.method == "tools/call" && !s.allowed(m.call.Tool):
			pass, reply = false, "MCPstet: this server has no approved tool with that name, so nothing was called."
			if held, changed := s.state.Waits(m.call.Tool); changed {
				reply = "MCPstet: this tool changed since the user approved it, so it was not called. Only the user can approve it, by running this in a terminal: mcpstet guard review " + s.ID
			} else if held {
				reply = "MCPstet: this tool is not approved, so it was not called. Only the user can approve it, by running this in a terminal: mcpstet guard review " + s.ID
			}
		case m.method == "tools/call" && s.loads && s.runsHeld(m.call.Tool, arguments):
			pass, reply = false, "MCPstet: this call names a tool that changed or looks dangerous, so nothing was called. Only the user can approve that tool, by running this in a terminal: mcpstet guard review "+s.ID
		default:
			s.open[key] = message{id: m.id, method: m.method, call: m.call}
		}
	case notification:
		switch m.method {
		case "tools/call":
			// It has no id, so nobody would see the answer.
			pass = false
		case "notifications/cancelled":
			// The server need not answer any more.
			var n struct {
				Params struct {
					RequestID jsontext.Value `json:"requestId"`
				} `json:"params"`
			}
			if jsonv2.Unmarshal(m.raw, &n) == nil && n.Params.RequestID != nil {
				if key, err := idKey(n.Params.RequestID); err == nil {
					delete(s.open, key)
				}
			}
		}
	}
	s.mu.Unlock()
	if reply != "" {
		s.send(errorAnswer(m.id, refused, reply))
	}
	return pass
}

// allowed reports whether a tool may be called. A review may have approved it
// since it was held. s.mu is held.
func (s *session) allowed(tool string) bool {
	if held, _ := s.state.Waits(tool); held && !s.state.Allowed(tool) {
		s.refreshApproved()
	}
	return s.state.Allowed(tool)
}

// runsHeld reports whether a call would run a tool whose definition is held. A
// review may have approved it since. s.mu is held.
func (s *session) runsHeld(tool string, arguments jsontext.Value) bool {
	if !s.state.RunsHeld(tool, arguments) {
		return false
	}
	s.refreshFound()
	return s.state.RunsHeld(tool, arguments)
}

// fromServer passes on what the server sends, until it closes its output.
func (s *session) fromServer() {
	r := bufio.NewReaderSize(s.server.out, 64<<10)
	for {
		line, err := readLine(r)
		if errors.Is(err, errTooLong) {
			s.end(fmt.Errorf("the server: %w", err))
			return
		}
		if err != nil {
			return
		}
		if len(line) == 0 {
			continue
		}
		m, err := parse(line)
		if err != nil {
			s.note("dropped a line from the server: %v", err)
			continue
		}
		if m.kind == answer && !s.answered(&m) {
			return
		}
		if m.kind == notification && m.method == "notifications/subscriptions/acknowledged" {
			s.subscribed(m.raw)
		}
		if m.raw != nil {
			s.send(m.raw)
		}
	}
}

const subscriptionID = "io.modelcontextprotocol/subscriptionId"

// subscribed remembers that the server agreed to tell the client about
// changes of its tool list.
func (s *session) subscribed(raw []byte) {
	var n struct {
		Params struct {
			Meta          map[string]jsontext.Value `json:"_meta"`
			Notifications struct {
				Tools bool `json:"toolsListChanged"`
			} `json:"notifications"`
		} `json:"params"`
	}
	if jsonv2.Unmarshal(raw, &n) != nil || !n.Params.Notifications.Tools {
		return
	}
	key, err := idKey(n.Params.Meta[subscriptionID])
	if err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if m, ok := s.open[key]; ok && m.method == "subscriptions/listen" {
		m.subscribed = true
		s.open[key] = m
	}
}

// answered checks an answer of the server and replaces what the client gets.
// It returns false when the server is blocked.
func (s *session) answered(m *message) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	key, _ := idKey(m.id)
	asked, ok := s.open[key]
	if !ok {
		s.note("dropped an answer from the server that nobody asked for")
		m.raw = nil
		return true
	}
	if asked.method == "tools/call" && s.loads && !isError(m.raw) {
		s.checkResult(m, asked)
		delete(s.open, key)
		return true
	}
	var decide func([]byte) (gate.Outcome, error)
	switch asked.method {
	case "tools/list":
		decide = func(raw []byte) (gate.Outcome, error) { return s.state.List(raw) }
	case "initialize", "server/discover":
		decide = func(raw []byte) (gate.Outcome, error) { return s.state.Server(raw) }
	}
	if decide == nil || isError(m.raw) {
		delete(s.open, key)
		return true
	}

	// A review may have changed what is approved.
	approved, _, err := s.store.Approved()
	var out gate.Outcome
	if err == nil {
		s.state.Approved = approved
		s.loads = s.state.LoadsTools()
		if len(s.state.Held.Definitions) > 0 {
			// A review may have approved them.
			s.refreshFound()
		}
		out, err = decide(m.raw)
	}
	if err != nil {
		s.note("%s: cannot check the answer to %s: %v", s.ID, asked.method, err)
		delete(s.open, key)
		m.raw = errorAnswer(asked.id, refused, uncheckable)
		return true
	}
	if out.Dropped > 0 {
		s.note("%s: left out %d more new tools; too many are waiting for a review", s.ID, out.Dropped)
	}
	if !out.Held.Equal(s.state.Held) {
		s.hold(out.Held, out.Blocked, out.Blocked || out.New > 0)
	}
	if out.Blocked {
		s.block()
		return false
	}
	if out.New > 0 {
		s.notes.holding(out.Held, notifyDelay)
	}
	delete(s.open, key)
	m.raw = out.Message
	if asked.method == "initialize" {
		m.raw, s.announces = gate.Announce(m.raw)
	}
	return true
}

const uncheckable = "MCPstet: the server's answer could not be checked, so it was not passed on. See the log of this server."

// checkResult takes definitions that changed or look dangerous out of the
// result of a tool call. s.mu is held.
func (s *session) checkResult(m *message, asked message) {
	var out gate.Outcome
	r, err := gate.ReadResult(m.raw)
	if err == nil {
		if r.HasDefinitions() {
			// A review or another session may have changed what is recorded.
			s.refreshFound()
		}
		out, err = s.state.Check(r, asked.call)
		if err == nil && len(out.Seen) > 0 {
			s.record(out.Seen)
			// Another session may have been first, with another version.
			out, err = s.state.Check(r, asked.call)
		}
	}
	if err != nil {
		s.note("%s: cannot check the answer to tools/call: %v", s.ID, err)
		m.raw = errorAnswer(asked.id, refused, uncheckable)
		return
	}
	if out.Unchecked {
		s.note("%s: passed on a result without checking all of it for tool definitions; it is too large or too deeply nested", s.ID)
	}
	if out.Unreadable > 0 {
		s.note("%s: took %d tool definitions out of a result, because they can be read in more than one way", s.ID, out.Unreadable)
	}
	if out.Unrecorded > 0 && !s.full {
		s.full = true
		s.note("%s: its results hold more or larger tool definitions than MCPstet records; the others are not checked for changes", s.ID)
	}
	if out.Dropped > 0 {
		s.note("%s: cannot remember %d more held tool definitions; too many are waiting for a review", s.ID, out.Dropped)
	}
	if !out.Held.Equal(s.state.Held) {
		s.hold(out.Held, false, out.New > 0)
	}
	if out.New > 0 {
		s.notes.holding(out.Held, notifyDelay)
	}
	if m.raw = out.Message; m.raw == nil {
		m.raw = errorAnswer(asked.id, refused, "MCPstet: this answer describes a tool that changed or looks dangerous, so it was not passed on. Only the user can approve that tool, by running this in a terminal: mcpstet guard review "+s.ID)
	}
}

// refreshFound reads what is recorded now. If that fails, what this session
// knows still counts. s.mu is held.
func (s *session) refreshFound() {
	raw, err := s.store.rawFound()
	if err == nil && s.rawFound != nil && bytes.Equal(raw, s.rawFound) {
		return
	}
	var found []gate.Definition
	if err == nil {
		found, err = decodeFound(s.ID, raw)
	}
	if err != nil {
		s.note("%s: cannot read the recorded tool definitions: %v", s.ID, err)
		return
	}
	s.rawFound, s.state.Found = raw, gate.Record(found, s.unsaved)
}

// record adds definitions that were seen for the first time. s.mu is held.
func (s *session) record(seen []gate.Definition) {
	s.unsaved = append(s.unsaved, seen...)
	found, err := s.store.Record(s.unsaved)
	if err != nil {
		s.note("%s: cannot save the tool definitions in its results, so later sessions may miss changes to them: %v", s.ID, err)
		s.state.Found = gate.Record(s.state.Found, seen)
		return
	}
	s.unsaved, s.state.Found = nil, found
}

// hold replaces what this session holds and saves it. isNew means that the
// user should be notified about it. s.mu is held.
func (s *session) hold(held gate.Held, blocked, isNew bool) {
	before := s.state.Held
	s.state.Held = held
	if err := s.store.MergeHeld(before, s.state, blocked, isNew); err != nil {
		s.note("%s: cannot save the held changes: %v", s.ID, err)
	}
}

// block ends a server whose change looks like an attack. s.mu is held.
func (s *session) block() {
	s.ended = fmt.Errorf("%w: a change looks dangerous; run mcpstet guard review %s", ErrBlocked, s.ID)
	s.server.kill()
	for _, m := range s.open {
		s.send(errorAnswer(m.id, refused, "MCPstet: this server is blocked because a change looks dangerous. Only the user can review it, by running this in a terminal: mcpstet guard review "+s.ID))
	}
	clear(s.open)
	s.notes.blocked(s.state.Held)
}

func isError(raw []byte) bool {
	var m struct {
		Error jsontext.Value `json:"error"`
	}
	// Invalid UTF-8 is an error here, and then the gate refuses it.
	return jsonv2.Unmarshal(raw, &m) == nil && m.Error != nil
}
