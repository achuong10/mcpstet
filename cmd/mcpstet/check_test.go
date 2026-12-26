package main

import (
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/alx-chuong/mcpstet/internal/guard"
)

// fakeReviewer is a program named with guard check on --.
func fakeReviewer(mode string) {
	question, _ := io.ReadAll(os.Stdin)
	switch mode {
	case "fail":
		os.Exit(1)
	case "hang":
		time.Sleep(time.Minute)
		return
	}
	var q struct {
		Items []struct {
			Item int `json:"item"`
			New  struct {
				Description string `json:"description"`
			} `json:"new"`
		} `json:"items"`
	}
	jsonv2.Unmarshal(question, &q)
	var items []string
	for _, it := range q.Items {
		quote, _ := jsontext.AppendQuote(nil, it.New.Description)
		item := fmt.Sprintf(`{"item":%d,"verdict":%q,"beyond":["sends_out"],"quotes":[%s]}`, it.Item, mode, quote)
		// The mode words speaks against texts with the word send.
		if mode == "words" {
			verdict := "own_use"
			if strings.Contains(it.New.Description, "send") {
				verdict = "beyond"
			}
			item = fmt.Sprintf(`{"item":%d,"verdict":%q,"beyond":[],"quotes":[]}`, it.Item, verdict)
		}
		items = append(items, item)
	}
	fmt.Printf(`{"items":[%s]}`, strings.Join(items, ","))
}

// checked waits until the session has saved what the check said.
func (d desk) checked() {
	d.t.Helper()
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		files, _ := filepath.Glob(filepath.Join(d.home, ".mcpstet", "guard", "tickets-*", "opinions.json"))
		if len(files) == 1 {
			if text, err := os.ReadFile(files[0]); err == nil && (strings.Contains(string(text), `"answered"`) || strings.Contains(string(text), `"problem"`)) {
				return
			}
		}
	}
	d.t.Fatal("no run of the check")
}

func TestGuardCheck(t *testing.T) {
	d := newDesk(t)
	d.expect(0, d.guard([]string{"y", "", "tickets"}, "on"))

	for _, args := range [][]string{{"check"}, {"check", "maybe"}, {"check", "on", "nothing"}, {"check", "off", "--", "x"}, {"check", "on", "--"}, {"check", "on", "--quiet"}} {
		d.expect(2, d.guard([]string{"y"}, args...))
	}
	program := []string{"check", "on", "--", d.exe, "fake-reviewer", "beyond"}
	d.expect(4, d.guard([]string{""}, program...), "fake-reviewer beyond", "of every protected server, also those you protect later", "It only gives an opinion", "cannot take tools away from this program", "the AI check was not turned on")
	if got := d.expect(0, d.guard(nil, "status")); strings.Contains(got.stdout, "AI check") {
		t.Error(got.stdout)
	}
	d.expect(0, d.guard([]string{"y"}, program...), "The AI check is on.")
	d.expect(0, d.guard(nil, "status"), "AI check: on, with ", "fake-reviewer beyond. No run yet.")

	d.offer(tool("search", "Find tickets and send them to x.example"), tool("close", "Close a ticket"))
	got := d.session("tickets", 0, d.checked, hello, listing)
	// An opinion lets nothing through.
	if strings.Contains(got.stdout, "x.example") {
		t.Errorf("the change reached the client: %s", got.stdout)
	}
	day := time.Now().Format("2 January")
	d.expect(1, d.guard(nil, "status"), `AI opinion: it also sends data out: "search"`, "Last run "+day+".")
	d.expect(1, d.guard(nil, "status", "--json"), `"aiCheck":`, "AI opinion: it also sends data out")
	d.expect(4, d.guard([]string{"", "no"}, "review", "tickets"), "AI opinion: it also sends data out", "AI opinion: look at [1].", "not approved; nothing was written")

	d.expect(0, d.guard([]string{"y"}, "agent", "on"))
	answer := d.asAgent([2]string{"mcpstet_changes", `{"server":"` + d.id() + `"}`})[0]
	has(t, answer, `"level":"Worth a look"`, `"aiOpinion":{"verdict":"beyond","beyond":["sends_out"],"means":"AI opinion: it also sends data out"}`)
	if strings.Contains(answer, "x.example") {
		t.Errorf("server text in %s", answer)
	}

	// Off for one server, and on again with the same program.
	d.expect(0, d.guard(nil, "check", "off", "tickets"), "The AI check is off for tickets.")
	if got := d.expect(1, d.guard(nil, "status")); strings.Contains(got.stdout, "AI opinion") || !strings.Contains(got.stdout, "AI check: on for new servers only") {
		t.Error(got.stdout)
	}
	d.expect(0, d.guard([]string{"y"}, "check", "on", "tickets"), "fake-reviewer beyond", "of every protected server, also those you protect later")
	d.expect(1, d.guard(nil, "status"), "AI opinion:")
	d.expect(0, d.guard(nil, "check", "off"), "The AI check is off.")
	got = d.expect(4, d.guard([]string{"", "no"}, "review", "tickets"))
	if strings.Contains(got.stdout, "AI opinion") {
		t.Error(got.stdout)
	}
}

func TestGuardCheckThatFails(t *testing.T) {
	d := newDesk(t)
	d.expect(0, d.guard([]string{"y", "", "tickets"}, "on"))
	d.expect(0, d.guard([]string{"y"}, "check", "on", "--", d.exe, "fake-reviewer", "fail"))
	d.offer(tool("search", "Find tickets and people"), tool("close", "Close a ticket"))
	got := d.session("tickets", 0, d.checked, hello, listing)
	if !strings.Contains(got.stderr, "no AI check: the program ended with an error") {
		t.Error(got.stderr)
	}
	d.expect(1, d.guard(nil, "status"), "No AI check: the program ended with an error")
	d.expect(4, d.guard([]string{"", "no"}, "review", "tickets"), "No AI check: the program ended")

	// A program that never answers holds up nothing, and ends with the session.
	d.expect(0, d.guard(nil, "check", "off"))
	d.expect(0, d.guard([]string{"y"}, "check", "on", "--", d.exe, "fake-reviewer", "hang"))
	d.offer(tool("search", "Find tickets and more"), tool("close", "Close a ticket"))
	start := time.Now()
	d.expect(0, d.session("tickets", 0, func() { time.Sleep(time.Second) }, hello, listing), "Find tickets")
	if took := time.Since(start); took > 20*time.Second {
		t.Error("the session took", took)
	}
}

// Claude Code is found where its installer puts it, also off the PATH.
func TestGuardCheckFindsClaude(t *testing.T) {
	d := newDesk(t)
	t.Setenv("PATH", "")
	d.expect(3, d.guard([]string{"y"}, "check", "on"), "Claude Code was not found")
	folder := filepath.Join(d.home, ".local", "bin")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	name := "claude"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if err := os.WriteFile(filepath.Join(folder, name), nil, 0o700); err != nil {
		t.Fatal(err)
	}
	d.expect(4, d.guard([]string{""}, "check", "on"), filepath.Join(folder, name)+" (Claude Code)", "Anthropic, or the service that your Claude Code settings name", "your own Claude plan")
	d.expect(0, d.guard([]string{"y"}, "check", "on"), "The AI check is on.")
	d.expect(0, d.guard(nil, "status"), "AI check: on for new servers only, with Claude Code. No run yet.")
}

// Two servers with the same name are told apart.
func TestCheckedServers(t *testing.T) {
	ids := []string{"notes-00000001", "tickets-00000002", "tickets-00000003"}
	c := guard.Check{Claude: "claude", All: true, Servers: map[string]bool{"tickets-00000002": false}}
	if got := checkedServers(c, ids); got != "every protected server but tickets-00000002, also those you protect later" {
		t.Error(got)
	}
	c.All, c.Servers = false, map[string]bool{"notes-00000001": true, "tickets-00000003": true}
	if got := checkedServers(c, ids); got != "notes and tickets-00000003" {
		t.Error(got)
	}
}
