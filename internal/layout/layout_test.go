package layout

import (
	"reflect"
	"strings"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

func page(n int) idm.Page {
	return idm.Page{
		Number: n, Width: 595, Height: 842,
		Provenance: idm.ProvenanceDigital, TextCoverage: 0.4,
	}
}

func block(text string, pageNo int, x0, y0, x1, y1 float64) idm.Block {
	return idm.Block{
		Kind:       idm.KindParagraph,
		Text:       text,
		Page:       pageNo,
		BBox:       idm.Rect{X0: x0, Y0: y0, X1: x1, Y1: y1},
		Confidence: 1,
		FontSize:   y1 - y0,
	}
}

func texts(blocks []idm.Block) []string {
	out := make([]string, len(blocks))
	for i, b := range blocks {
		out[i] = b.Text
	}
	return out
}

func document(pages int, blocks ...idm.Block) idm.Document {
	doc := idm.Document{
		Meta:   idm.Metadata{Title: "Test", Language: "en"},
		Blocks: blocks,
	}
	for i := 1; i <= pages; i++ {
		doc.Pages = append(doc.Pages, page(i))
	}
	return doc
}

func TestSingleColumnSortsTopDown(t *testing.T) {
	doc := document(1,
		block("third", 1, 72, 500, 520, 510),
		block("first", 1, 72, 700, 520, 710),
		block("second", 1, 72, 600, 520, 610),
	)

	got := texts(Apply(doc).Blocks)
	want := []string{"first", "second", "third"}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("order = %v, want %v", got, want)
	}
}

func TestTwoColumnsReadLeftFirst(t *testing.T) {
	// Content-stream order alternates between columns, which is exactly the
	// failure this stage exists to fix.
	doc := document(1,
		block("L1", 1, 72, 700, 280, 712),
		block("R1", 1, 320, 700, 530, 712),
		block("L2", 1, 72, 680, 280, 692),
		block("R2", 1, 320, 680, 530, 692),
		block("L3", 1, 72, 660, 280, 672),
		block("R3", 1, 320, 660, 530, 672),
	)

	out := Apply(doc)
	got := texts(out.Blocks)
	want := []string{"L1", "L2", "L3", "R1", "R2", "R3"}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("order = %v, want %v", got, want)
	}

	for _, b := range out.Blocks {
		if b.Text[0] == 'L' && b.Column != 0 {
			t.Errorf("%s is in column %d, want 0", b.Text, b.Column)
		}
		if b.Text[0] == 'R' && b.Column != 1 {
			t.Errorf("%s is in column %d, want 1", b.Text, b.Column)
		}
	}
}

func TestSpanningBlockKeepsItsPlace(t *testing.T) {
	doc := document(1,
		block("L1", 1, 72, 660, 280, 672),
		block("R1", 1, 320, 660, 530, 672),
		block("Title", 1, 72, 700, 530, 720), // spans the gutter
		block("L2", 1, 72, 640, 280, 652),
		block("R2", 1, 320, 640, 530, 652),
	)

	got := texts(Apply(doc).Blocks)
	want := []string{"Title", "L1", "L2", "R1", "R2"}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("order = %v, want %v", got, want)
	}
}

func TestNoGutterWithoutTextOnBothSides(t *testing.T) {
	// One indented block looks like a gap but there is nothing to its right.
	doc := document(1,
		block("first", 1, 72, 700, 520, 712),
		block("indented", 1, 200, 680, 400, 692),
		block("third", 1, 72, 660, 520, 672),
	)

	for _, b := range Apply(doc).Blocks {
		if b.Column != 0 {
			t.Errorf("%q is in column %d, want a single column", b.Text, b.Column)
		}
	}
}

func TestFurnitureIsDetected(t *testing.T) {
	var blocks []idm.Block
	for p := 1; p <= 4; p++ {
		blocks = append(blocks,
			block("The Long Road", p, 72, 800, 300, 810),
			block("Body text.", p, 72, 600, 520, 612),
			block(pageNumberText(p), p, 300, 30, 320, 40),
		)
	}
	// A one-off line at the top must survive.
	blocks = append(blocks, block("Preface", 1, 72, 780, 200, 790))

	out := Apply(document(4, blocks...))

	var headers, footers, body int
	for _, b := range out.Blocks {
		switch b.Kind {
		case idm.KindHeader:
			headers++
		case idm.KindFooter:
			footers++
		default:
			body++
		}
	}

	if headers != 4 {
		t.Errorf("headers = %d, want 4", headers)
	}
	if footers != 4 {
		t.Errorf("footers = %d, want 4", footers)
	}
	// Four body lines plus the unique "Preface".
	if body != 5 {
		t.Errorf("body blocks = %d, want 5", body)
	}

	for _, b := range out.Blocks {
		if b.Text == "Preface" && b.Kind.IsFurniture() {
			t.Error("a line that appears on one page was removed as furniture")
		}
	}
}

func TestFurnitureNeedsRepeatedText(t *testing.T) {
	var blocks []idm.Block
	for p := 1; p <= 4; p++ {
		blocks = append(blocks,
			block("Page heading "+string(rune('A'+p-1)), p, 72, 800, 300, 810),
			block("Body text.", p, 72, 600, 520, 612),
		)
	}

	out := Apply(document(4, blocks...))
	for _, b := range out.Blocks {
		if b.Kind.IsFurniture() {
			t.Errorf("%q was removed but never repeats", b.Text)
		}
	}
}

func TestDistinctEmptyFiguresInEdgeBandSurvive(t *testing.T) {
	var blocks []idm.Block
	for p := 1; p <= 6; p++ {
		blocks = append(blocks,
			idm.Block{
				Kind:       idm.KindFigure,
				Page:       p,
				BBox:       idm.Rect{X0: 72, Y0: 780, X1: 272, Y1: 820},
				Confidence: 1,
				Image: &idm.Image{
					Data:      []byte{byte(p), 'f', 'i', 'g'},
					MediaType: "image/png",
				},
			},
			block("Body text.", p, 72, 400, 520, 412),
		)
	}

	out := Apply(document(6, blocks...))

	figures := 0
	for _, b := range out.Blocks {
		if b.Kind == idm.KindFigure {
			figures++
		}
		if b.Kind.IsFurniture() {
			t.Errorf("distinct figure on page %d was marked %s", b.Page, b.Kind)
		}
	}
	if figures != 6 {
		t.Errorf("figure blocks = %d, want 6", figures)
	}
}

func TestDistinctFigureCaptionsMatchingOutlineTitleSurvive(t *testing.T) {
	var blocks []idm.Block
	for p := 1; p <= 4; p++ {
		blocks = append(blocks,
			idm.Block{
				Kind:       idm.KindFigure,
				Text:       "Attention",
				Page:       p,
				BBox:       idm.Rect{X0: 72, Y0: 780, X1: 272, Y1: 820},
				Confidence: 1,
				Image: &idm.Image{
					Data:      []byte{byte(p), 'f', 'i', 'g'},
					MediaType: "image/png",
				},
			},
			block("Body text.", p, 72, 400, 520, 412),
		)
	}

	doc := document(4, blocks...)
	doc.Outline = []idm.OutlineEntry{
		{Title: "Attention", Page: 1, Level: 1, Y: 820},
	}

	out := Apply(doc)

	figures := 0
	for _, b := range out.Blocks {
		if b.Kind == idm.KindFigure {
			figures++
			if b.Text != "Attention" {
				t.Errorf("figure caption = %q, want %q", b.Text, "Attention")
			}
		}
		if b.Kind.IsFurniture() {
			t.Errorf("distinct figure on page %d was marked %s", b.Page, b.Kind)
		}
	}
	if figures != 4 {
		t.Errorf("figure blocks = %d, want 4", figures)
	}
}

func TestRepeatedLogoWithOutlineTitleCaptionIsFurniture(t *testing.T) {
	logo := []byte("\x89PNG\r\n\x1a\nlogo-bytes")
	var blocks []idm.Block
	var outline []idm.OutlineEntry
	for p := 1; p <= 4; p++ {
		blocks = append(blocks,
			idm.Block{
				Kind:       idm.KindFigure,
				Text:       "Attention",
				Page:       p,
				BBox:       idm.Rect{X0: 72, Y0: 780, X1: 132, Y1: 820},
				Confidence: 1,
				Image:      &idm.Image{Data: logo, MediaType: "image/png"},
			},
			block("Body text.", p, 72, 400, 520, 412),
		)
		outline = append(outline, idm.OutlineEntry{
			Title: "Attention", Page: p, Level: 1, Y: 820,
		})
	}

	doc := document(4, blocks...)
	doc.Outline = outline

	out := Apply(doc)

	headers, figures := 0, 0
	for _, b := range out.Blocks {
		switch b.Kind {
		case idm.KindHeader:
			headers++
		case idm.KindFigure:
			figures++
		}
	}
	if headers != 4 {
		t.Errorf("headers = %d, want 4 (the repeated logo)", headers)
	}
	if figures != 0 {
		t.Errorf("figures = %d, want 0", figures)
	}
}

func TestFiguresWithoutImageDataAreNeverFurniture(t *testing.T) {
	var blocks []idm.Block
	for p := 1; p <= 4; p++ {
		img := &idm.Image{MediaType: "image/png"}
		if p%2 == 0 {
			img = nil
		}
		blocks = append(blocks,
			idm.Block{
				Kind:       idm.KindFigure,
				Page:       p,
				BBox:       idm.Rect{X0: 72, Y0: 780, X1: 272, Y1: 820},
				Confidence: 1,
				Image:      img,
			},
			block("Body text.", p, 72, 400, 520, 412),
		)
	}

	out := Apply(document(4, blocks...))

	figures := 0
	for _, b := range out.Blocks {
		if b.Kind == idm.KindFigure {
			figures++
		}
		if b.Kind.IsFurniture() {
			t.Errorf("figure without image data on page %d was marked %s", b.Page, b.Kind)
		}
	}
	if figures != 4 {
		t.Errorf("figure blocks = %d, want 4", figures)
	}
}

func TestRepeatedLogoFigureInEdgeBandIsFurniture(t *testing.T) {
	logo := []byte("\x89PNG\r\n\x1a\nlogo-bytes")
	var blocks []idm.Block
	for p := 1; p <= 4; p++ {
		blocks = append(blocks,
			idm.Block{
				Kind:       idm.KindFigure,
				Page:       p,
				BBox:       idm.Rect{X0: 72, Y0: 780, X1: 132, Y1: 830},
				Confidence: 1,
				Image:      &idm.Image{Data: logo, MediaType: "image/png"},
			},
			block("Body text.", p, 72, 400, 520, 412),
		)
	}

	out := Apply(document(4, blocks...))

	headers, figures := 0, 0
	for _, b := range out.Blocks {
		switch b.Kind {
		case idm.KindHeader:
			headers++
		case idm.KindFigure:
			figures++
		}
	}
	if headers != 4 {
		t.Errorf("headers = %d, want 4 (the repeated logo)", headers)
	}
	if figures != 0 {
		t.Errorf("figures = %d, want 0", figures)
	}
}

func TestTablesAreNeverFurniture(t *testing.T) {
	var blocks []idm.Block
	for p := 1; p <= 4; p++ {
		blocks = append(blocks,
			idm.Block{
				Kind:       idm.KindTable,
				Page:       p,
				BBox:       idm.Rect{X0: 72, Y0: 780, X1: 300, Y1: 820},
				Confidence: 1,
				Table:      &idm.TableGrid{Cells: [][]string{{"a", "b"}}},
			},
			block("Body text.", p, 72, 400, 520, 412),
		)
	}

	out := Apply(document(4, blocks...))

	tables := 0
	for _, b := range out.Blocks {
		if b.Kind == idm.KindTable {
			tables++
		}
		if b.Kind.IsFurniture() {
			t.Errorf("table on page %d was marked %s", b.Page, b.Kind)
		}
	}
	if tables != 4 {
		t.Errorf("table blocks = %d, want 4", tables)
	}
}

func TestFurnitureNotDetectedInShortDocuments(t *testing.T) {
	var blocks []idm.Block
	for p := 1; p <= 2; p++ {
		blocks = append(blocks,
			block("The Long Road", p, 72, 800, 300, 810),
			block("Body text.", p, 72, 600, 520, 612),
		)
	}

	out := Apply(document(2, blocks...))
	for _, b := range out.Blocks {
		if b.Kind.IsFurniture() {
			t.Errorf("%q was removed from a two-page document", b.Text)
		}
	}
}

func TestApplyKeepsPagesOrderedAndValid(t *testing.T) {
	doc := document(2,
		block("p2 b", 2, 72, 600, 520, 612),
		block("p1 a", 1, 72, 600, 520, 612),
	)

	out := Apply(doc)
	if err := out.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}

	got := texts(out.Blocks)
	want := []string{"p1 a", "p2 b"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("order = %v, want %v", got, want)
	}
}

// TestApplyPreservesEveryFieldExceptBlocks walks the struct so a field added
// later is covered without anyone remembering to update this test.
func TestApplyPreservesEveryFieldExceptBlocks(t *testing.T) {
	doc := document(1, block("body", 1, 72, 600, 520, 612))
	doc.Meta = idm.Metadata{
		Title: "The Long Road", Authors: []string{"A. Author"}, Language: "en",
		Publisher: "Tool Factory", Subject: "Subject", SourceHash: "abc",
		SourceName: "book.pdf",
	}
	doc.Outline = []idm.OutlineEntry{{Title: "One", Page: 1, Level: 1}}

	out := Apply(doc)

	before := reflect.ValueOf(doc)
	after := reflect.ValueOf(out)
	for i := 0; i < before.NumField(); i++ {
		name := before.Type().Field(i).Name
		if name == "Blocks" {
			continue
		}
		if !reflect.DeepEqual(before.Field(i).Interface(), after.Field(i).Interface()) {
			t.Errorf("Apply changed or dropped %q", name)
		}
	}
}

func TestApplyKeepsTheOutline(t *testing.T) {
	doc := document(2,
		block("p1", 1, 72, 600, 520, 612),
		block("p2", 2, 72, 600, 520, 612),
	)
	doc.Outline = []idm.OutlineEntry{{Title: "Chapter One", Page: 1, Level: 1}}

	out := Apply(doc)
	if len(out.Outline) != 1 || out.Outline[0].Title != "Chapter One" {
		t.Fatalf("outline = %+v, want it preserved", out.Outline)
	}
}

func TestApplyDoesNotMutateInput(t *testing.T) {
	doc := document(1,
		block("second", 1, 72, 600, 520, 612),
		block("first", 1, 72, 700, 520, 712),
	)
	before := append([]idm.Block(nil), doc.Blocks...)

	Apply(doc)

	if !reflect.DeepEqual(doc.Blocks, before) {
		t.Error("Apply modified the caller's blocks")
	}
}

func TestMaskDigits(t *testing.T) {
	tests := []struct{ in, want string }{
		{"42", "#"},
		{"Page 42", "page #"},
		{"Chapter 7 - The Road", "chapter # - the road"},
		{"iv", "#"},
		{"VII", "#"},
		{"xxxix", "#"},
		{"civil", "civil"},
		{"mix", "mix"},
		{"iiii", "iiii"},
		{"xl", "xl"},
		{"  spaced   out  ", "spaced out"},
	}

	for _, tt := range tests {
		if got := maskDigits(tt.in); got != tt.want {
			t.Errorf("maskDigits(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func pageNumberText(n int) string {
	return string([]byte{byte('0' + n)})
}

func TestRightAlignedDatesStayWithTheirEntries(t *testing.T) {
	// A résumé: one column of entries with a narrow, right-aligned date strip.
	// The dates must not be swept to the end of the page as a second column:
	// each reads with its own entry, after the employer, as it does when the
	// date is split into two blocks (TestAMarginStripReadsWithTheHeaderNotAfterTheBody).
	doc := document(1,
		block("Software Engineer", 1, 40, 700, 340, 712),
		block("Sep 2020 – Jan 2022", 1, 480, 700, 555, 712),
		block("LKLoop", 1, 40, 680, 340, 692),
		block("Developed plugins", 1, 60, 660, 340, 672),
		block("IT Consultant", 1, 40, 600, 340, 612),
		block("Aug 2020 – Apr 2022", 1, 480, 600, 555, 612),
		block("Cortex Institute", 1, 40, 580, 340, 592),
	)

	got := texts(Apply(doc).Blocks)
	want := []string{
		"Software Engineer", "LKLoop", "Sep 2020 – Jan 2022",
		"Developed plugins",
		"IT Consultant", "Cortex Institute", "Aug 2020 – Apr 2022",
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("order = %v, want %v", got, want)
	}
}

func TestParallelColumnsInABandReadColumnWise(t *testing.T) {
	// The invoice's header: a label and its value on the left, a label and
	// an address on the right, sharing lines. The columns read whole, so
	// each label keeps its value.
	doc := document(1,
		block("Invoice Date:", 1, 46, 668.6, 111.3, 676.7),
		block("12 November, 2026", 1, 45.8, 651.8, 141.1, 661.4),
		block("INVOICE TO", 1, 308.7, 668.6, 371.7, 676.4),
		block("Artin (PVT) Ltd", 1, 308.4, 652.7, 383.6, 662.3),
		block("26/7A", 1, 308.9, 636.8, 336.6, 645.9),
		block("1st Lane", 1, 308.6, 622.8, 348.0, 630.6),
	)

	got := texts(Apply(doc).Blocks)
	want := []string{
		"Invoice Date:", "12 November, 2026",
		"INVOICE TO", "Artin (PVT) Ltd", "26/7A", "1st Lane",
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("order = %v, want %v", got, want)
	}
}

func TestPairedCellsReadRowByRow(t *testing.T) {
	// The invoice's totals: each label shares its line with its value. The
	// pairs read together, not all labels then all values.
	// The page's text sits at the margin above; the totals box floats below
	// it, aligned with the table's amount column.
	doc := document(1,
		block("10 November, 2026", 1, 45.8, 177.8, 144.2, 187.4),
		block("New Code Changes Review", 1, 167.4, 177.4, 306.7, 187.6),
		block("LKR 1,500.00", 1, 472.8, 177.8, 540.2, 187.4),
		block("Sub Total", 1, 318.3, 130.8, 367.1, 138.7),
		block("LKR 15,000.00", 1, 474.2, 128.9, 549.4, 138.7),
		block("Total Amount", 1, 318.2, 94.1, 389.6, 101.8),
		block("LKR 15,000.00", 1, 474.0, 92.1, 549.5, 101.9),
	)

	got := texts(Apply(doc).Blocks)
	want := []string{
		"10 November, 2026", "New Code Changes Review", "LKR 1,500.00",
		"Sub Total", "LKR 15,000.00",
		"Total Amount", "LKR 15,000.00",
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("order = %v, want %v", got, want)
	}
}

func TestSideBySideEntriesReadColumnWise(t *testing.T) {
	// The CV's education: two degree entries side by side, each several
	// lines, with the section heading over the left one. Reading line by
	// line would interleave the two degrees.
	doc := document(1,
		block("EDUCATION", 1, 35.8, 600.1, 109.1, 609.7),
		block("BEng (Hons) in Software Engineering", 1, 34.6, 568.6, 225.8, 580.2),
		block("London Metropolitan University (UK)", 1, 34.7, 554.8, 218.1, 566.3),
		block("First Class", 1, 34.7, 542.1, 85.8, 550.3),
		block("Level 5 Pearson BTEC HND in Computing", 1, 300.6, 569.7, 513.7, 580.3),
		block("(Software Engineering)", 1, 300.3, 554.7, 420.9, 566.3),
		block("Pearson (formerly Edexcel)", 1, 300.6, 539.8, 436.8, 551.3),
	)

	got := texts(Apply(doc).Blocks)
	want := []string{
		"EDUCATION",
		"BEng (Hons) in Software Engineering",
		"London Metropolitan University (UK)",
		"First Class",
		"Level 5 Pearson BTEC HND in Computing",
		"(Software Engineering)",
		"Pearson (formerly Edexcel)",
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("order = %v, want %v", got, want)
	}
}

func TestAMarginStripReadsWithTheHeaderNotAfterTheBody(t *testing.T) {
	// A résumé entry: title and employer at the margin, duties indented
	// below them, dates in a narrow strip beside the title. The dates read
	// with the entry — after the employer, before the duties — not after
	// every line of the body.
	doc := document(1,
		block("Junior Web Developer (Freelance)", 1, 33, 511.3, 216.4, 522.8),
		block("LKLoop", 1, 33, 495.1, 70.2, 504.7),
		block("Developed custom themes and plugins", 1, 52.4, 476.2, 374.1, 487.4),
		block("Developed dashboards using bootstrap", 1, 52.4, 461.2, 304.3, 472.0),
		block("Sep 2020 -", 1, 446.3, 511.3, 506.1, 522.2),
		block("Jan 2022", 1, 509.1, 513.3, 556.7, 522.2),
	)

	got := texts(Apply(doc).Blocks)
	want := []string{
		"Junior Web Developer (Freelance)",
		"LKLoop",
		"Sep 2020 -", "Jan 2022",
		"Developed custom themes and plugins",
		"Developed dashboards using bootstrap",
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("order = %v, want %v", got, want)
	}
}

func TestASingleDateBlockBesideTheTitleReadsAfterTheEmployer(t *testing.T) {
	// Glyph metrics keep "Sep 2020 - Jan 2022" as one block, so the strip
	// beside the title holds a single block. It still marks a gutter, because
	// it shares a line with the left column.
	doc := document(1,
		block("Junior Web Developer (Freelance)", 1, 33, 511.3, 216.4, 522.8),
		block("LKLoop", 1, 33, 495.1, 70.2, 504.7),
		block("Developed custom themes and plugins", 1, 52.4, 476.2, 374.1, 487.4),
		block("Sep 2020 - Jan 2022", 1, 446.3, 511.3, 556.7, 522.2),
	)

	got := texts(Apply(doc).Blocks)
	want := []string{
		"Junior Web Developer (Freelance)",
		"LKLoop",
		"Sep 2020 - Jan 2022",
		"Developed custom themes and plugins",
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("order = %v, want %v", got, want)
	}
}

func TestALoneRightBlockOffEveryLeftLineIsNoGutter(t *testing.T) {
	// A single block on the right that lines up with nothing on the left is
	// not a column: the band reads top-down.
	doc := document(1,
		block("first", 1, 72, 700, 200, 712),
		block("aside", 1, 400, 690, 520, 698),
		block("second", 1, 72, 670, 200, 682),
	)

	got := texts(Apply(doc).Blocks)
	want := []string{"first", "aside", "second"}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("order = %v, want %v", got, want)
	}
}

func TestBlocksOnOneLineReadLeftToRight(t *testing.T) {
	// A label and the link beside it sit a fraction of a point apart in y.
	// A pure top-down sort interleaves them by whichever is the hair higher;
	// the line they share reads left to right.
	doc := document(1,
		block("GitHub -", 1, 46.0, 304.5, 89.1, 313.0),
		block("github.com/kusalkalinga00", 1, 91.0, 302.3, 229.2, 313.5),
		block("LinkedIn -", 1, 46.0, 289.7, 94.6, 298.0),
		block("linkedin.com/in/kusal-kalinga", 1, 97.8, 287.2, 246.4, 298.4),
	)

	got := texts(Apply(doc).Blocks)
	want := []string{
		"GitHub -", "github.com/kusalkalinga00",
		"LinkedIn -", "linkedin.com/in/kusal-kalinga",
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("order = %v, want %v", got, want)
	}
}

func TestFurnitureRepeatedOnConsecutivePagesIsRemoved(t *testing.T) {
	// One real book kept its footer on the first eight pages only, split
	// into a page number and a title; the rest of the book had a merged
	// footer. A global majority test leaves the eight-page variant behind,
	// so consecutive repetition at the page edge has to count.
	var blocks []idm.Block
	for page := 1; page <= 10; page++ {
		blocks = append(blocks, block("Body text.", page, 72, 700, 500, 710))
	}
	for page := 2; page <= 4; page++ {
		blocks = append(blocks,
			block("P a g e | "+string(rune('0'+page)), page, 22, 15, 74, 25),
			block("The Book Title – The Author", page, 90, 15, 343, 25),
		)
	}
	// Two consecutive pages are not a running head.
	blocks = append(blocks,
		block("Only here", 8, 72, 15, 300, 25),
		block("Only here", 9, 72, 15, 300, 25),
	)

	out := Apply(document(10, blocks...))

	furniture := 0
	for _, b := range out.Blocks {
		if b.Kind.IsFurniture() {
			furniture++
		}
	}
	if furniture != 6 {
		t.Errorf("furniture blocks = %d, want 6 (two lines on pages 2-4)", furniture)
	}

	for _, b := range out.Blocks {
		if b.Text == "Only here" && b.Kind.IsFurniture() {
			t.Error("a footer on two pages was removed; three is the threshold")
		}
	}
}

func TestAlternatingRunningHeadsAndFoliosAreRemoved(t *testing.T) {
	// Real books alternate their running heads: the title on verso, the author
	// on recto. Each variant covers only half the pages, and the folio's digits
	// differ every page, so both need masking rather than exact repetition.
	var blocks []idm.Block
	for p := 1; p <= 6; p++ {
		head := "The Great Gatsby"
		if p%2 == 0 {
			head = "F. SCOTT FITZGERALD"
		}
		blocks = append(blocks,
			block(head, p, 200, 800, 380, 810),
			block("Body text on this page.", p, 72, 600, 520, 612),
			block(string(rune('0'+p)), p, 300, 30, 320, 40),
		)
	}

	out := Apply(document(6, blocks...))

	var heads, folios, bodies int
	for _, b := range out.Blocks {
		switch {
		case b.Kind.IsFurniture():
			heads++
		case b.Text == "Body text on this page.":
			bodies++
		case len(b.Text) == 1 && b.Text[0] >= '1' && b.Text[0] <= '9':
			folios++
		}
	}
	if heads == 0 {
		t.Error("no running head was removed")
	}
	if folios != 0 {
		t.Errorf("%d folios survived", folios)
	}
	if bodies != 6 {
		t.Errorf("body blocks = %d, want 6", bodies)
	}
}

func TestContentsDotLeadersBecomeOneLinePerEntry(t *testing.T) {
	blocks := []idm.Block{
		block("Contents", 1, 72, 780, 200, 790),
	}
	// Two contents rows: text, one run per dot, then the right-aligned page
	// number, set two points off the entry's baseline.
	for i, entry := range []struct {
		text string
		page string
		y    float64
	}{
		{"Dedication", "1", 600},
		{"Epigraph", "2", 560},
	} {
		blocks = append(blocks, block(entry.text, 1, 62, entry.y, 116, entry.y+9))
		x := 124.0
		for x < 348 {
			dot := block(".", 1, x, entry.y, x+2, entry.y+1.1)
			dot.FontSize = 1.1
			blocks = append(blocks, dot)
			x += 6.5
		}
		num := block(". "+entry.page, 1, 358, entry.y+2.7-float64(i), 373, entry.y+9)
		blocks = append(blocks, num)
	}

	out := Apply(document(1, blocks...))

	var entries []idm.Block
	for _, b := range out.Blocks {
		if b.Kind == idm.KindList {
			entries = append(entries, b)
		}
	}
	if len(entries) != 2 {
		t.Fatalf("contents entries = %d, want 2: %v", len(entries), texts(out.Blocks))
	}
	if !strings.HasPrefix(entries[0].Text, "Dedication . . .") || !strings.HasSuffix(entries[0].Text, " 1") {
		t.Errorf("first entry = %q", entries[0].Text)
	}
}

func TestContentsRowJoinsAcrossAWideLeaderGap(t *testing.T) {
	// Alice's contents sets the leader run 15pt after a 9.5pt entry: more than
	// one and a half ems, but still the same line. Judged by the dots' own
	// 1.8pt height the row never joins, and the reader gets a page of dots.
	blocks := []idm.Block{
		block("The Pool of Tears", 1, 54, 471, 150.7, 480.5),
		block("A Caucus-Race", 1, 54, 450, 140, 459),
	}
	x := 165.7
	for x < 340 {
		dot := block(".", 1, x, 471.17, x+2.7, 473)
		dot.FontSize = 1.8
		blocks = append(blocks, dot)
		x += 7.6
	}
	blocks = append(blocks, block(". 20", 1, 340.8, 471.17, 365, 480))

	out := Apply(document(1, blocks...))

	for _, b := range out.Blocks {
		if b.Kind == idm.KindList && strings.HasPrefix(b.Text, "The Pool of Tears") {
			if !strings.HasSuffix(b.Text, " 20") {
				t.Errorf("row = %q, want the page number joined", b.Text)
			}
			return
		}
	}
	t.Fatalf("row was not joined: %v", texts(out.Blocks))

}

func TestLeaderPageKeepsEveryBlockIncludingFiguresOnOneBaseline(t *testing.T) {
	figure1 := idm.Block{
		Kind: idm.KindFigure, Page: 1, Confidence: 1,
		BBox:  idm.Rect{X0: 60, Y0: 400, X1: 270, Y1: 560},
		Image: &idm.Image{MediaType: "image/png", PixelWidth: 100, PixelHeight: 80},
	}
	figure2 := idm.Block{
		Kind: idm.KindFigure, Page: 1, Confidence: 1,
		BBox:  idm.Rect{X0: 280, Y0: 401, X1: 430, Y1: 540},
		Image: &idm.Image{MediaType: "image/png", PixelWidth: 80, PixelHeight: 70},
	}
	blocks := []idm.Block{
		figure1, figure2,
		block("Chapter One", 1, 60, 500, 140, 510),
		block(".", 1, 148, 501, 150, 502),
		block(".", 1, 155, 501, 157, 502),
		block(". 12", 1, 163, 502, 193, 510),
	}

	out := Apply(document(1, blocks...))

	var figures []idm.Block
	var lists []idm.Block
	for _, b := range out.Blocks {
		if b.Kind == idm.KindFigure {
			figures = append(figures, b)
		}
		if b.Kind == idm.KindList {
			lists = append(lists, b)
		}
	}
	if len(figures) != 2 {
		t.Fatalf("figures = %d, want 2: %v", len(figures), texts(out.Blocks))
	}
	if !reflect.DeepEqual(figures[0], figure1) || !reflect.DeepEqual(figures[1], figure2) {
		t.Errorf("figures changed: got %+v, want %+v and %+v", figures, figure1, figure2)
	}
	if len(lists) != 1 {
		t.Fatalf("contents rows = %d, want 1: %v", len(lists), texts(out.Blocks))
	}
	if !strings.HasPrefix(lists[0].Text, "Chapter One") || !strings.HasSuffix(lists[0].Text, "12") {
		t.Errorf("leader row = %q, want text and page number joined", lists[0].Text)
	}
	if len(out.Blocks) != 3 {
		t.Errorf("blocks = %d, want 3 (row plus two figures): %v", len(out.Blocks), texts(out.Blocks))
	}
}

func TestJoinedRowKeepsStyleOnlyWhenAllPartsAgree(t *testing.T) {
	row := []idm.Block{
		{Kind: idm.KindParagraph, Text: "Chapter One", Page: 1, BBox: idm.Rect{X0: 60, Y0: 500, X1: 140, Y1: 510}, FontSize: 10, Mono: true, EmSize: 10, Advance: 6},
		{Kind: idm.KindParagraph, Text: ".", Page: 1, BBox: idm.Rect{X0: 148, Y0: 505, X1: 150, Y1: 506}, FontSize: 1, Mono: true, EmSize: 10, Advance: 6},
		{Kind: idm.KindParagraph, Text: ". 12", Page: 1, BBox: idm.Rect{X0: 160, Y0: 502, X1: 190, Y1: 510}, FontSize: 10, Mono: false, EmSize: 9, Advance: 5},
	}

	got := joinRow(append([]idm.Block(nil), row...))
	if len(got) != 1 {
		t.Fatalf("rows = %d, want 1: %v", len(got), texts(got))
	}
	if got[0].Mono || got[0].EmSize != 0 || got[0].Advance != 0 {
		t.Errorf("style = Mono:%v EmSize:%v Advance:%v, want all zeroed when parts disagree",
			got[0].Mono, got[0].EmSize, got[0].Advance)
	}
}

func TestJoinedRowKeepsStyleWhenAllPartsAgree(t *testing.T) {
	row := []idm.Block{
		{Kind: idm.KindParagraph, Text: "Chapter One", Page: 1, BBox: idm.Rect{X0: 60, Y0: 500, X1: 140, Y1: 510}, FontSize: 10, Mono: true, EmSize: 10, Advance: 6},
		{Kind: idm.KindParagraph, Text: ".", Page: 1, BBox: idm.Rect{X0: 148, Y0: 505, X1: 150, Y1: 506}, FontSize: 1, Mono: true, EmSize: 10, Advance: 6},
		{Kind: idm.KindParagraph, Text: ". 12", Page: 1, BBox: idm.Rect{X0: 160, Y0: 502, X1: 190, Y1: 510}, FontSize: 10, Mono: true, EmSize: 10, Advance: 6},
	}

	got := joinRow(append([]idm.Block(nil), row...))
	if len(got) != 1 {
		t.Fatalf("rows = %d, want 1: %v", len(got), texts(got))
	}
	if !got[0].Mono || got[0].EmSize != 10 || got[0].Advance != 6 {
		t.Errorf("style = Mono:%v EmSize:%v Advance:%v, want preserved when all parts agree",
			got[0].Mono, got[0].EmSize, got[0].Advance)
	}
}

func TestJoinRowDoesNotMergeFiguresOrEmptyBlocks(t *testing.T) {
	textBlock := block("Chapter One", 1, 60, 500, 140, 510)
	tests := []struct {
		name  string
		other idm.Block
	}{
		{
			name: "figure",
			other: idm.Block{
				Kind: idm.KindFigure, Text: "Fig", Page: 1, Confidence: 1,
				BBox: idm.Rect{X0: 148, Y0: 500, X1: 170, Y1: 510}, FontSize: 10,
			},
		},
		{
			name: "image",
			other: idm.Block{
				Kind: idm.KindParagraph, Text: "Pic", Page: 1, Confidence: 1,
				BBox: idm.Rect{X0: 148, Y0: 500, X1: 170, Y1: 510}, FontSize: 10,
				Image: &idm.Image{MediaType: "image/png"},
			},
		},
		{
			name: "empty text",
			other: idm.Block{
				Kind: idm.KindParagraph, Page: 1, Confidence: 1,
				BBox: idm.Rect{X0: 148, Y0: 500, X1: 170, Y1: 510}, FontSize: 10,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// The gap is 8pt, inside 1.75 * 10pt, so only the block guard
			// prevents a merge.
			got := joinRow([]idm.Block{textBlock, tt.other})
			if len(got) != 2 {
				t.Fatalf("rows = %d, want 2: %q", len(got), texts(got))
			}
			if got[0].Text != "Chapter One" {
				t.Errorf("first row = %q, want untouched text block", got[0].Text)
			}
			if !reflect.DeepEqual(got[1], tt.other) {
				t.Errorf("other block changed: got %+v, want %+v", got[1], tt.other)
			}
		})
	}
}

func TestSectionHeadingInsideTopBandSurvivesItsRunningHead(t *testing.T) {
	// Manning geometry: the printed "2.2 Tokenizing text" heading sits at
	// Y1=612 on a 666pt page, inside the top furniture band, while the running
	// head copy sits higher at Y1=635 on the section's odd pages. Pages 44 and
	// 45 repeat the heading text within 3pt of its Y1 so repetition and the
	// outline-title rule would mark the heading too if it were not protected
	// and excluded from repetition counting.
	doc := document(47,
		block("Body text.", 43, 72, 400, 460, 410),
		block("2.2 Tokenizing text", 43, 72, 603, 250, 612),
		block("2.2 Tokenizing text", 43, 72, 626, 250, 635),
		block("2.2 Tokenizing text", 44, 72, 604, 250, 613),
		block("2.2 Tokenizing text", 45, 72, 602, 250, 611),
		block("2.2 Tokenizing text", 45, 72, 626, 250, 635),
		block("2.2 Tokenizing text", 47, 72, 626, 250, 635),
	)
	for i := range doc.Pages {
		doc.Pages[i].Width, doc.Pages[i].Height = 531, 666
	}
	doc.Outline = []idm.OutlineEntry{{Title: "2.2 Tokenizing text", Page: 43, Level: 2, Y: 616}}

	out := Apply(doc)

	var headingKept, heads int
	for _, b := range out.Blocks {
		if b.Text != "2.2 Tokenizing text" {
			continue
		}
		if b.Page == 43 && b.BBox.Y1 == 612 {
			if b.Kind.IsFurniture() {
				t.Error("printed heading at Y1=612 was marked furniture")
			} else {
				headingKept++
			}
			continue
		}
		if b.Kind != idm.KindHeader {
			t.Errorf("copy on page %d at Y1=%v = %q, want header", b.Page, b.BBox.Y1, b.Kind)
		} else {
			heads++
		}
	}
	if headingKept != 1 {
		t.Errorf("kept headings = %d, want 1", headingKept)
	}
	if heads != 5 {
		t.Errorf("running heads = %d, want 5", heads)
	}
}

func TestOutlineTitleRunningHeadsOnTwoPagesAreFurniture(t *testing.T) {
	// Exactly two running-head copies at the same edge and height, on pages 43
	// and 45: there is no third stride page and two pages sit below the global
	// threshold, so only the outline-title rule can mark them. The printed
	// heading of the same title on page 43 must stay non-furniture.
	doc := document(47,
		block("2.2 Tokenizing text", 43, 72, 603, 250, 612),
		block("2.2 Tokenizing text", 43, 72, 626, 250, 635),
		block("2.2 Tokenizing text", 45, 72, 626, 250, 635),
		block("Body text.", 45, 72, 400, 460, 410),
	)
	for i := range doc.Pages {
		doc.Pages[i].Width, doc.Pages[i].Height = 531, 666
	}
	doc.Outline = []idm.OutlineEntry{{Title: "2.2 Tokenizing text", Page: 43, Level: 2, Y: 616}}

	out := Apply(doc)

	var headingKept, heads int
	for _, b := range out.Blocks {
		if b.Text != "2.2 Tokenizing text" {
			continue
		}
		if b.Page == 43 && b.BBox.Y1 == 612 {
			if b.Kind.IsFurniture() {
				t.Error("printed heading at Y1=612 was marked furniture")
			} else {
				headingKept++
			}
			continue
		}
		if b.Kind != idm.KindHeader {
			t.Errorf("running head on page %d = %q, want header", b.Page, b.Kind)
		} else {
			heads++
		}
	}
	if headingKept != 1 {
		t.Errorf("kept headings = %d, want 1", headingKept)
	}
	if heads != 2 {
		t.Errorf("running heads = %d, want 2", heads)
	}
}

func TestAlternatingRunningHeadsOnStrideTwoPages(t *testing.T) {
	// Ten pages put the global threshold at four, so three occurrences can
	// only qualify through the stride-2 alternation rule.
	var blocks []idm.Block
	for p := 1; p <= 10; p++ {
		blocks = append(blocks, block("Body text.", p, 72, 600, 520, 612))
	}
	for _, p := range []int{2, 4, 6} {
		blocks = append(blocks,
			block("CHAPTER 2", p, 190, 800, 250, 810),
			block("Working with text data", p, 235, 800, 420, 810),
		)
	}

	out := Apply(document(10, blocks...))

	headers := 0
	for _, b := range out.Blocks {
		if b.Text == "CHAPTER 2" || b.Text == "Working with text data" {
			if b.Kind != idm.KindHeader {
				t.Errorf("%q on page %d = %q, want header", b.Text, b.Page, b.Kind)
			} else {
				headers++
			}
		}
	}
	if headers != 6 {
		t.Errorf("headers = %d, want 6", headers)
	}
}

func TestTopLineRepeatedTwiceIsNotFurniture(t *testing.T) {
	var blocks []idm.Block
	for p := 1; p <= 10; p++ {
		blocks = append(blocks, block("Body text.", p, 72, 600, 520, 612))
	}
	blocks = append(blocks,
		block("A line near the top", 2, 72, 680, 300, 690),
		block("A line near the top", 4, 72, 680, 300, 690),
	)

	out := Apply(document(10, blocks...))
	for _, b := range out.Blocks {
		if b.Text == "A line near the top" && b.Kind.IsFurniture() {
			t.Errorf("line on page %d was removed after appearing only twice", b.Page)
		}
	}
}

func TestRomanFoliosInBottomBandAreRemoved(t *testing.T) {
	var blocks []idm.Block
	for p := 1; p <= 8; p++ {
		blocks = append(blocks, block("Body text.", p, 72, 400, 520, 412))
	}
	for i, folio := range []string{"vii", "viii", "ix"} {
		blocks = append(blocks, block(folio, i+1, 300, 30, 320, 40))
	}
	blocks = append(blocks,
		block("I", 4, 72, 500, 80, 510),
		block("civil", 8, 72, 30, 100, 40),
	)
	heading := block("V", 5, 72, 800, 80, 810)
	heading.Kind = idm.KindHeading
	heading.Level = 1
	blocks = append(blocks, heading)
	heading = block("V", 6, 72, 800, 80, 810)
	heading.Kind = idm.KindHeading
	heading.Level = 1
	blocks = append(blocks, heading)
	heading = block("V", 7, 72, 800, 80, 810)
	heading.Kind = idm.KindHeading
	heading.Level = 1
	blocks = append(blocks, heading)

	doc := document(8, blocks...)
	doc.Outline = []idm.OutlineEntry{
		{Title: "V", Page: 5, Level: 1, Y: 810},
		{Title: "V", Page: 6, Level: 1, Y: 810},
		{Title: "V", Page: 7, Level: 1, Y: 810},
	}
	out := Apply(doc)

	footers := 0
	for _, b := range out.Blocks {
		switch b.Text {
		case "vii", "viii", "ix":
			if b.Kind != idm.KindFooter {
				t.Errorf("roman folio %q = %q, want footer", b.Text, b.Kind)
			} else {
				footers++
			}
		case "I", "civil":
			if b.Kind.IsFurniture() {
				t.Errorf("body text %q was marked furniture", b.Text)
			}
		case "V":
			if b.Kind.IsFurniture() {
				t.Errorf("heading V on page %d was marked furniture", b.Page)
			}
		}
	}
	if footers != 3 {
		t.Errorf("roman footers = %d, want 3", footers)
	}
}

func TestFurnitureIsMarkedBeforeLeaderRowsJoin(t *testing.T) {
	// Pages with dot leaders must not merge their running head blocks into a
	// row before furniture is marked: "CHAPTER 2" and the book title share a
	// baseline and sit close enough for joinRow to combine them.
	var blocks []idm.Block
	for p := 1; p <= 3; p++ {
		blocks = append(blocks,
			block("CHAPTER 2", p, 100, 800, 160, 810),
			block("Working with text data", p, 168, 800, 300, 810),
			block("Body text.", p, 72, 600, 520, 612),
		)
	}
	blocks = append(blocks,
		block(".", 1, 100, 500, 102, 501),
		block(".", 1, 108, 500, 110, 501),
		block(". 12", 1, 116, 500, 140, 508),
	)

	out := Apply(document(3, blocks...))

	headers := map[string]int{}
	for _, b := range out.Blocks {
		if b.Kind == idm.KindHeader {
			headers[b.Text]++
		}
		if b.Page == 1 && (strings.Contains(b.Text, "CHAPTER 2 Working") || strings.Contains(b.Text, "Working with text data CHAPTER")) {
			t.Errorf("running head was merged into a row: %q", b.Text)
		}
	}
	if headers["CHAPTER 2"] != 3 || headers["Working with text data"] != 3 {
		t.Errorf("headers = %v, want 3 of each running head", headers)
	}
}

func TestShortSlideDeckRepeatedTitlesBehaveAsBefore(t *testing.T) {
	// Under three pages the furniture pass has always returned early; a
	// two-slide deck's repeated title must stay even with an outline entry.
	var two []idm.Block
	for p := 1; p <= 2; p++ {
		two = append(two,
			block("Slide Title", p, 72, 800, 300, 810),
			block("Slide body.", p, 72, 600, 400, 612),
		)
	}
	twoDoc := document(2, two...)
	twoDoc.Outline = []idm.OutlineEntry{{Title: "Slide Title", Page: 1, Level: 1, Y: 810}}
	for _, b := range Apply(twoDoc).Blocks {
		if b.Kind.IsFurniture() {
			t.Errorf("two-page deck block %q was removed as furniture", b.Text)
		}
	}

	// Three slides repeated the title three consecutive times before this
	// change, and still do.
	var three []idm.Block
	for p := 1; p <= 3; p++ {
		three = append(three,
			block("Slide Title", p, 72, 800, 300, 810),
			block("Slide body.", p, 72, 600, 400, 612),
		)
	}
	headers := 0
	for _, b := range Apply(document(3, three...)).Blocks {
		if b.Text == "Slide Title" && b.Kind == idm.KindHeader {
			headers++
		}
	}
	if headers != 3 {
		t.Errorf("three-slide headers = %d, want 3", headers)
	}
}

func TestFoliosBelowTheSixPercentBandAreRemoved(t *testing.T) {
	// Alice prints its page numbers at y≈41 of 595 — 7% from the bottom edge —
	// while body text starts around y≈79. A six-percent band misses them, and
	// they end up as lone numbers inside paragraphs.
	pageHeight := 595.0
	var blocks []idm.Block
	for p := 1; p <= 6; p++ {
		blocks = append(blocks,
			block("Running head", p, 200, pageHeight-35, 380, pageHeight-25),
			block("Body text on this page.", p, 72, 300, 520, 312),
			block(string(rune('0'+p)), p, 207, 41.3, 213, 51.7),
		)
	}

	out := Apply(document(6, blocks...))

	for _, b := range out.Blocks {
		if len(b.Text) == 1 && b.Text[0] >= '1' && b.Text[0] <= '9' && !b.Kind.IsFurniture() {
			t.Errorf("folio %q at 7%% survived", b.Text)
		}
	}
}

func TestSingleOccurrenceOutlineRunningHeadIsHeader(t *testing.T) {
	doc := document(4,
		block("Body text on page one.", 1, 72, 600, 520, 612),
		block("Body text on page two.", 2, 72, 600, 520, 612),
		block("Body text on page three.", 3, 72, 600, 520, 612),
		block("Synthetic Section Title", 3, 180, 806, 380, 816),
		block("Body text on page four.", 4, 72, 600, 520, 612),
	)
	doc.Outline = []idm.OutlineEntry{{Title: "Synthetic Section Title", Page: 3, Level: 2, Y: 600}}

	out := Apply(doc)
	for _, b := range out.Blocks {
		if b.Text != "Synthetic Section Title" {
			continue
		}
		if b.Page != 3 || b.BBox.Y1 != 816 {
			t.Fatalf("unexpected block %+v", b)
		}
		if b.Kind != idm.KindHeader {
			t.Errorf("single-occurrence running head = %q, want header", b.Kind)
		}
	}
}

func TestSingleOccurrenceRunningHeadKeepsPrintedHeadingAtOutlineY(t *testing.T) {
	doc := document(4,
		block("Body text on page one.", 1, 72, 600, 520, 612),
		block("Body text on page two.", 2, 72, 600, 520, 612),
		block("Body text on page three.", 3, 72, 600, 520, 612),
		block("Section Title", 3, 72, 802, 250, 812),
		block("Body text on page four.", 4, 72, 600, 520, 612),
	)
	doc.Outline = []idm.OutlineEntry{{Title: "Section Title", Page: 3, Level: 1, Y: 810}}

	out := Apply(doc)
	for _, b := range out.Blocks {
		if b.Text == "Section Title" && b.Kind.IsFurniture() {
			t.Errorf("printed heading at outline Y was marked %q", b.Kind)
		}
	}
}

func TestSingleOccurrenceRunningHeadPositionlessOutlineUnaffected(t *testing.T) {
	doc := document(4,
		block("Body text on page one.", 1, 72, 600, 520, 612),
		block("Body text on page two.", 2, 72, 600, 520, 612),
		block("Body text on page three.", 3, 72, 600, 520, 612),
		block("Section Title", 3, 72, 806, 250, 816),
		block("Ghost Title", 3, 280, 806, 450, 816),
		block("Body text on page four.", 4, 72, 600, 520, 612),
	)
	doc.Outline = []idm.OutlineEntry{
		{Title: "Section Title", Page: 3, Level: 1},
		{Title: "Ghost Title", Page: 0, Level: 1, Y: 816},
	}

	out := Apply(doc)
	for _, b := range out.Blocks {
		if (b.Text == "Section Title" || b.Text == "Ghost Title") && b.Kind.IsFurniture() {
			t.Errorf("positionless outline running head %q on page %d was marked %q", b.Text, b.Page, b.Kind)
		}
	}
}

func TestSingleOccurrenceRunningHeadShortDocumentUnaffected(t *testing.T) {
	doc := document(2,
		block("Body text on page one.", 1, 72, 600, 520, 612),
		block("Section Title", 1, 72, 806, 250, 816),
		block("Body text on page two.", 2, 72, 600, 520, 612),
	)
	doc.Outline = []idm.OutlineEntry{{Title: "Section Title", Page: 1, Level: 1, Y: 600}}

	out := Apply(doc)
	for _, b := range out.Blocks {
		if b.Text == "Section Title" && b.Kind.IsFurniture() {
			t.Errorf("running head in a two-page document was marked %q", b.Kind)
		}
	}
}

func TestSingleOccurrenceRunningHeadGuards(t *testing.T) {
	long := strings.Repeat("x", runningHeadMaxRunes+1)
	tests := []struct {
		name    string
		text    string
		page    int
		y0, y1  float64
		outline idm.OutlineEntry
	}{
		{
			name: "over 120 runes", text: long, page: 3, y0: 806, y1: 816,
			outline: idm.OutlineEntry{Title: long, Page: 3, Level: 1, Y: 600},
		},
		{
			name: "larger than body", text: "Section Title", page: 3, y0: 796, y1: 816,
			outline: idm.OutlineEntry{Title: "Section Title", Page: 3, Level: 1, Y: 600},
		},
		{
			name: "below the top band", text: "Section Title", page: 3, y0: 776, y1: 788,
			outline: idm.OutlineEntry{Title: "Section Title", Page: 3, Level: 1, Y: 600},
		},
		{
			name: "outline entry on a later page", text: "Section Title", page: 3, y0: 806, y1: 816,
			outline: idm.OutlineEntry{Title: "Section Title", Page: 4, Level: 1, Y: 600},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc := document(4,
				block("Body text on page one.", 1, 72, 600, 520, 612),
				block("Body text on page two.", 2, 72, 600, 520, 612),
				block("Body text on page three.", 3, 72, 500, 520, 512),
				block(tt.text, tt.page, 72, tt.y0, 450, tt.y1),
				block("Body text on page four.", 4, 72, 600, 520, 612),
			)
			doc.Outline = []idm.OutlineEntry{tt.outline}

			out := Apply(doc)
			for _, b := range out.Blocks {
				if b.Text == tt.text && b.Kind.IsFurniture() {
					t.Errorf("running head candidate was marked %q", b.Kind)
				}
			}
		})
	}
}
