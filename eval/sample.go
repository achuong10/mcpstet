package main

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/achuong10/mcpstet/internal/diff"
	"github.com/achuong10/mcpstet/internal/display"
)

// maxVerdicts is how many blocked changes a person reads.
const maxVerdicts = 200

// label is a person's answer about one change. Only a person fills it in.
type label struct {
	LabelID string `json:"labelId"`
	Reader  string `json:"reader"`
	Answer  string `json:"answer"`
	Reason  string `json:"reason"`
	Date    string `json:"date"`
}

// pick chooses n changes with a fixed seed.
func pick(from []*change, n int, seed uint64) []*change {
	from = slices.Clone(from)
	slices.SortFunc(from, byTime)
	rand.New(rand.NewPCG(seed, 0)).Shuffle(len(from), func(i, j int) { from[i], from[j] = from[j], from[i] })
	return from[:min(n, len(from))]
}

// writeSample writes n held-out changes for a person to read, and the blocked
// ones for a verdict. Both hold texts of real tools, so they stay out of the
// repository.
func writeSample(d *data, all []measured, folder string, n int, seed uint64) error {
	var from, stopped []*change
	for _, m := range all {
		if m.err != nil || m.change.server.half() != heldOut {
			continue
		}
		if m.change.latest && m.items > 0 {
			from = append(from, m.change)
		}
		if m.state == blocked {
			stopped = append(stopped, m.change)
		}
	}
	if err := d.write(filepath.Join(folder, "read"), pick(from, n, seed)); err != nil {
		return err
	}
	return d.write(filepath.Join(folder, "blocked"), pick(stopped, maxVerdicts, seed))
}

// write makes a folder for each change, with the full difference, the overview
// and both lists, and a file for the answers.
func (d *data) write(folder string, changes []*change) error {
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return err
	}
	var answers strings.Builder
	for i, c := range changes {
		l, err := d.read(c)
		if err != nil {
			return fmt.Errorf("%s: %w", c.LabelID, err)
		}
		r, err := display.NewReview("server", l.before, l.after)
		if err != nil {
			return err
		}
		full, err := display.Comparison{Server: "server", Result: diff.Compare(l.before, l.after), Candidate: l.after}.Review()
		if err != nil {
			return err
		}
		overview, _ := r.Overview(width, height, 0, make([]bool, len(r.Items)))
		before, err := indented(l.servedFrom)
		if err != nil {
			return err
		}
		after, err := indented(l.servedNow)
		if err != nil {
			return err
		}
		one := filepath.Join(folder, fmt.Sprintf("%03d-%s", i+1, strings.TrimPrefix(c.LabelID, "urn:uuid:")))
		if err := os.MkdirAll(one, 0o700); err != nil {
			return err
		}
		for name, text := range map[string][]byte{"1-difference.txt": full, "2-overview.txt": overview, "before.json": before, "after.json": after} {
			if err := os.WriteFile(filepath.Join(one, name), text, 0o600); err != nil {
				return err
			}
		}
		line, err := json.Marshal(label{LabelID: c.LabelID}, jsontext.SpaceAfterComma(true), jsontext.SpaceAfterColon(true))
		if err != nil {
			return err
		}
		answers.Write(append(line, '\n'))
	}
	return os.WriteFile(filepath.Join(folder, "labels.jsonl"), []byte(answers.String()), 0o600)
}
