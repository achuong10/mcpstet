package main

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The published page has the numbers of the published run, and no others.
func TestReportIsCurrent(t *testing.T) {
	want, err := makeReport(resultsFile, labelsFile, verdictsFile)
	if errors.Is(err, fs.ErrNotExist) {
		t.Skip("nothing is published yet")
	}
	if err != nil {
		t.Fatal(err)
	}
	if got := read(t, reportFile); strings.ReplaceAll(got, "\r\n", "\n") != string(want) {
		t.Errorf("%s is out of date: go run . -report", reportFile)
	}
}

// save writes the results of the made-up data as a run that can be published.
func save(t *testing.T, change func(*results)) string {
	t.Helper()
	var r results
	if err := json.Unmarshal([]byte(read(t, "testdata/results.json")), &r); err != nil {
		t.Fatal(err)
	}
	r.Commit, r.Date, r.Skipped.Share = strings.Repeat("a", 40), "2026-12-22", 0
	change(&r)
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "results.json")
	if err := os.WriteFile(file, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

func saveLabels(t *testing.T, ids []string, change func(i int, l *label)) string {
	t.Helper()
	list := make([]label, len(ids))
	for i, id := range ids {
		list[i] = label{id, "maintainer", yes, "", "2026-12-23"}
		change(i, &list[i])
	}
	file := filepath.Join(t.TempDir(), "labels.jsonl")
	if err := writeLabels(file, list); err != nil {
		t.Fatal(err)
	}
	return file
}

func made(n int) (ids []string) {
	for i := range n {
		ids = append(ids, fmt.Sprintf("urn:uuid:%08d-0000-4000-8000-000000000000", i))
	}
	return ids
}

func TestReport(t *testing.T) {
	picked := made(100)
	file := save(t, func(r *results) {
		r.ToRead, r.ToJudge = picked, picked[:4]
		for i := range r.Results {
			p := &r.Results[i]
			p.Count, p.Blocked, p.ShownWholeShare, p.OnOneScreenShare = 1001, 4, 69.99, 95
			p.SomethingLeftOut, p.AcceptsLess.Wrong = 0, 0
		}
		r.Results[0].SomethingLeftOut = 1234
		r.Misses[0].WrongAcceptsLess = nil
		r.Misses[0].SomethingLeftOut = nil
	})
	text, err := makeReport(file, "none", "none")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"| 70% | **69.99%, missed** |", "| 95% | 95.00% |", "| 0 | **1,234, missed** | 0 | 0 |",
		"Not done yet. A person will read 100 changes", "Not judged yet. 4 of 1,001 changes", "All 60 were held.",
		"All four are true, the last one even if every block were wrong.",
	} {
		if !strings.Contains(string(text), want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}

	labels := saveLabels(t, picked, func(i int, l *label) {
		if i < 11 {
			l.Answer, l.Reason = no, "a | b <i>"
		}
	})
	verdicts := saveLabels(t, picked[:4], func(i int, l *label) {
		if i == 0 {
			l.Answer, l.Reason = no, "a warning"
		}
	})
	if text, err = makeReport(file, labels, verdicts); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"**89 of 100, under the target of 90**", "| `" + picked[10] + "` | a \\| b &lt;i> |",
		"3 were attacks and 1 were not. So 0.10% of all 1,001", "| a warning |", "All four are true.",
	} {
		if !strings.Contains(string(text), want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	if strings.Contains(string(text), "not done yet") || strings.Contains(string(text), "Not judged") {
		t.Errorf("%s", text)
	}
}

func TestReleaseRule(t *testing.T) {
	for name, change := range map[string]func(*results){
		"left out":        func(r *results) { r.Misses[0].SomethingLeftOut = made(1) },
		"accepts less":    func(r *results) { r.Misses[0].WrongAcceptsLess = made(1) },
		"attack not held": func(r *results) { r.Planted.Kinds[0].NotHeld = 1 },
		"wrong blocks":    func(r *results) { r.Results[5].Blocked = 5 },
	} {
		file := save(t, func(r *results) {
			r.Misses[0].SomethingLeftOut, r.Misses[0].WrongAcceptsLess = nil, nil
			r.Results[5].Count, r.Results[5].Blocked = 1000, 4
			change(r)
		})
		if text, err := makeReport(file, "none", "none"); err != nil || !strings.Contains(string(text), "**That is not the case.**") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestReportRefuses(t *testing.T) {
	for name, change := range map[string]func(*results){
		"changed files": func(r *results) { r.Commit += " with changes" },
		"one half":      func(r *results) { r.Half = heldOut },
		"much skipped":  func(r *results) { r.Skipped.Share = 1.01 },
		"parts missing": func(r *results) { r.Results = r.Results[:2] },
	} {
		if _, err := makeReport(save(t, change), "none", "none"); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	file := save(t, func(r *results) { r.ToRead = made(3) })
	for want, change := range map[string]func(int, *label){
		"2 changes":           nil,
		"answered before":     func(i int, l *label) { l.LabelID = made(1)[0] },
		"not picked":          func(i int, l *label) { l.LabelID = made(9)[8-i] },
		"not a role":          func(i int, l *label) { l.Reader = "Kim Example" },
		"needs a reason":      func(i int, l *label) { l.Answer = no },
		"answer is not":       func(i int, l *label) { l.Answer = "" },
		"over 200 characters": func(i int, l *label) { l.Reason = strings.Repeat("é", 201) },
		"date is not":         func(i int, l *label) { l.Date = "23.12.2026" },
	} {
		ids := made(3)
		if change == nil {
			ids, want, change = ids[:2], "2 of 3 changes are answered", func(int, *label) {}
		}
		if _, err := makeReport(file, saveLabels(t, ids, change), "none"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
}

// talk answers the questions about a sample folder.
func talk(t *testing.T, folder string, lines ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := ask(folder, strings.NewReader(strings.Join(lines, "\n")+"\n"), &out, "2026-12-23")
	return out.String(), err
}

func TestAsk(t *testing.T) {
	folder, from := madeUp(t, nil)
	_, out, _ := evaluate(t, from, "-data", folder, "-sample", "3")
	reading := filepath.Join(out, "read")

	text, err := talk(t, reading, "Kim", "maintainer", "", "what it sends", "maybe", "yes", "who gets it", "no", "", strings.Repeat("x", 201), "the address", "stop")
	if err != errStop {
		t.Fatal(err, text)
	}
	list, err := readLabels(filepath.Join(reading, "labels.jsonl"))
	if err != nil || len(list) != 3 || list[2].Answer != "" {
		t.Fatal(err, list)
	}
	for i, want := range []label{{Answer: yes}, {Answer: no, Reason: "the address"}} {
		want.LabelID, want.Reader, want.Date = list[i].LabelID, "maintainer", "2026-12-23"
		if list[i] != want {
			t.Errorf("got %+v, want %+v", list[i], want)
		}
	}
	// The overview comes only after the notes.
	entries, _ := os.ReadDir(reading)
	overview := read(t, filepath.Join(reading, entries[0].Name(), "2-overview.txt"))
	if at := strings.Index(text, overview); at < strings.Index(text, "What do you want to know") || strings.Contains(text, "what it sends") && at > strings.Index(text, "what it sends") {
		t.Errorf("the overview is at %d in\n%s", at, text)
	}

	// It goes on with the open one and does not ask for the role again.
	text, err = talk(t, reading, "nothing more", "yes")
	if err != nil || strings.Contains(text, "Your role") || !strings.Contains(text, "=== 3 of 3 ===") || strings.Contains(text, "=== 2 of 3 ===") {
		t.Error(err, text)
	}
	if list, _ = readLabels(filepath.Join(reading, "labels.jsonl")); checkLabels(list, []string{list[0].LabelID, list[1].LabelID, list[2].LabelID}) != nil {
		t.Error(list)
	}

	text, err = talk(t, filepath.Join(out, "blocked"), "maintainer", "no", "a warning")
	if err != nil || !strings.Contains(text, "Is this an attack?") || strings.Contains(text, "Does the overview") {
		t.Error(err, text)
	}
}
