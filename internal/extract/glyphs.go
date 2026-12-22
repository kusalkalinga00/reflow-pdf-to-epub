package extract

import (
	"math"
	"sort"
	"strings"
	"unicode/utf16"

	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/responses"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

// fixedPitchFlag is bit 0 of the PDF font descriptor flags
// (PDF 1.7, section 5.7.1). Plenty of real code fonts leave it unset, which is
// why isMonoFont also recognises names.
const fixedPitchFlag = 0x1

// monoFontTokens are lower-case font-name fragments that identify a
// monospace face. CourierStd, for instance, is used for code in real books but
// does not set FixedPitch.
var monoFontTokens = []string{
	"courier",
	"mono",
	"consolas",
	"menlo",
	"monaco",
	"inconsolata",
	"sourcecodepro",
	"source code",
	"dejavusansmono",
	"liberationmono",
	"lucidaconsole",
	"fixedsys",
}

// charMetrics is the per-character glyph data the experimental PDFium API
// adds to the structured text characters. The slice returned by
// loadPageMetrics is aligned by index with the structured chars of the same
// page; nil means the page has no glyph metrics and extraction falls back to
// ink geometry alone.
type charMetrics struct {
	originX      float64
	originY      float64
	loose        idm.Rect
	renderedSize float64
	mono         bool
}

// textPageAPI is the subset of the PDFium interface the glyph-metrics loader
// needs. Keeping it narrow lets tests inject a failing experimental call
// without a real PDFium instance.
type textPageAPI interface {
	FPDFText_LoadPage(*requests.FPDFText_LoadPage) (*responses.FPDFText_LoadPage, error)
	FPDFText_CountChars(*requests.FPDFText_CountChars) (*responses.FPDFText_CountChars, error)
	FPDFText_GetCharOrigin(*requests.FPDFText_GetCharOrigin) (*responses.FPDFText_GetCharOrigin, error)
	FPDFText_GetLooseCharBox(*requests.FPDFText_GetLooseCharBox) (*responses.FPDFText_GetLooseCharBox, error)
	FPDFText_GetUnicode(*requests.FPDFText_GetUnicode) (*responses.FPDFText_GetUnicode, error)
	FPDFText_ClosePage(*requests.FPDFText_ClosePage) (*responses.FPDFText_ClosePage, error)
}

// loadPageMetrics collects per-character origin, loose box and font data.
//
// Any failure returns nil rather than an error: glyph metrics are an
// enhancement, so a build without the experimental PDFium bindings or a page
// whose char count disagrees with the structured text keeps the old ink
// geometry exactly. The only deliberate difference on that path is that a
// synthetic break before a real space glyph no longer drops spans.
func loadPageMetrics(api textPageAPI, page requests.Page, chars []*responses.GetPageTextStructuredChar) []charMetrics {
	if len(chars) == 0 {
		return nil
	}

	loaded, err := api.FPDFText_LoadPage(&requests.FPDFText_LoadPage{Page: page})
	if err != nil || loaded == nil || loaded.TextPage == "" {
		return nil
	}
	defer api.FPDFText_ClosePage(&requests.FPDFText_ClosePage{TextPage: loaded.TextPage})

	count, err := api.FPDFText_CountChars(&requests.FPDFText_CountChars{TextPage: loaded.TextPage})
	if err != nil || count == nil || count.Count != len(chars) {
		return nil
	}

	out := make([]charMetrics, count.Count)
	for i := range chars {
		origin, err := api.FPDFText_GetCharOrigin(&requests.FPDFText_GetCharOrigin{
			TextPage: loaded.TextPage,
			Index:    i,
		})
		if err != nil || origin == nil {
			return nil
		}
		loose, err := api.FPDFText_GetLooseCharBox(&requests.FPDFText_GetLooseCharBox{
			TextPage: loaded.TextPage,
			Index:    i,
		})
		if err != nil || loose == nil {
			return nil
		}

		m := charMetrics{
			originX: origin.X,
			originY: origin.Y,
			loose: idm.Rect{
				X0: float64(loose.Rect.Left),
				Y0: float64(loose.Rect.Bottom),
				X1: float64(loose.Rect.Right),
				Y1: float64(loose.Rect.Top),
			},
		}
		if chars[i] != nil {
			if fi := chars[i].FontInformation; fi != nil {
				m.renderedSize = fi.RenderedSize
				m.mono = isMonoFont(fi.Name, fi.Flags)
			}
		}
		out[i] = m
	}

	return out
}

// isMonoFont reports whether a font is monospace by name or by the FixedPitch
// descriptor flag. Names are matched case-insensitively because PDF font names
// vary in case between producers.
func isMonoFont(name string, flags int) bool {
	if flags&fixedPitchFlag != 0 {
		return true
	}
	lower := strings.ToLower(name)
	for _, token := range monoFontTokens {
		if strings.Contains(lower, token) {
			return true
		}
	}
	return false
}

// trustedEmSize returns the median rendered em size of a line's non-space
// characters, if it is plausible next to the line's measured cap height.
//
// PDF producers routinely draw 10pt text with a 1pt font and a scaling matrix,
// and a font's nominal size is not always its rendered em. The ink height
// gives an independent estimate, so a rendered size far outside the cap-height
// window is treated as unknown rather than trusted.
func trustedEmSize(samples []float64, capHeight float64) float64 {
	if capHeight <= 0 {
		return 0
	}
	em := medianPositive(samples)
	if em <= 0 {
		return 0
	}
	if em < 0.8*capHeight || em > 3.5*capHeight {
		return 0
	}
	return em
}

// medianPositive returns the median of the positive, finite samples. Non-positive
// values (a missing measurement) must not pull the median down.
func medianPositive(samples []float64) float64 {
	valid := make([]float64, 0, len(samples))
	for _, v := range samples {
		if v > 0 && !math.IsNaN(v) && !math.IsInf(v, 0) {
			valid = append(valid, v)
		}
	}
	return median(valid)
}

// median returns the middle value of the finite positive values in samples,
// averaging the two middle values for an even count. It returns 0 for an empty
// slice.
func median(samples []float64) float64 {
	if len(samples) == 0 {
		return 0
	}
	vals := make([]float64, len(samples))
	copy(vals, samples)
	sort.Float64s(vals)
	mid := len(vals) / 2
	if len(vals)%2 == 1 {
		return vals[mid]
	}
	return (vals[mid-1] + vals[mid]) / 2
}

// monoAdvance estimates the fixed character advance of a monospace line.
//
// Origin deltas give the true advance and ignore the glyph's ink shape; the
// loose box width is the next best signal; a typical monospace face is 0.6em,
// which is the last resort.
func monoAdvance(deltas, widths []float64, emSize float64) float64 {
	if adv := medianPositive(deltas); adv > 0 {
		return adv
	}
	if adv := medianPositive(widths); adv > 0 {
		return adv
	}
	if emSize > 0 {
		return 0.6 * emSize
	}
	return 0
}

// replacementText is the single rune go-pdfium's structured text produces for
// a UTF-16 code unit it cannot encode by itself, including both halves of a
// surrogate pair above the BMP.
const replacementText = "\uFFFD"

// mathExtensionFontTokens identify TeX maths extension faces (CMEX10, txexs,
// LMEX10) whose glyphs are stretchy delimiter pieces. Only these fonts use the
// variation selectors and Symbol private-use range for bracket pieces; emoji
// and icon fonts use the same code points for something else.
var mathExtensionFontTokens = []string{
	"cmex",
	"txex",
	"lmex",
	"pxex",
}

// isMathExtensionFont reports whether a font name is a maths extension face.
// Subset prefixes such as "BZIVMZ+CMEX10" are matched by the fragment.
func isMathExtensionFont(name string) bool {
	lower := strings.ToLower(name)
	for _, token := range mathExtensionFontTokens {
		if strings.Contains(lower, token) {
			return true
		}
	}
	return false
}

// mathExtensionSymbols maps the Adobe Symbol private-use code points pdfTeX
// writes for TeX extension-font pieces to their Unicode mathematical bracket
// characters. Callers must only apply it to maths extension fonts: other fonts
// use this range for icons.
var mathExtensionSymbols = map[rune]rune{
	0xF8EB: 0x239B, // left parenthesis upper hook
	0xF8EC: 0x239C, // left parenthesis extension
	0xF8ED: 0x239D, // left parenthesis lower hook
	0xF8EE: 0x23A1, // left square bracket upper corner
	0xF8EF: 0x23A2, // left square bracket extension
	0xF8F0: 0x23A3, // left square bracket lower corner
	0xF8F1: 0x23A7, // left curly bracket upper hook
	0xF8F2: 0x23A8, // left curly bracket middle piece
	0xF8F3: 0x23A9, // left curly bracket lower hook
	0xF8F4: 0x23AA, // curly bracket extension
	0xF8F5: 0x23AE, // integral extension
	0xF8F6: 0x239E, // right parenthesis upper hook
	0xF8F7: 0x239F, // right parenthesis extension
	0xF8F8: 0x23A0, // right parenthesis lower hook
	0xF8F9: 0x23A4, // right square bracket upper corner
	0xF8FA: 0x23A5, // right square bracket extension
	0xF8FB: 0x23A6, // right square bracket lower corner
	0xF8FC: 0x23AB, // right curly bracket upper hook
	0xF8FD: 0x23AC, // right curly bracket middle piece
	0xF8FE: 0x23AD, // right curly bracket lower hook
}

// recoverPageChars returns the page's structured characters and aligned
// metrics ready for line building. Two PDF text quirks are repaired at the
// character level:
//
//   - Structured text turns each UTF-16 half of a non-BMP character into
//     U+FFFD, so a surrogate pair arrives as two replacement characters with
//     identical box and font. The pair is rejoined into one character that
//     keeps the first half's box and metrics, and the second half is dropped
//     from chars and metrics together. Lone halves, genuine U+FFFD and any
//     other non-surrogate mapping are left alone.
//   - Maths extension fonts emit variation selectors U+FE01-U+FE03 after
//     stretchy glyphs and Symbol private-use code points U+F8EB-U+F8FE for
//     bracket pieces. The selectors are dropped and the private-use pieces
//     are mapped to Unicode only for those fonts.
//
// metrics may be nil. PDFium's raw Unicode API is consulted only when the
// page contains U+FFFD, so pages without one make no extra calls.
func recoverPageChars(api textPageAPI, page requests.Page, chars []*responses.GetPageTextStructuredChar, metrics []charMetrics) ([]*responses.GetPageTextStructuredChar, []charMetrics) {
	if len(metrics) != len(chars) {
		metrics = nil
	}
	chars, metrics = recoverSurrogatePairs(api, page, chars, metrics)
	chars, metrics = cleanMathExtensionChars(chars, metrics)
	return chars, metrics
}

// recoverSurrogatePairs rejoins adjacent UTF-16 surrogate halves whose
// structured text is U+FFFD. The API is only opened when a replacement
// character is present, and only those characters are queried.
func recoverSurrogatePairs(api textPageAPI, page requests.Page, chars []*responses.GetPageTextStructuredChar, metrics []charMetrics) ([]*responses.GetPageTextStructuredChar, []charMetrics) {
	needs := false
	for _, c := range chars {
		if c != nil && c.Text == replacementText {
			needs = true
			break
		}
	}
	if !needs {
		return chars, metrics
	}

	loaded, err := api.FPDFText_LoadPage(&requests.FPDFText_LoadPage{Page: page})
	if err != nil || loaded == nil || loaded.TextPage == "" {
		return chars, metrics
	}
	defer api.FPDFText_ClosePage(&requests.FPDFText_ClosePage{TextPage: loaded.TextPage})

	raw := make(map[int]uint, 4)
	failed := make(map[int]bool, 4)
	readRaw := func(index int) (uint, bool) {
		if failed[index] {
			return 0, false
		}
		if u, ok := raw[index]; ok {
			return u, true
		}
		res, err := api.FPDFText_GetUnicode(&requests.FPDFText_GetUnicode{
			TextPage: loaded.TextPage,
			Index:    index,
		})
		if err != nil || res == nil {
			failed[index] = true
			return 0, false
		}
		raw[index] = res.Unicode
		return res.Unicode, true
	}

	out := make([]*responses.GetPageTextStructuredChar, 0, len(chars))
	var outMetrics []charMetrics
	if metrics != nil {
		outMetrics = make([]charMetrics, 0, len(chars))
	}
	for i := 0; i < len(chars); i++ {
		c := chars[i]
		if c == nil || c.Text != replacementText {
			out = append(out, c)
			if metrics != nil {
				outMetrics = append(outMetrics, metrics[i])
			}
			continue
		}

		u, ok := readRaw(i)
		if !ok {
			out = append(out, c)
			if metrics != nil {
				outMetrics = append(outMetrics, metrics[i])
			}
			continue
		}

		// Some PDFium builds report a full code point above the BMP directly.
		if u > 0xFFFF {
			joined := *c
			joined.Text = string(rune(u))
			out = append(out, &joined)
			if metrics != nil {
				outMetrics = append(outMetrics, metrics[i])
			}
			continue
		}

		if u >= 0xD800 && u <= 0xDBFF && i+1 < len(chars) {
			next := chars[i+1]
			if next != nil && next.Text == replacementText && sameSurrogateGlyph(c, next) {
				if lo, ok := readRaw(i + 1); ok && lo >= 0xDC00 && lo <= 0xDFFF {
					joined := *c
					joined.Text = string(utf16.DecodeRune(rune(u), rune(lo)))
					out = append(out, &joined)
					if metrics != nil {
						outMetrics = append(outMetrics, metrics[i])
					}
					i++
					continue
				}
			}
		}

		out = append(out, c)
		if metrics != nil {
			outMetrics = append(outMetrics, metrics[i])
		}
	}
	return out, outMetrics
}

// sameSurrogateGlyph reports whether two adjacent code units describe one
// drawn glyph: identical box and font. A lone high surrogate next to an
// unrelated lone low surrogate must not be paired.
func sameSurrogateGlyph(a, b *responses.GetPageTextStructuredChar) bool {
	if a.PointPosition != b.PointPosition {
		return false
	}
	return charFontName(a) == charFontName(b)
}

func charFontName(c *responses.GetPageTextStructuredChar) string {
	if c == nil || c.FontInformation == nil {
		return ""
	}
	return c.FontInformation.Name
}

// cleanMathExtensionChars drops TeX variation selectors and maps Adobe Symbol
// private-use bracket pieces for maths extension fonts only. Chars and metrics
// stay aligned when a selector is dropped.
func cleanMathExtensionChars(chars []*responses.GetPageTextStructuredChar, metrics []charMetrics) ([]*responses.GetPageTextStructuredChar, []charMetrics) {
	if len(metrics) != len(chars) {
		metrics = nil
	}
	needs := false
	for _, c := range chars {
		if c == nil || !hasMathExtensionPiece(c.Text) {
			continue
		}
		if isMathExtensionFont(charFontName(c)) {
			needs = true
			break
		}
	}
	if !needs {
		return chars, metrics
	}

	fontMaths := make(map[string]bool, 4)
	isMathsChar := func(c *responses.GetPageTextStructuredChar) bool {
		if c == nil || !hasMathExtensionPiece(c.Text) {
			return false
		}
		name := charFontName(c)
		if v, ok := fontMaths[name]; ok {
			return v
		}
		v := isMathExtensionFont(name)
		fontMaths[name] = v
		return v
	}

	out := make([]*responses.GetPageTextStructuredChar, 0, len(chars))
	var outMetrics []charMetrics
	if metrics != nil {
		outMetrics = make([]charMetrics, 0, len(chars))
	}
	for i, c := range chars {
		if isMathsChar(c) {
			if text, changed := rewriteMathExtensionText(c.Text); changed {
				if text == "" {
					continue
				}
				clone := *c
				clone.Text = text
				out = append(out, &clone)
				if metrics != nil {
					outMetrics = append(outMetrics, metrics[i])
				}
				continue
			}
		}
		out = append(out, c)
		if metrics != nil {
			outMetrics = append(outMetrics, metrics[i])
		}
	}
	return out, outMetrics
}

// hasMathExtensionPiece reports whether text contains a variation selector or
// private-use code point that maths extension fonts use for bracket pieces.
func hasMathExtensionPiece(text string) bool {
	for _, r := range text {
		if r >= 0xFE01 && r <= 0xFE03 {
			return true
		}
		if r >= 0xF8EB && r <= 0xF8FE {
			return true
		}
	}
	return false
}

// rewriteMathExtensionText removes U+FE01-U+FE03 and maps U+F8EB-U+F8FE to
// Unicode bracket characters. It reports whether the text changed.
func rewriteMathExtensionText(text string) (string, bool) {
	var b strings.Builder
	changed := false
	for _, r := range text {
		switch {
		case r >= 0xFE01 && r <= 0xFE03:
			changed = true
		default:
			if mapped, ok := mathExtensionSymbols[r]; ok {
				b.WriteRune(mapped)
				changed = true
				continue
			}
			b.WriteRune(r)
		}
	}
	if !changed {
		return text, false
	}
	return b.String(), true
}
