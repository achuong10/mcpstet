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
	// maxRecordBytes limits one recorded definition. The last mebibyte of the
	// record stays free for one, so it is full before one does not fit.
	maxRecordBytes = 1 << 20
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
		if fits(len(list), size, d) && Lookup(list, d) == nil {
			list = put(list, d)
			size += d.size()
		}
	}
	return list
}

// Full reports whether later definitions are no longer recorded.
func Full(list []Definition) bool { return isFull(len(list), sizeOf(list)) }

func isFull(count, size int) bool { return count >= MaxFound || size > maxFoundBytes-maxRecordBytes }

func fits(count, size int, d Definition) bool {
	return !isFull(count, size) && d.size() <= maxRecordBytes
}

func sizeOf(list []Definition) int {
	size := 0
	for _, d := range list {
		size += d.size()
	}
	return size
}

func (d Definition) size() int { return len(d.Via) + len(d.Server) + len(d.Name) + len(d.Content) }

// Waiting returns the held definitions that were not approved since.
func (s State) Waiting() []Definition {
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
	for _, d := range s.Waiting() {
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
	first, _ := utf8.DecodeRuneInString(word)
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
		// If it starts like a word, it cannot start again inside this one.
		at += i
		for {
			r, size := utf8.DecodeRuneInString(text[at:])
			at += size
			if size == 0 || !inWord(first) || !inWord(r) {
				break
			}
		}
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

// Check decides about an answer to tools/call on a server that loads tools.
// A definition passes when it is the recorded one, or is seen for the first
// time and not held from another place. An error means that the whole answer must not pass, and that a review
// would not help.
func (s State) Check(r *ToolResult, call Call) (Outcome, error) {
	out := Outcome{Held: s.Held, Unchecked: r.unchecked}
	out.Held.Definitions = s.Waiting()

	// Maps, because a hostile result can hold hundreds of thousands.
	known := make(map[place]Definition, len(s.Found))
	for _, d := range s.Found {
		known[d.place()] = d
	}
	size := sizeOf(s.Found)
	held := out.Held.Definitions
	matched, refused := map[place]bool{}, map[place]Definition{}
	refuse := func(f *found, d Definition, dangerous bool) {
		f.drop = true
		// Of several versions in one answer, a review needs a dangerous one
		// most.
		if _, again := refused[d.place()]; dangerous || !again {
			refused[d.place()] = d
		}
	}
	type sight struct {
		f *found
		d Definition
	}
	var first []sight
	for _, doc := range r.documents {
		for i := range doc.found {
			f := &doc.found[i]
			f.drop = false
			if f.content == nil {
				f.drop = true
				out.Unreadable++
				continue
			}
			d := Definition{Via: call.Tool, Server: cmp.Or(f.server, call.Server), Name: f.name, Content: f.content}
			if old, recorded := known[d.place()]; recorded {
				if old.Equal(d) {
					matched[d.place()] = true
					continue
				}
				before := old.tool()
				refuse(f, d, risk.High(risk.Tool(d.tool(), &before)))
				continue
			}
			if f.dangerous == nil {
				f.dangerous = new(risk.High(risk.Tool(d.tool(), nil)))
			}
			if *f.dangerous || Lookup(held, d) != nil {
				refuse(f, d, *f.dangerous)
				continue
			}
			first = append(first, sight{f, d})
		}
	}

	// What is held does not pass from another place either. It is not held
	// twice, so that it can pass once the server has the recorded version
	// again.
	contents, copied := map[string]bool{}, false
	if len(first) > 0 {
		for _, d := range held {
			contents[string(d.Content)] = true
		}
		for _, d := range refused {
			contents[string(d.Content)] = true
		}
	}
	for _, s := range first {
		old, recorded := known[s.d.place()]
		switch {
		case contents[string(s.d.Content)]:
			s.f.drop, copied = true, true
		case recorded && !old.Equal(s.d):
			// Two versions in one answer.
			refuse(s.f, s.d, false)
		case recorded:
		case !fits(len(known), size, s.d):
			out.Unrecorded++
		default:
			known[s.d.place()] = s.d
			size += s.d.size()
			out.Seen = append(out.Seen, s.d)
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
	if out.Message = r.without(); out.Message == nil && len(refused) == 0 && !copied {
		return Outcome{}, errors.New("a tool definition in it can be read in more than one way")
	}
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

// ToolResult is an answer to tools/call with the definitions in it.
type ToolResult struct {
	// documents start with the message. One that is inside another comes after
	// it.
	documents []*document
	unchecked bool
	// left is how many bytes of definitions are still read. Ones inside each
	// other would otherwise cost far more than the size of the answer.
	left int
}

// document is a JSON text that can hold definitions: the message, a text block
// or another string.
type document struct {
	data  []byte
	found []found
	// parent holds this document as a string at text, or is nil for the
	// message. in and item are the nearest list around that string.
	parent *document
	text   jsonedit.Span
	in     *array
	item   int
	depth  int
}

// found is a definition in a document.
type found struct {
	at     jsonedit.Span
	name   string
	server string
	// content is nil if readers could disagree about it.
	content jsontext.Value
	// likeCall means that it could be a call with its arguments as well.
	likeCall bool
	// in is the nearest list around it, or nil. item is its place there.
	in   *array
	item int
	drop bool
	// dangerous is whether it is when nothing is recorded, once that is known.
	dangerous *bool
}

type array struct{ items []jsonedit.Span }

// HasDefinitions reports whether anything in the answer depends on what is
// recorded.
func (r *ToolResult) HasDefinitions() bool {
	return slices.ContainsFunc(r.documents, func(d *document) bool { return len(d.found) > 0 })
}

// ReadResult finds the definitions in an answer to tools/call. An error means
// that readers could disagree about the whole answer.
func ReadResult(message []byte) (*ToolResult, error) {
	root := &document{data: message}
	r := &ToolResult{documents: []*document{root}, left: 2*len(message) + 1<<20}
	if len(message) > catalog.MaxExportBytes {
		r.unchecked = true
		return r, nil
	}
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
		r.scan(root, at)
	}
	content, ok := jsonedit.Field(members, "content")
	if !ok || content.Of(message).Kind() != '[' {
		return r, nil
	}
	items, err := jsonedit.Array(message, content)
	if err != nil {
		return nil, err
	}
	blocks := &array{items}
	for i, block := range items {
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
		if at, ok := jsonedit.Field(fields, "text"); ok && at.Of(message).Kind() == '"' {
			r.text(root, at, blocks, i)
		}
	}
	return r, nil
}

// text looks for definitions in a string of a document.
func (r *ToolResult) text(parent *document, at jsonedit.Span, in *array, item int) {
	data := unquote(at.Of(parent.data))
	if start, ok := jsonAtEnd(data); ok {
		doc := &document{data: data, parent: parent, text: at, in: in, item: item, depth: parent.depth + 1}
		r.documents = append(r.documents, doc)
		r.scan(doc, jsonedit.Span{Start: start, End: len(data)})
	}
}

// scan looks for definitions in a value of a document, and in its strings.
func (r *ToolResult) scan(doc *document, at jsonedit.Span) {
	s := scanner{data: doc.data, base: at.Start, d: tolerant(doc.data[at.Start:at.End]), left: &r.left}
	if _, err := s.value(nil, 0, 0); err != nil {
		r.unchecked = true
		return
	}
	doc.found = s.found
	if doc.depth > 0 && doc.parent.depth > 0 {
		// A string in a string in a string: no server does that.
		return
	}
	for _, text := range s.texts {
		r.text(doc, text.at, text.in, text.item)
	}
}

// without returns the message without the dropped definitions, or nil if one
// is not in any list.
func (r *ToolResult) without() []byte {
	type list struct {
		doc *document
		in  *array
	}
	lists := map[list]map[int]bool{}
	for _, doc := range r.documents {
		for _, f := range doc.found {
			if !f.drop {
				continue
			}
			at, in, item := doc, f.in, f.item
			// Without a list in this text, the text itself may be in one.
			for in == nil && at.parent != nil {
				at, in, item = at.parent, at.in, at.item
			}
			if in == nil {
				return nil
			}
			if lists[list{at, in}] == nil {
				lists[list{at, in}] = map[int]bool{}
			}
			lists[list{at, in}][item] = true
		}
	}
	edits := map[*document][]jsonedit.Edit{}
	for l, items := range lists {
		edits[l.doc] = append(edits[l.doc], jsonedit.Cut(l.in.items, func(i int) bool { return items[i] })...)
	}
	for _, doc := range slices.Backward(r.documents) {
		if doc.parent == nil || len(edits[doc]) == 0 {
			continue
		}
		// An error only means that invalid UTF-8 was replaced.
		quoted, _ := jsontext.AppendQuote(nil, jsonedit.Apply(doc.data, edits[doc]))
		edits[doc.parent] = append(edits[doc.parent], jsonedit.Edit{Span: doc.text, With: quoted})
	}
	root := r.documents[0]
	if len(edits[root]) == 0 {
		return root.data
	}
	return jsonedit.Apply(root.data, edits[root])
}

// scanner finds the definitions in one JSON value in one pass. It accepts
// duplicate keys and invalid UTF-8, because the text is data that may hold
// anything. A definition with either cannot be read one way.
type scanner struct {
	data  []byte
	base  int
	d     *jsontext.Decoder
	left  *int
	found []found
	// texts are the strings that could end with JSON.
	texts []text
}

type text struct {
	at   jsonedit.Span
	in   *array
	item int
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
		at := jsonedit.Span{Start: s.offset() - len(v), End: s.offset()}
		if kind == '"' && err == nil && mayEndWithJSON(v) {
			s.texts = append(s.texts, text{at, in, item})
		}
		return at, err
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

// compared are the fields that make up a definition.
var compared = append([]string{"name", "description"}, schemaFields...)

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
		default:
			// Some readers take Description for description.
			twice = twice || slices.ContainsFunc(compared, func(field string) bool { return strings.EqualFold(name, field) })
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
	// Inside a schema, an example of a call looks like a definition too.
	inner := s.found[first:]
	s.found = append(s.found[:first], slices.DeleteFunc(slices.Clone(inner), func(f found) bool {
		return f.likeCall && slices.ContainsFunc(schemas, func(name string) bool {
			return f.at.Start >= fields[name].Start && f.at.End <= fields[name].End
		})
	})...)
	f.likeCall = schemas[0] == "parameters" && !isSchema(fields[schemas[0]].Of(s.data))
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
	if *s.left -= len(content); *s.left >= 0 && !twice {
		if d, err := NewDefinition("", "", append(content, '}')); err == nil {
			f.name, f.content = d.Name, d.Content
		}
	}
	s.found = append(s.found, f)
	return nil
}

// isSchema reports whether an object describes arguments, and does not hold
// them.
func isSchema(v jsontext.Value) bool {
	d := tolerant(v)
	d.ReadToken()
	for d.PeekKind() == '"' {
		name, err := d.ReadToken()
		if err != nil {
			return false
		}
		key := name.String()
		value, err := d.ReadValue()
		if err != nil {
			return false
		}
		if key == "properties" && value.Kind() == '{' || key == "type" && string(unquote(value)) == "object" {
			return true
		}
	}
	return false
}

// mayEndWithJSON is a quick check of a string before it is decoded.
func mayEndWithJSON(v jsontext.Value) bool {
	v = bytes.TrimRight(v[1:len(v)-1], " \t")
	if len(v) == 0 {
		return false
	}
	last := v[len(v)-1]
	// The end can be escaped, as in \n or \u005d.
	return last == ']' || last == '}' || bytes.IndexByte(v[max(0, len(v)-6):], '\\') >= 0
}

// jsonAtEnd finds the JSON list or object that a text consists of or ends
// with. It goes back from the last bracket to the one that opens it. In JSON a
// quote with an even number of backslashes before it starts or ends a string,
// so there is only one place where it can start.
func jsonAtEnd(text []byte) (start int, ok bool) {
	end := len(bytes.TrimRight(text, " \t\r\n"))
	if end == 0 || text[end-1] != ']' && text[end-1] != '}' {
		return 0, false
	}
	depth, deepest, inString := 0, 0, false
	for i := end - 1; i >= 0; i-- {
		switch c := text[i]; {
		case c == '"':
			first := i
			for first > 0 && text[first-1] == '\\' {
				first--
			}
			if (i-first)%2 == 0 {
				inString = !inString
			}
			i = first
		case inString:
		case c == ']' || c == '}':
			depth++
			deepest = max(deepest, depth)
		case c == '[' || c == '{':
			if depth--; depth > 0 {
				continue
			}
			// Past the limit the decoder may refuse it, but the caller has to
			// know that something was not checked.
			d := tolerant(text[i:end])
			_, err := d.ReadValue()
			return i, deepest > catalog.MaxDepth || err == nil && int(d.InputOffset()) == end-i
		}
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
