package display

import (
	"bytes"
	"strings"
)

// ANSI styles for a terminal.
const (
	styleBold   = "\x1b[1m"
	styleRed    = "\x1b[31m"
	styleGreen  = "\x1b[32m"
	styleYellow = "\x1b[33m"
	styleDim    = "\x1b[2m"
	styleReset  = "\x1b[0m"
)

// Colorize adds terminal colors to output from this package: removed lines
// red, added lines green, headings bold and findings that need attention
// yellow. It only looks at how each line starts, and every line start is
// MCPstet's own, since tool text is always quoted with its line breaks and
// control characters escaped. It keeps the number of lines.
func Colorize(text []byte) []byte {
	var out bytes.Buffer
	out.Grow(len(text) + len(text)/8)
	attention := false
	for line := range bytes.SplitAfterSeq(text, []byte("\n")) {
		body := bytes.TrimSuffix(line, []byte("\n"))
		style := lineStyle(string(body), &attention)
		if style == "" || len(body) == 0 {
			out.Write(line)
			continue
		}
		out.WriteString(style)
		out.Write(body)
		out.WriteString(styleReset)
		out.Write(line[len(body):])
	}
	return out.Bytes()
}

// lineStyle picks the style of one line. attention carries over to the
// locations listed under a finding.
func lineStyle(line string, attention *bool) string {
	trimmed := strings.TrimLeft(line, " ")
	indent := len(line) - len(trimmed)
	if *attention && indent == 4 && (strings.HasPrefix(trimmed, "in ") || strings.HasPrefix(trimmed, "and in ")) {
		if strings.Contains(trimmed, danger) {
			return styleRed
		}
		return styleYellow
	}
	*attention = false
	switch {
	case trimmed == "":
		return ""
	case indent == 0:
		return styleBold
	case strings.HasPrefix(trimmed, "- "):
		return styleRed
	case strings.HasPrefix(trimmed, "+ "):
		return styleGreen
	case indent == 2 && isFinding(trimmed):
		*attention = true
		return styleYellow
	}
	return ""
}

// isFinding reports whether a summary row counts something above zero that
// a reviewer must look at.
func isFinding(row string) bool {
	for _, label := range []string{labelHidden, labelRefs, labelFindings} {
		if rest, ok := strings.CutPrefix(row, label); ok {
			rest = strings.TrimSpace(rest)
			return rest != "0" && rest != noFindings
		}
	}
	return false
}

// Warn colors a warning for a terminal.
func Warn(line string) string { return styleYellow + line + styleReset }

// Dim colors a hint for a terminal.
func Dim(line string) string { return styleDim + line + styleReset }
