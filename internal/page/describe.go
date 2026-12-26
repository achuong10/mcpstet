package page

import (
	"fmt"
	"slices"
	"strings"

	"github.com/alx-chuong/mcpstet/internal/display"
)

// Command is what asks for a review.
type Command string

const (
	GuardOn     Command = "guard on"
	GuardReview Command = "guard review"
	// GuardSeen is guard review --seen.
	GuardSeen Command = "guard review --seen"
	// GuardPassed is guard review of what only the AI check let through.
	GuardPassed Command = "guard review of what an AI checked"
	Snapshot    Command = "snapshot"
	Approve     Command = "approve"
)

// About is what a review does not know.
type About struct {
	Command Command
	// App uses the server, or is "" if that is not known.
	App string
	// Number of Of servers is this one.
	Number, Of int
	// Notes are what the terminal says outside of the review.
	Notes []display.Note
	// Old means that GuardPassed is about changed texts, which have approved
	// ones to go back to.
	Old bool
}

// content is a review as the page gets it.
type content struct {
	Server string `json:"server"`
	Step   string `json:"step"`
	// Level is of the whole review, and Label says it in words.
	Level display.Level `json:"level"`
	Label string        `json:"label"`
	Title string        `json:"title"`
	// Version is the line about the server's version, or "".
	Version string   `json:"version"`
	Lead    sentence `json:"lead"`
	Notes   []note   `json:"notes"`
	// Answers is the summary.
	Answers []answer       `json:"answers"`
	Cards   []display.Card `json:"cards"`
	// Later are the notes under the cards, and Digest the one to compare with
	// CI, or "".
	Later     []note                 `json:"later"`
	Digest    string                 `json:"digest"`
	Questions map[display.Ask]string `json:"questions"`
	Yes       string                 `json:"yes"`
	No        string                 `json:"no"`
	// Show opens the details, or is "" if there are none.
	Show string `json:"show"`
	// Main is the button to suggest: "yes", "no" or "show".
	Main      string `json:"main"`
	NeedsName bool   `json:"needsName"`
	// All is what the typed name approves.
	All string `json:"all"`
	// Off is the button that turns off what the review is about, or "".
	Off string `json:"off"`
}

// answer is what the summary says to one question.
type answer struct {
	Question string     `json:"question"`
	Lines    []sentence `json:"lines"`
	// More is a line that opens the details, or "".
	More string `json:"more"`
	// Places are texts of the server with what is new in them and what went.
	Places []wording `json:"places"`
}

// wording is one text of the server. Its pieces are untrusted.
type wording struct {
	Label  sentence        `json:"label"`
	Pieces []display.Piece `json:"pieces"`
}

// sentence is fixed text with a %q for each name. The names are untrusted.
type sentence struct {
	Text  string        `json:"text"`
	Names []string      `json:"names"`
	Level display.Level `json:"level"`
}

func sentences(list ...display.Sentence) []sentence {
	out := make([]sentence, len(list))
	for i, s := range list {
		out[i] = sentence{s.Text, s.Shown(), s.Level}
	}
	return out
}

// note is one of the terminal review. The names of its tools are untrusted.
type note struct {
	Label string   `json:"label"`
	Tools []string `json:"tools"`
	Text  string   `json:"text"`
}

// describe puts a review into words. None of them says that something is safe,
// and none says that something is an attack.
func describe(r display.Review, about About) content {
	s := about.Summary(r)
	c := content{
		Server: r.Server, Level: s.Level, Label: s.Level.Title(), Title: r.Server + ": " + s.Title, Version: s.Version, Lead: sentences(s.Lead)[0],
		Notes: []note{}, Later: []note{}, Cards: r.Cards(), NeedsName: s.Level == display.LevelHigh,
		Questions: map[display.Ask]string{
			display.AskText:  display.AskText.Question(),
			display.AskInput: display.AskInput.Question(),
		},
	}
	c.Step = about.App
	if about.Of > 1 {
		// One server can have several reviews: what is frozen, and the rest.
		what := "server"
		if about.Command == GuardReview {
			what = "review"
		}
		c.Step = strings.TrimPrefix(fmt.Sprintf("%s, %s %d of %d", about.App, what, about.Number, about.Of), ", ")
	}
	c.Answers = []answer{{Question: s.Question(r.First), Lines: sentences(s.Can...), More: s.Rest()}}
	if len(s.Words) > 0 {
		words := answer{Question: s.QuestionWords(), Lines: []sentence{}}
		for _, w := range s.Words {
			words.Places = append(words.Places, wording{sentences(w.Label)[0], w.Pieces})
		}
		c.Answers = append(c.Answers, words)
	}
	risks := answer{Question: display.QuestionRisk, Lines: sentences(s.Risks...)}
	if s.MoreRisks > 0 {
		risks.More = "and " + plural(s.MoreRisks, "more notice")
	}
	c.Answers = append(c.Answers, risks, answer{Question: display.QuestionToDo, Lines: sentences(display.Sentence{Text: s.ToDo})})
	for i := range c.Answers {
		if c.Answers[i].Places == nil {
			c.Answers[i].Places = []wording{}
		}
	}
	for _, n := range slices.Concat(r.Notes, about.Notes) {
		if n.Label == display.NoteCandidate {
			c.Digest = n.Text
			continue
		}
		out := note{Label: n.Label, Tools: []string{}, Text: n.Text}
		for _, name := range n.Tools {
			out.Tools = append(out.Tools, display.Clean(name))
		}
		if n.Detail {
			c.Later = append(c.Later, out)
		} else {
			c.Notes = append(c.Notes, out)
		}
	}
	if !r.First {
		// The button goes to the first card, so what is marked comes first.
		slices.SortStableFunc(c.Cards, func(a, b display.Card) int { return place(a) - place(b) })
	}
	count := 0
	for _, card := range c.Cards {
		// How it starts has a card also if it is the same.
		if card.State != "" || len(card.Tools) > 0 {
			count += max(len(card.Tools), 1)
		}
	}
	c.All = "all " + plural(count, "change")
	if count == 1 {
		c.All = "the change"
	}
	if r.First || count == 0 {
		c.All = "the whole list"
	}

	c.Yes, c.No, c.Show = "Approve "+plural(count, "change"), "Do not approve", "Show the "+plural(count, "change")
	switch {
	case len(c.Cards)+len(c.Later) == 0 && c.Digest == "":
		c.Show = ""
	case s.Level == display.LevelHigh:
		c.Show = "Show the marked text"
	case r.First && r.Counts.Added == 1:
		c.Show = "Show the tool"
	case r.First && r.Counts.Added > 1:
		c.Show = "Show the " + plural(r.Counts.Added, "tool")
	case r.First || s.Nothing:
		c.Show = "Show the details"
	case s.Level == display.LevelLook:
		c.Show = "Show the marked parts"
	case count == 1:
		c.Show = "Show the change"
	}
	if r.First || about.Command == GuardSeen || s.Nothing {
		c.Yes = "Approve"
	}
	switch about.Command {
	case GuardOn:
		if r.First {
			c.Yes = "Approve and protect"
			if !c.NeedsName {
				c.No = "Do not protect it"
			}
		}
	case GuardReview, GuardSeen:
		c.No = "Not now"
	}
	if slices.ContainsFunc(r.Items, display.Item.Frozen) {
		c.No = "Keep it frozen"
	}
	if about.Command == GuardPassed {
		c.Label, c.NeedsName = "Checked by an AI, not by you", false
		c.Yes, c.No, c.Off = "Approve", "Leave it on", "Turn off"
		if about.Old {
			c.Off = "Use the old one"
		}
		if count > 1 {
			c.No = "Leave them on"
		}
		c.Main = "no"
		return c
	}
	switch {
	case c.NeedsName:
		c.Yes, c.Main = "Approve…", "no"
	case s.Level == display.LevelLook && !r.First:
		c.Main = "show"
	default:
		c.Main = "yes"
	}
	return c
}

// place is lower for a card that matters more.
func place(c display.Card) int {
	switch {
	case c.High:
		return 0
	case c.Look:
		return 1
	}
	return 2
}

func plural(n int, one string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %ss", n, one)
}
