package guard

import (
	"bufio"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/alx-chuong/mcpstet/internal/catalog"
	"github.com/alx-chuong/mcpstet/internal/gate"
)

// discoverWait is how long a server may take to answer server/discover before
// the older initialize is tried. Tests shorten it.
var discoverWait = 5 * time.Second

const (
	// settle lets a server finish adding the tools that depend on what the
	// client can do.
	settle = 500 * time.Millisecond
	// maxRelists is how often a list that changes while it is read is read
	// again.
	maxRelists = 3

	legacyVersion = "2025-11-25"
	modernVersion = "2026-07-28"
	// features are the ones Claude Code declares. Some servers list more tools
	// for a client that has them.
	features = `{"roots":{"listChanged":true},"elicitation":{"form":{},"url":{}}}`
)

// Reader reads the tools and instructions of a server once. It never calls a
// tool.
type Reader struct {
	Command []string
	Env     []string
	Dir     string
	Timeout time.Duration
	Version string
	// Stop ends the reading early.
	Stop <-chan os.Signal
	// Slow is called once if the server is still starting after a while. It has
	// returned when Read does.
	Slow func()
}

// ReadError is a failure to read a server, with the end of its error output.
type ReadError struct {
	Err  error
	Tail []string
}

func (e *ReadError) Error() string { return e.Err.Error() }
func (e *ReadError) Unwrap() error { return e.Err }

var (
	// ErrStopped means that Reader.Stop ended the reading.
	ErrStopped = errors.New("stopped")

	errServerEnded = errors.New("the server ended before it listed its tools")
	// errRestart asks for a fresh server, because this one saw messages of
	// both protocol generations.
	errRestart = errors.New("start again")
)

// Read starts the server, reads it and stops it.
func (r Reader) Read() (*catalog.Catalog, error) {
	deadline := time.Now().Add(r.Timeout)
	if r.Slow != nil {
		said := make(chan struct{})
		timer := time.AfterFunc(discoverWait, func() {
			r.Slow()
			close(said)
		})
		defer func() {
			if !timer.Stop() {
				<-said
			}
		}()
	}
	var output *tail
	attempt := func(wait time.Duration) (*catalog.Catalog, error) {
		output = &tail{} // only the last start is worth reporting
		p, err := start(launch{command: r.Command, env: r.Env, dir: r.Dir, stderr: output})
		if err != nil {
			return nil, err
		}
		c := &conversation{server: p, messages: make(chan message), quit: make(chan struct{}), stop: r.Stop, deadline: deadline}
		finished := make(chan struct{})
		go func() {
			c.listen()
			p.wait()
			close(finished)
		}()
		list, err := c.read(wait, r.Version)
		close(c.quit)
		if errors.Is(err, ErrStopped) || c.over != nil {
			// This also ends a write that the server holds up.
			p.kill()
		}
		p.stop()
		<-finished
		return list, err
	}
	list, err := attempt(discoverWait)
	switch {
	case errors.Is(err, errRestart):
		// It knows server/discover but took long to start, often because of
		// a download. Now it is worth waiting for.
		list, err = attempt(r.Timeout)
	case errors.Is(err, errServerEnded):
		// Some old servers end at a method they do not know.
		list, err = attempt(0)
	}
	if err != nil {
		return nil, &ReadError{err, output.lines()}
	}
	return list, nil
}

// conversation is one connection to a server as its client.
type conversation struct {
	server   *process
	messages chan message
	quit     chan struct{}
	stop     <-chan os.Signal
	deadline time.Time
	lastID   int
	// changed is set when the server says that its tools changed.
	changed bool
	// over is why a write was given up. Nothing more is written or read then.
	over error
}

// listen reads messages until the server closes its output.
func (c *conversation) listen() {
	defer close(c.messages)
	in := bufio.NewReaderSize(c.server.out, 64<<10)
	for {
		line, err := readLine(in)
		if errors.Is(err, errTooLong) {
			c.server.kill()
		}
		if err != nil {
			return
		}
		m, err := parse(line)
		if err != nil {
			continue
		}
		select {
		case c.messages <- m:
		case <-c.quit:
			// Keep reading, so that the server can end.
		}
	}
}

// write sends a message. A server that does not read its input can hold it up
// for ever, so the deadline and stop count here too.
func (c *conversation) write(format string, args ...any) {
	if c.over != nil {
		return
	}
	line, written := fmt.Sprintf(format+"\n", args...), make(chan struct{})
	go func() {
		// A server that is gone also closes its output, which is noticed there.
		io.WriteString(c.server.in, line)
		close(written)
	}()
	timer := time.NewTimer(time.Until(c.deadline))
	defer timer.Stop()
	select {
	case <-written:
	case <-timer.C:
		c.over = errWait
	case <-c.stop:
		c.over = ErrStopped
	}
}

func (c *conversation) ask(method, params string) string {
	c.lastID++
	id := fmt.Sprintf(`"mcpstet-%d"`, c.lastID)
	c.write(`{"jsonrpc":"2.0","id":%s,"method":%q,"params":%s}`, id, method, params)
	return id
}

var errWait = errors.New("no answer in time")

// answer waits for the answer to one of the ids.
func (c *conversation) answer(until time.Time, ids ...string) (message, error) {
	timer := time.NewTimer(time.Until(until))
	defer timer.Stop()
	for {
		if c.over != nil {
			return message{}, c.over
		}
		select {
		case <-timer.C:
			return message{}, errWait
		case <-c.stop:
			return message{}, ErrStopped
		case m, ok := <-c.messages:
			switch {
			case !ok:
				return message{}, errServerEnded
			case m.kind == notification:
				c.changed = c.changed || m.method == "notifications/tools/list_changed"
			case m.kind == request:
				c.serve(m)
			default:
				for _, id := range ids {
					if string(m.id) == id {
						return m, nil
					}
				}
			}
		}
	}
}

// serve answers a request of the server as a client with nothing to offer.
func (c *conversation) serve(m message) {
	switch m.method {
	case "roots/list":
		c.write(`{"jsonrpc":"2.0","id":%s,"result":{"roots":[]}}`, m.id)
	case "ping":
		c.write(`{"jsonrpc":"2.0","id":%s,"result":{}}`, m.id)
	default:
		c.write("%s", errorAnswer(m.id, -32601, "Method not found"))
	}
}

// read starts a session and reads everything. It waits for an answer to
// server/discover, and then falls back to initialize. No wait means that it
// does not ask.
func (c *conversation) read(wait time.Duration, version string) (*catalog.Catalog, error) {
	client := fmt.Sprintf(`{"name":"mcpstet","version":%q}`, version)
	meta := fmt.Sprintf(`"_meta":{"io.modelcontextprotocol/protocolVersion":%q,"io.modelcontextprotocol/clientCapabilities":%s,"io.modelcontextprotocol/clientInfo":%s}`, modernVersion, features, client)
	discover := ""
	var hello message
	var err error
	modern := wait > 0
	if modern {
		discover = c.ask("server/discover", "{"+meta+"}")
		hello, err = c.answer(earlier(time.Now().Add(wait), c.deadline), discover)
		if err != nil && !errors.Is(err, errWait) {
			return nil, err
		}
		modern = err == nil && !isError(hello.raw)
	}
	if !modern {
		meta = ""
		initialize := c.ask("initialize", fmt.Sprintf(`{"protocolVersion":%q,"capabilities":%s,"clientInfo":%s}`, legacyVersion, features, client))
		if hello, err = c.answer(c.deadline, initialize, discover); err != nil {
			return nil, c.late(err)
		}
		if string(hello.id) == discover {
			if !isError(hello.raw) {
				return nil, errRestart
			}
			if hello, err = c.answer(c.deadline, initialize); err != nil {
				return nil, c.late(err)
			}
		}
		if isError(hello.raw) {
			return nil, errors.New("the server refused to start a session")
		}
		c.write(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	}
	instructions, err := gate.ReadInstructions(hello.raw)
	if err != nil {
		return nil, fmt.Errorf("cannot read the server's introduction: %w", err)
	}
	// Nothing is asked, so this only takes in what the server says by itself.
	if _, err := c.answer(earlier(time.Now().Add(settle), c.deadline)); !errors.Is(err, errWait) {
		return nil, err
	}
	var list *catalog.Catalog
	for range maxRelists {
		c.changed = false
		if list, err = c.tools(meta); err != nil {
			return nil, c.late(err)
		}
		if !c.changed {
			break
		}
	}
	list.HasServerResult = true
	list.Instructions = instructions
	if version, said := gate.ReadVersion(hello.raw); said {
		list.Version = version
	}
	return list, nil
}

// tools reads every page of the tool list. Its version is what the last page
// says, if any does.
func (c *conversation) tools(meta string) (*catalog.Catalog, error) {
	var definitions []jsontext.Value
	var cursor jsontext.Value
	version := ""
	for {
		var params []string
		if meta != "" {
			params = append(params, meta)
		}
		if cursor != nil {
			params = append(params, `"cursor":`+string(cursor))
		}
		m, err := c.answer(c.deadline, c.ask("tools/list", "{"+strings.Join(params, ",")+"}"))
		if err != nil {
			return nil, err
		}
		if isError(m.raw) {
			return nil, errors.New("the server refused to list its tools")
		}
		page, next, err := gate.ReadList(m.raw)
		if err != nil {
			return nil, fmt.Errorf("cannot read the tool list: %w", err)
		}
		definitions = append(definitions, page...)
		if v, said := gate.ReadVersion(m.raw); said {
			version = v
		}
		if len(definitions) > catalog.MaxTools || next == nil {
			list, err := catalog.New(definitions)
			if err == nil {
				list.Version = version
			}
			return list, err
		}
		cursor = next
	}
}

func (c *conversation) late(err error) error {
	if errors.Is(err, errWait) {
		return errors.New("the server did not answer in time; a longer --timeout may help")
	}
	return err
}

func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// tail keeps the last lines a server wrote to its error output.
type tail struct {
	mu   sync.Mutex
	text []byte
}

const (
	tailLines = 20
	tailBytes = 16 << 10
)

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.text = append(t.text, p...)
	if extra := len(t.text) - tailBytes; extra > 0 {
		t.text = append(t.text[:0], t.text[extra:]...)
	}
	return len(p), nil
}

func (t *tail) lines() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	lines := strings.Split(strings.TrimSpace(string(t.text)), "\n")
	if len(lines) == 1 && lines[0] == "" {
		return nil
	}
	return lines[max(0, len(lines)-tailLines):]
}
