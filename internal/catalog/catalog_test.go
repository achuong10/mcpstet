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
		"not an object":        {"[]", "not a JSON object"},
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
		"trailing value":       {list(a) + "{}", "after the first value"},
		"trailing junk":        {list(a) + "x", "after the first value"},
		"cut off":              {`{"tools":[` + a, "unexpected EOF"},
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
		"stream, two answers":  {"data: " + rpc + "\n\ndata: " + rpc + "\n\n", "2 JSON-RPC responses"},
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
		if len(out) <= MaxExportBytes && mustParse(t, out).Digest() != c.Digest() {
			t.Fatal("digest changed after a round trip")
		}
	})
}
