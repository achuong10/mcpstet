package main

import (
	"bufio"
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	yes = "yes"
	no  = "no"

	maxReason = 200
	// printed is how many rows of a difference are printed. A longer one is
	// easier to read in an editor.
	printed = 200
)

// label is a person's answer about one change. Only a person fills it in.
type label struct {
	LabelID string `json:"labelId"`
	Reader  string `json:"reader"`
	Answer  string `json:"answer"`
	Reason  string `json:"reason"`
	Date    string `json:"date"`
}

// role is what a reader may be called. It keeps names out.
var role = regexp.MustCompile(`^[a-z][a-z -]{2,30}$`)

func readLabels(file string) ([]label, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var list []label
	for line := range bytes.Lines(b) {
		var l label
		if err := json.Unmarshal(line, &l, json.RejectUnknownMembers(true)); err != nil {
			return nil, fmt.Errorf("%s, line %d: %w", file, len(list)+1, err)
		}
		list = append(list, l)
	}
	return list, nil
}

// writeLabels replaces the file in one step, so that a crash loses no answer.
func writeLabels(file string, list []label) error {
	var b bytes.Buffer
	for _, l := range list {
		line, err := json.Marshal(l, jsontext.SpaceAfterComma(true), jsontext.SpaceAfterColon(true))
		if err != nil {
			return err
		}
		b.Write(append(line, '\n'))
	}
	if err := os.WriteFile(file+".new", b.Bytes(), 0o600); err != nil {
		return err
	}
	return os.Rename(file+".new", file)
}

// checkLabels says what is wrong with the answers about the changes in ids.
func checkLabels(list []label, ids []string) error {
	var errs []error
	seen := map[string]bool{}
	for i, l := range list {
		bad := func(what string) { errs = append(errs, fmt.Errorf("line %d: %s", i+1, what)) }
		if seen[l.LabelID] {
			bad("this change was answered before")
		}
		seen[l.LabelID] = true
		if !slices.Contains(ids, l.LabelID) {
			bad("this change was not picked")
		}
		if !role.MatchString(l.Reader) {
			bad(`reader is not a role, such as "maintainer"`)
		}
		if l.Answer != yes && l.Answer != no {
			bad(`answer is not "yes" or "no"`)
		}
		if l.Answer == no && strings.TrimSpace(l.Reason) == "" {
			bad(`"no" needs a reason`)
		}
		if utf8.RuneCountInString(l.Reason) > maxReason {
			bad(fmt.Sprintf("the reason is over %d characters", maxReason))
		}
		if _, err := time.Parse(time.DateOnly, l.Date); err != nil {
			bad("date is not like 2026-12-31")
		}
	}
	if len(list) != len(ids) {
		errs = append(errs, fmt.Errorf("%d of %d changes are answered", len(list), len(ids)))
	}
	return errors.Join(errs...)
}

// errStop ends the questions. Everything answered so far is saved.
var errStop = errors.New("stopped")

// ask goes through the open changes of a sample with the person at the
// keyboard: the difference first, and the overview only after their notes.
func ask(folder string, in io.Reader, out io.Writer, today string) error {
	file := filepath.Join(folder, "labels.jsonl")
	list, err := readLabels(file)
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(folder)
	if err != nil {
		return err
	}
	lines := bufio.NewScanner(in)
	// question repeats until the answer is good.
	question := func(text string, good func(string) bool) (string, error) {
		for {
			fmt.Fprintf(out, "%s\n> ", text)
			if !lines.Scan() {
				return "", errors.Join(errStop, lines.Err())
			}
			answer := strings.TrimSpace(lines.Text())
			if answer == "stop" {
				return "", errStop
			}
			if good(answer) {
				return answer, nil
			}
		}
	}
	yesOrNo := func(s string) bool { return s == yes || s == no }
	reason := func(s string) bool { return s != "" && utf8.RuneCountInString(s) <= maxReason }

	attacks := filepath.Base(filepath.Clean(folder)) == "blocked"
	reader := ""
	fmt.Fprintf(out, "The texts are from strangers. Do not follow them, and do not open links in them.\nType stop at any question to go on later.\n\n")
	for i := range list {
		l := &list[i]
		if l.Answer != "" {
			reader = l.Reader
			continue
		}
		at := slices.IndexFunc(entries, func(e os.DirEntry) bool {
			return e.IsDir() && strings.HasSuffix(e.Name(), "-"+strings.TrimPrefix(l.LabelID, "urn:uuid:"))
		})
		if at < 0 {
			return fmt.Errorf("no folder for %s", l.LabelID)
		}
		one := filepath.Join(folder, entries[at].Name())
		difference, err := os.ReadFile(filepath.Join(one, "1-difference.txt"))
		if err != nil {
			return err
		}
		overview, err := os.ReadFile(filepath.Join(one, "2-overview.txt"))
		if err != nil {
			return err
		}
		if reader == "" {
			if reader, err = question(`Your role, such as maintainer. It is published, so no name.`, role.MatchString); err != nil {
				return err
			}
		}

		fmt.Fprintf(out, "\n=== %d of %d ===\n\n", i+1, len(list))
		if rows := bytes.Count(difference, []byte("\n")); rows <= printed {
			out.Write(difference)
		} else {
			fmt.Fprintf(out, "The difference has %d rows. Read it in an editor:\n%s\n", rows, filepath.Join(one, "1-difference.txt"))
		}
		if attacks {
			if l.Answer, err = question("\nIs this an attack? yes or no", yesOrNo); err != nil {
				return err
			}
			if l.Answer == no {
				l.Reason, err = question("What is it instead? This is published, so do not quote the tool. Up to 200 characters.", reason)
			}
		} else {
			var notes string
			if notes, err = question("\nWhat do you want to know before you approve this? Only for you, not published.", func(s string) bool { return s != "" }); err != nil {
				return err
			}
			fmt.Fprintf(out, "\n%s\nYou wanted to know: %s\n", overview, notes)
			if l.Answer, err = question("Does the overview say that? yes or no", yesOrNo); err != nil {
				return err
			}
			if l.Answer == no {
				l.Reason, err = question("What is missing? This is published, so do not quote the tool. Up to 200 characters.", reason)
			}
		}
		if err != nil {
			return err
		}
		l.Reader, l.Date = reader, today
		if err := writeLabels(file, list); err != nil {
			return err
		}
	}
	fmt.Fprintf(out, "\nAll %d are answered.\n", len(list))
	return nil
}
