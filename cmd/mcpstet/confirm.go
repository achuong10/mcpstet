package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync"
	"unicode/utf8"

	"golang.org/x/term"

	"github.com/achuong10/mcpstet/internal/display"
)

// maxAnswer is the longest line read from the reviewer.
const maxAnswer = 1024

// errInterrupted means the reviewer pressed Ctrl+C.
var errInterrupted = errors.New("interrupted")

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
	// show writes a review of the guard. paint colors it, or is nil.
	show(w io.Writer, r display.Printout, paint func([]byte) []byte) error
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

func (t *terminal) discard() error { return discardInput(t.in) }

// show pages a review that is taller than the terminal.
func (t *terminal) show(w io.Writer, r display.Printout, paint func([]byte) []byte) error {
	width, height := t.size()
	return page(w, r, paint, width, height, func() (string, error) {
		if err := t.discard(); err != nil {
			return "", err
		}
		return t.answer()
	})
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
func (t *terminal) answer() (string, error) {
	t.begin()
	select {
	case <-t.stop: // pressed before the question
		return "", errInterrupted
	default:
	}
	// Room for one, so that feed can end a read that nobody waits for.
	reply := make(chan line, 1)
	select {
	case t.requests <- reply:
	case <-t.stop:
		return "", errInterrupted
	}
	select {
	case l := <-reply:
		return l.text, l.err
	case <-t.stop:
		return "", errInterrupted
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

// page writes a review a screen at a time when it is taller than height rows
// of width columns, and waits for next before each further screen. One row
// is kept for the question that follows. The reviewer can skip to the
// summary, which is always shown. With no size, it writes everything.
func page(w io.Writer, r display.Printout, paint func([]byte) []byte, width, height int, next func() (string, error)) error {
	plain := splitLines(r.Body)
	summary := len(plain)
	plain = append(plain, splitLines(r.Summary)...)
	shown := plain
	if paint != nil {
		shown = append(splitLines(paint(r.Body)), splitLines(paint(r.Summary))...)
	}
	rows := make([]int, len(plain))
	total, summaryRows := 0, 0
	for i, l := range plain {
		rows[i] = screenRows(l, width)
		total += rows[i]
		if i >= summary {
			summaryRows += rows[i]
		}
	}
	if width <= 0 || height < 3 || total < height {
		_, err := io.WriteString(w, strings.Join(shown, ""))
		return err
	}
	used := 0
	for start := 0; start < len(plain); {
		end := start
		for end < len(plain) && (end == start || used+rows[end] <= height-1) {
			used += rows[end]
			end++
		}
		if start < summary && summary < end && end < len(plain) && summaryRows <= height-1 {
			// Keep the summary on one screen.
			end = summary
		}
		if _, err := io.WriteString(w, strings.Join(shown[start:end], "")); err != nil {
			return err
		}
		if end == len(plain) {
			return nil
		}
		hint := "Enter for more"
		if end < summary {
			hint += ", q to skip to the summary"
		}
		prompt := fmt.Sprintf("-- line %d of %d: %s --", end, len(plain), hint)
		if paint != nil {
			prompt = display.Dim(prompt)
		}
		if _, err := io.WriteString(w, prompt); err != nil {
			return err
		}
		answer, err := next()
		if err != nil {
			// The cursor is still on the prompt line.
			if paint != nil {
				io.WriteString(w, "\r\x1b[2K")
			} else {
				io.WriteString(w, "\n")
			}
			if err == io.EOF {
				return io.ErrUnexpectedEOF
			}
			return err
		}
		if paint != nil {
			// Enter moved the cursor down. Remove the prompt, so the review
			// reads on.
			io.WriteString(w, "\x1b[1A\x1b[2K\r")
		}
		start, used = end, 0
		if strings.EqualFold(answer, "q") && end < summary {
			if _, err := fmt.Fprintf(w, "  [lines %d to %d of the review skipped]\n", end+1, summary); err != nil {
				return err
			}
			start, used = summary, 1
		}
	}
	return nil
}

// splitLines splits text after each line break.
func splitLines(text []byte) []string {
	lines := strings.SplitAfter(string(text), "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// screenRows is how many terminal rows a line takes.
func screenRows(l string, width int) int {
	n := utf8.RuneCountInString(strings.TrimRight(l, "\r\n"))
	if width <= 0 || n <= width {
		return 1
	}
	return (n + width - 1) / width
}
