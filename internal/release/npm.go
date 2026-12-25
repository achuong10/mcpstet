package release

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
)

// This file reads what npm says about packages. All of it is untrusted.

// Name returns the name of a package without its version.
func (s Start) Name(p string) string {
	name, _ := s.split(p)
	return name
}

// Exact reports whether a package is named with an exact version.
func (s Start) Exact(p string) bool {
	_, exact := s.split(p)
	return exact
}

// version is a semantic version. Its numbers stay text, since they can be of
// any size.
type version struct {
	numbers [3]string
	pre     []string
}

// maxVersion is how long a version may be. It is also shown to people.
const maxVersion = 64

var versionForm = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-([0-9A-Za-z.-]+))?(?:\+[0-9A-Za-z.-]+)?$`)

func readVersion(text string) (version, bool) {
	m := versionForm.FindStringSubmatch(text)
	if m == nil || len(text) > maxVersion {
		return version{}, false
	}
	v := version{numbers: [3]string{m[1], m[2], m[3]}}
	if m[4] != "" {
		v.pre = strings.Split(m[4], ".")
		if slices.Contains(v.pre, "") {
			return version{}, false
		}
	}
	return v, true
}

// IsVersion reports whether a text is a version that can be shown.
func IsVersion(text string) bool {
	_, ok := readVersion(text)
	return ok
}

// IsTest reports whether a version is only for trying out, such as 1.2.0-rc.1.
func IsTest(text string) bool {
	v, ok := readVersion(text)
	return ok && v.pre != nil
}

func (v version) compare(w version) int {
	for i := range v.numbers {
		if c := compareNumbers(v.numbers[i], w.numbers[i]); c != 0 {
			return c
		}
	}
	switch {
	case len(v.pre) == 0 && len(w.pre) == 0:
		return 0
	case len(v.pre) == 0:
		return 1
	case len(w.pre) == 0:
		return -1
	}
	return slices.CompareFunc(v.pre, w.pre, func(a, b string) int {
		one, other := isNumber(a), isNumber(b)
		switch {
		case one && other:
			return compareNumbers(a, b)
		case one:
			return -1
		case other:
			return 1
		}
		return strings.Compare(a, b)
	})
}

func isNumber(s string) bool { return strings.Trim(s, "0123456789") == "" }

func compareNumbers(a, b string) int {
	a, b = strings.TrimLeft(a, "0"), strings.TrimLeft(b, "0")
	if len(a) != len(b) {
		return len(a) - len(b)
	}
	return strings.Compare(a, b)
}

// bound is one part of a range, such as <1.2.0.
type bound struct {
	op string
	version
}

func (b bound) holds(v version) bool {
	c := v.compare(b.version)
	switch b.op {
	case "<":
		return c < 0
	case "<=":
		return c <= 0
	case ">":
		return c > 0
	case ">=":
		return c >= 0
	}
	return c == 0
}

// affected are the versions that an entry about a hole names: any of the lists,
// and all bounds of one.
type affected [][]bound

var (
	space     = regexp.MustCompile(`([<>=])\s+`)
	boundForm = regexp.MustCompile(`^(<=|>=|<|>|=|)(.+)$`)
)

// readAffected reads the range of an entry. Those have only simple forms. One
// that is not understood names no fix.
func readAffected(text string) (affected, bool) {
	var out affected
	for part := range strings.SplitSeq(text, "||") {
		var all []bound
		for _, word := range strings.Fields(space.ReplaceAllString(part, "$1")) {
			m := boundForm.FindStringSubmatch(word)
			if m == nil {
				return nil, false
			}
			v, ok := readVersion(m[2])
			if !ok {
				return nil, false
			}
			all = append(all, bound{m[1], v})
		}
		if all == nil {
			return nil, false
		}
		out = append(out, all)
	}
	return out, true
}

func within(all []bound, v version) bool {
	return !slices.ContainsFunc(all, func(b bound) bool { return !b.holds(v) })
}

func (a affected) has(v version) bool {
	return slices.ContainsFunc(a, func(all []bound) bool { return within(all, v) })
}

// Hole is an entry about a package that has a known security hole.
type Hole struct {
	// ID names the entry, and Package the package that it is about.
	ID, Package string
	// Range says which versions have the hole.
	Range string
}

// In reports whether a version has the hole. It is true for what cannot be read,
// since npm reported it.
func (h Hole) In(used string) bool {
	a, ok := readAffected(h.Range)
	v, known := readVersion(used)
	return !ok || !known || a.has(v)
}

// Fix returns the release that the entry names as the fix for a version in use,
// or "". The entry names one only as the first version that is not affected
// any more, as in <1.2.0. A release that is merely not on the list, as after
// <=1.1.0, can be anything.
func (h Hole) Fix(used string) string {
	a, ok := readAffected(h.Range)
	v, known := readVersion(used)
	if !ok || !known {
		return ""
	}
	var fix *version
	name := ""
	for _, all := range a {
		if !within(all, v) {
			continue
		}
		// The tightest limit counts.
		var end *bound
		for _, b := range all {
			if b.op != "<" && b.op != "<=" && b.op != "=" && b.op != "" {
				continue
			}
			if c := 0; end != nil {
				if c = b.compare(end.version); c > 0 || c == 0 && b.op == "<=" {
					continue
				}
			}
			end = &b
		}
		if end == nil || end.op != "<" {
			return ""
		}
		if fix == nil || end.compare(*fix) > 0 {
			fix, name = &end.version, end.String()
		}
	}
	if fix == nil || a.has(*fix) {
		return ""
	}
	return name
}

func (v version) String() string {
	text := strings.Join(v.numbers[:], ".")
	if v.pre != nil {
		text += "-" + strings.Join(v.pre, ".")
	}
	return text
}

var errAnswer = errors.New("the answer of npm cannot be read")

// Locked returns the versions that npm picked for these packages, from a
// package-lock.json.
func Locked(data []byte, names []string) (map[string]string, error) {
	var lock struct {
		Packages map[string]jsontext.Value `json:"packages"`
	}
	if err := jsonv2.Unmarshal(data, &lock, jsontext.AllowDuplicateNames(true)); err != nil {
		return nil, errAnswer
	}
	out := map[string]string{}
	for _, name := range names {
		var p struct {
			Version string `json:"version"`
		}
		if jsonv2.Unmarshal(lock.Packages["node_modules/"+name], &p) != nil || !IsVersion(p.Version) {
			return nil, errAnswer
		}
		out[name] = p.Version
	}
	return out, nil
}

// maxHoles is how many entries about the named packages are read.
const maxHoles = 200

// Holes reads the answer of npm audit --json: the entries about these packages,
// and how many other packages have one of their own.
func Holes(data []byte, names []string) (own []Hole, others int, err error) {
	var report struct {
		Version int `json:"auditReportVersion"`
		Found   map[string]struct {
			// Via has the entries. A text is only the name of a dependency.
			Via []jsontext.Value `json:"via"`
		} `json:"vulnerabilities"`
	}
	if err := jsonv2.Unmarshal(data, &report, jsontext.AllowDuplicateNames(true)); err != nil || report.Version != 2 {
		return nil, 0, errAnswer
	}
	for name, found := range report.Found {
		counts := false
		for _, via := range found.Via {
			if via.Kind() != '{' {
				continue
			}
			var entry struct {
				Source jsontext.Value `json:"source"`
				Name   string         `json:"name"`
				URL    string         `json:"url"`
				Range  string         `json:"range"`
			}
			if jsonv2.Unmarshal(via, &entry) != nil || entry.Name != name {
				return nil, 0, errAnswer
			}
			if counts = true; !slices.Contains(names, name) {
				continue
			}
			h := Hole{ID: entry.URL, Package: name, Range: entry.Range}
			if h.ID == "" {
				h.ID = string(entry.Source)
			}
			if h.ID == "" || len(h.ID) > 200 {
				return nil, 0, errAnswer
			}
			own = append(own, h)
		}
		if counts && !slices.Contains(names, name) {
			others++
		}
	}
	slices.SortFunc(own, func(a, b Hole) int { return strings.Compare(a.Package+"\x00"+a.ID, b.Package+"\x00"+b.ID) })
	return own[:min(len(own), maxHoles)], others, nil
}

// Published is what the registry says about the releases of a package.
type Published struct {
	// tags are names for versions, such as latest, and at says when each version
	// came out.
	tags map[string]string
	at   map[string]time.Time
	// Dated means that every version has a date. npm lets one without a date
	// through.
	Dated bool
}

// View reads the answer of npm view --json for time, dist-tags and versions.
func View(data []byte) (Published, error) {
	var said struct {
		Tags     map[string]string `json:"dist-tags"`
		Time     map[string]string `json:"time"`
		Versions jsontext.Value    `json:"versions"`
	}
	if err := jsonv2.Unmarshal(data, &said, jsontext.AllowDuplicateNames(true)); err != nil {
		return Published{}, errAnswer
	}
	var versions []string
	if said.Versions.Kind() == '"' {
		// npm gives a list of one as its only item.
		versions = make([]string, 1)
		if jsonv2.Unmarshal(said.Versions, &versions[0]) != nil {
			return Published{}, errAnswer
		}
	} else if said.Versions == nil || jsonv2.Unmarshal(said.Versions, &versions) != nil {
		return Published{}, errAnswer
	}
	p := Published{tags: said.Tags, at: map[string]time.Time{}, Dated: len(versions) > 0}
	for _, v := range versions {
		// The dates also name versions that were taken back, so those do not count.
		at, err := time.Parse(time.RFC3339, said.Time[v])
		if err != nil || at.IsZero() {
			p.Dated = false
			continue
		}
		p.at[v] = at
	}
	return p, nil
}

// At returns when a version came out, or false if it is not published or has no
// date.
func (p Published) At(version string) (time.Time, bool) {
	at, ok := p.at[version]
	return at, ok
}

// Newest returns the version that a start without a date would take, or "" if
// that is not known: a command can name a range, which only npm can work out.
func (p Published) Newest(s Start, name string) string {
	_, tag, _ := strings.Cut(strings.TrimPrefix(name, "@"), "@")
	if tag == "" {
		tag = "latest"
	}
	v := p.tags[tag]
	if _, known := p.at[v]; !known || !IsVersion(v) || s.Exact(name) {
		return ""
	}
	return v
}

// Between returns the versions that came out after one date and until another.
// Test versions are left out, since some packages have a new one every day.
func (p Published) Between(after, until time.Time) []string {
	var out []string
	for name, at := range p.at {
		if v, ok := readVersion(name); ok && v.pre == nil && at.After(after) && !at.After(until) {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// From returns the start date with which a release counts as old enough, to the
// second, as dates in a command are.
func From(released time.Time) time.Time {
	at := released.UTC().Truncate(time.Second)
	if at.Before(released) {
		at = at.Add(time.Second)
	}
	return at
}

// Until returns when a release has waited long enough. A date moves only at
// midnight UTC.
func Until(released time.Time) time.Time {
	day := released.UTC().Add(Wait).Truncate(24 * time.Hour)
	if day.Before(released.Add(Wait)) {
		day = day.Add(24 * time.Hour)
	}
	return day
}
