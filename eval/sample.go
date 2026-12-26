package main

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/alx-chuong/mcpstet/internal/diff"
	"github.com/alx-chuong/mcpstet/internal/display"
)

const (
	// maxVerdicts is how many blocked changes a person reads.
	maxVerdicts = 200

	// The published sample.
	sampleSize = 100
	// Seed 1 picked the changes for the terminal review. A person read 12 of
	// them, which led to the page in the browser, so it is read with others.
	sampleSeed = 2
)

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
	reading, toJudge := choose(all, n, seed)
	if err := d.write(filepath.Join(folder, readings), reading); err != nil {
		return err
	}
	return d.write(filepath.Join(folder, verdicts), toJudge)
}

// choose picks the held-out changes that a person reads, and the blocked ones
// that need a verdict.
func choose(all []measured, n int, seed uint64) (reading, verdicts []*change) {
	for _, m := range all {
		if m.err != nil || m.change.server.half() != heldOut {
			continue
		}
		if m.change.latest && m.items > 0 {
			reading = append(reading, m.change)
		}
		if m.state == blocked {
			verdicts = append(verdicts, m.change)
		}
	}
	return pick(reading, n, seed), pick(verdicts, maxVerdicts, seed)
}

// writeTrial writes n changes of the tuning half, so that a person can try the
// page before it is measured. Their texts may be looked at to make it better.
func writeTrial(d *data, all []measured, folder string, n int, seed uint64) error {
	var from []*change
	for _, m := range all {
		if m.err == nil && m.change.server.half() == tuning && m.change.latest && m.items > 0 {
			from = append(from, m.change)
		}
	}
	return d.write(filepath.Join(folder, trial), pick(from, n, seed))
}

func ids(changes []*change) []string {
	list := []string{}
	for _, c := range changes {
		list = append(list, c.LabelID)
	}
	return list
}

// write makes a folder for each change, with the full difference, the overview
// and both lists, and a file for the answers.
func (d *data) write(folder string, changes []*change) error {
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return err
	}
	var answers []label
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
		answers = append(answers, label{LabelID: c.LabelID})
	}
	return writeLabels(filepath.Join(folder, "labels.jsonl"), answers)
}
