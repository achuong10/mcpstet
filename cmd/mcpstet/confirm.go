package main

import (
	"bufio"
	"errors"
	"os"
	"os/signal"
	"strings"
	"sync"

	"golang.org/x/term"
)

// maxAnswer is the longest line read from the reviewer.
const maxAnswer = 1024

// errInterrupted means the reviewer pressed Ctrl+C.
var errInterrupted = errors.New("interrupted")

// errElsewhere means that the answer came from somewhere else.
var errElsewhere = errors.New("answered elsewhere")

// confirmer gets a decision from the reviewer. It is an interface so tests can
// answer. There is deliberately no flag that skips it.
type confirmer interface {
	// ready fails if nobody can read the review and answer.
	ready() error
	// begin catches Ctrl+C from now on, until the program ends.
	begin()
	// size returns the columns and rows of the screen, or 0 if unknown.
	size() (width, height int)
	// discard throws away what was typed but not read yet.
	discard() error
	// answer reads one line. At the end of input it returns io.EOF, also if
	// there is something before it.
	answer() (string, error)
	// answerUntil is answer, but returns errElsewhere once done is closed.
	answerUntil(done <-chan struct{}) (string, error)
	// stopped gets a signal when the reviewer presses Ctrl+C while nothing is
	// being read. It is nil if that ends the program anyway.
	stopped() <-chan os.Signal
}

// terminal asks the person at the terminal. This prevents accidents. It is not
// an access control: any program that has a terminal can answer.
type terminal struct {
	in, out *os.File

	start    sync.Once
	requests chan chan<- line
	stop     chan os.Signal
	// pending gets the line that is being read, or is nil. A read goes on when
	// nobody waits for it anymore, so the next answer takes it over.
	pending chan line
}

type line struct {
	text string
	err  error
}

func newTerminal(in, out *os.File) *terminal {
	return &terminal{in: in, out: out}
}

func (t *terminal) ready() error {
	if !term.IsTerminal(int(t.in.Fd())) || !term.IsTerminal(int(t.out.Fd())) {
		return errors.New("this needs an interactive terminal, so that a person can review and confirm")
	}
	return nil
}

func (t *terminal) size() (width, height int) {
	width, height, err := term.GetSize(int(t.out.Fd()))
	if err != nil {
		return 0, 0
	}
	return width, height
}

func (t *terminal) discard() error {
	select {
	case <-t.pending:
		t.pending = nil
	default:
	}
	return discardInput(t.in)
}

func (t *terminal) stopped() <-chan os.Signal { return t.stop }

// begin catches Ctrl+C until the program exits. In a Windows console it also
// ends the pending read, and the Ctrl+C event can arrive afterwards on another
// thread: caught only during the read, that event would end the process before
// it could say that nothing was written.
func (t *terminal) begin() {
	t.start.Do(func() {
		t.requests = make(chan chan<- line)
		t.stop = make(chan os.Signal, 1)
		signal.Notify(t.stop, os.Interrupt)
		go t.feed()
	})
}

// answer reads one line from the reviewer. Nothing reads ahead, so discard can
// throw away all that was typed before the question.
func (t *terminal) answer() (string, error) { return t.answerUntil(nil) }

func (t *terminal) answerUntil(done <-chan struct{}) (string, error) {
	t.begin()
	select {
	case <-t.stop: // pressed before the question
		return "", errInterrupted
	default:
	}
	if t.pending == nil {
		// Room for one, so that feed can end a read that nobody waits for.
		t.pending = make(chan line, 1)
		t.requests <- t.pending // feed waits for it, since nothing is pending
	}
	select {
	case l := <-t.pending:
		t.pending = nil
		return l.text, l.err
	case <-t.stop:
		return "", errInterrupted
	case <-done:
		return "", errElsewhere
	}
}

// feed reads one line for each request. A read cannot be stopped, so it needs a
// goroutine of its own.
func (t *terminal) feed() {
	for reply := range t.requests {
		// A new reader each time, so that none keeps the start of the next line.
		text, err := readLimited(bufio.NewReader(t.in), maxAnswer)
		reply <- line{text, err}
	}
}

// readLimited reads a line and keeps at most limit bytes of it.
func readLimited(r *bufio.Reader, limit int) (string, error) {
	var b []byte
	for {
		c, err := r.ReadByte()
		if err != nil {
			return strings.TrimSpace(string(b)), err
		}
		if c == '\n' {
			return strings.TrimSpace(string(b)), nil
		}
		if len(b) < limit {
			b = append(b, c)
		}
	}
}
