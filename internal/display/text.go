// Package display turns untrusted tool data into output a reviewer can rely on:
// hidden characters are always visible and padding cannot push text off screen.
package display

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// maxBlankRun is the longest run of spaces and line breaks shown as is.
const maxBlankRun = 20

// Hidden reports whether a character is invisible or could change how the text
// around it looks: controls, direction overrides, zero-width characters,
// Unicode tags, variation selectors and blank letters.
func Hidden(r rune) bool {
	return !strconv.IsPrint(r) || r == 0x2800 ||
		unicode.In(r, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector)
}

// CountHidden counts hidden characters, leaving out ordinary spacing.
func CountHidden(s string) int {
	n := 0
	for _, r := range s {
		if Hidden(r) && !isBlank(r) {
			n++
		}
	}
	return n
}

// escapeJSON makes hidden characters visible in valid JSON text as \uXXXX. The
// parsed value does not change. Raw spacing can only sit between values there,
// so it is kept. For text that can end up in a CI log, it also escapes the [
// of every ##[, which can only sit inside a string.
func escapeJSON(data []byte, forLogs bool) []byte {
	var out bytes.Buffer
	out.Grow(len(data))
	text := string(data) // once, since a copy for each character takes too long
	for i, r := range text {
		switch {
		case forLogs && startsCommand(text[:i], r):
			out.WriteString(`\u005b`)
		case isBlank(r) || !Hidden(r):
			out.WriteRune(r)
		default:
			for _, unit := range utf16.Encode([]rune{r}) {
				fmt.Fprintf(&out, `\u%04x`, unit)
			}
		}
	}
	return out.Bytes()
}

// startsCommand reports whether r after text would form ##[. GitHub Actions
// runs "##[command]" wherever it appears in a line of a log, unlike "::",
// which it runs only at the start of a line.
func startsCommand(text string, r rune) bool {
	return r == '[' && strings.HasSuffix(text, "##")
}

// Quote returns s in double quotes on one line with hidden characters as
// \u{...}. A literal backslash is doubled, so text cannot imitate an escape.
// The [ of ##[ is escaped too, so a CI log cannot read it as a command.
func Quote(s string) string {
	return `"` + escape(s, true) + `"`
}

// Line makes a message safe to print on one line, without quotes.
func Line(s string) string {
	return escape(s, false)
}

func escape(s string, quoted bool) string {
	var out strings.Builder
	for i, r := range s {
		out.WriteString(escapeRune(s[:i], r, quoted))
	}
	return out.String()
}

// escapeRune returns r as it is shown after the text before.
func escapeRune(before string, r rune, quoted bool) string {
	switch {
	case quoted && (r == '"' || r == '\\'):
		return `\` + string(r)
	case startsCommand(before, r):
		return `\u{5b}`
	case r == '\n':
		return `\n`
	case r == '\r':
		return `\r`
	case r == '\t':
		return `\t`
	case Hidden(r):
		return escapeCode(r)
	}
	return string(r)
}

func escapeCode(r rune) string { return fmt.Sprintf(`\u{%x}`, r) }

// quoteLines quotes s for review. Text breaks after each line break, long
// lines wrap, and long blank runs become a count outside the quotes. A quoted
// piece that does not end in \n continues on the next line. limit is the longest
// piece in characters, or 0 for no limit.
func quoteLines(s string, limit int) []string {
	var lines []string
	for part := range splitBlankRuns(s) {
		if label := blankLabel(part); label != "" {
			lines = append(lines, label)
			continue
		}
		for line := range strings.SplitAfterSeq(part, "\n") {
			for _, piece := range wrap(line, limit) {
				if piece != "" {
					lines = append(lines, Quote(piece))
				}
			}
		}
	}
	if lines == nil {
		return []string{`""`}
	}
	return lines
}

// wrapRunes is the longest piece of text on one line of a review, so lines
// fit a terminal instead of wrapping past their indentation.
const wrapRunes = 80

// wrap splits a line into pieces of at most limit characters, not
// counting a final line break. It breaks after a blank when there is one in
// the last quarter of a piece.
func wrap(line string, limit int) []string {
	text, end := strings.CutSuffix(line, "\n")
	if limit == 0 || utf8.RuneCountInString(text) <= limit {
		return []string{line}
	}
	runes := []rune(text)
	var pieces []string
	for len(runes) > limit {
		cut := limit
		for i := limit; i > limit*3/4; i-- {
			if isBlank(runes[i-1]) {
				cut = i
				break
			}
		}
		pieces = append(pieces, string(runes[:cut]))
		runes = runes[cut:]
	}
	last := string(runes)
	if end {
		last += "\n"
	}
	return append(pieces, last)
}

// splitBlankRuns separates blank runs that are too long to show from the rest.
func splitBlankRuns(s string) func(yield func(string) bool) {
	return func(yield func(string) bool) {
		start := 0
		for i := 0; i < len(s); {
			end := i
			for end < len(s) && isBlank(rune(s[end])) {
				end++
			}
			if end-i > maxBlankRun {
				if start < i && !yield(s[start:i]) || !yield(s[i:end]) {
					return
				}
				start = end
			}
			i = max(end, i+1)
		}
		if start < len(s) {
			yield(s[start:])
		}
	}
}

// blankLabel describes a long blank run, or returns "" for anything else.
func blankLabel(s string) string {
	if len(s) <= maxBlankRun || strings.Trim(s, " \t\r\n") != "" {
		return ""
	}
	switch {
	case strings.Trim(s, " ") == "":
		return fmt.Sprintf("[%d spaces]", len(s))
	case strings.Trim(s, "\r\n") == "":
		// A line ends with CRLF, LF or CR.
		breaks := strings.Count(s, "\n") + strings.Count(s, "\r") - strings.Count(s, "\r\n")
		return fmt.Sprintf("[%d line breaks]", breaks)
	}
	return fmt.Sprintf("[%d blank characters]", len(s))
}

func isBlank(r rune) bool {
	return r == ' ' || r == '\t' || r == '\n' || r == '\r'
}
