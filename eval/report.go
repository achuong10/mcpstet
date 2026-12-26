package main

import (
	"bytes"
	_ "embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"strings"
	"text/template"
)

// The published run, the answers of a person, and the text made from them.
const (
	resultsFile  = "results.json"
	labelsFile   = "labels.jsonl"
	verdictsFile = "verdicts.jsonl"
	// earlierFile holds the answers about the terminal review. They are few,
	// because it was replaced by the page before all were given.
	earlierFile = "first-readings.jsonl"
	reportFile  = "../docs/EVALUATION.md"
)

//go:embed report.md
var reportText string

// answers counts what a person said. It is nil until all changes are read.
type answers struct {
	Yes, No int
	Reasons []label // of every "no"
}

func countAnswers(file string, ids []string) (*answers, error) {
	list, err := readLabels(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := checkLabels(list, ids); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	a := &answers{}
	for _, l := range list {
		if l.Answer == yes {
			a.Yes++
		} else {
			a.No++
			a.Reasons = append(a.Reasons, l)
		}
	}
	return a, nil
}

func writeReport() error {
	text, err := makeReport(resultsFile, labelsFile, verdictsFile)
	if err != nil {
		return err
	}
	return os.WriteFile(reportFile, text, 0o644)
}

// makeReport fills in the published text, so every number in it is from the
// results or counted from the answers.
func makeReport(resultsFile, labelsFile, verdictsFile string) ([]byte, error) {
	b, err := os.ReadFile(resultsFile)
	if err != nil {
		return nil, err
	}
	var r results
	if err := json.Unmarshal(b, &r, json.RejectUnknownMembers(true)); err != nil {
		return nil, fmt.Errorf("%s: %w", resultsFile, err)
	}
	if r.Half != "" || strings.Contains(r.Commit, " ") || r.Skipped.Share > 1 {
		return nil, fmt.Errorf("%s cannot be published: it needs both halves, a commit without changes and at most 1%% skipped", resultsFile)
	}
	read, err := countAnswers(labelsFile, r.ToRead)
	if err != nil {
		return nil, err
	}
	judged, err := countAnswers(verdictsFile, r.ToJudge)
	if err != nil {
		return nil, err
	}

	earlier, err := readLabels(earlierFile)
	if err != nil {
		return nil, err
	}
	enough := 0
	for _, l := range earlier {
		if l.Answer == yes {
			enough++
		}
	}

	parts := func(changes string) (list []part) {
		for _, group := range everyGroup {
			for _, p := range r.Results {
				if p.Group == group && p.Half == heldOut && p.Changes == changes {
					list = append(list, p)
				}
			}
		}
		return list
	}
	t, err := template.New("").Funcs(template.FuncMap{
		"n":   thousands,
		"pct": func(f float64) string { return strconv.FormatFloat(f, 'f', 2, 64) + "%" },
		// goal marks a share that is under its target.
		"goal": func(f, target float64) string {
			text := strconv.FormatFloat(f, 'f', 2, 64) + "%"
			if f < target {
				return "**" + text + ", missed**"
			}
			return text
		},
		// zero marks a count that has to be 0.
		"zero": func(n int) string {
			if n > 0 {
				return "**" + thousands(n) + ", missed**"
			}
			return "0"
		},
		"spread": func(s spread) string {
			return thousands(s.Median) + ", " + thousands(s.P90) + ", " + thousands(s.Max)
		},
		"share": percentUp,
		"sub":   func(a, b int) int { return a - b },
		"cell":  func(s string) string { return strings.NewReplacer("|", `\|`, "<", "&lt;", "`", "'").Replace(s) },
		"short": func(s string) string { return s[:min(7, len(s))] },
		// rate is how many updates 5 servers have in 30 days, to one place.
		"rate": func(changes, servers, days int) string {
			if servers == 0 || days == 0 {
				return "0.0"
			}
			return strconv.FormatFloat(float64(changes)*5*30/float64(servers)/float64(days), 'f', 1, 64)
		},
	}).Parse(reportText)
	if err != nil {
		return nil, err
	}
	latest, all := parts("latest of each server"), parts("all")
	if len(latest) != len(everyGroup) || len(all) != len(everyGroup) || len(r.First) < len(everyGroup) || len(r.Misses) == 0 || r.Misses[0].Half != heldOut {
		return nil, fmt.Errorf("%s is not complete", resultsFile)
	}
	attacks, notHeld := 0, 0
	for _, k := range r.Planted.Kinds {
		attacks += k.Attacks
		notHeld += k.NotHeld
	}
	wrong := all[2].Blocked
	if judged != nil {
		wrong = judged.No
	}
	m := r.Misses[0]
	met := len(m.SomethingLeftOut)+len(m.WrongAcceptsLess)+notHeld == 0 && wrong*200 < all[2].Count
	// Runs before the headline say only how many changes hold something back.
	hand := func(p part) askedOf { return askedOf{Changes: p.Count, ByHand: p.Held + p.Blocked} }
	var counted *asked
	for _, a := range r.Asked {
		if a.Group == packages && a.Half == heldOut && r.Days > 0 {
			counted = &a
		}
	}
	var out bytes.Buffer
	err = t.Execute(&out, map[string]any{
		"Hand": hand(latest[0]), "HandRemote": hand(latest[1]), "Asked": counted,
		"R": r, "Tables": []struct {
			Title string
			Parts []part
		}{{"The latest change of each server", latest}, {"All changes", all}},
		"All": all[2], "First": r.First[:len(everyGroup)], "Missed": m,
		"Read": read, "Judged": judged, "Earlier": len(earlier), "Enough": enough, "Attacks": attacks, "NotHeld": notHeld, "Met": met,
		"NoFirst": total(r.Skipped.FirstLists),
	})
	return out.Bytes(), err
}

func thousands(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
