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
	loadErr      error
	countErr     error
	originErr    error
	looseErr     error
	unicodeErr   error
	closeErr     error
	count        int
	origins      []float64
	looseBoxes   []structs.FPDF_FS_RECTF
	unicodes     []uint
	closed       int
	unicodeCalls int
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

func (f *fakeTextPage) FPDFText_GetUnicode(req *requests.FPDFText_GetUnicode) (*responses.FPDFText_GetUnicode, error) {
	f.unicodeCalls++
	if f.unicodeErr != nil {
		return nil, f.unicodeErr
	}
	u := uint(0)
	if req.Index >= 0 && req.Index < len(f.unicodes) {
		u = f.unicodes[req.Index]
	}
	return &responses.FPDFText_GetUnicode{Index: req.Index, Unicode: u}, nil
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
	if got[0].renderedSize != 7.98 || !got[0].mono {
		t.Errorf("metrics[0] = %+v, want mono at 7.98", got[0])
	}
	if got[1].originX != 14.8 {
		t.Errorf("metrics[1].originX = %v, want 14.8", got[1].originX)
	}
}

func TestLoadPageMetricsHandlesNilChar(t *testing.T) {
	chars := structuredChars("ab")
	chars[1] = nil
	api := &fakeTextPage{count: 2}
	got := loadPageMetrics(api, requests.Page{}, chars)
	if len(got) != 2 {
		t.Fatalf("got %d metrics, want 2", len(got))
	}
	if got[0].mono == false || got[1].mono == true {
		t.Errorf("mono flags = %v/%v, want true/false", got[0].mono, got[1].mono)
	}
}

func TestLoadPageMetricsFailsClosed(t *testing.T) {
	chars := structuredChars("ab")
	tests := []struct {
		name       string
		api        *fakeTextPage
		wantClosed int
	}{
		{name: "experimental unsupported", api: &fakeTextPage{count: 2, looseErr: errors.New("experimental unsupported")}, wantClosed: 1},
		{name: "load fails", api: &fakeTextPage{loadErr: errors.New("load failed")}, wantClosed: 0},
		{name: "count fails", api: &fakeTextPage{countErr: errors.New("count failed")}, wantClosed: 1},
		{name: "count mismatch", api: &fakeTextPage{count: 3}, wantClosed: 1},
		{name: "origin fails", api: &fakeTextPage{count: 2, originErr: errors.New("origin failed")}, wantClosed: 1},
		{name: "loose box fails", api: &fakeTextPage{count: 2, looseErr: errors.New("loose failed")}, wantClosed: 1},
		{name: "short count", api: &fakeTextPage{count: 1}, wantClosed: 1},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := loadPageMetrics(tc.api, requests.Page{}, chars); got != nil {
				t.Errorf("loadPageMetrics = %+v, want nil fallback", got)
			}
			if tc.api.closed != tc.wantClosed {
				t.Errorf("text page closed %d times, want exactly %d", tc.api.closed, tc.wantClosed)
			}
		})
	}
}

func TestLineEmSizeIgnoresSpaceRenderedSize(t *testing.T) {
	pieces := []piece{
		{text: "a", box: idm.Rect{X0: 0, Y0: 0, X1: 5, Y1: 10}, metrics: &charMetrics{renderedSize: 10}},
		{text: " ", box: idm.Rect{X0: 5, Y0: 0, X1: 10, Y1: 10}, metrics: &charMetrics{renderedSize: 100}},
	}
	if got := lineEmSize(pieces, 10); got != 10 {
		t.Errorf("lineEmSize = %v, want 10 (space rendered size must be ignored)", got)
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
		{originX: 10, originY: 100, loose: idm.Rect{X0: 10, Y0: 100, X1: 15, Y1: 110}, renderedSize: 10, mono: true},
		{originX: 15, originY: 100, loose: idm.Rect{X0: 15, Y0: 100, X1: 20, Y1: 110}, renderedSize: 10, mono: true},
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
		{name: "just under boundary", gap: 2 - 0.01, want: "ab"},
		{name: "exactly boundary", gap: 2, want: "ab"},
		{name: "just over boundary", gap: 2 + 0.01, want: "a b"},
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

func TestBuildLinesWithMetricsIgnoresMisalignedMetrics(t *testing.T) {
	chars, metrics := placedRun("x  =  1", 72, 700, 5.5, 7.98, 4.8, "CourierStd", 0x80004)
	longer := append(append([]charMetrics{}, metrics...), metrics[0])
	for name, bad := range map[string][]charMetrics{
		"nil":     nil,
		"shorter": metrics[:len(metrics)-1],
		"longer":  longer,
	} {
		t.Run(name, func(t *testing.T) {
			lines := buildLinesWithMetrics(chars, bad)
			if len(lines) != 1 {
				t.Fatalf("got %d lines, want 1", len(lines))
			}
			l := lines[0]
			if l.mono || l.emSize != 0 || l.advance != 0 {
				t.Errorf("misaligned metrics were used: mono=%v em=%v advance=%v", l.mono, l.emSize, l.advance)
			}
			if want := "x = 1"; l.text != want {
				t.Errorf("text = %q, want old-path %q", l.text, want)
			}
		})
	}
}

// TestMetricsFallbackMatchesBaseGolden pins the no-metrics output against
// values captured from base 72e8ef7. The first line has a synthetic word-break
// space whose box shifts the baseline-mode tie; FontSize must be computed
// after that space is inserted, exactly as the base did.
func TestMetricsFallbackMatchesBaseGolden(t *testing.T) {
	chars := []*responses.GetPageTextStructuredChar{
		char("a", 72, 700, 77, 710),
		char("b", 84, 703, 89, 713),
		char("\n", 89, 703, 89, 703),
		char("w", 17, 763, 22, 773),
		char("o", 22, 763, 27, 773),
		char("r", 27, 763, 32, 773),
		char("d", 32, 763, 37, 773),
		char("\u201d", 42, 769, 47, 773),
	}

	api := &fakeTextPage{count: len(chars), looseErr: errors.New("experimental unsupported")}
	metrics := loadPageMetrics(api, requests.Page{}, chars)
	if metrics != nil {
		t.Fatalf("metrics = %+v, want nil", metrics)
	}
	got := buildLinesWithMetrics(chars, metrics)

	type wantLine struct {
		text       string
		box        idm.Rect
		fontSize   float64
		confidence float64
		words      []word
		styled     []styledPiece
	}
	want := []wantLine{
		{
			text:       "a b",
			box:        idm.Rect{X0: 72, Y0: 700, X1: 89, Y1: 713},
			fontSize:   10,
			confidence: 1,
			words: []word{
				{text: "a", box: idm.Rect{X0: 72, Y0: 700, X1: 77, Y1: 710}},
				{text: "b", box: idm.Rect{X0: 84, Y0: 703, X1: 89, Y1: 713}},
			},
			styled: []styledPiece{
				{text: "a", box: idm.Rect{X0: 72, Y0: 700, X1: 77, Y1: 710}},
				{text: " ", box: idm.Rect{X0: 77, Y0: 703, X1: 84, Y1: 713}},
				{text: "b", box: idm.Rect{X0: 84, Y0: 703, X1: 89, Y1: 713}},
			},
		},
		{
			text:       "word\u201d",
			box:        idm.Rect{X0: 17, Y0: 763, X1: 47, Y1: 773},
			fontSize:   10,
			confidence: 1,
			words: []word{
				{text: "word\u201d", box: idm.Rect{X0: 17, Y0: 763, X1: 47, Y1: 773}},
			},
			styled: []styledPiece{
				{text: "w", box: idm.Rect{X0: 17, Y0: 763, X1: 22, Y1: 773}},
				{text: "o", box: idm.Rect{X0: 22, Y0: 763, X1: 27, Y1: 773}},
				{text: "r", box: idm.Rect{X0: 27, Y0: 763, X1: 32, Y1: 773}},
				{text: "d", box: idm.Rect{X0: 32, Y0: 763, X1: 37, Y1: 773}},
				{text: "\u201d", box: idm.Rect{X0: 42, Y0: 769, X1: 47, Y1: 773}},
			},
		},
	}

	if len(got) != len(want) {
		t.Fatalf("got %d lines, want %d", len(got), len(want))
	}
	for i := range want {
		g, w := got[i], want[i]
		if g.text != w.text || g.box != w.box || g.fontSize != w.fontSize || g.confidence != w.confidence {
			t.Errorf("line %d = %q %+v size %v conf %v, want %q %+v size %v conf %v",
				i, g.text, g.box, g.fontSize, g.confidence, w.text, w.box, w.fontSize, w.confidence)
		}
		if !reflect.DeepEqual(g.words, w.words) {
			t.Errorf("line %d words = %+v, want %+v", i, g.words, w.words)
		}
		if !reflect.DeepEqual(g.styled, w.styled) {
			t.Errorf("line %d styled = %+v, want %+v", i, g.styled, w.styled)
		}
		if g.emSize != 0 || g.mono || g.advance != 0 {
			t.Errorf("line %d carried metrics on fallback: em=%v mono=%v advance=%v", i, g.emSize, g.mono, g.advance)
		}
	}
}
