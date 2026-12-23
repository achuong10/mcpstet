package page

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/achuong10/mcpstet/internal/display"
)

// Command is what asks for a review.
type Command string

const (
	GuardOn     Command = "guard on"
	GuardReview Command = "guard review"
	// GuardSeen is guard review --seen.
	GuardSeen Command = "guard review --seen"
	Snapshot  Command = "snapshot"
	Approve   Command = "approve"
)

// About is what a review does not know.
type About struct {
	Command Command
	// App uses the server, or is "" if that is not known.
	App string
	// Number of Of servers is this one.
	Number, Of int
	// Frozen means that a change can be dangerous, so what changed may not be
	// used until a person decides.
	Frozen bool
	// Notes are what the terminal says outside of the review.
	Notes []display.Note
}

// content is a review as the page gets it.
type content struct {
	Server string `json:"server"`
	Step   string `json:"step"`
	Title  string `json:"title"`
	Lead   string `json:"lead"`
	Counts string `json:"counts"`
	Notes  []note `json:"notes"`
	// Digest is the one to compare with CI, or "".
	Digest    string                 `json:"digest"`
	Cards     []display.Card         `json:"cards"`
	Questions map[display.Ask]string `json:"questions"`
	// Found has what the rules found, for the bar.
	Found []found `json:"found"`
	// Sum ends the bar.
	Sum string `json:"sum"`
	Yes string `json:"yes"`
	No  string `json:"no"`
	// Unit is what the button counts until everything was on screen.
	Unit      string `json:"unit"`
	NeedsName bool   `json:"needsName"`
	// All is what the typed name approves.
	All string `json:"all"`
}

// note is one of the terminal review. The names of its tools are untrusted.
type note struct {
	Label string   `json:"label"`
	Tools []string `json:"tools"`
	Text  string   `json:"text"`
}

// found names the items with a finding of one level.
type found struct {
	Label string   `json:"label"`
	High  bool     `json:"high"`
	Names []string `json:"names"`
	More  int      `json:"more"`
}

// maxNamed is how many items the bar names.
const maxNamed = 3

// describe puts a review into words. None of them says that something is safe,
// and none says that something is an attack.
func describe(r display.Review, about About) content {
	c := content{
		Server: r.Server, Counts: capital(r.CountText()), Cards: r.Cards(),
		Questions: map[display.Ask]string{
			display.AskText:  display.AskText.Question(),
			display.AskInput: display.AskInput.Question(),
		},
	}
	c.Step = about.App
	if about.Of > 1 {
		c.Step = strings.TrimPrefix(fmt.Sprintf("%s, server %d of %d", about.App, about.Number, about.Of), ", ")
	}
	for _, n := range slices.Concat(r.Notes, about.Notes) {
		if n.Label == display.NoteCandidate {
			c.Digest = n.Text
			continue
		}
		out := note{Label: n.Label, Text: n.Text}
		for _, name := range n.Tools {
			out.Tools = append(out.Tools, display.Clean(name))
		}
		c.Notes = append(c.Notes, out)
	}
	high, notices := found{Label: "May be dangerous", High: true}, found{Label: "Notices"}
	count := 0
	for _, card := range c.Cards {
		count += max(len(card.Tools), 1)
	}
	for _, it := range r.Items {
		switch {
		case it.High():
			high.add(it)
		case len(it.Findings) > 0:
			notices.add(it)
		}
	}
	dangerous := len(high.Names) > 0
	for _, f := range []found{high, notices} {
		if len(f.Names) > 0 {
			c.Found = append(c.Found, f)
		}
	}
	switch {
	case len(r.Items) == 0:
		c.Sum = "Nothing changed."
	case len(c.Found) == 0:
		c.Sum = "No known risky wording. Only you can tell if the " + map[bool]string{true: "tools", false: "changes"}[r.First] + " fit."
	}
	c.NeedsName = dangerous || about.Frozen
	if !r.First {
		c.Unit = "change"
	}
	c.All = "all " + plural(count, "change")
	if count == 1 {
		c.All = "the change"
	}
	if r.First {
		c.All = "the whole list"
	}

	c.Yes, c.No = "Approve "+plural(count, "change"), "Do not approve"
	if len(r.Items) == 0 || about.Command == GuardSeen || r.First {
		c.Yes = "Approve"
	}
	switch about.Command {
	case GuardOn:
		c.Title, c.Lead = r.Server+" changed since you approved it", "MCPstet started this server once to read its tools. It called none of them."
		if r.First {
			c.Title = "Review " + r.Server + " to protect it"
			c.Sum = strings.TrimSpace(c.Sum + " Later changes will wait for you.")
			c.Yes = "Approve and protect"
			if !dangerous {
				c.No = "Do not protect it"
			}
		} else if len(r.Items) == 0 {
			c.Title = r.Server + " did not change since you approved it"
		}
		if dangerous {
			c.Lead = "Something in it may be dangerous. " + c.Lead
		}
	case GuardReview:
		c.Title, c.No = r.Server+" changed", "Not now"
		c.Lead = "Your AI does not get these changes until you approve them. Until then, the tools on its list work as you approved them."
		if r.Results.Modified+r.Results.Added > 0 {
			c.Lead += " The changed ones in its results cannot be used."
		}
		if about.Frozen {
			c.Title, c.No = r.Server+" changed, and MCPstet froze a part of it", "Keep it frozen"
			c.Lead = "A change may be dangerous, so that part cannot be used until you decide. The rest keeps working as you approved it. Nothing below has reached your AI. MCPstet only knows the wording: read it and decide."
		}
	case GuardSeen:
		c.Title, c.No = "Tools in the results of "+r.Server, "Not now"
		c.Lead = "MCPstet saw these tools for the first time in results and let them pass, so your AI can already use them. Approve them if they are fine."
	case Snapshot:
		c.Title = "Review " + r.Server + " to save its tools"
		c.Lead = "Every later export is checked against the list that you approve."
	case Approve:
		c.Title = r.Server + " changed"
		c.Lead = "If you approve this list, every later export is checked against it."
	}
	if c.NeedsName {
		c.Yes = "Approve…"
	}
	return c
}

func (f *found) add(it display.Item) {
	if len(f.Names) == maxNamed {
		f.More++
		return
	}
	name := it.Title
	if name == "" {
		name = display.Clean(it.Names[0])
	}
	f.Names = append(f.Names, name)
}

func plural(n int, one string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %ss", n, one)
}

func capital(s string) string {
	r, size := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[size:]
}
