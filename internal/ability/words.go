package ability

import (
	"encoding/json/jsontext"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/alx-chuong/mcpstet/internal/words"
)

const (
	// MaxNew is how many new words a summary shows. With more, it gives their
	// number.
	MaxNew = 25
	// longWord is how many characters count as one word if no blank is between
	// them.
	longWord = 30
	// minJudged is how many new words it takes to tell their language, and
	// maxJudged how many of them are looked at.
	minJudged = 12
	maxJudged = 400
)

// ChangedText is one text with the words that are new in it and those that
// went. All of it is untrusted.
type ChangedText struct {
	// Path is where the text is, or "" if only its tool is known.
	Path jsontext.Pointer
	// Before is "" for a text that was added as a whole, and After for one that
	// went as a whole.
	Before, After string
	// Edits are the stretches that differ, in order.
	Edits []words.Edit
}

// noBlanks are scripts that are written without blanks between words.
var noBlanks = []*unicode.RangeTable{unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar}

// Words counts the words of s. A letter of a script without blanks is a word,
// and so are every longWord characters that have no blank between them. So a
// text cannot be long and have few words.
func Words(s string) int {
	n, run := 0, 0
	for _, r := range s {
		switch {
		case isBlank(r):
			run = 0
		case alone(r):
			n++
			run = 0
		default:
			if run%longWord == 0 {
				n++
			}
			run++
		}
	}
	return n
}

// alone reports whether r is a letter of a script without blanks.
func alone(r rune) bool {
	return r >= 0x0e00 && unicode.In(r, noBlanks...) // Thai is the first of them
}

// deleting are the starts of a part of a name that say that a tool deletes, and
// deleted are the parts that say what was deleted, which is not what it does.
var (
	deleting = strings.Fields(`delete deleting deletion remove removing removal destroy purge purging
		erase erasing erasure wipe wiping truncate truncating truncation`)
	deleted = strings.Fields("deleted removed destroyed purged erased wiped truncated")
)

// NamedForDeleting reports whether the name of a tool says that it deletes:
// a part of it starts with a word like "delete", or its first part is "drop".
// A part is what stands between marks such as "_", or starts with a capital
// letter. A name is a guess, so this never freezes a tool.
func NamedForDeleting(name string) bool {
	for i, part := range parts(name) {
		if i == 0 && part == "drop" {
			return true
		}
		if slices.Contains(deleted, part) {
			continue
		}
		if slices.ContainsFunc(deleting, func(word string) bool { return strings.HasPrefix(part, word) }) {
			return true
		}
	}
	return false
}

// parts splits a name such as "deleteFile" or "files.delete_all" into its
// words, in small letters.
func parts(name string) []string {
	var out []string
	start := 0
	letters := []rune(name)
	cut := func(end int) {
		if end > start {
			out = append(out, strings.ToLower(string(letters[start:end])))
		}
		start = end
	}
	for i, r := range letters {
		switch {
		case !unicode.IsLetter(r):
			cut(i)
			start = i + 1
		case i > start && unicode.IsUpper(r) && (unicode.IsLower(letters[i-1]) || i+1 < len(letters) && unicode.IsLower(letters[i+1])):
			// "deleteFile", and the last capital letter of "HTTPDelete".
			cut(i)
		}
	}
	cut(len(letters))
	return out
}

// english are common English words, and other are common words of Spanish,
// Portuguese, French, German, Italian, Dutch, Polish, Turkish, Indonesian,
// Swedish and Romanian that English text does not use between two blanks.
var (
	english = set(`the of and to is that it for with this by from are not can will when which
		its has have only any each must should into than then also your their they was were been more other may
		whether does these those there what how where all but if be at use used using returns return you`)
	other = set(`de la el los las del que para por con una uno un en se su al lo como más son sus también este esta
		da dos das em um uma não ao pelo pela são com mais na nos nas ou seu sua
		le les des du et est pour dans sur avec une au aux ce cette qui ne pas sont vous votre
		der die das und ist nicht mit ein eine den dem von zu auf für werden wird sich im auch oder bei nach wenn
		il di che non gli della dei delle nel alla sono più anche si
		het een van voor niet zijn op te met dat deze naar ook wordt bij
		nie się jest dla lub przez oraz jako bir bu için ile olarak ve
		dan yang untuk dengan dari ini pada atau tidak
		och att som är med det på av ikke og er sunt cu pentru din sau`)
)

func set(words string) map[string]bool {
	out := map[string]bool{}
	for word := range strings.FieldsSeq(words) {
		out[word] = true
	}
	return out
}

// NotEnglish reports whether a text of minJudged words or more is in another
// language. It is, if at least half of its words are in letters that are not
// Latin ones, or if it has 3 or more common words of another language and
// fewer common English ones. The risk rules know English only.
//
// It needs a sign of another language, because a list of terms has no common
// English words either. So it misses languages that it has no words of.
func NotEnglish(text string) bool {
	if Words(text) < minJudged {
		return false
	}
	// A word of another language counts where it stands alone, in small
	// letters or with one capital letter. "DE, FR" and "x.est" are not words.
	foreign := 0
	for field := range strings.FieldsFuncSeq(text, isBlank) {
		_, size := utf8.DecodeRuneInString(field)
		if rest := field[size:]; rest == strings.ToLower(rest) && other[strings.ToLower(field)] {
			foreign++
		}
	}
	all, strange, common := 0, 0, 0
	for word := range strings.FieldsFuncSeq(text, func(r rune) bool { return !unicode.IsLetter(r) }) {
		// A letter of a script without blanks is a word.
		for len(word) > 0 {
			first, size := utf8.DecodeRuneInString(word)
			if !unicode.In(first, noBlanks...) {
				size = len(word)
				if i := strings.IndexFunc(word, func(r rune) bool { return unicode.In(r, noBlanks...) }); i > 0 {
					size = i
				}
			}
			all++
			switch {
			case !unicode.Is(unicode.Latin, first):
				strange++
			case english[strings.ToLower(word[:size])]:
				common++
			}
			word = word[size:]
		}
	}
	return 2*strange >= all && all > 0 || foreign >= 3 && foreign > common
}

// sample gathers the first new words of a tool, to tell their language.
type sample struct {
	text  strings.Builder
	words int
}

func (s *sample) add(text string) {
	if s.words >= maxJudged {
		return
	}
	for word := range strings.FieldsFuncSeq(text, isBlank) {
		if s.words >= maxJudged {
			return
		}
		// A megabyte without a blank says no more about a language.
		word = word[:min(len(word), 4*longWord)]
		s.words += Words(word)
		s.text.WriteString(word)
		s.text.WriteByte(' ')
	}
}
