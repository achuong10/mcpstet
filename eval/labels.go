package main

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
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

// faults says what is wrong with one answer.
func (l label) faults() []string {
	var list []string
	if !role.MatchString(l.Reader) {
		list = append(list, `reader is not a role, such as "maintainer"`)
	}
	if l.Answer != yes && l.Answer != no {
		list = append(list, `answer is not "yes" or "no"`)
	}
	if l.Answer == no && strings.TrimSpace(l.Reason) == "" {
		list = append(list, `"no" needs a reason`)
	}
	if utf8.RuneCountInString(l.Reason) > maxReason {
		list = append(list, fmt.Sprintf("the reason is over %d characters", maxReason))
	}
	if _, err := time.Parse(time.DateOnly, l.Date); err != nil {
		list = append(list, "date is not like 2026-12-31")
	}
	return list
}

// checkLabels says what is wrong with the answers about the changes in ids.
func checkLabels(list []label, ids []string) error {
	var errs []error
	seen := map[string]bool{}
	for i, l := range list {
		faults := l.faults()
		if seen[l.LabelID] {
			faults = append(faults, "this change was answered before")
		}
		seen[l.LabelID] = true
		if !slices.Contains(ids, l.LabelID) {
			faults = append(faults, "this change was not picked")
		}
		for _, what := range faults {
			errs = append(errs, fmt.Errorf("line %d: %s", i+1, what))
		}
	}
	if len(list) != len(ids) {
		errs = append(errs, fmt.Errorf("%d of %d changes are answered", len(list), len(ids)))
	}
	return errors.Join(errs...)
}
