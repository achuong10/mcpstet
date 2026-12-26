package display

import (
	"cmp"
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"

	"github.com/alx-chuong/mcpstet/internal/ability"
)

// Level says how much a review needs a person. No level says that a change is
// harmless, because no rule can know that.
type Level string

const (
	// LevelHigh is for something frozen, or with a finding that would freeze it.
	LevelHigh Level = "high"
	// LevelLook is for something to look at before approving.
	LevelLook Level = "look"
	LevelNone Level = ""
)

// Title is how a reader sees the level.
func (l Level) Title() string {
	switch l {
	case LevelHigh:
		return "Needs you"
	case LevelLook:
		return "Worth a look"
	}
	return "Nothing unusual found"
}

// above is higher for a level that matters more.
func (l Level) above() int {
	return slices.Index([]Level{LevelNone, LevelLook, LevelHigh}, l)
}

// Sentence is fixed text with a %q for each of Names, and no other %.
type Sentence struct {
	Text string
	// Names are of tools and inputs. They are untrusted and not escaped.
	Names []string
	Level Level
	// Count is how many changes it stands for, or 0 if it counts nothing.
	Count int
	// stays means that no other line takes its place.
	stays bool
	// words counts the new words that it stands for, and gone those that went.
	// The text says both.
	words, gone int
}

// Summary is what a review says before its details. The commands add what
// [Review.Summary] leaves empty, because it depends on them.
type Summary struct {
	Level Level
	// Title comes after the name of the server.
	Title string
	// Version says which version the server says it has, or is "".
	Version string
	Lead    Sentence
	// Can is what the server can newly do, and More counts the changes that it
	// leaves out.
	Can  []Sentence
	More int
	// Words are the words that are new or went in what changed, if they are
	// few. MoreWords and MoreGone count those of the changes in More, if Words
	// does not show them.
	Words               []NewWords
	MoreWords, MoreGone int
	// Risks are what the rules found, or that they found nothing, and MoreRisks
	// counts what it leaves out. A high finding is never left out.
	Risks     []Sentence
	MoreRisks int
	ToDo      string
	// Nothing means that no change is there.
	Nothing bool
}

const (
	// maxCan and maxRisks are how many lines answer one question.
	maxCan   = 3
	maxRisks = 3
	// maxListed is how many names a line has.
	maxListed = 3
)

// Summary answers in a few lines what is new and what the rules found in it.
// Every change is in one of its lines or counted in More. More never has a
// change that a danger in another tool could push out of sight.
func (r Review) Summary() Summary {
	s := Summary{Version: r.version()}
	for _, it := range r.Items {
		if l := it.Level(); l.above() > s.Level.above() {
			s.Level = l
		}
	}
	if r.First {
		s.Can = r.offers()
	} else {
		s.Words = r.newWords()
		// A line gives the number of its words if nothing shows them.
		s.Can = joined(r.facts(s.Words == nil))
		if len(s.Can) > maxCan {
			rest := s.Can[maxCan:]
			s.Can = s.Can[:maxCan:maxCan]
			for _, left := range rest {
				if left.stays {
					s.Can = append(s.Can, left)
				} else {
					s.More += left.Count
					s.MoreWords += left.words
					s.MoreGone += left.gone
				}
			}
		}
		if len(s.Can) == 0 {
			s.Can, s.Nothing = []Sentence{{Text: "Nothing new"}}, true
		}
	}
	s.Risks, s.MoreRisks = r.risks()
	return s
}

// version is the line about the server's version. It only says what the server
// says, so it never changes the level.
func (r Review) version() string {
	switch {
	case r.Version == "":
		return ""
	case r.Approved == "":
		return "The server says version " + r.Version + "."
	case r.Approved == r.Version:
		return "The server still says version " + r.Version + "."
	}
	return "The server says version " + r.Version + ". You approved " + r.Approved + "."
}

// Level is how much one item needs a person.
func (it Item) Level() Level {
	switch {
	case it.High():
		return LevelHigh
	case len(it.Findings) > 0, it.claims == ability.MayDelete, it.saysDeleting(), it.named && !it.first,
		it.Title == TitleInstructions && it.State == "new", it.Title == TitleStart && it.State != "",
		it.hidden > 0, it.refs > 0, it.raised():
		return LevelLook
	}
	for l := range it.every() {
		if l.Kind == ability.AcceptsMore || l.Kind == ability.Unclear {
			return LevelLook
		}
	}
	return LevelNone
}

// subject is what a fact is about. A lower one matters more.
type subject int

const (
	aboutStart subject = iota
	aboutDeleting
	aboutNowDeleting
	aboutNamedDeleting
	aboutReading
	aboutKeeping
	aboutRepeating
	aboutOutside
	aboutNewInstructions
	aboutInstructions
	aboutNoInstructions
	aboutMissingInstructions
	aboutRequiredInput
	aboutOptionalInput
	aboutMustSend
	aboutNoHint
	aboutMore
	aboutUnclear
	aboutWording
	aboutAdding
	aboutOnlyReading
	aboutLess
	aboutGone
	aboutOther
)

// words of a subject. They start a line. If they end in "in", they go on with
// the tools and then with the inputs. If they end in a colon, with the tools.
// Else they are all of it.
var subjects = map[subject]struct{ one, many string }{
	aboutStart:               {"It starts in another way", ""},
	aboutDeleting:            {"New tool that says it can delete or overwrite:", "%d new tools that say they can delete or overwrite:"},
	aboutNowDeleting:         {"Now says it can delete or overwrite:", "%d tools now say they can delete or overwrite:"},
	aboutNamedDeleting:       {"New tool, named for deleting:", "%d new tools, named for deleting:"},
	aboutReading:             {"No longer says it only reads:", "%d tools no longer say they only read:"},
	aboutKeeping:             {"No longer says that it deletes nothing:", "%d tools no longer say that they delete nothing:"},
	aboutRepeating:           {"No longer says that repeating it is harmless:", "%d tools no longer say that repeating them is harmless:"},
	aboutOutside:             {"No longer says that it stays away from outside systems:", "%d tools no longer say that they stay away from outside systems:"},
	aboutNewInstructions:     {"New instructions for your AI", ""},
	aboutInstructions:        {"Other instructions for your AI", ""},
	aboutNoInstructions:      {"No more instructions for your AI", ""},
	aboutMissingInstructions: {"The export does not have the instructions for your AI", ""},
	aboutRequiredInput:       {"New required input in", "New required inputs in"},
	aboutOptionalInput:       {"New optional input in", "New optional inputs in"},
	aboutMustSend:            {"Newly required input in", "Newly required inputs in"},
	aboutNoHint:              {"New tool, unclear if it can delete:", "%d new tools, unclear if they can delete:"},
	aboutMore:                {"Accepts more in", "Accepts more in"},
	aboutUnclear:             {"Other input rules in", "Other input rules in"},
	aboutWording:             {"New wording in", "New wording in"},
	aboutAdding:              {"New tool that says it only adds:", "%d new tools that say they only add:"},
	aboutOnlyReading:         {"New tool that says it only reads:", "%d new tools that say they only read:"},
	aboutLess:                {"Accepts less in", "Accepts less in"},
	aboutGone:                {"Removed tool:", "%d removed tools:"},
	aboutOther:               {"Other changes in", "Other changes in"},
}

// fact is one change of one item.
type fact struct {
	subject
	item int
	// first means that its item is what makes the review need a person.
	first bool
	// tool and input are untrusted, or "".
	tool, input string
	// note is fixed text after the input.
	note string
	// words counts the new words of the change, and gone those that went, if
	// the line is to say so.
	words, gone int
}

var weakerHints = map[string]subject{
	"no longer says it only reads":                           aboutReading,
	"no longer says that it deletes nothing":                 aboutKeeping,
	"no longer says that repeating it is harmless":           aboutRepeating,
	"no longer says that it stays away from outside systems": aboutOutside,
}

// facts lists every change, and the same one of an item once. Only how a server
// starts has none, if it starts as before. With counted, a fact has the numbers
// of its words that are new and that went.
func (r Review) facts(counted bool) []fact {
	var out []fact
	seen := map[fact]int{}
	for i, it := range r.Items {
		f := fact{item: i, first: it.Level() == LevelHigh}
		words, gone := 0, 0
		add := func(about subject, input, note string) {
			f.subject, f.input, f.note = about, input, note
			// A new wording can have one line for what came and one for what
			// went. It is still one change.
			at, ok := seen[f]
			if !ok {
				at = len(out)
				seen[f] = at
				out = append(out, f)
			}
			if counted && it.changed() {
				out[at].words += words
				out[at].gone += gone
			}
		}
		switch {
		case it.Title == TitleStart:
			if it.State != "" {
				add(aboutStart, "", "")
			}
			continue
		case it.Title == TitleInstructions:
			for l := range it.every() {
				words += l.Words
				gone += l.Gone
			}
			switch it.State {
			case "new":
				add(aboutNewInstructions, "", "")
			case "changed":
				add(aboutInstructions, "", "")
			case "removed":
				add(aboutNoInstructions, "", "")
			default:
				add(aboutMissingInstructions, "", "")
			}
			continue
		case it.Title == TitleGone:
			for _, name := range it.Names {
				f.tool = name
				add(aboutGone, "", "")
			}
			continue
		}
		f.tool = it.Names[0]
		switch it.claims {
		case ability.MayDelete:
			add(aboutDeleting, "", "")
			continue
		case ability.NotRuledOut:
			if it.named {
				add(aboutNamedDeleting, "", "")
			} else {
				add(aboutNoHint, "", "")
			}
			continue
		case ability.OnlyAdds:
			add(aboutAdding, "", "")
			continue
		case ability.OnlyReads:
			add(aboutOnlyReading, "", "")
			continue
		}
		deleting := it.saysDeleting()
		for l := range it.every() {
			input := ""
			if len(l.Names) > 0 {
				input = l.Names[0]
			}
			words, gone = l.Words, l.Gone
			switch l.Kind {
			case ability.WeakerHint:
				about, ok := weakerHints[l.What]
				if !ok {
					about = aboutOther
				}
				add(about, "", "")
			case ability.Text:
				add(aboutWording, "", "")
			case ability.NewInput:
				note, required := inputNote(l.What)
				if required {
					add(aboutRequiredInput, input, note)
				} else {
					add(aboutOptionalInput, input, note)
				}
			case ability.MustSend:
				add(aboutMustSend, input, "")
			case ability.AcceptsMore:
				add(aboutMore, input, "")
			case ability.Unclear:
				add(aboutUnclear, inputAt(l), "")
			case ability.AcceptsLess:
				add(aboutLess, input, "")
			default:
				if deleting && slices.ContainsFunc(l.Paths, func(p jsontext.Pointer) bool { return p == "/annotations" || p == "/annotations/destructiveHint" }) {
					add(aboutNowDeleting, "", "")
				} else {
					add(aboutOther, "", "")
				}
			}
		}
		if len(it.Lines) == 0 {
			// Something differs, or it would not be an item.
			add(aboutOther, "", "")
		}
	}
	return out
}

// inputNote reads what a line says about a new input, such as "string or null,
// optional".
func inputNote(what string) (note string, required bool) {
	kind, ok := strings.CutPrefix(what, "new input %q, ")
	if !ok {
		return "", false
	}
	kind, required = strings.CutSuffix(kind, ", required")
	kind = strings.TrimSuffix(kind, ", optional")
	var types []string
	for t := range strings.SplitSeq(kind, " or ") {
		if t == "null" {
			continue
		}
		plain := plainWord(t)
		if plain == "" {
			return "", required
		}
		types = append(types, plain)
	}
	if types == nil {
		return "", required
	}
	return " (" + strings.Join(types, " or ") + ")", required
}

// inputAt is the input whose rules a line is about, or "".
func inputAt(l ability.Line) string {
	if len(l.Paths) == 0 {
		return ""
	}
	name, next := "", false
	for token := range l.Paths[0].Tokens() {
		switch {
		case next:
			name, next = token, false
		case token == "properties":
			next = true
		}
	}
	return name
}

// joined puts the same facts into one line each. Facts about an input are
// joined over all tools with the same one, or else within their tool.
func joined(facts []fact) []Sentence {
	slices.SortStableFunc(facts, func(a, b fact) int {
		return cmp.Or(boolRank(b.first)-boolRank(a.first), cmp.Compare(a.subject, b.subject))
	})
	type key struct {
		subject
		first       bool
		item        int
		input, note string
	}
	same := func(f fact) key { return key{f.subject, f.first, -1, f.input, f.note} }
	items := map[key]map[int]bool{}
	for _, f := range facts {
		k := same(f)
		if items[k] == nil {
			items[k] = map[int]bool{}
		}
		items[k][f.item] = true
	}
	var order []key
	lines := map[key][]fact{}
	for _, f := range facts {
		k := same(f)
		if f.input != "" && len(items[k]) == 1 {
			k = key{f.subject, f.first, f.item, "", ""}
		}
		if lines[k] == nil {
			order = append(order, k)
		}
		lines[k] = append(lines[k], f)
	}
	var out []Sentence
	for _, k := range order {
		out = append(out, k.subject.line(lines[k]))
	}
	return out
}

// line writes facts that have the same tool or the same input.
func (s subject) line(facts []fact) Sentence {
	words := subjects[s]
	out := Sentence{Count: len(facts)}
	switch s {
	case aboutStart, aboutDeleting, aboutNowDeleting, aboutNamedDeleting, aboutNewInstructions:
		out.stays = true
	}
	var tools, inputs []string
	seen, known := map[int]bool{}, map[string]bool{}
	for _, f := range facts {
		out.words += f.words
		out.gone += f.gone
		if s == aboutGone || !seen[f.item] {
			tools = append(tools, f.tool)
			seen[f.item] = true
		}
		if f.input != "" && !known[f.input] {
			known[f.input] = true
			inputs = append(inputs, f.input)
		}
	}
	switch {
	case strings.HasSuffix(words.one, ":"):
		out.Text = words.one + " "
		if len(tools) > 1 {
			out.Text = fmt.Sprintf(words.many, len(tools)) + " "
		}
		out.list(tools)
	case !strings.HasSuffix(words.one, " in"):
		out.Text = words.one
	case len(tools) == 1:
		out.Text = words.one + " %q"
		if len(inputs) > 1 {
			out.Text = words.many + " %q"
		}
		out.Names = tools
		if len(inputs) > 0 {
			out.Text += ": "
			out.list(inputs)
		}
		if len(inputs) == 1 {
			out.Text += facts[0].note
		}
	default:
		out.Text = fmt.Sprintf("%s %d tools: ", words.one, len(tools))
		if len(inputs) > 0 {
			out.list(inputs) // the same one in all
			out.Text += facts[0].note
		} else {
			out.list(tools)
		}
	}
	if n := wordCount(out.words, out.gone); n != "" {
		out.Text += ", " + n
	}
	return out
}

// list adds the first names and counts the others. One more name is not longer
// than counting it.
func (s *Sentence) list(names []string) {
	shown := names
	if len(names) > maxListed+1 {
		shown = names[:maxListed]
	}
	s.Text += strings.TrimPrefix(strings.Repeat(", %q", len(shown)), ", ")
	s.Names = append(slices.Clone(s.Names), shown...)
	if left := len(names) - len(shown); left > 0 {
		s.Text += fmt.Sprintf(" and %d more", left)
	}
}

// offers says what the tools of a first review say about themselves. All of
// them are counted, so nothing is left out.
func (r Review) offers() []Sentence {
	var out []Sentence
	for _, group := range []struct {
		kind      ability.Kind
		one, many string
	}{
		{ability.MayDelete, "1 says it can delete or overwrite", "%d say they can delete or overwrite"},
		{ability.OnlyAdds, "1 says it only adds", "%d say they only add"},
		{ability.OnlyReads, "1 says it only reads", "%d say they only read"},
		{ability.NotRuledOut, "1 does not say", "%d do not say"},
	} {
		// named are the ones whose name says that they delete, against what
		// they say or without a word from them.
		var high, named, others []string
		for _, it := range r.Items {
			switch {
			case it.claims != group.kind:
			case it.High():
				high = append(high, it.Names[0])
			case it.named, slices.ContainsFunc(it.Findings, func(f Finding) bool { return f.Rule == ruleReadsName || f.Rule == ruleAddsName }):
				named = append(named, it.Names[0])
			default:
				others = append(others, it.Names[0])
			}
		}
		n := len(high) + len(named) + len(others)
		if n == 0 {
			continue
		}
		s := Sentence{Text: group.one, Count: n}
		if n > 1 {
			s.Text = fmt.Sprintf(group.many, n)
		}
		if group.kind == ability.NotRuledOut && len(out) == 0 {
			// Nothing before it says what they do not say.
			s.Text += map[bool]string{true: " whether it can delete", false: " whether they can delete"}[n == 1]
		}
		switch {
		case group.kind == ability.NotRuledOut && len(named) > 0:
			// The risks name the high ones.
			switch k := len(named); {
			case n == 1:
				s.Text += ", and is named for deleting: "
			case k == n:
				s.Text += ", and are named for deleting: "
			case k == 1:
				s.Text += ", 1 of them is named for deleting: "
			default:
				s.Text += fmt.Sprintf(", %d of them are named for deleting: ", k)
			}
			s.list(named)
		case group.kind == ability.MayDelete || len(high)+len(named) > 0:
			s.Text += ": "
			s.list(slices.Concat(high, named, others))
		}
		out = append(out, s)
	}
	if out == nil {
		out = append(out, Sentence{Text: "It offers no tools"})
	}
	if slices.ContainsFunc(r.Items, func(it Item) bool { return it.Title == TitleInstructions }) {
		out = append(out, Sentence{Text: "It gives your AI instructions", Count: 1})
	}
	return out
}

// noneFound does not say that nothing is wrong, since the rules only know some
// wordings.
const noneFound = "No known risky wording. MCPstet checks what tools say, not what they do."

// NotChecked follows the names of what is not in English.
const NotChecked = "The rules know English only, so nothing checked this text."

// risks joins what the rules found, each meaning once, the high ones first.
func (r Review) risks() (lines []Sentence, more int) {
	type risk struct {
		what         string
		level        Level
		rank         int
		tools        []string
		instructions bool
	}
	var all []*risk
	wording := false
	unchecked := "" // what the notice about another language says
	for _, it := range r.Items {
		seen := map[string]bool{}
		add := func(what string, level Level, rank int) {
			if seen[what] {
				return
			}
			seen[what] = true
			k := slices.IndexFunc(all, func(x *risk) bool { return x.what == what && x.level == level })
			if k < 0 {
				k = len(all)
				all = append(all, &risk{what: what, level: level, rank: rank})
			}
			switch it.Title {
			case "":
				all[k].tools = append(all[k].tools, it.Names[0])
			case TitleInstructions:
				all[k].instructions = true
			}
		}
		for _, f := range it.Findings {
			level := LevelLook
			if f.High {
				level = LevelHigh
			}
			if f.Rule == ruleNotEnglish {
				unchecked = sentence(f.What)
			}
			add(sentence(f.What), level, f.rank())
			wording = wording || f.Rule != rulePermissionHint && f.Rule != ruleLoadsTools && it.Title != TitleStart
		}
		if it.hidden > 0 && !slices.ContainsFunc(it.Findings, func(f Finding) bool { return f.Rule == ruleHiddenText }) {
			add(noteHidden, LevelLook, rankLast)
		}
		if it.refs > 0 {
			add("Some input rules are at another address", LevelLook, rankLast)
		}
	}
	slices.SortStableFunc(all, func(a, b *risk) int {
		return cmp.Or(b.level.above()-a.level.above(), a.rank-b.rank)
	})
	for _, x := range all {
		if len(lines) >= maxRisks && x.level != LevelHigh {
			more++
			continue
		}
		s := Sentence{Text: x.what, Level: x.level}
		if x.instructions {
			s.Text += ": its instructions"
		}
		if len(x.tools) > 0 {
			s.Text += map[bool]string{true: " and ", false: ": "}[x.instructions]
			s.list(x.tools)
		}
		if x.what == unchecked {
			s.Text += ". " + NotChecked
		}
		lines = append(lines, s)
	}
	if !wording {
		lines = append(lines, Sentence{Text: noneFound})
	}
	said, unsaid := r.opinions()
	return append(lines, said...), more + unsaid
}

// Plain is the sentence on one line for a terminal. Its names are in quotes,
// which a name cannot close.
func (s Sentence) Plain() string {
	names := make([]any, len(s.Names))
	for i, name := range s.Names {
		names[i] = Quote(cutName(name))
	}
	return fmt.Sprintf(strings.ReplaceAll(s.Text, "%q", "%s"), names...)
}

// cutName cuts a name that is too long to be shown in a sentence.
func cutName(name string) string {
	if short := []rune(name); len(short) > maxNameRunes {
		return string(short[:maxNameRunes]) + "…"
	}
	return name
}

// Shown returns the names as a page shows them, not longer than in an
// overview.
func (s Sentence) Shown() []string {
	out := make([]string, len(s.Names))
	for i, name := range s.Names {
		out[i] = Line(cutName(name))
	}
	return out
}

// labelWidth is where the answers of a summary start.
const labelWidth = 23

// Opening is the first screen of a review: its summary. All rows fit the width.
func (r Review) Opening(s Summary, width int) []byte {
	width = clampWidth(width, maxWidth)
	blank := []line{{}}
	title := newFlow(width, 0)
	title.put(r.Server+":", 0)
	title.words(s.Title, 1)
	blocks := [][]line{styled(styleBold, title.done())}
	for _, under := range []Sentence{{Text: s.Version}, s.Lead} {
		if under.Text == "" {
			continue
		}
		f := newFlow(width, 0)
		// Never a name at the start of a row.
		f.indent = 2
		f.start()
		f.fill(under.Text, under.Names, 0)
		blocks = append(blocks, styled("", f.done()))
	}
	blocks = append(blocks, blank)
	// quotes has text of the server to put after a line, in quotes.
	quotes := map[int]string{}
	answer := func(label string, lines []Sentence) {
		indent := labelWidth
		if width < minWidth {
			blocks = append(blocks, []line{{text: label}})
			indent, label = itemIndent, ""
		}
		for i, s := range lines {
			f := newFlow(width, indent)
			start := ""
			if i == 0 {
				start = label
			}
			f.row.WriteString(fmt.Sprintf("%-*s", indent, start))
			f.used, f.blank = indent, indent
			style := map[Level]string{LevelHigh: styleRed, LevelLook: styleYellow}[s.Level]
			if s.Level == LevelHigh {
				f.words(startDanger, 0)
			}
			f.fill(s.Text, s.Names, 1)
			if text, ok := quotes[i]; ok {
				f.quoteRows(text, 0, maxWordRows, 1)
			}
			blocks = append(blocks, styled(style, f.done()))
		}
	}
	can := slices.Clone(s.Can)
	if rest := s.Rest(); rest != "" {
		can = append(can, Sentence{Text: rest})
	}
	answer(s.Question(r.First), can)
	var words []Sentence
	for _, w := range s.Words {
		// A terminal cannot cross words out, so it names them.
		switch {
		case w.added != "":
			quotes[len(words)] = w.added
			words = append(words, Sentence{Text: w.Label.Text + ":", Names: w.Label.Names})
			if w.removed != "" {
				quotes[len(words)] = w.removed
				words = append(words, Sentence{Text: "removed there:"})
			}
		case w.removed != "":
			quotes[len(words)] = w.removed
			words = append(words, Sentence{Text: w.Label.Text + ", removed:", Names: w.Label.Names})
		default:
			words = append(words, w.Label)
		}
	}
	if len(words) > 0 {
		answer(s.QuestionWords(), words)
	}
	clear(quotes)
	risks := slices.Clone(s.Risks)
	if s.MoreRisks > 0 {
		risks = append(risks, Sentence{Text: "and " + plural(s.MoreRisks, "more notice")})
	}
	answer(QuestionRisk, risks)
	if s.ToDo == ToDoLook {
		// Nothing is marked in the terminal.
		s.ToDo = "Look at the changes first."
	}
	answer(QuestionToDo, []Sentence{{Text: s.ToDo}})
	for i, n := range slices.DeleteFunc(slices.Clone(r.Notes), func(n Note) bool { return n.Detail }) {
		if i == 0 {
			blocks = append(blocks, blank)
		}
		blocks = append(blocks, n.rows(width))
	}
	help := newFlow(width, 0)
	what := "the changes"
	if r.First {
		what = "the tools"
	}
	help.words("Press Enter to see "+what+", q to stop.", 0)
	blocks = append(blocks, blank, styled(styleDim, help.done()))
	return r.join(blocks...)
}

// The questions that a summary answers.
const (
	QuestionRisk = "Is it risky"
	QuestionToDo = "What to do"
)

// What to do if something is worth a look, and if the new words are shown and
// nothing else is known about them.
const (
	ToDoLook  = "Look at the marked parts first."
	ToDoWords = "Approve it if these words are fine for your AI to follow."
)

// maxWordRows is how many rows the new words of one place can take. 25 words
// take 3 or 4. Hidden characters are written as codes and can take more.
const maxWordRows = 8

// Question is what Can answers.
func (s Summary) Question(first bool) string {
	if first {
		return "What it can do"
	}
	return "What it can newly do"
}
