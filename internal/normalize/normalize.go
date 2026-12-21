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
	blocks := make([]idm.Block, 0, len(doc.Blocks))

	for _, b := range doc.Blocks {
		verbatim := b.Kind == idm.KindCode || b.Mono
		if verbatim {
			b.Text = verbatimText(b.Text)
		} else {
			b.Text = Text(b.Text)
		}

		if b.Kind == idm.KindCode {
			// Code blocks are verbatim, but validation still forbids a
			// trailing newline, whitespace-only text and spans.
			b.Text = strings.TrimRight(b.Text, "\r\n")
			if strings.TrimSpace(b.Text) == "" {
				continue
			}
			b.Spans = nil
			blocks = append(blocks, b)
			continue
		}

		if len(b.Spans) == 0 {
			blocks = append(blocks, b)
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
		if joined.String() != b.Text {
			// The runs cannot reconstruct the normalized text, so styling is
			// dropped rather than kept inconsistent with the text.
			b.Spans = nil
		} else {
			b.Spans = spans
		}
		blocks = append(blocks, b)
	}

	return doc.WithBlocks(blocks)
}

// HyphenEvidence counts how a document spells words mid-line, so a line-end
// hyphen can be judged against the line it actually joins.
type HyphenEvidence struct {
	hyphenated map[string]int
	plain      map[string]int
}

// CollectHyphenEvidence counts mid-line hyphenated words ("self-attention") and
// plain words over the prose blocks (not Mono, not KindCode); line-final tokens
// are ignored, and the first token of a block after a line-end hyphen is skipped
// because it continues a broken word rather than starting a new one.
func CollectHyphenEvidence(blocks []idm.Block) *HyphenEvidence {
	ev := &HyphenEvidence{
		hyphenated: make(map[string]int),
		plain:      make(map[string]int),
	}

	prevEndedHyphen := false
	for _, b := range blocks {
		if b.Kind == idm.KindCode || b.Mono {
			prevEndedHyphen = false
			continue
		}
		for i, line := range strings.Split(b.Text, "\n") {
			toks := lineTokens(line)
			if i == 0 && prevEndedHyphen && len(toks) > 0 {
				toks = toks[1:]
			}
			for _, tok := range toks {
				low := strings.ToLower(normalizeHyphens(tok))
				if strings.Contains(low, "-") {
					ev.hyphenated[low]++
				} else {
					ev.plain[low]++
				}
			}
		}
		prevEndedHyphen = endsWithLineEndHyphen(b.Text)
	}

	return ev
}

func lineTokens(line string) []string {
	var tokens []string
	for _, field := range strings.Fields(Text(line)) {
		tokens = append(tokens, scanWordTokens(field)...)
	}
	if len(tokens) > 0 {
		// The last token sits at the line end and may be a fragment, so only
		// words that appear mid-line count as evidence.
		tokens = tokens[:len(tokens)-1]
	}
	return tokens
}

func endsWithLineEndHyphen(s string) bool {
	trimmed := strings.TrimRightFunc(s, isSpace)
	if trimmed == "" {
		return false
	}
	r, _ := utf8.DecodeLastRuneInString(trimmed)
	return isHyphen(r) || r == '\u0002' || r == '\u00ad'
}

// JoinLines is normalize.JoinLines with one change: when a ends in a hyphen after a word
// fragment F and b starts with word W (lowercase or caseless), it keeps the hyphen ("F-W")
// when the document says so, else joins "FW". A nil receiver behaves exactly like JoinLines.
func (e *HyphenEvidence) JoinLines(a, b string) string {
	if e == nil {
		return JoinLines(a, b)
	}

	a = strings.TrimRight(a, " \t")
	b = strings.TrimLeft(b, " \t")
	if a == "" || b == "" {
		return JoinLines(a, b)
	}

	last, size := utf8.DecodeLastRuneInString(a)
	first, _ := utf8.DecodeRuneInString(b)
	if !isHyphen(last) || !continuesWord(first) || !hyphenInsideWord(a) {
		return JoinLines(a, b)
	}

	fragment := trailingFragment(a[:len(a)-size])
	word := leadingWord(b)
	if fragment != "" && word != "" && e.keepsHyphen(fragment, word) {
		return a + b
	}
	return a[:len(a)-size] + b
}

func (e *HyphenEvidence) keepsHyphen(fragment, word string) bool {
	f := strings.ToLower(normalizeHyphens(fragment))
	w := strings.ToLower(normalizeHyphens(word))
	return e.hyphenated[f+"-"+w] > e.plain[f+w]
}

func scanWordTokens(field string) []string {
	var tokens []string
	var buf []rune
	flush := func() {
		if len(buf) == 0 {
			return
		}
		tok := strings.TrimFunc(string(buf), isHyphen)
		if tok != "" && strings.ContainsFunc(tok, unicode.IsLetter) {
			tokens = append(tokens, tok)
		}
		buf = buf[:0]
	}
	for _, r := range field {
		if isTokenRune(r) {
			buf = append(buf, r)
		} else {
			flush()
		}
	}
	flush()
	return tokens
}

func trailingFragment(s string) string {
	runes := []rune(s)
	i := len(runes)
	for i > 0 && isTokenRune(runes[i-1]) {
		i--
	}
	tok := strings.TrimFunc(string(runes[i:]), isHyphen)
	if tok == "" || !strings.ContainsFunc(tok, unicode.IsLetter) {
		return ""
	}
	return tok
}

func leadingWord(s string) string {
	runes := []rune(s)
	i := 0
	for i < len(runes) && isTokenRune(runes[i]) {
		i++
	}
	tok := strings.TrimFunc(string(runes[:i]), isHyphen)
	if tok == "" || !strings.ContainsFunc(tok, unicode.IsLetter) {
		return ""
	}
	return tok
}

func isTokenRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) || r == '_' || isHyphen(r)
}

func normalizeHyphens(s string) string {
	return strings.Map(func(r rune) rune {
		if isHyphen(r) {
			return '-'
		}
		return r
	}, s)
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

// symbolPUA maps the Private Use Area code points producers emit for glyphs
// set in the Adobe Symbol face back to the Unicode characters they stand for.
// It follows the standard Symbol encoding, including the variant Greek forms
// (theta symbol, final sigma, phi symbol and pi symbol). Anything else in the
// Private Use Area is left alone: it may be a legitimate icon or a producer's
// private glyph.
var symbolPUA = map[rune]rune{
	// Uppercase Greek, Symbol codes 0x41..0x5A.
	'\uf041': '\u0391', // Α Alpha
	'\uf042': '\u0392', // Β Beta
	'\uf043': '\u03a7', // Χ Chi
	'\uf044': '\u0394', // Δ Delta
	'\uf045': '\u0395', // Ε Epsilon
	'\uf046': '\u03a6', // Φ Phi
	'\uf047': '\u0393', // Γ Gamma
	'\uf048': '\u0397', // Η Eta
	'\uf049': '\u0399', // Ι Iota
	'\uf04a': '\u03d1', // ϑ theta symbol
	'\uf04b': '\u039a', // Κ Kappa
	'\uf04c': '\u039b', // Λ Lambda
	'\uf04d': '\u039c', // Μ Mu
	'\uf04e': '\u039d', // Ν Nu
	'\uf04f': '\u039f', // Ο Omicron
	'\uf050': '\u03a0', // Π Pi
	'\uf051': '\u0398', // Θ Theta
	'\uf052': '\u03a1', // Ρ Rho
	'\uf053': '\u03a3', // Σ Sigma
	'\uf054': '\u03a4', // Τ Tau
	'\uf055': '\u03a5', // Υ Upsilon
	'\uf056': '\u03c2', // ς final sigma
	'\uf057': '\u03a9', // Ω Omega
	'\uf058': '\u039e', // Ξ Xi
	'\uf059': '\u03a8', // Ψ Psi
	'\uf05a': '\u0396', // Ζ Zeta

	// Lowercase Greek, Symbol codes 0x61..0x7A.
	'\uf061': '\u03b1', // α alpha
	'\uf062': '\u03b2', // β beta
	'\uf063': '\u03c7', // χ chi
	'\uf064': '\u03b4', // δ delta
	'\uf065': '\u03b5', // ε epsilon
	'\uf066': '\u03c6', // φ phi
	'\uf067': '\u03b3', // γ gamma
	'\uf068': '\u03b7', // η eta
	'\uf069': '\u03b9', // ι iota
	'\uf06a': '\u03d5', // ϕ phi symbol
	'\uf06b': '\u03ba', // κ kappa
	'\uf06c': '\u03bb', // λ lambda
	'\uf06d': '\u03bc', // μ mu
	'\uf06e': '\u03bd', // ν nu
	'\uf06f': '\u03bf', // ο omicron
	'\uf070': '\u03c0', // π pi
	'\uf071': '\u03b8', // θ theta
	'\uf072': '\u03c1', // ρ rho
	'\uf073': '\u03c3', // σ sigma
	'\uf074': '\u03c4', // τ tau
	'\uf075': '\u03c5', // υ upsilon
	'\uf076': '\u03d6', // ϖ pi symbol
	'\uf077': '\u03c9', // ω omega
	'\uf078': '\u03be', // ξ xi
	'\uf079': '\u03c8', // ψ psi
	'\uf07a': '\u03b6', // ζ zeta

	// Symbols and operators.
	'\uf0a1': '\u2022', // • bullet
	'\uf0a3': '\u2264', // ≤ less-than or equal to
	'\uf0a5': '\u221e', // ∞ infinity
	'\uf0b1': '\u00b1', // ± plus-minus sign
	'\uf0b3': '\u2265', // ≥ greater-than or equal to
	'\uf0b4': '\u00d7', // × multiplication sign
	'\uf0b9': '\u2260', // ≠ not equal to
	'\uf0d6': '\u221a', // √ square root
	'\uf0e5': '\u2211', // ∑ n-ary summation
}

// mapSymbolPUA replaces the known Adobe Symbol Private Use Area code points
// with their Unicode characters. Other code points pass through unchanged.
func mapSymbolPUA(s string) string {
	if !strings.ContainsFunc(s, func(r rune) bool {
		_, ok := symbolPUA[r]
		return ok
	}) {
		return s
	}
	return strings.Map(func(r rune) rune {
		if mapped, ok := symbolPUA[r]; ok {
			return mapped
		}
		return r
	}, s)
}

// Text normalizes one block of text. It is idempotent.
func Text(s string) string {
	if s == "" {
		return ""
	}

	s = cleanChars(s)
	s = mapSymbolPUA(s)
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
	core := s
	suffix := ""
	if strings.HasSuffix(core, "-") {
		suffix = "-"
		core = strings.TrimSuffix(core, "-")
	}
	fields := strings.Fields(core)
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

	return strings.Join(fields, "") + suffix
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
	case isHyphen(last) && continuesWord(first) && hyphenInsideWord(a):
		// "exam-" + "ple" is one word.
		return a[:len(a)-len(string(last))] + b

	case isHyphen(last) && !hyphenInsideWord(a):
		// "Jun 2026 -" + "Present" is a separator dash, not a broken word:
		// the space before the hyphen gives it away, and dropping it glues
		// two words that belong apart.
		return a + " " + b

	case isHyphen(last) && opensAfterHyphen(first):
		// "instruction-" + "### Response" is a marker or opening bracket,
		// not a broken word; keep the hyphen and separate the next token.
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

func continuesWord(r rune) bool {
	return unicode.IsLower(r) ||
		(unicode.IsLetter(r) && !unicode.IsUpper(r) && !unicode.IsLower(r))
}

// opensAfterHyphen reports whether r begins a list marker, opening bracket or
// symbol that should be separated from a preceding hyphen. Closing punctuation
// and dashes keep the existing no-space join ("Yes-" + "-quite" -> "Yes--quite").
func opensAfterHyphen(r rune) bool {
	if strings.ContainsRune("#*\u00a7\u2022\u25e6\u25aa\u25ad", r) {
		return true
	}
	return unicode.Is(unicode.Ps, r) || unicode.Is(unicode.Pi, r) || unicode.IsSymbol(r)
}

// hyphenInsideWord reports whether the line's final hyphen follows a letter,
// digit or combining mark, which is what a word break looks like. "Anglo-" and
// "exam-" do; "2026 -" and a standalone "-" do not.
func hyphenInsideWord(s string) bool {
	runes := []rune(strings.TrimRight(s, " \t"))
	if len(runes) < 2 {
		return false
	}
	prev := runes[len(runes)-2]
	return unicode.IsLetter(prev) || unicode.IsDigit(prev) || unicode.IsMark(prev)
}

func isHyphen(r rune) bool {
	return r == '-' || r == '\u2010' || r == '\u2011'
}
