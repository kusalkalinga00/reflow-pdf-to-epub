package idm

import (
	"regexp"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// sectionNumber matches one leading section number and the whitespace after
// it: "2.2 ", "3.6.1. ", and appendix numbers such as "A.2 ". It requires
// whitespace so that "1984", "3D Printing" and a bare "2.2" are not treated
// as numbers, and a letter only counts when a dotted number follows it, so
// "A Tale" keeps its article.
var sectionNumber = regexp.MustCompile(`^` + sectionNumberGrammar + `\s+`)

// bareSectionNumber is a section number standing alone: the number piece of a
// heading whose title was extracted as a separate block.
var bareSectionNumber = regexp.MustCompile(`^` + sectionNumberGrammar + `$`)

// sectionNumberGrammar is the shared shape of a section number: "2", "2.2",
// "3.6.1.", "A.2". A letter needs a dotted number after it.
const sectionNumberGrammar = `(\d+|[A-Za-z]\.\d+)(\.\d+)*\.?`

// IsSectionNumber reports whether s, trimmed, is only a section number, such as
// "2.2", "3.6.1." or "A.2".
func IsSectionNumber(s string) bool {
	return bareSectionNumber.MatchString(strings.TrimSpace(s))
}

// NormalizeTitle lowercases, applies NFC, folds the Unicode dashes (em dash,
// en dash, minus sign, hyphen and non-breaking hyphen) to a space and
// collapses whitespace runs to one space, trimmed.
func NormalizeTitle(s string) string {
	s = strings.ToLower(norm.NFC.String(s))
	s = strings.Map(func(r rune) rune {
		switch r {
		case '\u2014', '\u2013', '\u2212', '\u2010', '\u2011':
			return ' '
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

// StripSectionNumber removes one leading section number ("2.2 Tokenizing
// text" -> "Tokenizing text", "3.6.1. Foo" -> "Foo", "A.2 Understanding
// tensors" -> "Understanding tensors"). "1984", "3D Printing", "A Tale" and
// "2.2" alone are returned unchanged.
func StripSectionNumber(s string) string {
	loc := sectionNumber.FindStringIndex(s)
	if loc == nil {
		return s
	}
	return s[loc[1]:]
}

// TitleMatches reports NormalizeTitle equality of text and title, comparing
// with and without StripSectionNumber applied to either side. Empty text or
// title never matches, and differently numbered sections do not match.
func TitleMatches(text, title string) bool {
	a, b := NormalizeTitle(text), NormalizeTitle(title)
	if a == "" || b == "" {
		return false
	}
	return a == b || StripSectionNumber(a) == b || a == StripSectionNumber(b)
}

// InHeadingWindow reports whether a line whose top edge is y1 (PDF user space,
// bottom-origin) can be the printed heading the entry points at:
// entry.Y-18 <= y1 <= entry.Y+3. Entries with Y <= 0 have no position: return
// false (callers fall back to text-only matching on that page).
func InHeadingWindow(entry OutlineEntry, y1 float64) bool {
	if entry.Y <= 0 {
		return false
	}
	return y1 >= entry.Y-18 && y1 <= entry.Y+3
}
