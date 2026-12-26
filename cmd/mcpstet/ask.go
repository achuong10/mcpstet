package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/alx-chuong/mcpstet/internal/display"
	"github.com/alx-chuong/mcpstet/internal/page"
)

var (
	errStopped = errors.New("the review was stopped; nothing was written")
	// errDeclined means that the reviewer chose not to approve.
	errDeclined = errors.New("not approved; nothing was written")
)

const (
	// maxWrong is how many wrong inputs in a row end a review.
	maxWrong = 3
	// minRows is the least height that can be paged.
	minRows = 3
	// moreRows asks before the next screen of a long text.
	moreRows = "-- Enter for more, q to go back --"
	// maxEcho is how much of a wrong input is repeated.
	maxEcho = 40
)

// prompt writes a question and reads the answer. What was typed or pasted
// before the question was there is thrown away, so it cannot answer it.
func (a app) prompt(question string) (string, error) {
	if _, err := io.WriteString(a.stdout, question); err != nil {
		return "", err
	}
	if err := a.confirm.discard(); err != nil {
		return "", fmt.Errorf("cannot throw away what was typed before the question: %w", err)
	}
	return a.confirm.answer()
}

// ask shows a review, lets the reader open its items, and returns nil only if
// they approve it. It takes the numbers and what was opened from r, which does
// not change until the end. The review is in the browser if there is one.
func (a app) ask(r display.Review, about page.About) error {
	// From before the first row, so that Ctrl+C always gets an answer.
	a.confirm.begin()
	if a.tab != nil && a.tab.start != nil {
		if here, err := a.askOnPage(r, about); !here {
			return err
		}
	}
	r.Color = a.color
	c := conversation{app: a, r: r, summary: about.Summary(r), opened: make([]bool, len(r.Items))}
	err := c.run()
	switch {
	case err == nil:
		return nil
	case errors.Is(err, errDeclined):
		return declined(err)
	}
	return a.notAnswered(err)
}

// notAnswered turns an error from prompt into the one to report.
func (a app) notAnswered(err error) error {
	if errors.Is(err, errInterrupted) || errors.Is(err, io.EOF) {
		// The cursor is still after the question.
		fmt.Fprintln(a.stdout)
		return declined(errStopped)
	}
	return failed(err)
}

// conversation is one review of a list.
type conversation struct {
	app
	r       display.Review
	summary display.Summary
	opened  []bool

	width, height int
	// page is the page of the overview, and more reports another one after it.
	page int
	more bool
	// printed means that everything was shown in full, because the size of the
	// screen is unknown.
	printed bool
}

// paged reports whether the size of the screen is known and enough to stop
// after each screen.
func (c *conversation) paged() bool { return c.width > 0 && c.height >= minRows }

// resize reads the size of the screen again. Pages have another size then, so
// the overview starts at the first one.
func (c *conversation) resize() {
	width, height := c.confirm.size()
	if width != c.width || height != c.height {
		c.width, c.height, c.page = width, height, 0
	}
}

func (c *conversation) run() error {
	if err := c.opening(); err != nil {
		return err
	}
	draw, wrong := false, 0
	for {
		if draw {
			if err := c.overview(); err != nil {
				return err
			}
		}
		draw = true
		input, err := c.prompt(c.r.Question())
		if err != nil {
			// Also at the end of input right after the name.
			return err
		}
		c.resize()
		if input == c.r.ApproveWord() {
			unread := c.r.Unread(c.opened)
			if len(unread) == 0 {
				return nil
			}
			about := "It has a dangerous finding."
			if len(unread) > 1 {
				about = "They have dangerous findings."
			}
			err = c.say("Open %s first. %s\n", display.Numbers(unread), about)
			draw, wrong = false, 0
		} else if i, ok := c.item(input); ok {
			err = c.read([]int{i})
			wrong = 0
		} else {
			switch strings.ToLower(input) {
			case "":
				wrong = 0
			case "more":
				c.page++
				if !c.more {
					c.page = 0
				}
				wrong = 0
			case "list":
				p := c.pager(c.r.QuestionRows(c.width))
				_, err = p.show(c.r.List(c.width))
				// The question comes right after it. The overview would push
				// the names off the screen.
				draw, wrong = false, 0
			case "all":
				all := make([]int, len(c.r.Items))
				for i := range all {
					all[i] = i
				}
				err = c.read(all)
				wrong = 0
			case "q", "n", "no":
				return errDeclined
			default:
				if r := []rune(input); len(r) > maxEcho {
					input = string(r[:maxEcho]) + "..."
				}
				err = c.say("No item or command %s.\n", display.Quote(input))
				draw = false
				if wrong++; err == nil && wrong == maxWrong {
					return errDeclined
				}
			}
		}
		if err != nil {
			return err
		}
	}
}

// say writes a line of the conversation. Unlike app.say, it reports errors.
func (c *conversation) say(format string, args ...any) error {
	_, err := fmt.Fprintf(c.stdout, format, args...)
	return err
}

// item returns the item that a number stands for, written as in the review.
func (c *conversation) item(input string) (int, bool) {
	n, err := strconv.Atoi(input)
	return n - 1, err == nil && n >= 1 && n <= len(c.r.Items) && strconv.Itoa(n) == input
}

// opening draws the summary, which is the first screen.
func (c *conversation) opening() error {
	c.resize()
	width := c.width
	if !c.paged() {
		width = 0
	}
	_, err := c.pager(c.r.QuestionRows(width)).show(c.r.Opening(c.summary, width))
	return err
}

// overview draws the page of the overview that the reader is on.
func (c *conversation) overview() error {
	c.resize()
	if !c.paged() && !c.printed {
		c.printed = true
		for i := range c.r.Items {
			if _, err := c.stdout.Write(append(c.r.Read(i, 0), '\n')); err != nil {
				return err
			}
		}
	}
	width := c.width
	if !c.paged() {
		width = 0
	}
	var screen []byte
	screen, c.more = c.r.Overview(width, c.height, c.page, c.opened)
	p := c.pager(c.r.QuestionRows(width))
	// Only a small screen needs more than one. The question follows even if
	// the reader skips the rest.
	_, err := p.show(screen)
	return err
}

// read shows items in full, one after the other, and marks those as opened
// that the reader went through.
func (c *conversation) read(items []int) error {
	p := c.pager(1)
	single := len(items) == 1
	for k, i := range items {
		text := c.r.Read(i, c.width)
		if k > 0 {
			text = append([]byte("\n"), text...)
		}
		if through, err := p.show(text); err != nil || !through {
			return err
		}
		last := k == len(items)-1
		if single || c.paged() && (last || c.r.Items[i].High()) {
			// Without a stop, the overview would push the end off the screen.
			next := "go back"
			if !last {
				next = "go on"
			}
			answer, err := p.stop(fmt.Sprintf("End of [%d]. Press Enter to %s.", i+1, next))
			if err != nil || answer != "" {
				return err
			}
		}
		if single || c.paged() {
			c.opened[i] = true
		}
	}
	return nil
}

// pager writes text a screen at a time.
type pager struct {
	*conversation
	// rows is how many rows fit, and used how many of them are.
	rows, used int
}

// pager returns one that keeps some rows free for what follows the text.
func (c *conversation) pager(free int) *pager {
	if c.width > 0 {
		free = max(free, len(moreRows)/c.width+1)
	}
	return &pager{conversation: c, rows: max(c.height-free, 1)}
}

// show writes text, and waits for the reader when a screen is full. It reports
// whether they went through to the end.
func (p *pager) show(text []byte) (through bool, err error) {
	if !p.paged() {
		_, err := p.stdout.Write(text)
		return true, err
	}
	rows := slices.Collect(bytes.Lines(text))
	// Rows are never made for less than this width, and wrap on a smaller one.
	each := (display.MinColumns + p.width - 1) / p.width
	for len(rows) > 0 {
		n := min(max((p.rows-p.used)/each, 0), len(rows))
		if n == 0 && p.used == 0 {
			n = 1
		}
		if _, err := p.stdout.Write(bytes.Join(rows[:n], nil)); err != nil {
			return false, err
		}
		p.used += n * each
		if rows = rows[n:]; len(rows) == 0 {
			return true, nil
		}
		answer, err := p.stop(moreRows)
		if err != nil {
			return false, err
		}
		if answer != "" && !strings.EqualFold(answer, "more") {
			return false, nil
		}
	}
	return true, nil
}

// stop asks the reader to go on, and starts a new screen.
func (p *pager) stop(question string) (string, error) {
	shown := question
	if p.color {
		shown = display.Dim(question)
	}
	answer, err := p.prompt(shown)
	if err != nil {
		return "", err
	}
	if p.color && len(question)+len(answer) < p.width {
		// Enter moved the cursor down. Remove the question, so that the text
		// reads on.
		if _, err := io.WriteString(p.stdout, "\x1b[1A\x1b[2K\r"); err != nil {
			return "", err
		}
	}
	p.used = 0
	return answer, nil
}
