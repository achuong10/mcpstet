package baseline

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/alx-chuong/mcpstet/internal/catalog"
)

func parse(t *testing.T, s string) *catalog.Catalog {
	t.Helper()
	c, err := catalog.Parse([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

const twoTools = `{"tools":[{"name":"b","inputSchema":{"z":1.0,"a":"<\u202e>"}},{"name":"a","inputSchema":{}}]}`

const twoToolsFile = `{
  "formatVersion": 1,
  "server": "tickets",
  "tools": [
    {
      "name": "a",
      "fingerprint": "sha256:FP_A",
      "definition": {
        "inputSchema": {},
        "name": "a"
      }
    },
    {
      "name": "b",
      "fingerprint": "sha256:FP_B",
      "definition": {
        "inputSchema": {
          "a": "<\u202e>",
          "z": 1.0
        },
        "name": "b"
      }
    }
  ]
}
`

func encode(t *testing.T, s string) []byte {
	t.Helper()
	data, err := Encode("tickets", parse(t, s))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// withInstructions puts an initialize result before an export.
func withInstructions(instructions, export string) string {
	return `{"result":{"protocolVersion":"2025-11-25","instructions":` + instructions + `}}` + "\n" + export
}

// People review this file in pull requests, so its layout is part of the format.
func TestEncodeLayout(t *testing.T) {
	c := parse(t, twoTools)
	want := strings.NewReplacer("sha256:FP_A", c.Tools[0].Fingerprint, "sha256:FP_B", c.Tools[1].Fingerprint).Replace(twoToolsFile)
	if got := string(encode(t, twoTools)); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	// An initialize result without instructions changes nothing.
	if got := string(encode(t, withInstructions("null", twoTools))); got != want {
		t.Errorf("without instructions, got\n%s\nwant\n%s", got, want)
	}

	// Instructions need format 2 and come before the tools, on one line.
	want = strings.Replace(want, `"formatVersion": 1,
  "server": "tickets",`, `"formatVersion": 2,
  "server": "tickets",
  "instructions": "Use a.\nNever \u202eb\\.",`, 1)
	if got := string(encode(t, withInstructions(`"Use a.\nNever \u202eb\\."`, twoTools))); got != want {
		t.Errorf("with instructions, got\n%s\nwant\n%s", got, want)
	}
}

// A deeply nested list grows many times its size once indented. A file that
// would pass the limit is refused while it is written, not after.
func TestEncodeRefusesOversizedFiles(t *testing.T) {
	n := 600_000
	deep := strings.Repeat("[", 60) + strings.Repeat("0,", n-1) + "0" + strings.Repeat("]", 60)
	c := parse(t, `{"tools":[{"name":"a","inputSchema":{},"x":`+deep+`}]}`)
	if _, err := Encode("tickets", c); err == nil || !strings.Contains(err.Error(), "larger than 64 MiB") {
		t.Errorf("got %v", err)
	}
}

func TestRoundTrip(t *testing.T) {
	deep := strings.Repeat("[", catalog.MaxDepth-3) + strings.Repeat("]", catalog.MaxDepth-3)
	upgrade, err := os.ReadFile("../../testdata/chrome-devtools-mcp/1.14.0.json")
	if err != nil {
		t.Fatal(err)
	}
	for name, in := range map[string]string{
		"two tools":          twoTools,
		"empty":              `{"tools":[]}`,
		"deepest":            `{"tools":[{"name":"a","inputSchema":{},"x":` + deep + `}]}`,
		"real server":        string(upgrade),
		"instructions":       withInstructions(`"Use a.\r\n\u202e"`, twoTools),
		"empty instructions": withInstructions(`""`, `{"tools":[]}`),
	} {
		c := parse(t, in)
		data := encode(t, in)
		// Git may check the file out with Windows line endings.
		for _, file := range [][]byte{data, bytes.ReplaceAll(data, []byte("\n"), []byte("\r\n"))} {
			back, err := Decode("tickets", file)
			if err != nil {
				t.Errorf("%s: %v", name, err)
			} else if back.Digest() != c.Digest() || string(back.Instructions) != string(c.Instructions) {
				t.Errorf("%s: digest changed", name)
			}
		}
	}
}

func TestDecodeRejects(t *testing.T) {
	good := string(encode(t, twoTools))
	swap := func(old, new string) string {
		if !strings.Contains(good, old) {
			t.Fatalf("no %q in the sample", old)
		}
		return strings.Replace(good, old, new, 1)
	}
	version2 := func(field string) string {
		return strings.Replace(swap(`"formatVersion": 1`, `"formatVersion": 2`), `"server": "tickets",`, `"server": "tickets", `+field, 1)
	}
	for name, tc := range map[string]struct{ in, want string }{
		"empty":               {"", "invalid JSON"},
		"cut off":             {good[:len(good)/2], "invalid JSON"},
		"merge conflict":      {"<<<<<<< HEAD\n" + good, "invalid JSON"},
		"edited definition":   {swap(`"z": 1.0`, `"z": 2.0`), "fingerprint"},
		"edited fingerprint":  {swap("sha256:", "sha256:0"), "fingerprint"},
		"edited name":         {swap(`"name": "a",`, `"name": "c",`), "another name"},
		"later version":       {swap(`"formatVersion": 1`, `"formatVersion": 3`), "unsupported formatVersion"},
		"version 2, no text":  {swap(`"formatVersion": 1`, `"formatVersion": 2`), "formatVersion 2 needs instructions"},
		"version 2, null":     {version2(`"instructions": null,`), "formatVersion 2 needs instructions"},
		"version 1 with text": {swap(`"server": "tickets",`, `"server": "tickets", "instructions": "x",`), "formatVersion 1 cannot hold instructions"},
		"text not a string":   {version2(`"instructions": ["x"],`), "instructions is not a string"},
		"version as text":     {swap(`"formatVersion": 1`, `"formatVersion": "1"`), "formatVersion"},
		"other server":        {swap(`"server": "tickets"`, `"server": "other"`), "belongs to"},
		"unknown field":       {swap(`"server"`, `"note": 1, "server"`), "unknown"},
		"duplicate field":     {swap(`"server"`, `"server": "x", "server"`), "duplicate"},
		"no tools":            {`{"formatVersion":1,"server":"tickets"}`, "tools is missing"},
		"null tools":          {`{"formatVersion":1,"server":"tickets","tools":null}`, "tools is missing"},
		"no definition":       {`{"formatVersion":1,"server":"tickets","tools":[{"name":"a"}]}`, "not an object"},
		"trailing data":       {good + "{}", "after the first value"},
	} {
		_, err := Decode("tickets", []byte(tc.in))
		if !errors.Is(err, ErrCorrupt) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v; want corruption about %q", name, err, tc.want)
		}
	}
}

func TestCheckName(t *testing.T) {
	for _, name := range []string{"a", "tickets", "my-server_2", "console", "com10", "a" + strings.Repeat("b", 62)} {
		if err := CheckName(name); err != nil {
			t.Errorf("%q: %v", name, err)
		}
	}
	for _, name := range []string{"", "A", "1a", "-a", "a.b", "a/b", `a\b`, "..", "a\n", "é", "con", "nul", "com1", "lpt9", "a" + strings.Repeat("b", 63)} {
		if CheckName(name) == nil {
			t.Errorf("%q must be rejected", name)
		}
	}
}

func TestCheckNameSuggests(t *testing.T) {
	for name, want := range map[string]string{
		"Tickets":               "; try --name tickets",
		"My Server":             "; try --name my-server",
		"1st.api":               "; try --name st-api",
		"con":                   "reserved by Windows; try --name con-server",
		"é":                     "(63 characters at most)",
		strings.Repeat("A", 70): "; try --name " + strings.Repeat("a", 63),
	} {
		err := CheckName(name)
		if err == nil || !strings.HasSuffix(err.Error(), want) {
			t.Errorf("%q: got %v, want it to end with %q", name, err, want)
		}
	}
	if err := CheckName("Tickets"); err == nil || !strings.Contains(err.Error(), `server name "Tickets" is not allowed`) {
		t.Errorf("the error must quote the name: %v", err)
	}
}

func open(t *testing.T) (*Store, string) {
	t.Helper()
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, dir
}

func expectFile(t *testing.T, dir, want string) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(dir, Dir))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "tickets.json" {
		t.Errorf("unexpected files: %v", entries)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, Dir, "tickets.json")); string(got) != want {
		t.Errorf("baseline holds %q, want %q", got, want)
	}
}

func TestCreateNeverReplaces(t *testing.T) {
	s, dir := open(t)
	if _, err := s.Read("tickets"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing baseline: got %v", err)
	}
	if err := s.Create("tickets", []byte("one")); err != nil {
		t.Fatal(err)
	}
	if err := s.Create("tickets", []byte("two")); !errors.Is(err, fs.ErrExist) {
		t.Errorf("second create: got %v", err)
	}
	expectFile(t, dir, "one")
}

func TestReplace(t *testing.T) {
	boom := errors.New("disk full")
	for name, tc := range map[string]struct {
		setup func(s *Store, path string)
		err   error
		want  string
	}{
		"success": {func(*Store, string) {}, nil, "new"},
		"baseline edited during review": {func(s *Store, path string) {
			s.beforeCommit = func() { os.WriteFile(path, []byte("edited"), 0o644) }
		}, ErrChanged, "edited"},
		"write fails halfway": {func(s *Store, _ string) {
			s.write = func(f *os.File, data []byte) error {
				f.Write(data[:1])
				return boom
			}
		}, boom, "old"},
	} {
		t.Run(name, func(t *testing.T) {
			s, dir := open(t)
			if err := s.Create("tickets", []byte("old")); err != nil {
				t.Fatal(err)
			}
			tc.setup(s, filepath.Join(dir, Dir, "tickets.json"))
			if err := s.Replace("tickets", []byte("old"), []byte("new")); !errors.Is(err, tc.err) {
				t.Errorf("got %v, want %v", err, tc.err)
			}
			expectFile(t, dir, tc.want)
		})
	}
}

func TestReplaceDeletedBaseline(t *testing.T) {
	s, dir := open(t)
	if err := s.Create("tickets", []byte("old")); err != nil {
		t.Fatal(err)
	}
	s.beforeCommit = func() { os.Remove(filepath.Join(dir, Dir, "tickets.json")) }
	if err := s.Replace("tickets", []byte("old"), []byte("new")); !errors.Is(err, ErrChanged) {
		t.Errorf("got %v", err)
	}
	if entries, _ := os.ReadDir(filepath.Join(dir, Dir)); len(entries) != 0 {
		t.Errorf("files left behind: %v", entries)
	}
}

func TestCreateFailureLeavesNothing(t *testing.T) {
	s, dir := open(t)
	s.write = func(f *os.File, data []byte) error {
		f.Write(data[:1])
		return errors.New("disk full")
	}
	if s.Create("tickets", []byte("one")) == nil {
		t.Fatal("want an error")
	}
	if entries, _ := os.ReadDir(filepath.Join(dir, Dir)); len(entries) != 0 {
		t.Errorf("files left behind: %v", entries)
	}
}

func TestLinksAreRefused(t *testing.T) {
	link := func(t *testing.T, target, path string) {
		t.Helper()
		if err := os.Symlink(target, path); err != nil {
			t.Skipf("cannot create links here: %v", err)
		}
	}
	junction := func(t *testing.T, target, path string) {
		t.Helper()
		if runtime.GOOS != "windows" {
			t.Skip("junctions are a Windows feature")
		}
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", path, target).CombinedOutput(); err != nil {
			t.Fatalf("mklink: %v %s", err, out)
		}
	}
	for name, makeLink := range map[string]func(*testing.T, string, string){"symlink": link, "junction": junction} {
		// Links inside the project are refused as well as links out of it.
		for _, where := range []string{"outside", "inside"} {
			t.Run(name+" folder "+where, func(t *testing.T) {
				s, dir := open(t)
				target := t.TempDir()
				if where == "inside" {
					target = filepath.Join(dir, "elsewhere")
					os.Mkdir(target, 0o755)
				}
				secret := filepath.Join(target, "tickets.json")
				os.WriteFile(secret, []byte("old"), 0o644)
				makeLink(t, target, filepath.Join(dir, Dir))

				if _, err := s.Read("tickets"); err == nil || !strings.Contains(err.Error(), "link") {
					t.Errorf("Read: got %v", err)
				}
				if s.Create("other", []byte("new")) == nil {
					t.Error("Create followed the link")
				}
				if s.Replace("tickets", []byte("old"), []byte("new")) == nil {
					t.Error("Replace followed the link")
				}
				if entries, _ := os.ReadDir(target); len(entries) != 1 {
					t.Errorf("target changed: %v", entries)
				}
				if got, _ := os.ReadFile(secret); string(got) != "old" {
					t.Errorf("target file changed to %q", got)
				}
			})
		}
	}
	t.Run("symlink file", func(t *testing.T) {
		s, dir := open(t)
		os.Mkdir(filepath.Join(dir, Dir), 0o755)
		target := filepath.Join(dir, "real.json")
		os.WriteFile(target, []byte("old"), 0o644)
		link(t, target, filepath.Join(dir, Dir, "tickets.json"))
		if _, err := s.Read("tickets"); err == nil || !strings.Contains(err.Error(), "link") {
			t.Errorf("Read: got %v", err)
		}
		if err := s.Create("tickets", []byte("new")); !errors.Is(err, fs.ErrExist) {
			t.Errorf("Create: got %v", err)
		}
	})
}

// The guard keeps the version of the server in the same kind of file. An export
// never has one, so the files of a project stay as they were.
func TestServerVersion(t *testing.T) {
	c := parse(t, twoTools)
	without := string(encode(t, twoTools))
	c.Version = "1.14.0"
	data, err := Encode("tickets", c)
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.Replace(without, `"server": "tickets",`, `"server": "tickets",
  "serverVersion": "1.14.0",`, 1); string(data) != want {
		t.Errorf("got\n%s\nwant\n%s", data, want)
	}
	for file, want := range map[string]string{
		string(data): "1.14.0",
		without:      "",
		strings.Replace(string(data), "1.14.0", "1.14.0 <b>", 1): "",
	} {
		back, err := Decode("tickets", []byte(file))
		if err != nil || back.Version != want || back.Digest() != c.Digest() {
			t.Errorf("version %q, want %q, %v", back.Version, want, err)
		}
	}
	named := parse(t, `{"result":{"protocolVersion":"2025-11-25","serverInfo":{"name":"x","version":"1.14.0"}}}`+"\n"+twoTools)
	if named.Version != "" {
		t.Errorf("an export has version %q", named.Version)
	}
}
