package layout

import (
	"strings"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

// diagramMonoLine builds one monospaced label line with an explicit bbox.
func diagramMonoLine(text string, pageNo int, x0, y0, x1, y1 float64) idm.Block {
	b := monoLine(text, pageNo, x0, y0, 6)
	b.BBox = idm.Rect{X0: x0, Y0: y0, X1: x1, Y1: y1}
	b.FontSize = 10
	b.EmSize = 10
	return b
}

// diagramBox builds a filled, uncurved, closed four-sided label container.
func diagramBox(pageNo int, x0, y0, x1, y1 float64) idm.Graphic {
	return idm.Graphic{
		Page:     pageNo,
		Kind:     idm.GraphicPath,
		BBox:     idm.Rect{X0: x0, Y0: y0, X1: x1, Y1: y1},
		Segments: diagramBoxSegments,
		Filled:   true,
	}
}

func diagramDoc(pages int, blocks []idm.Block, graphics []idm.Graphic) idm.Document {
	doc := document(pages, blocks...)
	doc.Graphics = graphics
	return doc
}

func diagramCodeTexts(doc idm.Document) []string {
	var out []string
	for _, b := range doc.Blocks {
		if b.Kind == idm.KindCode {
			out = append(out, b.Text)
		}
	}
	return out
}

func TestGroupCodeClustersDiagramLabelsByBox(t *testing.T) {
	// Four boxes in a 2x2 grid, two of them holding two-line labels. Lines
	// arrive interleaved in visual-line order as layout produces them. The
	// grid is as wide as tall, so it reads row by row. Invented labels.
	blocks := []idm.Block{
		diagramMonoLine("Alpha one", 1, 60, 650, 140, 660),
		diagramMonoLine("Beta one", 1, 260, 650, 330, 660),
		diagramMonoLine("Alpha two", 1, 60, 630, 140, 640),
		diagramMonoLine("Beta two", 1, 260, 630, 330, 640),
		diagramMonoLine("Gamma one", 1, 60, 150, 140, 160),
		diagramMonoLine("Delta one", 1, 260, 150, 330, 160),
	}
	boxes := []idm.Graphic{
		diagramBox(1, 50, 620, 150, 670),
		diagramBox(1, 250, 620, 340, 670),
		diagramBox(1, 50, 120, 150, 170),
		diagramBox(1, 250, 120, 340, 170),
	}
	out := GroupCode(diagramDoc(1, blocks, boxes))
	if err := out.Validate(); err != nil {
		t.Fatalf("Validate() = %v", err)
	}
	got := diagramCodeTexts(out)
	want := []string{
		"Alpha one\nAlpha two",
		"Beta one\nBeta two",
		"Gamma one",
		"Delta one",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("code blocks = %q, want %q", got, want)
	}
}

func TestGroupCodeDiagramTallGridReadsColumnsTopDown(t *testing.T) {
	// Two columns of three one-line labels: a taller-than-wide grid reads the
	// left column top-down before the right column. Invented labels.
	blocks := []idm.Block{
		diagramMonoLine("Left top", 1, 50, 500, 120, 510),
		diagramMonoLine("Right top", 1, 250, 500, 330, 510),
		diagramMonoLine("Left middle", 1, 50, 400, 120, 410),
		diagramMonoLine("Right middle", 1, 250, 400, 330, 410),
		diagramMonoLine("Left bottom", 1, 50, 300, 120, 310),
		diagramMonoLine("Right bottom", 1, 250, 300, 330, 310),
	}
	boxes := []idm.Graphic{
		diagramBox(1, 40, 490, 130, 520),
		diagramBox(1, 240, 490, 340, 520),
		diagramBox(1, 40, 390, 130, 420),
		diagramBox(1, 240, 390, 340, 420),
		diagramBox(1, 40, 290, 130, 320),
		diagramBox(1, 240, 290, 340, 320),
	}
	out := GroupCode(diagramDoc(1, blocks, boxes))
	got := diagramCodeTexts(out)
	want := []string{"Left top", "Left middle", "Left bottom", "Right top", "Right middle", "Right bottom"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("code blocks = %q, want %q", got, want)
	}
}

func TestGroupCodeDiagramKeepsUnboxedLineAtThreshold(t *testing.T) {
	// Four of five lines sit in two boxes; the fifth sits just outside. The
	// span reaches the 80% boxed threshold, so no line may be dropped: the
	// unboxed line becomes its own label in the grid.
	blocks := []idm.Block{
		diagramMonoLine("Left one", 1, 60, 660, 120, 668),
		diagramMonoLine("Left two", 1, 60, 645, 125, 653),
		diagramMonoLine("Right one", 1, 270, 660, 335, 668),
		diagramMonoLine("Right two", 1, 270, 645, 335, 653),
		diagramMonoLine("Footer note", 1, 300, 500, 366, 508),
	}
	boxes := []idm.Graphic{
		diagramBox(1, 50, 635, 135, 680),
		diagramBox(1, 260, 635, 345, 680),
	}
	out := GroupCode(diagramDoc(1, blocks, boxes))
	if err := out.Validate(); err != nil {
		t.Fatalf("Validate() = %v", err)
	}
	got := diagramCodeTexts(out)
	want := []string{"Left one\nLeft two", "Right one\nRight two", "Footer note"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("code blocks = %q, want %q", got, want)
	}
}

func TestGroupCodeDiagramKeepsListingInDrawnPanel(t *testing.T) {
	// A real listing sits in one small drawn panel on a page of short prose.
	// One panel encloses one label, not a diagram, so today's listing path
	// must keep the code block and the indentation ordinary grouping derives
	// from the lines' x offsets. The lines are centred in the panel (no
	// leading spaces, normal pitch), so only the cluster-count guard keeps
	// them out of the diagram path.
	blocks := []idm.Block{
		block("Short page caption.", 1, 72, 730, 260, 742),
		monoLine("def listing():", 1, 118, 620, 6),
		monoLine("return 1", 1, 136, 606, 6),
	}
	boxes := []idm.Graphic{diagramBox(1, 60, 590, 260, 645)}
	out := GroupCode(diagramDoc(1, blocks, boxes))
	if err := out.Validate(); err != nil {
		t.Fatalf("Validate() = %v", err)
	}
	got := diagramCodeTexts(out)
	want := []string{"def listing():\n   return 1"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("code blocks = %q, want %q", got, want)
	}
}

func TestGroupCodeDiagramRejectsNonLabelBoxes(t *testing.T) {
	// Two labels, each in its own drawn box, would activate the diagram path
	// if the box were a label container. Each variant violates one box rule:
	// a curved outline, a stroked-only outline, or an arrow path that is not a
	// closed four-sided box.
	blocks := []idm.Block{
		diagramMonoLine("first", 1, 100, 660, 130, 668),
		diagramMonoLine("second", 1, 100, 630, 140, 638),
	}
	boxPair := func(mutate func(g idm.Graphic) idm.Graphic) []idm.Graphic {
		return []idm.Graphic{
			mutate(diagramBox(1, 90, 650, 200, 676)),
			mutate(diagramBox(1, 90, 620, 200, 646)),
		}
	}
	cases := []struct {
		name    string
		boxes   []idm.Graphic
		removal string
	}{
		{
			name: "curved outline",
			boxes: boxPair(func(g idm.Graphic) idm.Graphic {
				g.Curved = true
				return g
			}),
			removal: "!g.Curved",
		},
		{
			name: "stroked only",
			boxes: boxPair(func(g idm.Graphic) idm.Graphic {
				g.Filled = false
				g.Stroked = true
				return g
			}),
			removal: "g.Filled",
		},
		{
			name: "arrow path",
			boxes: boxPair(func(g idm.Graphic) idm.Graphic {
				g.Segments = 7
				return g
			}),
			removal: "g.Segments != diagramBoxSegments",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := GroupCode(diagramDoc(1, blocks, tc.boxes))
			if err := out.Validate(); err != nil {
				t.Fatalf("Validate() = %v", err)
			}
			got := diagramCodeTexts(out)
			want := []string{"first\nsecond"}
			if strings.Join(got, "|") != strings.Join(want, "|") {
				t.Fatalf("code blocks = %q, want %q (guard %s)", got, want, tc.removal)
			}
		})
	}
}

func TestGroupCodeDiagramRejectsOversizedBox(t *testing.T) {
	// Two boxes larger than 10% of the page area are panels, not labels, even
	// though both enclose mono lines and would otherwise form a two-label grid.
	blocks := []idm.Block{
		diagramMonoLine("first", 1, 100, 660, 130, 668),
		diagramMonoLine("second", 1, 100, 300, 140, 308),
	}
	boxes := []idm.Graphic{
		diagramBox(1, 20, 500, 575, 720), // 168k pt^2, 33% of a 595x842 page
		diagramBox(1, 20, 150, 575, 370), // 53% of the page
	}
	out := GroupCode(diagramDoc(1, blocks, boxes))
	got := diagramCodeTexts(out)
	want := []string{"first\nsecond"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("code blocks = %q, want %q", got, want)
	}
}

func TestGroupCodeDiagramRejectsSparseBoxedSpan(t *testing.T) {
	// Two of three lines sit in boxes: 66.7% boxed is under the 80% threshold,
	// so the span stays on today's listing path and all lines remain.
	blocks := []idm.Block{
		diagramMonoLine("one", 1, 100, 660, 130, 668),
		diagramMonoLine("two", 1, 100, 640, 130, 648),
		diagramMonoLine("three", 1, 100, 620, 140, 628),
	}
	boxes := []idm.Graphic{
		diagramBox(1, 90, 650, 200, 676),
		diagramBox(1, 90, 630, 200, 656),
	}
	out := GroupCode(diagramDoc(1, blocks, boxes))
	got := diagramCodeTexts(out)
	want := []string{"one\ntwo\nthree"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("code blocks = %q, want %q", got, want)
	}
}

func TestGroupCodeDiagramRejectsPageProse(t *testing.T) {
	// Four short body lines (each under 100 runes) sum to a paragraph run
	// over the prose threshold. Two valid label boxes are on the page, so
	// only the run-total prose guard keeps this on today's listing path.
	prose := strings.Repeat("prose ", 12)
	blocks := []idm.Block{
		block(prose, 1, 72, 800, 520, 812),
		block(prose, 1, 72, 786, 520, 798),
		block(prose, 1, 72, 772, 520, 784),
		block(prose, 1, 72, 758, 520, 770),
		diagramMonoLine("first", 1, 100, 660, 130, 668),
		diagramMonoLine("second", 1, 100, 630, 140, 638),
	}
	boxes := []idm.Graphic{
		diagramBox(1, 90, 650, 200, 676),
		diagramBox(1, 90, 620, 200, 646),
	}
	out := GroupCode(diagramDoc(1, blocks, boxes))
	got := diagramCodeTexts(out)
	want := []string{"first\nsecond"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("code blocks = %q, want %q", got, want)
	}
}

func TestGroupCodeDiagramRejectsAnnotatedSpan(t *testing.T) {
	// Two boxed labels with a margin note planned against the first line: a
	// listing with annotations stays on the annotated listing path instead of
	// being regrouped into labels, so the note is not lost.
	blocks := []idm.Block{
		annProse("Ordinary body prose line one spans the text column.", 1, 800),
		annProse("A second body line confirms the body margin.", 1, 780),
	}
	boxes := []idm.Graphic{
		diagramBox(1, 60, 592, 160, 616),
		diagramBox(1, 60, 532, 170, 556),
	}
	blocks = append(blocks,
		monoLine("first", 1, 72, 600, 6),
		monoLine("second", 1, 72, 540, 6),
		annNote("Margin note alpha", 1, 350, 590, 440, 598),
	)
	out := GroupCode(diagramDoc(1, blocks, boxes))
	if err := out.Validate(); err != nil {
		t.Fatalf("Validate() = %v", err)
	}
	code := annCodeBlocks(out.Blocks)
	if len(code) != 1 {
		t.Fatalf("got %d code blocks (%q), want 1 annotated listing", len(code), diagramCodeTexts(out))
	}
	if code[0].Text != "first\nsecond" {
		t.Errorf("code text = %q, want %q", code[0].Text, "first\nsecond")
	}
	if len(code[0].Annotations) != 1 {
		t.Fatalf("annotations = %+v, want 1", code[0].Annotations)
	}
	if code[0].Annotations[0].Text != "Margin note alpha" {
		t.Errorf("annotation text = %q, want %q", code[0].Annotations[0].Text, "Margin note alpha")
	}
}

func TestGroupCodeDiagramRejectsRuledMonoTable(t *testing.T) {
	// A monospaced table whose cells are outlined with stroked-only rules:
	// the rules are not filled label boxes, so the table keeps today's
	// listing path with its rows and column gaps.
	blocks := []idm.Block{
		diagramMonoLine("name", 1, 60, 660, 84, 668),
		diagramMonoLine("value", 1, 180, 660, 210, 668),
		diagramMonoLine("alpha", 1, 60, 630, 90, 638),
		diagramMonoLine("beta", 1, 180, 630, 204, 638),
	}
	cell := func(x0, y0, x1, y1 float64) idm.Graphic {
		return idm.Graphic{
			Page:     1,
			Kind:     idm.GraphicPath,
			BBox:     idm.Rect{X0: x0, Y0: y0, X1: x1, Y1: y1},
			Segments: diagramBoxSegments,
			Stroked:  true,
		}
	}
	boxes := []idm.Graphic{
		cell(50, 650, 170, 676), cell(170, 650, 290, 676),
		cell(50, 620, 170, 646), cell(170, 620, 290, 646),
	}
	out := GroupCode(diagramDoc(1, blocks, boxes))
	got := diagramCodeTexts(out)
	indent := strings.Repeat(" ", 20)
	want := []string{"name\n" + indent + "value\nalpha\n" + indent + "beta"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("code blocks = %q, want %q", got, want)
	}
}

// diagramConnector builds a thin, uncurved drawn path used as a connector
// shaft between two label boxes.
func diagramConnector(pageNo int, x0, y0, x1, y1 float64) idm.Graphic {
	return idm.Graphic{
		Page:     pageNo,
		Kind:     idm.GraphicPath,
		BBox:     idm.Rect{X0: x0, Y0: y0, X1: x1, Y1: y1},
		Segments: 2,
		Filled:   true,
	}
}

func TestGroupCodeDiagramChainSerpentineGrid(t *testing.T) {
	// Six boxes in two rows of three. Connectors run along the top row to
	// the right, down the right end, then back left along the bottom row, so
	// the chain reads the bottom row right to left.
	blocks := []idm.Block{
		diagramMonoLine("Top left", 1, 85, 625, 145, 635),
		diagramMonoLine("Top middle", 1, 255, 625, 315, 635),
		diagramMonoLine("Top right", 1, 425, 625, 485, 635),
		diagramMonoLine("Bottom left", 1, 75, 425, 155, 435),
		diagramMonoLine("Bottom middle", 1, 245, 425, 325, 435),
		diagramMonoLine("Bottom right", 1, 420, 425, 500, 435),
	}
	boxes := []idm.Graphic{
		diagramBox(1, 60, 600, 170, 660),
		diagramBox(1, 230, 600, 340, 660),
		diagramBox(1, 400, 600, 510, 660),
		diagramBox(1, 60, 400, 170, 460),
		diagramBox(1, 230, 400, 340, 460),
		diagramBox(1, 400, 400, 510, 460),
	}
	boxes = append(boxes,
		diagramConnector(1, 170, 629.5, 230, 630.5),
		diagramConnector(1, 340, 629.5, 400, 630.5),
		diagramConnector(1, 454.5, 460, 455.5, 600),
		diagramConnector(1, 340, 429.5, 400, 430.5),
		diagramConnector(1, 170, 429.5, 230, 430.5),
	)
	out := GroupCode(diagramDoc(1, blocks, boxes))
	got := diagramCodeTexts(out)
	want := []string{"Top left", "Top middle", "Top right", "Bottom right", "Bottom middle", "Bottom left"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("code blocks = %q, want chain order %q", got, want)
	}
}

func TestGroupCodeDiagramChainFourPlusTwo(t *testing.T) {
	// Four boxes on the top row and two under the right end, linked along the
	// top row, down the right end, then left along the bottom pair. Row-major
	// grid order would read the bottom pair left to right; the chain reads it
	// right to left.
	blocks := []idm.Block{
		diagramMonoLine("Top one", 1, 60, 625, 120, 635),
		diagramMonoLine("Top two", 1, 200, 625, 260, 635),
		diagramMonoLine("Top three", 1, 340, 625, 400, 635),
		diagramMonoLine("Top four", 1, 480, 625, 540, 635),
		diagramMonoLine("Bottom one", 1, 340, 425, 400, 435),
		diagramMonoLine("Bottom two", 1, 480, 425, 540, 435),
	}
	boxes := []idm.Graphic{
		diagramBox(1, 40, 600, 140, 660),
		diagramBox(1, 180, 600, 280, 660),
		diagramBox(1, 320, 600, 420, 660),
		diagramBox(1, 460, 600, 560, 660),
		diagramBox(1, 320, 400, 420, 460),
		diagramBox(1, 460, 400, 560, 460),
	}
	boxes = append(boxes,
		diagramConnector(1, 140, 629.5, 180, 630.5),
		diagramConnector(1, 280, 629.5, 320, 630.5),
		diagramConnector(1, 420, 629.5, 460, 630.5),
		diagramConnector(1, 509.5, 460, 510.5, 600),
		diagramConnector(1, 420, 429.5, 460, 430.5),
	)
	out := GroupCode(diagramDoc(1, blocks, boxes))
	got := diagramCodeTexts(out)
	want := []string{"Top one", "Top two", "Top three", "Top four", "Bottom two", "Bottom one"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("code blocks = %q, want chain order %q", got, want)
	}
}

func TestGroupCodeDiagramChainSingleRow(t *testing.T) {
	// Three boxes in one row joined left to right. The chain starts from the
	// earlier grid endpoint and keeps the grid order; a small arrowhead-like
	// path near the gap is neither a shaft nor a label box.
	blocks := []idm.Block{
		diagramMonoLine("Left", 1, 90, 525, 130, 535),
		diagramMonoLine("Middle", 1, 250, 525, 310, 535),
		diagramMonoLine("Right", 1, 420, 525, 480, 535),
	}
	boxes := []idm.Graphic{
		diagramBox(1, 60, 500, 170, 560),
		diagramBox(1, 230, 500, 340, 560),
		diagramBox(1, 400, 500, 510, 560),
	}
	boxes = append(boxes,
		diagramConnector(1, 170, 529.5, 230, 530.5),
		diagramConnector(1, 340, 529.5, 400, 530.5),
		idm.Graphic{
			Page: 1, Kind: idm.GraphicPath,
			BBox:     idm.Rect{X0: 212, Y0: 527, X1: 218.5, Y1: 531.5},
			Segments: 4, Filled: true, Stroked: true,
		},
	)
	out := GroupCode(diagramDoc(1, blocks, boxes))
	got := diagramCodeTexts(out)
	want := []string{"Left", "Middle", "Right"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("code blocks = %q, want %q", got, want)
	}
}

func TestGroupCodeDiagramChainRejectsBranch(t *testing.T) {
	// A plus-shaped set of links meets in the centre box: connected and
	// covering every box, but branched rather than a chain, so the grid order
	// stays.
	blocks := []idm.Block{
		diagramMonoLine("Top", 1, 280, 700, 320, 710),
		diagramMonoLine("Left", 1, 120, 525, 160, 535),
		diagramMonoLine("Center", 1, 280, 525, 320, 535),
		diagramMonoLine("Right", 1, 440, 525, 480, 535),
		diagramMonoLine("Bottom", 1, 280, 345, 320, 355),
	}
	boxes := []idm.Graphic{
		diagramBox(1, 240, 680, 350, 730),
		diagramBox(1, 80, 500, 190, 560),
		diagramBox(1, 240, 500, 350, 560),
		diagramBox(1, 400, 500, 510, 560),
		diagramBox(1, 240, 320, 350, 380),
	}
	boxes = append(boxes,
		diagramConnector(1, 294.5, 560, 295.5, 680),
		diagramConnector(1, 294.5, 380, 295.5, 500),
		diagramConnector(1, 190, 529.5, 240, 530.5),
		diagramConnector(1, 350, 529.5, 400, 530.5),
	)
	out := GroupCode(diagramDoc(1, blocks, boxes))
	got := diagramCodeTexts(out)
	want := []string{"Top", "Left", "Center", "Right", "Bottom"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("code blocks = %q, want grid order %q", got, want)
	}
}

func TestGroupCodeDiagramChainRejectsCycle(t *testing.T) {
	// Four boxes joined in a closed loop: no endpoints, so the connectors do
	// not form a chain and grid order stays.
	blocks := []idm.Block{
		diagramMonoLine("Top left", 1, 85, 625, 145, 635),
		diagramMonoLine("Top right", 1, 285, 625, 345, 635),
		diagramMonoLine("Bottom left", 1, 75, 445, 155, 455),
		diagramMonoLine("Bottom right", 1, 280, 445, 360, 455),
	}
	boxes := []idm.Graphic{
		diagramBox(1, 60, 600, 170, 660),
		diagramBox(1, 260, 600, 370, 660),
		diagramBox(1, 60, 420, 170, 480),
		diagramBox(1, 260, 420, 370, 480),
	}
	boxes = append(boxes,
		diagramConnector(1, 170, 629.5, 260, 630.5),
		diagramConnector(1, 314.5, 480, 315.5, 600),
		diagramConnector(1, 170, 449.5, 260, 450.5),
		diagramConnector(1, 114.5, 480, 115.5, 600),
	)
	out := GroupCode(diagramDoc(1, blocks, boxes))
	got := diagramCodeTexts(out)
	want := []string{"Top left", "Top right", "Bottom left", "Bottom right"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("code blocks = %q, want grid order %q", got, want)
	}
}

func TestGroupCodeDiagramChainRejectsDanglingConnector(t *testing.T) {
	// The top and right links chain three boxes; a third shaft heads left
	// toward the bottom-left box but stops 10 pt short in empty space. It is
	// not a link, so the chain is incomplete and the grid order stays.
	blocks := []idm.Block{
		diagramMonoLine("Top left", 1, 85, 625, 145, 635),
		diagramMonoLine("Top right", 1, 285, 625, 345, 635),
		diagramMonoLine("Bottom left", 1, 75, 445, 155, 455),
		diagramMonoLine("Bottom right", 1, 280, 445, 360, 455),
	}
	boxes := []idm.Graphic{
		diagramBox(1, 60, 600, 170, 660),
		diagramBox(1, 260, 600, 370, 660),
		diagramBox(1, 60, 420, 170, 480),
		diagramBox(1, 260, 420, 370, 480),
	}
	boxes = append(boxes,
		diagramConnector(1, 170, 629.5, 260, 630.5),
		diagramConnector(1, 314.5, 480, 315.5, 600),
		diagramConnector(1, 180, 449.5, 260, 450.5),
	)
	out := GroupCode(diagramDoc(1, blocks, boxes))
	got := diagramCodeTexts(out)
	want := []string{"Top left", "Top right", "Bottom left", "Bottom right"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("code blocks = %q, want grid order %q", got, want)
	}
}

func TestGroupCodeDiagramChainKeepsGridWithoutConnectors(t *testing.T) {
	// Two by two boxes with no connector shafts (only a decorative curved
	// stroke and a small arrowhead): the grid order is unchanged.
	blocks := []idm.Block{
		diagramMonoLine("Top left", 1, 85, 625, 145, 635),
		diagramMonoLine("Top right", 1, 285, 625, 345, 635),
		diagramMonoLine("Bottom left", 1, 75, 445, 155, 455),
		diagramMonoLine("Bottom right", 1, 280, 445, 360, 455),
	}
	boxes := []idm.Graphic{
		diagramBox(1, 60, 600, 170, 660),
		diagramBox(1, 260, 600, 370, 660),
		diagramBox(1, 60, 420, 170, 480),
		diagramBox(1, 260, 420, 370, 480),
		{
			Page: 1, Kind: idm.GraphicPath,
			BBox:     idm.Rect{X0: 180, Y0: 500, X1: 250, Y1: 580},
			Segments: 4, Stroked: true, Curved: true,
		},
		{
			Page: 1, Kind: idm.GraphicPath,
			BBox:     idm.Rect{X0: 196, Y0: 620, X1: 204, Y1: 628},
			Segments: 3, Filled: true,
		},
	}
	out := GroupCode(diagramDoc(1, blocks, boxes))
	got := diagramCodeTexts(out)
	want := []string{"Top left", "Top right", "Bottom left", "Bottom right"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("code blocks = %q, want grid order %q", got, want)
	}
}

func TestGroupCodeDiagramChainIgnoresManyThinPaths(t *testing.T) {
	// Two real links leave the bottom-left box unconnected. One far-away thin
	// path happens to point between the bottom boxes but sits hundreds of
	// points below them, inside a crowd of unrelated thin marks; reaching
	// distance keeps it from linking, so the grid order stays and scanning
	// thousands of paths stays linear in their count.
	blocks := []idm.Block{
		diagramMonoLine("Top left", 1, 85, 625, 145, 635),
		diagramMonoLine("Top right", 1, 285, 625, 345, 635),
		diagramMonoLine("Bottom left", 1, 75, 445, 155, 455),
		diagramMonoLine("Bottom right", 1, 280, 445, 360, 455),
	}
	boxes := []idm.Graphic{
		diagramBox(1, 60, 600, 170, 660),
		diagramBox(1, 260, 600, 370, 660),
		diagramBox(1, 60, 420, 170, 480),
		diagramBox(1, 260, 420, 370, 480),
		diagramConnector(1, 170, 629.5, 260, 630.5),
		diagramConnector(1, 314.5, 480, 315.5, 600),
		diagramConnector(1, 150, 49.5, 280, 50.5),
	}
	const unrelated = 2000
	for i := 0; i < unrelated; i++ {
		x := 70 + float64(i*7%80)
		y := 700 + float64(i*13%110)
		if i%2 == 0 {
			boxes = append(boxes, diagramConnector(1, x, y, x+18, y+0.5))
		} else {
			boxes = append(boxes, diagramConnector(1, x, y, x+0.5, y+14))
		}
	}
	out := GroupCode(diagramDoc(1, blocks, boxes))
	got := diagramCodeTexts(out)
	want := []string{"Top left", "Top right", "Bottom left", "Bottom right"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("code blocks = %q, want grid order %q", got, want)
	}
}

func TestGroupCodeDiagramRejectsCodePanels(t *testing.T) {
	// Two filled code panels whose indented lines neither centre in the panel
	// nor share a left edge. Treating the panels as diagram labels would trim
	// the indentation, so the span stays on the ordinary listing path.
	blocks := []idm.Block{
		monoLine("def a():", 1, 72, 620, 6),
		monoLine("return 1", 1, 96, 600, 6),
		monoLine("def b():", 1, 72, 460, 6),
		monoLine("return 2", 1, 96, 440, 6),
	}
	boxes := []idm.Graphic{
		diagramBox(1, 50, 580, 350, 640),
		diagramBox(1, 50, 420, 350, 480),
	}
	out := GroupCode(diagramDoc(1, blocks, boxes))
	if err := out.Validate(); err != nil {
		t.Fatalf("Validate() = %v", err)
	}
	got := diagramCodeTexts(out)
	want := []string{"def a():\n    return 1", "def b():\n    return 2"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("code blocks = %q, want %q", got, want)
	}
}

func TestGroupCodeDiagramLabelBlockFields(t *testing.T) {
	// A multi-line left-aligned label and a single-line label: the emitted
	// block carries the union bbox, minimum confidence, median sizes/advance
	// and the first (top) line's column.
	top := diagramMonoLine("top", 1, 100, 200, 130, 210)
	top.Column, top.FontSize, top.EmSize, top.Advance, top.Confidence = 1, 9, 10, 6, 0.9
	bottom := diagramMonoLine("bottom", 1, 100, 180, 150, 190)
	bottom.Column, bottom.FontSize, bottom.EmSize, bottom.Advance, bottom.Confidence = 1, 11, 12, 7, 0.5
	other := diagramMonoLine("other", 1, 260, 180, 290, 190)
	other.Column, other.FontSize, other.EmSize, other.Advance, other.Confidence = 0, 8, 8, 5, 0.8
	boxes := []idm.Graphic{
		diagramBox(1, 90, 170, 160, 220),
		diagramBox(1, 250, 170, 300, 200),
	}
	out := GroupCode(diagramDoc(1, []idm.Block{top, bottom, other}, boxes))
	if err := out.Validate(); err != nil {
		t.Fatalf("Validate() = %v", err)
	}
	code := annCodeBlocks(out.Blocks)
	if len(code) != 2 {
		t.Fatalf("got %d code blocks (%q), want 2", len(code), diagramCodeTexts(out))
	}
	label := code[0]
	if label.Text != "top\nbottom" {
		t.Errorf("Text = %q, want %q", label.Text, "top\nbottom")
	}
	if label.Page != 1 || label.Column != 1 {
		t.Errorf("page/column = %d/%d, want 1/1", label.Page, label.Column)
	}
	if want := (idm.Rect{X0: 100, Y0: 180, X1: 150, Y1: 210}); label.BBox != want {
		t.Errorf("BBox = %+v, want %+v", label.BBox, want)
	}
	if label.Confidence != 0.5 {
		t.Errorf("Confidence = %v, want 0.5", label.Confidence)
	}
	if label.FontSize != 10 || label.EmSize != 11 || label.Advance != 6.5 {
		t.Errorf("FontSize/EmSize/Advance = %v/%v/%v, want 10/11/6.5", label.FontSize, label.EmSize, label.Advance)
	}
	if !label.Mono || label.Kind != idm.KindCode {
		t.Errorf("kind/mono = %q/%v, want code/true", label.Kind, label.Mono)
	}
	second := code[1]
	if second.Text != "other" || second.Column != 0 || second.Confidence != 0.8 ||
		second.FontSize != 8 || second.EmSize != 8 || second.Advance != 5 {
		t.Errorf("second block = %+v, want single line with its own fields", second)
	}
}

func TestGroupCodeDiagramRejectsBorderSegments(t *testing.T) {
	// Three thin segments run along the grid border, just outside the boxes,
	// ending near the box corners. They are border art, not connectors, so
	// the 2x2 grid stays in row-major order.
	blocks := []idm.Block{
		diagramMonoLine("Top left", 1, 85, 625, 145, 635),
		diagramMonoLine("Top right", 1, 285, 625, 345, 635),
		diagramMonoLine("Bottom left", 1, 75, 445, 155, 455),
		diagramMonoLine("Bottom right", 1, 280, 445, 360, 455),
	}
	boxes := []idm.Graphic{
		diagramBox(1, 60, 600, 170, 660),
		diagramBox(1, 260, 600, 370, 660),
		diagramBox(1, 60, 420, 170, 480),
		diagramBox(1, 260, 420, 370, 480),
		diagramConnector(1, 60, 661, 370, 662),
		diagramConnector(1, 371, 420, 372, 660),
		diagramConnector(1, 60, 418, 370, 419),
	}
	out := GroupCode(diagramDoc(1, blocks, boxes))
	got := diagramCodeTexts(out)
	want := []string{"Top left", "Top right", "Bottom left", "Bottom right"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("code blocks = %q, want grid order %q", got, want)
	}
}

func TestGroupCodeDiagramRejectsHeaderRuleThroughBox(t *testing.T) {
	// A real arrow joins A and B; a header rule runs from A's left edge to
	// C's right edge through B's interior. The rule is not a connector, so
	// the row keeps grid order A, B, C instead of B, A, C.
	blocks := []idm.Block{
		diagramMonoLine("A", 1, 100, 525, 130, 535),
		diagramMonoLine("B", 1, 270, 525, 300, 535),
		diagramMonoLine("C", 1, 440, 525, 470, 535),
	}
	boxes := []idm.Graphic{
		diagramBox(1, 60, 500, 170, 560),
		diagramBox(1, 230, 500, 340, 560),
		diagramBox(1, 400, 500, 510, 560),
		diagramConnector(1, 170, 529.75, 230, 530.25),
		diagramConnector(1, 60, 539.75, 510, 540.25),
	}
	out := GroupCode(diagramDoc(1, blocks, boxes))
	got := diagramCodeTexts(out)
	want := []string{"A", "B", "C"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("code blocks = %q, want grid order %q", got, want)
	}
}

func TestGroupCodeDiagramRejectsShaftCrossingBox(t *testing.T) {
	// A real arrow joins A and B; a long shaft from A to C passes through
	// B's interior. The shaft is rejected, so the row keeps grid order.
	blocks := []idm.Block{
		diagramMonoLine("A", 1, 100, 525, 130, 535),
		diagramMonoLine("B", 1, 270, 525, 300, 535),
		diagramMonoLine("C", 1, 440, 525, 470, 535),
	}
	boxes := []idm.Graphic{
		diagramBox(1, 60, 500, 170, 560),
		diagramBox(1, 230, 500, 340, 560),
		diagramBox(1, 400, 500, 510, 560),
		diagramConnector(1, 170, 524.75, 230, 525.25),
		diagramConnector(1, 170, 549.75, 400, 550.25),
	}
	out := GroupCode(diagramDoc(1, blocks, boxes))
	got := diagramCodeTexts(out)
	want := []string{"A", "B", "C"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("code blocks = %q, want grid order %q", got, want)
	}
}

func TestGroupCodeDiagramChainWithShadowBoxesListedFirst(t *testing.T) {
	// The serpentine chain again, but every label box has a near-coincident
	// shadow copy (same area, shifted +3,+3) listed before the real box. The
	// real box is chosen and the chain still follows the drawn arrows.
	blocks := []idm.Block{
		diagramMonoLine("Top left", 1, 85, 625, 145, 635),
		diagramMonoLine("Top middle", 1, 255, 625, 315, 635),
		diagramMonoLine("Top right", 1, 425, 625, 485, 635),
		diagramMonoLine("Bottom left", 1, 75, 425, 155, 435),
		diagramMonoLine("Bottom middle", 1, 245, 425, 325, 435),
		diagramMonoLine("Bottom right", 1, 420, 425, 500, 435),
	}
	real := []idm.Graphic{
		diagramBox(1, 60, 600, 170, 660),
		diagramBox(1, 230, 600, 340, 660),
		diagramBox(1, 400, 600, 510, 660),
		diagramBox(1, 60, 400, 170, 460),
		diagramBox(1, 230, 400, 340, 460),
		diagramBox(1, 400, 400, 510, 460),
	}
	var boxes []idm.Graphic
	for _, r := range real {
		shadow := r
		shadow.BBox = idm.Rect{X0: r.BBox.X0 + 3, Y0: r.BBox.Y0 + 3, X1: r.BBox.X1 + 3, Y1: r.BBox.Y1 + 3}
		boxes = append(boxes, shadow)
	}
	boxes = append(boxes, real...)
	boxes = append(boxes,
		diagramConnector(1, 170, 629.5, 230, 630.5),
		diagramConnector(1, 340, 629.5, 400, 630.5),
		diagramConnector(1, 454.5, 460, 455.5, 600),
		diagramConnector(1, 340, 429.5, 400, 430.5),
		diagramConnector(1, 170, 429.5, 230, 430.5),
	)
	out := GroupCode(diagramDoc(1, blocks, boxes))
	got := diagramCodeTexts(out)
	want := []string{"Top left", "Top middle", "Top right", "Bottom right", "Bottom middle", "Bottom left"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("code blocks = %q, want chain order %q", got, want)
	}
}

func TestGroupCodeDiagramShadowKeepsMultiLineLabelWhole(t *testing.T) {
	// One line of each label is nearer the shadow's centre and the other is
	// nearer the real box's centre; the label must still stay in one block.
	blocks := []idm.Block{
		diagramMonoLine("Upper one", 1, 85, 635, 145, 645),
		diagramMonoLine("Lower one", 1, 85, 615, 145, 625),
		diagramMonoLine("Upper two", 1, 255, 635, 315, 645),
		diagramMonoLine("Lower two", 1, 255, 615, 315, 625),
	}
	boxes := []idm.Graphic{
		diagramBox(1, 63, 597, 173, 657),
		diagramBox(1, 233, 597, 343, 657),
		diagramBox(1, 60, 600, 170, 660),
		diagramBox(1, 230, 600, 340, 660),
	}
	got := diagramCodeTexts(GroupCode(diagramDoc(1, blocks, boxes)))
	want := []string{"Upper one\nLower one", "Upper two\nLower two"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("code blocks = %q, want %q", got, want)
	}
}

func TestGroupCodeDiagramPartialShadowKeepsLabelWhole(t *testing.T) {
	// The shadow copies, listed first, hold the upper lines only.
	blocks := []idm.Block{
		diagramMonoLine("Upper one", 1, 85, 640, 145, 650),
		diagramMonoLine("Lower one", 1, 85, 602, 145, 612),
		diagramMonoLine("Upper two", 1, 255, 640, 315, 650),
		diagramMonoLine("Lower two", 1, 255, 602, 315, 612),
	}
	boxes := []idm.Graphic{
		diagramBox(1, 65, 605, 175, 665),
		diagramBox(1, 235, 605, 345, 665),
		diagramBox(1, 60, 600, 170, 660),
		diagramBox(1, 230, 600, 340, 660),
	}
	got := diagramCodeTexts(GroupCode(diagramDoc(1, blocks, boxes)))
	want := []string{"Upper one\nLower one", "Upper two\nLower two"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("code blocks = %q, want %q", got, want)
	}
}

func TestGroupCodeDiagramChainIgnoresShaftTouchingOnlyAShadow(t *testing.T) {
	// The A-B shaft clears the box between them but clips its shadow.
	blocks := []idm.Block{
		diagramMonoLine("A", 1, 85, 625, 145, 635),
		diagramMonoLine("C", 1, 215, 598, 257, 608),
		diagramMonoLine("B", 1, 325, 625, 385, 635),
	}
	boxes := []idm.Graphic{
		diagramBox(1, 203, 583, 263, 630),
		diagramBox(1, 60, 600, 170, 660),
		diagramBox(1, 200, 580, 260, 627),
		diagramBox(1, 300, 600, 410, 660),
		diagramConnector(1, 170, 629, 300, 630),
		diagramConnector(1, 260, 612.5, 300, 613.5),
	}
	got := diagramCodeTexts(GroupCode(diagramDoc(1, blocks, boxes)))
	want := []string{"A", "B", "C"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("code blocks = %q, want chain order %q", got, want)
	}
}

func TestGroupCodeDiagramKeepsSpacedCentredLabel(t *testing.T) {
	blocks := []idm.Block{
		diagramMonoLine("Short", 1, 120, 660, 180, 670),
		diagramMonoLine("A wider line", 1, 90, 620, 210, 630),
		diagramMonoLine("Second", 1, 132, 425, 168, 435),
	}
	boxes := []idm.Graphic{
		diagramBox(1, 50, 600, 250, 680),
		diagramBox(1, 50, 380, 250, 460),
	}
	got := diagramCodeTexts(GroupCode(diagramDoc(1, blocks, boxes)))
	want := []string{"Short\nA wider line", "Second"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("code blocks = %q, want %q", got, want)
	}
}

func TestGroupCodeDiagramCentredMultiLineLabel(t *testing.T) {
	// A multi-line label whose lines are centred on differing x positions:
	// the centred branch of the alignment guard accepts it and emits one
	// block per label.
	blocks := []idm.Block{
		diagramMonoLine("Short", 1, 120, 650, 180, 660),
		diagramMonoLine("A wider line", 1, 90, 630, 210, 640),
		diagramMonoLine("Second", 1, 132, 425, 168, 435),
	}
	boxes := []idm.Graphic{
		diagramBox(1, 50, 600, 250, 680),
		diagramBox(1, 50, 380, 250, 460),
	}
	out := GroupCode(diagramDoc(1, blocks, boxes))
	got := diagramCodeTexts(out)
	want := []string{"Short\nA wider line", "Second"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("code blocks = %q, want %q", got, want)
	}
}

func TestGroupCodeDiagramRejectsVerbatimCodeLabels(t *testing.T) {
	t.Run("leading whitespace in text", func(t *testing.T) {
		// Two side-by-side panels whose flat left-aligned lines carry
		// indentation as leading spaces in Text. Splitting into labels would
		// trim them away, so the span stays on today's listing path.
		blocks := []idm.Block{
			monoLine("def a():", 1, 72, 620, 6),
			monoLine("def b():", 1, 322, 620, 6),
			monoLine("    return 1", 1, 72, 600, 6),
			monoLine("    return 2", 1, 322, 600, 6),
		}
		boxes := []idm.Graphic{
			diagramBox(1, 50, 580, 250, 640),
			diagramBox(1, 300, 580, 500, 640),
		}
		out := GroupCode(diagramDoc(1, blocks, boxes))
		got := diagramCodeTexts(out)
		if len(got) != 1 {
			t.Fatalf("got %d code blocks (%q), want 1 listing block", len(got), got)
		}
		if !strings.Contains(got[0], "    return 1") || !strings.Contains(got[0], "    return 2") {
			t.Fatalf("listing text lost its leading spaces: %q", got[0])
		}
	})

	t.Run("blank line vertical gap", func(t *testing.T) {
		// Two side-by-side panels whose left-aligned lines have a large
		// vertical gap. Splitting into labels would drop the blank line, so
		// the span stays on today's listing path.
		blocks := []idm.Block{
			monoLine("alpha", 1, 72, 640, 6),
			monoLine("one", 1, 322, 640, 6),
			monoLine("two", 1, 322, 625, 6),
			monoLine("omega", 1, 72, 560, 6),
		}
		boxes := []idm.Graphic{
			diagramBox(1, 50, 530, 250, 680),
			diagramBox(1, 300, 530, 500, 680),
		}
		out := GroupCode(diagramDoc(1, blocks, boxes))
		got := diagramCodeTexts(out)
		if len(got) != 1 {
			t.Fatalf("got %d code blocks (%q), want 1 listing block", len(got), got)
		}
		if !strings.Contains(got[0], "\n\n") || !strings.Contains(got[0], "omega") {
			t.Fatalf("listing text lost its blank line: %q", got[0])
		}
	})
}

func TestGroupCodeDiagramRejectsThickBarConnector(t *testing.T) {
	// Three thin links would snake the grid; the bottom link is instead a
	// 10 pt thick bar. Its bbox is too thick to be a connector shaft, so the
	// bottom link is missing and the grid keeps row-major order.
	blocks := []idm.Block{
		diagramMonoLine("Top left", 1, 85, 625, 145, 635),
		diagramMonoLine("Top right", 1, 285, 625, 345, 635),
		diagramMonoLine("Bottom left", 1, 75, 445, 155, 455),
		diagramMonoLine("Bottom right", 1, 280, 445, 360, 455),
	}
	boxes := []idm.Graphic{
		diagramBox(1, 60, 600, 170, 660),
		diagramBox(1, 260, 600, 370, 660),
		diagramBox(1, 60, 420, 170, 480),
		diagramBox(1, 260, 420, 370, 480),
		diagramConnector(1, 170, 629.5, 260, 630.5),
		diagramConnector(1, 314.5, 480, 315.5, 600),
		diagramConnector(1, 170, 445, 260, 455),
	}
	out := GroupCode(diagramDoc(1, blocks, boxes))
	got := diagramCodeTexts(out)
	want := []string{"Top left", "Top right", "Bottom left", "Bottom right"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("code blocks = %q, want grid order %q", got, want)
	}
}

func TestGroupCodeDiagramRejectsShortShaftConnector(t *testing.T) {
	// The vertical gap between top and bottom rows is only 6 pt, so the thin
	// shaft linking the right boxes is shorter than the 8 pt shaft minimum.
	// Without that link the chain is incomplete and grid order stays.
	blocks := []idm.Block{
		diagramMonoLine("Top left", 1, 80, 725, 115, 735),
		diagramMonoLine("Top right", 1, 260, 725, 295, 735),
		diagramMonoLine("Bottom left", 1, 80, 663, 115, 673),
		diagramMonoLine("Bottom right", 1, 260, 663, 295, 673),
	}
	boxes := []idm.Graphic{
		diagramBox(1, 60, 700, 140, 760),
		diagramBox(1, 240, 700, 320, 760),
		diagramBox(1, 60, 638, 140, 694),
		diagramBox(1, 240, 638, 320, 694),
		diagramConnector(1, 140, 729.75, 240, 730.25),
		diagramConnector(1, 140, 665.75, 240, 666.25),
		diagramConnector(1, 279.75, 694, 280.25, 700),
	}
	out := GroupCode(diagramDoc(1, blocks, boxes))
	got := diagramCodeTexts(out)
	want := []string{"Top left", "Top right", "Bottom left", "Bottom right"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("code blocks = %q, want grid order %q", got, want)
	}
}

func TestGroupCodeDiagramUnboxedLabelsStayOnListingPath(t *testing.T) {
	// Labels with no drawn boxes at all keep today's source order (the
	// existing stagger case, restated here with the box guard in mind).
	blocks := []idm.Block{
		monoLine("Draft one", 1, 72, 116, 6),
		monoLine("Review", 1, 72, 104, 6),
		monoLine("File", 1, 72, 92, 6),
		monoLine("Hub", 1, 225, 109, 6),
		monoLine("keeps it", 1, 225, 97, 6),
	}
	out := GroupCode(document(1, blocks...))
	got := diagramCodeTexts(out)
	if len(got) != 1 {
		t.Fatalf("got %d code blocks (%q), want 1", len(got), got)
	}
	var lines []string
	for _, l := range strings.Split(got[0], "\n") {
		lines = append(lines, strings.TrimSpace(l))
	}
	if want := "Draft one|Review|File|Hub|keeps it"; strings.Join(lines, "|") != want {
		t.Errorf("line order = %q, want %q", strings.Join(lines, "|"), want)
	}
}
