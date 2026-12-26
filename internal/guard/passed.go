package guard

// What the AI check let through, and what a person turned off. Neither is an
// approval: approved.json is written only for a person. Anything here that
// cannot be read lets nothing through.

import (
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/alx-chuong/mcpstet/internal/baseline"
	"github.com/alx-chuong/mcpstet/internal/catalog"
	"github.com/alx-chuong/mcpstet/internal/display"
	"github.com/alx-chuong/mcpstet/internal/gate"
	"github.com/alx-chuong/mcpstet/internal/reviewer"
)

const (
	offFile   = "off.json"
	offFormat = 1
)

// letText is a text that was let through, as opinions.json has it.
type letText struct {
	// Name of the tool, or "" for the instructions.
	Name string `json:"name,omitzero"`
	// Definition is the tool, or the encoded text of the instructions.
	Definition jsontext.Value `json:"definition"`
	// Over is the print of the approved version that it was read beside.
	Over  string `json:"over,omitzero"`
	Ended bool   `json:"ended,omitzero"`
}

// textID stands for one version of a text, whatever is approved beside it.
type textID struct {
	Instructions bool   `json:"instructions,omitzero"`
	Name         string `json:"name,omitzero"`
	Is           string `json:"is"`
}

func idOf(o opinion) textID { return textID{o.Instructions, o.Name, o.New} }

// maxStopped is how many stopped texts are kept for a server. Beyond that
// nothing new passes for it, so that a server cannot push one out.
var maxStopped = 10000

// maxRecords is how many passed tools are kept for a server, used or not.
// Beyond that nothing new passes for it, and what they promised still holds.
var maxRecords = 10000

type offDocument struct {
	FormatVersion int      `json:"formatVersion"`
	Server        string   `json:"server"`
	Tools         []string `json:"tools,omitzero"`
	Instructions  bool     `json:"instructions,omitzero"`
}

// Off returns what a person turned off. A missing file means nothing.
func (s *Store) Off() (gate.Off, error) {
	raw, err := s.raw(offFile)
	if err != nil || raw == nil {
		return gate.Off{}, err
	}
	var doc offDocument
	if err := jsonv2.Unmarshal(raw, &doc, jsonv2.RejectUnknownMembers(true)); err != nil || doc.FormatVersion != offFormat || doc.Server != s.id {
		return gate.Off{}, fmt.Errorf("%s is damaged", offFile)
	}
	slices.Sort(doc.Tools)
	return gate.Off{Tools: slices.Compact(doc.Tools), Instructions: doc.Instructions}, nil
}

// TurnOff keeps the AI check from letting anything through for these, and ends
// what it let through for them.
func (s *Store) TurnOff(tools []string, instructions bool) error {
	return s.turn(tools, instructions, true)
}

// TurnOn lets the AI check read them again. Only a person does this.
func (s *Store) TurnOn(tools []string, instructions bool) error {
	return s.turn(tools, instructions, false)
}

func (s *Store) turn(tools []string, instructions, off bool) error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	is, err := s.Off()
	if err != nil {
		return err
	}
	named := func(name string) bool { return slices.Contains(tools, name) }
	is.Tools = slices.DeleteFunc(is.Tools, named)
	if off {
		is.Tools = append(is.Tools, tools...)
		slices.Sort(is.Tools)
		is.Tools = slices.Compact(is.Tools)
	}
	if instructions {
		is.Instructions = off
	}
	if len(is.Tools) == 0 && !is.Instructions {
		if err := s.remove(offFile); err != nil {
			return err
		}
	} else {
		data, err := display.Marshal(offDocument{offFormat, s.id, is.Tools, is.Instructions}, baseline.MaxBytes)
		if err != nil {
			return err
		}
		if err := s.write(offFile, data, nil); err != nil {
			return err
		}
	}
	// What was let through for them was read before, so it is read again.
	d := s.opinions()
	for i := range d.Let {
		d.Let[i].Ended = d.Let[i].Ended || named(d.Let[i].Name)
	}
	if instructions && d.LetInstructions != nil {
		d.LetInstructions.Ended = true
	}
	d.Decided = ""
	return s.saveOpinions(d)
}

// EndPassing ends the use of what the AI check let through. What it promised
// stays on record.
func (s *Store) EndPassing() error {
	_, err := s.changeOpinions(func(d *opinionsDocument) bool {
		changed := d.Decided != ""
		end := func(l *letText) {
			changed = changed || !l.Ended
			l.Ended = true
		}
		for i := range d.Let {
			end(&d.Let[i])
		}
		if d.LetInstructions != nil {
			end(d.LetInstructions)
		}
		d.Decided = ""
		return changed
	})
	return err
}

// Answers is what the AI check said, by text.
type Answers = map[reviewer.Key]reviewer.Answer

// StoppedAny reports whether one of the texts of a part was stopped before.
func (o Opinions) StoppedAny(part gate.Held) bool {
	return part.Instructions != nil && o.Stopped[reviewer.Key{Instructions: true}] ||
		slices.ContainsFunc(part.Tools, func(t catalog.Tool) bool { return o.Stopped[reviewer.Key{Name: t.Name}] })
}

// Said is what the AI check said about texts that it let through: each is about
// its own use, or it would not have been, unless a later run spoke against it.
func (s *Store) Said(state gate.State, part gate.Held) Answers {
	d := s.opinions()
	out := Answers{}
	for _, t := range state.Unapproved() {
		if !t.InUse || !slices.ContainsFunc(part.Tools, func(p catalog.Tool) bool { return !t.Instructions && p.Name == t.Name }) &&
			!(t.Instructions && part.Instructions != nil) {
			continue
		}
		answer := reviewer.Answer{Verdict: reviewer.OwnUse}
		about := opinion{Instructions: t.Instructions, Name: t.Name, Approved: t.Over, New: t.Is}
		if i := slices.IndexFunc(d.Warned, about.same); i >= 0 {
			answer = d.Warned[i].Answer
			answer.Quotes = reviewer.Found(t.New, answer.Quotes)
		}
		out[reviewer.Key{Instructions: t.Instructions, Name: t.Name}] = answer
	}
	return out
}

// Passed returns the state with what the AI check let through and what was
// turned off. It is used only while the check is on for this server and may
// decide, and what is off can be read. What it promised holds without that.
func (s *Store) Passed(state gate.State) gate.State {
	state.Let, state.LetInstructions, state.Off, state.Unused = nil, nil, gate.Off{}, true
	d := s.opinions()
	let, instructions, unread := decodeLet(d.Let, d.LetInstructions)
	state.Let, state.LetInstructions = let, instructions
	c, err := ReadCheck()
	// With a record that cannot be read, nothing is used and nothing is written
	// over it. What the others promised still holds.
	if unread != nil || err != nil || !c.On(s.id) || !c.Decides {
		return state
	}
	off, err := s.Off()
	if err != nil {
		return state
	}
	state.Off, state.Unused = off, false
	return state
}

// decodeLet reads each record on its own, so that neither their number nor one
// that is damaged takes away the others. It returns those it could read, and an
// error if that is not all.
func decodeLet(tools []letText, instructions *letText) (let []gate.Let, text *gate.Let, unread error) {
	for _, l := range tools {
		c, err := catalog.New([]jsontext.Value{l.Definition})
		if err != nil || c.Tools[0].Name != l.Name {
			unread = errors.New("a passed tool cannot be read")
			continue
		}
		let = append(let, gate.Let{Tool: c.Tools[0], Over: l.Over, Ended: l.Ended})
	}
	slices.SortFunc(let, func(a, b gate.Let) int { return strings.Compare(a.Tool.Name, b.Tool.Name) })
	if instructions == nil {
		return let, nil, unread
	}
	read, err := catalog.ReadInstructions(instructions.Definition)
	if err != nil || read == nil {
		return let, nil, errors.New("the passed instructions cannot be read")
	}
	return let, &gate.Let{Tool: catalog.Tool{Definition: read}, Over: instructions.Over, Ended: instructions.Ended}, unread
}

// pass saves in d what the answer of a run lets through. said has the answers in
// the order of texts, which are what the run read. It is under the lock.
func (s *Store) pass(d *opinionsDocument, mark string, texts []gate.Text, said []opinion) {
	// The settings and the texts can have changed while the check ran.
	c, err := ReadCheck()
	if err != nil || !c.On(s.id) || !c.Decides {
		return
	}
	state, _, err := load(s)
	if err != nil || state.Unused {
		return
	}
	full := len(d.Stopped) >= maxStopped || len(d.Let) >= maxRecords
	verdicts := make([]gate.Verdict, len(texts))
	for i, t := range texts {
		verdicts[i] = gate.Verdict{Fine: !said[i].Raises(), Stopped: !t.InUse && (full || slices.Contains(d.Stopped, idOf(said[i])))}
	}
	let, instructions, stopped := state.Pass(texts, verdicts)
	for _, t := range stopped {
		if id := (textID{t.Instructions, t.Name, t.Is}); len(d.Stopped) < maxStopped && !slices.Contains(d.Stopped, id) {
			d.Stopped = append(d.Stopped, id)
		}
	}
	// The answer covers exactly what was read. If the server sent something else
	// meanwhile, the check reads the new combination first.
	if _, _, about := checkQuestion(state); markOf(d.Program, about) != mark {
		return
	}
	d.Decided, d.Let, d.LetInstructions = mark, nil, nil
	for _, l := range let {
		d.Let = append(d.Let, letText{l.Tool.Name, l.Tool.Definition, l.Over, l.Ended})
	}
	if instructions != nil {
		d.LetInstructions = &letText{Definition: instructions.Tool.Definition, Over: instructions.Over, Ended: instructions.Ended}
	}
}
