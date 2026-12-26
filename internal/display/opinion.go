package display

// What the AI check said about the texts of a review. It can raise the level of
// an item. It never lowers one, and never takes the place of what the rules
// found.

import (
	"fmt"
	"slices"
	"strings"

	"github.com/alx-chuong/mcpstet/internal/reviewer"
)

// noCheck starts the line that says why a text has no opinion.
const noCheck = "No AI check: "

// Opinion is what the AI check said about the item, or nil.
func (it Item) Opinion() *reviewer.Answer { return it.opinion }

// raised reports whether the AI check asks a person to look.
func (it Item) raised() bool { return it.opinion != nil && it.opinion.Raises() }

// opinionSays is the fixed sentence about the item alone.
func (it Item) opinionSays() string {
	return it.sentence(it.Title == TitleInstructions, 1)
}

// sentence is the fixed sentence of the item's answer, about this many tools or
// about the instructions.
func (it Item) sentence(instructions bool, tools int) string {
	says := it.opinion.Sentence(instructions, tools)
	if it.decides {
		says = "The AI check says: " + strings.TrimPrefix(says, "AI opinion: ")
	}
	return says
}

// key names an item that the AI check can read, or is false.
func (it Item) key() (reviewer.Key, bool) {
	switch {
	case it.source.after == nil:
		return reviewer.Key{}, false
	case it.Title == TitleInstructions:
		return reviewer.Key{Instructions: true}, true
	case it.Title == "" && it.Via == "":
		return reviewer.Key{Name: it.Names[0]}, true
	}
	return reviewer.Key{}, false
}

// Opinions are the lines of a review about the AI check.
func (r Review) Opinions() []Sentence {
	lines, _ := r.opinions()
	return lines
}

// opinions are the lines of a summary about the AI check: what it warns of,
// each sentence once, or else that all of it is about its own use.
func (r Review) opinions() (lines []Sentence, more int) {
	var own []Item
	quiet := true
	for _, it := range r.Items {
		if _, read := it.key(); !read {
			// Where it did not read a text of the server, nothing says that all
			// of it is fine.
			if it.source.after != nil {
				quiet = false
			}
			continue
		}
		switch {
		case it.opinion == nil:
			quiet = false
		case !it.raised():
			own = append(own, it)
		default:
			quiet = false
			says := it.opinionSays()
			k := slices.IndexFunc(lines, func(s Sentence) bool { return s.Count == 0 && s.Text == says })
			if k < 0 {
				k = len(lines)
				lines = append(lines, Sentence{Text: says, Level: LevelLook})
			}
			if it.Title == "" {
				lines[k].Names = append(lines[k].Names, it.Names[0])
			}
		}
	}
	for i := range lines {
		if names := lines[i].Names; len(names) > 0 {
			lines[i].Names = nil
			lines[i].Text += ": "
			lines[i].list(names)
		}
	}
	if len(lines) > maxRisks {
		lines, more = lines[:maxRisks], len(lines)-maxRisks
	}
	// That some texts are fine says little where another is warned about, or
	// was not read.
	if quiet && len(own) > 0 {
		tools := 0
		for _, it := range own {
			if it.Title == "" {
				tools++
			}
		}
		says := own[0].sentence(tools == 0, tools)
		lines = append(lines, Sentence{Text: says, Level: LevelNone})
	}
	if r.NoOpinion != "" {
		lines = append(lines, Sentence{Text: noCheck + r.NoOpinion})
	}
	return lines, more
}

// printOpinion prints the opinion about an item, with the pieces that it
// quoted.
func (it Item) printOpinion(p printer) {
	if it.opinion == nil {
		return
	}
	fmt.Fprintf(p, "  %s\n", it.opinionSays())
	for _, q := range it.opinion.Quotes {
		p.lines("   ", "", quoteLines(q, p.wrap))
	}
}
