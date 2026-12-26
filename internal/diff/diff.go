// Package diff compares two tool lists and the instructions that come with
// them. It does no I/O and draws no conclusions about why something changed.
package diff

import (
	"bytes"
	"encoding/json/jsontext"
	"strconv"

	"github.com/alx-chuong/mcpstet/internal/catalog"
)

// Kind describes what happened to the value at a path.
type Kind string

const (
	Added    Kind = "added"
	Removed  Kind = "removed"
	Modified Kind = "modified"
)

// Change is one difference inside a tool. An empty path is the whole tool.
// Before or After is nil when that side does not exist.
type Change struct {
	Tool          string
	Kind          Kind
	Path          jsontext.Pointer
	Category      string
	ModelText     bool
	Before, After jsontext.Value
}

// TextChange is a change to text outside any tool. Before or After is nil
// when that side has none.
type TextChange struct {
	Kind          Kind
	Before, After jsontext.Value
}

// Counts are in tools, however many fields changed in each.
type Counts struct {
	Added     int `json:"added"`
	Removed   int `json:"removed"`
	Modified  int `json:"modified"`
	Unchanged int `json:"unchanged"`
}

// Result lists changes by tool name, then by path. Object fields are in key
// order and array items in index order. Instructions is nil when the server's
// instructions are the same.
type Result struct {
	Counts       Counts
	Instructions *TextChange
	Changes      []Change
}

// Match reports whether the two lists and their instructions are the same.
func (r Result) Match() bool { return r.Instructions == nil && len(r.Changes) == 0 }

// Compare finds every difference between two tool lists and their
// instructions.
func Compare(before, after *catalog.Catalog) Result {
	var r Result
	if !bytes.Equal(before.Instructions, after.Instructions) {
		r.Instructions = &TextChange{kindOf(before.Instructions, after.Instructions), before.Instructions, after.Instructions}
	}
	merge(before.Tools, after.Tools, func(t catalog.Tool) string { return t.Name },
		func(name string, old, new *catalog.Tool) {
			switch {
			case old == nil:
				r.Counts.Added++
				r.add(name, "", nil, new.Definition)
			case new == nil:
				r.Counts.Removed++
				r.add(name, "", old.Definition, nil)
			case old.Fingerprint == new.Fingerprint:
				r.Counts.Unchanged++
			default:
				r.Counts.Modified++
				r.compare(name, "", old.Definition, new.Definition)
			}
		})
	return r
}

// Values finds every difference between two values at path. Either can be nil,
// but not both.
func Values(path jsontext.Pointer, before, after jsontext.Value) []Change {
	var r Result
	switch {
	case bytes.Equal(before, after):
	case before == nil || after == nil:
		r.add("", path, before, after)
	default:
		r.compare("", path, before, after)
	}
	return r.Changes
}

// compare records the differences between two values that are not equal.
func (r *Result) compare(tool string, path jsontext.Pointer, before, after jsontext.Value) {
	switch {
	case before.Kind() == '{' && after.Kind() == '{':
		merge(catalog.Members(before), catalog.Members(after), func(m catalog.Member) string { return m.Key },
			func(key string, old, new *catalog.Member) {
				switch {
				case old == nil:
					r.add(tool, path.AppendToken(key), nil, new.Value)
				case new == nil:
					r.add(tool, path.AppendToken(key), old.Value, nil)
				case !bytes.Equal(old.Value, new.Value):
					r.compare(tool, path.AppendToken(key), old.Value, new.Value)
				}
			})
		return
	case before.Kind() == '[' && after.Kind() == '[':
		old, new := catalog.Items(before), catalog.Items(after)
		if len(old) == len(new) {
			for i := range old {
				if !bytes.Equal(old[i], new[i]) {
					r.compare(tool, path.AppendToken(strconv.Itoa(i)), old[i], new[i])
				}
			}
			return
		}
	}
	r.add(tool, path, before, after)
}

func (r *Result) add(tool string, path jsontext.Pointer, before, after jsontext.Value) {
	key := path.LastToken()
	r.Changes = append(r.Changes, Change{
		Tool:      tool,
		Kind:      kindOf(before, after),
		Path:      path,
		Category:  category(path),
		ModelText: hasText(key, before) || hasText(key, after),
		Before:    before,
		After:     after,
	})
}

// kindOf names what happened between two sides that differ.
func kindOf(before, after jsontext.Value) Kind {
	switch {
	case before == nil:
		return Added
	case after == nil:
		return Removed
	}
	return Modified
}

func category(path jsontext.Pointer) string {
	for field := range path.Tokens() {
		switch field {
		case "description", "annotations":
			return field
		case "inputSchema":
			return "input schema"
		case "outputSchema":
			return "output schema"
		}
		return "other"
	}
	return "tool"
}

// hasText reports whether v is, or contains, a string under a description or
// title key. A model reads that text wherever it sits. The value must be a
// string because a parameter can itself be named "description".
func hasText(key string, v jsontext.Value) bool {
	switch v.Kind() {
	case '"':
		return key == "description" || key == "title"
	case '{':
		for _, m := range catalog.Members(v) {
			if hasText(m.Key, m.Value) {
				return true
			}
		}
	case '[':
		for _, item := range catalog.Items(v) {
			if hasText("", item) {
				return true
			}
		}
	}
	return false
}
