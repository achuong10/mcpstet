package page

import (
	"context"
	"encoding/json/v2"

	"github.com/achuong10/mcpstet/internal/display"
)

// List is everything that waits, for a person to pick from.
type List struct {
	Title string `json:"title"`
	Lead  string `json:"lead"`
	// Groups are in order, the most urgent first. Only the last level, the one
	// where nothing unusual was found, can be approved together.
	Groups []Group `json:"groups"`
}

// Group is the rows of one level.
type Group struct {
	Level display.Level `json:"level"`
	Label string        `json:"label"`
	Rows  []Row         `json:"rows"`
	// All is what Approve all would approve, or empty if it is not offered.
	All []Pick `json:"all"`
}

// Row is one thing to decide: a frozen item of a server, or the rest of what
// waits for it.
type Row struct {
	// ID is made by the command and means nothing to the page.
	ID     string `json:"id"`
	Server string `json:"server"`
	// Text is fixed words. Its names are untrusted.
	Text sentence `json:"text"`
	// Version stands for exactly the content that the row is about.
	Version string `json:"version"`
	// Decided says what happened to it in this run. Then it has no button.
	Decided string `json:"decided"`
}

// Pick names a row as the page showed it.
type Pick struct {
	Row     string `json:"row"`
	Version string `json:"version"`
}

// Choice is what a person picked on the list. Without a row and without All,
// they are done for now.
type Choice struct {
	// Row is the one to look at.
	Row string
	// All are the rows to approve together, as the page named them.
	All []string
}

// NewRow makes a row from the sentence that stands for it.
func NewRow(id, server string, text display.Sentence, version, decided string) Row {
	return Row{ID: id, Server: server, Text: sentences(text)[0], Version: version, Decided: decided}
}

// offer fills in what can be approved together: the open rows of the level
// without anything unusual, if there are at least two.
func (l *List) offer() {
	for i := range l.Groups {
		g := &l.Groups[i]
		g.Label, g.All = g.Level.Title(), []Pick{}
		if g.Level != display.LevelNone {
			continue
		}
		for _, r := range g.Rows {
			if r.Decided == "" {
				g.All = append(g.All, Pick{r.ID, r.Version})
			}
		}
		if len(g.All) < 2 {
			g.All = []Pick{}
		}
	}
}

// Choose shows the list and waits for what the person picks. If ctx ends
// first, the page can no longer pick, and Choose returns its error.
func (p *Page) Choose(ctx context.Context, l List) (Choice, error) {
	l.offer()
	body, err := json.Marshal(l)
	if err != nil {
		return Choice{}, err
	}
	w := &review{id: secret(), ctx: ctx, body: body, decided: make(chan struct{}), list: &l}
	p.mu.Lock()
	if p.twice {
		p.mu.Unlock()
		return Choice{}, ErrTwice
	}
	p.review = w
	p.set("list", w.id, Message{})
	p.mu.Unlock()

	select {
	case <-w.decided:
	case <-ctx.Done():
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.review = nil
	select {
	case <-w.decided:
	default:
		p.set("wait", "", Message{})
		return Choice{}, ctx.Err()
	}
	if p.twice {
		return Choice{}, ErrTwice
	}
	return w.choice, nil
}

// open reports whether the list has this row, with this version and without a
// decision.
func (l *List) open(pick Pick) bool {
	for _, g := range l.Groups {
		for _, r := range g.Rows {
			if same(r.ID, pick.Row) {
				return r.Decided == "" && same(r.Version, pick.Version)
			}
		}
	}
	return false
}

// together is what the list offers to approve together.
func (l *List) together() []Pick {
	for _, g := range l.Groups {
		if len(g.All) > 0 {
			return g.All
		}
	}
	return nil
}
