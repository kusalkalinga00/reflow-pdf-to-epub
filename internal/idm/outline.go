package idm

import (
	"regexp"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// sectionNumber matches one leading section number and the whitespace after
// it: "2.2 ", "3.6.1. ". It requires whitespace so that "1984", "3D Printing"
// and a bare "2.2" are not treated as numbers.
var sectionNumber = regexp.MustCompile(`^\d+(\.\d+)*\.?\s+`)

// NormalizeTitle lowercases, applies NFC and collapses whitespace runs to one
// space, trimmed.
func NormalizeTitle(s string) string {
	s = strings.ToLower(norm.NFC.String(s))
	return strings.Join(strings.Fields(s), " ")
}

// StripSectionNumber removes one leading section number matching
// ^\d+(\.\d+)*\.?\s+ ("2.2 Tokenizing text" -> "Tokenizing text",
// "3.6.1. Foo" -> "Foo"). "1984", "3D Printing", "2.2" alone are returned
// unchanged.
func StripSectionNumber(s string) string {
	loc := sectionNumber.FindStringIndex(s)
	if loc == nil {
		return s
	}
	return s[loc[1]:]
}

// TitleMatches reports NormalizeTitle equality of text and title, comparing
// with and without StripSectionNumber applied to either side.
func TitleMatches(text, title string) bool {
	a, b := NormalizeTitle(text), NormalizeTitle(title)
	if a == b {
		return true
	}
	strippedA, strippedB := NormalizeTitle(StripSectionNumber(text)), NormalizeTitle(StripSectionNumber(title))
	return a == strippedB || strippedA == b || strippedA == strippedB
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
