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
// red, added lines green and headings bold. It only looks at how each line starts, and every line start is
// MCPstet's own, since tool text is always quoted with its line breaks and
// control characters escaped. It keeps the number of lines.
func Colorize(text []byte) []byte {
	var out bytes.Buffer
	out.Grow(len(text) + len(text)/8)
	for line := range bytes.SplitAfterSeq(text, []byte("\n")) {
		body := bytes.TrimSuffix(line, []byte("\n"))
		style := lineStyle(string(body))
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

// lineStyle picks the style of one line.
func lineStyle(line string) string {
	trimmed := strings.TrimLeft(line, " ")
	indent := len(line) - len(trimmed)
	switch {
	case trimmed == "":
		return ""
	case indent == 0:
		return styleBold
	case strings.HasPrefix(trimmed, "- "):
		return styleRed
	case strings.HasPrefix(trimmed, "+ "):
		return styleGreen
	}
	return ""
}

// Warn colors a warning for a terminal.
func Warn(line string) string { return styleYellow + line + styleReset }

// Dim colors a hint for a terminal.
func Dim(line string) string { return styleDim + line + styleReset }
