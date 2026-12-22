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
	// show writes a review. paint colors it, or is nil.
	show(w io.Writer, r display.Printout, paint func([]byte) []byte) error
	answer() (string, error)
	// stopped gets a signal when the reviewer presses Ctrl+C while nothing is
	// being read. It is nil if that ends the program anyway.
	stopped() <-chan os.Signal
}

// terminal asks the person at the terminal. This prevents accidents. It is not
// an access control: any program that has a terminal can answer.
type terminal struct {
	in, out *os.File

	start sync.Once
	lines chan line
	stop  chan os.Signal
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

// show pages a review that is taller than the terminal.
func (t *terminal) show(w io.Writer, r display.Printout, paint func([]byte) []byte) error {
	width, height, err := term.GetSize(int(t.out.Fd()))
	if err != nil {
		width, height = 0, 0
	}
	return page(w, r, paint, width, height, t.readLine)
}

func (t *terminal) answer() (string, error) { return t.readLine() }

func (t *terminal) stopped() <-chan os.Signal { return t.stop }

// readLine reads one line from the reviewer. One goroutine reads the
// terminal for the whole run, so no typed-ahead input is lost between the
// pages and the answer.
//
// Ctrl+C is caught from the first read until the program exits. In a Windows
// console it also ends the pending read, and the Ctrl+C event can arrive
// afterwards on another thread: caught only during the read, that event
// would end the process before it could say that nothing was written.
func (t *terminal) readLine() (string, error) {
	t.start.Do(func() {
		t.lines = make(chan line)
		t.stop = make(chan os.Signal, 1)
		signal.Notify(t.stop, os.Interrupt)
		go t.feed()
	})
	select {
	case l := <-t.lines:
		return l.text, l.err
	case <-t.stop:
		return "", errInterrupted
	}
}

func (t *terminal) feed() {
	r := bufio.NewReader(t.in)
	for {
		text, err := readLimited(r, maxAnswer)
		t.lines <- line{text, err}
		if err != nil {
			return
		}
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
