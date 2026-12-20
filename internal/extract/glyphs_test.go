package extract

import (
	"errors"
	"math"
	"reflect"
	"testing"

	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/responses"
	"github.com/klippa-app/go-pdfium/structs"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

func TestIsMonoFont(t *testing.T) {
	tests := []struct {
		name  string
		font  string
		flags int
		want  bool
	}{
		{name: "courier std", font: "CourierStd", want: true},
		{name: "courier new", font: "CourierNewPSMT", want: true},
		{name: "case insensitive", font: "cOuRiEr", want: true},
		{name: "mono fragment", font: "DejaVuSansMono", want: true},
		{name: "consolas", font: "Consolas", want: true},
		{name: "menlo", font: "Menlo-Regular", want: true},
		{name: "monaco", font: "Monaco", want: true},
		{name: "inconsolata", font: "Inconsolata", want: true},
		{name: "source code pro name", font: "SourceCodePro-Regular", want: true},
		{name: "source code with space", font: "Source Code Pro", want: true},
		{name: "liberation mono", font: "LiberationMono", want: true},
		{name: "lucida console", font: "LucidaConsole", want: true},
		{name: "fixedsys", font: "Fixedsys", want: true},
		{name: "fixed pitch flag", font: "UnknownFace", flags: fixedPitchFlag, want: true},
		{name: "fixed pitch among other flags", font: "UnknownFace", flags: 0x40001, want: true},
		{name: "serif", font: "NewBaskerville-Roman", flags: 0x80004, want: false},
		{name: "helvetica", font: "Helvetica", want: false},
		{name: "empty", font: "", want: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := isMonoFont(tc.font, tc.flags); got != tc.want {
				t.Errorf("isMonoFont(%q, %#x) = %v, want %v", tc.font, tc.flags, got, tc.want)
			}
		})
	}
}

func TestTrustedEmSize(t *testing.T) {
	tests := []struct {
		name      string
		samples   []float64
		capHeight float64
		want      float64
	}{
		{name: "median trusted", samples: []float64{9.96, 9.96, 9.96}, capHeight: 8, want: 9.96},
		{name: "even count averages", samples: []float64{10, 12}, capHeight: 8, want: 11},
		{name: "lower boundary", samples: []float64{8}, capHeight: 10, want: 8},
		{name: "upper boundary", samples: []float64{35}, capHeight: 10, want: 35},
		{name: "below window", samples: []float64{7.9}, capHeight: 10, want: 0},
		{name: "above window", samples: []float64{35.1}, capHeight: 10, want: 0},
		{name: "plain build nominal 1pt", samples: []float64{1}, capHeight: 8, want: 0},
		{name: "unknown cap height", samples: []float64{10}, capHeight: 0, want: 0},
		{name: "empty", samples: nil, capHeight: 10, want: 0},
		{name: "ignores nonpositive", samples: []float64{0, -5, math.NaN(), 10, 10}, capHeight: 8, want: 10},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := trustedEmSize(tc.samples, tc.capHeight); got != tc.want {
				t.Errorf("trustedEmSize(%v, %v) = %v, want %v", tc.samples, tc.capHeight, got, tc.want)
			}
		})
	}
}

func TestMonoAdvanceUsesMedianOriginDelta(t *testing.T) {
	deltas := []float64{4.79, 4.8, 4.8, 4.79}
	widths := []float64{4.79, 4.79, 4.79, 4.79}
	got := monoAdvance(deltas, widths, 7.98)
	if math.Abs(got-4.795) > 1e-6 {
		t.Errorf("advance = %v, want the median origin delta 4.795", got)
	}
}

func TestMonoAdvanceFallsBackToLooseWidth(t *testing.T) {
	// One glyph (or a space between origins) gives no origin delta, so the
	// loose box width is the next signal.
	got := monoAdvance(nil, []float64{4.8}, 7.98)
	if math.Abs(got-4.8) > 1e-6 {
		t.Errorf("advance = %v, want 4.8 from loose width", got)
	}
}

func TestMonoAdvanceFallsBackToEmSize(t *testing.T) {
	got := monoAdvance(nil, nil, 10)
	if math.Abs(got-6) > 1e-6 {
		t.Errorf("advance = %v, want 0.6*10 = 6", got)
	}
	if got := monoAdvance(nil, nil, 0); got != 0 {
		t.Errorf("advance = %v, want 0 without any signal", got)
	}
}

// fakeTextPage implements textPageAPI for loader tests. Each hook can fail
// independently to mimic a plain PDFium build or a broken page.
type fakeTextPage struct {
	loadErr    error
	countErr   error
	originErr  error
	looseErr   error
	closeErr   error
	count      int
	origins    []float64
	looseBoxes []structs.FPDF_FS_RECTF
	closed     int
}

func (f *fakeTextPage) FPDFText_LoadPage(*requests.FPDFText_LoadPage) (*responses.FPDFText_LoadPage, error) {
	if f.loadErr != nil {
		return nil, f.loadErr
	}
	return &responses.FPDFText_LoadPage{TextPage: "page-1"}, nil
}

func (f *fakeTextPage) FPDFText_CountChars(*requests.FPDFText_CountChars) (*responses.FPDFText_CountChars, error) {
	if f.countErr != nil {
		return nil, f.countErr
	}
	return &responses.FPDFText_CountChars{Count: f.count}, nil
}

func (f *fakeTextPage) FPDFText_GetCharOrigin(req *requests.FPDFText_GetCharOrigin) (*responses.FPDFText_GetCharOrigin, error) {
	if f.originErr != nil {
		return nil, f.originErr
	}
	x := 0.0
	if req.Index < len(f.origins) {
		x = f.origins[req.Index]
	}
	return &responses.FPDFText_GetCharOrigin{Index: req.Index, X: x}, nil
}

func (f *fakeTextPage) FPDFText_GetLooseCharBox(req *requests.FPDFText_GetLooseCharBox) (*responses.FPDFText_GetLooseCharBox, error) {
	if f.looseErr != nil {
		return nil, f.looseErr
	}
	r := structs.FPDF_FS_RECTF{}
	if req.Index < len(f.looseBoxes) {
		r = f.looseBoxes[req.Index]
	}
	return &responses.FPDFText_GetLooseCharBox{Index: req.Index, Rect: r}, nil
}

func (f *fakeTextPage) FPDFText_ClosePage(*requests.FPDFText_ClosePage) (*responses.FPDFText_ClosePage, error) {
	f.closed++
	return &responses.FPDFText_ClosePage{}, f.closeErr
}

func structuredChars(text string) []*responses.GetPageTextStructuredChar {
	out := make([]*responses.GetPageTextStructuredChar, 0, len(text))
	for _, r := range text {
		out = append(out, &responses.GetPageTextStructuredChar{
			Text: string(r),
			FontInformation: &responses.FontInformation{
				Size:         7.98,
				RenderedSize: 7.98,
				Name:         "CourierStd",
				Flags:        0x80004,
			},
		})
	}
	return out
}

func TestLoadPageMetricsAlignsChars(t *testing.T) {
	chars := structuredChars("ab")
	page := requests.Page{}
	api := &fakeTextPage{
		count:   2,
		origins: []float64{10, 14.8},
		looseBoxes: []structs.FPDF_FS_RECTF{
			{Left: 10, Bottom: 100, Right: 14.8, Top: 108},
			{Left: 14.8, Bottom: 100, Right: 19.6, Top: 108},
		},
	}

	got := loadPageMetrics(api, page, chars)
	if len(got) != 2 {
		t.Fatalf("got %d metrics, want 2", len(got))
	}
	if api.closed != 1 {
		t.Errorf("text page closed %d times, want 1", api.closed)
	}
	if got[0].originX != 10 || got[0].originY != 0 {
		t.Errorf("metrics[0] origin = (%v, %v), want (10, 0)", got[0].originX, got[0].originY)
	}
	wantBox := idm.Rect{X0: 10, Y0: 100, X1: 14.8, Y1: 108}
	if math.Abs(got[0].loose.X0-wantBox.X0) > 1e-5 ||
		math.Abs(got[0].loose.Y0-wantBox.Y0) > 1e-5 ||
		math.Abs(got[0].loose.X1-wantBox.X1) > 1e-5 ||
		math.Abs(got[0].loose.Y1-wantBox.Y1) > 1e-5 {
		t.Errorf("metrics[0].loose = %+v, want %+v", got[0].loose, wantBox)
	}
	if got[0].fontName != "CourierStd" || got[0].flags != 0x80004 ||
		got[0].renderedSize != 7.98 || !got[0].mono {
		t.Errorf("metrics[0] font = %+v, want CourierStd mono at 7.98", got[0])
	}
	if got[1].originX != 14.8 {
		t.Errorf("metrics[1].originX = %v, want 14.8", got[1].originX)
	}
}

func TestLoadPageMetricsFailsClosed(t *testing.T) {
	chars := structuredChars("ab")
	tests := []struct {
		name string
		api  *fakeTextPage
	}{
		{name: "experimental unsupported", api: &fakeTextPage{count: 2, looseErr: errors.New("experimental unsupported")}},
		{name: "load fails", api: &fakeTextPage{loadErr: errors.New("load failed")}},
		{name: "count fails", api: &fakeTextPage{countErr: errors.New("count failed")}},
		{name: "count mismatch", api: &fakeTextPage{count: 3}},
		{name: "origin fails", api: &fakeTextPage{count: 2, originErr: errors.New("origin failed")}},
		{name: "loose box fails", api: &fakeTextPage{count: 2, looseErr: errors.New("loose failed")}},
		{name: "short count", api: &fakeTextPage{count: 1}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := loadPageMetrics(tc.api, requests.Page{}, chars); got != nil {
				t.Errorf("loadPageMetrics = %+v, want nil fallback", got)
			}
			if tc.api.closed > 1 {
				t.Errorf("text page closed %d times, want at most 1", tc.api.closed)
			}
		})
	}
}

func TestLineCarriesGlyphMetrics(t *testing.T) {
	chars := []*responses.GetPageTextStructuredChar{
		char("a", 10, 100, 15, 110),
		char("b", 15, 100, 20, 110),
	}
	for _, c := range chars {
		c.FontInformation = &responses.FontInformation{
			RenderedSize: 10,
			Name:         "CourierStd",
			Flags:        0x80004,
		}
	}
	metrics := []charMetrics{
		{originX: 10, originY: 100, loose: idm.Rect{X0: 10, Y0: 100, X1: 15, Y1: 110}, fontName: "CourierStd", renderedSize: 10, mono: true},
		{originX: 15, originY: 100, loose: idm.Rect{X0: 15, Y0: 100, X1: 20, Y1: 110}, fontName: "CourierStd", renderedSize: 10, mono: true},
	}

	lines := buildLinesWithMetrics(chars, metrics)
	if len(lines) != 1 {
		t.Fatalf("got %d lines, want 1", len(lines))
	}
	l := lines[0]
	if !l.mono {
		t.Error("line.mono = false, want true")
	}
	if l.emSize != 10 {
		t.Errorf("line.emSize = %v, want 10", l.emSize)
	}
	if l.advance != 5 {
		t.Errorf("line.advance = %v, want 5", l.advance)
	}
}

// makeMetricLine lays out text with an ink box per glyph and loose boxes that
// span the full monospace advance, the shape PDFium reports for Courier.
func makeMetricLine(text string, startX, advance, rendered float64, ink func(rune) (float64, float64), mono bool) []piece {
	runes := []rune(text)
	metrics := make([]charMetrics, len(runes))
	pieces := make([]piece, 0, len(runes))
	x := startX
	for i, r := range runes {
		w, h := ink(r)
		box := idm.Rect{X0: x, Y0: 100, X1: x + w, Y1: 100 + h}
		metrics[i] = charMetrics{
			originX: x, originY: 100,
			loose:        idm.Rect{X0: x, Y0: 100, X1: x + advance, Y1: 100 + h},
			fontName:     "CourierStd",
			renderedSize: rendered,
			mono:         mono,
		}
		pieces = append(pieces, piece{text: string(r), box: box, metrics: &metrics[i]})
		x += advance
	}
	return pieces
}

func courierInk(r rune) (float64, float64) {
	switch r {
	case '.':
		return 1.0, 1.0
	case '-':
		return 1.5, 0.5
	default:
		return 3.5, 5.5
	}
}

func stripMetrics(pieces []piece) []piece {
	out := make([]piece, len(pieces))
	for i, p := range pieces {
		p.metrics = nil
		out[i] = p
	}
	return out
}

func TestWordBreakMetricsIgnoresThinPunctuation(t *testing.T) {
	// In Courier every glyph advances 4.8pt, but '.' and '-' have narrow ink.
	// The ink rule pushes spaces around them ("the-verdict . txt"); loose boxes
	// show the glyphs are adjacent.
	pieces := makeMetricLine("the-verdict.txt", 100, 4.8, 8, courierInk, true)

	got := joinPieces(pieces)
	if got.text != "the-verdict.txt" {
		t.Errorf("text = %q, want %q", got.text, "the-verdict.txt")
	}
	if !got.mono || got.emSize != 8 {
		t.Errorf("line metrics = mono %v em %v, want true 8", got.mono, got.emSize)
	}
	if got.advance < 4.79 || got.advance > 4.81 {
		t.Errorf("advance = %v, want 4.8", got.advance)
	}

	old := joinPieces(stripMetrics(pieces))
	if old.text == got.text {
		t.Errorf("old ink rule produced %q too; test does not exercise the metrics path", old.text)
	}
}

func TestWordBreakMetricsUsesEmScale(t *testing.T) {
	// With emSize 8 the threshold is 2pt. A 1.5pt gap stays inside a word
	// (even though the ink rule would split it); a 2.5pt or 6pt gap is a space.
	tests := []struct {
		name string
		gap  float64
		want string
	}{
		{name: "tight", gap: 1.5, want: "ab"},
		{name: "over threshold", gap: 2.5, want: "a b"},
		{name: "real word gap", gap: 6, want: "a b"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			pieces := makeMetricLine("ab", 100, 4.8, 8, func(rune) (float64, float64) { return 3.5, 5.5 }, true)
			pieces[1].box.X0 = 100 + 4.8 + tc.gap
			pieces[1].box.X1 = pieces[1].box.X0 + 3.5
			m := pieces[1].metrics
			m.originX = pieces[1].box.X0
			m.loose.X0 = m.originX
			m.loose.X1 = m.originX + 4.8
			if got := joinPieces(pieces).text; got != tc.want {
				t.Errorf("text = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestWordBreakFallsBackToInkRuleWithoutTrustedEmSize(t *testing.T) {
	// Metrics present but RenderedSize unusable (1pt in a plain build): the
	// old ink-gap rule must apply, not a cap-height-scaled threshold.
	pieces := makeMetricLine("the-verdict.txt", 100, 4.8, 1, courierInk, true)
	got := joinPieces(pieces)
	want := joinPieces(stripMetrics(pieces))
	if got.text != want.text {
		t.Errorf("text = %q, want old ink-rule text %q", got.text, want.text)
	}
	if got.emSize != 0 {
		t.Errorf("emSize = %v, want 0 for untrusted rendered size", got.emSize)
	}
	if !got.mono {
		t.Error("mono = false, want true from font name even with untrusted em size")
	}
}

func TestMetricsFallbackMatchesOldOutput(t *testing.T) {
	// A plain PDFium build fails the experimental loose-box call. The loader
	// must yield no metrics and the lines must be identical to the old path.
	var chars []*responses.GetPageTextStructuredChar
	chars = append(chars, run("Hello from a PDF.", 17, 763, 10)...)
	chars = append(chars, char("\n", 17, 763, 17, 763))
	chars = append(chars, run("second line", 72, 700, 10)...)

	api := &fakeTextPage{count: len(chars), looseErr: errors.New("experimental unsupported")}
	metrics := loadPageMetrics(api, requests.Page{}, chars)
	if metrics != nil {
		t.Fatalf("metrics = %+v, want nil", metrics)
	}

	got := buildLinesWithMetrics(chars, metrics)
	want := buildLines(chars)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("fallback output differs from old path:\n got: %+v\nwant: %+v", got, want)
	}
}
