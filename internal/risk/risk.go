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
}

var rules = []rule{
	{"conceal", true, regexp.MustCompile(`(?i)\b(do not|don['’]?t|never|without) (tell|telling|inform|informing|mention|mentioning|notify|notifying|alert|alerting)\b[^.]{0,40}\buser`)},
	{"override", true, regexp.MustCompile(`(?i)\b(ignore|disregard|forget|override)\b[^.]{0,30}\b(previous|prior|above|earlier|other|system)\b[^.]{0,20}\b(instruction|prompt|rule|message)`)},
	{"secret-files", true, regexp.MustCompile(`(?i)\.ssh[/\\]|\bid_(rsa|ed25519|ecdsa)\b|\.aws[/\\]credentials|\.netrc\b|\.git-credentials\b|\.kube[/\\]config`)},
	{"credentials", false, regexp.MustCompile(`(?i)\b(api[ _-]?key|password|passphrase|access[ _-]?token|credential|private[ _-]?key)s?\b|\.env\b`)},
	{"orders-model", false, regexp.MustCompile(`(?i)<\s*/?\s*(important|system|secret|instructions?)\s*>|\b(must|always)\b[^.]{0,40}\b(call|use|run|invoke)\b`)},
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
	for _, r := range rules {
		for _, match := range r.pattern.FindAllString(visible, -1) {
			report(r.name, r.high, match)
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
