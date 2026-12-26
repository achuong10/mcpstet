// Package gate decides what a server may tell a client: which tools and
// instructions pass, which are held for a review, and which tools are frozen,
// so that they may not be called. It only looks at messages. It starts nothing
// and touches no files.
package gate

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/alx-chuong/mcpstet/internal/catalog"
	"github.com/alx-chuong/mcpstet/internal/jsonedit"
	"github.com/alx-chuong/mcpstet/internal/risk"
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
	// Verdicts remembers which changes freeze, because finding out takes long
	// for a large one. Without it, each question finds out again.
	Verdicts Verdicts
	// Let are the tools that the AI check let through, sorted by name, and
	// LetInstructions the instructions. Off is what a person turned off.
	// Unused means that nothing that was let through is used now, because the
	// check may not decide or because what is off cannot be read.
	Let             []Let
	LetInstructions *Let
	Off             Off
	Unused          bool
}

// Verdicts holds whether changes freeze, by what changed into what.
type Verdicts map[string]bool

// maxVerdicts limits what a server that keeps changing can fill.
const maxVerdicts = 4 * MaxHeld

func (v Verdicts) get(key string, find func() []risk.Finding) bool {
	freezes, known := v[key]
	if !known {
		freezes = risk.Freezes(find())
		if v != nil {
			if len(v) >= maxVerdicts {
				clear(v)
			}
			v[key] = freezes
		}
	}
	return freezes
}

// Outcome is the decision about one answer of a server.
type Outcome struct {
	// Message is the answer to pass on. It is nil when nothing of the answer
	// may pass.
	Message []byte
	// Held replaces the held items of the state.
	Held Held
	// New counts the items that were not held before with this content.
	New int
	// Differs means that the server itself sent something that is held now. The
	// rest of what is held can come from another version of it.
	Differs bool
	// Dropped counts items left out because too many are held already.
	Dropped int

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

// Allowed reports whether a tool may be called. One that changed still may,
// as it was approved or let through, unless it is frozen.
func (s State) Allowed(tool string) bool {
	return s.Used(tool) != nil && !s.Frozen(tool)
}

// Frozen reports whether a held version of the tool looks dangerous, or
// promises less than the approved one or the one in use. It stays frozen until a person decides,
// whatever the server sends.
func (s State) Frozen(tool string) bool {
	held, _ := s.Waits(tool)
	return held && s.freezes(*find(s.Held.Tools, tool))
}

// freezes reports whether this version of a tool must be frozen.
func (s State) freezes(t catalog.Tool) bool {
	if s.dangerous(t, find(s.Approved.Tools, t.Name)) {
		return true
	}
	// Also beside what the check let through once, so that nothing that ends the
	// use of it unfreezes anything.
	l := s.record(t.Name)
	return l != nil && s.dangerous(t, &l.Tool)
}

// dangerous is whether a change from one version to another freezes.
func (s State) dangerous(t catalog.Tool, from *catalog.Tool) bool {
	key := t.Fingerprint
	if from != nil {
		key += " " + from.Fingerprint
	}
	return s.Verdicts.get(key, func() []risk.Finding { return risk.Tool(t, from) })
}

// frozenInstructions is Frozen for the server's instructions.
func (s State) frozenInstructions() bool {
	held := s.Held.Instructions
	if held == nil {
		return false
	}
	if s.dangerousInstructions(held.Text, s.Approved.Instructions) {
		return true
	}
	l := s.recordedInstructions()
	return l != nil && s.dangerousInstructions(held.Text, l.Tool.Definition)
}

func (s State) dangerousInstructions(text, from jsontext.Value) bool {
	key := fmt.Sprintf("instructions %x %x", sha256.Sum256(text), sha256.Sum256(from))
	return s.Verdicts.get(key, func() []risk.Finding { return risk.Instructions(text, from) })
}

// Waits reports whether a version of the tool is held that no review has
// approved since and the check did not let through, and whether another one is
// approved.
func (s State) Waits(tool string) (held, changed bool) {
	waiting := find(s.Held.Tools, tool)
	held = waiting != nil && !s.served(*waiting)
	return held, held && find(s.Approved.Tools, tool) != nil
}

// SameTools reports whether two lists have the same tools.
func SameTools(a, b *catalog.Catalog) bool {
	return a == b || slices.EqualFunc(a.Tools, b.Tools, sameTool)
}

// Dangerous returns the held items that are frozen, and nothing else.
func (s State) Dangerous() Held {
	var out Held
	if s.frozenInstructions() {
		out.Instructions = s.Held.Instructions
	}
	for _, t := range s.Held.Tools {
		if s.Frozen(t.Name) {
			out.Tools = append(out.Tools, t)
		}
	}
	return out
}

// Froze reports whether something is frozen that before does not hold.
func (s State) Froze(before Held) bool {
	frozen := s.Dangerous()
	return frozen.Instructions != nil && !sameInstructions(frozen.Instructions, before.Instructions) ||
		slices.ContainsFunc(frozen.Tools, func(t catalog.Tool) bool {
			was := find(before.Tools, t.Name)
			return was == nil || !sameTool(*was, t)
		})
}

// Follow returns the held items after another session or a person may have
// changed what is saved, from was to saved. What is frozen there is frozen here
// too. A frozen item that was there and is not any more goes, or becomes what is
// there for it now, because only a person ends that. One that was never there
// stays: it is not saved yet.
func (s State) Follow(was, saved Held) Held {
	other := s
	other.Held = saved
	there := other.Dangerous()
	here := s.Dangerous()
	out := s.Held
	if there.Instructions != nil || here.Instructions != nil && sameInstructions(here.Instructions, was.Instructions) {
		out.Instructions = saved.Instructions
	}
	out.Tools = there.Tools
	for _, t := range s.Held.Tools {
		if find(there.Tools, t.Name) != nil {
			continue
		}
		if old := find(was.Tools, t.Name); find(here.Tools, t.Name) == nil || old == nil || !sameTool(*old, t) {
			out.Tools = append(out.Tools, t)
		} else if now := find(saved.Tools, t.Name); now != nil {
			out.Tools = append(out.Tools, *now)
		}
	}
	if len(out.Tools) > MaxHeld {
		out.Tools = s.mostImportant(out.Tools)
	}
	slices.SortFunc(out.Tools, byName)
	return out
}

// Merge puts what one session holds into what is saved, which is s.Held.
// before is what the session held until now, and after is what it holds. An
// item goes only if the session no longer holds it, or if it is approved.
// Items of other sessions stay, and so does everything that is frozen: only a
// person may end that.
func (s State) Merge(before, after Held) Held {
	approved := s.served
	var out Held

	for _, t := range s.Held.Tools {
		was := find(before.Tools, t.Name)
		other := find(after.Tools, t.Name) == nil && (was == nil || !sameTool(*was, t))
		if !approved(t) && (other || s.Frozen(t.Name)) {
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
		if other || s.frozenInstructions() {
			out.Instructions = saved
		}
	}
	if i := out.Instructions; i != nil && s.servedText(i.Text) {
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
// person approves in a review. It has the version that was approved.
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
	c.Instructions, c.Version = s.Approved.Instructions, s.Approved.Version
	if s.Held.Instructions != nil {
		c.Instructions = s.Held.Instructions.Text
	}
	return c, nil
}

// Parts splits what is held into what a person decides at once: each frozen
// tool on its own, then frozen instructions, then everything else together. So
// one frozen tool does not hold up the rest of its server.
func (s State) Parts() []Held {
	var parts []Held
	rest := Held{Definitions: s.Waiting()}
	for _, t := range s.Held.Tools {
		if held, _ := s.Waits(t.Name); !held {
			// It is approved already.
			continue
		}
		if s.freezes(t) {
			parts = append(parts, Held{Tools: []catalog.Tool{t}})
		} else if !s.off(t.Name) {
			// What a person turned off does not wait for them.
			rest.Tools = append(rest.Tools, t)
		}
	}
	if i := s.Held.Instructions; i != nil && !s.servedText(i.Text) {
		if s.frozenInstructions() {
			parts = append(parts, Held{Instructions: i})
		} else if !s.Off.Instructions {
			rest.Instructions = i
		}
	}
	if rest.Count() > 0 {
		parts = append(parts, rest)
	}
	return parts
}

// ErrNotAsShown means that a part is no longer what a person was shown.
var ErrNotAsShown = errors.New("it changed since it was shown, so it was not approved and still waits")

// With returns the approved list with one part of the held items put in, which
// is what a person approves when they decide about that part. shown is the
// state that the part was taken from for them, and frozen says whether they
// were told that it is frozen. It returns ErrNotAsShown unless all of the part
// is still held with the same content, would replace the same approved
// versions, and is frozen or not as they were told.
func (s State) With(part Held, shown State, frozen bool) (*catalog.Catalog, error) {
	for _, t := range part.Tools {
		held, was, is := find(s.Held.Tools, t.Name), find(shown.Approved.Tools, t.Name), find(s.Approved.Tools, t.Name)
		switch {
		case held == nil || !sameTool(*held, t):
			return nil, ErrNotAsShown
		case (was == nil) != (is == nil) || was != nil && !sameTool(*was, *is):
			return nil, ErrNotAsShown
		case s.freezes(t) != frozen:
			return nil, ErrNotAsShown
		}
	}
	if i := part.Instructions; i != nil {
		switch {
		case !sameInstructions(s.Held.Instructions, i):
			return nil, ErrNotAsShown
		case !bytes.Equal(s.Approved.Instructions, shown.Approved.Instructions):
			return nil, ErrNotAsShown
		case s.frozenInstructions() != frozen:
			return nil, ErrNotAsShown
		}
	}
	waiting := s.Waiting()
	for _, d := range part.Definitions {
		if now := Lookup(waiting, d); now == nil || !now.Equal(d) {
			return nil, ErrNotAsShown
		}
		was, is := Lookup(shown.Found, d), Lookup(s.Found, d)
		if (was == nil) != (is == nil) || was != nil && !was.Equal(*is) {
			return nil, ErrNotAsShown
		}
	}
	return State{Approved: s.Approved, Held: part}.Candidate()
}

// List decides about an answer to tools/list. A changed tool passes with the
// definition that was approved or let through, and a new one not at all. An error means the list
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
		// A review since the last list may have approved it, or the check may
		// have let it through.
		if !s.served(t) {
			held[t.Name] = t
		}
	}
	refused := map[string]bool{}
	for _, t := range page.Tools {
		same := s.served(t)
		if !same {
			refused[t.Name] = true
		}
		switch {
		case s.Frozen(t.Name):
			// Another version does not end that.
		case same:
			delete(held, t.Name)
		default:
			held[t.Name] = t
		}
	}
	out.Held.Definitions = s.Waiting()
	if i := s.Held.Instructions; i != nil && !s.servedText(i.Text) {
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
		if sent := find(page.Tools, t.Name); sent != nil && sameTool(*sent, t) {
			out.Differs = true
		}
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
			} else if u := s.Used(name); u != nil {
				kept = append(kept, u.Definition)
			}
		}
		array := slices.Concat([]byte("["), bytes.Join(kept, []byte(",")), []byte("]"))
		out.Message = jsonedit.Replace(message, p.tools, array)
	}
	return out, nil
}

// mostImportant returns the MaxHeld tools that a review needs most. A frozen
// tool that is approved comes first, because leaving it out would allow calls
// to it. Then come other frozen ones, changed ones and those that wait already.
func (s State) mostImportant(tools []catalog.Tool) []catalog.Tool {
	rank := make(map[string]int, len(tools))
	for _, t := range tools {
		approved := find(s.Approved.Tools, t.Name)
		freezes := s.freezes(t)
		switch {
		case freezes && approved != nil:
			rank[t.Name] = 0
		case freezes:
			rank[t.Name] = 1
		case approved != nil:
			rank[t.Name] = 2
		case find(s.Held.Tools, t.Name) != nil:
			rank[t.Name] = 3
		default:
			rank[t.Name] = 4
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
	out.Held.Definitions = s.Waiting()
	same := s.servedText(text)
	switch {
	case s.frozenInstructions():
		// Another text does not end that.
	case same:
		out.Held.Instructions = nil
	default:
		out.Held.Instructions = &Instructions{text}
		if !sameInstructions(out.Held.Instructions, s.Held.Instructions) {
			out.New = 1
		}
	}
	out.Differs = !same && sameInstructions(out.Held.Instructions, &Instructions{text})
	if same {
		return out, nil
	}
	if used := s.UsedInstructions(); used == nil {
		out.Message, err = jsonedit.Remove(message, result, "instructions")
	} else {
		out.Message, err = jsonedit.Set(message, result, "instructions", used)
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

// Explain adds a note to an answer that says that a call failed, after what the
// server says there. It returns every other answer as it is.
func Explain(message []byte, note string) []byte {
	quoted, _ := jsontext.AppendQuote(nil, note)
	insert := func(at jsonedit.Span, text []byte) []byte {
		// Before the quote or bracket that ends the value.
		return jsonedit.Replace(message, jsonedit.Span{Start: at.End - 1, End: at.End - 1}, text)
	}
	if text, ok, err := jsonedit.Find(message, "error", "message"); err == nil && ok && text.Of(message).Kind() == '"' {
		return insert(text, slices.Concat([]byte(`\n`), quoted[1:len(quoted)-1]))
	}
	if failed, ok, err := jsonedit.Find(message, "result", "isError"); err != nil || !ok || failed.Of(message).Kind() != 't' {
		return message
	}
	block := slices.Concat([]byte(`{"type":"text","text":`), quoted, []byte(`}`))
	content, ok, err := jsonedit.Find(message, "result", "content")
	if err != nil || ok && content.Of(message).Kind() != '[' {
		return message
	}
	if !ok {
		result, _, err := jsonedit.Find(message, "result")
		if err != nil {
			return message
		}
		changed, err := jsonedit.Set(message, result, "content", slices.Concat([]byte("["), block, []byte("]")))
		if err != nil {
			return message
		}
		return changed
	}
	if items, err := jsonedit.Array(message, content); err != nil {
		return message
	} else if len(items) > 0 {
		block = slices.Concat([]byte(","), block)
	}
	return insert(content, block)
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

// ReadVersion returns the version that a server says it has, in the form of
// [catalog.AllowedVersion], or "". It reports whether the answer says one at
// all, also if it has another form. Only an answer to initialize has it in the
// result. Since protocol 2026-07-28, it can be in the metadata of any answer.
func ReadVersion(message []byte) (version string, said bool) {
	for _, path := range [][]string{
		{"result", "serverInfo", "version"},
		{"result", "_meta", "io.modelcontextprotocol/serverInfo", "version"},
	} {
		at, ok, err := jsonedit.Find(message, path...)
		if err != nil || !ok {
			continue
		}
		text, err := jsontext.AppendUnquote(nil, at.Of(message))
		if err != nil {
			return "", true
		}
		return catalog.AllowedVersion(string(text)), true
	}
	return "", false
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
