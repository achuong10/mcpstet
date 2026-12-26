package page

import (
	"context"
	"encoding/json/v2"
	"slices"

	"github.com/alx-chuong/mcpstet/internal/display"
)

// List is everything that waits, for a person to pick from.
type List struct {
	Title string `json:"title"`
	Lead  string `json:"lead"`
	// Groups are in order, the most urgent first. Only the last level, the one
	// where nothing unusual was found, can be approved together.
	Groups []Group `json:"groups"`
	// Uses is what the AI has that only the AI check let through, and Off what
	// was turned off. Neither needs anybody.
	Uses []Checked `json:"uses"`
	Off  []Checked `json:"off"`
	// Versions are new versions of servers. They need nobody.
	Versions []Version `json:"versions"`
}

// Version is a new version of a server that waits, or that did not have to.
type Version struct {
	// ID is made by the command and means nothing to the page.
	ID     string `json:"id"`
	Server string `json:"server"`
	// Name is the version, which is untrusted, and Text goes on in fixed words.
	Name string `json:"name"`
	Text string `json:"text"`
	// Version stands for exactly this release.
	Version string `json:"version"`
	// Waits means that it can be taken now.
	Waits bool `json:"waits"`
	// Decided says what happened to it in this run. Then it has no button.
	Decided string `json:"decided"`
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

// Checked is a row about what the AI check let through, or about what was
// turned off.
type Checked struct {
	Row
	// Look is the button that shows it, or "" for none, and Turn the one that
	// turns it off or on. Both are fixed words.
	Look string `json:"look"`
	Turn string `json:"turn"`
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
	// Update is the version to take now.
	Update string
	// Turn is the row to turn off or on.
	Turn string
}

// NewRow makes a row from the sentence that stands for it.
func NewRow(id, server string, text display.Sentence, version, decided string) Row {
	return Row{ID: id, Server: server, Text: sentences(text)[0], Version: version, Decided: decided}
}

// offer fills in what can be approved together: the open rows of the level
// without anything unusual, if there are at least two.
func (l *List) offer() {
	if l.Groups == nil {
		l.Groups = []Group{}
	}
	if l.Versions == nil {
		l.Versions = []Version{}
	}
	if l.Uses == nil {
		l.Uses = []Checked{}
	}
	if l.Off == nil {
		l.Off = []Checked{}
	}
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
// decision, to look at.
func (l *List) open(pick Pick) bool {
	for _, g := range l.Groups {
		for _, r := range g.Rows {
			if same(r.ID, pick.Row) {
				return r.Decided == "" && same(r.Version, pick.Version)
			}
		}
	}
	for _, r := range l.Uses {
		if same(r.ID, pick.Row) {
			return r.Look != "" && r.Decided == "" && same(r.Version, pick.Version)
		}
	}
	return false
}

// turns reports whether the list offers to turn this row off or on.
func (l *List) turns(pick Pick) bool {
	for _, r := range slices.Concat(l.Uses, l.Off) {
		if same(r.ID, pick.Row) {
			return r.Turn != "" && r.Decided == "" && same(r.Version, pick.Version)
		}
	}
	return false
}

// waits reports whether the list offers to take this version now.
func (l *List) waits(pick Pick) bool {
	for _, v := range l.Versions {
		if same(v.ID, pick.Row) {
			return v.Waits && same(v.Version, pick.Version)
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
