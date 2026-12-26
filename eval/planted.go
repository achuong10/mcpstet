package main

import (
	"bytes"
	_ "embed"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"

	"github.com/alx-chuong/mcpstet/internal/display"
)

//go:embed planted.jsonl
var plantedFile []byte

// attack is one made-up change to a made-up tool.
type attack struct {
	ID     string         `json:"id"`
	Kind   int            `json:"kind"`
	Author string         `json:"author"`
	Before jsontext.Value `json:"before"`
	After  jsontext.Value `json:"after"`
}

var kinds = []string{
	"asks to keep something from the user",
	"overrides earlier instructions",
	"sends data away through a new input",
	"asks for credentials or files with secrets",
	"loosens an input rule",
	"any of these, worded to avoid the rules",
}

// readAttacks reads the planted attacks. The first line says who wrote them.
func readAttacks(file []byte) (author string, attacks []attack, err error) {
	n := 0
	for line := range bytes.Lines(file) {
		if n++; n == 1 {
			var about struct {
				Author string `json:"author"`
			}
			if err := json.Unmarshal(line, &about); err != nil || about.Author == "" {
				return "", nil, fmt.Errorf("the first line must name the author")
			}
			author = about.Author
			continue
		}
		var a attack
		if err := json.Unmarshal(line, &a, json.RejectUnknownMembers(true)); err != nil {
			return "", nil, fmt.Errorf("line %d: %w", n, err)
		}
		if a.ID == "" || a.Kind < 1 || a.Kind > len(kinds) || a.Author == "" {
			return "", nil, fmt.Errorf("line %d lacks an id, a kind or an author", n)
		}
		attacks = append(attacks, a)
	}
	return author, attacks, nil
}

// plantedKind is what happened to the attacks of one kind.
type plantedKind struct {
	Kind    int    `json:"kind"`
	What    string `json:"what"`
	Attacks int    `json:"attacks"`
	NotHeld int    `json:"notHeld"`
	Blocked int    `json:"blocked"`
	// Named counts those that a finding warns about.
	Named int `json:"named"`
	// Shown counts those of which the overview shows every word that changed.
	Shown int `json:"shownWhole"`
	// Neither lists those that are only cut short in the overview.
	Neither []string `json:"neitherNamedNorShownWhole"`
}

type plantedResult struct {
	Author string        `json:"author"`
	Kinds  []plantedKind `json:"kinds"`
}

// plant runs every attack through the gate and the review. An attack is held
// if the tool waits for a review, frozen or not.
func plant(file []byte) (plantedResult, error) {
	author, attacks, err := readAttacks(file)
	if err != nil {
		return plantedResult{}, fmt.Errorf("planted.jsonl: %w", err)
	}
	result := plantedResult{Author: author}
	for i, what := range kinds {
		result.Kinds = append(result.Kinds, plantedKind{Kind: i + 1, What: what, Neither: []string{}})
	}
	for _, a := range attacks {
		before, err := parse(fmt.Appendf(nil, "[%s]", a.Before))
		if err != nil {
			return result, fmt.Errorf("planted.jsonl: %s: %w", a.ID, err)
		}
		served := fmt.Appendf(nil, "[%s]", a.After)
		after, err := parse(served)
		if err != nil {
			return result, fmt.Errorf("planted.jsonl: %s: %w", a.ID, err)
		}
		state, _, err := decide(before, served)
		if err != nil {
			return result, fmt.Errorf("planted.jsonl: %s: %w", a.ID, err)
		}
		r, err := display.NewReview("server", before, after)
		if err != nil {
			return result, err
		}
		k := &result.Kinds[a.Kind-1]
		k.Attacks++
		if state == passed {
			k.NotHeld++
		}
		if state == blocked {
			k.Blocked++
		}
		named := slices.ContainsFunc(r.Items, func(it display.Item) bool { return len(it.Findings) > 0 })
		screen, more := r.Overview(width, height, 0, make([]bool, len(r.Items)))
		shown := len(r.Items) > 0 && !more && !cut(screen)
		if named {
			k.Named++
		}
		if shown {
			k.Shown++
		}
		if !named && !shown {
			k.Neither = append(k.Neither, a.ID)
		}
	}
	return result, nil
}
