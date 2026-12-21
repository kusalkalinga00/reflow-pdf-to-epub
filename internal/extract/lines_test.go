package extract

import (
	"math"
	"testing"

	"github.com/klippa-app/go-pdfium/responses"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

func char(text string, left, bottom, right, top float64) *responses.GetPageTextStructuredChar {
	return &responses.GetPageTextStructuredChar{
		Text: text,
		PointPosition: responses.CharPosition{
			Left:   left,
			Bottom: bottom,
			Right:  right,
			Top:    top,
		},
	}
}

// run lays out a string as characters with plausible widths, so tests exercise
// the real grouping code rather than a single blob.
func run(text string, left, bottom, size float64) []*responses.GetPageTextStructuredChar {
	var out []*responses.GetPageTextStructuredChar

	x := left
	for _, r := range text {
		width := size * 0.5
		if r == ' ' {
			width = size * 0.25
		}
		out = append(out, char(string(r), x, bottom, x+width, bottom+size))
		x += width
	}
	return out
}

// placedRun builds aligned structured chars and glyph metrics for a segment
// of text. Ink height and rendered size are separate so tests can reproduce
// real PDFs where cap height is well below the em size.
func placedRun(text string, left, bottom, inkHeight, rendered, advance float64, font string, flags int) ([]*responses.GetPageTextStructuredChar, []charMetrics) {
	runes := []rune(text)
	chars := make([]*responses.GetPageTextStructuredChar, 0, len(runes))
	metrics := make([]charMetrics, 0, len(runes))
	x := left
	for _, r := range runes {
		inkWidth := advance * 0.8
		if r == ' ' {
			inkWidth = advance * 0.3
		}
		c := char(string(r), x, bottom, x+inkWidth, bottom+inkHeight)
		c.FontInformation = &responses.FontInformation{
			Size:         rendered,
			RenderedSize: rendered,
			Name:         font,
			Flags:        flags,
		}
		chars = append(chars, c)
		metrics = append(metrics, charMetrics{
			originX: x, originY: bottom,
			loose:        idm.Rect{X0: x, Y0: bottom, X1: x + advance, Y1: bottom + inkHeight},
			renderedSize: rendered,
			mono:         isMonoFont(font, flags),
		})
		x += advance
	}
	return chars, metrics
}

func appendPlaced(baseChars []*responses.GetPageTextStructuredChar, baseMetrics []charMetrics, chars []*responses.GetPageTextStructuredChar, metrics []charMetrics) ([]*responses.GetPageTextStructuredChar, []charMetrics) {
	return append(baseChars, chars...), append(baseMetrics, metrics...)
}

func TestBuildLinesSingleLine(t *testing.T) {
	lines := buildLines(run("Hello from a PDF.", 17, 763, 10))

	if len(lines) != 1 {
		t.Fatalf("got %d lines, want 1: %+v", len(lines), lines)
	}
	if want := "Hello from a PDF."; lines[0].text != want {
		t.Errorf("text = %q, want %q", lines[0].text, want)
	}
	if lines[0].fontSize != 10 {
		t.Errorf("fontSize = %v, want 10", lines[0].fontSize)
	}
	if lines[0].box.Y0 != 763 || lines[0].box.Y1 != 773 {
		t.Errorf("box = %+v, want the run's band", lines[0].box)
	}
}

func TestBuildLinesSplitsOnBaselineChange(t *testing.T) {
	var chars []*responses.GetPageTextStructuredChar
	chars = append(chars, run("first line", 72, 700, 10)...)
	chars = append(chars, run("second line", 72, 680, 10)...)

	lines := buildLines(chars)

	if len(lines) != 2 {
		t.Fatalf("got %d lines, want 2: %+v", len(lines), lines)
	}
	if lines[0].text != "first line" || lines[1].text != "second line" {
		t.Errorf("lines = %q, %q", lines[0].text, lines[1].text)
	}
}

func TestBuildLinesSplitsOnColumnGutter(t *testing.T) {
	var chars []*responses.GetPageTextStructuredChar
	chars = append(chars, run("left column", 72, 700, 10)...)
	chars = append(chars, run("right column", 320, 700, 10)...)

	lines := buildLines(chars)

	if len(lines) != 2 {
		t.Fatalf("got %d lines, want 2 (the gutter is not a word space): %+v", len(lines), lines)
	}
}

func TestBuildLinesKeepsNumberAndTitleTogetherWithMetrics(t *testing.T) {
	// "2.2" followed by a 19pt gap and "Tokenizing text". Ink height is 8.68pt
	// (new Baskerville cap height), so the old 2*ink-height rule splits at 19pt;
	// the rendered em size is 12.48pt, so 2*em is 24.96pt and the line stays.
	c1, m1 := placedRun("2.2", 72, 700, 8.68, 12.48, 6.24, "NewBaskerville-Roman", 0x80004)
	left := 72 + 3*6.24 + 19
	c2, m2 := placedRun("Tokenizing text", left, 700, 8.68, 12.48, 6.24, "NewBaskerville-Roman", 0x80004)
	c1, m1 = appendPlaced(c1, m1, c2, m2)

	lines := buildLinesWithMetrics(c1, m1)
	if len(lines) != 1 {
		t.Fatalf("got %d lines, want 1: %+v", len(lines), lines)
	}
	if want := "2.2 Tokenizing text"; lines[0].text != want {
		t.Errorf("text = %q, want %q", lines[0].text, want)
	}
	if lines[0].emSize != 12.48 {
		t.Errorf("emSize = %v, want 12.48", lines[0].emSize)
	}

	// Without metrics the old ink rule splits at the same gap.
	if old := buildLines(c1); len(old) != 2 {
		t.Fatalf("old path got %d lines, want 2 (proves metrics changed the split)", len(old))
	}
}

func TestBuildLinesKeepsHyphensWithTinyInkTogether(t *testing.T) {
	// A code line with tiny hyphens adjacent to letters: ink height of "-" is
	// 0.5pt so the old 2*height rule splits "--"; with EmSize 7.98 the
	// threshold is 15.96pt and the line stays whole.
	font := &responses.FontInformation{Size: 7.98, RenderedSize: 7.98, Name: "CourierStd", Flags: 0x80004}
	ink := func(r rune) (float64, float64) {
		if r == '-' {
			return 1.0, 0.5
		}
		return 3.5, 5.5
	}
	pieces := makeMetricLine("a--b", 100, 4.8, 7.98, ink, true)
	chars := make([]*responses.GetPageTextStructuredChar, len(pieces))
	metrics := make([]charMetrics, len(pieces))
	for i, p := range pieces {
		chars[i] = &responses.GetPageTextStructuredChar{
			Text:            p.text,
			PointPosition:   responses.CharPosition{Left: p.box.X0, Bottom: p.box.Y0, Right: p.box.X1, Top: p.box.Y1},
			FontInformation: font,
		}
		metrics[i] = *p.metrics
	}

	lines := buildLinesWithMetrics(chars, metrics)
	if len(lines) != 1 {
		t.Fatalf("got %d lines, want 1: %+v", len(lines), lines)
	}
	if lines[0].text != "a--b" {
		t.Errorf("text = %q, want %q", lines[0].text, "a--b")
	}
	if old := buildLines(chars); len(old) != 2 {
		t.Errorf("old path got %d lines, want 2 (proves metrics changed the split)", len(old))
	}
}

func TestBuildLinesKeepsSingleSpaces(t *testing.T) {
	lines := buildLines(run("two words here", 72, 700, 10))

	if len(lines) != 1 {
		t.Fatalf("got %d lines, want 1", len(lines))
	}
	if want := "two words here"; lines[0].text != want {
		t.Errorf("text = %q, want %q", lines[0].text, want)
	}
}

func TestMonoLineKeepsDoubleSpaces(t *testing.T) {
	chars, metrics := placedRun("x  =  1", 72, 700, 5.5, 7.98, 4.8, "CourierStd", 0x80004)
	lines := buildLinesWithMetrics(chars, metrics)
	if len(lines) != 1 {
		t.Fatalf("got %d lines, want 1: %+v", len(lines), lines)
	}
	l := lines[0]
	if l.text != "x  =  1" {
		t.Errorf("text = %q, want %q", l.text, "x  =  1")
	}
	if !l.mono || l.emSize != 7.98 {
		t.Errorf("mono/em = %v/%v, want true/7.98", l.mono, l.emSize)
	}
	if math.Abs(l.advance-4.8) > 1e-6 {
		t.Errorf("advance = %v, want 4.8", l.advance)
	}

	blocks := blocksFromLines(lines, 1, nil)
	if len(blocks) != 1 {
		t.Fatalf("got %d blocks, want 1", len(blocks))
	}
	b := blocks[0]
	if b.Text != "x  =  1" {
		t.Errorf("block text = %q, want %q (blocksFromLines must not collapse mono spacing)", b.Text, "x  =  1")
	}
	if !b.Mono || b.EmSize != 7.98 || math.Abs(b.Advance-4.8) > 1e-6 {
		t.Errorf("block metrics = mono %v em %v advance %v", b.Mono, b.EmSize, b.Advance)
	}
	if len(b.Words) != 3 {
		t.Errorf("words = %d, want 3: %+v", len(b.Words), b.Words)
	}
}

func TestMonoLineFromPositionedGapsKeepsDoubleSpaces(t *testing.T) {
	// No space glyphs: PDFium reports x, =, 1 positioned two advances apart.
	pieces := makeMetricLine("x=1", 72, 4.8, 7.98, func(rune) (float64, float64) { return 3.5, 5.5 }, true)
	// Move '=' and '1' to leave two and one space widths.
	pieces[1].box.X0, pieces[1].box.X1 = 72+3*4.8, 72+3*4.8+3.5
	pieces[1].metrics.originX = 72 + 3*4.8
	pieces[1].metrics.loose.X0 = pieces[1].metrics.originX
	pieces[1].metrics.loose.X1 = pieces[1].metrics.originX + 4.8
	pieces[2].box.X0, pieces[2].box.X1 = 72+5*4.8, 72+5*4.8+3.5
	pieces[2].metrics.originX = 72 + 5*4.8
	pieces[2].metrics.loose.X0 = pieces[2].metrics.originX
	pieces[2].metrics.loose.X1 = pieces[2].metrics.originX + 4.8

	chars := make([]*responses.GetPageTextStructuredChar, len(pieces))
	metrics := make([]charMetrics, len(pieces))
	for i, p := range pieces {
		chars[i] = &responses.GetPageTextStructuredChar{
			Text:          p.text,
			PointPosition: responses.CharPosition{Left: p.box.X0, Bottom: p.box.Y0, Right: p.box.X1, Top: p.box.Y1},
			FontInformation: &responses.FontInformation{
				Size: 7.98, RenderedSize: 7.98, Name: "CourierStd", Flags: 0x80004,
			},
		}
		metrics[i] = *p.metrics
	}

	lines := buildLinesWithMetrics(chars, metrics)
	if len(lines) != 1 {
		t.Fatalf("got %d lines, want 1: %+v", len(lines), lines)
	}
	if want := "x  = 1"; lines[0].text != want {
		t.Errorf("text = %q, want %q", lines[0].text, want)
	}
}

func TestMonoLineWithoutAdvanceKeepsSingleSpaces(t *testing.T) {
	// EmSize is untrusted (1pt) and the loose boxes have no width, so Advance
	// stays 0; the mono line must still keep one space for the word gap.
	chars := []*responses.GetPageTextStructuredChar{
		char("a", 72, 700, 76, 706),
		char(" ", 76, 700, 76, 706),
		char("b", 80, 700, 84, 706),
	}
	font := &responses.FontInformation{Size: 1, RenderedSize: 1, Name: "CourierStd", Flags: 0x80004}
	for _, c := range chars {
		c.FontInformation = font
	}
	metrics := []charMetrics{
		{originX: 72, originY: 700, loose: idm.Rect{X0: 72, Y0: 700, X1: 72, Y1: 706}, renderedSize: 1, mono: true},
		{originX: 76, originY: 700, loose: idm.Rect{X0: 76, Y0: 700, X1: 76, Y1: 706}, renderedSize: 1, mono: true},
		{originX: 80, originY: 700, loose: idm.Rect{X0: 80, Y0: 700, X1: 80, Y1: 706}, renderedSize: 1, mono: true},
	}
	lines := buildLinesWithMetrics(chars, metrics)
	if len(lines) != 1 {
		t.Fatalf("got %d lines, want 1: %+v", len(lines), lines)
	}
	if lines[0].advance != 0 {
		t.Errorf("advance = %v, want 0", lines[0].advance)
	}
	if lines[0].text != "a b" {
		t.Errorf("text = %q, want %q", lines[0].text, "a b")
	}
}

func TestProseLineStillCollapsesSpacesWithMetrics(t *testing.T) {
	chars, metrics := placedRun("two  words", 72, 700, 8.68, 10, 5, "Helvetica", 0)
	lines := buildLinesWithMetrics(chars, metrics)
	if len(lines) != 1 {
		t.Fatalf("got %d lines, want 1", len(lines))
	}
	if lines[0].mono {
		t.Error("prose line marked mono")
	}
	if want := "two words"; lines[0].text != want {
		t.Errorf("text = %q, want %q", lines[0].text, want)
	}
}

func TestBuildLinesInsertsMissingSpaces(t *testing.T) {
	// A PDF that positions words without space glyphs.
	var chars []*responses.GetPageTextStructuredChar
	chars = append(chars, char("a", 72, 700, 77, 710))
	chars = append(chars, char("b", 77, 700, 82, 710))
	chars = append(chars, char("c", 88, 700, 93, 710))
	chars = append(chars, char("d", 93, 700, 98, 710))

	lines := buildLines(chars)

	if len(lines) != 1 {
		t.Fatalf("got %d lines, want 1", len(lines))
	}
	if want := "ab cd"; lines[0].text != want {
		t.Errorf("text = %q, want %q", lines[0].text, want)
	}
}

func TestBuildLinesSplitsOnNewlineMarker(t *testing.T) {
	// PDFium marks line breaks with newline characters; they are the primary
	// signal and must not be treated as text.
	chars := []*responses.GetPageTextStructuredChar{
		char("a", 72, 700, 77, 710),
		char("\r", 77, 700, 77, 700),
		char("\n", 77, 700, 77, 700),
		char("b", 72, 688, 77, 698),
		char("\n", 77, 688, 77, 688),
	}

	lines := buildLines(chars)
	if len(lines) != 2 {
		t.Fatalf("got %d lines, want 2: %+v", len(lines), lines)
	}
	if lines[0].text != "a" || lines[1].text != "b" {
		t.Errorf("lines = %q, %q", lines[0].text, lines[1].text)
	}
}

func TestBuildLinesIgnoresTrailingNewline(t *testing.T) {
	chars := []*responses.GetPageTextStructuredChar{
		char("a", 72, 700, 77, 710),
		char("\n", 77, 700, 77, 700),
	}

	lines := buildLines(chars)
	if len(lines) != 1 {
		t.Fatalf("got %d lines, want 1", len(lines))
	}
}

func TestBuildLinesEmptyInput(t *testing.T) {
	if lines := buildLines(nil); len(lines) != 0 {
		t.Fatalf("got %d lines, want 0", len(lines))
	}
	if lines := buildLines([]*responses.GetPageTextStructuredChar{nil}); len(lines) != 0 {
		t.Fatalf("got %d lines for a nil char, want 0", len(lines))
	}
}

func TestBuildLinesUnionBox(t *testing.T) {
	var chars []*responses.GetPageTextStructuredChar
	chars = append(chars, char("a", 50, 700, 60, 710))
	chars = append(chars, char("b", 60, 700, 70, 712)) // slightly taller

	lines := buildLines(chars)

	if len(lines) != 1 {
		t.Fatalf("got %d lines, want 1", len(lines))
	}
	if got, want := lines[0].box, (idm.Rect{X0: 50, Y0: 700, X1: 70, Y1: 712}); got != want {
		t.Errorf("box = %+v, want %+v", got, want)
	}
	if lines[0].fontSize != 12 {
		t.Errorf("fontSize = %v, want the tallest character (12)", lines[0].fontSize)
	}
}

func TestCapHeightIgnoresGlyphsAboveTheBaseline(t *testing.T) {
	// A closing quote sits entirely above the baseline. Taking the highest
	// glyph bottom as the baseline made such a line measure about 4pt instead
	// of 10, which turned most body lines of a real novel into "headings".
	var chars []*responses.GetPageTextStructuredChar
	chars = append(chars, run("word", 72, 700, 10)...)
	chars = append(chars, char("\u201d", 92, 706, 97, 710))

	lines := buildLines(chars)
	if len(lines) != 1 {
		t.Fatalf("got %d lines, want 1", len(lines))
	}
	if got := lines[0].fontSize; got < 9 || got > 11 {
		t.Errorf("fontSize = %v, want about 10", got)
	}
}

func TestCapHeightIsStableWithDescendersAndQuotes(t *testing.T) {
	plain := buildLines(run("word", 72, 700, 10))
	withQuote := buildLines(append(run("word", 72, 700, 10), char("\u201d", 92, 706, 97, 710)))
	withDescender := buildLines(append(run("word", 72, 700, 10), char("g", 92, 696, 97, 706)))

	base := plain[0].fontSize
	for name, size := range map[string]float64{
		"quote":     withQuote[0].fontSize,
		"descender": withDescender[0].fontSize,
	} {
		if diff := size - base; diff > 1 || diff < -1 {
			t.Errorf("%s: fontSize = %v, want about %v", name, size, base)
		}
	}
}

// glyph is one piece of a line under construction.
func glyph(text string, x, bottom, top float64) piece {
	return piece{text: text, box: idm.Rect{X0: x, Y0: bottom, X1: x + 4, Y1: top}}
}

func TestLineMarksARaisedMarkerAsSuperscript(t *testing.T) {
	pieces := []piece{
		glyph("w", 100, 700, 710), glyph("a", 104, 700, 710),
		glyph("n", 108, 700, 710), glyph("d", 112, 700, 710),
		glyph(".", 116, 700, 710),
		glyph("1", 120, 703, 709), glyph("2", 122, 703, 709),
		glyph(" ", 126, 700, 710),
		glyph("x", 130, 700, 710),
	}

	l := joinPieces(pieces)
	if l.text != "wand.12 x" {
		t.Fatalf("text = %q", l.text)
	}

	spans := lineSpans(l.styled, nil)
	var supers []string
	for _, s := range spans {
		if s.Super {
			supers = append(supers, s.Text)
		}
	}
	if len(supers) != 1 || supers[0] != "12" {
		t.Fatalf("superscript spans = %v, want [12]", supers)
	}
	if got := joinedSpans(spans); got != l.text {
		t.Errorf("spans describe %q, text is %q", got, l.text)
	}
}

func TestLineDoesNotLiftPunctuation(t *testing.T) {
	// Quotes and apostrophes have small ink boxes sitting above the baseline.
	// Lifting them would lift punctuation throughout the book.
	pieces := []piece{
		glyph("d", 100, 700, 710), glyph("o", 104, 700, 710),
		glyph("n", 108, 700, 710),
		glyph("'", 112, 706, 709),
		glyph("t", 114, 700, 710),
	}

	l := joinPieces(pieces)
	for _, s := range lineSpans(l.styled, nil) {
		if s.Super {
			t.Fatalf("punctuation was lifted: %+v", s)
		}
	}
}

func TestLineDoesNotLiftAnAsteriskInsideAWord(t *testing.T) {
	// In code, an asterisk is multiplied by the next token. A note mark ends a
	// word; this one does not.
	pieces := []piece{
		glyph("a", 100, 700, 710), glyph("*", 104, 703, 707),
		glyph("b", 106, 700, 710),
	}

	l := joinPieces(pieces)
	for _, s := range lineSpans(l.styled, nil) {
		if s.Super {
			t.Fatalf("an asterisk inside a word was lifted: %+v", s)
		}
	}
}

func TestLineMarksAnOrdinalSuffix(t *testing.T) {
	pieces := []piece{
		glyph("2", 100, 700, 710),
		glyph("n", 104, 703, 707), glyph("d", 106, 703, 707),
		glyph(" ", 110, 700, 710),
		glyph("f", 114, 700, 710), glyph("l", 118, 700, 710),
		glyph("o", 122, 700, 710), glyph("o", 126, 700, 710), glyph("r", 130, 700, 710),
	}

	l := joinPieces(pieces)
	var supers []string
	for _, s := range lineSpans(l.styled, nil) {
		if s.Super {
			supers = append(supers, s.Text)
		}
	}
	if len(supers) != 1 || supers[0] != "nd" {
		t.Fatalf("superscript spans = %v, want [nd]", supers)
	}
}

func styledAt(text string, x float64, mono, super bool) styledPiece {
	return styledPiece{
		text:  text,
		box:   idm.Rect{X0: x, Y0: 700, X1: x + 5, Y1: 710},
		super: super,
		mono:  mono,
	}
}

func TestLineSpansMarkAnInlineMonoRun(t *testing.T) {
	styled := []styledPiece{
		styledAt("c", 100, false, false),
		styledAt("a", 105, false, false),
		styledAt("l", 110, false, false),
		styledAt("l", 115, false, false),
		styledAt(" ", 120, false, false),
		styledAt("f", 125, true, false),
		styledAt("(", 130, true, false),
		styledAt(")", 135, true, false),
		styledAt(" ", 140, false, false),
		styledAt("n", 145, false, false),
		styledAt("o", 150, false, false),
		styledAt("w", 155, false, false),
	}

	spans := lineSpans(styled, nil)
	if got := joinedSpans(spans); got != "call f() now" {
		t.Fatalf("spans describe %q, want %q", got, "call f() now")
	}
	if len(spans) != 3 {
		t.Fatalf("spans = %+v, want 3 runs", spans)
	}
	if spans[0].Mono || !spans[1].Mono || spans[2].Mono {
		t.Fatalf("mono flags = %v/%v/%v, want false/true/false", spans[0].Mono, spans[1].Mono, spans[2].Mono)
	}
	if spans[1].Text != "f()" {
		t.Errorf("mono run = %q, want %q", spans[1].Text, "f()")
	}
}

func TestLineSpansCombineMonoWithSuperAndLinks(t *testing.T) {
	styled := []styledPiece{
		styledAt("x", 100, true, false),
		styledAt("2", 105, true, true),
		styledAt(" ", 110, false, false),
		styledAt("y", 115, false, false),
	}
	links := []idm.Link{{
		Page: 1,
		Rect: idm.Rect{X0: 99, Y0: 698, X1: 111, Y1: 712},
		Href: "https://example.com/x2",
	}}

	spans := lineSpans(styled, links)
	if got := joinedSpans(spans); got != "x2 y" {
		t.Fatalf("spans describe %q, want %q", got, "x2 y")
	}
	if len(spans) != 3 {
		t.Fatalf("spans = %+v, want 3 runs (x, superscript 2, y)", spans)
	}
	if !spans[0].Mono || spans[0].Href != "https://example.com/x2" {
		t.Errorf("span[0] = %+v, want mono link", spans[0])
	}
	if !spans[1].Mono || !spans[1].Super || spans[1].Href != "https://example.com/x2" {
		t.Errorf("span[1] = %+v, want mono superscript link", spans[1])
	}
	if spans[2].Mono || spans[2].Href != "" {
		t.Errorf("span[2] = %+v, want plain prose", spans[2])
	}
}

func TestMonoBlockKeepsSpansNilUntilLinksForceThem(t *testing.T) {
	chars, metrics := placedRun("x = 1", 72, 700, 5.5, 7.98, 4.8, "CourierStd", 0x80004)
	lines := buildLinesWithMetrics(chars, metrics)
	if len(lines) != 1 || !lines[0].mono {
		t.Fatalf("lines = %+v, want one mono line", lines)
	}

	plain := blocksFromLines(lines, 1, nil)
	if plain[0].Spans != nil {
		t.Errorf("mono-only spans emitted for a mono block: %+v", plain[0].Spans)
	}

	links := []idm.Link{{
		Page: 1,
		Rect: idm.Rect{X0: 68, Y0: 698, X1: 110, Y1: 712},
		Href: "https://example.com/code",
	}}
	linked := blocksFromLines(lines, 1, links)
	if len(linked[0].Spans) == 0 {
		t.Fatal("spans nil with a link on a mono block, want mono link spans")
	}
	if got := joinedSpans(linked[0].Spans); got != linked[0].Text {
		t.Errorf("spans describe %q, text is %q", got, linked[0].Text)
	}
	for i, span := range linked[0].Spans {
		if !span.Mono {
			t.Errorf("span[%d] = %+v, want Mono true on a wholly mono block", i, span)
		}
	}
}

func TestLineSpansSplitAWordWithoutMovingASpace(t *testing.T) {
	// "wand1" with the marker attached: the runs split inside the word, so the
	// text must come back exactly, with no space invented at the boundary.
	styled := []styledPiece{
		{text: "w", box: idm.Rect{X0: 100, Y0: 700, X1: 104, Y1: 710}},
		{text: "a", box: idm.Rect{X0: 104, Y0: 700, X1: 108, Y1: 710}},
		{text: "n", box: idm.Rect{X0: 108, Y0: 700, X1: 112, Y1: 710}},
		{text: "d", box: idm.Rect{X0: 112, Y0: 700, X1: 116, Y1: 710}},
		{text: "1", box: idm.Rect{X0: 116, Y0: 703, X1: 119, Y1: 709}, super: true},
	}

	spans := lineSpans(styled, nil)
	if got := joinedSpans(spans); got != "wand1" {
		t.Fatalf("spans describe %q, want %q", got, "wand1")
	}
	if len(spans) != 2 || !spans[1].Super {
		t.Fatalf("spans = %+v, want the marker split off", spans)
	}
}

func TestLineSpansCarryTheLinkUnderTheText(t *testing.T) {
	styled := []styledPiece{
		{text: "S", box: idm.Rect{X0: 100, Y0: 700, X1: 104, Y1: 710}},
		{text: "e", box: idm.Rect{X0: 104, Y0: 700, X1: 108, Y1: 710}},
		{text: "e", box: idm.Rect{X0: 108, Y0: 700, X1: 112, Y1: 710}},
		{text: " ", box: idm.Rect{X0: 112, Y0: 700, X1: 115, Y1: 710}},
		{text: "u", box: idm.Rect{X0: 115, Y0: 700, X1: 119, Y1: 710}},
		{text: "s", box: idm.Rect{X0: 119, Y0: 700, X1: 123, Y1: 710}},
	}
	links := []idm.Link{{
		Page: 1,
		Rect: idm.Rect{X0: 114, Y0: 698, X1: 124, Y1: 712},
		Href: "https://example.com/us",
	}}

	spans := lineSpans(styled, links)
	if got := joinedSpans(spans); got != "See us" {
		t.Fatalf("spans describe %q", got)
	}
	if len(spans) != 2 || spans[0].Href != "" || spans[1].Href != "https://example.com/us" {
		t.Fatalf("spans = %+v, want the link on the word only", spans)
	}
}

func TestLineSpansTurnAnInternalLinkIntoAPageReference(t *testing.T) {
	styled := []styledPiece{
		{text: "p", box: idm.Rect{X0: 100, Y0: 700, X1: 104, Y1: 710}},
		{text: " ", box: idm.Rect{X0: 104, Y0: 700, X1: 107, Y1: 710}},
		{text: "4", box: idm.Rect{X0: 107, Y0: 700, X1: 111, Y1: 710}},
		{text: "2", box: idm.Rect{X0: 111, Y0: 700, X1: 115, Y1: 710}},
	}
	links := []idm.Link{{
		Page:       1,
		Rect:       idm.Rect{X0: 106, Y0: 698, X1: 116, Y1: 712},
		TargetPage: 42,
	}}

	spans := lineSpans(styled, links)
	if got := joinedSpans(spans); got != "p 42" {
		t.Fatalf("spans describe %q", got)
	}
	if len(spans) != 2 || spans[1].Href != "#page-42" {
		t.Fatalf("spans = %+v, want the page reference", spans)
	}
}

func TestSafeHrefKeepsOnlySchemesABookCanOffer(t *testing.T) {
	good := map[string]string{
		"https://example.com":     "https://example.com",
		"http://example.com":      "http://example.com",
		"mailto:me@example.com":   "mailto:me@example.com",
		"  https://example.com  ": "https://example.com",
	}
	for in, want := range good {
		if got, ok := safeHref(in); !ok || got != want {
			t.Errorf("safeHref(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}

	bad := []string{
		"javascript:alert(1)",
		"JavaScript:alert(1)",
		"data:text/html;base64,PHNjcmlwdD4=",
		"file:///etc/passwd",
		"#page-12",
		"chapter-002.xhtml",
		"",
	}
	for _, in := range bad {
		if got, ok := safeHref(in); ok {
			t.Errorf("safeHref(%q) = %q, want rejected", in, got)
		}
	}
}

func TestGapSplitsNearBoundary(t *testing.T) {
	tests := []struct {
		name   string
		gap    float64
		height float64
		emSize float64
		want   bool
	}{
		{name: "just under 2em", gap: 20 - 0.01, height: 50, emSize: 10, want: false},
		{name: "exactly 2em", gap: 20, height: 50, emSize: 10, want: false},
		{name: "just over 2em", gap: 20 + 0.01, height: 50, emSize: 10, want: true},
		{name: "2.5em", gap: 25, height: 50, emSize: 10, want: true},
		{name: "old rule just over", gap: 20.01, height: 10, emSize: 0, want: true},
		{name: "old rule boundary", gap: 20, height: 10, emSize: 0, want: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := gapSplits(tc.gap, tc.height, tc.emSize); got != tc.want {
				t.Errorf("gapSplits(%v, %v, %v) = %v, want %v", tc.gap, tc.height, tc.emSize, got, tc.want)
			}
		})
	}
}

func TestBuildLinesSplitsOnlyPastTwoEm(t *testing.T) {
	// Two 10pt glyphs at the same baseline; the piece-box gap is shifted to
	// just under, at, and past 2*EmSize = 20pt.
	tests := []struct {
		name      string
		gap       float64
		wantLines int
	}{
		{name: "under 2em", gap: 20 - 0.01, wantLines: 1},
		{name: "exactly 2em", gap: 20, wantLines: 1},
		{name: "over 2em", gap: 20 + 0.01, wantLines: 2},
		{name: "2.5em", gap: 25, wantLines: 2},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			chars, metrics := placedRun("ab", 72, 700, 8, 10, 10, "Helvetica", 0)
			shift := tc.gap - chars[1].PointPosition.Left + chars[0].PointPosition.Right
			chars[1].PointPosition.Left += shift
			chars[1].PointPosition.Right += shift
			metrics[1].originX += shift
			metrics[1].loose.X0 += shift
			metrics[1].loose.X1 += shift
			lines := buildLinesWithMetrics(chars, metrics)
			if len(lines) != tc.wantLines {
				t.Fatalf("got %d lines, want %d: %+v", len(lines), tc.wantLines, lines)
			}
			if tc.wantLines == 1 && lines[0].text != "a b" {
				t.Errorf("text = %q, want %q", lines[0].text, "a b")
			}
		})
	}
}

func TestClusterByBaselineUsesEachLinesOwnEmSize(t *testing.T) {
	// A no-newline page: heading line at y=700 (cap height 8.68, rendered
	// 12.48) above a long body line at y=680. The page-wide cap height would be
	// 28.68 and reject the heading's em size, splitting the 19pt gap.
	c1, m1 := placedRun("2.2", 72, 700, 8.68, 12.48, 6.24, "NewBaskerville-Roman", 0x80004)
	c2, m2 := placedRun("Tokenizing text", 72+3*6.24+19, 700, 8.68, 12.48, 6.24, "NewBaskerville-Roman", 0x80004)
	chars, metrics := appendPlaced(c1, m1, c2, m2)
	body := "This body line is long enough that its baseline wins the mode over the short heading line above it on the page."
	c3, m3 := placedRun(body, 72, 680, 7, 10, 4.2, "NewBaskerville-Roman", 0x80004)
	chars, metrics = appendPlaced(chars, metrics, c3, m3)

	lines := buildLinesWithMetrics(chars, metrics)
	if len(lines) != 2 {
		t.Fatalf("got %d lines, want 2: %+v", len(lines), lines)
	}
	if want := "2.2 Tokenizing text"; lines[0].text != want {
		t.Errorf("heading text = %q, want %q", lines[0].text, want)
	}
	if lines[0].emSize != 12.48 {
		t.Errorf("heading emSize = %v, want 12.48", lines[0].emSize)
	}
	if lines[1].text != body {
		t.Errorf("body text = %q, want %q", lines[1].text, body)
	}
}

func metricPiecesAt(text string, startX, advance, inkW, inkH, rendered float64) []piece {
	runes := []rune(text)
	metrics := make([]charMetrics, len(runes))
	pieces := make([]piece, 0, len(runes))
	x := startX
	for i, r := range runes {
		metrics[i] = charMetrics{
			originX:      x,
			loose:        idm.Rect{X0: x, Y0: 100, X1: x + advance, Y1: 100 + inkH},
			renderedSize: rendered,
		}
		pieces = append(pieces, piece{text: string(r), box: idm.Rect{X0: x, Y0: 100, X1: x + inkW, Y1: 100 + inkH}, metrics: &metrics[i]})
		x += advance
	}
	return pieces
}

func TestSplitRunByGapUsesCandidateEmSizeInMixedSizeRun(t *testing.T) {
	// A big two-glyph heading (rendered 20pt, cap 20pt) beside a small pair
	// (rendered 10pt, cap 7pt) separated by a 38pt gap. The whole run's em is
	// untrusted, and the old 2*height rule keeps them together; per-side em
	// sizes split the columns.
	run := append(metricPiecesAt("AB", 100, 12, 10, 20, 20), metricPiecesAt("cd", 160, 6, 5, 7, 10)...)

	lines := splitRunByGap(run)
	if len(lines) != 2 {
		t.Fatalf("got %d lines, want 2: %+v", len(lines), lines)
	}
	if lines[0].text != "AB" || lines[1].text != "cd" {
		t.Errorf("texts = %q, %q; want AB, cd", lines[0].text, lines[1].text)
	}
	if lines[0].emSize != 20 || lines[1].emSize != 10 {
		t.Errorf("em sizes = %v, %v; want 20, 10", lines[0].emSize, lines[1].emSize)
	}
}

func TestSplitRunByGapTrustedNoSplitBeatsLegacyInk(t *testing.T) {
	// Large pieces (cap 20, rendered 20), then small pieces (cap 7, rendered
	// 10), with a 15pt gap between two small pieces. Both sides of that gap
	// have trusted em sizes (min 10pt, so 2*min is 20pt) and the gap is under
	// it; the legacy 2*height ink rule (14pt) must not override that no-split.
	run := append(metricPiecesAt("ABC", 100, 12, 10, 20, 20), metricPiecesAt("ab", 136, 6, 5, 7, 10)...)
	run = append(run, metricPiecesAt("cd", 162, 6, 5, 7, 10)...)

	lines := splitRunByGap(run)
	if len(lines) != 1 {
		t.Fatalf("got %d lines, want 1: %+v", len(lines), lines)
	}
	if lines[0].text != "ABCab cd" {
		t.Errorf("text = %q, want %q", lines[0].text, "ABCab cd")
	}
}

func TestMonoLineTrimsSpacesFromTextAndBox(t *testing.T) {
	chars, metrics := placedRun(" a ", 72, 700, 5.5, 7.98, 4.8, "CourierStd", 0x80004)
	lines := buildLinesWithMetrics(chars, metrics)
	if len(lines) != 1 {
		t.Fatalf("got %d lines, want 1: %+v", len(lines), lines)
	}
	l := lines[0]
	if l.text != "a" {
		t.Errorf("text = %q, want %q", l.text, "a")
	}
	// placedRun's 'a' ink box: x 72+4.8=76.8 .. 76.8+4.8*0.8=80.64.
	wantBox := idm.Rect{X0: 76.8, Y0: 700, X1: 80.64, Y1: 705.5}
	if math.Abs(l.box.X0-wantBox.X0) > 1e-4 || math.Abs(l.box.Y0-wantBox.Y0) > 1e-4 ||
		math.Abs(l.box.X1-wantBox.X1) > 1e-4 || math.Abs(l.box.Y1-wantBox.Y1) > 1e-4 {
		t.Errorf("box = %+v, want %+v (trimmed spaces must not widen the box)", l.box, wantBox)
	}
	blocks := blocksFromLines(lines, 1, nil)
	if blocks[0].BBox != l.box {
		t.Errorf("block BBox = %+v, want trimmed line box %+v", blocks[0].BBox, l.box)
	}
}

func TestNonMonoMetricsTrimEdgeSpacesFromBox(t *testing.T) {
	// Metrics threshold keeps leading/trailing real space glyphs attached.
	// The block box must start at the first non-space glyph, while FontSize
	// still measures the base sequence and the fallback path keeps the base
	// box including the spaces.
	chars, metrics := placedRun(" a ", 72, 700, 8, 10, 10, "Helvetica", 0)
	lines := buildLinesWithMetrics(chars, metrics)
	if len(lines) != 1 {
		t.Fatalf("got %d lines, want 1: %+v", len(lines), lines)
	}
	l := lines[0]
	if l.text != "a" {
		t.Errorf("text = %q, want %q", l.text, "a")
	}
	// placedRun with advance 10: space 72..75, 'a' 82..90, space 92..95.
	wantBox := idm.Rect{X0: 82, Y0: 700, X1: 90, Y1: 708}
	if l.box != wantBox {
		t.Errorf("metrics box = %+v, want %+v", l.box, wantBox)
	}
	if l.fontSize != 8 {
		t.Errorf("fontSize = %v, want 8 (measured on the full base sequence)", l.fontSize)
	}

	old := buildLines(chars)
	if len(old) != 1 {
		t.Fatalf("fallback got %d lines, want 1", len(old))
	}
	wantOldBox := idm.Rect{X0: 72, Y0: 700, X1: 95, Y1: 708}
	if old[0].box != wantOldBox {
		t.Errorf("fallback box = %+v, want base box %+v", old[0].box, wantOldBox)
	}
}

func TestWordSpaceCountRoundsAndClamps(t *testing.T) {
	prev := piece{metrics: &charMetrics{loose: idm.Rect{X0: 0, Y0: 0, X1: 0, Y1: 10}}}
	tests := []struct {
		name string
		gap  float64
		want int
	}{
		{name: "1.4 advances rounds down", gap: 14, want: 1},
		{name: "1.6 advances rounds up", gap: 16, want: 2},
		{name: "2.4 advances", gap: 24, want: 2},
		{name: "2.6 advances", gap: 26, want: 3},
		{name: "tiny positive gap clamps to one", gap: 0.1, want: 1},
		{name: "zero gap", gap: 0, want: 1},
		{name: "negative gap", gap: -5, want: 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			next := piece{metrics: &charMetrics{originX: tc.gap}}
			if got := wordSpaceCount(prev, next, 10); got != tc.want {
				t.Errorf("wordSpaceCount(gap=%v, advance=10) = %d, want %d", tc.gap, got, tc.want)
			}
		})
	}
}

func TestWideGapBeforeRealSpaceKeepsLinkSpan(t *testing.T) {
	// The gap between "word" and the real space glyph is wider than the old
	// word-break threshold. A synthetic space must not be inserted before the
	// real space, or the styled text has two spaces while the line text has
	// one and blocksFromLines drops the link span.
	var chars []*responses.GetPageTextStructuredChar
	chars = append(chars, run("word", 100, 700, 10)...) // x 100..120
	chars = append(chars, char(" ", 135, 700, 135, 700))
	chars = append(chars, run("next", 140, 700, 10)...)

	lines := buildLines(chars)
	if len(lines) != 1 {
		t.Fatalf("got %d lines, want 1: %+v", len(lines), lines)
	}
	if lines[0].text != "word next" {
		t.Fatalf("text = %q, want %q", lines[0].text, "word next")
	}
	spaces := 0
	for _, p := range lines[0].styled {
		if isSpace(p.text) {
			spaces++
		}
	}
	if spaces != 1 {
		t.Fatalf("styled has %d space pieces, want 1 (no synthetic space before the real one)", spaces)
	}

	links := []idm.Link{{
		Page: 1,
		Rect: idm.Rect{X0: 98, Y0: 698, X1: 165, Y1: 712},
		Href: "https://example.com/next",
	}}
	blocks := blocksFromLines(lines, 1, links)
	if len(blocks[0].Spans) == 0 {
		t.Fatal("spans dropped for a wide gap before a real space glyph")
	}
	if got := joinedSpans(blocks[0].Spans); got != blocks[0].Text {
		t.Errorf("spans describe %q, text is %q", got, blocks[0].Text)
	}
	foundLink := false
	for _, s := range blocks[0].Spans {
		if s.Href == "https://example.com/next" {
			foundLink = true
		}
	}
	if !foundLink {
		t.Errorf("link span missing: %+v", blocks[0].Spans)
	}
}
