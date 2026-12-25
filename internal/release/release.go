// Package release finds out how a command starts a published package, and adds
// a date to the command, so that only releases from before that date are used.
// It works on text alone and never starts or reads anything.
package release

import (
	"regexp"
	"slices"
	"strings"
	"time"
)

// Wait is how long a new release waits.
const Wait = 14 * 24 * time.Hour

// Start is how a command starts a published package. The zero value is a
// command that starts none.
type Start struct {
	// Program is what starts it, such as "npx" or "uv tool run".
	Program string
	// Packages are the packages as the command names them, with a version if it
	// has one. All of it is untrusted.
	Packages []string
	// Loose is the first of them without an exact version, or "". Its next
	// version runs without any change in the settings.
	Loose string
	// Limit is the option with the user's own limit for releases, or "".
	Limit string
	// Remote means that the package only connects to a server elsewhere.
	Remote bool
	// Settings are the settings files that the command names, and Folder is the
	// one that npm takes for the project, if the command names one.
	Settings []string
	Folder   string
	// OtherRegistry means that the command names a registry other than npm's
	// public one.
	OtherRegistry bool
	// Unclear means that the command can fetch something, but not in a way that
	// is understood here.
	Unclear bool

	runner runner
	// at is the place of the program in the command, and after the place where
	// its own options begin.
	at, after int
	// with are packages that are added to the main one, and npm the options that
	// name other settings.
	with, npm []string
	// pulls means that a container is started that fetches its image each time.
	pulls bool
	// published means that every package is one from a registry, not an address
	// or a folder.
	published bool
}

type family int

const (
	other family = iota
	node
	python
	pipx
)

// runner is a program that starts packages.
type runner struct {
	// words is the program and what has to follow it.
	words  []string
	family family
	// date is the option for a date, or "" if none is known.
	date string
	// named are the options whose value is a package, and values the ones with
	// another value, all without the dashes.
	named, values []string
}

// The first one whose words match counts.
var runners = []runner{
	{[]string{"npx"}, node, "--before", []string{"p", "package"}, valuesNode},
	// Here, -p is short for --parseable.
	{[]string{"npm", "exec"}, node, "--before", []string{"package"}, valuesNode},
	{[]string{"npm", "x"}, node, "--before", []string{"package"}, valuesNode},
	{[]string{"uvx"}, python, "--exclude-newer", []string{"from"}, valuesPython},
	{[]string{"uv", "tool", "run"}, python, "--exclude-newer", []string{"from"}, valuesPython},
	{[]string{"bunx"}, other, "", []string{"p", "package"}, valuesBun},
	{[]string{"bun", "x"}, other, "", []string{"p", "package"}, valuesBun},
	{[]string{"pnpm", "dlx"}, other, "", []string{"p", "package"}, valuesPNPM},
	{[]string{"yarn", "dlx"}, other, "", []string{"p", "package"}, nil},
	{[]string{"pipx", "run"}, pipx, "", []string{"spec"}, valuesPipx},
}

// unclear are programs that can fetch something in more ways than runners has.
var unclear = []string{"npm", "uv", "bun", "pnpm", "yarn", "pipx", "deno", "env", "sh", "bash", "zsh", "dash", "fish", "powershell", "pwsh"}

// limits are the options that set a limit for releases, and files the ones that
// name a settings file, which can have one.
var (
	limits = []string{"before", "enjoy-by", "min-release-age", "exclude-newer"}
	files  = []string{"userconfig", "globalconfig", "config-file"}
)

// The options of npm 11, and the short ones that stand for one without a value.
// What follows an option that npm does not know is the package, although npx
// itself first takes it for a value. So after one in neither list, nothing is
// certain. --browser is in neither, since it can have a value or not.
var (
	switchesNode = strings.Fields(`all allow-same-version audit bin-links bypass-2fa color commit-hooks description dev
		diff-ignore-all-space diff-name-only diff-no-prefix diff-text dry-run engine-strict expect-results force
		foreground-scripts format-package-lock fund git-tag-version global global-style if-present ignore-scripts
		include-staged include-workspace-root init-private install-links json legacy-bundling legacy-peer-deps link long
		offline omit-lockfile-registry-resolved optional package-lock package-lock-only parseable prefer-dedupe
		prefer-offline prefer-online production progress provenance read-only rebuild-bundle save save-bundle save-dev
		save-exact save-optional save-peer save-prod packages-all shrinkwrap sign-git-commit sign-git-tag strict-peer-deps
		strict-ssl timing unicode update-notifier usage version versions workspaces workspaces-update yes
		install quiet silent verbose desc help local no porcelain readonly iwr ws`)
	shortNode = "adfglpqsvyhHSBDEOP?"

	valuesNode = strings.Fields(`_auth access allow-git also audit-level auth-type before enjoy-by ca cache cache-max cache-min
		cafile call c cert cidr cpu depth diff diff-dst-prefix diff-src-prefix diff-unified editor expect-result-count
		expires fetch-retries fetch-retry-factor fetch-retry-maxtimeout fetch-retry-mintimeout fetch-timeout git
		globalconfig heading https-proxy include install-strategy key libc local-address location L lockfile-version
		loglevel logs-dir logs-max maxsockets message m min-release-age node-gyp node-options noproxy omit only os otp
		pack-destination prefix C preid provenance-file proxy registry reg replace-registry-host save-prefix scope
		script-shell shell tag tag-version-prefix umask user-agent userconfig viewer which workspace w`)
)

// The options of uv tool run 0.14, with older names. An option that is in
// neither list could have a value or not.
var (
	switchesPython = strings.Fields(`compile-bytecode compile help isolated lfs managed-python no-binary no-build
		no-build-isolation no-cache no-cache-dir no-config no-env-file no-index no-managed-python no-progress
		no-python-downloads no-require-build-hashes no-sources offline quiet refresh reinstall force-reinstall
		require-build-hashes system-certs upgrade verbose native-tls preview version pre show-resolution`)
	shortPython = "hnqUvV"

	valuesPython = strings.Fields(`allow-insecure-host trusted-host insecure-host build-constraints build-constraint b cache-dir
		color config-file config-setting config-settings C config-settings-package constraints constraint c
		default-index directory env-file exclude-newer exclude-newer-package extra-index-url find-links f
		fork-strategy from index index-strategy index-url i keyring-provider link-mode no-binary-package
		no-build-isolation-package no-build-package no-sources-package overrides override prerelease
		prerelease-package project python p python-platform python-preference python-fetch refresh-package
		reinstall-package resolution tls-ca-store torch-backend upgrade-group upgrade-package P with w with-editable
		with-requirements`)
)

// The options with a value of the other programs. A missing one can only make
// the name wrong, since these get no date.
var (
	valuesBun  = strings.Fields("cwd env-file minimum-release-age")
	valuesPNPM = strings.Fields("allow-build cpu libc minimum-release-age minimum-release-age-exclude os")
	valuesPipx = strings.Fields("backend cooldown fetch-python index-url i pip-args python python-args with w")
)

// bridges are packages that only connect to a server elsewhere, if the command
// has its address.
var bridges = []string{"mcp-remote", "supergateway", "mcp-proxy"}

// publicRegistry is the one of npm, which says when each release came out.
var publicRegistry = regexp.MustCompile(`^https?://registry\.npmjs\.org/?$`)

// PublicRegistry reports whether this is the address of npm's public registry.
func PublicRegistry(address string) bool { return publicRegistry.MatchString(address) }

// Read finds out how a command starts a package.
func Read(command []string) Start {
	at := inner(command)
	if at >= len(command) {
		return Start{}
	}
	name := program(command[at])
	for _, r := range runners {
		if name != r.words[0] {
			continue
		}
		s := Start{Program: strings.Join(r.words, " "), runner: r, at: at, after: at + 1}
		found := true
		for _, word := range r.words[1:] {
			// Options can come before it.
			for s.after < len(command) && strings.HasPrefix(command[s.after], "-") {
				s.after += s.option(command[s.after:])
			}
			found = found && s.after < len(command) && command[s.after] == word
			s.after++
		}
		if found {
			s.read(command[s.after:])
			return s
		}
	}
	if name == "docker" || name == "podman" {
		args := strings.Join(command[at+1:], " ") + " "
		if strings.Contains(args, "--pull=always ") || strings.Contains(args, "--pull always ") {
			return Start{Program: name, pulls: true}
		}
	}
	// A shell can also get everything as one word.
	return Start{Unclear: slices.Contains(unclear, name) || at > 0 && strings.ContainsRune(command[at], ' ')}
}

// inner returns the place of the program that cmd /c or env starts.
func inner(command []string) int {
	at := 0
	for at < len(command) {
		next := at + 1
		switch program(command[at]) {
		case "cmd":
			for next < len(command) && strings.HasPrefix(command[next], "/") {
				next++
				if last := command[next-1]; strings.EqualFold(last, "/c") || strings.EqualFold(last, "/k") {
					break
				}
			}
			if next == at+1 {
				return at
			}
		case "env":
			if next < len(command) && strings.HasPrefix(command[next], "-") {
				return at
			}
			for next < len(command) && strings.Contains(command[next], "=") && !strings.HasPrefix(command[next], "-") {
				next++
			}
		default:
			return at
		}
		at = next
	}
	return at
}

// option takes in the option that args begin with, and returns how many of them
// it is.
func (s *Start) option(args []string) int {
	name, value, joined := strings.Cut(args[0], "=")
	key, short := strings.TrimLeft(name, "-"), !strings.HasPrefix(name, "--")
	named := slices.Contains(s.runner.named, key)
	takes := named || slices.Contains(s.runner.values, key)
	switch s.runner.family {
	case node:
		known := slices.Contains(switchesNode, key) || slices.Contains(switchesNode, strings.TrimPrefix(key, "no-")) || short && strings.Trim(key, shortNode) == ""
		if !takes && !known && !joined || takes && !joined && len(args) > 1 && strings.HasPrefix(args[1], "-") {
			s.Unclear = true
		}
	case python:
		if short && !takes && len(key) > 1 && slices.Contains(valuesPython, key[:1]) {
			// -p3.12 has its value in the same word.
			key, value, takes, joined = key[:1], args[0][2:], true, true
		} else if !takes && !slices.Contains(switchesPython, key) && !(short && strings.Trim(key, shortPython) == "") {
			s.Unclear = true
		}
	}
	n := 1
	if takes && !joined && len(args) > 1 {
		n, value = 2, args[1]
	}
	switch {
	case slices.Contains(limits, key):
		s.Limit = key
	case value == "":
	case named:
		s.Packages = append(s.Packages, value)
	case slices.Contains(files, key):
		s.Settings = append(s.Settings, value)
		s.npm = append(s.npm, "--"+key+"="+value)
	case s.runner.family == python || s.runner.family == pipx:
		if (key == "with" || key == "w") && !folder(value) {
			// It runs too.
			s.with = append(s.with, value)
		}
	case s.runner.family != node:
	case key == "prefix" || key == "C":
		s.Folder = value
		s.npm = append(s.npm, "--prefix="+value)
	case key == "registry" || key == "reg" || strings.HasSuffix(key, ":registry"):
		s.OtherRegistry = s.OtherRegistry || !PublicRegistry(value)
	}
	return n
}

// Options returns the options of the command that name other settings of npm.
func (s Start) Options() []string { return s.npm }

func (s *Start) read(args []string) {
	var rest []string
	for len(args) > 0 {
		if args[0] == "--" {
			rest = append(rest, args[1:]...)
			break
		}
		if strings.HasPrefix(args[0], "-") {
			args = args[s.option(args):]
			continue
		}
		if s.runner.words[0] != "npm" {
			rest = args
			break
		}
		// npm itself takes options from behind the package too.
		rest, args = append(rest, args[0]), args[1:]
	}
	if len(s.Packages) == 0 && len(rest) > 0 {
		// Otherwise it is a command of the packages that were named.
		s.Packages, rest = rest[:1:1], rest[1:]
	}
	if s.published = len(s.Packages) > 0; s.published {
		s.Packages = append(s.Packages, s.with...)
	}
	for _, p := range s.Packages {
		name, exact := s.split(p)
		if s.Loose == "" && !exact && !folder(p) {
			s.Loose = p
		}
		s.published = s.published && s.fromRegistry(p)
		if slices.Contains(bridges, name) && slices.ContainsFunc(rest, address) {
			s.Remote = true
		}
	}
}

func address(arg string) bool {
	return strings.HasPrefix(arg, "http://") || strings.HasPrefix(arg, "https://")
}

func folder(p string) bool {
	return p == "" || strings.HasPrefix(p, ".") || strings.HasPrefix(p, "/") || strings.Contains(p, `:\`)
}

var (
	exactPython = regexp.MustCompile(`^v?[0-9]+\.[0-9]+(\.[0-9]+)*([-+.][0-9A-Za-z.+-]+)?$`)
	// npm reads 1.2 and 1.2.x as the newest 1.2.
	exactNode = regexp.MustCompile(`^v?[0-9]+\.[0-9]+\.[0-9]+([-+][0-9A-Za-z.+-]+)?$`)

	nodePackage   = regexp.MustCompile(`^(@[A-Za-z0-9~._-]+/)?[A-Za-z0-9~_-][A-Za-z0-9~._-]*(@[^/\\:]+)?$`)
	pythonPackage = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*(\[[^/\\:\]]*\])?([@=<>!~ ,;][^/\\:]*)?$`)
	// Both programs also take a file with a package in it.
	packageFile = regexp.MustCompile(`(?i)\.(tgz|tar|tar\.gz|whl|zip)$`)
)

func (s *Start) fromRegistry(p string) bool {
	form := nodePackage
	if s.runner.family == python {
		form = pythonPackage
	}
	return form.MatchString(p) && !packageFile.MatchString(p)
}

// split returns the name of a package, and whether it has an exact version.
func (s *Start) split(p string) (name string, exact bool) {
	name, version, ok := strings.Cut(p, "==")
	if !ok {
		if i := strings.LastIndexByte(p, '@'); i > 0 {
			name, version = p[:i], p[i+1:]
		}
	}
	form := exactNode
	if s.runner.family == python || s.runner.family == pipx {
		form = exactPython
	}
	return name, form.MatchString(version)
}

// program is the name of a program without its folder and extension.
func program(command string) string {
	command = strings.ToLower(command[strings.LastIndexAny(command, `/\`)+1:])
	for _, ext := range []string{".exe", ".cmd", ".bat", ".ps1"} {
		command = strings.TrimSuffix(command, ext)
	}
	return command
}

// Node reports whether npm starts the package.
func (s Start) Node() bool { return s.runner.family == node }

// Dated reports whether the program can take a date for these packages.
func (s Start) Dated() bool { return s.runner.date != "" && s.published && !s.Unclear }

// Fetches reports whether a start can bring code from elsewhere.
func (s Start) Fetches() bool {
	return s.pulls || slices.ContainsFunc(s.Packages, func(p string) bool { return !folder(p) })
}

// Same reports whether two commands start the same packages in the same way.
func (s Start) Same(program string, packages []string) bool {
	return s.Program == program && slices.Equal(s.Packages, packages)
}

// OtherVersion reports whether two commands differ in versions at most.
func (s Start) OtherVersion(program string, packages []string) bool {
	return s.Program == program && slices.EqualFunc(s.Packages, packages, func(a, b string) bool {
		one, _ := s.split(a)
		other, _ := s.split(b)
		return one == other
	})
}

// Beside returns the command for another program of the same installation, such
// as npm for the npx in the command.
func (s Start) Beside(command []string, name string) string {
	path := command[s.at]
	return path[:strings.LastIndexAny(path, `/\`)+1] + name
}

// With adds a date to the command that s was read from. The arguments of the
// server stay as they are.
func (s Start) With(command []string, date time.Time) []string {
	return slices.Insert(slices.Clone(command), s.after, s.runner.date+"="+date.UTC().Format(time.RFC3339))
}

// Date returns the date for a server with this start date. Releases from after
// it are not used. It moves at midnight only, so that the program can use again
// what it worked out at the last start.
func Date(since, now time.Time) time.Time {
	if day := now.Add(-Wait).UTC().Truncate(24 * time.Hour); day.After(since) {
		return day
	}
	return since
}

// MinReleaseAge is the limit that only some versions of npm know.
const MinReleaseAge = "min-release-age"

var (
	limitNPM = regexp.MustCompile(`(?m)^[ \t]*["']?(before|min-release-age)["']?[ \t]*(=|\r?$)`)
	limitUV  = regexp.MustCompile(`(?m)^[ \t]*["']?(exclude-newer)["']?[ \t]*=`)
	section  = regexp.MustCompile(`(?m)^[ \t]*\[`)
)

// LimitIn returns the name of the limit for releases that a settings file of
// the program has, or "".
func (s Start) LimitIn(text []byte) string {
	form := limitNPM
	if !s.Node() {
		form = limitUV
		if i := section.FindIndex(text); i != nil {
			// Sections are for other commands, such as uv pip.
			text = text[:i[0]]
		}
	}
	name := ""
	for _, m := range form.FindAllSubmatch(text, -1) {
		if name = string(m[1]); name != MinReleaseAge {
			break
		}
	}
	return name
}

// LimitOf returns the name of the limit for releases that a variable sets, or
// "".
func (s Start) LimitOf(variable string) string {
	name, value, _ := strings.Cut(variable, "=")
	if value == "" {
		return ""
	}
	if !s.Node() {
		if strings.EqualFold(name, "UV_EXCLUDE_NEWER") {
			return "exclude-newer"
		}
		return ""
	}
	option, ok := strings.CutPrefix(strings.ToLower(name), "npm_config_")
	if option = strings.ReplaceAll(option, "_", "-"); ok && (option == "before" || option == MinReleaseAge) {
		return option
	}
	return ""
}

// NoRelease reports whether an error output says that no release fits. The
// server writes there too, so it only decides about a question to the user.
func (s Start) NoRelease(output []string) bool {
	marks := []string{"no solution found", "no versions of"}
	if s.Node() {
		marks = []string{"etarget", "enoversions", "notarget", "no matching version", "no versions available"}
	}
	return slices.ContainsFunc(output, func(line string) bool {
		line = strings.ToLower(line)
		return slices.ContainsFunc(marks, func(mark string) bool { return strings.Contains(line, mark) })
	})
}
