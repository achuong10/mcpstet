// Package catalog reads exported MCP tool lists and server instructions, and
// gives each tool a stable byte encoding and fingerprint. Everything it reads
// is untrusted.
package catalog

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Limits for one export.
const (
	MaxExportBytes = 8 << 20
	MaxTools       = 2000
	MaxDepth       = 64
)

// maxResponses is a tools/list result and an initialize or server/discover
// result.
const maxResponses = 2

var errTooMany = errors.New("the export holds more than two responses; save only the initialize and tools/list responses")

// Tool is one tool definition in encoding v1.
type Tool struct {
	Name        string
	Definition  jsontext.Value
	Fingerprint string
}

// Catalog is a complete tool list, sorted by the UTF-8 bytes of the names, and
// the server's instructions.
type Catalog struct {
	Tools []Tool
	// Instructions is a JSON string in encoding v1, or nil when the server
	// sent none.
	Instructions jsontext.Value
	// HasServerResult reports whether the export holds an initialize or
	// server/discover result, the only place instructions can come from.
	HasServerResult bool
	// Version is what the server says its own version is, in the form of
	// [AllowedVersion], or "". Only the guard sets it. It is not part of the
	// digest, because it says nothing about the tools.
	Version string
}

// envelope holds the only outer fields that matter. Every other field is
// metadata and is ignored.
type envelope struct {
	Tools      jsontext.Value `json:"tools"`
	Result     jsontext.Value `json:"result"`
	Error      jsontext.Value `json:"error"`
	JSONRPC    jsontext.Value `json:"jsonrpc"`
	ResultType jsontext.Value `json:"resultType"`
	NextCursor jsontext.Value `json:"nextCursor"`
	// An initialize result has protocolVersion and a server/discover result
	// has supportedVersions.
	ProtocolVersion   jsontext.Value `json:"protocolVersion"`
	SupportedVersions jsontext.Value `json:"supportedVersions"`
	Instructions      jsontext.Value `json:"instructions"`
}

// Parse reads an export: a tools/list result and, optionally, the initialize
// or server/discover result that holds the server's instructions.
func Parse(data []byte) (*Catalog, error) {
	if len(data) > MaxExportBytes {
		return nil, fmt.Errorf("export is larger than %d MiB", MaxExportBytes>>20)
	}
	if err := checkFormat(data); err != nil {
		return nil, err
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	read := fromJSON
	if isEventStream(data) {
		read = fromEventStream
	}
	responses, err := read(data)
	if err != nil {
		return nil, err
	}
	return fromResponses(responses)
}

// fromResponses tells the tool list from the result that holds instructions by
// their content, since the exporter picks the ids.
func fromResponses(responses []jsontext.Value) (*Catalog, error) {
	if len(responses) > maxResponses {
		return nil, errTooMany
	}
	var list, server *envelope
	for i, response := range responses {
		what := "the export"
		if len(responses) > 1 {
			what = fmt.Sprintf("response %d", i+1)
		}
		result, err := readResult(response, what)
		if err != nil {
			return nil, err
		}
		hasTools := !isNull(result.Tools)
		hasVersion := !isNull(result.ProtocolVersion) || !isNull(result.SupportedVersions)
		switch {
		case hasTools && hasVersion:
			return nil, fmt.Errorf("%s has both tools and a protocol version, so it is unclear what it answers", what)
		case hasTools:
			if list != nil {
				return nil, errors.New("the export holds two tools/list results")
			}
			list = &result
		case hasVersion:
			if server != nil {
				return nil, errors.New("the export holds two initialize or server/discover results")
			}
			server = &result
		case len(responses) > 1:
			return nil, fmt.Errorf("%s is neither a tools/list result nor an initialize or server/discover result", what)
		}
	}
	switch {
	case list == nil && server != nil:
		return nil, errors.New("the export holds an initialize or server/discover result but no tools/list result")
	case list == nil:
		return nil, errors.New("no tools array at the top level or under result")
	case !isNull(list.NextCursor):
		return nil, errors.New("the export is one page of a longer list (it has nextCursor); combine all pages first")
	}

	definitions, err := splitArray(list.Tools)
	if err != nil {
		return nil, err
	}
	c, err := New(definitions)
	if err != nil {
		return nil, err
	}
	if server != nil {
		c.HasServerResult = true
		if c.Instructions, err = ReadInstructions(server.Instructions); err != nil {
			return nil, err
		}
	}
	return c, nil
}

// readResult checks the envelope of one response and returns its result. what
// names the response in errors.
func readResult(response jsontext.Value, what string) (envelope, error) {
	prefix := ""
	if what != "the export" {
		prefix = what + ": "
	}
	outer, err := readEnvelope(response, what)
	if err != nil {
		return outer, err
	}
	if outer.Error != nil {
		if prefix == "" {
			return outer, errors.New("the export is an error response, not a tool list" + errorDetail(outer.Error))
		}
		return outer, errors.New(what + " is an error response" + errorDetail(outer.Error))
	}
	if outer.JSONRPC != nil && string(outer.JSONRPC) != `"2.0"` {
		return outer, errors.New(prefix + "jsonrpc must be \"2.0\" when present")
	}
	result := outer
	if outer.Result != nil {
		// A reader could take any of these for a bare result.
		for _, field := range []struct {
			name  string
			value jsontext.Value
		}{
			{"tools", outer.Tools},
			{"protocolVersion", outer.ProtocolVersion},
			{"supportedVersions", outer.SupportedVersions},
			{"instructions", outer.Instructions},
		} {
			if field.value != nil {
				return outer, fmt.Errorf("%sambiguous export: it has both %s and result", prefix, field.name)
			}
		}
		if result, err = readEnvelope(outer.Result, prefix+"result"); err != nil {
			return outer, err
		}
	}
	if result.ResultType != nil && string(result.ResultType) != `"complete"` {
		return outer, errors.New(prefix + "resultType is not \"complete\"")
	}
	return result, nil
}

// ReadInstructions checks the instructions field of an initialize or
// server/discover result and returns it in encoding v1. Absent and null both
// mean the server sent none.
func ReadInstructions(v jsontext.Value) (jsontext.Value, error) {
	if isNull(v) {
		return nil, nil
	}
	if v.Kind() != '"' {
		return nil, errors.New("instructions is not a string")
	}
	return Encode(v)
}

// maxVersion is how long the version of a server may be.
const maxVersion = 32

// AllowedVersion returns the version of a server if it has the only form that
// MCPstet keeps and shows: at most 32 letters, digits, dots, minus and plus
// signs. Any other text is as good as none, so it returns "".
func AllowedVersion(text string) string {
	other := func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-' || r == '+')
	}
	if len(text) > maxVersion || strings.ContainsFunc(text, other) {
		return ""
	}
	return text
}

// fromJSON returns the JSON values in data, leaving out requests and
// notifications. Values may follow each other with or without spacing.
func fromJSON(data []byte) ([]jsontext.Value, error) {
	d := jsontext.NewDecoder(bytes.NewReader(data))
	var responses []jsontext.Value
	for n := 1; ; n++ {
		start := d.InputOffset()
		if start > 0 && isEventStream(data[start:]) {
			return nil, errors.New("the export holds JSON followed by an event stream; MCPstet reads one or the other")
		}
		value, err := readValue(d, data)
		if err == io.EOF {
			return responses, nil
		}
		if err != nil && n == 1 && start == 0 && d.StackDepth() == 0 && !errors.Is(err, io.ErrUnexpectedEOF) {
			// Not even the first value is JSON.
			return nil, notJSON(data)
		}
		if err != nil {
			return nil, err
		}
		kind, err := classify(value)
		if err != nil {
			return nil, fmt.Errorf("JSON value %d: %w", n, err)
		}
		if kind == request {
			continue
		}
		if len(responses) == maxResponses {
			return nil, errTooMany
		}
		responses = append(responses, value)
	}
}

// readValue reads the next value of data, stopping at the first level past
// MaxDepth. It returns io.EOF when nothing but spacing is left.
func readValue(d *jsontext.Decoder, data []byte) (jsontext.Value, error) {
	start := d.InputOffset()
	for {
		if _, err := d.ReadToken(); err != nil {
			if err == io.EOF && d.StackDepth() == 0 {
				return nil, io.EOF
			}
			return nil, jsonError(noEOF(err), data)
		}
		depth := d.StackDepth()
		if depth > MaxDepth {
			return nil, fmt.Errorf("JSON nests deeper than %d levels", MaxDepth)
		}
		if depth == 0 {
			return bytes.TrimLeft(data[start:d.InputOffset()], " \t\r\n"), nil
		}
	}
}

// New validates tool definitions and builds a catalog from them.
func New(definitions []jsontext.Value) (*Catalog, error) {
	if len(definitions) > MaxTools {
		return nil, fmt.Errorf("more than %d tools", MaxTools)
	}
	c := &Catalog{Tools: make([]Tool, 0, len(definitions))}
	for i, definition := range definitions {
		tool, err := newTool(definition)
		if err != nil {
			return nil, fmt.Errorf("tool %d: %w", i+1, err)
		}
		c.Tools = append(c.Tools, tool)
	}
	slices.SortStableFunc(c.Tools, func(a, b Tool) int { return strings.Compare(a.Name, b.Name) })
	for i := 1; i < len(c.Tools); i++ {
		if c.Tools[i].Name == c.Tools[i-1].Name {
			return nil, fmt.Errorf("duplicate tool name %q", c.Tools[i].Name)
		}
	}
	return c, nil
}

// Digest identifies the whole list: the SHA-256 of the encoded array of tools.
// With instructions, it is the SHA-256 of the encoded object
// {"instructions":...,"tools":[...]}, which can never have the same bytes as
// an array.
func (c *Catalog) Digest() string {
	h := sha256.New()
	if c.Instructions != nil {
		h.Write([]byte(`{"instructions":`))
		h.Write(c.Instructions)
		h.Write([]byte(`,"tools":`))
	}
	h.Write([]byte{'['})
	for i, tool := range c.Tools {
		if i > 0 {
			h.Write([]byte{','})
		}
		h.Write(tool.Definition)
	}
	h.Write([]byte{']'})
	if c.Instructions != nil {
		h.Write([]byte{'}'})
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

// Encode returns encoding v1: RFC 8785 key order and string escaping, no
// whitespace, and the original spelling of every number. Changing these bytes
// requires a new baseline format version.
func Encode(v jsontext.Value) (jsontext.Value, error) {
	v = v.Clone()
	err := v.Canonicalize(
		jsontext.CanonicalizeRawInts(false),
		jsontext.CanonicalizeRawFloats(false),
	)
	return v, err
}

// CheckDepth rejects data that is not exactly one valid JSON value or that
// nests deeper than limit. It stops at the first level past the limit.
func CheckDepth(data []byte, limit int) error {
	d := jsontext.NewDecoder(bytes.NewReader(data))
	for {
		_, err := d.ReadToken()
		if err != nil {
			return jsonError(noEOF(err), data)
		}
		depth := d.StackDepth()
		if depth > limit {
			return fmt.Errorf("JSON nests deeper than %d levels", limit)
		}
		if depth == 0 {
			break
		}
	}
	if _, err := d.ReadToken(); err != io.EOF {
		return errors.New("invalid JSON: unexpected data after the first value")
	}
	return nil
}

func newTool(definition jsontext.Value) (Tool, error) {
	if definition.Kind() != '{' {
		return Tool{}, errors.New("not an object")
	}
	var fields struct {
		Name         jsontext.Value `json:"name"`
		InputSchema  jsontext.Value `json:"inputSchema"`
		OutputSchema jsontext.Value `json:"outputSchema"`
	}
	if err := jsonv2.Unmarshal(definition, &fields); err != nil {
		return Tool{}, err
	}
	if fields.Name.Kind() != '"' {
		return Tool{}, errors.New("name is missing or not a string")
	}
	name, err := jsontext.AppendUnquote(nil, fields.Name)
	if err != nil {
		return Tool{}, err
	}
	if len(name) == 0 {
		return Tool{}, errors.New("name is empty")
	}
	if fields.InputSchema.Kind() != '{' {
		return Tool{}, fmt.Errorf("%q: inputSchema is missing or not an object", name)
	}
	if !isNull(fields.OutputSchema) && fields.OutputSchema.Kind() != '{' {
		return Tool{}, fmt.Errorf("%q: outputSchema is not an object", name)
	}
	encoded, err := Encode(definition)
	if err != nil {
		return Tool{}, err
	}
	sum := sha256.Sum256(encoded)
	return Tool{
		Name:        string(name),
		Definition:  encoded,
		Fingerprint: "sha256:" + hex.EncodeToString(sum[:]),
	}, nil
}

// checkFormat recognizes common export mistakes, so the error can say what to
// do instead of reporting a stray byte.
func checkFormat(data []byte) error {
	if bytes.HasPrefix(data, []byte("\xff\xfe")) || bytes.HasPrefix(data, []byte("\xfe\xff")) ||
		bytes.HasPrefix(data, []byte("{\x00")) || bytes.HasPrefix(data, []byte("\x00{")) {
		return errors.New("the export is UTF-16; save it as UTF-8 (Windows PowerShell writes UTF-16 with >)")
	}
	text := bytes.TrimLeft(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")), " \t\r\n")
	if len(text) == 0 {
		return errors.New("the export is empty; the server may have refused the request or not answered in time")
	}
	return nil
}

// errorDetail quotes the message of an error response, so the reader can tell
// a refused sign-in from an unknown method. A JSON-RPC error is an object with
// a message; other services often send a plain string.
func errorDetail(v jsontext.Value) string {
	message, code := v, jsontext.Value(nil)
	if v.Kind() == '{' {
		var e struct {
			Code    jsontext.Value `json:"code"`
			Message jsontext.Value `json:"message"`
		}
		if jsonv2.Unmarshal(v, &e) != nil {
			return ""
		}
		message, code = e.Message, e.Code
	}
	if message.Kind() != '"' {
		return ""
	}
	text, err := jsontext.AppendUnquote(nil, message)
	if err != nil {
		return ""
	}
	const limit = 200
	detail := ": " + strconv.Quote(string(text))
	if r := []rune(string(text)); len(r) > limit {
		detail = ": " + strconv.Quote(string(r[:limit])) + " (shortened)"
	}
	if code.Kind() == '0' && len(code) <= 20 {
		detail += " (code " + string(code) + ")"
	}
	return detail
}

func readEnvelope(data jsontext.Value, what string) (envelope, error) {
	var e envelope
	if data.Kind() == '[' && what == "the export" {
		// A list alone has no nextCursor, so it could be one page of a longer one.
		return e, fmt.Errorf(`%s is a JSON array; if it is the list of tools, save it as {"tools": [...]}, or save the server's whole answer`, what)
	}
	if data.Kind() != '{' {
		return e, fmt.Errorf("%s is not a JSON object", what)
	}
	if err := jsonv2.Unmarshal(data, &e); err != nil {
		return e, jsonError(err, nil)
	}
	return e, nil
}

// splitArray counts while it reads, so an oversized list stops early.
func splitArray(array jsontext.Value) ([]jsontext.Value, error) {
	if array.Kind() != '[' {
		return nil, errors.New("tools is not an array")
	}
	d := jsontext.NewDecoder(bytes.NewReader(array))
	if _, err := d.ReadToken(); err != nil {
		return nil, err
	}
	var items []jsontext.Value
	for d.PeekKind() != ']' {
		if len(items) == MaxTools {
			return nil, fmt.Errorf("more than %d tools", MaxTools)
		}
		item, err := d.ReadValue()
		if err != nil {
			return nil, noEOF(err)
		}
		items = append(items, item.Clone())
	}
	return items, nil
}

// isNull reports whether a field is absent or an explicit null.
func isNull(v jsontext.Value) bool {
	return v == nil || v.Kind() == 'n'
}

// maxQuoted is how much of a file an error quotes.
const maxQuoted = 40

// jsonError describes a JSON syntax error so a person can find it: a line and
// column of data instead of a byte offset, and a hint for a file that ends
// early. Without data, it names the place by its JSON Pointer.
func jsonError(err error, data []byte) error {
	var se *jsontext.SyntacticError
	errors.As(err, &se)
	where := ""
	if se != nil && se.JSONPointer != "" {
		where = " inside " + strconv.Quote(clipText(string(se.JSONPointer), 100))
	}
	switch {
	case errors.Is(err, io.ErrUnexpectedEOF):
		return fmt.Errorf("invalid JSON: it ends early%s, so the file may be cut off", where)
	case se == nil || se.Err == nil:
		return fmt.Errorf("invalid JSON: %w", err)
	case se.Err == jsontext.ErrDuplicateName:
		where = ""
		if parent := se.JSONPointer.Parent(); parent != "" {
			where = " inside " + strconv.Quote(clipText(string(parent), 100))
		}
		return fmt.Errorf("invalid JSON: duplicate key %s%s", strconv.Quote(clipText(se.JSONPointer.LastToken(), 100)), where)
	case data == nil:
		return fmt.Errorf("invalid JSON%s: %w", where, se.Err)
	}
	line, column := position(data, se.ByteOffset)
	return fmt.Errorf("invalid JSON at line %d, column %d: %w", line, column, se.Err)
}

// notJSON describes a file that does not start with JSON, such as a log line
// or an HTML error page.
func notJSON(data []byte) error {
	first, _, _ := bytes.Cut(bytes.TrimLeft(data, " \t\r\n"), []byte("\n"))
	start := strconv.Quote(clipText(string(bytes.TrimRight(first, "\r")), maxQuoted))
	if bytes.HasPrefix(first, []byte("<")) {
		return fmt.Errorf("the export looks like HTML, not JSON (it starts with %s); check the server address", start)
	}
	return fmt.Errorf("the export is not JSON; it starts with %s", start)
}

// position returns the line and column of a byte offset, both counted from 1.
func position(data []byte, offset int64) (line, column int) {
	offset = min(max(offset, 0), int64(len(data)))
	before := data[:offset]
	line = bytes.Count(before, []byte("\n")) + 1
	column = utf8.RuneCount(before[bytes.LastIndexByte(before, '\n')+1:]) + 1
	return line, column
}

// clipText shortens untrusted text that an error quotes.
func clipText(s string, limit int) string {
	if r := []rune(s); len(r) > limit {
		return string(r[:limit]) + "..."
	}
	return s
}

func noEOF(err error) error {
	if err == io.EOF {
		return io.ErrUnexpectedEOF
	}
	return err
}
