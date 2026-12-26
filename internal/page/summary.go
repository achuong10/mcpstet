package page

import (
	"cmp"
	"fmt"
	"strings"

	"github.com/alx-chuong/mcpstet/internal/display"
)

// parts counts what a review is about.
type parts struct {
	tools int
	// fresh counts the new ones.
	fresh        int
	names        []string // of the tools, untrusted
	instructions bool
}

func (p parts) some() bool { return p.tools > 0 || p.instructions }

func (p *parts) add(it display.Item) {
	if it.Title == "" {
		p.tools++
		if it.State == "new" {
			p.fresh++
		}
		p.names = append(p.names, it.Names[0])
	} else {
		p.instructions = true
	}
}

// are writes the parts with "is" or "are" after them.
func (p parts) are() string {
	switch {
	case p.tools == 0:
		return "its instructions are"
	case p.instructions:
		return plural(p.tools, "tool") + " and its instructions are"
	case p.tools == 1:
		return "1 tool is"
	}
	return plural(p.tools, "tool") + " are"
}

// Summary adds to the summary of a review what depends on the command: the
// title, what happens to the tools until the decision, and what to do.
func (a About) Summary(r display.Review) display.Summary {
	s := r.Summary()
	var frozen, high parts
	instructions := false
	for _, it := range r.Items {
		if it.Frozen() {
			frozen.add(it)
		}
		if it.High() {
			high.add(it)
		}
		instructions = instructions || it.Title == display.TitleInstructions
	}

	switch changed := counted(r); {
	case frozen.some():
		s.Title = frozen.are() + " frozen until you decide"
	case s.Nothing:
		s.Title = "nothing changed since you approved it"
	case high.some():
		may := strings.TrimSuffix(strings.TrimSuffix(high.are(), " is"), " are")
		if high.tools > 0 && !high.instructions && changed != "" {
			may = fmt.Sprint(high.tools)
		}
		s.Title = may + " may be dangerous"
		if changed != "" {
			s.Title = changed + ", and " + s.Title
		}
	case changed != "":
		s.Title = changed
	case instructions:
		s.Title = "its instructions changed"
	default:
		s.Title = "it starts in another way"
	}

	s.Lead = a.lead(r, frozen)

	switch {
	case a.Command == GuardPassed && s.Level != display.LevelNone:
		s.ToDo = "Turn it off if you are not sure."
	case a.Command == GuardPassed && a.Old:
		s.ToDo = "Nothing. Use the old one if you do not want the new one."
	case a.Command == GuardPassed:
		s.ToDo = "Nothing. Turn it off if you do not want it."
	case frozen.some():
		s.ToDo = "If you did not expect this, keep it frozen. The other tools keep working."
	case s.Level == display.LevelHigh:
		s.ToDo = "If you did not expect this, do not approve it."
	case r.First:
		s.ToDo = "Approve it if you trust who makes this server."
	case s.Nothing:
		s.ToDo = "Approve it to keep it protected."
	case s.Level == display.LevelLook:
		s.ToDo = display.ToDoLook
	case s.Adds():
		// No rule can read them, so the reader does. Words that only went are
		// nothing that an AI could follow.
		s.ToDo = display.ToDoWords
	default:
		s.ToDo = "Approve it if you expected these changes."
	}
	return s
}

// counted says how many tools a review has, or is "" if only something else
// changed.
func counted(r display.Review) string {
	if r.First {
		return plural(r.Counts.Added, "tool")
	}
	list := func(modified, added, removed int, where string) string {
		var out []string
		add := func(n int, verb, word string) {
			switch {
			case n == 0:
			case len(out) == 0:
				out = append(out, plural(n, "tool")+where+verb+word)
			default:
				out = append(out, fmt.Sprintf("%d %s", n, word))
			}
		}
		add(modified, " ", "changed")
		add(added, are(added), "new")
		add(removed, are(removed), "gone")
		return strings.Join(out, ", ")
	}
	own := list(r.Counts.Modified, r.Counts.Added, r.Counts.Removed, "")
	found := list(r.Results.Modified, r.Results.Added, 0, " in its results")
	if own != "" && found != "" {
		return own + "; " + found
	}
	return cmp.Or(own, found)
}

// are is the verb after a number of tools.
func are(n int) string {
	if n == 1 {
		return " is "
	}
	return " are "
}

const called = "MCPstet started the server once to read them, and called none."

// lead says what the reader's AI can use until the decision.
func (a About) lead(r display.Review, frozen parts) display.Sentence {
	results := r.Results.Added + r.Results.Modified
	var say []string
	var names []string
	switch a.Command {
	case GuardOn:
		switch {
		case r.First:
			say = append(say, "After you approve, your AI gets only these.", called)
		default:
			say = append(say, "MCPstet started the server once to read its tools, and called none.")
		}
	case GuardReview:
		switch {
		case frozen.some():
			switch n := len(frozen.names); {
			case n > 2:
				say = append(say, fmt.Sprintf("%%q, %%q and %s cannot be used.", plural(n-2, "more tool")))
				names = frozen.names[:2]
			case n == 2:
				say = append(say, "%q and %q cannot be used.")
				names = frozen.names
			case n == 1:
				say = append(say, "%q cannot be used.")
				names = frozen.names
			}
			if frozen.instructions {
				say = append(say, "Your AI does not get the new instructions.")
			}
			changed, added := r.Counts.Modified-(frozen.tools-frozen.fresh), r.Counts.Added-frozen.fresh
			switch {
			case changed > 0 && added > 0:
				say = append(say, plural(changed, "more tool")+" changed, and "+fmt.Sprint(added)+are(added)+"new.")
			case changed > 0:
				say = append(say, plural(changed, "more tool")+" changed.")
			case added > 0:
				say = append(say, plural(added, "more tool")+are(added)+"new.")
			}
		case r.Counts.Modified > 0:
			say = append(say, "Your AI still has the old ones.")
		case r.Counts.Added > 0 || results == 0:
			say = append(say, "Your AI does not get this until you approve.")
		}
		if results > 0 {
			say = append(say, "Your AI cannot use the ones in its results until you approve.")
		}
	case GuardPassed:
		say = append(say, "Your AI uses this already. An AI checked it, you did not. It can be fooled.")
	case GuardSeen:
		say = append(say, "Your AI can use them already. MCPstet let them pass when it saw them for the first time.")
	case Snapshot:
		say = append(say, "Every later export is checked against the list that you approve.")
	case Approve:
		say = append(say, "If you approve this list, every later export is checked against it.")
	}
	return display.Sentence{Text: strings.Join(say, " "), Names: names}
}
