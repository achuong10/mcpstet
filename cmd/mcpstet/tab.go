package main

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"strings"

	"github.com/alx-chuong/mcpstet/internal/clients"
	"github.com/alx-chuong/mcpstet/internal/display"
	"github.com/alx-chuong/mcpstet/internal/page"
)

// closed says what can be typed while the page is open.
const closed = "Closed it? Type o to open it again, or press Enter to read it here. Ctrl+C stops.\n"

// tab is the page on which a command shows its reviews, one after the other.
// Without one, all of them are in the terminal, and what is said to it is lost.
type tab struct {
	// start opens a link. It is nil once the reviews are in the terminal.
	start func(url string) error
	// page is nil before the first review.
	page *page.Page
	last page.Message
	// early is what happened before the page was open.
	early []page.Message
}

// newTab returns nil if the person is not at a screen of this computer.
func newTab(system string, env func(string) string, start func(string) error) *tab {
	switch {
	case env("SSH_CONNECTION") != "" || env("SSH_TTY") != "":
		return nil
	case system == "linux" && env("DISPLAY") == "" && env("WAYLAND_DISPLAY") == "":
		return nil
	}
	return &tab{start: start}
}

func defaultTab(env func(string) string) *tab { return newTab(runtime.GOOS, env, page.Browser) }

// say keeps what happened with a server for the last page.
func (t *tab) say(title string, lines ...string) {
	if t == nil {
		return
	}
	m := page.Message{Title: title, Lines: lines}
	if t.page == nil {
		t.early = append(t.early, m)
		return
	}
	t.page.Say(m)
}

// wait says what is going on until the next review.
func (t *tab) wait(title string, lines ...string) {
	if t != nil && t.page != nil {
		t.page.Wait(page.Message{Title: title, Lines: lines})
	}
}

// problem tells about an error. A refusal has its own words.
func (t *tab) problem(title string, err error) {
	if f, ok := errors.AsType[failure](err); !ok || f.code != exitDeclined {
		t.say(title, sentence(err.Error()))
	}
}

func (t *tab) stopped() {
	if t != nil {
		t.last = page.Message{Title: "The review was stopped", Lines: []string{"What you had not approved yet was not written."}}
	}
}

// close shows the last page. The reviews after it are in the terminal.
func (t *tab) close() {
	if t != nil && t.page != nil {
		t.page.Close(t.last)
		t.page, t.start = nil, nil
	}
}

// over reports whether the person ended all reviews, not only one.
func over(err error) bool { return errors.Is(err, errStopped) || errors.Is(err, page.ErrTwice) }

// askOnPage shows a review in the browser. It reports whether the review has to
// go on in the terminal, because the reader wants that or no browser opens.
func (a app) askOnPage(r display.Review, about page.About) (here bool, err error) {
	what := "has changes"
	switch {
	case about.Command == page.GuardSeen:
		what = "has tools to review"
	case r.First:
		what = "is ready for its first review"
	}
	var approved bool
	here, err = a.onPage(display.Line(r.Server)+" "+what+".\nThe review is open in your browser.", func(ctx context.Context, p *page.Page) error {
		var err error
		approved, err = p.Ask(ctx, r, about)
		return err
	})
	if !here && err == nil && !approved {
		err = declined(errDeclined)
	}
	return here, err
}

// onPage lets the page ask something, while the terminal still listens. ask
// returns once the page has the answer, or with the error of its context. It
// reports whether the reader wants to go on in the terminal, or no browser
// opens.
func (a app) onPage(intro string, ask func(context.Context, *page.Page) error) (here bool, err error) {
	t := a.tab
	if t.page == nil {
		if t.page, err = page.Open(t.start); err != nil {
			t.start = nil
			a.say("%s The review is here instead.\n\n", sentence(err.Error()))
			return true, nil
		}
		for _, m := range t.early {
			t.page.Say(m)
		}
	}
	a.say("%s\n\n%s", intro, closed)
	// What was typed before is not about this question.
	if err := a.confirm.discard(); err != nil {
		return false, failed(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var asked error
	done := make(chan struct{})
	go func() {
		asked = ask(ctx, t.page)
		close(done)
	}()
	decided := func() error {
		switch {
		case errors.Is(asked, page.ErrTwice):
			return declined(asked)
		case errors.Is(asked, page.ErrOff):
			return asked
		case asked != nil:
			return failed(asked)
		}
		return nil
	}
	// takeBack ends the question on the page, unless it was answered there.
	takeBack := func() bool {
		cancel()
		<-done
		return errors.Is(asked, context.Canceled)
	}
	toTerminal := func() {
		t.last = page.Message{Title: "The review moved to the terminal", Lines: []string{"Go on there. This page can no longer approve anything."}}
		t.close()
	}
	for {
		input, err := a.confirm.answerUntil(done)
		switch {
		case errors.Is(err, errElsewhere):
			<-done
			a.say("\n")
			return false, decided()
		case err != nil:
			if !takeBack() {
				return false, decided()
			}
			t.stopped()
			return false, a.notAnswered(err)
		case input == "":
			if !takeBack() {
				return false, decided()
			}
			toTerminal()
			return true, nil
		case strings.EqualFold(input, "o"):
			if err := t.page.Reopen(); err != nil {
				if !takeBack() {
					return false, decided()
				}
				a.say("%s The review is here instead.\n\n", sentence(err.Error()))
				toTerminal()
				return true, nil
			}
			a.say("Opened a new page. The old one can no longer approve anything.\n")
		default:
			a.say("%s", closed)
		}
	}
}

// sentence makes an error readable outside of an error line.
func sentence(text string) string {
	if text == "" {
		return ""
	}
	return strings.ToUpper(text[:1]) + text[1:] + "."
}

// appName is what a person calls an app, or "" for a file of another one.
func appName(app clients.App) string {
	if app == clients.OtherFile {
		return ""
	}
	return app.String()
}

func dangerous(r display.Review) bool { return slices.ContainsFunc(r.Items, display.Item.High) }
