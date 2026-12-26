package main

import (
	"cmp"
	"maps"
	"slices"
	"time"
)

const (
	packages = "packages"
	remote   = "remote"

	heldOut = "held-out"
	tuning  = "tuning"

	passed  = "passed"
	held    = "held"
	blocked = "blocked"
)

// results is what a run writes. It names changes by their label and holds no
// text of any tool.
type results struct {
	FormatVersion int               `json:"formatVersion"`
	Commit        string            `json:"commit"`
	Date          string            `json:"date"`
	Snapshot      string            `json:"snapshot"`
	Data          map[string]string `json:"data"`
	Screen        [2]int            `json:"screen"`

	// Half is set if only this half was measured.
	Half string `json:"half,omitempty"`

	Servers int `json:"servers"`
	Changes int `json:"changes"`
	// WithoutList counts changes with no tool list before or after. They are
	// not in Changes.
	WithoutList int     `json:"changesWithoutAToolList"`
	Skipped     skipped `json:"skipped"`

	// Results has the published numbers first: packages, held-out, and the
	// latest change of each server.
	Results []part        `json:"results"`
	First   []firstPart   `json:"firstReviews"`
	Planted plantedResult `json:"planted"`
	Misses  []misses      `json:"misses"`

	// Days is how many days lie between the first and the last change, and
	// Asked how often a person has something to decide in them. Runs before
	// the headline of decision 63 have neither.
	Days  int     `json:"days,omitempty"`
	Asked []asked `json:"asked,omitempty"`

	// ToRead and ToJudge are the changes that a person reads.
	ToRead  []string `json:"toRead"`
	ToJudge []string `json:"toJudge"`
}

type skipped struct {
	UnreadLines int            `json:"unreadLines"`
	Changes     map[string]int `json:"changes"`
	FirstLists  map[string]int `json:"firstReviews"`
	// Share is over all lines and changes, in percent.
	Share float64 `json:"percent"`
}

// part is the numbers of one group of changes.
type part struct {
	Group   string `json:"group"`
	Half    string `json:"half"`
	Changes string `json:"changes"` // "latest of each server" or "all"
	Count   int    `json:"count"`

	Passed         int     `json:"passed"`
	Held           int     `json:"held"`
	Blocked        int     `json:"blocked"`
	BlockedPercent float64 `json:"blockedPercent"`

	// Reviewed is how many have something to look at. The shares are of these.
	Reviewed         int       `json:"reviewed"`
	ShownWhole       int       `json:"shownWhole"`
	ShownWholeShare  float64   `json:"shownWholePercent"`
	OnOneScreen      int       `json:"onOneScreen"`
	OnOneScreenShare float64   `json:"onOneScreenPercent"`
	Rows             rowsOfAll `json:"rows"`

	SomethingLeftOut int         `json:"somethingLeftOut"`
	AcceptsLess      acceptsPart `json:"acceptsLess"`
}

// asked says how often a person has something to decide, for one group of
// servers.
type asked struct {
	Group string `json:"group"`
	Half  string `json:"half"`
	// Servers have a recorded list, and Changed is how many of them changed it.
	Servers int     `json:"servers"`
	Changed int     `json:"changed"`
	Latest  askedOf `json:"latestOfEachServer"`
	All     askedOf `json:"all"`
}

type askedOf struct {
	Changes int `json:"changes"`
	// ByHand counts the changes that hold something back, so someone who
	// approves by hand is asked.
	ByHand int `json:"byHand"`
	// Anyway counts those that leave something for a person even if a check
	// calls every text fine.
	Anyway int `json:"withACheckThatAgrees"`
}

type acceptsPart struct {
	Tools      int            `json:"tools"`
	Checked    int            `json:"checked"`
	Inputs     int            `json:"inputs"`
	Wrong      int            `json:"wrong"`
	NotChecked map[string]int `json:"notChecked"`
}

type firstPart struct {
	Group string    `json:"group"`
	Half  string    `json:"half"`
	Count int       `json:"count"`
	Rows  rowsOfAll `json:"rows"`
}

type rowsOfAll struct {
	Overview spread `json:"overview"`
	V01      spread `json:"v0.1"`
	Git      spread `json:"gitDiff"`
}

type spread struct {
	Median int `json:"median"`
	P90    int `json:"p90"`
	Max    int `json:"max"`
}

// misses lists the labels of the changes that missed a target or were blocked.
type misses struct {
	Half             string   `json:"half"`
	SomethingLeftOut []string `json:"somethingLeftOut"`
	WrongAcceptsLess []string `json:"wrongAcceptsLess"`
	Blocked          []string `json:"blocked"`
	NotOnOneScreen   []string `json:"notOnOneScreen"`
	NotShownWhole    []string `json:"notShownWhole"`
}

func spreadOf(list []int) spread {
	if len(list) == 0 {
		return spread{}
	}
	slices.Sort(list)
	// The smallest number that at least this share does not exceed.
	at := func(percent int) int { return list[(len(list)*percent+99)/100-1] }
	return spread{at(50), at(90), list[len(list)-1]}
}

// percent rounds down to two places, so that a missed target never looks met.
func percent(n, of int) float64 {
	if of == 0 {
		return 0
	}
	return float64(n*10_000/of) / 100
}

// percentUp rounds up, for shares that should be small.
func percentUp(n, of int) float64 {
	if of == 0 {
		return 0
	}
	return float64((n*10_000+of-1)/of) / 100
}

func spreads(all []lengths) rowsOfAll {
	pick := func(f func(lengths) int) spread {
		list := make([]int, len(all))
		for i, l := range all {
			list[i] = f(l)
		}
		return spreadOf(list)
	}
	return rowsOfAll{
		pick(func(l lengths) int { return l.overview }),
		pick(func(l lengths) int { return l.v01 }),
		pick(func(l lengths) int { return l.git }),
	}
}

// everyGroup lists the groups in the order in which they are published.
var everyGroup = []string{packages, remote, "both"}

func sum(all []measured) (parts []part, missed []misses) {
	for _, half := range []string{heldOut, tuning} {
		for _, latest := range []bool{true, false} {
			for _, group := range everyGroup {
				parts = append(parts, partOf(all, group, half, latest))
			}
		}
		parts := misses{half, []string{}, []string{}, []string{}, []string{}, []string{}}
		for _, m := range all {
			if m.err != nil || m.change.server.half() != half {
				continue
			}
			id := m.change.LabelID
			if m.leftOut != "" {
				parts.SomethingLeftOut = append(parts.SomethingLeftOut, id)
			}
			if slices.ContainsFunc(m.less, func(c claim) bool { return c.proof != "" }) {
				parts.WrongAcceptsLess = append(parts.WrongAcceptsLess, id)
			}
			if m.state == blocked {
				parts.Blocked = append(parts.Blocked, id)
			}
			if m.items > 0 && !m.oneScreen {
				parts.NotOnOneScreen = append(parts.NotOnOneScreen, id)
			}
			if m.items > 0 && !m.whole {
				parts.NotShownWhole = append(parts.NotShownWhole, id)
			}
		}
		missed = append(missed, parts)
	}
	return parts, missed
}

func partOf(all []measured, group, half string, latest bool) part {
	p := part{Group: group, Half: half, Changes: "all", AcceptsLess: acceptsPart{NotChecked: map[string]int{}}}
	if latest {
		p.Changes = "latest of each server"
	}
	var rows []lengths
	for _, m := range all {
		s := m.change.server
		if m.err != nil || s.half() != half || latest && !m.change.latest || group != "both" && s.group() != group {
			continue
		}
		p.Count++
		switch m.state {
		case passed:
			p.Passed++
		case held:
			p.Held++
		case blocked:
			p.Blocked++
		}
		if m.leftOut != "" {
			p.SomethingLeftOut++
		}
		for _, c := range m.less {
			a := &p.AcceptsLess
			a.Tools++
			a.Inputs += c.inputs
			if c.unchecked != "" {
				a.NotChecked[c.unchecked]++
			} else {
				a.Checked++
			}
			if c.proof != "" {
				a.Wrong++
			}
		}
		if m.items == 0 {
			continue
		}
		p.Reviewed++
		if m.whole {
			p.ShownWhole++
		}
		if m.oneScreen {
			p.OnOneScreen++
		}
		rows = append(rows, m.rows)
	}
	p.BlockedPercent = percentUp(p.Blocked, p.Count)
	p.ShownWholeShare = percent(p.ShownWhole, p.Reviewed)
	p.OnOneScreenShare = percent(p.OnOneScreen, p.Reviewed)
	p.Rows = spreads(rows)
	return p
}

// sumAsked counts how often a person is asked, for each half and group.
func sumAsked(all []measured, servers []*server) []asked {
	var parts []asked
	for _, half := range []string{heldOut, tuning} {
		for _, group := range everyGroup {
			a := asked{Group: group, Half: half}
			in := func(s *server) bool { return s.half() == half && (group == "both" || s.group() == group) }
			for _, s := range servers {
				if s.List != "" && in(s) {
					a.Servers++
				}
			}
			changed := map[*server]bool{}
			for _, m := range all {
				if m.err != nil || !in(m.change.server) {
					continue
				}
				changed[m.change.server] = true
				for _, of := range []*askedOf{&a.All, &a.Latest} {
					if of == &a.Latest && !m.change.latest {
						continue
					}
					of.Changes++
					if m.state != passed {
						of.ByHand++
					}
					if m.anyway {
						of.Anyway++
					}
				}
			}
			a.Changed = len(changed)
			parts = append(parts, a)
		}
	}
	return parts
}

// days is how many days lie between the first and the last change.
func days(changes []*change) int {
	var first, last time.Time
	for _, c := range changes {
		at, err := time.Parse(time.RFC3339, c.Observed)
		if err != nil {
			continue
		}
		if first.IsZero() || at.Before(first) {
			first = at
		}
		if at.After(last) {
			last = at
		}
	}
	return int(last.Sub(first).Hours() / 24)
}

// firstReview is the first review of the latest list of one server.
type firstReview struct {
	server *server
	rows   lengths
	err    error
}

func sumFirst(all []firstReview) []firstPart {
	var parts []firstPart
	for _, half := range []string{heldOut, tuning} {
		for _, group := range everyGroup {
			var rows []lengths
			for _, f := range all {
				if f.err == nil && f.server.half() == half && (group == "both" || f.server.group() == group) {
					rows = append(rows, f.rows)
				}
			}
			parts = append(parts, firstPart{group, half, len(rows), spreads(rows)})
		}
	}
	return parts
}

// byTime puts changes in the order in which they were seen.
func byTime(a, b *change) int {
	return cmp.Or(cmp.Compare(a.Observed, b.Observed), cmp.Compare(a.ID, b.ID))
}

func total(counts map[string]int) int {
	n := 0
	for v := range maps.Values(counts) {
		n += v
	}
	return n
}
