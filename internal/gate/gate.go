// Package gate decides what a server may tell a client: which tools and
// instructions pass, which are held for a review, and when a server is
// blocked. It only looks at messages. It starts nothing and touches no files.
package gate

import (
	"bytes"
	"cmp"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/achuong10/mcpstet/internal/catalog"
	"github.com/achuong10/mcpstet/internal/jsonedit"
	"github.com/achuong10/mcpstet/internal/risk"
)

// MaxHeld is how many tools of one server can wait for a review.
const MaxHeld = 2000

// Held is what waits for a review.
type Held struct {
	// Tools are the new versions, sorted by name.
	Tools []catalog.Tool
	// Instructions is nil unless the instructions are held.
	Instructions *Instructions
	// Definitions are the new versions of definitions found in results, in
	// the order of their places.
	Definitions []Definition
}

// Instructions are held server instructions. Text is an encoded string, or nil
// if the server no longer sends any.
type Instructions struct{ Text jsontext.Value }

// Count is the number of held items.
func (h Held) Count() int {
	n := len(h.Tools) + len(h.Definitions)
	if h.Instructions != nil {
		n++
	}
	return n
}

// Equal reports whether two sets hold the same content.
func (h Held) Equal(other Held) bool {
	return slices.EqualFunc(h.Tools, other.Tools, sameTool) && sameInstructions(h.Instructions, other.Instructions) &&
		slices.EqualFunc(h.Definitions, other.Definitions, Definition.Equal)
}

func sameTool(a, b catalog.Tool) bool { return a.Name == b.Name && a.Fingerprint == b.Fingerprint }

func sameInstructions(a, b *Instructions) bool {
	return a == nil && b == nil || a != nil && b != nil && bytes.Equal(a.Text, b.Text)
}

// State is what a person approved for one server, and what waits.
type State struct {
	Approved *catalog.Catalog
	Held     Held
	// Found is what the server's results have shown, in the order of their
	// places.
	Found []Definition
}

// Outcome is the decision about one answer of a server.
type Outcome struct {
	// Message is the answer to pass on. It is nil when the server is blocked
	// or nothing of the answer may pass.
	Message []byte
	// Held replaces the held items of the state.
	Held Held
	// New counts the items that were not held before with this content.
	New int
	// Dropped counts items left out because too many are held already.
	Dropped int
	Blocked bool

	// These are only for the result of a tool call. Seen are the definitions
	// to record, and Unrecorded counts those that passed without it.
	Seen       []Definition
	Unrecorded int
	// Unreadable counts definitions taken out because readers could disagree
	// about them.
	Unreadable int
	// Unchecked means that part of the result could not be checked.
	Unchecked bool
}

// Allowed reports whether a tool may be called. A held version does not stop
// it once a review has approved exactly that one.
func (s State) Allowed(tool string) bool {
	approved, held := find(s.Approved.Tools, tool), find(s.Held.Tools, tool)
	return approved != nil && (held == nil || sameTool(*approved, *held))
}

// Waits reports whether a version of the tool is held, and whether another one
// is approved.
func (s State) Waits(tool string) (held, changed bool) {
	held = find(s.Held.Tools, tool) != nil
	return held, held && find(s.Approved.Tools, tool) != nil
}

// SameTools reports whether two lists have the same tools.
func SameTools(a, b *catalog.Catalog) bool {
	return a == b || slices.EqualFunc(a.Tools, b.Tools, sameTool)
}

// Findings checks everything that is held against the risk rules.
func (s State) Findings() []risk.Finding {
	var found []risk.Finding
	if s.Held.Instructions != nil {
		found = risk.Instructions(s.Held.Instructions.Text, s.Approved.Instructions)
	}
	for _, t := range s.Held.Tools {
		found = append(found, risk.Tool(t, find(s.Approved.Tools, t.Name))...)
	}
	return found
}

// Blocked reports whether the server must not run until a person has reviewed
// what is held.
func (s State) Blocked() bool { return risk.High(s.Findings()) }

// Dangerous returns the first held item that blocks the server, and nothing
// else.
func (s State) Dangerous() Held {
	if only := (Held{Instructions: s.Held.Instructions}); (State{Approved: s.Approved, Held: only}).Blocked() {
		return only
	}
	for i := range s.Held.Tools {
		if only := (Held{Tools: s.Held.Tools[i : i+1]}); (State{Approved: s.Approved, Held: only}).Blocked() {
			return only
		}
	}
	return Held{}
}

// Merge puts what one session holds into what is saved, which is s.Held.
// before is what the session held until now, and after is what it holds. An
// item goes only if the session no longer holds it, or if it is approved.
// Items of other sessions stay, and so does everything that blocks the server:
// only a review may end a block.
func (s State) Merge(before, after Held) Held {
	blocks := func(h Held) bool { return (State{Approved: s.Approved, Held: h}).Blocked() }
	approved := func(t catalog.Tool) bool {
		a := find(s.Approved.Tools, t.Name)
		return a != nil && a.Fingerprint == t.Fingerprint
	}
	var out Held

	for _, t := range s.Held.Tools {
		was := find(before.Tools, t.Name)
		other := find(after.Tools, t.Name) == nil && (was == nil || !sameTool(*was, t))
		if !approved(t) && (other || blocks(Held{Tools: []catalog.Tool{t}})) {
			out.Tools = append(out.Tools, t)
		}
	}
	kept := out.Tools
	for _, t := range after.Tools {
		if !approved(t) && find(kept, t.Name) == nil {
			out.Tools = append(out.Tools, t)
		}
	}
	if len(out.Tools) > MaxHeld {
		out.Tools = s.mostImportant(out.Tools)
	}
	slices.SortFunc(out.Tools, byName)

	out.Instructions = after.Instructions
	if saved := s.Held.Instructions; saved != nil {
		other := after.Instructions == nil && !sameInstructions(before.Instructions, saved)
		if other || blocks(Held{Instructions: saved}) {
			out.Instructions = saved
		}
	}
	if i := out.Instructions; i != nil && bytes.Equal(i.Text, s.Approved.Instructions) {
		out.Instructions = nil
	}

	for _, d := range s.Waiting() {
		if was := Lookup(before.Definitions, d); was == nil || !was.Equal(d) {
			out.Definitions = append(out.Definitions, d)
		}
	}
	out.Definitions = Put(out.Definitions, after.Definitions...)
	out.Definitions, _ = limitHeld(out.Definitions, func(d Definition) int {
		if Lookup(s.Found, d) != nil {
			// It changed, so leaving it out would allow calls to it.
			return 0
		}
		return 1
	})
	return out
}

// Candidate is the approved list with the held items put in, which is what a
// person approves in a review.
func (s State) Candidate() (*catalog.Catalog, error) {
	var definitions []jsontext.Value
	for _, t := range s.Approved.Tools {
		if find(s.Held.Tools, t.Name) == nil {
			definitions = append(definitions, t.Definition)
		}
	}
	for _, t := range s.Held.Tools {
		definitions = append(definitions, t.Definition)
	}
	c, err := catalog.New(definitions)
	if err != nil {
		return nil, err
	}
	c.HasServerResult = true
	c.Instructions = s.Approved.Instructions
	if s.Held.Instructions != nil {
		c.Instructions = s.Held.Instructions.Text
	}
	return c, nil
}

// List decides about an answer to tools/list. A changed tool passes with its
// approved definition, and a new one not at all. An error means the list
// cannot be read, so none of it may pass.
func (s State) List(message []byte) (Outcome, error) {
	p, err := readPage(message)
	if err != nil {
		return Outcome{}, err
	}
	page, err := catalog.New(p.definitions())
	if err != nil {
		return Outcome{}, err
	}
	out := Outcome{Message: message}
	held := map[string]catalog.Tool{}
	for _, t := range s.Held.Tools {
		// A review since the last list may have approved it.
		if a := find(s.Approved.Tools, t.Name); a == nil || a.Fingerprint != t.Fingerprint {
			held[t.Name] = t
		}
	}
	refused := map[string]bool{}
	for _, t := range page.Tools {
		if a := find(s.Approved.Tools, t.Name); a != nil && a.Fingerprint == t.Fingerprint {
			delete(held, t.Name)
			continue
		}
		refused[t.Name] = true
		held[t.Name] = t
	}
	out.Held.Definitions = s.Waiting()
	if i := s.Held.Instructions; i != nil && !bytes.Equal(i.Text, s.Approved.Instructions) {
		out.Held.Instructions = i
	}
	for _, t := range held {
		out.Held.Tools = append(out.Held.Tools, t)
	}
	if out.Dropped = max(0, len(out.Held.Tools)-MaxHeld); out.Dropped > 0 {
		out.Held.Tools = s.mostImportant(out.Held.Tools)
	}
	slices.SortFunc(out.Held.Tools, byName)
	for _, t := range out.Held.Tools {
		if before := find(s.Held.Tools, t.Name); before == nil || !sameTool(*before, t) {
			out.New++
		}
	}

	if (State{Approved: s.Approved, Held: out.Held}).Blocked() {
		out.Blocked, out.Message = true, nil
		return out, nil
	}
	if len(refused) > 0 {
		var kept [][]byte
		for _, item := range p.items {
			name, err := toolName(item.Of(message))
			if err != nil {
				return Outcome{}, err
			}
			if !refused[name] {
				kept = append(kept, item.Of(message))
			} else if a := find(s.Approved.Tools, name); a != nil {
				kept = append(kept, a.Definition)
			}
		}
		array := slices.Concat([]byte("["), bytes.Join(kept, []byte(",")), []byte("]"))
		out.Message = jsonedit.Replace(message, p.tools, array)
	}
	return out, nil
}

// mostImportant returns the MaxHeld tools that a review needs most: dangerous
// ones, so that it shows why the server is blocked, then changed ones, because
// leaving one out would allow calls to it, and then those that wait already.
func (s State) mostImportant(tools []catalog.Tool) []catalog.Tool {
	rank := make(map[string]int, len(tools))
	for _, t := range tools {
		approved := find(s.Approved.Tools, t.Name)
		switch {
		case risk.High(risk.Tool(t, approved)):
			rank[t.Name] = 0
		case approved != nil:
			rank[t.Name] = 1
		case find(s.Held.Tools, t.Name) != nil:
			rank[t.Name] = 2
		default:
			rank[t.Name] = 3
		}
	}
	slices.SortFunc(tools, func(a, b catalog.Tool) int { return cmp.Or(rank[a.Name]-rank[b.Name], byName(a, b)) })
	return tools[:MaxHeld]
}

func byName(a, b catalog.Tool) int { return strings.Compare(a.Name, b.Name) }

// Server decides about an answer to initialize or server/discover, the only
// ones that hold server instructions.
func (s State) Server(message []byte) (Outcome, error) {
	text, result, err := readInstructions(message)
	if err != nil {
		return Outcome{}, err
	}
	out := Outcome{Message: message, Held: s.Held}
	out.Held.Instructions, out.Held.Definitions = nil, s.Waiting()
	if bytes.Equal(text, s.Approved.Instructions) {
		return out, nil
	}
	out.Held.Instructions = &Instructions{text}
	if !sameInstructions(out.Held.Instructions, s.Held.Instructions) {
		out.New = 1
	}
	if (State{Approved: s.Approved, Held: out.Held}).Blocked() {
		out.Blocked, out.Message = true, nil
		return out, nil
	}
	if s.Approved.Instructions == nil {
		out.Message, err = jsonedit.Remove(message, result, "instructions")
	} else {
		out.Message, err = jsonedit.Set(message, result, "instructions", s.Approved.Instructions)
	}
	return out, err
}

// Announce makes an answer to initialize say that the server announces changes
// of its tool list, because the guard does. It reports false, and changes
// nothing, if the server says nothing about tools.
func Announce(message []byte) ([]byte, bool) {
	tools, ok, err := jsonedit.Find(message, "result", "capabilities", "tools")
	if err != nil || !ok {
		return message, false
	}
	members, err := jsonedit.Object(message, tools)
	if err != nil {
		return message, false
	}
	if v, ok := jsonedit.Field(members, "listChanged"); ok && v.Of(message).Kind() == 't' {
		return message, true
	}
	changed, err := jsonedit.Set(message, tools, "listChanged", []byte("true"))
	if err != nil {
		return message, false
	}
	return changed, true
}

// ReadList returns the definitions in an answer to tools/list, and the cursor
// of the next page or nil.
func ReadList(message []byte) (definitions []jsontext.Value, cursor jsontext.Value, err error) {
	p, err := readPage(message)
	if err != nil {
		return nil, nil, err
	}
	return p.definitions(), p.cursor, nil
}

// ReadInstructions returns the instructions in an answer to initialize or
// server/discover, or nil if there are none.
func ReadInstructions(message []byte) (jsontext.Value, error) {
	text, _, err := readInstructions(message)
	return text, err
}

// page is an answer to tools/list, with the places of its parts.
type page struct {
	message []byte
	tools   jsonedit.Span
	items   []jsonedit.Span
	cursor  jsontext.Value
}

func (p page) definitions() []jsontext.Value {
	definitions := make([]jsontext.Value, len(p.items))
	for i, item := range p.items {
		definitions[i] = item.Of(p.message).Clone()
	}
	return definitions
}

func readPage(message []byte) (page, error) {
	members, _, err := readResult(message)
	if err != nil {
		return page{}, err
	}
	if kind, ok := jsonedit.Field(members, "resultType"); ok && string(kind.Of(message)) != `"complete"` {
		return page{}, errors.New("resultType is not \"complete\"")
	}
	p := page{message: message}
	tools, ok := jsonedit.Field(members, "tools")
	if !ok {
		return page{}, errors.New("the answer has no tools")
	}
	p.tools = tools
	if p.items, err = jsonedit.Array(message, tools); err != nil {
		return page{}, fmt.Errorf("tools: %w", err)
	}
	if cursor, ok := jsonedit.Field(members, "nextCursor"); ok && cursor.Of(message).Kind() != 'n' {
		if p.cursor = cursor.Of(message).Clone(); p.cursor.Kind() != '"' {
			return page{}, errors.New("nextCursor is not a string")
		}
	}
	return p, nil
}

func readInstructions(message []byte) (jsontext.Value, jsonedit.Span, error) {
	members, result, err := readResult(message)
	if err != nil {
		return nil, result, err
	}
	field, ok := jsonedit.Field(members, "instructions")
	if !ok {
		return nil, result, nil
	}
	text, err := catalog.ReadInstructions(field.Of(message))
	return text, result, err
}

// readResult checks the size, depth and encoding of an answer, and returns the
// members and the place of its result.
func readResult(message []byte) ([]jsonedit.Member, jsonedit.Span, error) {
	none := jsonedit.Span{}
	if len(message) > catalog.MaxExportBytes {
		return nil, none, fmt.Errorf("the answer is larger than %d MiB", catalog.MaxExportBytes>>20)
	}
	if !utf8.Valid(message) {
		return nil, none, errors.New("the answer is not valid UTF-8")
	}
	if err := catalog.CheckDepth(message, catalog.MaxDepth); err != nil {
		return nil, none, err
	}
	result, ok, err := jsonedit.Find(message, "result")
	if err != nil {
		return nil, none, err
	}
	if !ok {
		return nil, none, errors.New("the answer has no result")
	}
	members, err := jsonedit.Object(message, result)
	if err != nil {
		return nil, none, fmt.Errorf("result: %w", err)
	}
	if err := jsonedit.Lookalike(members, "tools", "nextCursor", "resultType", "instructions"); err != nil {
		return nil, none, err
	}
	return members, result, nil
}

func toolName(definition jsontext.Value) (string, error) {
	var tool struct {
		Name string `json:"name"`
	}
	err := jsonv2.Unmarshal(definition, &tool)
	return tool.Name, err
}

// find looks a tool up in a list sorted by name.
func find(tools []catalog.Tool, name string) *catalog.Tool {
	i, ok := slices.BinarySearchFunc(tools, name, func(t catalog.Tool, name string) int { return strings.Compare(t.Name, name) })
	if !ok {
		return nil
	}
	return &tools[i]
}
