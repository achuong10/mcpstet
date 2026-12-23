// Package jsonedit finds and changes single values inside JSON text and leaves
// every other byte as it was.
package jsonedit

import (
	"bytes"
	"cmp"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
)

// Span is a range of bytes that holds one JSON value.
type Span struct{ Start, End int }

// Of returns the bytes of the span.
func (s Span) Of(data []byte) jsontext.Value { return jsontext.Value(data[s.Start:s.End:s.End]) }

// Member is one field of an object. Start is where its name begins.
type Member struct {
	Name  string
	Start int
	Value Span
}

// Whole returns the span of the only value in data. It rejects duplicate keys
// anywhere, but not invalid UTF-8, which the caller must check if it matters.
func Whole(data []byte) (Span, error) {
	d := decoder(data)
	v, err := d.ReadValue()
	if err != nil {
		return Span{}, noEOF(err)
	}
	end := int(d.InputOffset())
	if _, err := d.ReadToken(); err != io.EOF {
		return Span{}, errors.New("unexpected data after the JSON value")
	}
	return Span{end - len(v), end}, nil
}

// Object returns the members of the object at a span.
func Object(data []byte, at Span) ([]Member, error) {
	if at.Of(data).Kind() != '{' {
		return nil, errors.New("not a JSON object")
	}
	var members []Member
	name := Member{}
	err := each(data, at, func(i int, v Span) error {
		if i%2 == 0 {
			text, err := unquote(v.Of(data))
			name = Member{Name: text, Start: v.Start}
			return err
		}
		name.Value = v
		members = append(members, name)
		return nil
	})
	return members, err
}

// Array returns the spans of the items of the array at a span.
func Array(data []byte, at Span) ([]Span, error) {
	if at.Of(data).Kind() != '[' {
		return nil, errors.New("not a JSON array")
	}
	var items []Span
	err := each(data, at, func(_ int, v Span) error {
		items = append(items, v)
		return nil
	})
	return items, err
}

// Field returns the value of a member by name.
func Field(members []Member, name string) (Span, bool) {
	if i := index(members, name); i >= 0 {
		return members[i].Value, true
	}
	return Span{}, false
}

// Lookalike returns an error if a member has one of the names in other
// letters, such as Tools for tools. Some parsers take the two for the same.
func Lookalike(members []Member, names ...string) error {
	for _, m := range members {
		for _, name := range names {
			if m.Name != name && strings.EqualFold(m.Name, name) {
				return fmt.Errorf("%q could be read as %q", m.Name, name)
			}
		}
	}
	return nil
}

// Find follows member names from the only value in data. It reports false when
// one is missing.
func Find(data []byte, path ...string) (Span, bool, error) {
	at, err := Whole(data)
	if err != nil {
		return Span{}, false, err
	}
	for i, name := range path {
		members, err := Object(data, at)
		if err != nil {
			return Span{}, false, fmt.Errorf("%q: %w", path[:i], err)
		}
		next, ok := Field(members, name)
		if !ok {
			return Span{}, false, nil
		}
		at = next
	}
	return at, true, nil
}

// Replace puts value in place of a span.
func Replace(data []byte, at Span, value []byte) []byte {
	return slices.Concat(data[:at.Start], value, data[at.End:])
}

// Edit puts With in place of a span.
type Edit struct {
	Span
	With []byte
}

// Apply makes several edits at once. An edit inside the span of another is
// left out.
func Apply(data []byte, edits []Edit) []byte {
	// The outer one of two that start together comes first.
	slices.SortFunc(edits, func(a, b Edit) int { return cmp.Or(a.Start-b.Start, b.End-a.End) })
	var out []byte
	done := 0
	for _, e := range edits {
		if e.Start < done {
			continue
		}
		out = append(append(out, data[done:e.Start]...), e.With...)
		done = e.End
	}
	return append(out, data[done:]...)
}

// Cut returns the edits that take items out of an array, with their commas.
// items are the spans of all its items.
func Cut(items []Span, drop func(i int) bool) []Edit {
	var cuts []Edit
	kept := false
	for i, item := range items {
		switch {
		case !drop(i):
			kept = true
			continue
		case kept:
			item.Start = items[i-1].End
		case i+1 < len(items):
			item.End = items[i+1].Start
		}
		cuts = append(cuts, Edit{Span: item})
	}
	return cuts
}

// Set replaces a member of the object at a span, or adds it at the end with
// the spacing the other members have. [Remove] undoes adding, byte for byte.
func Set(data []byte, at Span, name string, value []byte) ([]byte, error) {
	members, err := Object(data, at)
	if err != nil {
		return nil, err
	}
	if v, ok := Field(members, name); ok {
		return Replace(data, v, value), nil
	}
	quoted, err := jsontext.AppendQuote(nil, name)
	if err != nil {
		return nil, err
	}
	member := slices.Concat(quoted, []byte(": "), value)
	if len(members) == 0 {
		return slices.Concat(data[:at.Start+1], member, data[at.Start+1:]), nil
	}
	end := members[len(members)-1].Value.End
	spacing := data[at.Start+1 : members[0].Start]
	return slices.Concat(data[:end], []byte(","), spacing, member, data[end:]), nil
}

// Remove takes a member out of the object at a span. A missing one is fine.
func Remove(data []byte, at Span, name string) ([]byte, error) {
	members, err := Object(data, at)
	if err != nil {
		return nil, err
	}
	i := index(members, name)
	switch {
	case i < 0:
		return data, nil
	case len(members) == 1 && members[0].Start == at.Start+1:
		// What is after it was there before Set added it.
		return slices.Concat(data[:members[0].Start], data[members[0].Value.End:]), nil
	case len(members) == 1:
		return Replace(data, at, []byte("{}")), nil
	case i == len(members)-1:
		return slices.Concat(data[:members[i-1].Value.End], data[members[i].Value.End:]), nil
	}
	return slices.Concat(data[:members[i].Start], data[members[i+1].Start:]), nil
}

func index(members []Member, name string) int {
	return slices.IndexFunc(members, func(m Member) bool { return m.Name == name })
}

// each visits the direct children of an object or array. Names of an object
// count as children.
func each(data []byte, at Span, visit func(i int, v Span) error) error {
	d := decoder(data[at.Start:at.End])
	if _, err := d.ReadToken(); err != nil {
		return noEOF(err)
	}
	for i := 0; ; i++ {
		if kind := d.PeekKind(); kind == '}' || kind == ']' {
			return nil
		}
		v, err := d.ReadValue()
		if err != nil {
			return noEOF(err)
		}
		end := at.Start + int(d.InputOffset())
		if err := visit(i, Span{end - len(v), end}); err != nil {
			return err
		}
	}
}

func decoder(data []byte) *jsontext.Decoder {
	return jsontext.NewDecoder(bytes.NewReader(data), jsontext.AllowInvalidUTF8(true))
}

// unquote decodes a name that may hold invalid UTF-8, which becomes U+FFFD.
func unquote(v jsontext.Value) (string, error) {
	token, err := decoder(v).ReadToken()
	if err != nil {
		return "", err
	}
	return token.String(), nil
}

func noEOF(err error) error {
	if err == io.EOF {
		return io.ErrUnexpectedEOF
	}
	return err
}
