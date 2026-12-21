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
		annNote("A hyphen-", 1, 350, 581, 450, 590),
		annNote("ated note", 1, 350, 573, 450, 581),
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
	if ann.Text != "A hyphenated note" {
		t.Errorf("joined cluster = %q, want %q", ann.Text, "A hyphenated note")
	}
	if ann.Line != 5 {
		t.Errorf("annotation line = %d, want 5 (blank line counted)", ann.Line)
	}
	if lines := strings.Split(code[0].Text, "\n"); len(lines) != 6 {
		t.Errorf("code line count = %d, want 6: %q", len(lines), code[0].Text)
	}
}
