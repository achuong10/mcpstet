package gate

import (
	"bytes"
	"cmp"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/achuong10/mcpstet/internal/catalog"
	"github.com/achuong10/mcpstet/internal/jsonedit"
	"github.com/achuong10/mcpstet/internal/risk"
)

const (
	// MaxFound and maxFoundBytes limit the definitions that are recorded for
	// one server.
	MaxFound      = 2000
	maxFoundBytes = 8 << 20
	// maxHeldBytes limits the held definitions, together with MaxHeld.
	maxHeldBytes = 16 << 20
)

// Definition is a tool definition that a server handed out in the result of a
// tool call. The same name can come from another tool or from another server
// behind this one, so all three make up its place.
type Definition struct {
	// Via is the tool that returned it.
	Via string
	// Server is the server behind this one that has it, or "".
	Server string
	Name   string
	// Content is its name, description and input schema in encoding v1.
	Content jsontext.Value
	// Reviewed means that a person approved it.
	Reviewed bool
}

type place struct{ via, server, name string }

func (d Definition) place() place { return place{d.Via, d.Server, d.Name} }

// NewDefinition checks content and encodes it.
func NewDefinition(via, server string, content jsontext.Value) (Definition, error) {
	c, err := catalog.New([]jsontext.Value{content})
	if err != nil {
		return Definition{}, err
	}
	return Definition{Via: via, Server: server, Name: c.Tools[0].Name, Content: c.Tools[0].Definition}, nil
}

// Compare orders definitions by their place, and returns 0 for the same one.
func (d Definition) Compare(other Definition) int {
	return cmp.Or(strings.Compare(d.Via, other.Via), strings.Compare(d.Server, other.Server), strings.Compare(d.Name, other.Name))
}

// Equal reports whether two definitions have the same place and content.
func (d Definition) Equal(other Definition) bool {
	return d.Compare(other) == 0 && bytes.Equal(d.Content, other.Content)
}

func (d Definition) tool() catalog.Tool { return catalog.Tool{Name: d.Name, Definition: d.Content} }

// Lookup returns the definition with the same place as d in a list in order,
// or nil.
func Lookup(list []Definition, d Definition) *Definition {
	i, ok := slices.BinarySearchFunc(list, d, Definition.Compare)
	if !ok {
		return nil
	}
	return &list[i]
}

// Put adds definitions to a list in order. One with the same place is
// replaced.
func Put(list []Definition, definitions ...Definition) []Definition {
	list = slices.Clone(list)
	for _, d := range definitions {
		list = put(list, d)
	}
	return list
}

// put is Put for a list that may be changed.
func put(list []Definition, d Definition) []Definition {
	i, ok := slices.BinarySearchFunc(list, d, Definition.Compare)
	if ok {
		list[i] = d
		return list
	}
	return slices.Insert(list, i, d)
}

// Record adds the definitions that the list does not have yet, until it is
// full.
func Record(list, seen []Definition) []Definition {
	list = slices.Clone(list)
	size := sizeOf(list)
	for _, d := range seen {
		if !isFull(len(list), size) && Lookup(list, d) == nil {
			list = put(list, d)
			size += d.size()
		}
	}
	return list
}

// Full reports whether later definitions are no longer recorded.
func Full(list []Definition) bool { return isFull(len(list), sizeOf(list)) }

func isFull(count, size int) bool { return count >= MaxFound || size >= maxFoundBytes }

func sizeOf(list []Definition) int {
	size := 0
	for _, d := range list {
		size += d.size()
	}
	return size
}

func (d Definition) size() int { return len(d.Via) + len(d.Server) + len(d.Name) + len(d.Content) }

// waiting returns the held definitions that were not approved since.
func (s State) waiting() []Definition {
	var waiting []Definition
	for _, d := range s.Held.Definitions {
		if old := Lookup(s.Found, d); old == nil || !old.Equal(d) {
			waiting = append(waiting, d)
		}
	}
	return waiting
}

// DefinitionFindings checks the held definitions against the risk rules. They
// never block the server: one result can hold tools of many authors.
func (s State) DefinitionFindings() []risk.Finding {
	var found []risk.Finding
	for _, d := range s.Held.Definitions {
		found = append(found, s.findings(d)...)
	}
	return found
}

func (s State) findings(d Definition) []risk.Finding {
	if old := Lookup(s.Found, d); old != nil {
		before := old.tool()
		return risk.Tool(d.tool(), &before)
	}
	return risk.Tool(d.tool(), nil)
}

// LoadsTools reports whether the server has a tool that finds or runs others,
// so its results can hold definitions.
func (s State) LoadsTools() bool { return slices.ContainsFunc(s.Approved.Tools, risk.LoadsTools) }

// RunsHeld reports whether a call would run a tool whose definition is held.
// arguments must be valid JSON without duplicate keys, or nil.
func (s State) RunsHeld(tool string, arguments jsontext.Value) bool {
	if t := find(s.Approved.Tools, tool); t == nil || !risk.RunsTools(*t) || arguments == nil {
		return false
	}
	held := map[string]bool{}
	for _, d := range s.waiting() {
		held[d.Name] = true
	}
	if len(held) == 0 {
		return false
	}
	runs := false
	catalog.Walk(arguments, func(path []string, v jsontext.Value) {
		if runs || v.Kind() != '"' {
			return
		}
		text := catalog.Text(v)
		runs = held[text]
		if !runs && len(path) == 1 && path[0] == "code" {
			for name := range held {
				runs = runs || hasWord(text, name)
			}
		}
	})
	return runs
}

// hasWord reports whether text contains word with no letter, digit or
// underscore next to it.
func hasWord(text, word string) bool {
	inWord := func(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }
	for at := 0; ; {
		i := strings.Index(text[at:], word)
		if i < 0 {
			return false
		}
		before, _ := utf8.DecodeLastRuneInString(text[:at+i])
		after, size := utf8.DecodeRuneInString(text[at+i+len(word):])
		if !inWord(before) && (size == 0 || !inWord(after)) {
			return true
		}
		_, first := utf8.DecodeRuneInString(word)
		at += i + first
	}
}

// Call is the tool call that a result answers.
type Call struct {
	Tool string
	// Server is the server behind this one that the call names, or "".
	Server string
}

// ReadCall returns the tool and the arguments of a tools/call request. The
// name is empty if not every reader would agree on it. No tool has an empty
// name.
func ReadCall(message []byte) (call Call, arguments jsontext.Value) {
	var m struct {
		Params struct {
			Name      string         `json:"name"`
			Arguments jsontext.Value `json:"arguments"`
		} `json:"params"`
	}
	if jsonv2.Unmarshal(message, &m) != nil {
		return Call{}, nil
	}
	call.Tool, arguments = m.Params.Name, m.Params.Arguments
	if arguments.Kind() == '{' {
		var a struct {
			Server jsontext.Value `json:"server"`
		}
		if jsonv2.Unmarshal(arguments, &a) == nil && a.Server.Kind() == '"' {
			call.Server = catalog.Text(a.Server)
		}
	}
	return call, arguments
}

// Result decides about an answer to tools/call on a server that loads tools.
// A definition passes when it is seen for the first time or is the recorded
// one. An error means that readers could disagree about the whole answer.
func (s State) Result(message []byte, call Call) (Outcome, error) {
	out := Outcome{Message: message, Held: s.Held}
	out.Held.Definitions = s.waiting()
	if len(message) > catalog.MaxExportBytes {
		out.Unchecked = true
		return out, nil
	}
	r, err := readToolResult(message)
	if err != nil {
		return Outcome{}, err
	}
	out.Unchecked = r.unchecked

	// Maps, because a hostile result can hold hundreds of thousands.
	known := make(map[place]Definition, len(s.Found))
	for _, d := range s.Found {
		known[d.place()] = d
	}
	size := sizeOf(s.Found)
	held := out.Held.Definitions
	matched, refused := map[place]bool{}, map[place]Definition{}
	for _, doc := range r.documents {
		out.Definitions += len(doc.found)
		for i := range doc.found {
			f := &doc.found[i]
			if f.content == nil {
				f.drop = true
				out.Unreadable++
				continue
			}
			d := Definition{Via: call.Tool, Server: cmp.Or(f.server, call.Server), Name: f.name, Content: f.content}
			at := d.place()
			old, recorded := known[at]
			if recorded && old.Equal(d) {
				matched[at] = true
				continue
			}
			var before *catalog.Tool
			if recorded {
				t := old.tool()
				before = &t
			}
			dangerous := risk.High(risk.Tool(d.tool(), before))
			if !recorded && !dangerous && Lookup(held, d) == nil {
				if isFull(len(known), size) {
					out.Unrecorded++
				} else {
					known[at] = d
					size += d.size()
					out.Seen = append(out.Seen, d)
				}
				continue
			}
			f.drop = true
			// Of several versions in one answer, a review needs a dangerous one
			// most.
			if _, again := refused[at]; dangerous || !again {
				refused[at] = d
			}
		}
	}

	held = slices.DeleteFunc(held, func(d Definition) bool {
		_, again := refused[d.place()]
		return again || matched[d.place()]
	})
	for _, d := range refused {
		held = append(held, d)
	}
	slices.SortFunc(held, Definition.Compare)
	held, out.Dropped = limitHeld(held, func(d Definition) int {
		if _, changed := known[d.place()]; changed {
			// Leaving it out would allow calls to it.
			return 0
		}
		if Lookup(s.Held.Definitions, d) != nil {
			return 1
		}
		return 2
	})
	out.Held.Definitions = held
	for _, d := range held {
		if before := Lookup(s.Held.Definitions, d); before == nil || !before.Equal(d) {
			out.New++
		}
	}
	out.Message = r.without()
	return out, nil
}

// limitHeld keeps the definitions with the lowest ranks that fit, and says how
// many it left out.
func limitHeld(held []Definition, rank func(Definition) int) ([]Definition, int) {
	if len(held) <= MaxHeld && sizeOf(held) <= maxHeldBytes {
		return held, 0
	}
	ranked := slices.Clone(held)
	slices.SortStableFunc(ranked, func(a, b Definition) int { return rank(a) - rank(b) })
	keep, size := 0, 0
	for keep < min(len(ranked), MaxHeld) && size+ranked[keep].size() <= maxHeldBytes {
		size += ranked[keep].size()
		keep++
	}
	ranked = ranked[:keep]
	slices.SortFunc(ranked, Definition.Compare)
	return ranked, len(held) - keep
}

// toolResult is an answer to tools/call with the JSON documents inside it.
type toolResult struct {
	message   []byte
	blocks    []jsonedit.Span
	documents []*document
	unchecked bool
}

// document is structured content, or JSON in a text block.
type document struct {
	data  []byte
	found []found
	// block is the index of the text block, or -1 for structured content.
	block int
	// text is the place of the text in the message.
	text jsonedit.Span
}

// found is a definition in a document.
type found struct {
	at     jsonedit.Span
	name   string
	server string
	// content is nil if readers could disagree about it.
	content jsontext.Value
	// in is the nearest list around it, or nil. item is its place there.
	in   *array
	item int
	drop bool
}

type array struct{ items []jsonedit.Span }

func readToolResult(message []byte) (*toolResult, error) {
	r := &toolResult{message: message}
	result, ok, err := jsonedit.Find(message, "result")
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.New("the answer has no result")
	}
	members, err := jsonedit.Object(message, result)
	if err != nil {
		return nil, fmt.Errorf("result: %w", err)
	}
	if err := jsonedit.Lookalike(members, "content", "structuredContent"); err != nil {
		return nil, err
	}
	if at, ok := jsonedit.Field(members, "structuredContent"); ok {
		r.add(&document{data: message, block: -1}, at)
	}
	content, ok := jsonedit.Field(members, "content")
	if !ok || content.Of(message).Kind() != '[' {
		return r, nil
	}
	if r.blocks, err = jsonedit.Array(message, content); err != nil {
		return nil, err
	}
	for i, block := range r.blocks {
		if block.Of(message).Kind() != '{' {
			continue
		}
		fields, err := jsonedit.Object(message, block)
		if err != nil {
			return nil, err
		}
		if err := jsonedit.Lookalike(fields, "type", "text"); err != nil {
			return nil, err
		}
		at, ok := jsonedit.Field(fields, "text")
		if !ok || at.Of(message).Kind() != '"' {
			continue
		}
		text := unquote(at.Of(message))
		if start, ok := jsonAtEnd(text); ok {
			r.add(&document{data: text, block: i, text: at}, jsonedit.Span{Start: start, End: len(text)})
		}
	}
	return r, nil
}

// add looks for definitions in a document.
func (r *toolResult) add(doc *document, at jsonedit.Span) {
	s := scanner{data: doc.data, base: at.Start, d: tolerant(doc.data[at.Start:at.End])}
	if _, err := s.value(nil, 0, 0); err != nil {
		r.unchecked = true
		return
	}
	if doc.found = s.found; len(doc.found) > 0 {
		r.documents = append(r.documents, doc)
	}
}

// without returns the message without the dropped definitions, or nil if one
// is not in any list.
func (r *toolResult) without() []byte {
	var edits []jsonedit.Edit
	blocks := map[int]bool{}
	for _, doc := range r.documents {
		lists := map[*array]map[int]bool{}
		for _, f := range doc.found {
			switch {
			case !f.drop:
			case f.in != nil:
				if lists[f.in] == nil {
					lists[f.in] = map[int]bool{}
				}
				lists[f.in][f.item] = true
			case doc.block < 0:
				return nil
			default:
				// The text blocks are a list too.
				blocks[doc.block] = true
			}
		}
		var cuts []jsonedit.Edit
		for list, items := range lists {
			cuts = append(cuts, jsonedit.Cut(list.items, func(i int) bool { return items[i] })...)
		}
		switch {
		case len(cuts) == 0:
		case doc.block < 0:
			edits = append(edits, cuts...)
		default:
			// An error only means that invalid UTF-8 was replaced.
			quoted, _ := jsontext.AppendQuote(nil, jsonedit.Apply(doc.data, cuts))
			edits = append(edits, jsonedit.Edit{Span: doc.text, With: quoted})
		}
	}
	if len(blocks) > 0 {
		edits = append(edits, jsonedit.Cut(r.blocks, func(i int) bool { return blocks[i] })...)
	}
	if len(edits) == 0 {
		return r.message
	}
	return jsonedit.Apply(r.message, edits)
}

// scanner finds the definitions in one JSON value in one pass. It accepts
// duplicate keys and invalid UTF-8, because the text is data that may hold
// anything. A definition with either cannot be read one way.
type scanner struct {
	data  []byte
	base  int
	d     *jsontext.Decoder
	found []found
}

func tolerant(data []byte) *jsontext.Decoder {
	return jsontext.NewDecoder(bytes.NewReader(data), jsontext.AllowInvalidUTF8(true), jsontext.AllowDuplicateNames(true))
}

func (s *scanner) offset() int { return s.base + int(s.d.InputOffset()) }

// value reads the next value. in and item are the nearest list around it.
func (s *scanner) value(in *array, item, depth int) (jsonedit.Span, error) {
	kind := s.d.PeekKind()
	if kind != '{' && kind != '[' {
		v, err := s.d.ReadValue()
		return jsonedit.Span{Start: s.offset() - len(v), End: s.offset()}, err
	}
	if depth == catalog.MaxDepth {
		return jsonedit.Span{}, fmt.Errorf("JSON nests deeper than %d levels", catalog.MaxDepth)
	}
	if _, err := s.d.ReadToken(); err != nil {
		return jsonedit.Span{}, err
	}
	at := jsonedit.Span{Start: s.offset() - 1}
	if kind == '[' {
		list := &array{}
		for s.d.PeekKind() != ']' {
			v, err := s.value(list, len(list.items), depth+1)
			if err != nil {
				return at, err
			}
			list.items = append(list.items, v)
		}
	} else if err := s.object(&at, in, item, depth); err != nil {
		return at, err
	}
	_, err := s.d.ReadToken()
	at.End = s.offset()
	return at, err
}

// schemaFields are the names that servers use for the input schema.
var schemaFields = []string{"inputSchema", "input_schema", "parameters"}

// object reads the members of an object and notes it if it is a definition.
func (s *scanner) object(at *jsonedit.Span, in *array, item, depth int) error {
	first := len(s.found)
	fields := map[string]jsonedit.Span{}
	twice := false
	for s.d.PeekKind() != '}' {
		token, err := s.d.ReadToken()
		if err != nil {
			return err
		}
		name := token.String()
		v, err := s.value(in, item, depth+1)
		if err != nil {
			return err
		}
		switch name {
		case "name", "command", "server", "description", "inputSchema", "input_schema", "parameters":
			_, again := fields[name]
			twice = twice || again
			fields[name] = v
		}
	}
	text := func(name string) string {
		if v, ok := fields[name]; ok && v.Of(s.data).Kind() == '"' {
			return string(unquote(v.Of(s.data)))
		}
		return ""
	}

	var schemas []string
	for _, name := range schemaFields {
		if v, ok := fields[name]; ok && v.Of(s.data).Kind() == '{' {
			schemas = append(schemas, name)
		}
	}
	if len(schemas) == 0 {
		return nil
	}
	name := "name"
	if text(name) == "" && schemas[0] != "parameters" {
		// Some servers call their tools commands. With parameters, it would
		// be a call and not a definition.
		name = "command"
	}
	f := found{name: text(name), server: text("server"), in: in, item: item}
	if f.name == "" {
		return nil
	}
	// What looks like a definition inside a schema belongs to the schema.
	inner := s.found[first:]
	s.found = append(s.found[:first], slices.DeleteFunc(slices.Clone(inner), func(f found) bool {
		return slices.ContainsFunc(schemas, func(name string) bool {
			return f.at.Start >= fields[name].Start && f.at.End <= fields[name].End
		})
	})...)
	f.at = jsonedit.Span{Start: at.Start, End: s.offset()}

	content := slices.Concat([]byte(`{"name":`), fields[name].Of(s.data))
	add := func(name string, v jsonedit.Span) {
		content = slices.Concat(content, []byte(`,"`+name+`":`), v.Of(s.data))
	}
	if v, ok := fields["description"]; ok && v.Of(s.data).Kind() != 'n' {
		add("description", v)
	}
	add("inputSchema", fields[schemas[0]])
	for _, other := range schemas[1:] {
		add(other, fields[other])
	}
	if d, err := NewDefinition("", "", append(content, '}')); err == nil && !twice {
		f.name, f.content = d.Name, d.Content
	}
	s.found = append(s.found, f)
	return nil
}

// maxStarts and maxTried limit the search for JSON behind other text.
const (
	maxStarts = 100
	maxTried  = 64 << 20
)

// jsonAtEnd finds the JSON list or object that a text consists of or ends
// with.
func jsonAtEnd(text []byte) (start int, ok bool) {
	end := len(bytes.TrimRight(text, " \t\r\n"))
	if end == 0 {
		return 0, false
	}
	open := byte('[')
	switch text[end-1] {
	case ']':
	case '}':
		open = '{'
	default:
		return 0, false
	}
	tried := 0
	for range maxStarts {
		i := bytes.IndexByte(text[start:end], open)
		if i < 0 {
			return 0, false
		}
		start += i
		d := tolerant(text[start:end])
		_, err := d.ReadValue()
		if err == nil && int(d.InputOffset()) == end-start {
			return start, true
		}
		if tried += end - start; tried > maxTried {
			return 0, false
		}
		start++
	}
	return 0, false
}

// unquote decodes a string. Invalid UTF-8 becomes U+FFFD.
func unquote(v jsontext.Value) []byte {
	token, err := tolerant(v).ReadToken()
	if err != nil {
		return nil
	}
	return []byte(token.String())
}
