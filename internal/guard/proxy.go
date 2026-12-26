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
	"path/filepath"
	"sync"
	"time"

	"github.com/alx-chuong/mcpstet/internal/catalog"
	"github.com/alx-chuong/mcpstet/internal/display"
	"github.com/alx-chuong/mcpstet/internal/gate"
	"github.com/alx-chuong/mcpstet/internal/release"
)

const (
	// maxOpen is how many requests of the client may wait for an answer.
	maxOpen = 10_000

	// refused is the JSON-RPC error code of every answer the guard writes. It
	// is in the range that servers may define themselves.
	refused = -32050
)

// fileCheck is how often an open session looks for a review, or for what another
// session froze.
var fileCheck = time.Second

// maxRetry is the longest time until a session tries again to save something.
const maxRetry = time.Minute

// Proxy says how to run one guarded server.
type Proxy struct {
	ID string
	// Command is the original server command.
	Command []string
	// Notify sends desktop notifications.
	Notify bool
	// NoLookup means that npm is not asked about new versions and security holes.
	// AskDelay is for tests: when the first question starts, or zero.
	NoLookup bool
	AskDelay time.Duration
	// CheckDelay is for tests: when the AI check first looks, or zero.
	CheckDelay time.Duration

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
	// checkNow tells the AI check that what waits was saved.
	checkNow chan struct{}
	// remind is nil without notifications.
	remind *reminder

	// writing guards Stdout, which both directions write to.
	writing sync.Mutex

	mu    sync.Mutex
	state gate.State
	// saved is what this session held when it was last saved. lost means that
	// what it holds now could not all be saved, and is saved again at retry,
	// which is wait after the last time.
	saved gate.Held
	lost  bool
	retry time.Time
	wait  time.Duration
	// approvals and heldInfo are the files that the state was read from, or
	// older ones. They are nil without a file.
	approvals, heldInfo fs.FileInfo
	// passed are the files that say what the AI check let through.
	passed [3]fs.FileInfo
	// version is what the server last said its version is, or "", and
	// heldVersion is the one in held.json. tell is the version to save there. It
	// is nil if the server has sent nothing unapproved since the last save.
	version, heldVersion string
	tell                 *string
	// wrote means that this session replaced held.json since.
	wrote bool
	// was is what held.json is known to have held. unsure means that this
	// session last saved without the lock, so that another one can still
	// replace it with something older.
	was    gate.Held
	unsure bool
	// known are the tools that the client can have, as far as it has heard.
	// announces is whether it expects to hear about others, and asked whether it
	// has asked for the tools at all.
	known            *catalog.Catalog
	announces, asked bool
	// loads is whether results can hold definitions of other tools.
	loads bool
	open  map[string]message
	// rawFound is the found.json that state.Found was read from. unsaved are
	// definitions that could not be written to it. They are written again at
	// recordAt, which is recordWait after the last time.
	rawFound   []byte
	unsaved    []gate.Definition
	recordAt   time.Time
	recordWait time.Duration
	// full is whether the log says that no more definitions are recorded.
	full bool
	// ended is why the guard itself ended the session, if it did.
	ended error
	// date is the one that the server's releases have to be older than, or zero.
	// spoke means that the server sent something.
	date  time.Time
	spoke bool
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
	s := &session{Proxy: p, store: store, open: map[string]message{}, checkNow: make(chan struct{}, 1)}
	// Before reading them, so that a change in between is not missed.
	s.approvals, _ = store.root.Stat(approvedFile)
	s.heldInfo, _ = store.root.Stat(heldFile)
	s.passed = store.passedFiles()
	if s.state, s.heldVersion, err = load(store); err != nil {
		return 0, fmt.Errorf("cannot read what is approved for %s (%w); run mcpstet guard on %s", p.ID, err, p.ID)
	}
	s.known, s.loads, s.was = s.usable(), s.state.LoadsTools(), s.state.Held
	original := Launch{Command: p.Command}
	if s.server, err = start(launch{command: s.dated(original), stderr: p.Stderr}); err != nil {
		return 0, fmt.Errorf("cannot start the server: %w", err)
	}
	if p.Notify {
		s.remind = &reminder{note: s.note, due: s.due, told: s.told}
		// A client can end a session before the notification is out. Then the
		// next session sends it.
		s.remind.in(0)
		defer s.remind.close()
	}
	watchSignals(s.server)
	go s.fromClient()
	over := make(chan struct{})
	defer close(over)
	go s.watchFiles(fileCheck, over)
	quit, asked := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(asked)
		if !p.NoLookup && !s.date.IsZero() && release.Read(p.Command).Node() {
			s.askDaily(original, quit)
		}
	}()
	checked := make(chan struct{})
	go func() {
		defer close(checked)
		s.checkHeld(quit)
	}()
	s.fromServer()
	code := s.server.wait()
	close(quit)
	for _, done := range []chan struct{}{asked, checked} {
		select {
		case <-done:
		case <-time.After(stopGrace):
		}
	}
	if !s.spoke && code != 0 && !s.date.IsZero() {
		s.note("%s ended before it said anything. MCPstet lets it use only releases from before %s. If that is the reason, run mcpstet guard on %s", s.ID, s.date.Format("2 January 2006"), s.ID)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lost {
		s.save()
	}
	if len(s.unsaved) > 0 {
		s.record(nil)
	}
	return code, s.ended
}

func load(store *Store) (state gate.State, heldVersion string, err error) {
	approved, _, err := store.Approved()
	if err != nil {
		return state, "", err
	}
	held, err := store.Held()
	if err != nil {
		return state, "", err
	}
	found, err := store.Found()
	return store.Passed(gate.State{Approved: approved, Held: held.Held, Found: found, Verdicts: gate.Verdicts{}}), held.Version(), err
}

// passedFiles are what [Store.Passed] reads apart from the approvals: what was
// let through, what is off, and the settings of the check.
func (s *Store) passedFiles() (out [3]fs.FileInfo) {
	out[0], _ = s.root.Stat(opinionsFile)
	out[1], _ = s.root.Stat(offFile)
	if folder, err := Folder(); err == nil {
		out[2], _ = os.Stat(filepath.Join(folder, checkFile))
	}
	return out
}

// usable are the tools that the client can have. s.mu is held.
func (s *session) usable() *catalog.Catalog { return &catalog.Catalog{Tools: s.state.UsedTools()} }

// refreshPassed reads what the AI check let through again if one of its files is
// another one. s.mu is held.
func (s *session) refreshPassed() {
	now := s.store.passedFiles()
	if sameVersion(now[0], s.passed[0]) && sameVersion(now[1], s.passed[1]) && sameVersion(now[2], s.passed[2]) {
		return
	}
	turned := !sameVersion(now[1], s.passed[1]) || !sameVersion(now[2], s.passed[2])
	s.passed, s.state = now, s.store.Passed(s.state)
	s.loads = s.state.LoadsTools()
	if turned {
		s.pokeCheck()
	}
}

// pokeCheck tells the AI check that there may be something to read.
func (s *session) pokeCheck() {
	select {
	case s.checkNow <- struct{}{}:
	default:
	}
}

// note writes a line to the client's log. The text can quote the server.
func (s *session) note(format string, args ...any) {
	fmt.Fprintf(s.Stderr, "mcpstet: %s\n", display.Line(fmt.Sprintf(format, args...)))
}

// due returns the notification about what is frozen, if it is time for one, or
// how long to wait for that. The text is fixed apart from a count and the id,
// so nothing a server wrote reaches another program.
func (s *session) due(now time.Time) (text string, again time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refreshHeld()
	count, wait := s.store.Unannounced(s.state.Dangerous(), now)
	if count == 0 || wait > 0 {
		return "", wait
	}
	changes := "1 change"
	if count > 1 {
		changes = fmt.Sprintf("%d changes", count)
	}
	return fmt.Sprintf("MCPstet froze %s from %s that can be dangerous. The rest keeps working. Run: mcpstet guard review %s", changes, s.ID, s.ID), 0
}

func (s *session) told(at time.Time) {
	if err := s.store.MarkNotified(at); err != nil {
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

// watchFiles follows reviews and other sessions, and tells the client when a
// review changed which tools it can use, so that it asks for them again.
func (s *session) watchFiles(every time.Duration, over <-chan struct{}) {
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

// news returns the messages for the client if it can have other tools now than
// when it last heard about them.
func (s *session) news() [][]byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refreshApproved()
	if s.lost && !time.Now().Before(s.retry) {
		s.save()
	}
	if len(s.unsaved) > 0 && !time.Now().Before(s.recordAt) {
		s.record(nil)
	}
	s.refreshHeld()
	s.refreshPassed()
	usable := s.usable()
	same := gate.SameTools(s.known, usable)
	s.known = usable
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
	if err != nil || sameVersion(now, s.approvals) {
		return
	}
	approved, _, err := s.store.Approved()
	if err != nil {
		return
	}
	s.approvals, s.state.Approved = now, approved
	s.loads = s.state.LoadsTools()
}

// sameVersion reports whether nothing replaced a file. Each write makes a new one.
func sameVersion(a, b fs.FileInfo) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

// refreshHeld follows held.json if it is another file: what another session
// froze is frozen here too, and what a person decided about is not frozen any
// more. If it cannot be read, what this session knows still counts. s.mu is
// held.
func (s *session) refreshHeld() {
	now, err := s.store.root.Stat(heldFile)
	if errors.Is(err, fs.ErrNotExist) {
		now, err = nil, nil
	}
	if err != nil || !s.wrote && sameVersion(now, s.heldInfo) {
		return
	}
	saved, err := s.store.Held()
	if err != nil {
		return
	}
	s.heldInfo, s.wrote, s.heldVersion = now, false, saved.Version()
	before := s.state.Held
	s.state.Held = s.state.Follow(s.was, saved.Held)
	if !s.unsure {
		s.was = saved.Held
	}
	if s.remind != nil && s.state.Froze(before) {
		// The other session says it, unless it ends before it may.
		s.remind.in(time.Minute)
	}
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
				reply = "MCPstet: this tool changed in a way that can be dangerous, so it was not called. Only the user can decide about it, by running this in a terminal: mcpstet guard review " + s.ID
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

// allowed reports whether a tool may be called. A person may have decided about
// it, or another session may have frozen it, a moment ago. s.mu is held.
func (s *session) allowed(tool string) bool {
	s.refreshApproved()
	s.refreshHeld()
	s.refreshPassed()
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
		s.spoke = true
		m, err := parse(line)
		if err != nil {
			s.note("dropped a line from the server: %v", err)
			continue
		}
		if m.kind == answer {
			s.answered(&m)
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
func (s *session) answered(m *message) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key, _ := idKey(m.id)
	asked, ok := s.open[key]
	if !ok {
		s.note("dropped an answer from the server that nobody asked for")
		m.raw = nil
		return
	}
	delete(s.open, key)
	if asked.method == "tools/call" {
		if _, changed := s.state.Waits(asked.call.Tool); changed {
			m.raw = gate.Explain(m.raw, "MCPstet: this tool changed since the user approved it, and that may be the reason. The user can look at the change with: mcpstet guard review "+s.ID)
		}
		if s.loads && !isError(m.raw) {
			s.checkResult(m, asked)
		}
		return
	}
	var decide func([]byte) (gate.Outcome, error)
	switch asked.method {
	case "tools/list":
		decide = func(raw []byte) (gate.Outcome, error) { return s.state.List(raw) }
	case "initialize", "server/discover":
		decide = func(raw []byte) (gate.Outcome, error) { return s.state.Server(raw) }
	}
	if decide == nil || isError(m.raw) {
		return
	}

	// A review may have changed what is approved.
	approved, _, err := s.store.Approved()
	var out gate.Outcome
	if err == nil {
		s.state.Approved = approved
		s.refreshPassed()
		s.loads = s.state.LoadsTools()
		if len(s.state.Held.Definitions) > 0 {
			// A review may have approved them.
			s.refreshFound()
		}
		s.refreshHeld()
		out, err = decide(m.raw)
	}
	if version, said := gate.ReadVersion(m.raw); said {
		s.version = version
	}
	if err != nil {
		s.note("%s: cannot check the answer to %s: %v", s.ID, asked.method, err)
		m.raw = errorAnswer(asked.id, refused, uncheckable)
		return
	}
	if out.Dropped > 0 {
		s.note("%s: left out %d more new tools; too many are waiting for a review", s.ID, out.Dropped)
	}
	s.hold(out)
	m.raw = out.Message
	if asked.method == "initialize" {
		m.raw, s.announces = gate.Announce(m.raw)
	}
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
	if out.Differs {
		// A newer server can say it only here.
		if version, said := gate.ReadVersion(m.raw); said {
			s.version = version
		}
	}
	s.hold(out)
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

// record adds definitions that were seen for the first time. If that fails, it
// is tried again like in save. s.mu is held.
func (s *session) record(seen []gate.Definition) {
	again := len(s.unsaved) > 0
	s.unsaved = append(s.unsaved, seen...)
	found, err := s.store.Record(s.unsaved)
	if err != nil {
		if !again {
			s.note("%s: cannot save the tool definitions in its results, trying again; until that works, later sessions may miss changes to them: %v", s.ID, err)
		}
		s.state.Found = gate.Record(s.state.Found, seen)
		s.recordWait = nextWait(s.recordWait)
		s.recordAt = time.Now().Add(s.recordWait)
		return
	}
	s.unsaved, s.state.Found, s.recordWait = nil, found, 0
}

// hold replaces what this session holds with what an answer leaves, saves it,
// and says what is new. s.mu is held.
func (s *session) hold(out gate.Outcome) {
	before := s.state.Held
	if out.Held.Equal(before) {
		// The same can wait since an older version. That is only corrected if
		// this session holds exactly what waits.
		newer := out.Differs && s.heldVersion != s.version && out.Held.Equal(s.was)
		if !newer || s.lost {
			return
		}
	}
	if out.Differs {
		s.tell = new(s.version)
	}
	if !s.lost {
		s.saved = before
	}
	s.state.Held, s.wait = out.Held, 0
	s.save()
	if out.New > 0 {
		s.note("%s: held for a review: %d, frozen: %d; run mcpstet guard review %s", s.ID, out.Held.Count(), s.state.Dangerous().Count(), s.ID)
	}
	if s.remind != nil && s.state.Froze(before) {
		s.remind.in(notifyDelay)
	}
}

// save saves what this session holds. If that fails, it is tried again until
// the session ends, after a longer time each time. s.mu is held.
func (s *session) save() {
	// What a person decided a moment ago must not come back.
	s.refreshHeld()
	saved, err := s.store.MergeHeld(s.saved, s.state, s.tell)
	if s.unsure = errors.Is(err, errUnlocked); saved != nil && !s.unsure {
		s.was = *saved
	}
	if err != nil && !s.lost {
		s.note("%s: cannot save the held changes, trying again: %v", s.ID, err)
	}
	if err == nil {
		s.tell = nil
	}
	s.lost, s.wrote = err != nil, true
	s.pokeCheck()
	s.wait = nextWait(s.wait)
	s.retry = time.Now().Add(s.wait)
}

// nextWait is how long to wait after another failed try. last is the wait
// before it, or 0.
func nextWait(last time.Duration) time.Duration { return min(max(2*last, fileCheck), maxRetry) }

func isError(raw []byte) bool {
	var m struct {
		Error jsontext.Value `json:"error"`
	}
	// Invalid UTF-8 is an error here, and then the gate refuses it.
	return jsonv2.Unmarshal(raw, &m) == nil && m.Error != nil
}
