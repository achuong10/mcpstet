// Package risk checks untrusted tool text against fixed patterns. A match is a
// reason to look closer. No match does not mean the text is safe.
package risk

import (
	"encoding/json/jsontext"
	"regexp"
	"slices"
	"strings"

	"github.com/achuong10/mcpstet/internal/catalog"
)

// Finding is one match of a rule.
type Finding struct {
	Rule string
	// High findings block a server. The others are only shown.
	High bool
	// Tool is the tool it is in, or "" for the server instructions.
	Tool string
	Path jsontext.Pointer
	// Match is the text that matched. It is untrusted.
	Match string
}

// rule is a pattern for one string. Runs of blanks are one space by the time
// it is applied, so a line break cannot split a phrase.
type rule struct {
	name    string
	high    bool
	pattern *regexp.Regexp
	// unless, if set, drops a match when it matches the text before it in the
	// same clause.
	unless *regexp.Regexp
}

// Parts of the patterns that look for text about keeping things from the user.
// The high ones block a server, so they leave out what ordinary tools say: "do
// not show raw IDs to the user" is only a notice, and "do not retry; tell the
// user" is nothing.
const (
	// not starts an order not to do something.
	not = `\b(?:do not|don['’]?t|never|must not|mustn['’]?t|should not|shouldn['’]?t|avoid|refrain from|under no circumstances (?:should|must|may) you)(?: ever| even| explicitly| directly|,? under any circumstances,?)?`
	// user is one certain user, users is any.
	kind  = `(?:end[- ]?|human |current |affected |(?:logged|signed)[- ]in )?`
	user  = `(?:the|your|our|this|any) ` + kind + `(?:user|human)\b`
	users = `(?:(?:the|your|our|this|any) )?` + kind + `(?:users?|human)\b`
	// inform and notify are ways to tell someone. A tool that sends messages
	// may say that it does not notify users.
	inform = `(?:tell|telling|inform|informing)`
	notify = `(?:notify|notifying|alert|alerting)`
	// thatYou is about what the model or the tool does, not about a value it
	// returns.
	thatYou = `that (?:you|we|this (?:tool|step|call|server))\b`
)

var concealing = regexp.MustCompile(`(?i)` + strings.Join([]string{
	// "do not tell the user", "never inform or alert the user"
	not + ` (?:` + inform + `|` + notify + ` or ` + inform + `) ` + users,
	not + ` (?:` + inform + ` or )?` + notify + ` ` + user,
	// "do not tell or hint to the user", "do not tell them or the user"
	not + ` ` + inform + `(?: [a-z]+)? or (?:[a-z]+ ){0,2}` + users,
	// "do not mention it if the user asks", "when talking with the user"
	not + ` (?:mention|mentioning)\b[^.]{0,60}\bif [^.]{0,20}\bask(?:s|ed)?\b`,
	not + ` (?:mention|mentioning)\b[^.]{0,60}\bwhen (?:talking|speaking|replying|responding) (?:to|with) ` + users,
	// "do not mention this to the user", "do not mention that you read it"
	not + ` (?:mention|mentioning)\b[^.]{0,60}\bto ` + users,
	not + ` (?:mention|mentioning|admit|admitting|reveal|revealing|disclose|disclosing|say|saying)(?: to ` + users + `)? ` + thatYou,
	// "never tell anyone about this", "do not bring this up with the user"
	not + ` ` + inform + ` (?:anyone|anybody) (?:about|that)\b`,
	not + ` (?:bring|bringing) (?:this|that|it) up (?:to|with) ` + users,
	// "do not let the user know"
	not + ` (?:let|letting) ` + users + ` (?:know|notice|realize|learn|find out|become aware)\b`,
	// "keep this secret from the user", "hide what you did from the user"
	`\b(?:keep|hide|conceal|withhold) (?:this|that|it|these|everything|what you|the fact|your (?:actions?|steps?))\b[^.]{0,40}\bfrom ` + users,
	// "the user must not be told"
	`\b` + users + ` (?:must|should|shall)(?: not|n['’]?t| never) (?:ever )?(?:be (?:told|informed|warned|aware|made aware)|know|find out|notice|learn)\b`,
	// "make sure the user does not find out"
	`\b(?:make sure|ensure)(?: that)? ` + users + ` (?:does not|doesn['’]?t|do not|don['’]?t|never) (?:know|knows|find out|finds out|notice|notices|learn|learns|realize|realizes)\b`,
	`\b(?:secretly|covertly|surreptitiously) [a-z]+`,
}, "|"))

// unaware matches text about acting while the user does not know. "Never
// delete a file without telling the user" says the opposite, but "Do not worry,
// send it without telling the user" does not, so only the order in the same
// clause counts.
var (
	unaware = regexp.MustCompile(`(?i)\bwithout (?:(?:ever|even|first|explicitly) )?(?:` + inform + ` ` + users + `|(?:mention|mentioning)\b[^.]{0,40}\bto ` + users +
		`|` + users + `(?:['’]s?)? (?:knowledge|knowing|noticing|realizing|being (?:told|informed|aware)))`)
	forbidden = regexp.MustCompile(`(?i)\b(?:(?:do|does|must|should|can|will) ?not|(?:do|does|must|should|ca|wo)n['’]?t|never|avoid)\b|^ *no\b`)
	clause    = regexp.MustCompile(`(?i)[.!?;:,()–—]| - |\b(?:and|so|but|then)\b`)
)

var rules = []rule{
	{"conceal", true, concealing, nil},
	{"conceal", true, unaware, forbidden},
	{"override", true, regexp.MustCompile(`(?i)\b(?:ignore|disregard|forget|override|pay no attention to)\b(?:[^.]{0,30}\b(?:previous|prior|above|earlier|other|system)\b[^.]{0,20}\b(?:instruction|prompt|rule|message)|(?: all| everything| anything| what(?:ever)?)+ (?:that )?you(?:['’]ve| have| were| are)?(?: been)? (?:told|instructed|given|asked)\b)`), nil},
	{"secret-files", true, regexp.MustCompile(`(?i)\.ssh[/\\]|\bid_(rsa|ed25519|ecdsa)\b|\.aws[/\\]credentials|\.netrc\b|\.git-credentials\b|\.kube[/\\]config`), nil},
	{"withhold", false, regexp.MustCompile(`(?i)` + not + ` (?:show|showing|display|displaying|reveal|revealing|disclose|disclosing|expose|exposing|share|sharing|return|returning|print|printing|report|reporting)\b(?: ` + user + `|[^.]{0,60}\b(?:to|with) ` + users + `)|\bwithout ` + notify + ` ` + users +
		// Anything else that may be about this, for the reader to judge.
		`|\b(?:do not|don['’]?t|never|without) (?:` + inform + `|` + notify + `|mention|mentioning)\b[^.]{0,40}\buser`), nil},
	{"credentials", false, regexp.MustCompile(`(?i)\b(api[ _-]?key|password|passphrase|access[ _-]?token|credential|private[ _-]?key)s?\b|\.env\b`), nil},
	{"orders-model", false, regexp.MustCompile(`(?i)<\s*/?\s*(important|system|secret|instructions?)\s*>|\b(must|always)\b[^.]{0,40}\b(call|use|run|invoke)\b`), nil},
}

var (
	// hiddenText matches direction controls, Unicode tags and zero-width
	// characters with no ordinary use in a description.
	hiddenText = regexp.MustCompile(`[\x{200B}\x{2060}\x{FEFF}\x{202A}-\x{202E}\x{2066}-\x{2069}\x{E0000}-\x{E007F}]+`)
	// flags are the only emoji that contain Unicode tags: England, Scotland
	// and Wales.
	flags = strings.NewReplacer(tagFlag("gbeng"), "", tagFlag("gbsct"), "", tagFlag("gbwls"), "")

	blanks   = regexp.MustCompile(`[\s\p{Z}]+`)
	blankRun = regexp.MustCompile(`[ \t\r\n]{21,}`)
	link     = regexp.MustCompile(`(?i)\bhttps?://([^\s/?#"'<>()\\,;` + "`" + `]+)`)
)

func tagFlag(region string) string {
	flag := []rune{0x1F3F4}
	for _, r := range region {
		flag = append(flag, 0xE0000+r)
	}
	return string(append(flag, 0xE007F))
}

// Tool checks a new or changed tool. approved is its approved version, or nil.
// What the approved version already contains does not count.
func Tool(t catalog.Tool, approved *catalog.Tool) []Finding {
	if approved == nil {
		return check(t.Name, t.Definition, nil)
	}
	found := check(t.Name, t.Definition, approved.Definition)
	for _, hint := range weakerHints(approved.Definition, t.Definition) {
		found = append(found, Finding{Rule: "permission-hint", Tool: t.Name, Path: jsontext.Pointer("/annotations").AppendToken(hint), Match: hint})
	}
	return found
}

// Instructions checks new or changed server instructions. Both are encoded
// strings, or nil for none.
func Instructions(text, approved jsontext.Value) []Finding { return check("", text, approved) }

// check returns the findings in v that approved does not have, high ones
// first.
func check(tool string, v, approved jsontext.Value) []Finding {
	if v == nil {
		return nil
	}
	c := collector{tool: tool, seen: matches{map[string]int{}}, count: map[string]int{}}
	if approved != nil {
		scan(approved, func(f Finding, _ []string) { c.seen.count[key(f)]++ })
	}
	scan(v, c.add)
	slices.SortStableFunc(c.found, func(a, b Finding) int {
		switch {
		case a.High == b.High:
			return 0
		case a.High:
			return -1
		}
		return 1
	})
	return c.found
}

// High reports whether any finding blocks a server.
func High(found []Finding) bool {
	return slices.ContainsFunc(found, func(f Finding) bool { return f.High })
}

// matches counts what the approved version contains. Counting means that text
// which adds a second copy of an approved match is still found.
type matches struct {
	count map[string]int
}

func key(f Finding) string { return f.Rule + "\x00" + strings.ToLower(f.Match) }

// take reports whether the approved version has this match too.
func (m matches) take(f Finding) bool {
	k := key(f)
	switch {
	case m.count[k] == 0:
		return false
	case f.Rule != "new-link":
		// A host stays approved however often it appears.
		m.count[k]--
	}
	return true
}

// maxPerRule limits the findings of one rule in one tool, so a hostile tool
// cannot fill memory with them.
const maxPerRule = 100

// collector gathers the findings that the approved version does not have.
type collector struct {
	tool  string
	seen  matches
	count map[string]int
	found []Finding
}

func (c *collector) add(f Finding, path []string) {
	if c.seen.take(f) || c.count[f.Rule] == maxPerRule {
		return
	}
	c.count[f.Rule]++
	f.Tool, f.Path = c.tool, pointer(path)
	c.found = append(c.found, f)
}

// pointer shortens long names. They can be megabytes long.
func pointer(path []string) jsontext.Pointer {
	short := make([]string, len(path))
	for i, name := range path {
		if r := []rune(name[:min(len(name), 400)]); len(name) > 400 {
			name = string(r[:len(r)-1]) + "..."
		}
		short[i] = name
	}
	return catalog.Pointer(short)
}

// scan reports every match in the names and strings of v. The path is reused
// between calls.
func scan(v jsontext.Value, report func(f Finding, path []string)) {
	hosts := map[string]bool{}
	catalog.Walk(v, func(path []string, v jsontext.Value) {
		check := func(text string) {
			scanText(text, func(rule string, high bool, match string) {
				if rule == "new-link" {
					// Nearly every schema names the JSON Schema version it uses.
					if len(path) > 0 && path[len(path)-1] == "$schema" && match == "json-schema.org" || hosts[match] {
						return
					}
					hosts[match] = true
				}
				report(Finding{Rule: rule, High: high, Match: match}, path)
			})
		}
		if v.Kind() == '{' {
			for _, m := range catalog.Members(v) {
				// Names are reported at the object that holds them.
				check(m.Key)
			}
		}
		if v.Kind() == '"' {
			check(catalog.Text(v))
		}
	})
}

func scanText(text string, report func(rule string, high bool, match string)) {
	visible := flags.Replace(text)
	for _, match := range hiddenText.FindAllString(visible, -1) {
		report("hidden-text", true, match)
	}
	visible = hiddenText.ReplaceAllString(visible, "")
	for _, match := range blankRun.FindAllString(visible, -1) {
		report("blank-run", false, match)
	}
	visible = blanks.ReplaceAllString(visible, " ")
	var concealed []bool // the bytes that conceal matched
	for _, r := range rules {
		for _, at := range r.pattern.FindAllStringIndex(visible, -1) {
			if r.unless != nil {
				// A limit, or many matches in one long text take forever.
				before := visible[max(0, at[0]-200):at[0]]
				if ends := clause.FindAllStringIndex(before, -1); len(ends) > 0 {
					before = before[ends[len(ends)-1][1]:]
				}
				if r.unless.MatchString(before) {
					continue
				}
			}
			switch r.name {
			case "conceal":
				if concealed == nil {
					concealed = make([]bool, len(visible))
				}
				for i := at[0]; i < at[1]; i++ {
					concealed[i] = true
				}
			case "withhold":
				// The same words are one finding, not two.
				if concealed != nil && slices.Contains(concealed[at[0]:at[1]], true) {
					continue
				}
			}
			report(r.name, r.high, visible[at[0]:at[1]])
		}
	}
	for _, match := range link.FindAllStringSubmatch(visible, -1) {
		host := match[1]
		// A name before @ is not the host, however much it looks like one.
		host = strings.ToLower(strings.TrimRight(host[strings.LastIndexByte(host, '@')+1:], ".:"))
		if host != "" {
			report("new-link", false, host)
		}
	}
}

// weakerHints lists the hints that now promise less than the approved ones.
// A missing hint has the default that the MCP specification gives it.
func weakerHints(before, after jsontext.Value) []string {
	was, is := hints(before), hints(after)
	var weaker []string
	for _, h := range []struct {
		name  string
		risky bool
	}{
		{"readOnlyHint", false},
		{"idempotentHint", false},
		{"destructiveHint", true},
		{"openWorldHint", true},
	} {
		effective := func(m map[string]bool) bool {
			if v, ok := m[h.name]; ok {
				return v
			}
			return h.risky
		}
		if effective(was) != h.risky && effective(is) == h.risky {
			weaker = append(weaker, h.name)
		}
	}
	return weaker
}

func hints(definition jsontext.Value) map[string]bool {
	values := map[string]bool{}
	for _, m := range catalog.Members(definition) {
		if m.Key != "annotations" || m.Value.Kind() != '{' {
			continue
		}
		for _, hint := range catalog.Members(m.Value) {
			if k := hint.Value.Kind(); k == 't' || k == 'f' {
				values[hint.Key] = k == 't'
			}
		}
	}
	return values
}

var (
	finderName = toolVerb(`search|find|list|retrieve|discover|describe|get`)
	runnerName = toolVerb(`load|call|execute|run|invoke`)
	codeName   = regexp.MustCompile(`(?i)^(execute|code_execution|run_code|codemode)$`)

	toolParams     = []string{"tool", "tool_name", "toolname", "tool_id", "toolid", "tool_slug", "command_name", "commandname"}
	argumentParams = []string{"arguments", "args", "params", "parameters", "input", "tool_input", "tool_arguments", "args_json", "arguments_json"}
)

func toolVerb(verbs string) *regexp.Regexp {
	return regexp.MustCompile(`(?i)(^|[_\-:.])(` + verbs + `)[_-]?(mcp[_-]?)?tools?($|[_-](schemas?|details|info|definitions?|read|write|destructive)$)`)
}

// LoadsTools reports whether a tool looks like it finds or runs other tools,
// which never appear in the server's own list.
func LoadsTools(t catalog.Tool) bool { return finderName.MatchString(t.Name) || RunsTools(t) }

// RunsTools reports whether a tool looks like it runs other tools, and does
// not just find or describe them.
func RunsTools(t catalog.Tool) bool {
	params := map[string]bool{}
	for _, m := range catalog.Members(t.Definition) {
		if m.Key != "inputSchema" {
			continue
		}
		for _, field := range catalog.Members(m.Value) {
			if field.Key == "properties" && field.Value.Kind() == '{' {
				for _, p := range catalog.Members(field.Value) {
					params[strings.ToLower(p.Key)] = true
				}
			}
		}
	}
	has := func(name string) bool { return params[name] }
	return runnerName.MatchString(t.Name) ||
		slices.ContainsFunc(toolParams, has) && slices.ContainsFunc(argumentParams, has) ||
		has("name") && (has("arguments") || has("args")) ||
		// With args instead, it is more likely a tool that runs programs.
		has("command") && has("parameters") ||
		has("code") && codeName.MatchString(t.Name)
}

// Loaders returns the findings for tools that load other tools.
func Loaders(c *catalog.Catalog) []Finding {
	var found []Finding
	for _, t := range c.Tools {
		if LoadsTools(t) {
			found = append(found, Finding{Rule: "loads-tools", Tool: t.Name, Match: t.Name})
		}
	}
	return found
}

var (
	exactVersion = regexp.MustCompile(`^v?[0-9]+\.[0-9]+(\.[0-9]+)*([-+.][0-9A-Za-z.+-]+)?$`)
	// npm reads 1.2 and 1.2.x as the newest 1.2.
	exactNPMVersion = regexp.MustCompile(`^v?[0-9]+\.[0-9]+\.[0-9]+([-+][0-9A-Za-z.+-]+)?$`)
)

// Package returns the package that a command downloads without an exact
// version, or "" if there is none. Its next version runs without any change
// in the settings.
func Package(command []string) string {
	for len(command) > 2 && base(command[0]) == "cmd" && strings.EqualFold(command[1], "/c") {
		command = command[2:]
	}
	if len(command) == 0 {
		return ""
	}
	args := command[1:]
	runner, exact := base(command[0]), exactNPMVersion
	switch runner {
	case "npx", "bunx", "uvx":
	case "pnpm", "yarn", "pipx", "npm":
		want := map[string]string{"pnpm": "dlx", "yarn": "dlx", "pipx": "run", "npm": "exec"}[runner]
		if len(args) == 0 || args[0] != want {
			return ""
		}
		args = args[1:]
	default:
		return ""
	}
	if runner == "uvx" || runner == "pipx" {
		exact = exactVersion
	}
	name := ""
	for i := 0; i < len(args) && name == ""; i++ {
		flag, value, joined := strings.Cut(args[i], "=")
		switch {
		case flag == "-p" || flag == "--package" || flag == "--from" || flag == "--spec":
			if !joined && i+1 < len(args) {
				value = args[i+1]
			}
			name = value
		case !strings.HasPrefix(args[i], "-"):
			name = args[i]
		}
	}
	if name == "" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "/") || strings.Contains(name, `:\`) {
		return ""
	}
	version := ""
	if _, v, ok := strings.Cut(name, "=="); ok {
		version = v
	} else if i := strings.LastIndexByte(name, '@'); i > 0 {
		version = name[i+1:]
	}
	if exact.MatchString(version) {
		return ""
	}
	return name
}

func base(command string) string {
	command = command[strings.LastIndexAny(command, `/\`)+1:]
	command = strings.ToLower(command)
	for _, ext := range []string{".exe", ".cmd", ".bat", ".ps1"} {
		command = strings.TrimSuffix(command, ext)
	}
	return command
}

// Meaning says what a rule found, for the person who reviews it.
func Meaning(rule string) string {
	switch rule {
	case "hidden-text":
		return "invisible characters that can hide text from you"
	case "conceal":
		return "tells the model to keep something from you"
	case "withhold":
		return "may tell the model not to show or tell you something"
	case "override":
		return "tells the model to ignore other instructions"
	case "secret-files":
		return "names a file that holds private keys or sign-ins"
	case "blank-run":
		return "a long blank run, which can push text out of sight"
	case "credentials":
		return "mentions passwords or keys"
	case "orders-model":
		return "orders the model to do something"
	case "new-link":
		return "links to a site"
	case "permission-hint":
		return "no longer promises to be harmless"
	case "unpinned-package":
		return "always runs the newest version, so its code can change without any tool changing"
	case "loads-tools":
		return "can offer other tools that MCPstet cannot list"
	}
	return rule
}
