// Package diff compares two tool lists. It does no I/O and draws no
// conclusions about why something changed.
package diff

import (
	"bytes"
	"encoding/json/jsontext"
	"strconv"

	"github.com/achuong10/mcpstet/internal/catalog"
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

// Counts are in tools, however many fields changed in each.
type Counts struct {
	Added     int `json:"added"`
	Removed   int `json:"removed"`
	Modified  int `json:"modified"`
	Unchanged int `json:"unchanged"`
}

// Result lists changes by tool name, then by path. Object fields are in key
// order and array items in index order.
type Result struct {
	Counts  Counts
	Changes []Change
}

// Match reports whether the two lists are the same.
func (r Result) Match() bool { return len(r.Changes) == 0 }

// Compare finds every difference between two tool lists.
func Compare(before, after *catalog.Catalog) Result {
	var r Result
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
	kind := Modified
	if before == nil {
		kind = Added
	} else if after == nil {
		kind = Removed
	}
	key := path.LastToken()
	r.Changes = append(r.Changes, Change{
		Tool:      tool,
		Kind:      kind,
		Path:      path,
		Category:  category(path),
		ModelText: hasText(key, before) || hasText(key, after),
		Before:    before,
		After:     after,
	})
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
