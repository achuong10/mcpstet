package ability

import (
	"bytes"
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"

	"github.com/alx-chuong/mcpstet/internal/catalog"
	"github.com/alx-chuong/mcpstet/internal/diff"
	"github.com/alx-chuong/mcpstet/internal/words"
)

const inputSchema = jsontext.Pointer("/inputSchema")

// schemas compares the input rules of two versions of a tool.
type schemas struct {
	*comparison
	old, new jsontext.Value
	// sound is the answer of canTighten once it is known.
	sound *bool
}

// difference says what changed in one rule. It follows the name of the input.
type difference struct {
	what  string
	names []string
}

// addSchema describes the change from one input schema to another. A catalog
// takes no tool without one.
func (c *comparison) addSchema(old, new jsontext.Value) {
	s := &schemas{comparison: c, old: old, new: new}
	s.compare(inputSchema, "", old, new, true)
}

// compare describes the changes between two versions of one schema. name is how
// a reader knows it, and plain reports whether every schema above it holds only
// rules that are understood.
func (s *schemas) compare(path jsontext.Pointer, name string, old, new jsontext.Value, plain bool) {
	plain = plain && understood(old) && understood(new)
	// Only a stricter rule can be undone by the others, so those wait.
	type stricter struct {
		path jsontext.Pointer
		new  jsontext.Value
		difference
	}
	var waiting []stricter
	undone := false
	more := func(paths []jsontext.Pointer, d difference) {
		undone = true
		s.addDifference(AcceptsMore, paths, name, d)
	}

	requiredPath := path.AppendToken("required")
	wasRequired, wasValid := stringList(field(old, "required"))
	isRequired, isValid := stringList(field(new, "required"))
	explained := false         // whether a line covers the change of required
	added := map[string]bool{} // the inputs with a new-input line
	additional := field(new, "additionalProperties")
	closed := additional != nil && additional.Kind() == 'f'

	for _, p := range pairs(old, new) {
		at := path.AppendToken(p.key)
		switch {
		case isNote(p.key) && isString(p.old) && isString(p.new):
			s.addTexts(at, p.old, p.new)

		case p.key == "properties" && isProperties(p.old) && isProperties(p.new):
			if p.old == nil && len(catalog.Members(p.new)) == 0 || p.new == nil && len(catalog.Members(p.old)) == 0 {
				s.unclear(at, p.old, p.new)
				undone = true
				continue
			}
			for _, input := range pairs(p.old, p.new) {
				at := at.AppendToken(input.key)
				switch {
				case input.old == nil:
					undone = true
					added[input.key] = true
					paths := []jsontext.Pointer{at}
					required := isRequired[input.key]
					if required && wasValid && !wasRequired[input.key] {
						paths = append(paths, requiredPath)
						explained = true
					}
					s.addInput(paths, join(name, input.key), input.key, input.new, required)
				case input.new == nil:
					s.addTexts(at, input.old, nil)
					waiting = append(waiting, stricter{at, nil, difference{"no longer takes %q", []string{input.key}}})
					undone = undone || !closed
				case input.old.Kind() == '{' && input.new.Kind() == '{':
					s.compare(at, join(name, input.key), input.old, input.new, plain)
				default:
					s.unclear(at, input.old, input.new)
					undone = true
				}
			}

		case p.key == "items" && p.old != nil && p.new != nil && p.old.Kind() == '{' && p.new.Kind() == '{':
			s.compare(at, name+"[]", p.old, p.new, plain)

		case p.key == "required" && wasValid && isValid:
			// The names are in a list, so its texts are compared as one.
			s.addTexts(at, p.old, p.new)
			for _, m := range sorted(isRequired) {
				// Its new-input line says so. Properties come before required.
				if wasRequired[m] || added[m] {
					continue
				}
				s.add(MustSend, []jsontext.Pointer{at}, "now requires %q", join(name, m))
				explained = true
			}
			for _, m := range sorted(wasRequired) {
				if !isRequired[m] {
					more([]jsontext.Pointer{at}, difference{"no longer requires %q", []string{m}})
					explained = true
				}
			}
			if !explained {
				s.add(Unclear, []jsontext.Pointer{at}, "input rules changed: %q", string(at))
				undone = true
			}

		default:
			looser, tighter := rule(p.key, p.old, p.new)
			if looser == nil && tighter == nil {
				s.unclear(at, p.old, p.new)
				undone = true
				continue
			}
			for _, change := range diff.Values(at, p.old, p.new) {
				s.addTexts(change.Path, change.Before, change.After)
			}
			if looser != nil {
				more([]jsontext.Pointer{at}, *looser)
			}
			if tighter != nil {
				waiting = append(waiting, stricter{at, p.new, *tighter})
			}
		}
	}
	for _, w := range waiting {
		if !undone && plain && s.canTighten() {
			s.addDifference(AcceptsLess, []jsontext.Pointer{w.path}, name, w.difference)
		} else {
			s.changed(Unclear, "input rules changed: ", w.path, w.new)
		}
	}
}

// addDifference adds a line about one rule of the input called name.
func (s *schemas) addDifference(kind Kind, paths []jsontext.Pointer, name string, d difference) {
	what := "accepts more: "
	if kind == AcceptsLess {
		what = "accepts less: "
	}
	names := d.names
	if name != "" {
		what += "%q "
		names = append([]string{name}, names...)
	}
	s.add(kind, paths, what+d.what, names...)
}

// unclear adds a line for every difference that no rule explains. A changed
// note needs none, because the line about text explains it.
func (s *schemas) unclear(path jsontext.Pointer, old, new jsontext.Value) {
	for _, change := range diff.Values(path, old, new) {
		s.addTexts(change.Path, change.Before, change.After)
		if !(isString(change.Before) && isString(change.After) && isNotePath(change.Path)) {
			s.changed(Unclear, "input rules changed: ", change.Path, change.After)
		}
	}
}

// addInput adds the line about a new input. key is its own name, and name also
// says where it is.
func (s *schemas) addInput(paths []jsontext.Pointer, name, key string, schema jsontext.Value, required bool) {
	kind, description := "unknown type", ""
	rest := 0
	if looksLikeText(key) {
		s.texts = append(s.texts, place{path: paths[0], listed: true, after: key})
	}
	if schema.Kind() != '{' {
		rest = leaves(schema)
		s.addInside(paths[0], schema)
	} else {
		for _, m := range catalog.Members(schema) {
			if m.Key == "type" {
				if types := typeList(m.Value); types != nil {
					kind = strings.Join(types, " or ")
					continue
				}
			}
			if m.Key == "description" && m.Value.Kind() == '"' {
				description = catalog.Text(m.Value)
				continue
			}
			rest += leaves(m.Value)
			s.addTexts(paths[0].AppendToken(m.Key), nil, m.Value)
		}
	}
	when := "optional"
	if required {
		when = "required"
	}
	l := line{Line: Line{Kind: NewInput, Tool: s.tool, Paths: paths, What: "new input %q, " + kind + ", " + when, Names: []string{name}}}
	if added := appendStretch(nil, description, 0, len(description)); added != nil {
		s.quote(&l, description, added)
		s.fresh.add(description)
		if l.Words = Words(description); l.Words <= MaxNew {
			l.Texts = []ChangedText{{Path: paths[0].AppendToken("description"), After: description, Edits: []words.Edit{{NewEnd: len(description)}}}}
		}
	}
	if rest > 0 {
		l.Rest = "and " + plural(rest, "more value")
	}
	s.lines = append(s.lines, l)
}

// addInside notes the texts in a value whose own name is noted already.
func (s *schemas) addInside(path jsontext.Pointer, v jsontext.Value) {
	s.texts = append(s.texts, textsIn(path, "", v)...)
}

// canTighten reports whether a stricter rule can be trusted to accept less, as
// far as that depends on the two schemas as a whole.
func (s *schemas) canTighten() bool {
	if s.sound == nil {
		sound := !hasReference(s.old) && !hasReference(s.new) &&
			bytes.Equal(field(s.old, "$schema"), field(s.new, "$schema")) && valid(s.old)
		s.sound = &sound
	}
	return *s.sound
}

// understood reports whether a schema holds only rules that are compared, and
// notes that change nothing about them.
func understood(schema jsontext.Value) bool {
	for _, m := range catalog.Members(schema) {
		switch m.Key {
		case "title", "description", "default", "examples", "deprecated", "readOnly", "writeOnly", "$comment", "items":
		case "$schema":
			if m.Value.Kind() != '"' || !knownDraft(catalog.Text(m.Value)) {
				return false
			}
		default:
			if !isRule(m.Key) {
				return false
			}
		}
	}
	return true
}

// knownDraft reports whether a draft reads the compared rules as this package
// does.
func knownDraft(uri string) bool {
	uri = strings.TrimSuffix(uri, "#")
	uri = strings.TrimPrefix(strings.TrimPrefix(uri, "https://"), "http://")
	switch uri {
	case "json-schema.org/draft-06/schema", "json-schema.org/draft-07/schema",
		"json-schema.org/draft/2019-09/schema", "json-schema.org/draft/2020-12/schema":
		return true
	}
	return false
}

func hasReference(v jsontext.Value) bool {
	found := false
	catalog.Walk(v, func(path []string, _ jsontext.Value) {
		if len(path) > 0 {
			switch path[len(path)-1] {
			case "$ref", "$dynamicRef", "$recursiveRef":
				found = true
			}
		}
	})
	return found
}

// shape says where a keyword holds other schemas.
type shape int

const (
	noSchema  shape = iota
	oneSchema       // the value is one, or a list of them
	someNamed       // each field of the value is one
)

func shapeOf(keyword string) shape {
	switch keyword {
	case "items", "prefixItems", "additionalItems", "unevaluatedItems", "contains",
		"additionalProperties", "unevaluatedProperties", "propertyNames",
		"anyOf", "oneOf", "allOf", "not", "if", "then", "else", "contentSchema":
		return oneSchema
	case "properties", "patternProperties", "$defs", "definitions", "dependentSchemas", "dependencies":
		return someNamed
	}
	return noSchema
}

// valid reports whether every compared rule in a schema, and in all schemas
// inside it, has a value that a strict client takes. The same goes for every
// keyword that holds one schema or a list of them.
func valid(schema jsontext.Value) bool {
	if schema.Kind() != '{' {
		return true
	}
	for _, m := range catalog.Members(schema) {
		if (isRule(m.Key) || m.Key == "items") && !isValid(m.Key, m.Value) {
			return false
		}
		inside := []jsontext.Value{m.Value}
		switch shape := shapeOf(m.Key); {
		case shape == noSchema:
			continue
		case shape == oneSchema:
			if m.Value.Kind() == '[' {
				inside = catalog.Items(m.Value)
			}
			if !holdsSchemas(m.Key, m.Value.Kind() == '[', inside) {
				return false
			}
		case m.Value.Kind() == '[':
			inside = catalog.Items(m.Value)
		case shape == someNamed && m.Value.Kind() == '{':
			inside = nil
			for _, m := range catalog.Members(m.Value) {
				inside = append(inside, m.Value)
			}
		}
		if !slices.ContainsFunc(inside, func(v jsontext.Value) bool { return !valid(v) }) {
			continue
		}
		return false
	}
	return true
}

// holdsSchemas reports whether a keyword of the shape oneSchema can have this
// value: one schema, or a list of them that is not empty. Only items can be
// either, as drafts before 2020-12 let it be a list.
func holdsSchemas(keyword string, isList bool, inside []jsontext.Value) bool {
	switch keyword {
	case "anyOf", "oneOf", "allOf", "prefixItems":
		if !isList {
			return false
		}
	case "items":
	default:
		if isList {
			return false
		}
	}
	return len(inside) > 0 && !slices.ContainsFunc(inside, func(v jsontext.Value) bool {
		kind := v.Kind()
		return kind != '{' && kind != 't' && kind != 'f'
	})
}

// isNotePath reports whether path leads to a note of a schema, and not to an
// input or a value that has the same name.
func isNotePath(path jsontext.Pointer) bool {
	tokens := slices.Collect(path.Tokens())[1:]
	for len(tokens) > 1 {
		switch shapeOf(tokens[0]) {
		case noSchema:
			return false
		case someNamed:
			tokens = tokens[1:]
		case oneSchema:
			if tokens[1] != "" && strings.Trim(tokens[1], "0123456789") == "" {
				tokens = tokens[1:]
			}
		}
		if len(tokens) > 0 {
			tokens = tokens[1:]
		}
	}
	return len(tokens) == 1 && isNote(tokens[0])
}

func isNote(key string) bool { return key == "title" || key == "description" || key == "$comment" }

// isString reports whether a value is missing or a string.
func isString(v jsontext.Value) bool { return v == nil || v.Kind() == '"' }

func isProperties(v jsontext.Value) bool { return v == nil || v.Kind() == '{' }

// join returns the name of an input inside another one.
func join(name, key string) string {
	if name == "" {
		return key
	}
	return name + "." + key
}

// pair is a field that differs between two objects. A missing one is nil.
type pair struct {
	key      string
	old, new jsontext.Value
}

// pairs returns the fields that differ, by key. Either object can be nil.
func pairs(old, new jsontext.Value) []pair {
	var out []pair
	at := map[string]int{}
	if old != nil {
		for _, m := range catalog.Members(old) {
			at[m.Key] = len(out)
			out = append(out, pair{key: m.Key, old: m.Value})
		}
	}
	if new != nil {
		for _, m := range catalog.Members(new) {
			if i, ok := at[m.Key]; ok {
				out[i].new = m.Value
			} else {
				out = append(out, pair{key: m.Key, new: m.Value})
			}
		}
	}
	out = slices.DeleteFunc(out, func(p pair) bool { return p.old != nil && p.new != nil && bytes.Equal(p.old, p.new) })
	slices.SortFunc(out, func(a, b pair) int { return strings.Compare(a.key, b.key) })
	return out
}

// leaves counts the values in v that hold no others.
func leaves(v jsontext.Value) int {
	n := 0
	catalog.Walk(v, func(_ []string, v jsontext.Value) {
		switch v.Kind() {
		case '{', '[':
			if len(v) > 2 {
				return
			}
		}
		n++
	})
	return n
}

func sorted(set map[string]bool) []string {
	var out []string
	for name := range set {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

// quoted returns the first of some values, and how many more there are.
func quoted(values []jsontext.Value) (what string, names []string) {
	what, names = value(values[0])
	if len(values) > 1 {
		what += fmt.Sprintf(" and %d more", len(values)-1)
	}
	return what, names
}
