package extract

import (
	"math"
	"sort"
	"strings"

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
	fontName     string
	flags        int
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
	FPDFText_ClosePage(*requests.FPDFText_ClosePage) (*responses.FPDFText_ClosePage, error)
}

// loadPageMetrics collects per-character origin, loose box and font data.
//
// Any failure returns nil rather than an error: glyph metrics are an
// enhancement, and a build without the experimental PDFium bindings or a page
// whose char count disagrees with the structured text must keep extracting
// exactly as the ink-only path did.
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
		if fi := chars[i].FontInformation; fi != nil {
			m.fontName = fi.Name
			m.flags = fi.Flags
			m.renderedSize = fi.RenderedSize
			m.mono = isMonoFont(fi.Name, fi.Flags)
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
	valid := make([]float64, 0, len(samples))
	for _, v := range samples {
		if v > 0 && !math.IsNaN(v) && !math.IsInf(v, 0) {
			valid = append(valid, v)
		}
	}
	em := median(valid)
	if em <= 0 {
		return 0
	}
	if em < 0.8*capHeight || em > 3.5*capHeight {
		return 0
	}
	return em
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
// Consecutive origins give the true advance and ignore the glyph's ink shape;
// the loose box width is the next best signal; a typical monospace face is
// 0.6em, which is the last resort.
func monoAdvance(origins, widths []float64, emSize float64) float64 {
	var deltas []float64
	for i := 1; i < len(origins); i++ {
		if d := origins[i] - origins[i-1]; d > 0 && !math.IsNaN(d) && !math.IsInf(d, 0) {
			deltas = append(deltas, d)
		}
	}
	if adv := median(deltas); adv > 0 {
		return adv
	}

	var validWidths []float64
	for _, w := range widths {
		if w > 0 && !math.IsNaN(w) && !math.IsInf(w, 0) {
			validWidths = append(validWidths, w)
		}
	}
	if adv := median(validWidths); adv > 0 {
		return adv
	}

	if emSize > 0 {
		return 0.6 * emSize
	}
	return 0
}
