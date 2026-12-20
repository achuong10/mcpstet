package display

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

// maxKinds is how many kinds of hidden character to name for one place.
const maxKinds = 4

// charNames are the Unicode names of characters that hide or disguise text,
// so a reviewer can tell a zero-width space from a direction override.
var charNames = map[rune]string{
	0x0000:  "NULL",
	0x0007:  "BELL",
	0x0008:  "BACKSPACE",
	0x000b:  "LINE TABULATION",
	0x000c:  "FORM FEED",
	0x001b:  "ESCAPE",
	0x007f:  "DELETE",
	0x0085:  "NEXT LINE",
	0x009b:  "CONTROL SEQUENCE INTRODUCER",
	0x00a0:  "NO-BREAK SPACE",
	0x00ad:  "SOFT HYPHEN",
	0x034f:  "COMBINING GRAPHEME JOINER",
	0x061c:  "ARABIC LETTER MARK",
	0x115f:  "HANGUL CHOSEONG FILLER",
	0x1160:  "HANGUL JUNGSEONG FILLER",
	0x1680:  "OGHAM SPACE MARK",
	0x17b4:  "KHMER VOWEL INHERENT AQ",
	0x17b5:  "KHMER VOWEL INHERENT AA",
	0x180e:  "MONGOLIAN VOWEL SEPARATOR",
	0x2000:  "EN QUAD",
	0x2001:  "EM QUAD",
	0x2002:  "EN SPACE",
	0x2003:  "EM SPACE",
	0x2004:  "THREE-PER-EM SPACE",
	0x2005:  "FOUR-PER-EM SPACE",
	0x2006:  "SIX-PER-EM SPACE",
	0x2007:  "FIGURE SPACE",
	0x2008:  "PUNCTUATION SPACE",
	0x2009:  "THIN SPACE",
	0x200a:  "HAIR SPACE",
	0x200b:  "ZERO WIDTH SPACE",
	0x200c:  "ZERO WIDTH NON-JOINER",
	0x200d:  "ZERO WIDTH JOINER",
	0x200e:  "LEFT-TO-RIGHT MARK",
	0x200f:  "RIGHT-TO-LEFT MARK",
	0x2028:  "LINE SEPARATOR",
	0x2029:  "PARAGRAPH SEPARATOR",
	0x202a:  "LEFT-TO-RIGHT EMBEDDING",
	0x202b:  "RIGHT-TO-LEFT EMBEDDING",
	0x202c:  "POP DIRECTIONAL FORMATTING",
	0x202d:  "LEFT-TO-RIGHT OVERRIDE",
	0x202e:  "RIGHT-TO-LEFT OVERRIDE",
	0x202f:  "NARROW NO-BREAK SPACE",
	0x205f:  "MEDIUM MATHEMATICAL SPACE",
	0x2060:  "WORD JOINER",
	0x2061:  "FUNCTION APPLICATION",
	0x2062:  "INVISIBLE TIMES",
	0x2063:  "INVISIBLE SEPARATOR",
	0x2064:  "INVISIBLE PLUS",
	0x2066:  "LEFT-TO-RIGHT ISOLATE",
	0x2067:  "RIGHT-TO-LEFT ISOLATE",
	0x2068:  "FIRST STRONG ISOLATE",
	0x2069:  "POP DIRECTIONAL ISOLATE",
	0x2800:  "BRAILLE PATTERN BLANK",
	0x3000:  "IDEOGRAPHIC SPACE",
	0x3164:  "HANGUL FILLER",
	0xfeff:  "ZERO WIDTH NO-BREAK SPACE",
	0xffa0:  "HALFWIDTH HANGUL FILLER",
	0xfff9:  "INTERLINEAR ANNOTATION ANCHOR",
	0xfffa:  "INTERLINEAR ANNOTATION SEPARATOR",
	0xfffb:  "INTERLINEAR ANNOTATION TERMINATOR",
	0xe0001: "LANGUAGE TAG",
	0xe007f: "CANCEL TAG",
}

// CharName names a hidden character for a reviewer, with its code point:
// "ZERO WIDTH SPACE (U+200B)". Characters without a listed name get their
// kind instead.
func CharName(r rune) string {
	name, ok := charNames[r]
	switch {
	case ok:
	case r >= 0xfe00 && r <= 0xfe0f:
		name = "VARIATION SELECTOR-" + strconv.Itoa(int(r-0xfe00+1))
	case r >= 0xe0100 && r <= 0xe01ef:
		name = "VARIATION SELECTOR-" + strconv.Itoa(int(r-0xe0100+17))
	case r >= 0xe0020 && r <= 0xe007e:
		// Tag characters can spell out ASCII text that nobody sees.
		name = "TAG for " + Quote(string(r-0xe0000))
	case r >= 0x206a && r <= 0x206f:
		name = "deprecated format character"
	case unicode.Is(unicode.Cc, r):
		name = "control character"
	case unicode.Is(unicode.Co, r):
		name = "private-use character"
	case r >= 0xfdd0 && r <= 0xfdef || r&0xfffe == 0xfffe:
		name = "noncharacter"
	case unicode.Is(unicode.Cf, r):
		name = "format character"
	case unicode.In(r, unicode.Zs, unicode.Zl, unicode.Zp):
		name = "space character"
	case unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r):
		name = "invisible character"
	default:
		name = "unassigned character"
	}
	return fmt.Sprintf("%s (U+%04X)", name, r)
}

// hiddenKinds names the kinds of hidden character in texts, in the order they
// first appear, for example ": ZERO WIDTH SPACE (U+200B)". It returns "" when
// there are none.
func hiddenKinds(texts ...string) string {
	var kinds []rune
	seen := make(map[rune]bool)
	for _, s := range texts {
		for _, r := range s {
			if Hidden(r) && !isBlank(r) && !seen[r] {
				seen[r] = true
				kinds = append(kinds, r)
			}
		}
	}
	if len(kinds) == 0 {
		return ""
	}
	names := make([]string, 0, maxKinds+1)
	for _, r := range kinds[:min(len(kinds), maxKinds)] {
		names = append(names, CharName(r))
	}
	if more := len(kinds) - maxKinds; more > 0 {
		names = append(names, plural(more, "more kind"))
	}
	return ": " + strings.Join(names, ", ")
}
