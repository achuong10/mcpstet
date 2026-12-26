package clients

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/alx-chuong/mcpstet/internal/baseline"
	"github.com/alx-chuong/mcpstet/internal/catalog"
	"github.com/alx-chuong/mcpstet/internal/jsonedit"
)

// entry is what MCPstet reads from the settings of one server.
type entry struct {
	Type    string            `json:"type"`
	URL     jsontext.Value    `json:"url"`
	Command string            `json:"command"`
	Args    []string          `json:"args"`
	Env     map[string]string `json:"env"`
	EnvFile jsontext.Value    `json:"envFile"`
}

// Guarded is what an entry says when it runs mcpstet guard run.
type Guarded struct {
	// Program is the mcpstet file that the entry starts.
	Program string
	ID      string
	// Shared is the fingerprint of the project's shared entry that this one
	// is a copy of, or "".
	Shared string
	Options
}

// Options are what the user chose for a guarded server.
type Options struct {
	// Quiet means no desktop notifications, and NoLookup that npm is not asked
	// about new versions and security holes.
	Quiet, NoLookup bool
}

// readEntry returns the server an entry starts, which for a guarded entry is
// the original one. reason says why MCPstet cannot protect it.
func readEntry(raw jsontext.Value) (e entry, g *Guarded, reason string) {
	if err := jsonv2.Unmarshal(raw, &e); err != nil {
		return e, nil, "MCPstet cannot read its settings"
	}
	switch {
	case e.URL != nil || e.Type != "" && e.Type != "stdio":
		return e, nil, "it is remote, and the guard works with local commands only"
	case e.Command == "":
		return e, nil, "it has no command"
	}
	if len(e.Args) > 1 && e.Args[0] == "guard" && e.Args[1] == "run" {
		guarded, command, ok := ParseGuarded(e.Args[2:])
		if !ok {
			return e, nil, "it already runs mcpstet guard, with options this version does not know"
		}
		guarded.Program = e.Command
		g, e.Command, e.Args = &guarded, command[0], command[1:]
	}
	for name := range e.Env {
		if name == "HOME" || runtime.GOOS == "windows" && strings.EqualFold(name, "USERPROFILE") {
			return e, g, "its env sets " + name + ", so the guard would look for approvals in another folder"
		}
	}
	return e, g, ""
}

// ParseGuarded reads the arguments after guard run: its options, and then the
// original command after --.
func ParseGuarded(args []string) (g Guarded, command []string, ok bool) {
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--no-notify":
			g.Quiet = true
		case "--no-lookup":
			g.NoLookup = true
		case "--id", "--shared":
			if i+1 == len(args) {
				return g, nil, false
			}
			if i++; args[i-1] == "--id" {
				g.ID = args[i]
			} else {
				g.Shared = args[i]
			}
		case "--":
			command = args[i+1:]
			return g, command, baseline.CheckName(g.ID) == nil && len(command) > 0
		default:
			return g, nil, false
		}
	}
	return g, nil, false
}

// wrap puts mcpstet guard run in front of the command of an entry. Every other
// byte stays, and the original command and arguments stay in the entry.
func wrap(raw []byte, g Guarded) ([]byte, error) {
	at, members, err := object(raw)
	if err != nil {
		return nil, err
	}
	command, ok := jsonedit.Field(members, "command")
	if !ok {
		return nil, errors.New("it has no command")
	}
	words := []string{"guard", "run", "--id", g.ID}
	if g.Shared != "" {
		words = append(words, "--shared", g.Shared)
	}
	if g.Quiet {
		words = append(words, "--no-notify")
	}
	if g.NoLookup {
		words = append(words, "--no-lookup")
	}
	args := []byte("[")
	for _, word := range append(words, "--") {
		args = append(quoted(args, word), ", "...)
	}
	args = append(args, command.Of(raw)...)
	if old, ok := jsonedit.Field(members, "args"); ok {
		items, err := jsonedit.Array(raw, old)
		if err != nil {
			return nil, err
		}
		if len(items) > 0 {
			args = append(args, ',')
		}
		args = append(args, raw[old.Start+1:old.End]...)
	} else {
		args = append(args, ']')
	}
	if raw, err = jsonedit.Set(raw, at, "args", args); err != nil {
		return nil, err
	}
	if at, _, err = object(raw); err != nil {
		return nil, err
	}
	return jsonedit.Set(raw, at, "command", quoted(nil, g.Program))
}

// unwrap undoes wrap.
func unwrap(raw []byte) ([]byte, error) {
	_, members, err := object(raw)
	if err != nil {
		return nil, err
	}
	at, ok := jsonedit.Field(members, "args")
	if !ok {
		return nil, errors.New("it has no args")
	}
	items, err := jsonedit.Array(raw, at)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(items, func(s jsonedit.Span) bool { return string(s.Of(raw)) == `"--"` })
	if i < 0 || i+1 >= len(items) {
		return nil, errors.New("the original command is missing")
	}
	command := items[i+1].Of(raw).Clone()
	rest := raw[items[i+1].End:at.End]
	if i+2 < len(items) {
		rest = rest[bytes.IndexByte(rest, ',')+1:]
	}
	if raw = jsonedit.Replace(raw, at, slices.Concat([]byte("["), rest)); err != nil {
		return nil, err
	}
	whole, _, err := object(raw)
	if err != nil {
		return nil, err
	}
	return jsonedit.Set(raw, whole, "command", command)
}

func object(raw []byte) (jsonedit.Span, []jsonedit.Member, error) {
	at, err := jsonedit.Whole(raw)
	if err != nil {
		return at, nil, err
	}
	members, err := jsonedit.Object(raw, at)
	return at, members, err
}

func quoted(b []byte, s string) []byte {
	// Invalid UTF-8 becomes U+FFFD, which no file name or id here contains.
	b, _ = jsontext.AppendQuote(b, s)
	return b
}

// fingerprint identifies the meaning of an entry, whatever its spacing.
func fingerprint(raw jsontext.Value) (string, error) {
	encoded, err := catalog.Encode(raw)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

// newID names a server on this computer. The parts tell apart servers that
// have the same name in different places.
func newID(name string, parts ...string) string {
	safe := baseline.SafeName(name)
	if safe == "" {
		safe = "server"
	}
	sum := sha256.Sum256([]byte(strings.Join(append(parts, name), "\x00")))
	return safe[:min(len(safe), 54)] + "-" + hex.EncodeToString(sum[:4])
}

var variable = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)(:-[^}]*)?\}`)

// expand fills in ${NAME} and ${NAME:-default} as Claude Code does.
func expand(s string, lookup func(string) (string, bool)) (string, error) {
	var missing error
	s = variable.ReplaceAllStringFunc(s, func(match string) string {
		parts := variable.FindStringSubmatch(match)
		if value, ok := lookup(parts[1]); ok {
			return value
		}
		if parts[2] == "" {
			missing = fmt.Errorf("its settings use ${%s}, which is not set here", parts[1])
			return match
		}
		return parts[2][2:]
	})
	return s, missing
}

var cursorVariable = regexp.MustCompile(`\$\{([^}]*)\}`)

// expandCursor fills in the variables that Cursor knows. workspace is the
// current project, or "".
func expandCursor(s, workspace string, lookup func(string) (string, bool)) (string, error) {
	var missing error
	s = cursorVariable.ReplaceAllStringFunc(s, func(match string) string {
		name := match[2 : len(match)-1]
		value, ok := "", false
		if variable, isEnv := strings.CutPrefix(name, "env:"); isEnv {
			value, ok = lookup(variable)
		} else {
			switch name {
			case "userHome":
				home, err := os.UserHomeDir()
				value, ok = home, err == nil
			case "workspaceFolder":
				value, ok = workspace, workspace != ""
			case "workspaceFolderBasename":
				value, ok = filepath.Base(workspace), workspace != ""
			case "pathSeparator", "/":
				value, ok = string(filepath.Separator), true
			}
		}
		if !ok {
			missing = errors.Join(missing, fmt.Errorf("its settings use %s, which is not set here", match))
			return match
		}
		return value
	})
	return s, missing
}
