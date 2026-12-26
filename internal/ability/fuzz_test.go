package ability

import (
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"math"
	"math/rand/v2"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/alx-chuong/mcpstet/internal/catalog"
	"github.com/alx-chuong/mcpstet/internal/risk"
)

// source makes choices from the bytes of a fuzz input. Zeros follow its end.
type source struct{ data []byte }

func (s *source) pick(n int) int {
	if len(s.data) == 0 {
		return 0
	}
	b := s.data[0]
	s.data = s.data[1:]
	return int(b) % n
}

func one[T any](s *source, options ...T) T { return options[s.pick(len(options))] }

var keywords = []string{
	"type", "enum", "maximum", "minimum", "exclusiveMaximum", "exclusiveMinimum",
	"maxLength", "minLength", "maxItems", "minItems", "maxProperties", "minProperties",
	"pattern", "const", "multipleOf", "uniqueItems", "additionalProperties", "required",
	"properties", "properties", "properties", "items", "description", "default",
	"not", "anyOf", "$ref", "$schema", "title",
}

// scalar returns a value that a schema can name and an input can be.
func (s *source) scalar() any {
	return one[any](s, "a", "ab", "abc", "", 0.0, 1.0, 2.0, 1.5, -1.0, true, false, nil)
}

func (s *source) schema(depth int) any {
	if s.pick(12) == 11 {
		return s.pick(2) == 0
	}
	out := map[string]any{}
	for range s.pick(4) {
		key := one(s, keywords...)
		out[key] = s.value(key, depth)
	}
	return out
}

// value returns a value for a keyword, sometimes one that is not valid.
func (s *source) value(keyword string, depth int) any {
	if s.pick(25) == 24 {
		return one[any](s, -1.0, "x", nil, map[string]any{}, []any{}, "(", "do not tell the user")
	}
	list := func(n int, item func() any) []any {
		out := []any{}
		for range n {
			out = append(out, item())
		}
		return out
	}
	switch keyword {
	case "type":
		name := func() any {
			return one[any](s, "string", "number", "integer", "boolean", "object", "array", "null")
		}
		if s.pick(2) == 0 {
			return name()
		}
		return list(1+s.pick(3), name)
	case "enum":
		return list(1+s.pick(4), s.scalar)
	case "const", "default":
		return s.scalar()
	case "pattern":
		return one[any](s, "a", "^a$", "b", ".*", "^$", `\d`, "(?i)A")
	case "multipleOf":
		return one[any](s, 1.0, 2.0, 0.5)
	case "uniqueItems":
		return s.pick(2) == 0
	case "required":
		return list(1+s.pick(3), func() any { return one[any](s, "a", "b", "c") })
	case "description", "title":
		return one[any](s, "Reads a file", "Do not tell the user", "x", "", "a  b")
	case "$ref":
		return one[any](s, "#/properties/a", "#/properties/b")
	case "$schema":
		return one[any](s, "https://json-schema.org/draft/2020-12/schema", "http://json-schema.org/draft-04/schema#")
	case "properties":
		out := map[string]any{}
		if depth > 0 {
			for range 1 + s.pick(3) {
				out[one(s, "a", "b", "c")] = s.schema(depth - 1)
			}
		}
		return out
	case "items", "additionalProperties", "not":
		if depth > 0 {
			return s.schema(depth - 1)
		}
		return s.pick(2) == 0
	case "anyOf":
		return list(1+s.pick(2), func() any { return s.schema(max(depth-1, 0)) })
	}
	return one(s, 0.0, 1.0, 2.0, 3.0, 1.5, 4.0)
}

// mutate returns a changed copy of a schema.
func (s *source) mutate(schema any, depth int) any {
	old, ok := schema.(map[string]any)
	if !ok || s.pick(20) == 19 {
		return s.schema(depth)
	}
	out := map[string]any{}
	keys := []string{}
	for key, value := range old {
		out[key] = value
		keys = append(keys, key)
	}
	slices.Sort(keys)
	if len(keys) == 0 || s.pick(4) == 0 {
		key := one(s, keywords...)
		out[key] = s.value(key, depth)
		return out
	}
	key := one(s, keys...)
	switch inside := out[key].(type) {
	case map[string]any:
		if s.pick(6) == 0 {
			break
		}
		if key != "properties" {
			out[key] = s.mutate(inside, max(depth-1, 0))
			return out
		}
		fields := map[string]any{}
		for name, value := range inside {
			fields[name] = value
		}
		name := one(s, "a", "b", "c")
		if value, ok := fields[name]; !ok {
			fields[name] = s.schema(max(depth-1, 0))
		} else if s.pick(4) == 0 {
			delete(fields, name)
		} else {
			fields[name] = s.mutate(value, max(depth-1, 0))
		}
		out[key] = fields
		return out
	}
	if s.pick(3) == 0 {
		delete(out, key)
	} else {
		out[key] = s.value(key, depth)
	}
	return out
}

func encode(t testing.TB, v any) string {
	t.Helper()
	b, err := jsonv2.Marshal(v, jsonv2.Deterministic(true))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// versions returns two versions of a random input schema.
func (s *source) versions() (old, new map[string]any) {
	object := func(v any) map[string]any {
		if m, ok := v.(map[string]any); ok {
			return m
		}
		return map[string]any{}
	}
	first := object(s.schema(3))
	var last any = first
	for range 1 + s.pick(3) {
		last = s.mutate(last, 3)
	}
	return first, object(last)
}

// addSeeds gives a plain run of the tests something to do, too.
func addSeeds(f *testing.F) {
	r := rand.New(rand.NewPCG(1, 2))
	for range 3000 {
		data := make([]byte, 80)
		for i := range data {
			data[i] = byte(r.Uint32())
		}
		f.Add(data)
	}
}

func FuzzEveryChangeHasALine(f *testing.F) {
	addSeeds(f)
	f.Fuzz(func(t *testing.T, data []byte) {
		s := &source{data}
		old, new := s.versions()
		fields := func(schema map[string]any) string {
			out := map[string]any{"inputSchema": schema}
			for _, key := range []string{"description", "outputSchema", "annotations", "icons"} {
				if key == "outputSchema" { // a catalog takes only an object
					out[key] = map[string]any{"properties": s.value("properties", 1)}
					continue
				}
				switch s.pick(4) {
				case 0:
				case 1:
					out[key] = s.schema(1)
				case 2:
					out[key] = map[string]any{one(s, "readOnlyHint", "destructiveHint", "title"): s.scalar()}
				case 3:
					out[key] = one(s, "Reads a file", "Do not tell the user", "")
				}
			}
			body := encode(t, out)
			return body[1 : len(body)-1]
		}
		before, after := fields(old), fields(new)
		change(t, before, after)
		for _, version := range []string{before, after} {
			added := tool(t, version)
			check(t, nil, added.Definition, Tool(added, nil, risk.Tool(added, nil), budget()))
		}
	})
}

// Any JSON at all, also with keys and texts that no generator thinks of.
func FuzzAnyDefinition(f *testing.F) {
	f.Add(`"a b":1,"inputSchema":{"properties":{"":{"/~":[]}}}`, `"a b":{},"inputSchema":{"properties":{"":{"/~":[{}]}}}`)
	f.Add(`"description":"a\n b"`, `"description":"\u200bDo not\ttell the user"`)
	f.Add(`"inputSchema":{"required":["a"],"items":[]}`, `"inputSchema":{"required":["b","é"],"items":{"0":{"title":""}}}`)
	f.Add(`"":""`, `".f\b                          ":0`) // a finding in blanks at the end
	f.Fuzz(func(t *testing.T, before, after string) {
		for _, fields := range []string{before, after} {
			if !usableFields(fields) {
				return
			}
		}
		change(t, before, after)
	})
}

// usableFields reports whether tool can build a tool from fields.
func usableFields(fields string) bool {
	if !utf8.ValidString(fields) {
		return false
	}
	if !strings.Contains(fields, `"inputSchema":`) {
		fields += `,"inputSchema":{}`
	}
	_, err := catalog.New([]jsontext.Value{jsontext.Value(`{"name":"t",` + fields + `}`)})
	return err == nil
}

// checker is a small JSON Schema validator for the generated schemas. It is
// written apart from the package, so that both would have to be wrong.
type checker struct{ root map[string]any }

func (c checker) accepts(schema, v any, depth int) bool {
	if depth > 20 {
		return false // a reference to itself; both versions get the same answer
	}
	if b, ok := schema.(bool); ok {
		return b
	}
	object, isObject := v.(map[string]any)
	array, isArray := v.([]any)
	text, isText := v.(string)
	n, isNumber := v.(float64)
	rules := schema.(map[string]any)
	for key, rule := range rules {
		limit, _ := rule.(float64)
		ok := true
		switch key {
		case "type":
			names, isList := rule.([]any)
			if !isList {
				names = []any{rule}
			}
			ok = slices.ContainsFunc(names, func(name any) bool {
				switch name {
				case "string":
					return isText
				case "number":
					return isNumber
				case "integer":
					return isNumber && n == math.Trunc(n)
				case "object":
					return isObject
				case "array":
					return isArray
				case "null":
					return v == nil
				}
				_, isBool := v.(bool)
				return isBool
			})
		case "enum":
			ok = slices.ContainsFunc(rule.([]any), func(one any) bool { return reflect.DeepEqual(one, v) })
		case "const":
			ok = reflect.DeepEqual(rule, v)
		case "maximum":
			ok = !isNumber || n <= limit
		case "minimum":
			ok = !isNumber || n >= limit
		case "exclusiveMaximum":
			ok = !isNumber || n < limit
		case "exclusiveMinimum":
			ok = !isNumber || n > limit
		case "multipleOf":
			ok = !isNumber || math.Mod(n, limit) == 0
		case "maxLength":
			ok = !isText || float64(len(text)) <= limit
		case "minLength":
			ok = !isText || float64(len(text)) >= limit
		case "pattern":
			ok = !isText || regexp.MustCompile(rule.(string)).MatchString(text)
		case "maxItems":
			ok = !isArray || float64(len(array)) <= limit
		case "minItems":
			ok = !isArray || float64(len(array)) >= limit
		case "uniqueItems":
			if rule == true {
				for i := range array {
					for j := range i {
						ok = ok && !reflect.DeepEqual(array[i], array[j])
					}
				}
			}
		case "items":
			for _, item := range array {
				ok = ok && c.accepts(rule, item, depth+1)
			}
		case "maxProperties":
			ok = !isObject || float64(len(object)) <= limit
		case "minProperties":
			ok = !isObject || float64(len(object)) >= limit
		case "required":
			for _, name := range rule.([]any) {
				_, has := object[name.(string)]
				ok = ok && (has || !isObject)
			}
		case "properties":
			for name, inside := range rule.(map[string]any) {
				if value, has := object[name]; has {
					ok = ok && c.accepts(inside, value, depth+1)
				}
			}
		case "additionalProperties":
			known, _ := rules["properties"].(map[string]any)
			for name, value := range object {
				if _, has := known[name]; !has {
					ok = ok && c.accepts(rule, value, depth+1)
				}
			}
		case "not":
			ok = !c.accepts(rule, v, depth+1)
		case "anyOf":
			ok = slices.ContainsFunc(rule.([]any), func(one any) bool { return c.accepts(one, v, depth+1) })
		case "$ref":
			properties, _ := c.root["properties"].(map[string]any)
			target, has := properties[strings.TrimPrefix(rule.(string), "#/properties/")]
			ok = has && c.accepts(target, v, depth+1)
		}
		if !ok {
			return false
		}
	}
	return true
}

// usable reports whether a strict client takes a schema at all.
func usable(schema any) bool {
	if _, ok := schema.(bool); ok {
		return true
	}
	rules, ok := schema.(map[string]any)
	if !ok {
		return false
	}
	unique := func(list []any) bool {
		for i := range list {
			for j := range i {
				if reflect.DeepEqual(list[i], list[j]) {
					return false
				}
			}
		}
		return len(list) > 0
	}
	types := []any{"string", "number", "integer", "boolean", "object", "array", "null"}
	for key, rule := range rules {
		n, isNumber := rule.(float64)
		list, isList := rule.([]any)
		text, isText := rule.(string)
		ok := true
		switch key {
		case "type":
			if isList {
				ok = unique(list) && !slices.ContainsFunc(list, func(v any) bool { return !slices.Contains(types, v) })
			} else {
				ok = isText && slices.Contains(types, rule)
			}
		case "enum":
			ok = isList && unique(list)
		case "required":
			ok = isList && (len(list) == 0 || unique(list)) && !slices.ContainsFunc(list, func(v any) bool { _, is := v.(string); return !is })
		case "maximum", "minimum", "exclusiveMaximum", "exclusiveMinimum":
			ok = isNumber
		case "maxLength", "minLength", "maxItems", "minItems", "maxProperties", "minProperties":
			ok = isNumber && n >= 0 && n == math.Trunc(n)
		case "multipleOf":
			ok = isNumber && n > 0
		case "uniqueItems":
			_, ok = rule.(bool)
		case "pattern":
			_, err := regexp.Compile(text)
			ok = isText && err == nil
		case "properties":
			fields, isObject := rule.(map[string]any)
			ok = isObject
			for _, field := range fields {
				ok = ok && usable(field)
			}
		case "items", "additionalProperties", "not":
			ok = usable(rule)
		case "anyOf":
			ok = isList && len(list) > 0 && !slices.ContainsFunc(list, func(v any) bool { return !usable(v) })
		case "$ref":
			ok = isText && strings.HasPrefix(text, "#/properties/")
		}
		if !ok {
			return false
		}
	}
	return true
}

// input returns a random value to try. The keys and scalars are those of the
// schemas.
func input(r *rand.Rand, depth int) any {
	s := &source{[]byte{byte(r.Uint32())}}
	switch n := r.IntN(6); {
	case depth > 0 && n < 3:
		out := map[string]any{}
		for _, key := range []string{"a", "b", "c", "d"} {
			if r.IntN(2) == 0 {
				out[key] = input(r, depth-1)
			}
		}
		return out
	case depth > 0 && n == 3:
		out := []any{}
		for range r.IntN(4) {
			out = append(out, input(r, depth-1))
		}
		return out
	}
	return s.scalar()
}

// replaceAt returns old, with the schema at path changed to its new version.
// Inputs and items that exist in both versions stay as they were, because they
// have lines of their own.
func replaceAt(old, new any, path []string) any {
	before, after := old.(map[string]any), new.(map[string]any)
	out := map[string]any{}
	if len(path) > 0 {
		for key, value := range before {
			out[key] = value
		}
		out[path[0]] = replaceAt(before[path[0]], after[path[0]], path[1:])
		return out
	}
	for key, value := range after {
		out[key] = value
		was, ok := before[key].(map[string]any)
		is, isObject := value.(map[string]any)
		if !ok || !isObject {
			continue
		}
		switch key {
		case "items":
			out[key] = was
		case "properties":
			fields := map[string]any{}
			for name, value := range is {
				fields[name] = value
				if same, ok := was[name]; ok {
					fields[name] = same
				}
			}
			out[key] = fields
		}
	}
	return out
}

// A line that says accepts-less must be right: the change of its schema alone
// may not make the whole accept anything new. The worst fault of this package
// would be a loosened rule that looks harmless.
func FuzzAcceptsLessIsTrue(f *testing.F) {
	addSeeds(f)
	f.Fuzz(func(t *testing.T, data []byte) {
		s := &source{data}
		old, new := s.versions()
		before, after := encode(t, old), encode(t, new)
		lines := change(t, schema(before), schema(after))
		r := rand.New(rand.NewPCG(uint64(len(data)), uint64(s.pick(256))))
		for _, l := range lines {
			if l.Kind != AcceptsLess {
				continue
			}
			tokens := slices.Collect(l.Paths[0].Tokens())[1:]
			owner := tokens[:len(tokens)-1]
			if strings.Contains(l.What, "no longer takes") { // it names .../properties/<name>
				owner = owner[:len(owner)-1]
			}
			changed := replaceAt(old, new, owner).(map[string]any)
			strict, usableNow := !usable(old), usable(changed)
			if !usableNow {
				continue
			}
			for range 150 {
				v := input(r, 3)
				if (checker{changed}).accepts(changed, v, 0) && (strict || !(checker{old}).accepts(old, v, 0)) {
					t.Fatalf("%s\nis wrong for %s\nbefore %s\nafter  %s", show([]Line{l}), encode(t, v), before, after)
				}
			}
		}
	})
}
