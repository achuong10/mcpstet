package catalog

import (
	"encoding/json/jsontext"
	"fmt"
	"os"
	"strings"
	"testing"
)

// tool returns a minimal valid definition with extra fields appended.
func tool(name, extra string) string {
	return fmt.Sprintf(`{"name":%q,"inputSchema":{"type":"object"}%s}`, name, extra)
}

func list(tools ...string) string { return `{"tools":[` + strings.Join(tools, ",") + `]}` }

func mustParse(t testing.TB, s string) *Catalog {
	t.Helper()
	c, err := Parse([]byte(s))
	if err != nil {
		t.Fatalf("Parse(%.80q): %v", s, err)
	}
	return c
}

// These hashes are part of baseline format 1. If one changes, every existing
// baseline breaks, so a change needs a new format version.
func TestGoldenVectors(t *testing.T) {
	for _, tc := range []struct{ file, tool, digest string }{
		{"before.json",
			"sha256:eb760f5ad338a87a55ed38d3ad9d9dd00ac3a30b992f999d6f04c3d0f72baa36",
			"sha256:6902c8ab9fcd7ba1226c7fcaee9740605d5d15456ea4e9e8ea5f82d16ce08059"},
		{"after.json",
			"sha256:8d1292da93aa93e4f0cc19a05698b4c46f4ca9edd5c7e068d0786e6715030188",
			"sha256:3e608c1fa356e779bcd2139768ad61a6cb9c477c72d3ef30f84fddce229902ff"},
	} {
		data, err := os.ReadFile("../../testdata/" + tc.file)
		if err != nil {
			t.Fatal(err)
		}
		c := mustParse(t, string(data))
		if c.Tools[0].Fingerprint != tc.tool || c.Digest() != tc.digest {
			t.Errorf("%s: got %s and %s", tc.file, c.Tools[0].Fingerprint, c.Digest())
		}
	}
	if got := mustParse(t, list()).Digest(); got != "sha256:4f53cda18c2baa0c0354bb5f9a3ecbe5ed12ab4d8e11ba873c2f11161202b945" {
		t.Errorf("empty list: got %s", got)
	}

	// The same tool with instructions, which baseline format 2 records.
	data, err := os.ReadFile("../../testdata/instructions.json")
	if err != nil {
		t.Fatal(err)
	}
	c := mustParse(t, string(data))
	if c.Tools[0].Fingerprint != "sha256:eb760f5ad338a87a55ed38d3ad9d9dd00ac3a30b992f999d6f04c3d0f72baa36" ||
		c.Digest() != "sha256:89c2d83f02c71b68ca4c2cd7f0c5a891d8d305ebfd20b3e1b053867355f0d9a4" {
		t.Errorf("instructions.json: got %s and %s", c.Tools[0].Fingerprint, c.Digest())
	}
}

func TestEncode(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"keys sort and spacing goes", `{ "b" : 1, "a" : [ 2, 1 ] }`, `{"a":[2,1],"b":1}`},
		{"numbers keep their spelling", `[1,1.0,1e2,12345678901234567890,-0]`, `[1,1.0,1e2,12345678901234567890,-0]`},
		{"string escapes are minimal", `"\u0041\u003c\u00e9\/\u0008\u001b"`, `"A<é/\b\u001b"`},
		{"keys sort by UTF-16 units", "{\"\uffff\":1,\"\U0001F600\":2}", "{\"\U0001F600\":2,\"\uffff\":1}"},
	} {
		got, err := Encode(jsontext.Value(tc.in))
		if err != nil || string(got) != tc.want {
			t.Errorf("%s: got %s, %v; want %s", tc.name, got, err, tc.want)
		}
	}
}

func TestParseAccepts(t *testing.T) {
	a, b := tool("a", ""), tool("b", "")
	rpc := `{"jsonrpc":"2.0","id":2,"result":` + list(a, b) + `}`
	for name, in := range map[string]string{
		"bare":                 list(a, b),
		"reordered tools":      list(b, a),
		"reordered keys":       list(`{"inputSchema":{"type":"object"},"name":"a"}`, b),
		"byte order mark":      "\xef\xbb\xbf" + list(a, b),
		"JSON-RPC response":    `{"jsonrpc":"2.0","id":1,"result":` + list(a, b) + `}`,
		"result, no jsonrpc":   `{"result":` + list(a, b) + `}`,
		"null cursor":          `{"nextCursor":null,"tools":[` + a + "," + b + `]}`,
		"complete result type": `{"resultType":"complete","ttlMs":5,"cacheScope":"public","tools":[` + a + "," + b + `]}`,
		"trailing spacing":     list(a, b) + "\r\n",
		// A decoy must not replace the list that a strict client sees.
		"decoy Tools key": `{"tools":[` + a + "," + b + `],"Tools":[]}`,
		// HTTP servers often answer with an event stream.
		"event stream":      "event: message\ndata: " + rpc + "\n\n",
		"stream with CRLF":  "event: message\r\ndata: " + rpc + "\r\n\r\n",
		"stream with CR":    "data:" + rpc + "\r\r",
		"stream, split":     "data: {\"jsonrpc\":\"2.0\",\"id\":2,\ndata: \"result\":" + list(a, b) + "}\n\n",
		"stream after mark": "\xef\xbb\xbf\n\ndata: " + rpc + "\n\n",
		// Comments, other fields, other event types, notifications and server
		// requests are not part of the list.
		"stream with extras": ": comment\nretry: 1000\nid: 7\nevent: message\n" +
			"data: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/message\",\"params\":{}}\n\n" +
			"event: ping\ndata: not JSON\n\n" +
			"data: {\"jsonrpc\":\"2.0\",\"id\":9,\"method\":\"ping\"}\n\n" +
			"id: 8\ndata: " + rpc + "\n\n",
	} {
		c, err := Parse([]byte(in))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if c.Digest() != mustParse(t, list(a, b)).Digest() {
			t.Errorf("%s: digest differs from the plain list", name)
		}
	}
	if c := mustParse(t, list()); len(c.Tools) != 0 {
		t.Error("an empty list must be valid")
	}
	if c := mustParse(t, list(tool("a", `,"outputSchema":null`))); !strings.Contains(string(c.Tools[0].Definition), `"outputSchema":null`) {
		t.Error("a null outputSchema must be kept")
	}
	if c := mustParse(t, list(tool("a", `,"x-vendor":{"k":[1]}`))); !strings.Contains(string(c.Tools[0].Definition), `"x-vendor":{"k":[1]}`) {
		t.Error("unknown fields must be kept")
	}
}

func TestParseRejects(t *testing.T) {
	a := tool("a", "")
	rpc := `{"jsonrpc":"2.0","id":2,"result":` + list(a) + `}`
	for name, tc := range map[string]struct{ in, want string }{
		"empty file":           {"", "empty"},
		"only spacing":         {" \n", "empty"},
		"not an object":        {`"tools"`, "the export is not a JSON object"},
		"only the array":       {`[{"name":"a","inputSchema":{"type":"object"}}]`, `the export is a JSON array; if it is the list of tools, save it as {"tools": [...]}, or save the server's whole answer`},
		"array as the result":  {`{"result":[]}`, "result is not a JSON object"},
		"null":                 {"null", "not a JSON object"},
		"no tools":             {"{}", "no tools array"},
		"null tools":           {`{"tools":null}`, "no tools array"},
		"only a decoy":         {`{"Tools":[]}`, "no tools array"},
		"tools not an array":   {`{"tools":{}}`, "not an array"},
		"tools and result":     {`{"tools":[],"result":{"tools":[]}}`, "ambiguous"},
		"null result":          {`{"result":null}`, "not a JSON object"},
		"error response":       {`{"jsonrpc":"2.0","id":1,"error":{"code":1}}`, "error response, not a tool list"},
		"error and result":     {`{"error":{},"result":{"tools":[]}}`, "error response, not a tool list"},
		"error message":        {`{"jsonrpc":"2.0","id":2,"error":{"code":-32601,"message":"Method not found"}}`, `list: "Method not found" (code -32601)`},
		"error string":         {`{"error":"invalid_token","error_description":"Authentication required"}`, `list: "invalid_token"`},
		"long error":           {`{"error":"` + strings.Repeat("x", 300) + `"}`, `"` + strings.Repeat("x", 200) + `" (shortened)`},
		"wrong jsonrpc":        {`{"jsonrpc":"1.0","result":{"tools":[]}}`, "jsonrpc"},
		"paged":                {`{"tools":[],"nextCursor":"x"}`, "nextCursor"},
		"empty cursor":         {`{"result":{"tools":[],"nextCursor":""}}`, "nextCursor"},
		"input required":       {`{"resultType":"input_required","tools":[]}`, "resultType"},
		"trailing value":       {list(a) + "{}", "response 2 is neither a tools/list result"},
		"trailing junk":        {list(a) + "x", "invalid character 'x'"},
		"cut off":              {`{"tools":[` + a, `ends early inside "/tools", so the file may be cut off`},
		"syntax error":         {"{\n  \"tools\": [x]\n}", "invalid JSON at line 2, column 13: invalid character 'x'"},
		"not JSON":             {"Server started on port 3000\n" + list(a), `the export is not JSON; it starts with "Server started on port 3000"`},
		"HTML page":            {"<!DOCTYPE html>\n<html>", `looks like HTML, not JSON (it starts with "<!DOCTYPE html>")`},
		"duplicate key place":  {list(`{"name":"a","name":"a","inputSchema":{}}`), `duplicate key "name" inside "/tools/0"`},
		"duplicate key":        {list(`{"name":"a","name":"a","inputSchema":{}}`), "duplicate"},
		"deep duplicate":       {list(tool("a", `,"x":[{"k":1,"\u006b":2}]`)), "duplicate"},
		"duplicate tools key":  {`{"tools":[],"tools":[]}`, "duplicate"},
		"invalid UTF-8":        {list(tool("a", ",\"x\":\"\xff\"")), "UTF-8"},
		"lone surrogate":       {list(tool("a", `,"x":"\ud800"`)), "surrogate"},
		"tool not an object":   {`{"tools":[1]}`, "not an object"},
		"no name":              {`{"tools":[{"inputSchema":{}}]}`, "name is missing"},
		"decoy Name key":       {`{"tools":[{"Name":"a","inputSchema":{}}]}`, "name is missing"},
		"name not a string":    {`{"tools":[{"name":1,"inputSchema":{}}]}`, "name is missing"},
		"empty name":           {list(tool("", "")), "name is empty"},
		"same name twice":      {list(a, a), "duplicate tool name"},
		"no input schema":      {`{"tools":[{"name":"a"}]}`, "inputSchema"},
		"null input schema":    {`{"tools":[{"name":"a","inputSchema":null}]}`, "inputSchema"},
		"array input schema":   {`{"tools":[{"name":"a","inputSchema":[]}]}`, "inputSchema"},
		"array output schema":  {list(tool("a", `,"outputSchema":[]`)), "outputSchema"},
		"UTF-16 with mark":     {"\xff\xfe{\x00}\x00", "UTF-16"},
		"UTF-16 without mark":  {"{\x00}\x00", "UTF-16"},
		"stream, bare list":    {"event: message\ndata: " + list(a) + "\n\n", "message 1: has no method, result or error"},
		"stream, no response":  {"data: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/message\"}\n\n", "no JSON-RPC response"},
		"stream, other events": {"event: ping\ndata: " + rpc + "\n\n", "no JSON-RPC response"},
		"stream, two answers":  {"data: " + rpc + "\n\ndata: " + rpc + "\n\n", "two tools/list results"},
		"stream, not JSON":     {"data: x\n\n", "message 1: invalid JSON"},
		"stream, empty data":   {"data:\n\n", "message 1: invalid JSON"},
		"stream, array":        {"data: [" + rpc + "]\n\n", "not a JSON object"},
		"stream, both kinds":   {"data: {\"method\":\"a\",\"result\":{}}\n\n", "both a method"},
		"stream, cut off":      {"data: " + rpc, "middle of a line"},
		"stream, unfinished":   {"data: " + rpc + "\n", "before the blank line"},
		"stream, error":        {"data: {\"jsonrpc\":\"2.0\",\"id\":2,\"error\":{\"code\":-32601,\"message\":\"Method not found\"}}\n\n", `"Method not found"`},
		"stream, paged":        {"data: {\"result\":{\"tools\":[],\"nextCursor\":\"x\"}}\n\n", "nextCursor"},
		"stream, duplicate":    {"data: {\"result\":{},\"result\":{}}\n\n", "duplicate"},
		"stream, deep":         {"data: {\"result\":" + strings.Repeat("[", MaxDepth) + strings.Repeat("]", MaxDepth) + "}\n\n", "deeper"},
	} {
		_, err := Parse([]byte(tc.in))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v; want an error about %q", name, err, tc.want)
		}
	}
}

// initialize and discover return the result that holds instructions, as an
// MCP 2025-11-25 and a 2026-07-28 server send it.
func initialize(instructions string) string {
	return `{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2025-11-25","capabilities":{},` +
		`"serverInfo":{"name":"s","version":"1"}` + instructions + `}}`
}

func discover(instructions string) string {
	return `{"jsonrpc":"2.0","id":1,"result":{"supportedVersions":["2026-07-28"],"capabilities":{},` +
		`"resultType":"complete","ttlMs":0` + instructions + `}}`
}

func TestParseInstructions(t *testing.T) {
	a := tool("a", "")
	text := `,"instructions":"Use a.\nNever b."`
	rpc := `{"jsonrpc":"2.0","id":2,"result":` + list(a) + `}`
	for name, tc := range map[string]struct {
		in   string
		want string // the instructions in encoding v1, or "" for none
	}{
		"initialize":           {initialize(text) + "\n" + rpc + "\n", `"Use a.\nNever b."`},
		"discover":             {discover(text) + "\n" + rpc, `"Use a.\nNever b."`},
		"list first":           {rpc + "\r\n" + initialize(text), `"Use a.\nNever b."`},
		"no line break":        {initialize(text) + rpc, `"Use a.\nNever b."`},
		"bare results":         {`{"protocolVersion":"1","instructions":"x"}` + list(a), `"x"`},
		"after a mark":         {"\xef\xbb\xbf" + initialize(text) + "\n" + rpc, `"Use a.\nNever b."`},
		"canonical escapes":    {initialize(`,"instructions":"\u0041\u003c\/"`) + rpc, `"A</"`},
		"empty text":           {initialize(`,"instructions":""`) + rpc, `""`},
		"no instructions":      {initialize("") + rpc, ""},
		"null instructions":    {initialize(`,"instructions":null`) + rpc, ""},
		"notification skipped": {`{"jsonrpc":"2.0","method":"notifications/message","params":{"id":1}}` + "\n" + initialize(text) + rpc, `"Use a.\nNever b."`},
		"event streams":        {"event: message\ndata: " + initialize(text) + "\n\nevent: message\ndata: " + rpc + "\n\n", `"Use a.\nNever b."`},
		"streams with CRLF":    {"data: " + discover(text) + "\r\n\r\n\r\ndata: " + rpc + "\r\n\r\n", `"Use a.\nNever b."`},
	} {
		c, err := Parse([]byte(tc.in))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if string(c.Instructions) != tc.want || !c.HasServerResult || len(c.Tools) != 1 {
			t.Errorf("%s: got %s, %v, %d tools; want %s", name, c.Instructions, c.HasServerResult, len(c.Tools), tc.want)
		}
	}
	if c := mustParse(t, rpc); c.Instructions != nil || c.HasServerResult {
		t.Error("a tool list alone has no instructions")
	}

	// The digest covers the instructions, and stays the same without them.
	plain := mustParse(t, list(a)).Digest()
	if mustParse(t, initialize("")+rpc).Digest() != plain {
		t.Error("a result without instructions must not change the digest")
	}
	one, two := mustParse(t, initialize(`,"instructions":"x"`)+rpc), mustParse(t, initialize(`,"instructions":"y"`)+rpc)
	if one.Digest() == plain || one.Digest() == two.Digest() {
		t.Error("the digest must change with the instructions")
	}
}

func TestParseRejectsTwoResponses(t *testing.T) {
	a := tool("a", "")
	rpc := `{"jsonrpc":"2.0","id":2,"result":` + list(a) + `}`
	init := initialize(`,"instructions":"x"`)
	for name, tc := range map[string]struct{ in, want string }{
		"three responses":        {init + rpc + discover(""), "more than two responses"},
		"three in a stream":      {"data: " + init + "\n\ndata: " + rpc + "\n\ndata: " + discover("") + "\n\n", "more than two responses"},
		"two tool lists":         {rpc + "\n" + rpc, "two tools/list results"},
		"two server results":     {init + "\n" + discover(""), "two initialize or server/discover results"},
		"only initialize":        {init, "no tools/list result"},
		"neither kind":           {init + "{}", "response 2 is neither"},
		"both kinds":             {`{"protocolVersion":"1","tools":[]}`, "both tools and a protocol version"},
		"instructions number":    {initialize(`,"instructions":1`) + rpc, "instructions is not a string"},
		"instructions object":    {initialize(`,"instructions":{"text":"x"}`) + rpc, "instructions is not a string"},
		"initialize error":       {`{"jsonrpc":"2.0","id":1,"error":{"code":-32001,"message":"Unauthorized"}}` + rpc, `response 1 is an error response: "Unauthorized" (code -32001)`},
		"wrong jsonrpc":          {init + `{"jsonrpc":"1.0","result":` + list(a) + `}`, `response 2: jsonrpc`},
		"incomplete result":      {`{"result":{"supportedVersions":[],"resultType":"input_required"}}` + rpc, "response 1: resultType"},
		"version beside":         {`{"result":` + list(a) + `,"protocolVersion":"1"}`, "both protocolVersion and result"},
		"instructions beside":    {`{"result":` + list(a) + `,"instructions":"x"}`, "both instructions and result"},
		"second not an object":   {init + "\n[]", "response 2 is not a JSON object"},
		"second cut off":         {init + "\n" + rpc[:20], "may be cut off"},
		"second too deep":        {init + strings.Repeat("[", MaxDepth+1), "deeper"},
		"both method and result": {`{"method":"x","result":{}}` + rpc, "JSON value 1: has both a method"},
		"JSON then stream":       {init + "\nevent: message\ndata: " + rpc + "\n\n", "JSON followed by an event stream"},
		"stream then JSON":       {"event: message\ndata: " + rpc + "\n\n" + init + "\n", "starts with {"},
	} {
		_, err := Parse([]byte(tc.in))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v; want an error about %q", name, err, tc.want)
		}
	}
}

func TestLimits(t *testing.T) {
	nested := func(levels int) string {
		// The export, the tools array and the tool take three levels.
		n := levels - 3
		return list(tool("a", `,"x":`+strings.Repeat("[", n)+strings.Repeat("]", n)))
	}
	mustParse(t, nested(MaxDepth))
	if _, err := Parse([]byte(nested(MaxDepth + 1))); err == nil || !strings.Contains(err.Error(), "deeper") {
		t.Errorf("depth %d: got %v", MaxDepth+1, err)
	}

	many := make([]string, MaxTools+1)
	for i := range many {
		many[i] = tool(fmt.Sprintf("t%d", i), "")
	}
	mustParse(t, list(many[:MaxTools]...))
	if _, err := Parse([]byte(list(many...))); err == nil || !strings.Contains(err.Error(), "more than 2000 tools") {
		t.Errorf("%d tools: got %v", len(many), err)
	}

	small := list(tool("a", ""))
	exact := small + strings.Repeat(" ", MaxExportBytes-len(small))
	mustParse(t, exact)
	if _, err := Parse([]byte(exact + " ")); err == nil || !strings.Contains(err.Error(), "larger") {
		t.Errorf("too large: got %v", err)
	}
}

func FuzzParse(f *testing.F) {
	for _, name := range []string{"before.json", "chrome-devtools-mcp/1.13.0.json"} {
		data, err := os.ReadFile("../../testdata/" + name)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(data)
	}
	f.Add([]byte(`{"result":{"tools":[{"name":"\u202e","inputSchema":{"a":1.0,"b":[null,true]}}]}}`))
	f.Add([]byte("event: message\r\ndata: {\"method\":\"x\"}\r\n\r\ndata: {\"id\":2,\n" +
		"data: \"result\":{\"tools\":[{\"name\":\"a\",\"inputSchema\":{}}]}}\n\n"))
	f.Add([]byte(`{"result":{"protocolVersion":"1","instructions":"a\u202eb"}}{"tools":[]}`))
	f.Add([]byte("data: {\"result\":{\"supportedVersions\":[],\"instructions\":\"\\u0041\"}}\n\ndata: {\"result\":{\"tools\":[]}}\n\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		c, err := Parse(data)
		if err != nil {
			return
		}
		// Encoding is stable, and parsing what we encoded changes nothing.
		var tools []string
		for _, tool := range c.Tools {
			again, err := Encode(tool.Definition)
			if err != nil || string(again) != string(tool.Definition) {
				t.Fatalf("encoding is not stable: %s, %v", tool.Definition, err)
			}
			tools = append(tools, string(tool.Definition))
		}
		out := list(tools...)
		if c.HasServerResult {
			field := ""
			if c.Instructions != nil {
				again, err := Encode(c.Instructions)
				if err != nil || string(again) != string(c.Instructions) {
					t.Fatalf("encoding is not stable: %s, %v", c.Instructions, err)
				}
				field = `,"instructions":` + string(c.Instructions)
			}
			out = `{"protocolVersion":"1"` + field + "}\n" + out
		}
		if len(out) <= MaxExportBytes && mustParse(t, out).Digest() != c.Digest() {
			t.Fatal("digest changed after a round trip")
		}
	})
}

// Only a short text that cannot hold a sentence, markup or a hidden character
// counts as a version.
func TestAllowedVersion(t *testing.T) {
	for _, ok := range []string{"", "1.14.0", "2025-12-23", "v1.0.0-rc.1+build5", strings.Repeat("9", 32)} {
		if got := AllowedVersion(ok); got != ok {
			t.Errorf("%q became %q", ok, got)
		}
	}
	for _, bad := range []string{"1 0", "<b>1</b>", "1.0\u200b", "1.0\n", "1.0é", "%q", "1_0", "\xff", strings.Repeat("9", 33), strings.Repeat("9", 10_000)} {
		if got := AllowedVersion(bad); got != "" {
			t.Errorf("%.40q is allowed", bad)
		}
	}
}
