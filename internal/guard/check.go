package guard

// The AI check: a program that the user chose reads the texts that no person
// approved, and answers in fixed codes. It gives an opinion, and lets texts
// through if the user said yes to that. Nothing here approves anything.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/alx-chuong/mcpstet/internal/baseline"
	"github.com/alx-chuong/mcpstet/internal/catalog"
	"github.com/alx-chuong/mcpstet/internal/display"
	"github.com/alx-chuong/mcpstet/internal/files"
	"github.com/alx-chuong/mcpstet/internal/gate"
	"github.com/alx-chuong/mcpstet/internal/reviewer"
)

const (
	checkFile      = "reviewer.json"
	checkFormat    = 1
	opinionsFile   = "opinions.json"
	opinionsFormat = 1
	// checkLock is an empty file, locked while a check runs on this computer.
	checkLock = "reviewer.lock"
	// maxRuns is how often one server is checked within runsWithin, so that a
	// server with new texts at each start cannot use up the user's plan.
	maxRuns    = 5
	runsWithin = 24 * time.Hour
	// maxOutput is more than a run writes.
	maxOutput   = 4 << 20
	checkPrefix = "mcpstet-check-"
	// answerTool carries the answer in Claude Code. It does nothing else.
	answerTool = "StructuredOutput"
)

// Tests shorten these.
var (
	checkTimeout = 2 * time.Minute
	// checkDelay is when a session first looks, so that it does not slow down
	// the start, and checkTick how often it looks again.
	checkDelay = 2 * time.Second
	checkTick  = time.Minute
)

// Check is what the user chose for the AI check. The zero value is off.
type Check struct {
	// Claude is the path of Claude Code, or Command another program. One of them
	// is set.
	Claude  string   `json:"claude,omitzero"`
	Command []string `json:"command,omitzero"`
	// All means on for every server, and Servers has the exceptions.
	All     bool            `json:"all"`
	Servers map[string]bool `json:"servers,omitzero"`
	// Decides means that the user said yes to a check that lets texts through.
	// No command sets it yet, and it counts only where MayDecide is set.
	Decides bool `json:"decides,omitzero"`
}

// MayDecide lets a check decide. Only tests set it: no build does before the
// check was measured and a user can say yes to it, so that also a settings file
// written by hand lets nothing through.
var MayDecide bool

// Set reports whether a program is named.
func (c Check) Set() bool { return c.Claude != "" || len(c.Command) > 0 }

// On reports whether a server is checked.
func (c Check) On(id string) bool {
	if on, ok := c.Servers[id]; ok {
		return c.Set() && on
	}
	return c.Set() && c.All
}

// Off reports whether no server is checked.
func (c Check) Off() bool {
	for _, on := range c.Servers {
		if on {
			return !c.Set()
		}
	}
	return !c.Set() || !c.All
}

// program says which prompt, schema and program an answer is from.
func (c Check) program() string {
	h := sha256.New()
	for _, part := range append([]string{reviewer.Prompt, reviewer.Schema, c.Claude}, c.Command...) {
		fmt.Fprintf(h, "%d:%s", len(part), part)
	}
	return hex.EncodeToString(h.Sum(nil))
}

type checkDocument struct {
	FormatVersion int `json:"formatVersion"`
	Check         `json:",inline"`
}

// guardFolder is the folder that the settings of the check are in.
func guardFolder() (*Store, error) {
	folder, err := Folder()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(folder)
	if err != nil {
		return nil, err
	}
	return &Store{root: root}, nil
}

// ReadCheck returns what the user chose. Without a file the check is off, and
// a damaged one is an error.
func ReadCheck() (Check, error) {
	folder, err := Folder()
	if err != nil {
		return Check{}, err
	}
	root, err := os.OpenRoot(folder)
	if errors.Is(err, fs.ErrNotExist) {
		return Check{}, nil
	}
	if err != nil {
		return Check{}, err
	}
	s := &Store{root: root}
	defer s.Close()
	raw, err := s.raw(checkFile)
	if err != nil || raw == nil {
		return Check{}, err
	}
	var doc checkDocument
	if err := jsonv2.Unmarshal(raw, &doc, jsonv2.RejectUnknownMembers(true)); err != nil || doc.FormatVersion != checkFormat || (doc.Claude != "") == (len(doc.Command) > 0) {
		return Check{}, fmt.Errorf("%s is damaged; run mcpstet guard check on or off", checkFile)
	}
	doc.Check.Decides = doc.Check.Decides && MayDecide
	return doc.Check, nil
}

// WriteCheck saves what the user chose, and removes the file if that is off for
// every server.
func WriteCheck(c Check) error {
	s, err := guardFolder()
	if err != nil {
		return err
	}
	defer s.Close()
	if c.Off() {
		return s.remove(checkFile)
	}
	data, err := display.Marshal(checkDocument{checkFormat, c}, baseline.MaxBytes)
	if err != nil {
		return err
	}
	return s.write(checkFile, data, nil)
}

// Find returns the whole path of a program that can be run.
func Find(name string) (string, error) { return lookPath(name, nil, "") }

// opinion is an answer about one item, and what exactly it was about.
type opinion struct {
	Instructions bool   `json:"instructions,omitzero"`
	Name         string `json:"name,omitzero"`
	// Approved and New are fingerprints of the two versions. Approved is "" for
	// something new.
	Approved        string `json:"approved,omitzero"`
	New             string `json:"new"`
	reviewer.Answer `json:",inline"`
}

func (o opinion) same(other opinion) bool {
	return o.Instructions == other.Instructions && o.Name == other.Name && o.Approved == other.Approved && o.New == other.New
}

// problem says why the last run gave no answer. Only these fixed words are
// saved and shown.
type problem string

const (
	problemStart   problem = "start"
	problemTimeout problem = "timeout"
	problemFailed  problem = "failed"
	problemTools   problem = "tools"
	problemAnswer  problem = "answer"
	problemLarge   problem = "large"
	problemLimit   problem = "limit"
)

func (p problem) text() string {
	switch p {
	case problemStart:
		return "the program could not be started"
	case problemTimeout:
		return "the program did not answer in time"
	case problemFailed:
		return "the program ended with an error; if it is Claude Code, it may not be signed in"
	case problemTools:
		return "the run had a tool or an MCP server, so its answer was thrown away"
	case problemAnswer:
		return "the answer was not valid, so it was thrown away"
	case problemLarge:
		return "its texts are over 200 KB; approve what you use with mcpstet guard review"
	case problemLimit:
		return "it was started 5 times in 24 hours"
	}
	return ""
}

// maxWarned is how many warnings about a server are kept. The oldest go.
var maxWarned = 1000

type opinionsDocument struct {
	FormatVersion int    `json:"formatVersion"`
	Server        string `json:"server"`
	// Runs are the times of the last runs.
	Runs []time.Time `json:"runs,omitzero"`
	// Program is the hash of the prompt and the program that gave Items.
	Program  string    `json:"program,omitzero"`
	Answered time.Time `json:"answered,omitzero"`
	Items    []opinion `json:"items,omitzero"`
	// Warned keeps the warnings also about texts that are not waiting now, so
	// that a server cannot take one back and send the text again for a new answer.
	Warned  []opinion `json:"warned,omitzero"`
	Problem problem   `json:"problem,omitzero"`
	// About says which program and texts Problem is about.
	About string `json:"about,omitzero"`
	// Decided is the mark of the texts that were last read by a check that may
	// decide. The same combination is not asked again.
	Decided string `json:"decided,omitzero"`
	// Let and LetInstructions are what was let through, with the definitions,
	// because the server may no longer send them. Stopped are the texts that
	// only a person can end the wait of.
	Let             []letText `json:"let,omitzero"`
	LetInstructions *letText  `json:"letInstructions,omitzero"`
	Stopped         []textID  `json:"stopped,omitzero"`
}

// opinions reads what was said before. A damaged file counts as none, and the
// next run replaces it.
func (s *Store) opinions() opinionsDocument {
	none := opinionsDocument{FormatVersion: opinionsFormat, Server: s.id}
	raw, err := s.raw(opinionsFile)
	if err != nil || raw == nil || catalog.CheckDepth(raw, maxFileDepth) != nil {
		return none
	}
	var doc opinionsDocument
	if jsonv2.Unmarshal(raw, &doc, jsonv2.RejectUnknownMembers(true)) != nil || doc.FormatVersion != opinionsFormat || doc.Server != s.id ||
		slices.ContainsFunc(doc.Items, func(o opinion) bool { return !o.Valid() }) ||
		slices.ContainsFunc(doc.Warned, func(o opinion) bool { return !o.Valid() || !o.Raises() }) {
		return none
	}
	return doc
}

// changeOpinions saves a change, under the lock. change returns false to leave
// the file as it is.
func (s *Store) changeOpinions(change func(*opinionsDocument) bool) (bool, error) {
	unlock, err := s.lock()
	if err != nil {
		return false, err
	}
	defer unlock()
	doc := s.opinions()
	if !change(&doc) {
		return false, nil
	}
	return true, s.saveOpinions(doc)
}

// saveOpinions writes opinions.json. The caller has the lock.
func (s *Store) saveOpinions(doc opinionsDocument) error {
	data, err := display.Marshal(doc, baseline.MaxBytes)
	if err != nil {
		return err
	}
	return s.write(opinionsFile, data, nil)
}

// checkQuestion collects the texts of a server that no person approved, what
// waits and what was let through, and what identifies each. Definitions from
// results are not part of it.
func checkQuestion(state gate.State) (reviewer.Question, []gate.Text, []opinion) {
	texts := state.Unapproved()
	q := reviewer.Question{Others: []string{}}
	var about []opinion
	for _, t := range texts {
		q.Items = append(q.Items, reviewer.Item{Key: reviewer.Key{Instructions: t.Instructions, Name: t.Name}, Approved: t.Approved, New: t.New})
		about = append(about, opinion{Instructions: t.Instructions, Name: t.Name, Approved: t.Over, New: t.Is})
	}
	for _, t := range state.Approved.Tools {
		if !slices.ContainsFunc(texts, func(x gate.Text) bool { return !x.Instructions && x.Name == t.Name }) {
			q.Others = append(q.Others, t.Name)
		}
	}
	return q, texts, about
}

// covers reports whether the last answer was about all of these.
func (d opinionsDocument) covers(program string, about []opinion) bool {
	return d.Program == program && !slices.ContainsFunc(about, func(a opinion) bool { return !slices.ContainsFunc(d.Items, a.same) })
}

// markOf stands for one question to one program. It leaves out whether a text is
// in use: one that was let through is the same one as before.
func markOf(program string, about []opinion) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s", program)
	for _, a := range about {
		fmt.Fprintf(h, " %q %t %s %s", a.Name, a.Instructions, a.Approved, a.New)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Opinions is what the AI check said about the texts of a server that wait.
type Opinions struct {
	Answers map[reviewer.Key]reviewer.Answer
	// Stopped are the texts that the check stopped before and has no warning
	// about. Only a person ends their wait.
	Stopped map[reviewer.Key]bool
	// Problem says why a text has no opinion, or is "".
	Problem string
	// Last is when it last answered, or zero.
	Last time.Time
}

// Opinions returns what holds for a state now. A warning holds as long as the
// text that it is about. That a text is fine holds only if all that waits now
// was read together, since a later text can change what an earlier one means.
func (s *Store) Opinions(c Check, state gate.State) Opinions {
	var out Opinions
	if !c.On(s.id) {
		return out
	}
	q, texts, about := checkQuestion(state)
	if !slices.ContainsFunc(texts, func(t gate.Text) bool { return !t.InUse }) {
		return out
	}
	doc := s.opinions()
	program := c.program()
	out.Last, out.Answers = doc.Answered, map[reviewer.Key]reviewer.Answer{}
	covered := doc.covers(program, about)
	answered, waiting := 0, 0
	for i, a := range about {
		var answer reviewer.Answer
		if texts[i].InUse {
			continue
		}
		waiting++
		if doc.Program != program {
			continue
		} else if j := slices.IndexFunc(doc.Warned, a.same); j >= 0 {
			answer = doc.Warned[j].Answer
		} else if j := slices.IndexFunc(doc.Items, a.same); j >= 0 && covered {
			answer = doc.Items[j].Answer
		} else {
			continue
		}
		// Only pieces that are in the text, whatever the file says.
		answer.Quotes = reviewer.Found(q.Items[i].New, answer.Quotes)
		out.Answers[q.Items[i].Key] = answer
		answered++
	}
	if c.Decides {
		for i, a := range about {
			key := q.Items[i].Key
			if said, ok := out.Answers[key]; texts[i].InUse || ok && said.Raises() ||
				len(doc.Stopped) < maxStopped && len(doc.Let) < maxRecords && !slices.Contains(doc.Stopped, idOf(a)) {
				continue
			}
			// Nothing says that it is fine, whatever a later run found.
			delete(out.Answers, key)
			if out.Stopped == nil {
				out.Stopped = map[reviewer.Key]bool{}
			}
			out.Stopped[key] = true
		}
	}
	// A reason is shown only while it is true of what waits now.
	if answered < waiting && doc.About == markOf(program, about) &&
		(doc.Problem != problemLimit || len(recentRuns(doc.Runs, time.Now())) >= maxRuns) {
		out.Problem = doc.Problem.text()
	}
	return out
}

// recentRuns is the runs that count against the limit.
func recentRuns(runs []time.Time, now time.Time) []time.Time {
	return slices.DeleteFunc(slices.Clone(runs), func(at time.Time) bool { return now.Sub(at) >= runsWithin || at.Sub(now) > time.Minute })
}

// LastCheck is when the AI check last ran for this server, or zero.
func (s *Store) LastCheck() time.Time {
	d := s.opinions()
	if n := len(d.Runs); n > 0 {
		return d.Runs[n-1]
	}
	return d.Answered
}

// runCheck asks about what waits for a server, if something was not read yet,
// and if the check may decide, lets through what the answer allows. tried is the question that failed before in this session, which is not asked
// again. It returns that of a failure, and what failed, or "".
func (s *Store) runCheck(ctx context.Context, c Check, tried string) (string, problem) {
	state, _, err := load(s)
	if err != nil {
		return tried, ""
	}
	q, texts, about := checkQuestion(state)
	program := c.program()
	if !slices.ContainsFunc(texts, func(t gate.Text) bool { return !t.InUse }) {
		return tried, ""
	}
	mark := markOf(program, about)
	// An answer settles it, unless a text could still pass that was not read
	// with exactly these.
	settled := func(d opinionsDocument) bool {
		open := c.Decides && d.Decided != mark && len(d.Stopped) < maxStopped && len(d.Let) < maxRecords
		for i, t := range texts {
			if open && !t.InUse && state.MayPass(t) && !slices.Contains(d.Stopped, idOf(about[i])) {
				return false
			}
		}
		return d.covers(program, about)
	}
	if settled(s.opinions()) {
		return tried, ""
	}
	if mark == tried {
		return tried, ""
	}
	save := func(p problem) (string, problem) {
		if _, err := s.changeOpinions(func(d *opinionsDocument) bool { d.Problem, d.About = p, mark; return true }); err != nil {
			return tried, ""
		}
		return mark, p
	}
	data, err := q.Encode()
	if errors.Is(err, reviewer.ErrTooLarge) {
		return save(problemLarge)
	}
	if err != nil {
		return save(problemStart)
	}

	// One at a time on this computer.
	folder, err := guardFolder()
	if err != nil {
		return tried, ""
	}
	defer folder.Close()
	lock, err := folder.root.OpenFile(checkLock, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return tried, ""
	}
	defer lock.Close()
	if files.Lock(lock) != nil {
		return tried, ""
	}
	// Count it before it runs, so that a session that ends cannot run without end.
	now, limited := time.Now().UTC().Truncate(time.Second), false
	mine, err := s.changeOpinions(func(d *opinionsDocument) bool {
		if settled(*d) {
			// Another session was first.
			return false
		}
		d.Runs = recentRuns(d.Runs, now)
		if limited = len(d.Runs) >= maxRuns; !limited {
			d.Runs = append(d.Runs, now)
		}
		return !limited
	})
	if limited {
		// It can run again later in this session.
		s.changeOpinions(func(d *opinionsDocument) bool {
			if d.Problem == problemLimit && d.About == mark {
				return false
			}
			d.Problem, d.About = problemLimit, mark
			return true
		})
		return tried, ""
	}
	if err != nil || !mine {
		return tried, ""
	}
	answers, failed := ask(ctx, c, q, data)
	if ctx.Err() != nil {
		// The session is over. The next one asks again.
		return tried, ""
	}
	if failed != "" {
		return save(failed)
	}
	s.changeOpinions(func(d *opinionsDocument) bool {
		if d.Program != program {
			d.Warned = nil
		}
		items := slices.Clone(about)
		for i := range items {
			items[i].Answer = answers[i]
			j := slices.IndexFunc(d.Warned, items[i].same)
			if texts[i].InUse {
				// It stays in use, and what was said is shown. It stops the
				// others of this run only, not all that come later.
				switch {
				case !answers[i].Raises():
				case j >= 0:
					d.Warned[j].Answer = d.Warned[j].Answer.And(answers[i])
				default:
					d.Warned = append(d.Warned, items[i])
				}
				continue
			}
			switch {
			case j >= 0:
				// Asking again takes nothing of a warning away, and can add to it.
				if answers[i].Raises() {
					d.Warned[j].Answer = d.Warned[j].Answer.And(answers[i])
				}
				items[i] = d.Warned[j]
			case answers[i].Raises():
				d.Warned = append(d.Warned, items[i])
			}
		}
		if over := len(d.Warned) - maxWarned; over > 0 {
			// A warning about a text in use has no other record, so it stays.
			var inUse []opinion
			for i, t := range texts {
				if t.InUse {
					inUse = append(inUse, about[i])
				}
			}
			d.Warned = slices.DeleteFunc(d.Warned, func(w opinion) bool {
				if over == 0 || slices.ContainsFunc(inUse, w.same) {
					return false
				}
				over--
				return true
			})
		}
		d.Program, d.Answered, d.Items = program, time.Now().UTC().Truncate(time.Second), items
		d.Problem, d.About, d.Decided = "", "", ""
		s.pass(d, mark, texts, items)
		return true
	})
	return tried, ""
}

// ask runs the program once, in a folder of its own, with only the variables
// that say where things are.
func ask(ctx context.Context, c Check, q reviewer.Question, data []byte) ([]reviewer.Answer, problem) {
	removeOld(checkPrefix, time.Now())
	folder, err := os.MkdirTemp("", checkPrefix)
	if err != nil {
		return nil, problemStart
	}
	// Windows refuses it while a program that was just ended is still there.
	defer files.Retry(func() error { return os.RemoveAll(folder) })
	prompt := filepath.Join(folder, "prompt.txt")
	if os.WriteFile(prompt, []byte(reviewer.Prompt), 0o600) != nil || os.WriteFile(filepath.Join(folder, "schema.json"), []byte(reviewer.Schema), 0o600) != nil {
		return nil, problemStart
	}
	command := c.Command
	if c.Claude != "" {
		// --safe-mode leaves out the user's hooks, plugins and CLAUDE.md, and
		// keeps the sign-in. --strict-mcp-config keeps it from starting servers,
		// guarded ones too, which would check again.
		command = []string{c.Claude, "-p", "--safe-mode", "--tools", "", "--strict-mcp-config", "--disallowedTools", "mcp__*",
			"--system-prompt-file", prompt, "--json-schema", strings.TrimSpace(reviewer.Schema),
			"--output-format", "stream-json", "--verbose", "--no-session-persistence"}
	}
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	env := shortOnly(os.Environ())
	if c.Claude != "" {
		// Also no files that are named with @ in what it is given.
		env = append(env, "CLAUDE_CODE_DISABLE_ATTACHMENTS=1")
	}
	p, err := start(launch{command: command, env: env, dir: folder, stderr: io.Discard})
	if err != nil {
		return nil, problemStart
	}
	stop := context.AfterFunc(ctx, p.kill)
	defer stop()
	go func() {
		p.in.Write(data)
		p.closeInput()
	}()
	out, err := io.ReadAll(io.LimitReader(p.out, maxOutput+1))
	if err != nil || len(out) > maxOutput {
		p.kill()
	}
	code := p.wait()
	switch {
	case ctx.Err() != nil:
		return nil, problemTimeout
	case len(out) > maxOutput:
		return nil, problemAnswer
	case c.Claude != "":
		var failed problem
		if out, failed = readRun(out, code); failed != "" {
			return nil, failed
		}
	case err != nil || code != 0:
		return nil, problemFailed
	}
	answers, err := q.Check(out)
	if err != nil {
		return nil, problemAnswer
	}
	return answers, ""
}

// readRun takes the answer out of what Claude Code wrote, if the run had no
// tool and no MCP server.
func readRun(out []byte, code int) (jsontext.Value, problem) {
	var answer jsontext.Value
	started, results, failed := false, 0, false
	for line := range bytes.SplitSeq(out, []byte("\n")) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var event struct {
			Type    string         `json:"type"`
			Subtype string         `json:"subtype"`
			Tools   []string       `json:"tools"`
			Servers []any          `json:"mcp_servers"`
			IsError bool           `json:"is_error"`
			Output  jsontext.Value `json:"structured_output"`
			Message jsontext.Value `json:"message"`
		}
		if jsonv2.Unmarshal(line, &event) != nil {
			return nil, problemAnswer
		}
		switch {
		case event.Type == "system" && event.Subtype == "init":
			// A list that is missing says nothing, so it counts too.
			if event.Tools == nil || event.Servers == nil || len(event.Servers) > 0 || slices.ContainsFunc(event.Tools, func(t string) bool { return t != answerTool }) {
				return nil, problemTools
			}
			started = true
		case event.Type == "assistant":
			var message struct {
				Content []struct {
					Type string `json:"type"`
					Name string `json:"name"`
				} `json:"content"`
			}
			if jsonv2.Unmarshal(event.Message, &message) != nil {
				return nil, problemAnswer
			}
			for _, block := range message.Content {
				if strings.Contains(block.Type, "tool_use") && block.Name != answerTool {
					return nil, problemTools
				}
			}
		case event.Type == "result":
			results++
			answer, failed = event.Output, event.IsError || event.Subtype != "success"
		}
	}
	switch {
	case failed || code != 0:
		return nil, problemFailed
	case !started || results != 1 || answer == nil:
		return nil, problemAnswer
	}
	return answer, ""
}

// shortOnly returns the variables of the short list.
func shortOnly(env []string) []string {
	out := []string{}
	for _, v := range env {
		name, _, _ := strings.Cut(v, "=")
		if runtime.GOOS == "windows" {
			name = strings.ToUpper(name)
		}
		if slices.Contains(shortEnv, name) {
			out = append(out, v)
		}
	}
	return out
}

// checkHeld runs the AI check while the session lasts, when something waits
// that it has not read. It never holds up the session.
func (s *session) checkHeld(over <-chan struct{}) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-over:
			cancel()
		case <-ctx.Done():
		}
	}()
	delay := s.CheckDelay
	if delay == 0 {
		delay = checkDelay
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	tried := ""
	for {
		select {
		case <-over:
			return
		case <-s.checkNow:
			// Wait for what comes right after it, to read it all at once.
			timer.Reset(delay)
			continue
		case <-timer.C:
		}
		if c, err := ReadCheck(); err == nil && c.On(s.ID) {
			var failed problem
			if tried, failed = s.store.runCheck(ctx, c, tried); failed != "" {
				s.note("%s: no AI check: %s", s.ID, failed.text())
			}
		}
		timer.Reset(checkTick)
	}
}
