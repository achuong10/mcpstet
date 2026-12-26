package ability

import (
	"encoding/json/jsontext"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/alx-chuong/mcpstet/internal/catalog"
)

// sense says which way a rule gets looser.
type sense int

const (
	otherRule sense = iota
	upper           // a higher number accepts more
	lower           // a lower number accepts more
	fixed           // only a missing one accepts more
)

func senseOf(keyword string) sense {
	switch keyword {
	case "maximum", "exclusiveMaximum", "maxLength", "maxItems", "maxProperties":
		return upper
	case "minimum", "exclusiveMinimum", "minLength", "minItems", "minProperties":
		return lower
	case "pattern", "const", "multipleOf":
		return fixed
	}
	return otherRule
}

// isRule reports whether changes of a keyword are compared.
func isRule(keyword string) bool {
	switch keyword {
	case "required", "enum", "type", "uniqueItems", "additionalProperties", "properties":
		return true
	}
	return senseOf(keyword) != otherRule
}

// rule compares two values of a keyword, of which one can be nil. It returns
// how the rule got looser and how it got stricter, or neither if that is not
// clear.
func rule(keyword string, old, new jsontext.Value) (looser, stricter *difference) {
	if old != nil && !isValid(keyword, old) || new != nil && !isValid(keyword, new) {
		return nil, nil
	}
	whole := func(old, new string, names ...string) *difference {
		return &difference{keyword + " " + old + ", now " + new, names}
	}
	values := func() *difference {
		was, names := value(old)
		is, more := value(new)
		return whole(was, is, append(names, more...)...)
	}
	switch keyword {
	case "enum":
		return enum(old, new, whole)

	case "type":
		was, is := typeList(old), typeList(new)
		text := func(types []string) string {
			if types == nil {
				return "none"
			}
			return strings.Join(types, " or ")
		}
		d := whole(text(was), text(is))
		// A missing type takes everything.
		switch {
		case new == nil || old != nil && slices.ContainsFunc(is, func(t string) bool { return !takes(was, t) }):
			return d, nil
		case old == nil || slices.ContainsFunc(was, func(t string) bool { return !takes(is, t) }):
			return nil, d
		}

	case "uniqueItems":
		was, is := old != nil && old.Kind() == 't', new != nil && new.Kind() == 't'
		if was && !is {
			return values(), nil
		}
		if is && !was {
			return nil, values()
		}

	case "additionalProperties":
		text := func(v jsontext.Value) string {
			if v != nil && v.Kind() == '{' {
				return "a schema"
			}
			text, _ := value(v)
			return text
		}
		was, is := old != nil && old.Kind() == 'f', new != nil && new.Kind() == 'f'
		if was && !is {
			return whole(text(old), text(new)), nil
		}
		if is && !was {
			return nil, whole(text(old), text(new))
		}

	default:
		sense := senseOf(keyword)
		switch {
		case sense == otherRule:
		case new == nil:
			return values(), nil
		case old == nil:
			return nil, values()
		case sense != fixed:
			was, _ := number(old)
			is, _ := number(new)
			if was != is {
				if (is > was) == (sense == upper) {
					return values(), nil
				}
				return nil, values()
			}
		}
	}
	return nil, nil
}

func enum(old, new jsontext.Value, whole func(old, new string, names ...string) *difference) (looser, stricter *difference) {
	if old == nil {
		what, names := quoted(catalog.Items(new))
		return nil, whole("none", what, names...)
	}
	if new == nil {
		what, names := quoted(catalog.Items(old))
		return whole(what, "none", names...), nil
	}
	missing := func(from, in jsontext.Value) []jsontext.Value {
		has := map[string]bool{}
		for _, v := range catalog.Items(in) {
			has[canonical(v)] = true
		}
		return slices.DeleteFunc(catalog.Items(from), func(v jsontext.Value) bool { return has[canonical(v)] })
	}
	if added := missing(new, old); len(added) > 0 {
		what, names := quoted(added)
		looser = &difference{"enum adds " + what, names}
	}
	if removed := missing(old, new); len(removed) > 0 {
		what, names := quoted(removed)
		stricter = &difference{"enum removes " + what, names}
	}
	return looser, stricter
}

// isValid reports whether a compared keyword, or items, has a value that a
// strict client takes.
func isValid(keyword string, v jsontext.Value) bool {
	kind := v.Kind()
	isBool := kind == 't' || kind == 'f'
	switch keyword {
	case "required":
		_, ok := stringList(v)
		return ok
	case "enum":
		if kind != '[' {
			return false
		}
		seen := map[string]bool{}
		for _, item := range catalog.Items(v) {
			key := canonical(item)
			if seen[key] {
				return false
			}
			seen[key] = true
		}
		return len(seen) > 0
	case "type":
		return typeList(v) != nil
	case "uniqueItems":
		return isBool
	case "additionalProperties":
		return isBool || kind == '{'
	case "items":
		return isBool || kind == '{' || kind == '['
	case "properties":
		return kind == '{' && !slices.ContainsFunc(catalog.Members(v), func(m catalog.Member) bool {
			kind := m.Value.Kind()
			return kind != '{' && kind != 't' && kind != 'f'
		})
	case "const":
		return true
	case "pattern":
		return kind == '"' && isPattern(catalog.Text(v))
	}
	n, ok := number(v)
	switch keyword {
	case "maximum", "exclusiveMaximum", "minimum", "exclusiveMinimum":
		return ok
	case "multipleOf":
		return ok && n > 0
	}
	return ok && n >= 0 && n == math.Trunc(n)
}

// isPattern reports whether every client reads a pattern in the same way.
func isPattern(s string) bool {
	if _, err := regexp.Compile(s); err != nil || strings.Contains(s, "(?") {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' {
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i+1:])
		if (unicode.IsLetter(r) || unicode.IsDigit(r)) && !strings.ContainsRune("dDwWsSbBnrtfv", r) {
			return false
		}
		i += size
	}
	return true
}

// number returns a number as a 64-bit float, if it is one that is finite.
func number(v jsontext.Value) (float64, bool) {
	if v.Kind() != '0' {
		return 0, false
	}
	n, err := strconv.ParseFloat(string(v), 64)
	return n, err == nil
}

// typeList returns the types that a value of the type keyword names, or nil if
// it is not valid.
func typeList(v jsontext.Value) []string {
	if v == nil {
		return nil
	}
	items := []jsontext.Value{v}
	if v.Kind() == '[' {
		items = catalog.Items(v)
	}
	var out []string
	for _, item := range items {
		if item.Kind() != '"' {
			return nil
		}
		name := catalog.Text(item)
		switch name {
		case "string", "number", "integer", "boolean", "object", "array", "null":
		default:
			return nil
		}
		if slices.Contains(out, name) {
			return nil
		}
		out = append(out, name)
	}
	return out
}

// takes reports whether a list of types covers another type.
func takes(types []string, t string) bool {
	return slices.Contains(types, t) || t == "integer" && slices.Contains(types, "number")
}

// stringList returns the strings of an array of different strings. A missing
// array is an empty one.
func stringList(v jsontext.Value) (set map[string]bool, ok bool) {
	set = map[string]bool{}
	if v == nil {
		return set, true
	}
	if v.Kind() != '[' {
		return set, false
	}
	for _, item := range catalog.Items(v) {
		if item.Kind() != '"' {
			return map[string]bool{}, false
		}
		s := catalog.Text(item)
		if set[s] {
			return map[string]bool{}, false
		}
		set[s] = true
	}
	return set, true
}

// canonical returns the same text for values that JSON Schema calls equal, such
// as 1 and 1.0. Numbers that are equal as 64-bit floats count as equal.
func canonical(v jsontext.Value) string {
	var out strings.Builder
	switch v.Kind() {
	case '{':
		out.WriteByte('{')
		for _, m := range catalog.Members(v) {
			out.WriteString(strconv.Quote(m.Key) + ":" + canonical(m.Value) + ",")
		}
		out.WriteByte('}')
	case '[':
		out.WriteByte('[')
		for _, item := range catalog.Items(v) {
			out.WriteString(canonical(item) + ",")
		}
		out.WriteByte(']')
	case '0':
		if n, ok := number(v); ok {
			return strconv.FormatFloat(n+0, 'g', -1, 64)
		}
		return string(v)
	default:
		return string(v)
	}
	return out.String()
}
