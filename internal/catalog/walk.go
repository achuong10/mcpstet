package catalog

import (
	"bytes"
	"encoding/json/jsontext"
	"strconv"
)

// Member is one field of a JSON object.
type Member struct {
	Key   string
	Value jsontext.Value
}

// Members returns the fields of an encoded object in encoding order.
func Members(object jsontext.Value) []Member {
	d := open(object)
	var members []Member
	for d.PeekKind() != '}' {
		key := must(d.ReadToken()).String()
		members = append(members, Member{key, must(d.ReadValue()).Clone()})
	}
	return members
}

// Items returns the items of an encoded array.
func Items(array jsontext.Value) []jsontext.Value {
	d := open(array)
	var items []jsontext.Value
	for d.PeekKind() != ']' {
		items = append(items, must(d.ReadValue()).Clone())
	}
	return items
}

// Walk visits v and everything inside it. The path is reused between calls.
// Use Pointer only for paths that are needed: keys can be megabytes long, so
// building a path for every value would let a small export stall the tool.
func Walk(v jsontext.Value, visit func(path []string, v jsontext.Value)) {
	walk(nil, v, visit)
}

func walk(path []string, v jsontext.Value, visit func([]string, jsontext.Value)) {
	visit(path, v)
	switch v.Kind() {
	case '{':
		for _, m := range Members(v) {
			walk(append(path, m.Key), m.Value, visit)
		}
	case '[':
		for i, item := range Items(v) {
			walk(append(path, strconv.Itoa(i)), item, visit)
		}
	}
}

// Pointer joins path elements into a JSON Pointer.
func Pointer(path []string) jsontext.Pointer {
	var p jsontext.Pointer
	for _, element := range path {
		p = p.AppendToken(element)
	}
	return p
}

// Text returns the value of an encoded string.
func Text(v jsontext.Value) string {
	return string(must(jsontext.AppendUnquote(nil, v)))
}

func open(v jsontext.Value) *jsontext.Decoder {
	d := jsontext.NewDecoder(bytes.NewReader(v))
	must(d.ReadToken())
	return d
}

// must is for values that Encode already validated, so an error is a bug.
func must[T any](v T, err error) T {
	if err != nil {
		panic("mcpstet: encoded value is not valid JSON: " + err.Error())
	}
	return v
}
