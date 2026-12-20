// Package normalize cleans up the text extraction produces.
//
// PDF text arrives with the artefacts of typesetting: ligature glyphs, soft
// hyphens, non-breaking spaces, and words broken across lines. None of it is
// visible on the page, but all of it reaches the reader in a reflowed book,
// where search and selection make it obvious.
package normalize

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

// Apply returns a copy of doc with every block's text normalized.
func Apply(doc idm.Document) idm.Document {
	blocks := make([]idm.Block, len(doc.Blocks))
	out := doc.WithBlocks(blocks)

	for i, b := range doc.Blocks {
		blocks[i] = b
		verbatim := b.Kind == idm.KindCode || b.Mono
		if verbatim {
			blocks[i].Text = verbatimText(b.Text)
		} else {
			blocks[i].Text = Text(b.Text)
		}

		if b.Kind == idm.KindCode {
			// Code blocks must not carry spans; drop any that arrived rather
			// than leave the normalized document failing validation.
			blocks[i].Spans = nil
			continue
		}

		if len(b.Spans) == 0 {
			continue
		}

		// Spans must still concatenate to Text, and they carry their own
		// boundary spaces: "an " + "efficient" is one split, not a space the
		// spans may omit. Runs are normalized with those spaces preserved, and
		// if the result no longer matches the block text, the text wins and
		// styling is dropped rather than producing a block that fails
		// validation.
		spans := make([]idm.Span, len(b.Spans))
		var joined strings.Builder
		for j, s := range b.Spans {
			spans[j] = s
			if verbatim {
				spans[j].Text = verbatimText(s.Text)
			} else {
				spans[j].Text = spanText(s.Text)
			}
			joined.WriteString(spans[j].Text)
		}
		if joined.String() != blocks[i].Text {
			// The runs cannot reconstruct the normalized text, so styling is
			// dropped rather than kept inconsistent with the text.
			blocks[i].Spans = nil
			continue
		}
		blocks[i].Spans = spans
	}

	return out
}

var ligatures = strings.NewReplacer(
	"\ufb00", "ff",
	"\ufb01", "fi",
	"\ufb02", "fl",
	"\ufb03", "ffi",
	"\ufb04", "ffl",
	"\ufb05", "st",
	"\ufb06", "st",
)

// invisible characters that carry no meaning in extracted text.
var invisible = strings.NewReplacer(
	"\u00ad", "", // soft hyphen: a break opportunity, not a character
	"\u200b", "", // zero-width space
	"\ufeff", "", // byte-order mark that leaked into the text layer
)

// Text normalizes one block of text. It is idempotent.
func Text(s string) string {
	if s == "" {
		return ""
	}

	s = cleanChars(s)
	s = collapseSpaces(s)
	s = collapseSpacedCaps(s)

	return s
}

// cleanChars applies the character-level repairs shared by prose and verbatim
// text: encoding repair, ligatures, line-end hyphens, invisible characters,
// controls and Unicode composition.
func cleanChars(s string) string {
	s = strings.ToValidUTF8(s, "")
	s = ligatures.Replace(s)
	s = keepLineEndHyphen(s)
	s = invisible.Replace(s)
	s = stripControl(s)
	s = norm.NFC.String(s)
	return s
}

// keepLineEndHyphen turns a trailing soft hyphen or PDFium's line-end hyphen
// control code into an ASCII hyphen so paragraph joining can see the break.
// Trailing whitespace is ignored because extraction sometimes pads a line, but
// mid-text occurrences are left for invisible and stripControl to remove.
func keepLineEndHyphen(s string) string {
	trimmed := strings.TrimRightFunc(s, isSpace)
	if trimmed == "" {
		return s
	}

	r, size := utf8.DecodeLastRuneInString(trimmed)
	if r != '\u0002' && r != '\u00ad' {
		return s
	}
	return trimmed[:len(trimmed)-size] + "-" + s[len(trimmed):]
}

// verbatimText normalizes code and monospace blocks line by line. Whitespace
// is significant there: leading indentation and interior runs of spaces are
// column alignment, so only character-level cleanup is applied and line breaks
// and spaced capitals are left alone.
func verbatimText(s string) string {
	if s == "" {
		return ""
	}
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i] = cleanChars(line)
	}
	return strings.Join(lines, "\n")
}

// stripControl removes control characters.
//
// PDFs whose fonts declare no usable encoding occasionally map punctuation to
// a control code: a hyphen becomes U+0002 in extraction. No book contains C0
// or C1 control characters, so removing them is always safe.
func stripControl(s string) string {
	if !strings.ContainsFunc(s, isControl) {
		return s
	}

	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if !isControl(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func isControl(r rune) bool {
	switch r {
	case '\t', '\n', '\r':
		return false
	}
	return r < 0x20 || (r >= 0x7f && r <= 0x9f)
}

// spanText normalizes a styled run, keeping one space at either edge so the
// runs still reproduce the block's spacing when concatenated.
//
// Extraction produces one run per word and the block text joins them with
// single spaces, so a run whose normalization does not change its inner or
// edge whitespace can be left exactly as it is. Anything else falls back to
// the block text and the styling is dropped rather than producing a block
// that fails validation.
func spanText(s string) string {
	if s == "" {
		return ""
	}

	leading := spaceAtStart(s)
	trailing := spaceAtEnd(s)
	core := Text(s)

	switch {
	case core == "":
		return " "
	case leading && trailing:
		return " " + core + " "
	case leading:
		return " " + core
	case trailing:
		return core + " "
	default:
		return core
	}
}

func spaceAtStart(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return isSpace(r)
}

func spaceAtEnd(s string) bool {
	r, _ := utf8.DecodeLastRuneInString(s)
	return isSpace(r)
}

// collapseSpaces turns every kind of typographic space into a single space and
// trims the result.
func collapseSpaces(s string) string {
	if !strings.ContainsFunc(s, isSpace) {
		return s
	}
	return strings.Join(strings.Fields(s), " ")
}

func isSpace(r rune) bool {
	switch r {
	case '\u00a0', // no-break space
		'\u2007', // figure space
		'\u202f', // narrow no-break space
		'\u2002', '\u2003', '\u2004', '\u2005',
		'\u2006', '\u2008', '\u2009', '\u200a',
		'\u3000': // ideographic space
		return true
	}
	return unicode.IsSpace(r)
}

// collapseSpacedCaps turns "C O N T E N T S" into "CONTENTS". Designers space
// out headings, and the extraction faithfully reports every letter as its own
// word.
func collapseSpacedCaps(s string) string {
	fields := strings.Fields(s)
	if len(fields) < 4 {
		return s
	}

	for _, f := range fields {
		if utf8.RuneCountInString(f) != 1 {
			return s
		}
		r, _ := utf8.DecodeRuneInString(f)
		if !unicode.IsUpper(r) && !unicode.IsPunct(r) {
			return s
		}
	}

	return strings.Join(fields, "")
}

// JoinLines joins two lines of the same paragraph, undoing the hyphenation and
// punctuation breaks that the line wrap introduced.
func JoinLines(a, b string) string {
	a = strings.TrimRight(a, " \t")
	b = strings.TrimLeft(b, " \t")

	if a == "" {
		return b
	}
	if b == "" {
		return a
	}

	last, _ := utf8.DecodeLastRuneInString(a)
	first, _ := utf8.DecodeRuneInString(b)

	switch {
	case isHyphen(last) && unicode.IsLower(first) && hyphenInsideWord(a):
		// "exam-" + "ple" is one word.
		return a[:len(a)-len(string(last))] + b

	case isHyphen(last) && !hyphenInsideWord(a):
		// "Jun 2026 -" + "Present" is a separator dash, not a broken word:
		// the space before the hyphen gives it away, and dropping it glues
		// two words that belong apart.
		return a + " " + b

	case isHyphen(last):
		// "Anglo-" + "Saxon" keeps its hyphen but loses the line break.
		return a + b

	case last == '\u2014' || last == '\u2013':
		// An em or en dash already separates the words.
		return a + b

	case strings.ContainsRune(",.;:!?)]}»”’", first):
		return a + b
	}

	return a + " " + b
}

// hyphenInsideWord reports whether the line's final hyphen follows a letter,
// which is what a word break looks like. "Anglo-" and "exam-" do; "2026 -" and
// a standalone "-" do not.
func hyphenInsideWord(s string) bool {
	runes := []rune(strings.TrimRight(s, " \t"))
	if len(runes) < 2 {
		return false
	}
	return unicode.IsLetter(runes[len(runes)-2]) || unicode.IsDigit(runes[len(runes)-2])
}

func isHyphen(r rune) bool {
	return r == '-' || r == '\u2010' || r == '\u2011'
}
