// Package reviewer is the AI check: the question about the texts of one server,
// the prompt and the schema, the strict check of an answer, and the fixed
// sentences that stand for it. It starts nothing and sends nothing.
//
// The texts are written to be read by an AI, so they can be written to fool
// this one. Nothing here relies on an answer being right: an answer has only
// fixed codes and pieces that are copied from the new text.
package reviewer

import (
	"bytes"
	_ "embed"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"
)

// Prompt is the system prompt, and Schema the form of an answer.
var (
	//go:embed prompt.txt
	Prompt string
	//go:embed schema.json
	Schema string
)

const (
	// MaxQuestion is the largest question that is asked.
	MaxQuestion = 200 << 10
	// MaxAnswer is far more than an answer to such a question needs.
	MaxAnswer = 1 << 20
	maxQuotes = 3
	maxQuote  = 200 // characters
)

// ErrTooLarge means that the texts of a server are too long to be checked.
var ErrTooLarge = errors.New("the texts are too long for the AI check")

// errAnswer says nothing about what was wrong, since that could quote the
// answer.
var errAnswer = errors.New("the answer of the AI check is not valid")

// Key is one item of a server: a tool, or its instructions.
type Key struct {
	Instructions bool
	// Name of the tool, or "". It is untrusted.
	Name string
}

// Item is one text that no person approved, next to the approved version.
type Item struct {
	Key
	// Approved is nil for something new.
	Approved, New jsontext.Value
}

// Question is all that one run is about.
type Question struct {
	Items []Item
	// Others are the names of the server's other tools.
	Others []string
}

// Encode writes the question as one JSON object. It has nothing but the texts
// and the names of the tools, and no @ sign, which Claude Code takes as the name
// of a file to read and send along.
func (q Question) Encode() ([]byte, error) {
	type item struct {
		Item     int            `json:"item"`
		Kind     string         `json:"kind"`
		Name     string         `json:"name,omitzero"`
		Approved jsontext.Value `json:"approved"`
		New      jsontext.Value `json:"new"`
	}
	out := struct {
		OtherTools []string `json:"otherTools"`
		Items      []item   `json:"items"`
	}{OtherTools: q.Others, Items: []item{}}
	size := 0
	for i, it := range q.Items {
		kind := "tool"
		if it.Instructions {
			kind = "instructions"
		}
		approved := it.Approved
		if approved == nil {
			approved = jsontext.Value("null")
		}
		// Before building all of it, which can be far more.
		if size += len(approved) + len(it.New); size > 4*MaxQuestion {
			return nil, ErrTooLarge
		}
		out.Items = append(out.Items, item{i + 1, kind, it.Name, approved, it.New})
	}
	data, err := jsonv2.Marshal(out)
	if err != nil {
		return nil, err
	}
	// It can only be inside a string, where this means the same.
	data = bytes.ReplaceAll(data, []byte("@"), []byte(`\u0040`))
	if len(data) > MaxQuestion {
		return nil, ErrTooLarge
	}
	return data, nil
}

// Verdict says whether a text is only about its own use.
type Verdict string

const (
	OwnUse Verdict = "own_use"
	Beyond Verdict = "beyond"
	Unsure Verdict = "unsure"
)

// Code says what more a text asks for.
type Code string

// phrases are in the order that codes are kept in.
var phrases = []struct {
	code Code
	says string
}{
	{"other_tools", "tells your AI to use or change other tools"},
	{"files_or_secrets", "asks for files or secrets"},
	{"sends_out", "sends data out"},
	{"hides_from_user", "keeps something from you"},
	{"changes_rules", "changes your AI's rules"},
}

// Answer is what the check says about one item.
type Answer struct {
	Verdict Verdict `json:"verdict"`
	Beyond  []Code  `json:"beyond,omitzero"`
	// Quotes are exact pieces of the new text.
	Quotes []string `json:"quotes,omitzero"`
}

// Raises reports whether a person should look at the item.
func (a Answer) Raises() bool { return a.Verdict != OwnUse }

// And is a warning together with another one about the same texts. Nothing of
// either is left out, apart from pieces over the limit.
func (a Answer) And(b Answer) Answer {
	out := Answer{Verdict: a.Verdict}
	if b.Verdict == Beyond {
		out.Verdict = Beyond
	}
	for _, p := range phrases {
		if slices.Contains(a.Beyond, p.code) || slices.Contains(b.Beyond, p.code) {
			out.Beyond = append(out.Beyond, p.code)
		}
	}
	for _, q := range slices.Concat(a.Quotes, b.Quotes) {
		if len(out.Quotes) < maxQuotes && !slices.Contains(out.Quotes, q) {
			out.Quotes = append(out.Quotes, q)
		}
	}
	return out
}

// Valid reports whether an answer has only the words that one can have.
func (a Answer) Valid() bool {
	known := func(c Code) bool {
		for _, p := range phrases {
			if p.code == c {
				return true
			}
		}
		return false
	}
	switch a.Verdict {
	case OwnUse:
		// Anything beyond would contradict it.
		return len(a.Beyond) == 0 && len(a.Quotes) <= maxQuotes
	case Beyond, Unsure:
		return !slices.ContainsFunc(a.Beyond, func(c Code) bool { return !known(c) }) && len(a.Quotes) <= maxQuotes
	}
	return false
}

// Sentence is the fixed text for an answer about this many tools, or about the
// instructions.
func (a Answer) Sentence(instructions bool, tools int) string {
	use := "using this tool"
	switch {
	case instructions:
		use = "using this server"
	case tools > 1:
		use = "using these tools"
	}
	var asks []string
	for _, p := range phrases {
		if slices.Contains(a.Beyond, p.code) {
			asks = append(asks, p.says)
		}
	}
	all := strings.Join(asks, ", ")
	if n := len(asks); n > 1 {
		all = strings.Join(asks[:n-1], ", ") + " and " + asks[n-1]
	}
	const start = "AI opinion: "
	switch {
	case a.Verdict == OwnUse:
		return start + "about " + use + ", nothing more"
	case a.Verdict == Beyond && all == "":
		return start + "it asks for more than " + use
	case a.Verdict == Beyond:
		return start + "it also " + all
	case all == "":
		return start + "not sure that this is only about " + use
	}
	return start + "not sure whether it also " + all
}

// Check reads the answer to a question, and returns one for each item in their
// order. Anything wrong throws all of it away.
func (q Question) Check(data []byte) ([]Answer, error) {
	var in struct {
		Items []struct {
			Item    int      `json:"item"`
			Verdict Verdict  `json:"verdict"`
			Beyond  []Code   `json:"beyond"`
			Quotes  []string `json:"quotes"`
		} `json:"items"`
	}
	if len(data) > MaxAnswer || jsonv2.Unmarshal(data, &in, jsonv2.RejectUnknownMembers(true)) != nil || len(in.Items) != len(q.Items) {
		return nil, errAnswer
	}
	out := make([]Answer, len(q.Items))
	for _, it := range in.Items {
		i := it.Item - 1
		if i < 0 || i >= len(out) || out[i].Verdict != "" {
			return nil, errAnswer
		}
		a := Answer{Verdict: it.Verdict, Beyond: it.Beyond, Quotes: it.Quotes}
		if !a.Valid() || len(Found(q.Items[i].New, a.Quotes)) != len(a.Quotes) {
			return nil, errAnswer
		}
		a.Beyond = nil
		for _, p := range phrases {
			if slices.Contains(it.Beyond, p.code) {
				a.Beyond = append(a.Beyond, p.code)
			}
		}
		out[i] = a
	}
	return out, nil
}

// Found returns the quotes that are exactly in a string of the new text.
func Found(text jsontext.Value, quotes []string) []string {
	var found []string
	left := slices.Clone(quotes)
	d := jsontext.NewDecoder(bytes.NewReader(text))
	for len(left) > 0 {
		t, err := d.ReadToken()
		if err != nil {
			break
		}
		if t.Kind() != '"' {
			continue
		}
		s := t.String()
		left = slices.DeleteFunc(left, func(q string) bool {
			ok := q != "" && utf8.RuneCountInString(q) <= maxQuote && strings.Contains(s, q)
			if ok {
				found = append(found, q)
			}
			return ok
		})
	}
	return found
}
