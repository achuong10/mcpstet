package gate

// What the AI check let through is used in place of what a person approved, and
// is no approval. The fixed rules stay above it: a text that they freeze, or
// that has hidden characters, is never used this way.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"slices"
	"strings"

	"github.com/alx-chuong/mcpstet/internal/catalog"
	"github.com/alx-chuong/mcpstet/internal/display"
)

// Let is a text that the AI check let through.
type Let struct {
	// Tool is the version of a tool. For instructions, only its Definition is
	// set, which is the encoded text.
	Tool catalog.Tool
	// Over is the print of the approved version that it was read beside, or ""
	// if there was none. After a person approved another one, it no longer
	// counts.
	Over string
	// Ended means that it is not used any more. What it promised still holds:
	// a later version that is dangerous beside it stays frozen.
	Ended bool
}

// Off is what a person turned off: the check lets nothing through for these.
type Off struct {
	// Tools are names, sorted.
	Tools        []string
	Instructions bool
}

// Print stands for a text that has no fingerprint of its own, or is "" for
// none.
func Print(text []byte) string {
	if text == nil {
		return ""
	}
	sum := sha256.Sum256(text)
	return hex.EncodeToString(sum[:])
}

func printOf(t *catalog.Tool) string {
	if t == nil {
		return ""
	}
	return t.Fingerprint
}

// hidden reports whether a name or text in v has hidden characters.
func hidden(v jsontext.Value) bool {
	found := false
	catalog.Walk(v, func(path []string, v jsontext.Value) {
		found = found || len(path) > 0 && display.CountHidden(path[len(path)-1]) > 0 ||
			v.Kind() == '"' && display.CountHidden(catalog.Text(v)) > 0
	})
	return found
}

func (s State) off(tool string) bool {
	_, off := slices.BinarySearch(s.Off.Tools, tool)
	return off
}

// inUse returns the version of a tool that the check let through and that still
// counts, or nil.
func (s State) inUse(tool string) *catalog.Tool {
	l := s.record(tool)
	if l == nil || l.Ended || s.Unused || s.off(tool) || s.dangerous(l.Tool, find(s.Approved.Tools, tool)) || hidden(l.Tool.Definition) {
		return nil
	}
	return &l.Tool
}

// record returns what was let through beside the version that is approved now,
// whether or not it is still used, or nil.
func (s State) record(tool string) *Let {
	i, ok := slices.BinarySearchFunc(s.Let, tool, func(l Let, name string) int { return strings.Compare(l.Tool.Name, name) })
	if !ok || s.Let[i].Over != printOf(find(s.Approved.Tools, tool)) {
		return nil
	}
	return &s.Let[i]
}

// recordedInstructions is record for the instructions.
func (s State) recordedInstructions() *Let {
	if l := s.LetInstructions; l != nil && l.Over == Print(s.Approved.Instructions) && l.Tool.Definition != nil {
		return l
	}
	return nil
}

// inUseInstructions is inUse for the instructions.
func (s State) inUseInstructions() jsontext.Value {
	l := s.recordedInstructions()
	if l == nil || l.Ended || s.Unused || s.Off.Instructions ||
		s.dangerousInstructions(l.Tool.Definition, s.Approved.Instructions) || hidden(l.Tool.Definition) {
		return nil
	}
	return l.Tool.Definition
}

// Used returns the version of a tool that the client gets when the server sends
// one that waits: the one that the check let through, or else the approved one,
// or nil.
func (s State) Used(tool string) *catalog.Tool {
	if t := s.inUse(tool); t != nil {
		return t
	}
	return find(s.Approved.Tools, tool)
}

// UsedInstructions is Used for the instructions.
func (s State) UsedInstructions() jsontext.Value {
	if text := s.inUseInstructions(); text != nil {
		return text
	}
	return s.Approved.Instructions
}

// UsedTools returns the tools that the client can have, sorted by name.
func (s State) UsedTools() []catalog.Tool {
	if len(s.Let) == 0 {
		return s.Approved.Tools
	}
	var out []catalog.Tool
	for _, t := range s.Approved.Tools {
		out = append(out, *s.Used(t.Name))
	}
	for _, l := range s.Let {
		if find(s.Approved.Tools, l.Tool.Name) == nil {
			if t := s.inUse(l.Tool.Name); t != nil {
				out = append(out, *t)
			}
		}
	}
	slices.SortFunc(out, byName)
	return out
}

// served reports whether the client gets this version as the server sends it.
func (s State) served(t catalog.Tool) bool {
	if a := find(s.Approved.Tools, t.Name); a != nil && a.Fingerprint == t.Fingerprint {
		return true
	}
	u := s.inUse(t.Name)
	return u != nil && u.Fingerprint == t.Fingerprint
}

// servedText is served for the instructions.
func (s State) servedText(text jsontext.Value) bool {
	if bytes.Equal(text, s.Approved.Instructions) {
		return true
	}
	used := s.inUseInstructions()
	return used != nil && bytes.Equal(text, used)
}

// LetThrough returns what the client has that only the check let through. A
// person decides about it on its own.
func (s State) LetThrough() Held {
	var out Held
	for _, l := range s.Let {
		t := s.inUse(l.Tool.Name)
		if a := find(s.Approved.Tools, l.Tool.Name); t != nil && (a == nil || a.Fingerprint != t.Fingerprint) {
			out.Tools = append(out.Tools, *t)
		}
	}
	if text := s.inUseInstructions(); text != nil && !bytes.Equal(text, s.Approved.Instructions) {
		out.Instructions = &Instructions{text}
	}
	return out
}

// Shown is the list as it is with a part of what the check let through, to be
// looked at. It has no limit on the number of tools, since the check can have
// let through more than one list may have. An approval does.
func (s State) Shown(part Held) *catalog.Catalog {
	tools := slices.Clone(part.Tools)
	for _, t := range s.Approved.Tools {
		if find(part.Tools, t.Name) == nil {
			tools = append(tools, t)
		}
	}
	slices.SortFunc(tools, byName)
	c := &catalog.Catalog{Tools: tools, Instructions: s.Approved.Instructions, Version: s.Approved.Version, HasServerResult: true}
	if part.Instructions != nil {
		c.Instructions = part.Instructions.Text
	}
	return c
}

// WithLetThrough is With for a part of what the check let through.
func (s State) WithLetThrough(part Held, shown State) (*catalog.Catalog, error) {
	for _, t := range part.Tools {
		is, was := find(s.Approved.Tools, t.Name), find(shown.Approved.Tools, t.Name)
		if u := s.inUse(t.Name); u == nil || u.Fingerprint != t.Fingerprint || printOf(is) != printOf(was) {
			return nil, ErrNotAsShown
		}
	}
	if i := part.Instructions; i != nil {
		if !bytes.Equal(s.inUseInstructions(), i.Text) || !bytes.Equal(s.Approved.Instructions, shown.Approved.Instructions) {
			return nil, ErrNotAsShown
		}
	}
	return State{Approved: s.Approved, Held: part}.Candidate()
}

// Passing reports whether anything was let through or turned off.
func (s State) Passing() bool {
	return len(s.Let) > 0 || s.LetInstructions != nil || len(s.Off.Tools) > 0 || s.Off.Instructions
}

// Left returns everything that waits for a person, which is all the parts.
func (s State) Left() Held {
	var left Held
	for _, part := range s.Parts() {
		left.Tools = append(left.Tools, part.Tools...)
		left.Definitions = append(left.Definitions, part.Definitions...)
		if part.Instructions != nil {
			left.Instructions = part.Instructions
		}
	}
	slices.SortFunc(left.Tools, byName)
	return left
}

// Text is one text of a server that no person approved, which the check reads.
type Text struct {
	Instructions bool
	Name         string
	// InUse means that the check let it through before, and the client has it.
	InUse bool
	// Approved is the approved version, or nil, and New this one.
	Approved, New jsontext.Value
	// Over and Is are the prints of the two.
	Over, Is string
}

// Unapproved returns everything that the check reads together: what waits and
// what it let through before, apart from what a person turned off. The
// instructions come first, then the tools by name.
func (s State) Unapproved() []Text {
	var out []Text
	text := func(new jsontext.Value, inUse bool) Text {
		return Text{Instructions: true, InUse: inUse, Approved: s.Approved.Instructions, New: new, Over: Print(s.Approved.Instructions), Is: Print(new)}
	}
	if !s.Off.Instructions {
		used := s.LetThrough().Instructions
		if used != nil {
			out = append(out, text(used.Text, true))
		}
		if i := s.Held.Instructions; i != nil && i.Text != nil && !s.servedText(i.Text) {
			out = append(out, text(i.Text, false))
		}
	}
	var tools []Text
	add := func(t catalog.Tool, inUse bool) {
		one := Text{Name: t.Name, InUse: inUse, New: t.Definition, Is: t.Fingerprint}
		if a := find(s.Approved.Tools, t.Name); a != nil {
			one.Approved, one.Over = a.Definition, a.Fingerprint
		}
		tools = append(tools, one)
	}
	for _, t := range s.LetThrough().Tools {
		add(t, true)
	}
	for _, t := range s.Held.Tools {
		if held, _ := s.Waits(t.Name); held && !s.off(t.Name) {
			add(t, false)
		}
	}
	slices.SortStableFunc(tools, func(a, b Text) int { return strings.Compare(a.Name, b.Name) })
	return append(out, tools...)
}

// Verdict is what the check said about one of the texts.
type Verdict struct {
	// Fine means that it said no more than that the text is about its own use.
	Fine bool
	// Stopped means that the same text was stopped before. Only a person ends
	// that.
	Stopped bool
}

// Pass applies the answer of the check to the texts that it read, which
// Unapproved returned for this state. A new text passes only if the check found
// it fine, and every text in use too. It returns what the client has after that,
// and which new texts are stopped now.
func (s State) Pass(texts []Text, said []Verdict) (let []Let, instructions *Let, stopped []Text) {
	// What was read beside another approved version is forgotten here. The rest
	// is kept for what it promised. What is not used now ends, so that it cannot
	// come back without being read.
	for _, l := range s.Let {
		if s.record(l.Tool.Name) != nil {
			l.Ended = s.inUse(l.Tool.Name) == nil
			let = append(let, l)
		}
	}
	if l := s.recordedInstructions(); l != nil {
		kept := *l
		kept.Ended = s.inUseInstructions() == nil
		instructions = &kept
	}
	all := len(said) == len(texts)
	for i, t := range texts {
		if t.InUse && all && !said[i].Fine {
			all = false
		}
	}
	for i, t := range texts {
		if t.InUse {
			continue
		}
		if !all || !said[i].Fine || said[i].Stopped {
			stopped = append(stopped, t)
			continue
		}
		if !s.MayPass(t) {
			continue
		}
		if t.Instructions {
			instructions = &Let{Tool: catalog.Tool{Definition: t.New}, Over: t.Over}
			continue
		}
		at, ok := slices.BinarySearchFunc(let, t.Name, func(l Let, name string) int { return strings.Compare(l.Tool.Name, name) })
		one := Let{Tool: *find(s.Held.Tools, t.Name), Over: t.Over}
		if ok {
			let[at] = one
		} else {
			let = slices.Insert(let, at, one)
		}
	}
	return let, instructions, stopped
}

// MayPass reports whether the fixed rules let the check decide about a text
// that waits.
func (s State) MayPass(t Text) bool {
	if s.Unused || hidden(t.New) {
		return false
	}
	if t.Instructions {
		return !s.Off.Instructions && !s.frozenInstructions() && s.Held.Instructions != nil && bytes.Equal(s.Held.Instructions.Text, t.New)
	}
	held := find(s.Held.Tools, t.Name)
	return !s.off(t.Name) && held != nil && held.Fingerprint == t.Is && !s.freezes(*held)
}
