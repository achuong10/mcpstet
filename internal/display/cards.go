package display

import (
	"encoding/json/jsontext"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/alx-chuong/mcpstet/internal/ability"
	"github.com/alx-chuong/mcpstet/internal/catalog"
	"github.com/alx-chuong/mcpstet/internal/risk"
	"github.com/alx-chuong/mcpstet/internal/words"
)

// source is what an item was made from. Either side can be nil.
type source struct {
	before, after jsontext.Value
	found         []risk.Finding
	start         *Start
}

// Card is one or more items of a review as data, for a page. Its fixed words
// are MCPstet's own. All other texts are untrusted, with hidden characters made
// visible.
type Card struct {
	// Title is MCPstet's own name for the card, or "" if it is about Tools.
	Title string `json:"title"`
	State string `json:"state"`
	// Group is the heading that it shares with others in a first review.
	Group string `json:"group"`
	// High is set for what may be dangerous, Frozen if it cannot be used until
	// a person decides, and Look if it is something else to look at first.
	High     bool      `json:"high"`
	Frozen   bool      `json:"frozen"`
	Look     bool      `json:"look"`
	Tools    []About   `json:"tools"`
	Via      string    `json:"via"`
	Behind   string    `json:"behind"`
	Warnings []Warning `json:"warnings"`
	Parts    []Part    `json:"parts"`
	// Says are fixed sentences about the whole card.
	Says []string `json:"says"`
	// Raw is every value in full, as the terminal shows it.
	Raw string `json:"raw"`
}

// About is what helps to judge a change of a tool, but did not change.
type About struct {
	Name string `json:"name"`
	// Does is the start of its description, if a changed tool kept it.
	Does string `json:"does"`
	// Takes are the inputs that stayed the same.
	Takes []string `json:"takes"`
	// Hint is what the server says about deleting.
	Hint string `json:"hint"`
}

// Warning is what one rule found.
type Warning struct {
	High bool   `json:"high"`
	What string `json:"what"`
	Why  string `json:"why"`
	// Matches are the texts that no part marks.
	Matches []string `json:"matches"`
}

// Ask is the question that a part raises.
type Ask string

const (
	AskText  Ask = "text"
	AskInput Ask = "input"
)

// Question returns the words of a question. It is not an answer, because no
// rule can say that a change is fine.
func (a Ask) Question() string {
	switch a {
	case AskText:
		return "Your AI follows this text like an instruction. Does it ask for more than this tool needs?"
	case AskInput:
		return "Your AI fills this in and the server gets it. Would you give it that?"
	}
	return ""
}

// Part is what differs in one place.
type Part struct {
	Label string `json:"label"`
	// Name is the input or output, or "".
	Name string `json:"name"`
	// Type and Need say what an input takes, such as "text", and whether it is
	// required, if that is new.
	Type   string  `json:"type"`
	Need   string  `json:"need"`
	Values []Value `json:"values"`
	// Says is a fixed sentence about all of its values, or "".
	Says string `json:"says"`
	// Asks are the questions that it raises.
	Asks []Ask `json:"asks"`
}

// Value is a field with what it means.
type Value struct {
	Field
	// Label is a plain name for a keyword, or "".
	Label string `json:"label"`
	// Says is a fixed sentence about what the difference does, or "".
	Says string `json:"says"`
}

// maxDoes is how much of a description helps to know a tool.
const maxDoes = 200

// Cards describes every item as data. Changed tools with the same change share
// a card. The order is that of the items.
func (r Review) Cards() []Card {
	cards := []Card{}
	budget := new(words.Budget)
	for i, it := range r.Items {
		if i > 0 && it.twin > 0 && r.Items[i-1].twin == it.twin {
			last := &cards[len(cards)-1]
			last.Tools = append(last.Tools, it.about())
			continue
		}
		c := it.card(budget)
		if !r.First && it.claims == ability.MayDelete {
			c.Warnings = append(c.Warnings, Warning{What: "Says it can delete or overwrite", Why: "Your AI can use it after you approve.", Matches: []string{}})
		}
		if it.named {
			c.Warnings = append(c.Warnings, Warning{What: "Named for deleting", Why: "The server does not say whether this tool can delete. Its name says that it can.", Matches: []string{}})
		}
		cards = append(cards, c)
	}
	return cards
}

func (it Item) card(budget *words.Budget) Card {
	c := Card{State: it.State, High: it.Level() == LevelHigh, Frozen: it.frozen, Look: it.Level() == LevelLook, Via: Clean(it.Via), Behind: Clean(it.Behind), Group: groupTitle(it.group), Tools: []About{}, Parts: []Part{}, Says: []string{}, Raw: string(it.Full)}
	src := it.source
	var edits []Edit
	switch {
	case src.start != nil:
		c.Title = "How it starts"
		c.Parts, c.Says = src.start.parts()
	case it.Title == TitleInstructions:
		c.Title = "Instructions for your AI"
		var before, after jsontext.Value
		if src.before != nil {
			before = src.before
		}
		if src.after != nil {
			after = src.after
		}
		l := leaf{path: nil, before: before, after: after}
		if before != nil || after != nil {
			edits = []Edit{l.instructions(src.found, budget)}
		}
		if after == nil {
			c.Says = append(c.Says, "Your AI no longer gets this text.")
		}
	case it.Title != "":
		c.Title, c.State = "Removed tools", ""
		for _, name := range it.Names {
			c.Tools = append(c.Tools, About{Name: Clean(name), Takes: []string{}})
		}
		if len(it.Names) == 1 {
			c.Title = "Removed tool"
		}
		c.Says = append(c.Says, "Your AI can no longer use "+map[bool]string{true: "it", false: "them"}[len(it.Names) == 1]+".")
	default:
		c.Tools = append(c.Tools, it.about())
		if src.before == nil {
			edits = WholeTool(src.after, src.found)
		} else {
			edits = Edits(src.before, src.after, src.found, budget)
		}
	}
	if edits != nil {
		c.Parts = it.parts(Join(edits))
	}
	if it.hidden > 0 {
		c.Says = append(c.Says, plural(it.hidden, "hidden character")+" in it. You can read each as a code, such as \\u{200b}.")
	}
	if it.refs > 0 {
		c.Says = append(c.Says, "Some of its rules are at another address, so MCPstet cannot show them.")
	}
	c.Warnings = it.warnings(c.Parts)
	switch {
	case it.raised():
		w := Warning{What: it.opinionSays(), Why: "It can be wrong.", Matches: []string{}}
		for _, q := range it.opinion.Quotes {
			w.Why, w.Matches = "It quoted the words below. It can be wrong.", append(w.Matches, Clean(q))
		}
		c.Warnings = append(c.Warnings, w)
	case it.opinion != nil:
		c.Says = append(c.Says, it.opinionSays()+".")
	}
	return c
}

// instructions compares the instructions, which are one text and no object.
func (l leaf) instructions(found []risk.Finding, budget *words.Budget) Edit {
	e := Edit{Area: "Instructions"}
	f := Field{leaf: l}
	switch {
	case l.before != nil && l.after != nil:
		after := catalog.Text(l.after)
		f.Pieces, f.Rewritten = compared(catalog.Text(l.before), after, l.places(found, after), budget)
	case l.after != nil:
		after := catalog.Text(l.after)
		f.Pieces = marked(Added, after, 0, l.places(found, after))
	default:
		f.Pieces = []Piece{{Op: Removed, Text: Clean(catalog.Text(l.before))}}
	}
	e.Fields = []Field{f}
	return e
}

// NewWords counts the words of an item that the approved version does not have
// in the same place. It counts all values, not only the texts, but no names of
// inputs. A word that only moved a little is not new.
func (it Item) NewWords(budget *words.Budget) int {
	before, after := it.source.before, it.source.after
	if after == nil {
		return 0
	}
	var edits []Edit
	if it.Title == TitleInstructions {
		edits = []Edit{leaf{before: before, after: after}.instructions(nil, budget)}
	} else {
		edits = Edits(before, after, nil, budget)
	}
	count := 0
	for _, e := range edits {
		for _, f := range e.Fields {
			if slices.Equal(f.leaf.path, []string{"name"}) {
				continue
			}
			// A piece can hold words that did not change, because edits that are
			// close together are shown as one.
			gone := map[string]int{}
			for _, p := range f.Pieces {
				for _, word := range strings.Fields(p.Text) {
					switch {
					case p.Op == Removed:
						gone[word]++
					case p.Op == Added && gone[word] > 0:
						gone[word]--
					case p.Op == Added:
						count++
					}
				}
				if p.Op != Removed {
					clear(gone)
				}
			}
		}
	}
	return count
}

func groupTitle(k ability.Kind) string {
	switch k {
	case ability.MayDelete:
		return "Say they can delete or overwrite"
	case ability.NotRuledOut:
		return "Do not say whether they can delete"
	case ability.OnlyAdds:
		return "Say they only add"
	case ability.OnlyReads:
		return "Say they only read"
	}
	return ""
}

// about says what is known of a tool besides its change.
func (it Item) about() About {
	src := it.source
	a := About{Name: Clean(it.Names[0]), Takes: []string{}}
	switch kind, _ := ability.Says(src.after); kind {
	case ability.MayDelete:
		a.Hint = "The server says it can delete or overwrite."
	case ability.OnlyReads:
		a.Hint = "The server says it only reads."
	case ability.OnlyAdds:
		a.Hint = "The server says it only adds things."
	default:
		a.Hint = "The server does not say whether it can delete or change things."
	}
	if src.before == nil {
		return a // All of it is on the card.
	}
	if text := member(src.after, "description"); text != nil && text.Kind() == '"' && string(text) == string(member(src.before, "description")) {
		a.Does = Clean(shortened(catalog.Text(text)))
	}
	old := map[string]string{}
	for _, m := range properties(src.before) {
		old[m.Key] = string(m.Value)
	}
	for _, m := range properties(src.after) {
		if value, ok := old[m.Key]; ok && value == string(m.Value) {
			a.Takes = append(a.Takes, Clean(m.Key))
		}
	}
	return a
}

func member(object jsontext.Value, key string) jsontext.Value {
	if object == nil || object.Kind() != '{' {
		return nil
	}
	for _, m := range catalog.Members(object) {
		if m.Key == key {
			return m.Value
		}
	}
	return nil
}

func properties(definition jsontext.Value) []catalog.Member {
	list := member(member(definition, "inputSchema"), "properties")
	if list == nil || list.Kind() != '{' {
		return nil
	}
	return catalog.Members(list)
}

// shortened cuts a text at the end of a word.
func shortened(s string) string {
	s = strings.TrimSpace(s)
	n := 0
	for i, r := range s {
		if n >= maxDoes && unicode.IsSpace(r) || n >= 2*maxDoes {
			return s[:i] + " …"
		}
		n++
	}
	return s
}

// warnings joins the findings of one rule, the high ones first.
func (it Item) warnings(parts []Part) []Warning {
	list := []Warning{}
	at := map[string]int{}
	for _, f := range it.Findings {
		what := f.What
		if f.Rule == rulePermissionHint {
			for _, l := range it.Lines {
				if l.Kind == ability.WeakerHint && slices.Contains(l.Paths, f.Path) {
					what = l.What
				}
			}
		}
		i, ok := at[what]
		if !ok {
			i = len(list)
			at[what] = i
			list = append(list, Warning{High: f.High, What: sentence(what), Why: risk.Advice(f.Rule), Matches: []string{}})
		}
		if match := Clean(f.Match); match != "" && f.Rule != rulePermissionHint && !isMarked(parts, match, f.High) && !slices.Contains(list[i].Matches, match) {
			list[i].Matches = append(list[i].Matches, match)
		}
	}
	return list
}

// isMarked reports whether the parts show a match in its color already.
func isMarked(parts []Part, match string, high bool) bool {
	for _, p := range parts {
		for _, v := range p.Values {
			var together strings.Builder
			for _, piece := range v.Pieces {
				if piece.Risk == "high" || !high && piece.Risk != "" {
					together.WriteString(piece.Text)
				}
			}
			if strings.Contains(together.String(), match) {
				return true
			}
		}
	}
	return false
}

func sentence(s string) string {
	r, size := utf8.DecodeRuneInString(s)
	if size == 0 {
		return s
	}
	return string(unicode.ToUpper(r)) + s[size:]
}

// parts gives each edit its label, its question, and a sentence for each value.
func (it Item) parts(edits []Edit) []Part {
	whole := it.source.before == nil
	rules := rulesOf(member(it.source.after, "inputSchema"))
	kinds := it.kindsByPath()
	list := make([]Part, 0, len(edits))
	for _, e := range edits {
		p := Part{Label: labelOf(e), Name: e.Name}
		if e.Area == "Input" && (whole || e.Op == Added) {
			p.Need = "optional"
			if rules.require(e) {
				p.Need = "required"
			}
		}
		for _, f := range e.Fields {
			if whole && e.Name == "" && f.Name == "type" && string(f.leaf.after) == `"object"` {
				continue // Every tool has to say this.
			}
			if (whole || e.Op != "") && f.Name == "type" && f.leaf.alone() && plainType(f.leaf.value()) != "" {
				p.Type = plainType(f.leaf.value())
				continue
			}
			v := Value{Field: f, Label: keywordName(f), Says: ""}
			if !whole && e.Op == "" {
				v.Says = kinds.says(e, f)
			} else if e.Area == "Input" && string(f.leaf.value()) == "{}" && f.Name == "" {
				v.Says = "The server does not say what this takes."
			} else if whole && p.Label == labelInputs && f.Name == "additionalProperties" && string(f.leaf.after) == "false" {
				v.Says = "It takes no other inputs."
			}
			p.Values = append(p.Values, v)
			if !newText(f) {
				continue
			}
			if !slices.Contains(p.Asks, AskText) {
				p.Asks = append(p.Asks, AskText)
			}
		}
		if e.Area == "Input" && p.Need != "" || e.Area != "Output" && e.Area != "Whole output" && !whole && slices.ContainsFunc(e.Fields, func(f Field) bool { return f.leaf.has("required") && f.has(Added) }) {
			p.Asks = append(p.Asks, AskInput)
		}
		list = append(list, p)
	}
	list = withoutExplained(list, whole)
	// What a rule marked comes first. The rules of a new tool make sense only
	// after its inputs.
	rank := func(p Part) int {
		switch {
		case p.high():
			return 0
		case whole && p.Label == labelInputs:
			return 2
		}
		return 1
	}
	slices.SortStableFunc(list, func(a, b Part) int { return rank(a) - rank(b) })
	for i := range list {
		list[i].joinSays()
		if list[i].Values == nil {
			list[i].Values = []Value{}
		}
		if list[i].Asks == nil {
			list[i].Asks = []Ask{}
		}
	}
	return list
}

// joinSays says a sentence once if it is about several values.
func (p *Part) joinSays() {
	if len(p.Values) < 2 || slices.ContainsFunc(p.Values, func(v Value) bool { return v.Says != p.Values[0].Says }) {
		return
	}
	p.Says = p.Values[0].Says
	for i := range p.Values {
		p.Values[i].Says = ""
	}
}

func (p Part) high() bool {
	return slices.ContainsFunc(p.Values, func(v Value) bool {
		return slices.ContainsFunc(v.Pieces, func(p Piece) bool { return p.Risk == "high" })
	})
}

// alone reports whether a value is only on one side.
func (l leaf) alone() bool { return l.before == nil || l.after == nil }

// value is the new one, or the old one if it is gone.
func (l leaf) value() jsontext.Value {
	if l.after != nil {
		return l.after
	}
	return l.before
}

// has reports whether an item of the field is added or removed.
func (f Field) has(op string) bool {
	return slices.ContainsFunc(f.Pieces, func(p Piece) bool { return p.Op == op })
}

// has reports whether it is the value of a keyword.
func (l leaf) has(key string) bool { return len(l.path) > 0 && l.path[len(l.path)-1] == key }

// newText reports whether a value has words that a model did not read before.
func newText(f Field) bool {
	if f.leaf.after == nil || f.leaf.after.Kind() != '"' {
		return false
	}
	if len(f.leaf.path) > 0 {
		switch key := f.leaf.path[len(f.leaf.path)-1]; key {
		case "pattern", "$schema", "$ref", "$id":
			return false
		default:
			if !ability.CountsAsText(key, catalog.Text(f.leaf.after)) {
				return false
			}
		}
	}
	return f.leaf.before == nil || f.has(Added)
}

// Labels of the parts about inputs.
const (
	labelInputs  = "Rules for all inputs"
	labelInput   = "Input"
	labelNew     = "New input"
	labelRemoved = "Removed input"
)

func labelOf(e Edit) string {
	state := map[string]string{Added: "New ", Removed: "Removed "}[e.Op]
	switch e.Area {
	case "Description", "Instructions":
		return "Text your AI reads"
	case "Title":
		return "Name that people see"
	case "Annotations":
		return "What the server says about this tool"
	case "All inputs":
		return labelInputs
	case "Whole output":
		return "What the tool sends back"
	case "Input":
		return map[string]string{Added: labelNew, Removed: labelRemoved, "": labelInput}[e.Op]
	case "Output":
		return strings.TrimSpace(sentence(state + "part of what it sends back"))
	}
	return "Other settings: " + Clean(e.Area)
}

// rules are what a schema says about which of its inputs are required. They are
// read once, because a schema can have a hundred thousand inputs.
type rules struct {
	required map[string]bool
	// inside has the rules of each input, under "properties" and its name, and
	// those of the items of a list, under "items" and "".
	inside map[[2]string]rules
}

func rulesOf(schema jsontext.Value) rules {
	r := rules{map[string]bool{}, map[[2]string]rules{}}
	if schema == nil || schema.Kind() != '{' {
		return r
	}
	for _, m := range catalog.Members(schema) {
		switch {
		case m.Key == "required" && m.Value.Kind() == '[':
			for _, v := range catalog.Items(m.Value) {
				if v.Kind() == '"' {
					r.required[catalog.Text(v)] = true
				}
			}
		case m.Key == "properties" && m.Value.Kind() == '{':
			for _, input := range catalog.Members(m.Value) {
				r.inside[[2]string{m.Key, input.Key}] = rulesOf(input.Value)
			}
		case m.Key == "items":
			r.inside[[2]string{m.Key, ""}] = rulesOf(m.Value)
		}
	}
	return r
}

// require reports whether a new input always has to be sent. The rules are
// those of the whole input schema.
func (r rules) require(e Edit) bool {
	if len(e.Fields) == 0 {
		return false
	}
	path := e.Fields[0].leaf.path
	required := false
	for at := 1; at < len(path); {
		// The last input that the path goes through counts.
		if path[at] == "properties" && at+1 < len(path) {
			required = r.required[path[at+1]]
			r = r.inside[[2]string{"properties", path[at+1]}]
			at += 2
		} else if path[at] == "items" {
			r = r.inside[[2]string{"items", ""}]
			at++
		} else {
			break
		}
	}
	return required
}

// withoutExplained leaves out what another part already says: which new inputs
// are required, and what the items of a list are.
func withoutExplained(list []Part, whole bool) []Part {
	type place struct{ name, label string }
	first := map[place]int{}
	for i, p := range list {
		if _, ok := first[place{p.Name, p.Label}]; !ok {
			first[place{p.Name, p.Label}] = i
		}
	}
	find := func(name string, labels ...string) *Part {
		var found *Part
		at := len(list)
		for _, label := range labels {
			if i, ok := first[place{name, label}]; ok && i < at {
				at, found = i, &list[i]
			}
		}
		return found
	}
	// said reports whether the part of an input says all about its place in a
	// list of required ones.
	said := func(p Part, piece Piece) bool {
		name := strings.TrimPrefix(p.Name+"."+strings.Trim(piece.Text, `"`), ".")
		if piece.Op == Removed {
			return find(name, labelRemoved) != nil
		}
		other := find(name, labelInput, labelNew)
		return other != nil && other.Need == "required"
	}
	drop := make([]bool, len(list))
	for i := range list {
		p := &list[i]
		if p.Label == labelInputs || p.Label == labelInput || p.Label == labelNew {
			p.Values = slices.DeleteFunc(p.Values, func(v Value) bool {
				if whole && v.Name == "required" && string(v.leaf.after) == "[]" {
					return true // Each input says that it is optional.
				}
				if whole && v.Name == "properties" && string(v.leaf.after) == "{}" {
					return true // It has no inputs to show.
				}
				return v.Name == "required" && v.List && v.Note == "" && !slices.ContainsFunc(v.Pieces, func(piece Piece) bool {
					// Without a mark, it was required before too.
					return (piece.Op != "" || whole) && !said(*p, piece)
				})
			})
		}
		name, isItem := strings.CutSuffix(p.Name, "[]")
		if isItem && len(p.Values) == 0 && p.Type != "" {
			if parent := find(name, p.Label); parent != nil && parent.Type == "list" {
				parent.Type = "list of " + p.Type
				drop[i] = true
			}
		}
		drop[i] = drop[i] || len(p.Values) == 0 && p.Name == "" && p.Type == ""
	}
	kept := list[:0]
	for i, p := range list {
		if !drop[i] {
			kept = append(kept, p)
		}
	}
	return kept
}

// plainType is a word for a type, or "" for one that MCPstet does not know.
func plainType(v jsontext.Value) string {
	if v.Kind() != '"' {
		return ""
	}
	return plainWord(catalog.Text(v))
}

func plainWord(kind string) string {
	switch kind {
	case "string":
		return "text"
	case "integer":
		return "whole number"
	case "number":
		return "number"
	case "boolean":
		return "yes or no"
	case "array":
		return "list"
	case "object":
		return "group of values"
	}
	return ""
}

// keywordName is a plain name for the keyword of a field.
func keywordName(f Field) string {
	key := f.Name[strings.LastIndex(f.Name, ".")+1:]
	switch key {
	case "description":
		return "Description"
	case "title":
		return "Title"
	case "type":
		return "Kind of value"
	case "additionalProperties":
		return "Values that are not listed"
	case "required":
		return "Required"
	case "enum":
		return "Allowed values"
	case "const":
		return "Only allowed value"
	case "default":
		return "Used if nothing is sent"
	case "pattern":
		return "What the text must look like"
	case "format":
		return "Kind of text"
	case "minLength":
		return "Shortest text"
	case "maxLength":
		return "Longest text"
	case "minimum", "exclusiveMinimum":
		return "Lowest number"
	case "maximum", "exclusiveMaximum":
		return "Highest number"
	case "minItems":
		return "Fewest items"
	case "maxItems":
		return "Most items"
	case "examples":
		return "Examples"
	case "$schema":
		return "Version of the rule language"
	case "readOnlyHint":
		return "Only reads"
	case "destructiveHint":
		return "Can delete or overwrite"
	case "idempotentHint":
		return "Repeating it changes nothing more"
	case "openWorldHint":
		return "Reaches outside systems"
	}
	return ""
}

const (
	saysMore    = "Your AI can now send values that were refused before."
	saysLess    = "Some values that were accepted before are now refused."
	saysUnclear = "MCPstet cannot tell whether this allows more or less."
	saysOutput  = "This is about what the tool sends back, not about what your AI sends."
)

// kindsByPath has the kinds of the lines that explain each path.
type kindsByPath map[jsontext.Pointer]map[ability.Kind]bool

func (it Item) kindsByPath() kindsByPath {
	k := kindsByPath{}
	for line := range it.every() {
		for _, p := range line.Paths {
			if k[p] == nil {
				k[p] = map[ability.Kind]bool{}
			}
			k[p][line.Kind] = true
		}
	}
	return k
}

// at returns the kinds of the lines about a path or about what it is in.
func (k kindsByPath) at(path jsontext.Pointer) map[ability.Kind]bool {
	all := maps.Clone(k[path])
	if all == nil {
		all = map[ability.Kind]bool{}
	}
	for i, c := range []byte(path) {
		if c == '/' {
			maps.Copy(all, k[path[:i]])
		}
	}
	return all
}

// says explains what a changed value does, or returns "".
func (k kindsByPath) says(e Edit, f Field) string {
	l := f.leaf
	if len(l.path) == 0 {
		return ""
	}
	if e.Area == "Annotations" {
		if strings.HasSuffix(l.path[len(l.path)-1], "Hint") {
			return "Your AI app may use this to decide when to ask you."
		}
		return ""
	}
	if l.has("$schema") {
		return "It names the language that the rules are written in."
	}
	if e.Area == "Output" || e.Area == "Whole output" {
		return saysOutput
	}
	if e.Area != "Input" && e.Area != "All inputs" || l.has("description") || l.has("title") {
		return ""
	}
	if l.has("default") {
		return "The tool uses this if your AI sends nothing."
	}
	kinds := k.at(catalog.Pointer(l.path))
	if l.has("additionalProperties") {
		switch {
		case kinds[ability.AcceptsMore]:
			return "The tool now also takes values that it does not list here."
		case string(l.after) == "false":
			return "The tool now refuses values that it does not list here."
		}
	}
	if l.has("required") && f.List {
		switch came, gone := f.has(Added), f.has(Removed); {
		case came && gone:
			return "Your AI now always has to send the added ones, and no longer the removed ones."
		case came:
			return "Your AI now always has to send this."
		case gone:
			return "Your AI no longer has to send this."
		}
	}
	switch {
	case kinds[ability.AcceptsMore]:
		return saysMore
	case kinds[ability.Unclear]:
		return saysUnclear
	case kinds[ability.AcceptsLess]:
		return saysLess
	}
	return ""
}

// parts describes how a server starts, without any value of a variable.
func (s Start) parts() (parts []Part, says []string) {
	old, says := s, []string{}
	if s.Before != nil {
		old = *s.Before
	}
	list := func(before, after []string) Value {
		v := Value{Field: Field{List: true, Pieces: []Piece{}}}
		if slices.Equal(before, after) {
			for _, word := range after {
				v.Pieces = append(v.Pieces, Piece{Text: Clean(word)})
			}
			return v
		}
		for _, word := range before {
			v.Pieces = append(v.Pieces, Piece{Op: Removed, Text: Clean(word)})
		}
		for _, word := range after {
			v.Pieces = append(v.Pieces, Piece{Op: Added, Text: Clean(word)})
		}
		return v
	}
	parts = []Part{{Label: "Command", Values: []Value{list(old.Command, s.Command)}, Asks: []Ask{}}}
	variables := Value{Field: Field{List: true, Pieces: []Piece{}}}
	for _, name := range old.Env {
		if !slices.Contains(s.Env, name) {
			variables.Pieces = append(variables.Pieces, Piece{Op: Removed, Text: Clean(name)})
		}
	}
	for _, name := range s.Env {
		p := Piece{Text: Clean(name)}
		if !slices.Contains(old.Env, name) {
			p.Op = Added
		} else if slices.Contains(s.NewValues, name) {
			p.Op, p.Text = Added, p.Text+" (another value)"
		}
		variables.Pieces = append(variables.Pieces, p)
	}
	if len(variables.Pieces) > 0 {
		variables.Says = "The values can be secrets, so they are not shown."
		parts = append(parts, Part{Label: "Environment variables", Values: []Value{variables}, Asks: []Ask{}})
	}
	if s.Before != nil && slices.Equal(old.Command, s.Command) && !slices.ContainsFunc(variables.Pieces, func(p Piece) bool { return p.Op != "" }) {
		says = append(says, "The command is the same, but other settings in its entry differ.")
	}
	return parts, says
}
