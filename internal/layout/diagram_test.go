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
	// A real indented listing sits in one small drawn panel on a page of
	// short prose. One panel encloses one label, not a diagram, so today's
	// listing path must keep the code block and its indentation.
	blocks := []idm.Block{
		block("Short page caption.", 1, 72, 730, 260, 742),
		monoLine("def f():", 1, 72, 680, 6),
		monoLine("return 1", 1, 96, 670, 6),
		monoLine("if ok:", 1, 96, 660, 6),
		monoLine("pass", 1, 120, 650, 6),
	}
	boxes := []idm.Graphic{diagramBox(1, 60, 635, 360, 695)}
	out := GroupCode(diagramDoc(1, blocks, boxes))
	if err := out.Validate(); err != nil {
		t.Fatalf("Validate() = %v", err)
	}
	got := diagramCodeTexts(out)
	want := []string{"def f():\n    return 1\n    if ok:\n        pass"}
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
