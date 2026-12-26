package main

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/alx-chuong/mcpstet/internal/ability"
	"github.com/alx-chuong/mcpstet/internal/catalog"
	"github.com/alx-chuong/mcpstet/internal/diff"
	"github.com/alx-chuong/mcpstet/internal/display"
	"github.com/alx-chuong/mcpstet/internal/gate"
)

// The screen that everything is measured on.
const width, height = 80, 24

// measured is what one change shows.
type measured struct {
	change *change
	err    error

	state string // passed, held or blocked, which means that a tool is frozen
	// anyway means that something is left for a person even if a check calls
	// every text fine, because the fixed rules stop it.
	anyway bool
	// items is how many a person has to look at. Without any, there is no
	// review.
	items            int
	whole, oneScreen bool
	// leftOut is the first difference that no line covers, or "".
	leftOut string
	rows    lengths
	less    []claim
}

// lengths are in rows of the screen.
type lengths struct{ overview, v01, git int }

// claim is a tool that the review says accepts less than before.
type claim struct {
	tool      string
	inputs    int
	unchecked string
	// proof is an input that shows that the claim is wrong, or "".
	proof string
}

// lists are the two versions of a tool list, as served and as read.
type lists struct {
	before, after         *catalog.Catalog
	servedFrom, servedNow []byte
}

func (d *data) read(c *change) (lists, error) {
	var l lists
	var err error
	if l.servedFrom, err = d.list(c.From); err != nil {
		return l, err
	}
	if l.servedNow, err = d.list(c.To); err != nil {
		return l, err
	}
	if l.before, err = parse(l.servedFrom); err != nil {
		return l, err
	}
	l.after, err = parse(l.servedNow)
	return l, err
}

// measure does everything for one change except the rows of git.
func measure(c *change, l lists) measured {
	m := measured{change: c}
	if m.state, m.anyway, m.err = decide(l.before, l.servedNow); m.err != nil {
		return m
	}
	r, err := display.NewReview("server", l.before, l.after)
	if err != nil {
		m.err = err
		return m
	}
	result := diff.Compare(l.before, l.after)
	if m.items = len(r.Items); m.items > 0 {
		screen, more := r.Overview(width, height, 0, make([]bool, m.items))
		m.oneScreen = !more && namesAll(screen, r.Items)
		m.whole = m.oneScreen && !cut(screen)
	}
	m.rows.overview = overviewRows(r)
	v01, err := display.Comparison{Server: "server", Result: result, Candidate: l.after}.Review()
	if err != nil {
		m.err = err
		return m
	}
	m.rows.v01 = rows(v01)
	m.leftOut = leftOut(result, r.Items)
	m.less = claims(c.LabelID, l.before, l.after, r.Items)
	return m
}

// decide asks the gate about a list, as if the server had just sent it. anyway
// reports whether something is left for a person after a check that calls
// every text fine.
func decide(approved *catalog.Catalog, served []byte) (result string, anyway bool, err error) {
	state := gate.State{Approved: approved, Verdicts: gate.Verdicts{}}
	out, err := state.List(fmt.Appendf(nil, `{"jsonrpc":"2.0","id":1,"result":{"tools":%s}}`, served))
	if err != nil {
		return "", false, errUnreadable
	}
	state.Held = out.Held
	result = passed
	switch {
	case state.Dangerous().Count() > 0:
		result = blocked
	case out.Held.Count() > 0:
		result = held
	}
	texts := state.Unapproved()
	fine := make([]gate.Verdict, len(texts))
	for i := range fine {
		fine[i].Fine = true
	}
	state.Let, state.LetInstructions, _ = state.Pass(texts, fine)
	return result, state.Left().Count() > 0, nil
}

var (
	quoted  = regexp.MustCompile(`"(\\.|[^"\\])*"`)
	missing = regexp.MustCompile(`\+\d|\d more (value|change)|(new|removed) text in \d+ places($|[^:])`)
)

// cut reports whether an overview says that it leaves something out, outside of
// anything it quotes. It does that with "+<n>", "<n> more values", "<n> more
// changes", or "in <n> places" after an excerpt from one of them. If all of
// them are there, it says "in <n> places:" before them.
func cut(screen []byte) bool {
	own := bytes.Join(bytes.Fields(quoted.ReplaceAll(screen, []byte(" "))), []byte(" "))
	return missing.Match(own)
}

// namesAll reports whether every tool stands on the screen with its number.
func namesAll(screen []byte, items []display.Item) bool {
	for i, it := range items {
		if it.Title == "" && !bytes.Contains(screen, fmt.Appendf(nil, `[%d] "`, i+1)) {
			return false
		}
	}
	return true
}

// overviewRows counts the rows of all pages.
func overviewRows(r display.Review) int {
	n := 0
	for page := 0; ; page++ {
		screen, more := r.Overview(width, height, page, make([]bool, len(r.Items)))
		n += rows(screen)
		if !more {
			return n
		}
	}
}

// rows counts how many rows a text takes on the screen. It counts every
// character as one column.
func rows(text []byte) int {
	n := 0
	for line := range bytes.Lines(text) {
		n += rowsOf(utf8.RuneCount(bytes.TrimSuffix(line, []byte("\n"))))
	}
	return n
}

func rowsOf(characters int) int { return max(1, (characters+width-1)/width) }

// leftOut returns the first difference that no line of the review covers.
func leftOut(result diff.Result, items []display.Item) string {
	covered := map[string]map[jsontext.Pointer]bool{}
	for _, it := range items {
		for _, name := range it.Names {
			if covered[name] == nil {
				covered[name] = map[jsontext.Pointer]bool{}
			}
			if it.Title == "gone" || it.State == "new" {
				// The row with its name says it all: the tool is not there any
				// more, or was not there before.
				covered[name][""] = true
			}
		}
		for _, l := range it.Lines {
			if covered[l.Tool] == nil {
				continue // the server instructions, which the data does not have
			}
			for _, p := range l.Paths {
				covered[l.Tool][p] = true
			}
		}
	}
	for _, change := range result.Changes {
		if !covers(covered[change.Tool], change) {
			return change.Tool + " " + string(change.Path)
		}
	}
	return ""
}

// covers reports whether a line has the path of the change or one above it. New
// or gone "properties" have no line of their own. Then every input in them needs
// one.
func covers(paths map[jsontext.Pointer]bool, change diff.Change) bool {
	if paths[""] {
		return true
	}
	for p := change.Path; p != ""; p = p.Parent() {
		if paths[p] {
			return true
		}
	}
	value := change.After
	if value == nil {
		value = change.Before
	} else if change.Before != nil {
		return false
	}
	var inputs map[string]jsontext.Value
	if change.Path.LastToken() != "properties" || json.Unmarshal(value, &inputs) != nil || len(inputs) == 0 {
		return false
	}
	for name := range inputs {
		if !paths[change.Path.AppendToken(name)] {
			return false
		}
	}
	return true
}

// claims checks every tool of which the review only says that it accepts less.
// Lines about texts do not say anything about that.
func claims(label string, before, after *catalog.Catalog, items []display.Item) []claim {
	const schema = "/inputSchema"
	var out []claim
	for _, it := range items {
		if it.State != "changed" {
			continue
		}
		less, more := false, false
		for _, l := range it.Lines {
			for _, p := range l.Paths {
				if string(p) == schema || strings.HasPrefix(string(p), schema+"/") {
					less = less || l.Kind == ability.AcceptsLess
					more = more || l.Kind != ability.AcceptsLess && l.Kind != ability.Text
				}
			}
		}
		if !less || more {
			continue
		}
		name := it.Names[0]
		seed := fnv.New64a()
		fmt.Fprintf(seed, "%s %s", label, name)
		c := claim{tool: name}
		var proof any
		c.inputs, proof, c.unchecked = acceptsLess(schemaOf(before, name), schemaOf(after, name), rand.New(rand.NewPCG(seed.Sum64(), 1)))
		if proof != nil {
			c.proof = show(proof)
		}
		out = append(out, c)
	}
	return out
}

func schemaOf(c *catalog.Catalog, name string) jsontext.Value {
	for _, t := range c.Tools {
		if t.Name == name {
			var definition struct {
				Input jsontext.Value `json:"inputSchema"`
			}
			if err := json.Unmarshal(t.Definition, &definition); err == nil && definition.Input != nil {
				return definition.Input
			}
		}
	}
	return jsontext.Value("{}")
}

// first measures the first review of a list.
func first(served []byte) (lengths, error) {
	c, err := parse(served)
	if err != nil {
		return lengths{}, err
	}
	r, err := display.NewReview("server", nil, c)
	if err != nil {
		return lengths{}, err
	}
	l := lengths{overview: overviewRows(r)}
	for i := range r.Items {
		// v0.1 showed every item in full.
		l.v01 += rows(r.Read(i, 0))
	}
	list, err := indented(served)
	if err != nil {
		return lengths{}, err
	}
	// What git prints for a new file: six rows, and "+" before every line.
	l.git = 6
	for line := range bytes.Lines(list) {
		l.git += rowsOf(utf8.RuneCount(bytes.TrimSuffix(line, []byte("\n"))) + 1)
	}
	return l, nil
}

// indented writes a list as a person would keep it in a repository.
func indented(served []byte) ([]byte, error) {
	v := jsontext.Value(bytes.Clone(served))
	if err := v.Indent(jsontext.WithIndent("  ")); err != nil {
		return nil, errUnreadable
	}
	return append(v, '\n'), nil
}
