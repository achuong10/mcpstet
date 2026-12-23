package main

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"regexp/syntax"
	"slices"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
)

const (
	// wantInputs is how many inputs to check for each tool, and maxTries how
	// many to make for them.
	wantInputs = 200
	maxTries   = 1000
	maxNesting = 8
)

// acceptsLess looks for an input that the new schema accepts and the old one
// refuses. It shares no code with internal/ability. inputs is how many it
// checked, and proof is the input that shows it, or nil. If it could not check
// any, unchecked says why.
func acceptsLess(before, after jsontext.Value, r *rand.Rand) (inputs int, proof any, unchecked string) {
	defer func() {
		// A fault of the validator on a schema of a real server.
		if recover() != nil {
			inputs, proof, unchecked = 0, nil, "the validator failed"
		}
	}()
	if other(before) || other(after) {
		return 0, nil, "another version of JSON Schema"
	}
	oldSchema, err := resolve(before)
	if err != nil {
		return 0, nil, "the validator cannot read the old schema"
	}
	newSchema, err := resolve(after)
	if err != nil {
		return 0, nil, "the validator cannot read the new schema"
	}
	var root any
	if err := json.Unmarshal(after, &root); err != nil {
		return 0, nil, "the validator cannot read the new schema"
	}
	g := generator{Rand: r, root: root}
	for range maxTries {
		// Only an object can be the input of a tool.
		input, ok := g.value(root, 0).(map[string]any)
		if !ok || newSchema.Validate(input) != nil {
			continue
		}
		inputs++
		if oldSchema.Validate(input) != nil {
			return inputs, input, ""
		}
		if inputs == wantInputs {
			break
		}
	}
	if inputs == 0 {
		return 0, nil, "no valid input could be made"
	}
	return inputs, nil, ""
}

// other reports whether a schema names a version that the validator does not
// know.
func other(schema jsontext.Value) bool {
	var s struct {
		Schema string `json:"$schema"`
	}
	if err := json.Unmarshal(schema, &s); err != nil {
		return false // resolve says what is wrong
	}
	name := strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(s.Schema, "https://"), "http://"), "#")
	return name != "" && name != "json-schema.org/draft-07/schema" && name != "json-schema.org/draft/2020-12/schema"
}

// resolve prepares a schema. It never loads another one from elsewhere.
func resolve(schema jsontext.Value) (*jsonschema.Resolved, error) {
	var s jsonschema.Schema
	if err := s.UnmarshalJSON(schema); err != nil {
		return nil, err
	}
	switch s.Schema {
	case "http://json-schema.org/draft-07/schema":
		s.Schema += "#"
	case "https://json-schema.org/draft/2020-12/schema#", "http://json-schema.org/draft/2020-12/schema", "http://json-schema.org/draft/2020-12/schema#":
		s.Schema = "https://json-schema.org/draft/2020-12/schema"
	}
	return s.Resolve(nil)
}

// generator makes values that a schema probably accepts. It prefers the edges,
// such as the largest number, since a wrong claim shows there first. What it
// makes is always checked against the schema.
type generator struct {
	*rand.Rand
	root any
}

func (g generator) value(schema any, depth int) any {
	s, ok := schema.(map[string]any)
	if !ok {
		return g.anything(depth)
	}
	s = g.flat(s, depth)
	if v, ok := s["const"]; ok {
		return v
	}
	if list, ok := s["enum"].([]any); ok && len(list) > 0 {
		return list[g.IntN(len(list))]
	}
	if g.IntN(8) == 0 {
		if v, ok := s["default"]; ok {
			return v
		}
		if list, ok := s["examples"].([]any); ok && len(list) > 0 {
			return list[g.IntN(len(list))]
		}
	}
	switch g.kind(s) {
	case "object":
		return g.object(s, depth)
	case "array":
		return g.array(s, depth)
	case "string":
		return g.text(s)
	case "number":
		return g.number(s, false)
	case "integer":
		return g.number(s, true)
	case "boolean":
		return g.IntN(2) == 0
	case "null":
		return nil
	}
	return g.anything(depth)
}

// flat puts what "$ref", "allOf", "anyOf" and "oneOf" add into one schema. It
// picks one branch where there is a choice.
func (g generator) flat(s map[string]any, depth int) map[string]any {
	for range maxNesting {
		parts := []any{}
		rest := maps.Clone(s)
		for _, name := range []string{"$ref", "allOf", "anyOf", "oneOf"} {
			v, ok := s[name]
			if !ok {
				continue
			}
			delete(rest, name)
			switch v := v.(type) {
			case string:
				parts = append(parts, g.find(v))
			case []any:
				if name == "allOf" {
					parts = append(parts, v...)
				} else if len(v) > 0 {
					parts = append(parts, v[g.IntN(len(v))])
				}
			}
		}
		if len(parts) == 0 {
			return s
		}
		for _, p := range parts {
			if p, ok := p.(map[string]any); ok {
				merge(rest, p)
			}
		}
		s = rest
	}
	return s
}

// merge adds the rules of one schema to another. The result is only a guess.
func merge(into, from map[string]any) {
	for name, v := range from {
		old, ok := into[name]
		if !ok {
			into[name] = v
			continue
		}
		switch v := v.(type) {
		case map[string]any:
			if old, ok := old.(map[string]any); ok {
				both := maps.Clone(old)
				maps.Copy(both, v)
				into[name] = both
			}
		case []any:
			if old, ok := old.([]any); ok && name == "required" {
				into[name] = slices.Concat(old, v)
			}
		}
	}
}

// find follows a reference inside the schema.
func (g generator) find(ref string) any {
	path, ok := strings.CutPrefix(ref, "#")
	if !ok {
		return nil
	}
	v := g.root
	for token := range jsontext.Pointer(path).Tokens() {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = m[token]
	}
	return v
}

func (g generator) kind(s map[string]any) string {
	switch t := s["type"].(type) {
	case string:
		return t
	case []any:
		if len(t) > 0 {
			name, _ := t[g.IntN(len(t))].(string)
			return name
		}
	}
	for _, k := range []struct{ keyword, kind string }{
		{"properties", "object"}, {"required", "object"}, {"items", "array"}, {"prefixItems", "array"},
		{"pattern", "string"}, {"minLength", "string"}, {"maxLength", "string"}, {"minimum", "number"}, {"maximum", "number"},
	} {
		if _, ok := s[k.keyword]; ok {
			return k.kind
		}
	}
	return ""
}

func (g generator) anything(depth int) any {
	n := 7
	if depth >= maxNesting {
		n = 5
	}
	switch g.IntN(n) {
	case 0:
		return nil
	case 1:
		return true
	case 2:
		return float64(g.IntN(1000) - 500)
	case 3:
		return g.Float64()
	case 4:
		return "text"
	case 5:
		return []any{"text", 1.0}
	}
	return map[string]any{"key": "text"}
}

func (g generator) object(s map[string]any, depth int) any {
	out := map[string]any{}
	properties, _ := s["properties"].(map[string]any)
	required := map[string]bool{}
	if list, ok := s["required"].([]any); ok {
		for _, name := range list {
			if name, ok := name.(string); ok {
				required[name] = true
			}
		}
	}
	// In a fixed order, so that the same seed makes the same input.
	names := slices.Sorted(maps.Keys(properties))
	for name := range required {
		if _, ok := properties[name]; !ok {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	often := 1 + g.IntN(4) // some inputs have most of the properties
	for _, name := range names {
		if required[name] || depth < maxNesting && g.IntN(4) < often {
			out[name] = g.value(properties[name], depth+1)
		}
	}
	if allowed, ok := s["additionalProperties"].(bool); (!ok || allowed) && g.IntN(4) == 0 {
		out["another_property"] = g.value(s["additionalProperties"], depth+1)
	}
	return out
}

func (g generator) array(s map[string]any, depth int) any {
	first, _ := s["prefixItems"].([]any)
	items := s["items"]
	if list, ok := items.([]any); ok { // draft 7
		first, items = list, s["additionalItems"]
	}
	low, high := bounds(s, "minItems", "maxItems", 3)
	n := g.edge(low, min(high, low+20))
	if depth >= maxNesting {
		n = low
	}
	out := make([]any, 0, n)
	for i := range n {
		if i < len(first) {
			out = append(out, g.value(first[i], depth+1))
			continue
		}
		out = append(out, g.value(items, depth+1))
	}
	return out
}

// bounds reads two limits. Without an upper one it takes the lower one and more.
func bounds(s map[string]any, lower, upper string, more int) (low, high int) {
	if v, ok := s[lower].(float64); ok {
		low = int(min(max(v, 0), 100_000))
	}
	high = low + more
	if v, ok := s[upper].(float64); ok {
		high = max(low, int(min(v, 100_000)))
	}
	return low, high
}

// edge picks a number from low to high, often one of the two.
func (g generator) edge(low, high int) int {
	switch g.IntN(4) {
	case 0:
		return low
	case 1:
		return high
	}
	return low + g.IntN(high-low+1)
}

func (g generator) text(s map[string]any) any {
	low, high := bounds(s, "minLength", "maxLength", 30)
	if pattern, ok := s["pattern"].(string); ok {
		re, err := syntax.Parse(pattern, syntax.Perl)
		if err != nil {
			return ""
		}
		var b strings.Builder
		g.matching(&b, re)
		return b.String()
	}
	n := g.edge(low, high)
	if g.IntN(2) == 0 {
		return strings.Repeat("ö", n)
	}
	return strings.Repeat("a b1", n/4+1)[:n]
}

// matching writes a text that a regular expression matches.
func (g generator) matching(b *strings.Builder, re *syntax.Regexp) {
	switch re.Op {
	case syntax.OpLiteral:
		b.WriteString(string(re.Rune))
	case syntax.OpCharClass:
		if len(re.Rune) == 0 {
			return
		}
		k := g.IntN(len(re.Rune)/2) * 2
		b.WriteRune(re.Rune[k] + rune(g.IntN(int(min(re.Rune[k+1]-re.Rune[k], 90))+1)))
	case syntax.OpAnyChar, syntax.OpAnyCharNotNL:
		b.WriteRune(rune('a' + g.IntN(26)))
	case syntax.OpCapture, syntax.OpConcat:
		for _, sub := range re.Sub {
			g.matching(b, sub)
		}
	case syntax.OpAlternate:
		g.matching(b, re.Sub[g.IntN(len(re.Sub))])
	case syntax.OpStar, syntax.OpPlus, syntax.OpQuest, syntax.OpRepeat:
		low, high := re.Min, re.Max
		switch re.Op {
		case syntax.OpStar:
			low, high = 0, 4
		case syntax.OpPlus:
			low, high = 1, 5
		case syntax.OpQuest:
			low, high = 0, 1
		}
		if high < 0 {
			high = low + 4
		}
		for range g.edge(low, high) {
			g.matching(b, re.Sub[0])
		}
	}
}

func (g generator) number(s map[string]any, whole bool) any {
	limit := func(name string) (float64, bool) {
		v, ok := s[name].(float64)
		return v, ok
	}
	step := 1.0
	if m, ok := limit("multipleOf"); ok && m > 0 {
		step = m
	} else if !whole {
		step = 0.5
	}
	low, hasLow := limit("minimum")
	if v, ok := limit("exclusiveMinimum"); ok && (!hasLow || v >= low) {
		low, hasLow = v+step, true
	}
	high, hasHigh := limit("maximum")
	if v, ok := limit("exclusiveMaximum"); ok && (!hasHigh || v <= high) {
		high, hasHigh = v-step, true
	}
	switch {
	case !hasLow && !hasHigh:
		low, high = -1e6, 1e6
	case !hasLow:
		low = high - 1e6
	case !hasHigh:
		high = low + 1e6
	}
	var v float64
	switch g.IntN(4) {
	case 0:
		v = math.Ceil(low/step) * step
	case 1:
		v = math.Floor(high/step) * step
	case 2:
		if !whole && step == 0.5 {
			return low + g.Float64()*(high-low)
		}
		fallthrough
	default:
		v = math.Round((low+g.Float64()*(high-low))/step) * step
	}
	if whole {
		v = math.Trunc(v)
	}
	return v
}

// show writes an input for a person to read.
func show(input any) string {
	b, err := json.Marshal(input, json.Deterministic(true))
	if err != nil {
		return fmt.Sprint(input)
	}
	return string(b)
}
