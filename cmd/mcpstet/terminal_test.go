package main

import (
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// console is a real terminal with a program in it.
type console struct {
	t    *testing.T
	in   io.Writer
	wait func() int

	mu   sync.Mutex
	text strings.Builder
}

func (c *console) read(out io.Reader) {
	b := make([]byte, 4096)
	for {
		n, err := out.Read(b)
		c.mu.Lock()
		c.text.Write(b[:n])
		c.mu.Unlock()
		if err != nil {
			return
		}
	}
}

func (c *console) shown() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.text.String()
}

// until waits for the nth time that the terminal shows text.
func (c *console) until(text string, n int) {
	c.t.Helper()
	for range 300 {
		if strings.Count(c.shown(), text) >= n {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	c.t.Fatalf("the terminal does not show %q %d times:\n%q", text, n, c.shown())
}

func (c *console) typed(text string) {
	c.t.Helper()
	if _, err := io.WriteString(c.in, text); err != nil {
		c.t.Fatal(err)
	}
}

// slowly makes the start of a review slow, so that a test can type before its
// first question. The test program runs as mcpstet when it has this variable.
const slowly = "MCPSTET_TEST_SLOWLY"

// slowTerminal waits before a review starts.
type slowTerminal struct{ *terminal }

func (t slowTerminal) begin() {
	t.terminal.begin()
	os.Stdout.WriteString("loading\n")
	time.Sleep(3 * time.Second)
}

func runInConsole() {
	a := app{stdin: os.Stdin, stdout: os.Stdout, stderr: os.Stderr, confirm: slowTerminal{newTerminal(os.Stdin, os.Stdout)}}
	os.Exit(a.run(os.Args[1:]))
}

// What a real terminal does with input that is typed too early, and with
// Ctrl+C, cannot be seen with a stand-in.
func TestRealTerminal(t *testing.T) {
	// Without the blank at its end, which a terminal may draw as a move.
	const question = "Type tickets to approve this list:"
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	start := func(t *testing.T) (project, *console) {
		p := newProject(t)
		c, err := openConsole(t, exe, "snapshot", p.path("before.json"), "--name", "tickets", "--dir", p.dir)
		if errors.Is(err, errors.ErrUnsupported) {
			t.Skip(err)
		}
		if err != nil {
			t.Fatal(err)
		}
		return p, c
	}
	saved := func(p project) bool {
		_, err := os.Stat(p.path(".mcpstet/tickets.json"))
		return err == nil
	}
	const enter = "\r"

	t.Run("half a name before the question", func(t *testing.T) {
		t.Parallel()
		p, c := start(t)
		c.until("loading", 1)
		c.typed("tick")
		c.until(question, 1)
		time.Sleep(500 * time.Millisecond)
		c.typed("ets" + enter)
		c.until(`No item or command "ets".`, 1)
		c.until(question, 2)
		time.Sleep(500 * time.Millisecond)
		c.typed("tickets" + enter)
		if code := c.wait(); code != 0 || !saved(p) {
			t.Errorf("exit %d\n%q", code, c.shown())
		}
	})
	t.Run("everything before the question, then Ctrl+C", func(t *testing.T) {
		t.Parallel()
		p, c := start(t)
		c.until("loading", 1)
		c.typed("1" + enter + enter + "tickets" + enter)
		c.until(question, 1)
		time.Sleep(500 * time.Millisecond)
		c.typed("\x03")
		if code := c.wait(); code != exitDeclined || saved(p) || !strings.Contains(c.shown(), errStopped.Error()) || strings.Contains(c.shown(), "Item 1") {
			t.Errorf("exit %d, saved %v\n%q", code, saved(p), c.shown())
		}
	})
	t.Run("an item, then q", func(t *testing.T) {
		t.Parallel()
		p, c := start(t)
		c.until(question, 1)
		time.Sleep(500 * time.Millisecond)
		c.typed("1" + enter)
		c.until("End of [1]. Press Enter to go back.", 1)
		time.Sleep(500 * time.Millisecond)
		c.typed(enter)
		c.until(question, 2)
		time.Sleep(500 * time.Millisecond)
		c.typed("q" + enter)
		if code := c.wait(); code != exitDeclined || saved(p) || !strings.Contains(c.shown(), errDeclined.Error()) {
			t.Errorf("exit %d, saved %v\n%q", code, saved(p), c.shown())
		}
	})
	demo := func(t *testing.T) *console {
		c, err := openConsole(t, exe, "demo")
		if errors.Is(err, errors.ErrUnsupported) {
			t.Skip(err)
		}
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	const next = "or type q to leave:"
	t.Run("the demo to its end", func(t *testing.T) {
		t.Parallel()
		c := demo(t)
		answer := func(after string, n int, text string) {
			c.until(after, n)
			time.Sleep(500 * time.Millisecond)
			c.typed(text + enter)
		}
		for n := range 4 {
			answer(next, n+1, "")
		}
		answer(question, 1, "1")
		answer("End of [1]. Press Enter to go back.", 1, "")
		answer(question, 2, "tickets")
		if code := c.wait(); code != exitOK || !strings.Contains(c.shown(), "You approved the change.") {
			t.Errorf("exit %d\n%q", code, c.shown())
		}
	})
	t.Run("Ctrl+C in the demo", func(t *testing.T) {
		t.Parallel()
		c := demo(t)
		c.until(next, 1)
		time.Sleep(500 * time.Millisecond)
		c.typed("\x03")
		if code := c.wait(); code != exitOK || !strings.Contains(c.shown(), "You left the demo.") {
			t.Errorf("exit %d\n%q", code, c.shown())
		}
	})
}
