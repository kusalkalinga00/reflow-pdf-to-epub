package layout

import (
	"strings"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

func annProse(text string, pageNo int, y0 float64) idm.Block {
	return idm.Block{
		Kind:       idm.KindParagraph,
		Text:       text,
		Page:       pageNo,
		BBox:       idm.Rect{X0: 72, Y0: y0, X1: 520, Y1: y0 + 10},
		Confidence: 1,
		FontSize:   12,
		EmSize:     12,
	}
}

func annBodyLines(pageNo int) []idm.Block {
	return []idm.Block{
		annProse("Ordinary body prose line one spans the full text column width for margin detection.", pageNo, 800),
		annProse("Ordinary body prose line two spans the full text column width for margin detection.", pageNo, 780),
		annProse("Ordinary body prose line three spans the full text column width for margin detection.", pageNo, 760),
	}
}

func annNote(text string, pageNo int, x0, y0, x1, y1 float64) idm.Block {
	return idm.Block{
		Kind:       idm.KindParagraph,
		Text:       text,
		Page:       pageNo,
		BBox:       idm.Rect{X0: x0, Y0: y0, X1: x1, Y1: y1},
		Confidence: 1,
		FontSize:   10,
		EmSize:     10,
	}
}

func annCodeBlocks(blocks []idm.Block) []idm.Block {
	var out []idm.Block
	for _, b := range blocks {
		if b.Kind == idm.KindCode {
			out = append(out, b)
		}
	}
	return out
}

func TestGroupCodeAttachesRightMarginTwoLineNote(t *testing.T) {
	blocks := annBodyLines(1)
	// Five code lines 10pt apart. The note's top line (Y0 582) sits nearest
	// the third code line (Y0 580).
	blocks = append(blocks,
		monoLine("l1", 1, 72, 600, 6),
		monoLine("l2", 1, 72, 590, 6),
		monoLine("l3", 1, 72, 580, 6),
		monoLine("l4", 1, 72, 570, 6),
		monoLine("l5", 1, 72, 560, 6),
	)
	blocks = append(blocks,
		annNote("Margin note alpha", 1, 350, 582, 440, 590),
		annNote("joins the second line.", 1, 350, 573, 440, 581),
	)

	out := GroupCode(document(1, blocks...))
	if err := out.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	code := annCodeBlocks(out.Blocks)
	if len(code) != 1 {
		t.Fatalf("got %d code blocks, want 1", len(code))
	}
	if code[0].Text != "l1\nl2\nl3\nl4\nl5" {
		t.Errorf("code text changed: %q", code[0].Text)
	}
	if len(code[0].Annotations) != 1 {
		t.Fatalf("annotations = %+v, want 1", code[0].Annotations)
	}
	ann := code[0].Annotations[0]
	if ann.Text != "Margin note alpha joins the second line." {
		t.Errorf("annotation text = %q", ann.Text)
	}
	if ann.Line != 3 {
		t.Errorf("annotation line = %d, want 3", ann.Line)
	}
	for _, b := range out.Blocks {
		if b.Kind == idm.KindParagraph && b.Text == "Margin note alpha" {
			t.Errorf("note line was not removed from flow: %+v", b)
		}
	}
}

func TestGroupCodeAttachesCaptionBandNoteAsLineOne(t *testing.T) {
	blocks := annBodyLines(1)
	blocks = append(blocks,
		annNote("Listing 9.9 Synthetic caption", 1, 105, 680, 320, 690),
		annNote("Caption band note", 1, 80, 650, 240, 660),
		monoLine("l1", 1, 72, 620, 6),
		monoLine("l2", 1, 72, 610, 6),
		monoLine("l3", 1, 72, 600, 6),
	)

	out := GroupCode(document(1, blocks...))
	if err := out.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	code := annCodeBlocks(out.Blocks)
	if len(code) != 1 || len(code[0].Annotations) != 1 {
		t.Fatalf("code blocks/annotations = %+v, want one annotated code block", code)
	}
	ann := code[0].Annotations[0]
	if ann.Text != "Caption band note" {
		t.Errorf("annotation text = %q", ann.Text)
	}
	if ann.Line != 1 {
		t.Errorf("caption-band annotation line = %d, want 1", ann.Line)
	}
	if code[0].Text != "l1\nl2\nl3" {
		t.Errorf("code text changed: %q", code[0].Text)
	}
	var caption int
	for _, b := range out.Blocks {
		if b.Text == "Listing 9.9 Synthetic caption" {
			caption++
		}
		if b.Text == "Caption band note" {
			t.Errorf("caption-band note was not attached: %+v", b)
		}
	}
	if caption != 1 {
		t.Errorf("caption blocks = %d, want 1", caption)
	}
}

func TestGroupCodeLeavesBodyMarginProseBetweenRuns(t *testing.T) {
	blocks := annBodyLines(1)
	prose := annNote("Body margin prose line.", 1, 72, 572, 272, 580)
	blocks = append(blocks,
		monoLine("l1", 1, 72, 600, 6),
		monoLine("l2", 1, 72, 590, 6),
		monoLine("l3", 1, 72, 580, 6),
		prose,
		monoLine("l4", 1, 72, 570, 6),
		monoLine("l5", 1, 72, 560, 6),
	)

	out := GroupCode(document(1, blocks...))
	if err := out.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	code := annCodeBlocks(out.Blocks)
	if len(code) != 2 {
		t.Fatalf("got %d code blocks, want two runs around the prose: %+v", len(code), code)
	}
	for _, c := range code {
		if len(c.Annotations) != 0 {
			t.Errorf("body-margin prose became an annotation: %+v", c.Annotations)
		}
	}
	if code[0].Text != "l1\nl2\nl3" || code[1].Text != "l4\nl5" {
		t.Errorf("code texts = %q / %q", code[0].Text, code[1].Text)
	}
	var found bool
	for _, b := range out.Blocks {
		if b.Kind == idm.KindParagraph && b.Text == prose.Text {
			found = true
		}
	}
	if !found {
		t.Error("body-margin prose was removed from the document")
	}
}

func TestGroupCodeLeavesNoteInsidePaleBox(t *testing.T) {
	blocks := annBodyLines(1)
	blocks = append(blocks,
		monoLine("l1", 1, 72, 600, 6),
		monoLine("l2", 1, 72, 590, 6),
		monoLine("l3", 1, 72, 580, 6),
		annNote("Note inside a pale box", 1, 350, 580, 450, 590),
	)
	doc := document(1, blocks...)
	doc.Graphics = []idm.Graphic{{
		Page: 1, Kind: idm.GraphicPath,
		BBox:     idm.Rect{X0: 280, Y0: 560, X1: 570, Y1: 640},
		Segments: 4, Filled: true, Fill: [3]uint8{247, 245, 232},
	}}

	out := GroupCode(doc)
	if err := out.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	var found bool
	for _, b := range out.Blocks {
		if b.Kind == idm.KindCode && len(b.Annotations) != 0 {
			t.Errorf("pale-box note became an annotation: %+v", b.Annotations)
		}
		if b.Kind == idm.KindParagraph && b.Text == "Note inside a pale box" {
			found = true
		}
	}
	if !found {
		t.Error("pale-box note was removed")
	}
}

func TestGroupCodeDoesNotTakeFigureLabel(t *testing.T) {
	blocks := annBodyLines(1)
	blocks = append(blocks,
		monoLine("l1", 1, 72, 600, 6),
		monoLine("l2", 1, 72, 590, 6),
		monoLine("l3", 1, 72, 580, 6),
		annNote("Inside figure label", 1, 350, 580, 450, 590),
		annNote("Figure 3.9 Some caption", 1, 350, 570, 470, 578),
		idm.Block{
			Kind: idm.KindFigure, Page: 1,
			BBox:       idm.Rect{X0: 330, Y0: 560, X1: 500, Y1: 610},
			Confidence: 1,
		},
	)

	out := GroupCode(document(1, blocks...))
	if err := out.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	for _, b := range out.Blocks {
		if b.Kind == idm.KindCode && len(b.Annotations) != 0 {
			t.Errorf("figure label became an annotation: %+v", b.Annotations)
		}
	}
	var labels int
	for _, b := range out.Blocks {
		if b.Kind == idm.KindParagraph && (b.Text == "Inside figure label" || b.Text == "Figure 3.9 Some caption") {
			labels++
		}
	}
	if labels != 2 {
		t.Errorf("figure labels kept = %d, want 2", labels)
	}
}

func TestGroupCodeJoinsClusterAndCountsBlankLines(t *testing.T) {
	blocks := annBodyLines(1)
	// A 20pt baseline gap between third and fourth lines inserts a blank
	// line, so the code line at Y0 580 is text line 5.
	blocks = append(blocks,
		monoLine("l1", 1, 72, 620, 6),
		monoLine("l2", 1, 72, 610, 6),
		monoLine("l3", 1, 72, 600, 6),
		monoLine("l4", 1, 72, 580, 6),
		monoLine("l5", 1, 72, 570, 6),
		annNote("A next-", 1, 350, 581, 450, 590),
		annNote("token note", 1, 350, 573, 450, 581),
	)

	out := GroupCode(document(1, blocks...))
	if err := out.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	code := annCodeBlocks(out.Blocks)
	if len(code) != 1 {
		t.Fatalf("got %d code blocks, want 1", len(code))
	}
	if want := "l1\nl2\nl3\n\nl4\nl5"; code[0].Text != want {
		t.Errorf("code text = %q, want %q", code[0].Text, want)
	}
	if len(code[0].Annotations) != 1 {
		t.Fatalf("annotations = %+v, want 1", code[0].Annotations)
	}
	ann := code[0].Annotations[0]
	if ann.Text != "A next-token note" {
		t.Errorf("joined cluster = %q, want %q", ann.Text, "A next-token note")
	}
	if ann.Line != 5 {
		t.Errorf("annotation line = %d, want 5 (blank line counted)", ann.Line)
	}
	if lines := strings.Split(code[0].Text, "\n"); len(lines) != 6 {
		t.Errorf("code line count = %d, want 6: %q", len(lines), code[0].Text)
	}
}

func annSizedNote(text string, pageNo int, x0, y0, x1, y1, fontSize, emSize float64) idm.Block {
	return idm.Block{
		Kind:       idm.KindParagraph,
		Text:       text,
		Page:       pageNo,
		BBox:       idm.Rect{X0: x0, Y0: y0, X1: x1, Y1: y1},
		Confidence: 1,
		FontSize:   fontSize,
		EmSize:     emSize,
	}
}

func annCodeFixture(pageNo int) []idm.Block {
	blocks := annBodyLines(pageNo)
	return append(blocks,
		monoLine("l1", pageNo, 72, 600, 6),
		monoLine("l2", pageNo, 72, 590, 6),
		monoLine("l3", pageNo, 72, 580, 6),
		monoLine("l4", pageNo, 72, 570, 6),
		monoLine("l5", pageNo, 72, 560, 6),
	)
}

func TestAnnotationClusterUsesEmSizeOverCapHeightNoise(t *testing.T) {
	blocks := annCodeFixture(1)
	blocks = append(blocks,
		annSizedNote("Alpha margin line", 1, 350, 582, 450, 590, 6.0, 9.0),
		annSizedNote("continues here.", 1, 350, 573, 450, 581, 6.8, 9.0),
	)
	out := GroupCode(document(1, blocks...))
	if err := out.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	code := annCodeBlocks(out.Blocks)
	if len(code) != 1 || len(code[0].Annotations) != 1 {
		t.Fatalf("annotations = %+v, want one cluster despite FontSize noise", code)
	}
	if got, want := code[0].Annotations[0].Text, "Alpha margin line continues here."; got != want {
		t.Errorf("cluster text = %q, want %q", got, want)
	}
}

func TestAnnotationClusterRejectsDifferentSizes(t *testing.T) {
	blocks := annCodeFixture(1)
	blocks = append(blocks,
		annSizedNote("First note", 1, 350, 582, 450, 590, 9.0, 9.0),
		annSizedNote("Second note", 1, 350, 573, 450, 581, 9.0, 10.5),
	)
	out := GroupCode(document(1, blocks...))
	code := annCodeBlocks(out.Blocks)
	if len(code) != 1 || len(code[0].Annotations) != 2 {
		t.Fatalf("annotations = %+v, want two clusters for different EmSize", code)
	}
}

func TestAnnotationClusterGapRule(t *testing.T) {
	t.Run("wrapped gap within threshold joins", func(t *testing.T) {
		blocks := annCodeFixture(1)
		blocks = append(blocks,
			annSizedNote("Wrapped alpha", 1, 350, 590, 450, 598, 9.0, 9.0),
			annSizedNote("continues here.", 1, 350, 578.5, 450, 586.5, 9.0, 9.0),
		)
		out := GroupCode(document(1, blocks...))
		code := annCodeBlocks(out.Blocks)
		if len(code) != 1 || len(code[0].Annotations) != 1 {
			t.Fatalf("annotations = %+v, want one cluster at 3.5pt gap", code)
		}
	})
	t.Run("distinct notes split at five point gap", func(t *testing.T) {
		blocks := annCodeFixture(1)
		blocks = append(blocks,
			annSizedNote("Upper note", 1, 350, 590, 450, 598, 9.0, 9.0),
			annSizedNote("Lower note", 1, 350, 577, 450, 585, 9.0, 9.0),
		)
		out := GroupCode(document(1, blocks...))
		code := annCodeBlocks(out.Blocks)
		if len(code) != 1 || len(code[0].Annotations) != 2 {
			t.Fatalf("annotations = %+v, want two clusters at 5pt gap", code)
		}
	})
}

func TestAnnotationClusterEdgeRule(t *testing.T) {
	t.Run("no shared edge stays separate", func(t *testing.T) {
		blocks := annCodeFixture(1)
		blocks = append(blocks,
			annSizedNote("Left note", 1, 350, 582, 470, 590, 9.0, 9.0),
			annSizedNote("Shifted note", 1, 380, 573, 500, 581, 9.0, 9.0),
		)
		out := GroupCode(document(1, blocks...))
		code := annCodeBlocks(out.Blocks)
		if len(code) != 1 || len(code[0].Annotations) != 2 {
			t.Fatalf("annotations = %+v, want two clusters without shared edge", code)
		}
	})
	t.Run("shared right edge joins", func(t *testing.T) {
		blocks := annCodeFixture(1)
		blocks = append(blocks,
			annSizedNote("Right aligned", 1, 350, 582, 480, 590, 9.0, 9.0),
			annSizedNote("second line.", 1, 380, 573, 481, 581, 9.0, 9.0),
		)
		out := GroupCode(document(1, blocks...))
		code := annCodeBlocks(out.Blocks)
		if len(code) != 1 || len(code[0].Annotations) != 1 {
			t.Fatalf("annotations = %+v, want one right-aligned cluster", code)
		}
	})
}

func TestAnnotationGateSkipsSlideScaleDocument(t *testing.T) {
	page := idm.Page{Number: 1, Width: 720, Height: 405, Provenance: idm.ProvenanceDigital}
	blocks := []idm.Block{
		{
			Kind: idm.KindParagraph,
			Text: "A slide body line with large type spanning most of the wide slide page for scale.",
			Page: 1, BBox: idm.Rect{X0: 22, Y0: 350, X1: 700, Y1: 365},
			Confidence: 1, FontSize: 16, EmSize: 16,
		},
		monoLine("l1", 1, 22, 300, 6),
		monoLine("l2", 1, 22, 288, 6),
		monoLine("l3", 1, 22, 276, 6),
		annSizedNote("slide margin label", 1, 450, 280, 560, 290, 15, 15),
	}
	doc := idm.Document{Meta: idm.Metadata{Title: "Slides", Language: "en"}, Pages: []idm.Page{page}, Blocks: blocks}
	out := GroupCode(doc)
	if err := out.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	for _, b := range out.Blocks {
		if b.Kind == idm.KindCode && len(b.Annotations) != 0 {
			t.Errorf("slide-scale document got annotation: %+v", b.Annotations)
		}
	}
}

func TestAnnotationGateAllowsLandscapePageInPortraitBook(t *testing.T) {
	pages := []idm.Page{
		{Number: 1, Width: 612, Height: 792, Provenance: idm.ProvenanceDigital},
		{Number: 2, Width: 792, Height: 612, Provenance: idm.ProvenanceDigital},
	}
	var blocks []idm.Block
	for i, y := range []float64{760, 740, 720} {
		blocks = append(blocks, idm.Block{
			Kind: idm.KindParagraph,
			Text: "Portrait book prose line with ordinary body typography for the document scale check " + string(rune('a'+i)),
			Page: 1, BBox: idm.Rect{X0: 72, Y0: y, X1: 520, Y1: y + 10},
			Confidence: 1, FontSize: 10, EmSize: 10,
		})
	}
	blocks = append(blocks,
		monoLine("a = 1", 2, 72, 500, 6),
		monoLine("b = 2", 2, 72, 490, 6),
		monoLine("c = 3", 2, 72, 480, 6),
		monoLine("d = 4", 2, 72, 470, 6),
		annSizedNote("landscape page note", 2, 400, 474, 500, 482, 9, 9),
	)
	doc := idm.Document{Meta: idm.Metadata{Title: "Book", Language: "en"}, Pages: pages, Blocks: blocks}
	out := GroupCode(doc)
	if err := out.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	code := annCodeBlocks(out.Blocks)
	if len(code) != 1 || len(code[0].Annotations) != 1 {
		t.Fatalf("code/annotations = %+v, want landscape listing annotated", code)
	}
	if got := code[0].Annotations[0].Text; got != "landscape page note" {
		t.Errorf("annotation text = %q", got)
	}
}

func TestGroupCodeSortsAnnotationsTopDown(t *testing.T) {
	blocks := annBodyLines(1)
	// Code lines arrive out of vertical order without an annotation gap, so
	// the run keeps document order; note anchors then arrive bottom-up.
	blocks = append(blocks,
		monoLine("lower", 1, 72, 580, 6),
		monoLine("upper", 1, 72, 600, 6),
		annNote("Lower note", 1, 350, 573, 450, 581),
		annNote("Upper note", 1, 350, 593, 450, 601),
	)
	out := GroupCode(document(1, blocks...))
	if err := out.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	code := annCodeBlocks(out.Blocks)
	if len(code) != 1 || len(code[0].Annotations) != 2 {
		t.Fatalf("annotations = %+v, want two", code)
	}
	if got := []string{code[0].Annotations[0].Text, code[0].Annotations[1].Text}; got[0] != "Upper note" || got[1] != "Lower note" {
		t.Errorf("annotation order = %v, want [Upper note Lower note]", got)
	}
}

func TestGroupCodeDoesNotSplitIntactChunkAcrossAnnotation(t *testing.T) {
	blocks := annBodyLines(1)
	// Original chunk 1 has pitches 26.5 and 20 (median 23.25, no split). The
	// merged sequence has tighter pitches, but must keep chunk 1 intact.
	blocks = append(blocks,
		monoLine("c1", 1, 72, 120, 6),
		monoLine("c2", 1, 72, 93.5, 6),
		monoLine("c3", 1, 72, 73.5, 6),
		annNote("Margin note for chunk", 1, 350, 55, 460, 63),
		monoLine("c4", 1, 72, 53.5, 6),
		monoLine("c5", 1, 72, 43.5, 6),
		monoLine("c6", 1, 72, 33.5, 6),
		monoLine("c7", 1, 72, 23.5, 6),
		monoLine("c8", 1, 72, 13.5, 6),
		monoLine("c9", 1, 72, 3.5, 6),
	)
	out := GroupCode(document(1, blocks...))
	if err := out.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	code := annCodeBlocks(out.Blocks)
	if len(code) != 1 {
		t.Fatalf("got %d code blocks, want one intact listing: %+v", len(code), code)
	}
	if want := "c1\nc2\nc3\nc4\nc5\nc6\nc7\nc8\nc9"; code[0].Text != want {
		t.Errorf("code text = %q, want %q", code[0].Text, want)
	}
	if len(code[0].Annotations) != 1 {
		t.Errorf("annotations = %+v, want 1", code[0].Annotations)
	}
}

func TestGroupCodeAnchorsNearestLineGeometry(t *testing.T) {
	blocks := annBodyLines(1)
	// The upper line sorts first top-down; the note sits nearest it.
	blocks = append(blocks,
		monoLine("lower", 1, 72, 560, 6),
		monoLine("upper", 1, 72, 590, 6),
		annNote("Nearest upper", 1, 350, 584, 450, 592),
	)
	out := GroupCode(document(1, blocks...))
	if err := out.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	code := annCodeBlocks(out.Blocks)
	if len(code) != 1 || len(code[0].Annotations) != 1 {
		t.Fatalf("annotations = %+v, want one", code)
	}
	if got := code[0].Annotations[0].Line; got != 1 {
		t.Errorf("annotation line = %d, want 1 (upper line sorted first, nearest by geometry)", got)
	}
}

func TestGroupCodeOrdersMergedRunByGeometry(t *testing.T) {
	blocks := annBodyLines(1)
	blocks = append(blocks,
		monoLine("first", 1, 72, 600, 6),
		annNote("Margin note between", 1, 350, 592, 460, 600),
		monoLine("third", 1, 72, 580, 6),
		monoLine("second", 1, 72, 590, 6),
	)
	out := GroupCode(document(1, blocks...))
	if err := out.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	code := annCodeBlocks(out.Blocks)
	if len(code) != 1 {
		t.Fatalf("got %d code blocks, want 1", len(code))
	}
	if want := "first\nsecond\nthird"; code[0].Text != want {
		t.Errorf("merged code order = %q, want %q", code[0].Text, want)
	}
}

func TestGroupCodeKeepsRejectedCandidateBetweenListings(t *testing.T) {
	blocks := annBodyLines(1)
	prose := annNote("Rejected body margin candidate.", 1, 72, 585, 272, 593)
	blocks = append(blocks,
		monoLine("a1", 1, 72, 620, 6),
		monoLine("a2", 1, 72, 610, 6),
		monoLine("a3", 1, 72, 600, 6),
		prose,
		monoLine("b1", 1, 72, 570, 6),
		monoLine("b2", 1, 72, 560, 6),
		monoLine("b3", 1, 72, 550, 6),
		annNote("Note beside second listing", 1, 350, 560, 470, 568),
	)
	out := GroupCode(document(1, blocks...))
	if err := out.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	code := annCodeBlocks(out.Blocks)
	if len(code) != 2 {
		t.Fatalf("got %d code blocks, want two listings split by rejected candidate", len(code))
	}
	if len(code[0].Annotations) != 0 || len(code[1].Annotations) != 1 {
		t.Errorf("annotations = %+v / %+v, want second listing annotated only", code[0].Annotations, code[1].Annotations)
	}
	var found bool
	for _, b := range out.Blocks {
		if b.Kind == idm.KindParagraph && b.Text == prose.Text {
			found = true
		}
	}
	if !found {
		t.Error("rejected candidate was removed from the document")
	}
}

func TestAnnotationBandExpansionAbsorbsWrappedLine(t *testing.T) {
	blocks := annBodyLines(1)
	blocks = append(blocks,
		monoLine("l1", 1, 72, 600, 6),
		monoLine("l2", 1, 72, 590, 6),
		monoLine("l3", 1, 72, 580, 6),
		monoLine("l4", 1, 72, 570, 6),
		monoLine("l5", 1, 72, 560, 6),
		annNote("Wrapped note top", 1, 350, 550, 470, 558),
		annNote("continues below run.", 1, 350, 542, 470, 550),
	)
	out := GroupCode(document(1, blocks...))
	if err := out.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	code := annCodeBlocks(out.Blocks)
	if len(code) != 1 || len(code[0].Annotations) != 1 {
		t.Fatalf("annotations = %+v, want wrapped note absorbed by band expansion", code)
	}
	if got, want := code[0].Annotations[0].Text, "Wrapped note top continues below run."; got != want {
		t.Errorf("annotation text = %q, want %q", got, want)
	}
}

func TestAnnotationCandidateRejectsBodyProseEmSize(t *testing.T) {
	blocks := annBodyLines(1)
	blocks = append(blocks,
		annSizedNote("Short indented body prose line above the listing.", 1, 108, 610, 300, 620, 11, 12),
		monoLine("l1", 1, 72, 600, 6),
		monoLine("l2", 1, 72, 590, 6),
		monoLine("l3", 1, 72, 580, 6),
		monoLine("l4", 1, 72, 570, 6),
		monoLine("l5", 1, 72, 560, 6),
	)
	out := GroupCode(document(1, blocks...))
	if err := out.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	code := annCodeBlocks(out.Blocks)
	if len(code) != 1 || len(code[0].Annotations) != 0 {
		t.Fatalf("body prose became annotation: %+v", code)
	}
	var found bool
	for _, b := range out.Blocks {
		if b.Kind == idm.KindParagraph && b.Text == "Short indented body prose line above the listing." {
			found = true
		}
	}
	if !found {
		t.Error("short body prose line was removed from the document")
	}
}

func TestAnnotationGateAllowsSmallCoverOutlierPage(t *testing.T) {
	pages := []idm.Page{
		{Number: 1, Width: 300, Height: 400, Provenance: idm.ProvenanceDigital},
		{Number: 2, Width: 600, Height: 800, Provenance: idm.ProvenanceDigital},
		{Number: 3, Width: 600, Height: 800, Provenance: idm.ProvenanceDigital},
		{Number: 4, Width: 600, Height: 800, Provenance: idm.ProvenanceDigital},
		{Number: 5, Width: 600, Height: 800, Provenance: idm.ProvenanceDigital},
	}
	var blocks []idm.Block
	for i, y := range []float64{760, 740, 720} {
		blocks = append(blocks, idm.Block{
			Kind: idm.KindParagraph,
			Text: "Ordinary book prose line with stable body typography for the median page scale check " + string(rune('a'+i)),
			Page: 2, BBox: idm.Rect{X0: 72, Y0: y, X1: 520, Y1: y + 10},
			Confidence: 1, FontSize: 12, EmSize: 12,
		})
	}
	blocks = append(blocks,
		monoLine("a = 1", 2, 72, 500, 6),
		monoLine("b = 2", 2, 72, 490, 6),
		monoLine("c = 3", 2, 72, 480, 6),
		monoLine("d = 4", 2, 72, 470, 6),
		annSizedNote("portrait page note", 2, 400, 474, 510, 482, 10, 10),
	)
	doc := idm.Document{Meta: idm.Metadata{Title: "Book", Language: "en"}, Pages: pages, Blocks: blocks}
	out := GroupCode(doc)
	if err := out.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	code := annCodeBlocks(out.Blocks)
	if len(code) != 1 || len(code[0].Annotations) != 1 {
		t.Fatalf("code/annotations = %+v, want annotations kept despite small cover page", code)
	}
}

func TestAnnotationLeftMarginRule(t *testing.T) {
	blocks := annBodyLines(1)
	blocks = append(blocks,
		monoLine("l1", 1, 72, 600, 6),
		monoLine("l2", 1, 72, 590, 6),
		monoLine("l3", 1, 72, 580, 6),
		monoLine("l4", 1, 72, 570, 6),
		monoLine("l5", 1, 72, 560, 6),
		annNote("Left margin note", 1, 10, 577, 40, 587),
	)
	out := GroupCode(document(1, blocks...))
	if err := out.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	code := annCodeBlocks(out.Blocks)
	if len(code) != 1 || len(code[0].Annotations) != 1 {
		t.Fatalf("annotations = %+v, want left-margin note attached", code)
	}
	if got := code[0].Annotations[0].Text; got != "Left margin note" {
		t.Errorf("annotation text = %q", got)
	}
}

func TestGroupCodeKeepsFixedPointSkipSet(t *testing.T) {
	blocks := annBodyLines(1)
	// Wide pitch makes the provisional run ignore the rejected body-margin
	// candidate and span both listings; the fixed point keeps the candidate,
	// splitting the runs so the note in the gap no longer overlaps either.
	blocks = append(blocks,
		monoLine("r1a", 1, 72, 700, 6),
		monoLine("r1b", 1, 72, 670, 6),
		monoLine("r1c", 1, 72, 640, 6),
		annNote("Rejected body margin candidate.", 1, 72, 610, 272, 618),
		monoLine("r2a", 1, 72, 580, 6),
		monoLine("r2b", 1, 72, 550, 6),
		monoLine("r2c", 1, 72, 520, 6),
		annNote("Isolated margin note", 1, 350, 610, 460, 618),
	)
	out := GroupCode(document(1, blocks...))
	if err := out.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	code := annCodeBlocks(out.Blocks)
	if len(code) != 2 {
		t.Fatalf("got %d code blocks, want two split listings", len(code))
	}
	for _, c := range code {
		if len(c.Annotations) != 0 {
			t.Errorf("note accepted against stale provisional run: %+v", c.Annotations)
		}
	}
	var kept int
	for _, b := range out.Blocks {
		if b.Kind == idm.KindParagraph && (b.Text == "Isolated margin note" || b.Text == "Rejected body margin candidate.") {
			kept++
		}
	}
	if kept != 2 {
		t.Errorf("kept paragraphs = %d, want both note and rejected candidate in flow", kept)
	}
}

func TestGroupCodeOrdersContiguousChunkByGeometry(t *testing.T) {
	blocks := annBodyLines(1)
	blocks = append(blocks,
		monoLine("third", 1, 72, 580, 6),
		monoLine("first", 1, 72, 600, 6),
		monoLine("second", 1, 72, 590, 6),
	)
	out := GroupCode(document(1, blocks...))
	if err := out.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	code := annCodeBlocks(out.Blocks)
	if len(code) != 1 {
		t.Fatalf("got %d code blocks, want 1", len(code))
	}
	if want := "first\nsecond\nthird"; code[0].Text != want {
		t.Errorf("contiguous code order = %q, want %q", code[0].Text, want)
	}
}

func TestAnnotationClusterJoinsShortLastLineByPitch(t *testing.T) {
	blocks := annCodeFixture(1)
	// The last line has no ascenders or descenders, so its glyph box is
	// short and the bbox gap (5.5pt) is over the gap limit, while the
	// bottom-edge pitch (9.5pt) is an ordinary wrapped-line pitch.
	blocks = append(blocks,
		annSizedNote("Counts the workers to", 1, 350, 590, 450, 598, 9.0, 9.0),
		annSizedNote("use.", 1, 350, 580.5, 368, 584.5, 9.0, 9.0),
	)
	out := GroupCode(document(1, blocks...))
	if err := out.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	code := annCodeBlocks(out.Blocks)
	if len(code) != 1 || len(code[0].Annotations) != 1 {
		t.Fatalf("annotations = %+v, want one wrapped note", code)
	}
	if got, want := code[0].Annotations[0].Text, "Counts the workers to use."; got != want {
		t.Errorf("note text = %q, want %q", got, want)
	}
}

// rotatedMono is a mono tick label drawn vertically: taller than wide.
func rotatedMono(text string, pageNo int, x0, y0, height float64) idm.Block {
	return idm.Block{
		Kind:       idm.KindParagraph,
		Text:       text,
		Page:       pageNo,
		BBox:       idm.Rect{X0: x0, Y0: y0, X1: x0 + 5, Y1: y0 + height},
		Confidence: 1,
		FontSize:   height,
		Mono:       true,
	}
}

func TestAnnotationLeftMarginIgnoresFigureTickLabels(t *testing.T) {
	blocks := annBodyLines(1)
	// A chart drawn as text: rotated word ticks over single-digit ticks,
	// with two axis labels in the left margin. None of it is a listing.
	words := []string{`"red"`, `"green"`, `"blue"`, `"cyan"`, `"gray"`}
	for i, w := range words {
		x := 170 + 35*float64(i)
		blocks = append(blocks,
			rotatedMono(w, 1, x, 500, 30),
			idm.Block{
				Kind:       idm.KindParagraph,
				Text:       string(rune('0' + i)),
				Page:       1,
				BBox:       idm.Rect{X0: x, Y0: 486, X1: x + 3, Y1: 491},
				Confidence: 1,
				FontSize:   5,
				EmSize:     8,
				Mono:       true,
			},
		)
	}
	blocks = append(blocks,
		annSizedNote("Colours:", 1, 68, 506, 110, 513, 5.6, 8),
		annSizedNote("Slot number:", 1, 68, 484, 120, 491, 5.6, 8),
	)
	out := GroupCode(document(1, blocks...))
	if err := out.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	for _, c := range annCodeBlocks(out.Blocks) {
		if len(c.Annotations) != 0 {
			t.Fatalf("figure axis labels taken as annotations: %+v", c.Annotations)
		}
	}
	var kept int
	for _, b := range out.Blocks {
		if b.Kind == idm.KindParagraph && (b.Text == "Colours:" || b.Text == "Slot number:") {
			kept++
		}
	}
	if kept != 2 {
		t.Errorf("kept axis labels = %d, want both in flow", kept)
	}
}

func TestGroupCodeIndentsJoinedChunksFromListingEdge(t *testing.T) {
	blocks := annBodyLines(1)
	// The note splits the listing in the reading order; every line after it
	// is nested two levels deep. Once joined, those lines keep their indent
	// against the listing's left edge rather than starting at column zero.
	blocks = append(blocks,
		monoLine("def walk():", 1, 72, 600, 6),
		monoLine("for x in y:", 1, 96, 590, 6),
		annNote("Margin note between", 1, 350, 582, 440, 590),
		monoLine("step(x)", 1, 120, 580, 6),
		monoLine("rest(x)", 1, 120, 570, 6),
	)
	out := GroupCode(document(1, blocks...))
	if err := out.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	code := annCodeBlocks(out.Blocks)
	if len(code) != 1 || len(code[0].Annotations) != 1 {
		t.Fatalf("code/annotations = %+v, want one annotated listing", code)
	}
	if want := "def walk():\n    for x in y:\n        step(x)\n        rest(x)"; code[0].Text != want {
		t.Errorf("code text = %q, want %q", code[0].Text, want)
	}
}
