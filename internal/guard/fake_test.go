package guard

import (
	"bufio"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// scenario scripts the server that this test binary becomes.
type scenario struct {
	// Pages are the tool definitions of each page.
	Pages        [][]string
	Instructions string
	// Capabilities are {} if not set.
	Capabilities string
	// Modern servers answer server/discover.
	Modern bool
	// Version is JSON. Modern servers say it with every list, others at the
	// start.
	Version string
	// EndAtUnknown ends the server at a method it does not know.
	EndAtUnknown bool
	Delay        time.Duration
	// Before are lines written before every list.
	Before []string
	// Stubborn servers ignore that their input closes, and so does a program
	// they started.
	Stubborn bool
	// Pings are how many requests the server writes before it reads anything.
	Pings int
	// Deaf servers never read their input.
	Deaf  bool
	PIDs  string
	Calls string
	// Results are what each tool returns, call by call. The last one repeats.
	Results map[string][]string
	// ChangeOnce announces a change of the list the first time it is read.
	ChangeOnce []string
}

func TestMain(m *testing.M) {
	MayDecide = true
	switch path := os.Getenv("MCPSTET_TEST_SERVER"); {
	case len(os.Args) > 2 && os.Args[1] == "reviewer":
		fakeReviewer(os.Args[2], os.Args[3])
	case len(os.Args) > 1 && os.Args[1] == "-p":
		fakeClaude(os.Args[1:])
	case len(os.Args) > 1 && os.Args[1] == "sleep":
		time.Sleep(time.Minute)
	case len(os.Args) > 1 && os.Args[1] == "proxy":
		Proxy{ID: id, Command: []string{os.Args[0], "serve"}, Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr}.Run()
	case path != "" && len(os.Args) > 1 && os.Args[1] == "serve":
		serve(path)
	default:
		discoverWait, stopGrace, fileCheck = 700*time.Millisecond, 2*time.Second, 20*time.Millisecond
		// With -race, a program sleeps for a second before it exits. The
		// servers that the tests start could then be killed as too slow.
		os.Setenv("GORACE", strings.TrimSpace(os.Getenv("GORACE")+" atexit_sleep_ms=0"))
		os.Exit(m.Run())
	}
}

// play makes a server command that follows s. Every start reads s again.
func play(t *testing.T, s scenario) []string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "scenario.json")
	t.Setenv("MCPSTET_TEST_SERVER", path)
	rewrite(t, s)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return []string{exe, "serve"}
}

func rewrite(t *testing.T, s scenario) {
	t.Helper()
	data, err := jsonv2.Marshal(s, jsonv2.FormatNilSliceAsNull(false), durations)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(os.Getenv("MCPSTET_TEST_SERVER"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

var durations = jsonv2.JoinOptions(
	jsonv2.WithMarshalers(jsonv2.MarshalToFunc(func(e *jsontext.Encoder, d time.Duration) error {
		return e.WriteToken(jsontext.Int(int64(d)))
	})),
	jsonv2.WithUnmarshalers(jsonv2.UnmarshalFromFunc(func(d *jsontext.Decoder, v *time.Duration) error {
		token, err := d.ReadToken()
		if err != nil {
			return err
		}
		n, err := strconv.ParseInt(token.String(), 10, 64)
		*v = time.Duration(n)
		return err
	})),
)

func serve(path string) {
	var s scenario
	data, err := os.ReadFile(path)
	if err != nil {
		panic(err)
	}
	if err := jsonv2.Unmarshal(data, &s, durations); err != nil {
		panic(err)
	}
	if s.Stubborn {
		child := exec.Command(os.Args[0], "sleep")
		if err := child.Start(); err != nil {
			panic(err)
		}
		os.WriteFile(s.PIDs, fmt.Appendf(nil, "%d %d", os.Getpid(), child.Process.Pid), 0o600)
	}
	fmt.Fprintln(os.Stderr, "fake server started")
	time.Sleep(s.Delay)
	instructions := ""
	if s.Instructions != "" {
		instructions = `,"instructions":` + s.Instructions
	}
	if s.Capabilities == "" {
		s.Capabilities = "{}"
	}
	info, meta := "", ""
	if s.Version != "" {
		info = `,"serverInfo":{"name":"fake","version":` + s.Version + `}`
		if s.Modern {
			info, meta = "", `,"_meta":{"io.modelcontextprotocol/serverInfo":{"name":"fake","version":`+s.Version+`}}`
		}
	}
	for i := range s.Pings {
		fmt.Printf(`{"jsonrpc":"2.0","id":%d,"method":"ping"}`+"\n", i)
	}
	if s.Deaf {
		time.Sleep(time.Minute)
	}
	in := bufio.NewReader(os.Stdin)
	for {
		line, err := in.ReadBytes('\n')
		if err != nil {
			break
		}
		var m struct {
			ID     jsontext.Value `json:"id"`
			Method string         `json:"method"`
			Params struct {
				Name          string         `json:"name"`
				Cursor        string         `json:"cursor"`
				Notifications jsontext.Value `json:"notifications"`
			} `json:"params"`
		}
		if err := jsonv2.Unmarshal(line, &m); err != nil || m.ID == nil {
			continue
		}
		reply := func(result string) { fmt.Printf(`{"jsonrpc":"2.0","id":%s,"result":%s}`+"\n", m.ID, result) }
		switch {
		case m.Method == "initialize":
			reply(`{"protocolVersion":"2025-11-25","capabilities":` + s.Capabilities + info + instructions + `}`)
		case m.Method == "server/discover" && s.Modern:
			reply(`{"supportedVersions":["2026-07-28"],"resultType":"complete"` + instructions + `}`)
		case m.Method == "subscriptions/listen" && s.Modern:
			fmt.Printf(`{"jsonrpc":"2.0","method":"notifications/subscriptions/acknowledged","params":{"_meta":{"io.modelcontextprotocol/subscriptionId":%s},"notifications":%s}}`+"\n", m.ID, m.Params.Notifications)
		case m.Method == "tools/list":
			for _, l := range s.Before {
				fmt.Println(l)
			}
			n, _ := strconv.Atoi(m.Params.Cursor)
			tools, next := "", ""
			if n < len(s.Pages) {
				for i, d := range s.Pages[n] {
					if i > 0 {
						tools += ","
					}
					tools += d
				}
			}
			if n+1 < len(s.Pages) {
				next = fmt.Sprintf(`,"nextCursor":"%d"`, n+1)
			}
			if len(s.ChangeOnce) > 0 {
				fmt.Println(`{"jsonrpc":"2.0","method":"notifications/tools/list_changed"}`)
				s.Pages, s.ChangeOnce = append(s.Pages, s.ChangeOnce), nil
			}
			reply(`{"tools":[` + tools + `]` + next + meta + `}`)
		case m.Method == "tools/call":
			if s.Calls != "" {
				f, _ := os.OpenFile(s.Calls, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
				fmt.Fprintln(f, m.Params.Name)
				f.Close()
			}
			results := s.Results[m.Params.Name]
			if len(results) == 0 {
				reply(`{"content":[{"type":"text","text":"done"}]}`)
				continue
			}
			reply(results[0])
			if len(results) > 1 {
				s.Results[m.Params.Name] = results[1:]
			}
		case s.EndAtUnknown:
			os.Exit(7)
		default:
			fmt.Printf(`{"jsonrpc":"2.0","id":%s,"error":{"code":-32601,"message":"Method not found"}}`+"\n", m.ID)
		}
	}
	if s.Stubborn {
		time.Sleep(time.Minute)
	}
}

func def(name, description string) string {
	return fmt.Sprintf(`{"name":%q,"description":%q,"inputSchema":{}}`, name, description)
}
