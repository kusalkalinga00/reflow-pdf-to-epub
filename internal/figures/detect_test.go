package figures

import (
	"reflect"
	"strings"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

const (
	testBody   = 6.73
	bodySample = "The quick brown fox jumps over the lazy dog while the printer hums quietly in the background."
)

func testPage(num int) idm.Page {
	return idm.Page{
		Number:       num,
		Width:        531,
		Height:       666,
		Box:          idm.Rect{X0: 0, Y0: 0, X1: 531, Y1: 666},
		Provenance:   idm.ProvenanceDigital,
		TextCoverage: 0.2,
	}
}

func rect(x0, y0, x1, y1 float64) idm.Rect {
	return idm.Rect{X0: x0, Y0: y0, X1: x1, Y1: y1}
}

func para(page int, text string, box idm.Rect, fs float64) idm.Block {
	return idm.Block{
		Kind:       idm.KindParagraph,
		Text:       text,
		Page:       page,
		BBox:       box,
		Confidence: 1,
		FontSize:   fs,
	}
}

func monoLine(page int, text string, box idm.Rect, fs float64) idm.Block {
	b := para(page, text, box, fs)
	b.Mono = true
	return b
}

func figureBlock(page int, box idm.Rect, upright bool) idm.Block {
	return idm.Block{
		Kind:       idm.KindFigure,
		Page:       page,
		BBox:       box,
		Confidence: 1,
		Image: &idm.Image{
			MediaType:   "image/png",
			PixelWidth:  200,
			PixelHeight: 200,
			Upright:     upright,
		},
	}
}

func pathG(page int, box idm.Rect) idm.Graphic {
	return idm.Graphic{
		Page:     page,
		Kind:     idm.GraphicPath,
		BBox:     box,
		Segments: 5,
		Filled:   true,
		Fill:     [3]uint8{100, 150, 200},
	}
}

func curvedG(page int, box idm.Rect, fill [3]uint8) idm.Graphic {
	g := pathG(page, box)
	g.Curved = true
	g.Fill = fill
	return g
}

func ruleG(page int, box idm.Rect) idm.Graphic {
	return idm.Graphic{
		Page:     page,
		Kind:     idm.GraphicPath,
		BBox:     box,
		Segments: 2,
		Filled:   true,
		Fill:     [3]uint8{0, 0, 0},
	}
}

func imageG(page int, box idm.Rect) idm.Graphic {
	return idm.Graphic{
		Page:        page,
		Kind:        idm.GraphicImage,
		BBox:        box,
		PixelWidth:  200,
		PixelHeight: 200,
	}
}

// bodyRun returns count long body lines at the given font size, descending
// from yTop, spanning the text column.
func bodyRun(page int, yTop float64, count int) []idm.Block {
	out := make([]idm.Block, count)
	for i := 0; i < count; i++ {
		y1 := yTop - float64(i)*8
		out[i] = para(page, bodySample, rect(60, y1-6, 470, y1), testBody)
	}
	return out
}

// labelLine builds a small one-line label centred at (cx, cy).
func labelLine(page int, text string, cx, cy, fs float64) idm.Block {
	return para(page, text, rect(cx-20, cy-3, cx+20, cy+3), fs)
}

// lineBlock builds a text line from its left edge, bottom and top.
func lineBlock(page int, text string, x0, y0, y1, fs float64) idm.Block {
	width := float64(len([]rune(text))) * fs * 0.45
	return para(page, text, rect(x0, y0, x0+width, y1), fs)
}

func p25Paths(page int) []idm.Graphic {
	out := make([]idm.Graphic, 0, 22)
	for row := 0; row < 11; row++ {
		y0 := 201 + float64(row)*13
		for col := 0; col < 2; col++ {
			x0, x1 := 100.0, 198.0
			if col == 1 {
				x0, x1 = 202.0, 300.0
			}
			g := pathG(page, rect(x0, y0, x1, y0+9))
			if (row+col)%2 == 1 {
				g.Fill = [3]uint8{200, 100, 50}
			}
			out = append(out, g)
		}
	}
	return out
}

func p25Document() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics, p25Paths(1)...)

	var blocks []idm.Block
	blocks = append(blocks, bodyRun(1, 640, 2)...)
	blocks = append(blocks,
		labelLine(1, "Output", 302, 280, 5.5),
		labelLine(1, "Input", 98, 260, 5.5),
	)
	captionTexts := []string{
		"Figure 1.1 Vector figure",
		"with five lines of",
		"caption text wrapped",
		"under the diagram in",
		"small type here",
	}
	captionSizes := []float64{5.32, 5.45, 5.86, 5.5, 5.4}
	for i := range captionTexts {
		y1 := 190 - float64(i)*6.5
		blocks = append(blocks, lineBlock(1, captionTexts[i], 110, y1-5, y1, captionSizes[i]))
	}
	blocks = append(blocks, bodyRun(1, 120, 2)...)
	doc.Blocks = blocks
	return doc
}

func p27Document() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	tile1 := rect(102.3, 395.8, 301.4, 611.4)
	tile2 := rect(300.8, 360.5, 400.3, 611.4)
	tile3 := rect(102.3, 360.5, 301.4, 396.4)
	doc.Graphics = append(doc.Graphics,
		imageG(1, tile1),
		imageG(1, tile2),
		imageG(1, tile3),
		idm.Graphic{
			Page: 1, Kind: idm.GraphicPath, BBox: rect(400, 450, 430, 458),
			Segments: 2, Stroked: true, StrokeWidth: 1,
		},
		idm.Graphic{
			Page: 1, Kind: idm.GraphicPath, BBox: rect(400, 350, 430, 358),
			Segments: 2, Stroked: true, StrokeWidth: 1,
		},
	)

	blocks := []idm.Block{
		figureBlock(1, tile1, true),
		figureBlock(1, tile2, true),
		figureBlock(1, tile3, true),
	}
	blocks = append(blocks, bodyRun(1, 660, 2)...)
	blocks = append(blocks,
		labelLine(1, "User input", 110, 480, 5.6),
		labelLine(1, "Model output", 420, 380, 5.6),
		lineBlock(1, "Figure 1.2 A chat screenshot", 120, 335, 340, 5.5),
		lineBlock(1, "with callout labels", 120, 328.5, 333.5, 5.6),
	)
	blocks = append(blocks, bodyRun(1, 150, 2)...)
	doc.Blocks = blocks
	return doc
}

func rightCaptionDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics,
		curvedG(1, rect(80, 300, 110, 320), [3]uint8{220, 80, 60}),
		curvedG(1, rect(115, 300, 145, 320), [3]uint8{80, 160, 90}),
		curvedG(1, rect(150, 300, 180, 320), [3]uint8{70, 120, 200}),
		pathG(1, rect(185, 300, 200, 320)),
	)
	blocks := bodyRun(1, 650, 4)
	blocks = append(blocks,
		lineBlock(1, "Figure 1.7 Right-side caption", 213, 306, 312, 5.5),
		lineBlock(1, "second caption line", 213, 298, 304, 5.5),
	)
	doc.Blocks = blocks
	return doc
}

func caption645Document() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics,
		pathG(1, rect(100, 200, 150, 220)),
		pathG(1, rect(154, 200, 204, 220)),
		pathG(1, rect(208, 200, 258, 220)),
	)
	blocks := bodyRun(1, 650, 4)
	blocks = append(blocks,
		lineBlock(1, "Figure 2.3 Borderline caption at 6.45 pt", 120, 186, 192, 6.45),
	)
	doc.Blocks = blocks
	return doc
}

func mixedCaptionDocument(sizes []float64, texts []string, interleave bool) idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics, pathG(1, rect(100, 200, 300, 300)))
	blocks := bodyRun(1, 650, 4)
	captionBlocks := make([]idm.Block, len(sizes))
	for i := range sizes {
		y1 := 190 - float64(i)*6.5
		captionBlocks[i] = lineBlock(1, texts[i], 110, y1-5, y1, sizes[i])
	}
	if interleave {
		blocks = append(blocks,
			captionBlocks[0],
			para(1, "Other column body line sitting between the caption lines.", rect(330, 181, 500, 186), testBody),
			captionBlocks[1],
		)
	} else {
		blocks = append(blocks, captionBlocks...)
	}
	blocks = append(blocks, bodyRun(1, 100, 2)...)
	doc.Blocks = blocks
	return doc
}

func belowCaptionDocument(gap float64, caption string, fs float64) idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics, pathG(1, rect(100, 200, 300, 300)))
	blocks := bodyRun(1, 650, 4)
	blocks = append(blocks,
		lineBlock(1, caption, 120, 200-gap-5, 200-gap, fs),
	)
	blocks = append(blocks, bodyRun(1, 100, 2)...)
	doc.Blocks = blocks
	return doc
}

func bandBelowDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics,
		curvedG(1, rect(100, 260, 190, 340), [3]uint8{200, 80, 60}),
		curvedG(1, rect(215, 260, 310, 340), [3]uint8{60, 120, 200}),
	)
	blocks := bodyRun(1, 650, 4)
	blocks = append(blocks,
		lineBlock(1, "Figure 5.2 Two panels side by side in the same figure", 120, 245, 250, 5.5),
	)
	blocks = append(blocks, bodyRun(1, 100, 2)...)
	doc.Blocks = blocks
	return doc
}

func orNearCalloutDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics,
		curvedG(1, rect(100, 200, 300, 340), [3]uint8{100, 150, 200}),
		curvedG(1, rect(120, 220, 280, 320), [3]uint8{200, 80, 60}),
		curvedG(1, rect(140, 240, 260, 300), [3]uint8{40, 160, 90}),
	)
	callout := para(1, "User input", rect(300, 280, 360, 286), 5.5)
	callout.Words = []idm.Word{
		{Text: "User", Box: rect(300, 280, 315, 286)},
		{Text: "input", Box: rect(330, 280, 355, 286)},
	}
	blocks := bodyRun(1, 650, 4)
	blocks = append(blocks,
		callout,
		para(1, "Figure 10.1 Callout just past the cluster", rect(120, 185, 280, 190), 5.5),
	)
	blocks = append(blocks, bodyRun(1, 100, 2)...)
	doc.Blocks = blocks
	return doc
}

func unanchoredCaptionInsideDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics,
		curvedG(1, rect(100, 200, 400, 280), [3]uint8{100, 150, 200}),
		curvedG(1, rect(100, 260, 400, 340), [3]uint8{200, 80, 60}),
		curvedG(1, rect(100, 320, 400, 400), [3]uint8{40, 160, 90}),
	)
	blocks := bodyRun(1, 650, 4)
	blocks = append(blocks,
		para(1, "Figure 9.9 Unanchored caption text inside the cluster", rect(150, 390, 300, 396), 5.5),
	)
	blocks = append(blocks, bodyRun(1, 50, 2)...)
	doc.Blocks = blocks
	return doc
}

func coverNilImageBlockDocument() idm.Document {
	page := testPage(1)
	page.TextCoverage = 0.02
	doc := idm.Document{Pages: []idm.Page{page}}
	doc.Graphics = append(doc.Graphics, imageG(1, rect(0, 0, 531, 666)))
	doc.Blocks = append(doc.Blocks, idm.Block{
		Kind: idm.KindFigure, Page: 1, BBox: rect(0, 0, 531, 666), Confidence: 1,
	})
	return doc
}

func bandBelowCaptionDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics,
		curvedG(1, rect(100, 300, 300, 400), [3]uint8{200, 80, 60}),
		curvedG(1, rect(100, 180, 150, 240), [3]uint8{100, 150, 200}),
		curvedG(1, rect(154, 180, 204, 240), [3]uint8{200, 80, 60}),
		curvedG(1, rect(208, 180, 250, 240), [3]uint8{40, 160, 90}),
	)
	blocks := bodyRun(1, 650, 4)
	blocks = append(blocks,
		para(1, "Figure 6.1 Captioned figure above", rect(120, 285, 280, 290), 5.5),
	)
	blocks = append(blocks, bodyRun(1, 50, 2)...)
	doc.Blocks = blocks
	return doc
}

func imageUnionComplexityDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics,
		curvedG(1, rect(100, 200, 400, 250), [3]uint8{100, 150, 200}),
		curvedG(1, rect(100, 250, 400, 300), [3]uint8{200, 80, 60}),
	)
	for i := 0; i < 3; i++ {
		doc.Graphics = append(doc.Graphics, imageG(1, rect(100, 210, 220, 290)))
	}
	return doc
}

func hollowUnionDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics,
		curvedG(1, rect(100, 260, 180, 340), [3]uint8{100, 150, 200}),
		curvedG(1, rect(280, 260, 360, 340), [3]uint8{200, 80, 60}),
	)
	blocks := bodyRun(1, 650, 4)
	blocks = append(blocks,
		para(1, "Figure 9.9 Wide caption spanning both panels", rect(100, 250, 300, 255), 5.5),
		para(1, "Body line between the two panels", rect(195, 290, 265, 296), testBody),
	)
	blocks = append(blocks, bodyRun(1, 100, 2)...)
	doc.Blocks = blocks
	return doc
}

func boundaryBandDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics,
		curvedG(1, rect(100, 300, 200, 340), [3]uint8{200, 80, 60}),
		pathG(1, rect(100, 450, 200, 480)),
	)
	blocks := bodyRun(1, 650, 4)
	blocks = append(blocks,
		lineBlock(1, "Figure 5.3 Panel separated from the upper cluster", 110, 285, 290, 5.5),
		para(1, "This body paragraph line separates the figures on the page.", rect(100, 396, 350, 402), testBody),
	)
	blocks = append(blocks, bodyRun(1, 100, 2)...)
	doc.Blocks = blocks
	return doc
}

func sideBandDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics,
		curvedG(1, rect(100, 300, 140, 340), [3]uint8{200, 80, 60}),
		curvedG(1, rect(160, 300, 200, 340), [3]uint8{60, 120, 200}),
		curvedG(1, rect(100, 360, 140, 400), [3]uint8{80, 160, 90}),
		curvedG(1, rect(160, 360, 200, 400), [3]uint8{180, 140, 40}),
	)
	blocks := bodyRun(1, 650, 4)
	blocks = append(blocks,
		lineBlock(1, "Figure A.6 Tensors with different ranks", 220, 325, 330, 5.5),
	)
	blocks = append(blocks, bodyRun(1, 100, 2)...)
	doc.Blocks = blocks
	return doc
}

func stackedCaptionsDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics,
		curvedG(1, rect(150, 450, 380, 600), [3]uint8{100, 150, 200}),
		curvedG(1, rect(150, 200, 380, 350), [3]uint8{200, 80, 60}),
	)
	blocks := bodyRun(1, 650, 4)
	blocks = append(blocks,
		para(1, "Figure 8.1 Upper figure caption", rect(160, 435, 360, 440), 5.5),
		para(1, "Figure 8.2 Lower figure caption", rect(160, 185, 360, 190), 5.5),
	)
	blocks = append(blocks, bodyRun(1, 50, 2)...)
	doc.Blocks = blocks
	return doc
}

func leftoverMergeDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics,
		curvedG(1, rect(100, 300, 300, 400), [3]uint8{200, 80, 60}),
		curvedG(1, rect(20, 310, 60, 330), [3]uint8{60, 120, 200}),
	)
	blocks := bodyRun(1, 650, 4)
	blocks = append(blocks,
		para(1, "Input data flow", rect(40, 360, 110, 366), 5.5),
		para(1, "Figure 5.5 Captioned figure above", rect(120, 285, 280, 290), 5.5),
	)
	blocks = append(blocks, bodyRun(1, 100, 2)...)
	doc.Blocks = blocks
	return doc
}

func noteBoxBelowDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	note := pathG(1, rect(100, 200, 150, 240)) // 2,000 pt² box below caption
	note.Fill = [3]uint8{247, 245, 232}
	doc.Graphics = append(doc.Graphics,
		curvedG(1, rect(100, 300, 300, 400), [3]uint8{200, 80, 60}),
		note,
	)
	blocks := bodyRun(1, 650, 4)
	blocks = append(blocks,
		para(1, "Figure 5.6 Figure with NOTE box below", rect(120, 285, 280, 290), 5.5),
		para(1, "NOTE", rect(105, 220, 140, 226), testBody),
		para(1, "Note body text stays in flow", rect(105, 205, 230, 211), testBody),
	)
	blocks = append(blocks, bodyRun(1, 100, 2)...)
	doc.Blocks = blocks
	return doc
}

func listingBarBelowDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	bar := pathG(1, rect(100, 230, 472, 244)) // 5,208 pt² listing title bar
	bar.Fill = [3]uint8{112, 166, 204}
	doc.Graphics = append(doc.Graphics,
		curvedG(1, rect(100, 300, 300, 400), [3]uint8{200, 80, 60}),
		bar,
	)
	blocks := bodyRun(1, 650, 4)
	blocks = append(blocks,
		para(1, "Figure 5.7 Figure with listing title bar below", rect(120, 285, 280, 290), 5.5),
		monoLine(1, "func main() {", rect(110, 250, 300, 256), 5),
		monoLine(1, "    print(\"hello\")", rect(110, 210, 300, 216), 5),
		monoLine(1, "}", rect(110, 197, 300, 203), 5),
	)
	blocks = append(blocks, bodyRun(1, 100, 2)...)
	doc.Blocks = blocks
	return doc
}

func exerciseBoxAboveDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	exercise := pathG(1, rect(100, 330, 350, 430)) // 25,000 pt² box above figure
	exercise.Fill = [3]uint8{247, 245, 232}
	doc.Graphics = append(doc.Graphics,
		exercise,
		curvedG(1, rect(100, 200, 300, 260), [3]uint8{200, 80, 60}),
	)
	blocks := bodyRun(1, 650, 4)
	blocks = append(blocks,
		para(1, "Figure 5.8 Figure below an exercise box", rect(120, 185, 280, 190), 5.5),
		para(1, "This body paragraph line separates the exercise", rect(100, 295, 350, 301), testBody),
		para(1, "Another body line stays outside the figure text", rect(100, 280, 350, 286), testBody),
		para(1, "Exercise 2.1 Byte pair encoding", rect(110, 390, 300, 398), testBody),
		para(1, "Try the BPE tokenizer from the text", rect(110, 370, 300, 378), testBody),
	)
	blocks = append(blocks, bodyRun(1, 100, 2)...)
	doc.Blocks = blocks
	return doc
}

func proseMentionDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics, pathG(1, rect(100, 200, 180, 230)))
	blocks := bodyRun(1, 650, 4)
	blocks = append(blocks,
		para(1, "Figure 3.7 shows the pipeline in detail.", rect(100, 184, 300, 190), testBody),
	)
	doc.Blocks = blocks
	return doc
}

func tableDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics,
		ruleG(1, rect(100, 300, 400, 301.5)),
		ruleG(1, rect(100, 280, 400, 281.5)),
		ruleG(1, rect(100, 260, 400, 261.5)),
	)
	// Three differently filled header cells pass the drawn-complexity guard,
	// so only the table rule-span guard rejects this cluster.
	for i, fill := range [][3]uint8{{100, 150, 200}, {80, 160, 90}, {220, 80, 60}} {
		cell := pathG(1, rect(110+float64(i)*100, 255, 180+float64(i)*100, 305))
		cell.Fill = fill
		doc.Graphics = append(doc.Graphics, cell)
	}
	blocks := bodyRun(1, 650, 4)
	blocks = append(blocks,
		lineBlock(1, "Table 1.1 The pretraining dataset", 110, 240, 245, 5.5),
	)
	doc.Blocks = blocks
	return doc
}

func overlappingCoverDocument() idm.Document {
	page := testPage(1)
	page.TextCoverage = 0.02
	doc := idm.Document{Pages: []idm.Page{page}}
	// Exact union 0.565 of the page, bbox union 0.665, sum 0.70: only the
	// exact union stays below the 0.60 cover threshold.
	a := pathG(1, rect(0, 0, 531*0.50, 666*0.70))
	a.Fill = [3]uint8{100, 150, 200}
	b := pathG(1, rect(531*0.20, 666*0.25, 531*0.70, 666*0.95))
	b.Fill = [3]uint8{200, 80, 60}
	doc.Graphics = append(doc.Graphics, a, b)
	return doc
}

func whiteCoverDocument() idm.Document {
	page := testPage(1)
	page.TextCoverage = 0.02
	doc := idm.Document{Pages: []idm.Page{page}}
	white := pathG(1, rect(0, 0, 531, 666))
	white.Fill = [3]uint8{255, 255, 255}
	doc.Graphics = append(doc.Graphics, white)
	return doc
}

func subBodyBoundaryBandDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics,
		curvedG(1, rect(100, 200, 300, 260), [3]uint8{200, 80, 60}),
		curvedG(1, rect(100, 360, 300, 420), [3]uint8{100, 150, 200}),
	)
	blocks := bodyRun(1, 650, 4)
	blocks = append(blocks,
		para(1, "Figure 3.26 Two panels with an annotation between", rect(120, 185, 300, 190), 5.5),
		para(1, "Perform two matrix multiplications to obtain", rect(100, 300, 300, 306), 0.90*testBody),
	)
	blocks = append(blocks, bodyRun(1, 50, 2)...)
	doc.Blocks = blocks
	return doc
}

func verticalWordmarkNotMergedDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics,
		imageG(1, rect(150, 400, 370, 540)),
		curvedG(1, rect(150, 600, 220, 630), [3]uint8{64, 64, 64}),
	)
	doc.Blocks = bodyRun(1, 650, 4)
	return doc
}

func captionInsideClusterDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	for i, fill := range [][3]uint8{{100, 150, 200}, {80, 160, 90}, {220, 80, 60}} {
		p := curvedG(1, rect(100+float64(i)*64, 200, 160+float64(i)*64, 300), fill)
		doc.Graphics = append(doc.Graphics, p)
	}
	blocks := bodyRun(1, 650, 4)
	blocks = append(blocks,
		lineBlock(1, "Figure 6.7 Caption inside cluster", 120, 240, 246, 5.5),
	)
	blocks = append(blocks, bodyRun(1, 100, 2)...)
	doc.Blocks = blocks
	return doc
}

func frameFilterDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	bg := pathG(1, rect(0, 0, 531, 666))
	bg.Segments = 4
	bg.Fill = [3]uint8{240, 235, 210}
	doc.Graphics = append(doc.Graphics,
		bg,
		curvedG(1, rect(150, 250, 190, 290), [3]uint8{100, 150, 200}),
		curvedG(1, rect(194, 250, 234, 290), [3]uint8{200, 80, 60}),
		curvedG(1, rect(238, 250, 270, 290), [3]uint8{40, 160, 90}),
	)
	return doc
}

func ruleConnectorDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics,
		curvedG(1, rect(100, 200, 130, 230), [3]uint8{100, 150, 200}),
		curvedG(1, rect(104, 204, 134, 234), [3]uint8{200, 80, 60}),
		curvedG(1, rect(160, 200, 190, 230), [3]uint8{40, 160, 90}),
		ruleG(1, rect(137, 200, 157, 201.5)),
	)
	return doc
}

func speckRejectedDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	speck := pathG(1, rect(207, 200, 208.5, 201.5)) // 2.25 pt², below the 4 pt² floor
	speck.Fill = [3]uint8{40, 160, 90}
	doc.Graphics = append(doc.Graphics,
		curvedG(1, rect(100, 200, 150, 260), [3]uint8{100, 150, 200}),
		curvedG(1, rect(154, 200, 204, 260), [3]uint8{200, 80, 60}),
		speck,
	)
	return doc
}

func smallComplexDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics,
		curvedG(1, rect(100, 200, 122, 225), [3]uint8{100, 150, 200}),
		curvedG(1, rect(126, 200, 148, 225), [3]uint8{200, 80, 60}),
		curvedG(1, rect(152, 200, 170, 225), [3]uint8{40, 160, 90}),
	)
	return doc
}

func rawAreaBelowFloorDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	// Raw cluster bbox 70x35 = 2450 pt² (< 2500); the padded region box is
	// 74x39 = 2886 pt², which must not rescue it.
	doc.Graphics = append(doc.Graphics,
		curvedG(1, rect(100, 200, 122, 235), [3]uint8{100, 150, 200}),
		curvedG(1, rect(126, 200, 148, 235), [3]uint8{200, 80, 60}),
		curvedG(1, rect(152, 200, 170, 235), [3]uint8{40, 160, 90}),
	)
	return doc
}

func sameFillPathsDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics,
		pathG(1, rect(100, 200, 140, 240)),
		pathG(1, rect(144, 200, 184, 240)),
		pathG(1, rect(188, 200, 228, 240)),
	)
	return doc
}

func sidebarWithLogoDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	outer := pathG(1, rect(100, 300, 350, 400))
	outer.Fill = [3]uint8{247, 245, 232}
	inner := pathG(1, rect(105, 305, 345, 395))
	inner.Fill = [3]uint8{230, 228, 215}
	logo := imageG(1, rect(110, 305, 270, 395)) // 14,400 pt² > 40% of panel
	doc.Graphics = append(doc.Graphics, outer, inner, logo)
	doc.Blocks = append(doc.Blocks,
		labelLine(1, "Sidebar", 200, 350, testBody),
	)
	return doc
}

func p7LikeDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	outer := pathG(1, rect(100, 200, 400, 350))
	outer.Fill = [3]uint8{13, 80, 87}
	middle := pathG(1, rect(120, 220, 380, 330))
	middle.Fill = [3]uint8{0, 0, 0}
	inner := pathG(1, rect(140, 240, 360, 310))
	inner.Fill = [3]uint8{13, 80, 87}
	doc.Graphics = append(doc.Graphics, outer, middle, inner)
	doc.Blocks = append(doc.Blocks,
		para(1, "Shared Environment", rect(160, 270, 300, 280), testBody),
		para(1, "CODE <>", rect(160, 290, 240, 300), testBody),
	)
	return doc
}

func splitDiagramDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics,
		curvedG(1, rect(100, 200, 122, 250), [3]uint8{100, 150, 200}),
		curvedG(1, rect(126, 200, 148, 250), [3]uint8{200, 80, 60}),
		curvedG(1, rect(152, 200, 174, 250), [3]uint8{40, 160, 90}),
		curvedG(1, rect(194, 200, 216, 250), [3]uint8{100, 150, 200}),
		curvedG(1, rect(218, 200, 240, 250), [3]uint8{200, 80, 60}),
		curvedG(1, rect(242, 200, 264, 250), [3]uint8{40, 160, 90}),
	)
	doc.Blocks = bodyRun(1, 650, 4)
	return doc
}

func splitDiagramBoundaryDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics,
		curvedG(1, rect(100, 200, 122, 250), [3]uint8{100, 150, 200}),
		curvedG(1, rect(126, 200, 148, 250), [3]uint8{200, 80, 60}),
		curvedG(1, rect(152, 200, 174, 250), [3]uint8{40, 160, 90}),
		curvedG(1, rect(224, 200, 246, 250), [3]uint8{100, 150, 200}),
		curvedG(1, rect(248, 200, 270, 250), [3]uint8{200, 80, 60}),
		curvedG(1, rect(272, 200, 298, 250), [3]uint8{40, 160, 90}),
	)
	blocks := bodyRun(1, 650, 4)
	blocks = append(blocks,
		para(1, "alpha beta gamma delta epsilon", rect(182, 215, 212, 221), testBody),
	)
	doc.Blocks = blocks
	return doc
}

// calloutContinuationDocument models a wrapped bold callout beside a figure:
// the first line touches the cluster, the second and third extend upward only
// by transitive continuation, while a full-width body line and a line beyond
// it stay text.
func calloutContinuationDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics,
		curvedG(1, rect(100, 280, 300, 340), [3]uint8{100, 150, 200}),
	)
	blocks := bodyRun(1, 650, 4)
	blocks = append(blocks,
		lineBlock(1, "Figure 9.9 Callout continuation", 110, 210, 216, 5.5),
		lineBlock(1, "The LLM has a", 250, 341, 347, 6.0),
		lineBlock(1, "few basic capabilities", 250, 349, 355, 6.5),
		lineBlock(1, "after pretraining.", 250, 357, 363, 7.0),
		para(1, "This full width body sentence stays text.", rect(150, 365, 450, 371), 6.7),
		lineBlock(1, "far continuation blocked", 250, 373, 379, 7.0),
	)
	doc.Blocks = blocks
	return doc
}

// cropSafetyDocument models a thick-stroked figure path plus a tiny attached
// arrowhead: both expand the crop box, while the raw cluster area is unchanged.
func cropSafetyDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	body := curvedG(1, rect(100, 300, 150, 360), [3]uint8{100, 150, 200})
	body.StrokeWidth = 4
	arrowhead := pathG(1, rect(156, 330, 157.8, 331.8))
	arrowhead.Curved = true
	doc.Graphics = append(doc.Graphics, body, arrowhead)
	blocks := bodyRun(1, 650, 4)
	blocks = append(blocks,
		para(1, "Figure 1.1 Stroke and arrowhead crop", rect(100, 280, 250, 286), 5.5),
	)
	doc.Blocks = blocks
	return doc
}

// cropSafetyCapDocument checks that an unscaled huge stroke width from a
// scaled slide producer is capped rather than ballooning the crop.
func cropSafetyCapDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	body := curvedG(1, rect(100, 300, 150, 360), [3]uint8{100, 150, 200})
	body.StrokeWidth = 400
	doc.Graphics = append(doc.Graphics, body)
	blocks := bodyRun(1, 650, 4)
	blocks = append(blocks,
		para(1, "Figure 1.2 Capped stroke pad crop", rect(100, 280, 250, 286), 5.5),
	)
	doc.Blocks = blocks
	return doc
}

// inCropLabelsDocument places small annotation lines between two wide-set
// panels: they are inside the final region bbox but outside every cluster's
// capture pad, so only the in-crop pass can claim them. Full-width body prose
// and a Figure prose mention stay text.
func inCropLabelsDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics,
		curvedG(1, rect(100, 300, 130, 400), [3]uint8{100, 150, 200}),
		curvedG(1, rect(310, 300, 340, 400), [3]uint8{200, 80, 60}),
	)
	blocks := bodyRun(1, 650, 4)
	blocks = append(blocks,
		para(1, "Figure 9.8 Wide panels with gap annotations", rect(100, 285, 340, 291), 5.5),
		para(1, "callout text", rect(200, 350, 260, 356), 5.5),
		para(1, "Short bold label", rect(200, 335, 250, 341), 6.7),
		para(1, "This full width body prose stays in the text flow.", rect(138, 370, 302, 376), 6.7),
		para(1, "Figure 1.2 trend", rect(190, 320, 290, 326), 7.0),
	)
	doc.Blocks = blocks
	return doc
}

// straddlingRightDocument models p228-shaped straddlers: lines partly inside
// or just beyond the right crop edge, including a chained straddler reached
// only after the first one expands the bbox. A full-width body line stays text.
func straddlingRightDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics, curvedG(1, rect(100, 300, 300, 400), [3]uint8{100, 150, 200}))
	blocks := bodyRun(1, 650, 4)
	blocks = append(blocks,
		para(1, "Figure 8.2 Right edge straddlers", rect(110, 280, 280, 286), 5.5),
		para(1, "Long right label", rect(260, 350, 380, 356), 5.5),
		para(1, "edge straddler", rect(382, 320, 450, 326), 7.5),
		para(1, "chained straddler", rect(454, 340, 520, 346), 5.5),
		para(1, "This full width body sentence stays in the text flow.", rect(500, 370, 760, 376), 6.7),
	)
	doc.Blocks = blocks
	return doc
}

// straddlingLeftDocument models p256-shaped straddlers chained off the left
// crop edge beyond the capture pad of the clusters.
func straddlingLeftDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics, curvedG(1, rect(250, 300, 450, 400), [3]uint8{200, 80, 60}))
	blocks := bodyRun(1, 650, 4)
	blocks = append(blocks,
		para(1, "Figure 8.3 Left edge straddlers", rect(250, 280, 420, 286), 5.5),
		para(1, "Long left label", rect(170, 350, 260, 356), 5.5),
		para(1, "left edge straddler", rect(120, 320, 168, 326), 7.5),
		para(1, "chained left one", rect(80, 340, 115, 346), 5.5),
		para(1, "chained left two", rect(50, 330, 78, 336), 7.2),
	)
	doc.Blocks = blocks
	return doc
}

// calloutFontToleranceDocument checks relative callout font tolerance in both
// directions: 6.44->5.75 and 5.69->6.47 exceed 0.6 pt but stay within 15%.
func calloutFontToleranceDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics, curvedG(1, rect(100, 300, 300, 400), [3]uint8{100, 150, 200}))
	blocks := bodyRun(1, 650, 4)
	blocks = append(blocks,
		para(1, "Figure 8.4 Callout font tolerance", rect(110, 280, 280, 286), 5.5),
		para(1, "First callout label", rect(110, 398, 170, 404), 6.44),
		// Continuation lines sit 6 pt above their parents, outside the 2 pt
		// straddle reach, so only relative callout growth can claim them.
		para(1, "second wrapped line", rect(110, 410, 170, 416), 5.75),
		para(1, "Other callout head", rect(220, 398, 280, 404), 5.69),
		para(1, "larger continuation", rect(220, 410, 280, 416), 6.47),
	)
	doc.Blocks = blocks
	return doc
}

// sameLineFragmentDocument models p353-shaped same-line fragments sitting to
// the right of existing labels across a small horizontal gap.
func sameLineFragmentDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics, curvedG(1, rect(100, 300, 250, 400), [3]uint8{100, 150, 200}))
	blocks := bodyRun(1, 650, 4)
	blocks = append(blocks,
		para(1, "Figure 8.5 Same line fragments", rect(110, 280, 280, 286), 5.5),
		para(1, "Parent label", rect(252, 350, 290, 356), 6.4),
		// Fragments sit 6 pt away: outside the 2 pt straddle reach, inside
		// 1.5x line height (9 pt) for same-line callout growth.
		para(1, "layers", rect(296, 350, 330, 356), 6.4),
		para(1, "layers.", rect(336, 350, 370, 356), 6.4),
		para(1, "far fragment", rect(385, 350, 420, 356), 6.4),
	)
	doc.Blocks = blocks
	return doc
}

// sparseAnnotationsDocument holds only a captioned cluster and two wrapped
// body-size callout lines. The column width must fall back to the page width
// less margins rather than measuring the 120 pt callout as the column.
func sparseAnnotationsDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics, curvedG(1, rect(100, 300, 300, 400), [3]uint8{100, 150, 200}))
	doc.Blocks = []idm.Block{
		para(1, "Figure 7.1 Sparse annotations", rect(100, 280, 250, 286), 6.0),
		para(1, "first callout annotation line here", rect(250, 398, 370, 406), 8.0),
		para(1, "second callout annotation line here", rect(250, 414, 370, 422), 8.0),
	}
	return doc
}

// promotedBoundaryDocument models p213: callout continuation promotes lines
// that are themselves body boundary lines; a later in-crop neighbour must not
// be blocked by those now-label lines.
func promotedBoundaryDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics, curvedG(1, rect(100, 300, 300, 400), [3]uint8{100, 150, 200}))
	blocks := bodyRun(1, 650, 4)
	blocks = append(blocks,
		para(1, "Figure 8.6 Promoted boundary labels", rect(110, 280, 280, 286), 5.5),
		para(1, "Base label line", rect(200, 300, 300, 306), 6.4),
		para(1, "promoted boundary line one", rect(200, 288, 300, 294), 6.4),
		para(1, "promoted boundary line two here", rect(200, 280, 300, 286), 6.4),
		para(1, "in crop neighbour", rect(200, 274, 280, 280), 4.0),
	)
	doc.Blocks = blocks
	return doc
}

// p235BracesDocument models JSON braces left of the crop beside mono labels.
func p235BracesDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics, curvedG(1, rect(100, 300, 500, 520), [3]uint8{100, 150, 200}))
	blocks := bodyRun(1, 650, 4)
	blocks = append(blocks,
		para(1, "Figure 8.7 JSON braces beside code labels", rect(110, 280, 360, 286), 5.5),
		monoLine(1, `"instruction": "Convert 45 km"`, rect(85, 500, 300, 506), 4.2),
		monoLine(1, `"output": "45 km"`, rect(85, 440, 230, 446), 4.2),
		monoLine(1, `"instruction": "Spell word"`, rect(85, 380, 290, 386), 4.2),
		monoLine(1, `"output": "Occasion"`, rect(85, 350, 240, 356), 4.2),
		monoLine(1, "{", rect(72, 505, 74.2, 511.2), 6.35),
		monoLine(1, "}", rect(72, 460, 74.2, 466.2), 6.19),
		monoLine(1, "{", rect(72, 385, 74.2, 391.2), 6.02),
		monoLine(1, "}", rect(72, 345, 74.2, 351.2), 6.36),
	)
	doc.Blocks = blocks
	return doc
}

func textCardDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	card := pathG(1, rect(100, 200, 500, 300))
	card.Fill = [3]uint8{0, 0, 0}
	badge := pathG(1, rect(110, 270, 250, 290))
	badge.Fill = [3]uint8{7, 117, 115}
	badgeEdge := pathG(1, rect(110, 270.5, 250, 290.5))
	badgeEdge.Fill = [3]uint8{0, 0, 0}
	doc.Graphics = append(doc.Graphics, card, badge, badgeEdge)
	doc.Blocks = append(doc.Blocks,
		para(1, "View logs of all services. Debugging, teaching logs concept, showing errors live.",
			rect(120, 220, 450, 228), testBody),
	)
	return doc
}

func largeDiagramDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics,
		curvedG(1, rect(10, 100, 250, 400), [3]uint8{100, 150, 200}),
		curvedG(1, rect(240, 200, 500, 525), [3]uint8{200, 80, 60}),
		curvedG(1, rect(100, 300, 300, 500), [3]uint8{40, 160, 90}),
	)
	blocks := bodyRun(1, 650, 4)
	blocks = append(blocks, bodyRun(1, 50, 2)...)
	doc.Blocks = blocks
	return doc
}

func exactRasterDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics,
		curvedG(1, rect(100, 200, 400, 250), [3]uint8{100, 150, 200}),
		curvedG(1, rect(100, 230, 400, 280), [3]uint8{200, 80, 60}),
		curvedG(1, rect(100, 260, 400, 300), [3]uint8{40, 160, 90}),
	)
	// Three identical overlapping images: exact union is 9,600 pt² (30% of
	// the region), while summing them would give 28,800 pt² (91%).
	for i := 0; i < 3; i++ {
		doc.Graphics = append(doc.Graphics, imageG(1, rect(100, 210, 220, 290)))
	}
	return doc
}

func imageDominantDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics, imageG(1, rect(100, 200, 347, 400)))
	for i := 0; i < 3; i++ {
		y := 200 + float64(i)*50
		doc.Graphics = append(doc.Graphics, pathG(1, rect(350, y, 400, y+30)))
	}
	return doc
}

func smallImageNotDominantDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics,
		imageG(1, rect(100, 200, 160, 300)), // 6,000 / 20,000 = 30% of cluster
		curvedG(1, rect(100, 200, 300, 250), [3]uint8{100, 150, 200}),
		curvedG(1, rect(100, 250, 300, 300), [3]uint8{200, 80, 60}),
	)
	return doc
}

func subBodyAnnotationLinesDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics,
		curvedG(1, rect(100, 200, 160, 300), [3]uint8{100, 150, 200}),
		curvedG(1, rect(164, 200, 224, 300), [3]uint8{200, 80, 60}),
		curvedG(1, rect(228, 200, 300, 300), [3]uint8{40, 160, 90}),
	)
	blocks := bodyRun(1, 650, 4)
	annotations := []string{
		"Implements the data sampling and",
		"Pretrains the LLM on unlabeled",
		"model for further fine-tuning",
	}
	for i, text := range annotations {
		y1 := 285 - float64(i)*25
		blocks = append(blocks, para(1, text, rect(110, y1-6, 290, y1), 0.90*testBody))
	}
	blocks = append(blocks, bodyRun(1, 100, 2)...)
	doc.Blocks = blocks
	return doc
}

func twoBodyLinesDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics,
		curvedG(1, rect(100, 200, 160, 300), [3]uint8{100, 150, 200}),
		curvedG(1, rect(164, 200, 224, 300), [3]uint8{200, 80, 60}),
		curvedG(1, rect(228, 200, 300, 300), [3]uint8{40, 160, 90}),
	)
	doc.Blocks = append(doc.Blocks,
		para(1, "Docker made containers easy for everyone to use", rect(110, 250, 290, 258), testBody),
		para(1, "Kubernetes orchestrated many containers across the cluster", rect(110, 235, 290, 243), testBody),
	)
	return doc
}

func sidebarDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	box := pathG(1, rect(100, 300, 350, 400))
	box.Fill = [3]uint8{247, 245, 232}
	doc.Graphics = append(doc.Graphics, box)
	lines := []string{
		"Sidebar body line one keeps the callout in the text flow.",
		"Sidebar body line two keeps the callout in the text flow.",
		"Sidebar body line three keeps the callout in the text flow.",
		"Sidebar body line four keeps the callout in the text flow.",
	}
	for i, text := range lines {
		y1 := 390 - float64(i)*10
		doc.Blocks = append(doc.Blocks, para(1, text, rect(110, y1-6, 340, y1), testBody))
	}
	return doc
}

func listingBarDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	bar := pathG(1, rect(100, 300, 472, 314))
	bar.Fill = [3]uint8{112, 166, 204}
	doc.Graphics = append(doc.Graphics, bar)
	doc.Blocks = append(doc.Blocks,
		para(1, "Listing 2.1 A code listing title", rect(110, 302, 440, 310), testBody),
	)
	return doc
}

func chapterOpenerDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics,
		curvedG(1, rect(100, 300, 353, 420), [3]uint8{240, 235, 210}),
		curvedG(1, rect(110, 310, 160, 410), [3]uint8{120, 120, 120}),
		curvedG(1, rect(180, 300, 350, 420), [3]uint8{70, 100, 160}),
	)
	doc.Blocks = bodyRun(1, 120, 4)
	doc.Blocks = append(doc.Blocks,
		para(1, "Chapter opener title", rect(170, 360, 320, 390), 28),
	)
	return doc
}

func annotatedCodeDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics,
		curvedG(1, rect(100, 200, 140, 220), [3]uint8{220, 80, 60}),
		pathG(1, rect(144, 200, 184, 220)),
		pathG(1, rect(188, 200, 228, 220)),
	)
	doc.Graphics[1].Fill = [3]uint8{80, 160, 90}
	doc.Graphics[2].Fill = [3]uint8{70, 120, 200}
	code := []string{
		"func main() {",
		"    x := 1",
		"    y := 2",
		"}",
	}
	for i, text := range code {
		y1 := 216 - float64(i)*5
		doc.Blocks = append(doc.Blocks, monoLine(1, text, rect(105, y1-4, 223, y1), 5))
	}
	return doc
}

func annotatedBodyTextDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics,
		curvedG(1, rect(100, 200, 150, 260), [3]uint8{220, 80, 60}),
		curvedG(1, rect(154, 200, 204, 260), [3]uint8{80, 160, 90}),
		curvedG(1, rect(208, 200, 258, 260), [3]uint8{70, 120, 200}),
	)
	lines := []string{
		"alpha beta gamma delta epsilon",
		"zeta eta theta iota kappa",
		"lambda mu nu xi omicron",
		"pi rho sigma tau upsilon",
	}
	for i, text := range lines {
		y1 := 250 - float64(i)*10
		doc.Blocks = append(doc.Blocks, para(1, text, rect(105, y1-6, 230, y1), testBody))
	}
	return doc
}

func captionedCodeDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics,
		curvedG(1, rect(100, 200, 140, 260), [3]uint8{220, 80, 60}),
		pathG(1, rect(144, 200, 184, 260)),
		pathG(1, rect(188, 200, 228, 260)),
	)
	doc.Graphics[1].Fill = [3]uint8{80, 160, 90}
	doc.Graphics[2].Fill = [3]uint8{70, 120, 200}
	blocks := bodyRun(1, 650, 4)
	code := []string{
		"func main() {",
		"    x := 1",
		"    y := 2",
		"    print(x + y)",
		"}",
	}
	for i, text := range code {
		y1 := 250 - float64(i)*8
		blocks = append(blocks, monoLine(1, text, rect(105, y1-5, 225, y1), 5))
	}
	blocks = append(blocks,
		lineBlock(1, "Figure 4.1 Annotated listing", 100, 185, 190, 5.5),
	)
	doc.Blocks = blocks
	return doc
}

func slideDocument() idm.Document {
	doc := idm.Document{Pages: []idm.Page{testPage(1)}}
	doc.Graphics = append(doc.Graphics,
		curvedG(1, rect(20, 20, 520, 480), [3]uint8{235, 230, 205}),
		curvedG(1, rect(100, 100, 140, 140), [3]uint8{220, 80, 60}),
		curvedG(1, rect(200, 200, 240, 240), [3]uint8{80, 160, 90}),
	)
	return doc
}

func smallDiagramDocument() idm.Document {
	page := idm.Page{
		Number:     1,
		Width:      531,
		Height:     666,
		Provenance: idm.ProvenanceDigital,
	}
	doc := idm.Document{Pages: []idm.Page{page}}
	doc.Graphics = append(doc.Graphics,
		curvedG(1, rect(100, 200, 150, 240), [3]uint8{100, 150, 200}),
		pathG(1, rect(154, 200, 204, 240)),
		pathG(1, rect(208, 200, 250, 240)),
	)
	doc.Graphics[1].Fill = [3]uint8{200, 80, 40}
	doc.Graphics[2].Fill = [3]uint8{40, 160, 90}
	return doc
}

func clampedBoxDocument() idm.Document {
	page := testPage(1)
	page.Width, page.Height = 250, 350
	page.Box = rect(50, 50, 300, 400)
	doc := idm.Document{Pages: []idm.Page{page}}
	doc.Graphics = append(doc.Graphics,
		curvedG(1, rect(50, 50, 100, 120), [3]uint8{100, 150, 200}),
		pathG(1, rect(104, 50, 150, 120)),
		pathG(1, rect(120, 90, 150, 120)),
	)
	doc.Graphics[1].Fill = [3]uint8{200, 80, 40}
	doc.Graphics[2].Fill = [3]uint8{40, 160, 90}
	return doc
}

func passThroughDocument(upright bool, rotation int, withLabel bool) idm.Document {
	page := testPage(1)
	page.Rotation = rotation
	doc := idm.Document{Pages: []idm.Page{page}}
	box := rect(100, 200, 300, 400)
	doc.Graphics = append(doc.Graphics, imageG(1, box))
	doc.Blocks = append(doc.Blocks, figureBlock(1, box, upright))
	if withLabel {
		doc.Blocks = append(doc.Blocks, labelLine(1, "Inside label", 200, 300, testBody))
	}
	return doc
}

func coverLLMDocument() idm.Document {
	page := testPage(1)
	page.TextCoverage = 0.026
	doc := idm.Document{Pages: []idm.Page{page}}
	full := imageG(1, rect(-1.1, -1.1, 532.2, 667.1))
	full.InForm = true
	triangle := pathG(1, rect(398.4, 533, 540.4, 675))
	triangle.Fill = [3]uint8{209, 35, 42}
	doc.Graphics = append(doc.Graphics, full, triangle)
	doc.Blocks = append(doc.Blocks,
		para(1, "SCRATCH", rect(100, 500, 400, 530), 30),
		para(1, "FROM BUILD A Sebastian Raschka MANNING", rect(100, 440, 420, 470), 20),
	)
	return doc
}

func coverInvoiceP2Document() idm.Document {
	page := testPage(1)
	page.Width, page.Height = 595.5, 841.9
	page.Box = rect(0, 0, 595.5, 841.9)
	page.TextCoverage = 0.021
	doc := idm.Document{Pages: []idm.Page{page}}
	for i := 0; i < 5; i++ {
		white := pathG(1, rect(0, 697.9, 595.5, 841.9))
		white.Fill = [3]uint8{255, 255, 255}
		doc.Graphics = append(doc.Graphics, white)
	}
	doc.Blocks = append(doc.Blocks,
		para(1, strings.Repeat("a", 205), rect(60, 100, 500, 110), testBody),
	)
	return doc
}

func coverInvoiceP1Document() idm.Document {
	page := testPage(1)
	page.Width, page.Height = 595.5, 841.9
	page.Box = rect(0, 0, 595.5, 841.9)
	page.TextCoverage = 0.077
	doc := idm.Document{Pages: []idm.Page{page}}
	for i := 0; i < 16; i++ {
		y := 100 + float64(i)*30
		doc.Graphics = append(doc.Graphics, ruleG(1, rect(80, y, 500, y+1.5)))
	}
	doc.Blocks = append(doc.Blocks,
		para(1, strings.Repeat("b", 300), rect(60, 650, 500, 660), testBody),
		para(1, strings.Repeat("c", 286), rect(60, 630, 500, 640), testBody),
	)
	return doc
}

func coverHarryDocument() idm.Document {
	page := testPage(1)
	page.TextCoverage = 0
	doc := idm.Document{Pages: []idm.Page{page}}
	box := rect(20, 20, 511, 646) // ~0.87 of the page
	doc.Graphics = append(doc.Graphics, imageG(1, box))
	doc.Blocks = append(doc.Blocks, figureBlock(1, box, true))
	return doc
}

func coverPage4Document() idm.Document {
	var pages []idm.Page
	for i := 1; i <= 4; i++ {
		p := testPage(i)
		p.TextCoverage = 0.05
		pages = append(pages, p)
	}
	pages[3].TextCoverage = 0.01
	doc := idm.Document{Pages: pages}
	for i := 1; i <= 3; i++ {
		doc.Blocks = append(doc.Blocks, para(i, "Page text on an early page.", rect(60, 600, 300, 608), testBody))
	}
	doc.Blocks = append(doc.Blocks, para(4, "Cover text", rect(60, 600, 200, 620), 20))
	full := pathG(4, rect(0, 0, 531, 666))
	full.Segments = 4
	doc.Graphics = append(doc.Graphics, full)
	return doc
}

type detectCase struct {
	name  string
	build func() idm.Document
	check func(t *testing.T, doc idm.Document, regions []Region)
}

func detectingCase(name string, build func() idm.Document, check func(t *testing.T, doc idm.Document, regions []Region)) detectCase {
	return detectCase{name: name, build: build, check: check}
}

func expectNoRegions(t *testing.T, doc idm.Document, regions []Region) {
	t.Helper()
	if len(regions) != 0 {
		t.Fatalf("got %d regions, want none: %+v", len(regions), regions)
	}
}

func expectOneRegion(t *testing.T, doc idm.Document, regions []Region) Region {
	t.Helper()
	if len(regions) != 1 {
		t.Fatalf("got %d regions, want 1: %+v", len(regions), regions)
	}
	return regions[0]
}

func detectCases() []detectCase {
	return []detectCase{
		detectingCase("p25-like captioned vector figure", p25Document,
			func(t *testing.T, doc idm.Document, regions []Region) {
				r := expectOneRegion(t, doc, regions)
				if r.Page != 1 || r.Cover || r.Raster || r.PassThrough != -1 {
					t.Fatalf("unexpected region flags: %+v", r)
				}
				if !reflect.DeepEqual(r.Caption, []int{4, 5, 6, 7, 8}) {
					t.Fatalf("Caption = %v, want [4 5 6 7 8]", r.Caption)
				}
				if !reflect.DeepEqual(r.Labels, []int{2, 3}) {
					t.Fatalf("Labels = %v, want [2 3]", r.Labels)
				}
				if len(r.Images) != 0 {
					t.Fatalf("Images = %v, want none", r.Images)
				}
				// Labels at x 78..118 and 282..322 expand the cluster bbox
				// [100,201,300,340] before the 0.5x body pad.
				wantBox := rect(78-3.365, 201-3.365, 322+3.365, 340+3.365)
				if !rectNear(r.BBox, wantBox, 1e-9) {
					t.Fatalf("BBox = %v, want %v", r.BBox, wantBox)
				}
				for _, idx := range []int{0, 1, 9, 10} {
					if regionMentions(r, idx) {
						t.Fatalf("body paragraph block %d is part of region %+v", idx, r)
					}
				}
			}),
		detectingCase("straddling right edge labels grow to fixed point; body prose stays text", straddlingRightDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				r := expectOneRegion(t, doc, regions)
				if !reflect.DeepEqual(r.Caption, []int{4}) {
					t.Fatalf("Caption = %v, want [4]", r.Caption)
				}
				if !reflect.DeepEqual(r.Labels, []int{5, 6, 7}) {
					t.Fatalf("Labels = %v, want [5 6 7]", r.Labels)
				}
				if r.BBox.X1 < 520 {
					t.Fatalf("BBox = %v, want to include the chained straddler", r.BBox)
				}
			}),
		detectingCase("straddling left edge labels chain off the crop edge", straddlingLeftDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				r := expectOneRegion(t, doc, regions)
				if !reflect.DeepEqual(r.Caption, []int{4}) {
					t.Fatalf("Caption = %v, want [4]", r.Caption)
				}
				if !reflect.DeepEqual(r.Labels, []int{5, 6, 7, 8}) {
					t.Fatalf("Labels = %v, want [5 6 7 8]", r.Labels)
				}
				if r.BBox.X0 > 50 {
					t.Fatalf("BBox = %v, want to include chained left straddlers", r.BBox)
				}
			}),
		detectingCase("promoted labels do not block in-crop neighbours", promotedBoundaryDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				r := expectOneRegion(t, doc, regions)
				if !reflect.DeepEqual(r.Labels, []int{5, 6, 7, 8}) {
					t.Fatalf("Labels = %v, want [5 6 7 8]", r.Labels)
				}
				if r.BBox.Y0 > 274 {
					t.Fatalf("BBox = %v, want to include the in-crop neighbour", r.BBox)
				}
			}),
		detectingCase("punctuation-only JSON braces join mono labels and expand crop", p235BracesDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				r := expectOneRegion(t, doc, regions)
				if !reflect.DeepEqual(r.Caption, []int{4}) {
					t.Fatalf("Caption = %v, want [4]", r.Caption)
				}
				if !reflect.DeepEqual(r.Labels, []int{5, 6, 7, 8, 9, 10, 11, 12}) {
					t.Fatalf("Labels = %v, want all mono labels and braces [5..12]", r.Labels)
				}
				if r.BBox.X0 > 72 {
					t.Fatalf("BBox = %v, want crop to cover braces at x=72", r.BBox)
				}
			}),
		detectingCase("callout font tolerance is relative in both directions", calloutFontToleranceDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				r := expectOneRegion(t, doc, regions)
				if !reflect.DeepEqual(r.Caption, []int{4}) {
					t.Fatalf("Caption = %v, want [4]", r.Caption)
				}
				if !reflect.DeepEqual(r.Labels, []int{5, 6, 7, 8}) {
					t.Fatalf("Labels = %v, want [5 6 7 8]", r.Labels)
				}
			}),
		detectingCase("same-line callout fragments grow across a small horizontal gap", sameLineFragmentDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				r := expectOneRegion(t, doc, regions)
				if !reflect.DeepEqual(r.Caption, []int{4}) {
					t.Fatalf("Caption = %v, want [4]", r.Caption)
				}
				if !reflect.DeepEqual(r.Labels, []int{5, 6, 7}) {
					t.Fatalf("Labels = %v, want [5 6 7]", r.Labels)
				}
			}),
		detectingCase("sparse annotation page falls back to page column width", sparseAnnotationsDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				r := expectOneRegion(t, doc, regions)
				if !reflect.DeepEqual(r.Caption, []int{0}) {
					t.Fatalf("Caption = %v, want [0]", r.Caption)
				}
				if !reflect.DeepEqual(r.Labels, []int{1, 2}) {
					t.Fatalf("Labels = %v, want [1 2]", r.Labels)
				}
			}),
		detectingCase("crop safety pads thick strokes and keeps attached arrowheads", cropSafetyDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				r := expectOneRegion(t, doc, regions)
				if !reflect.DeepEqual(r.Caption, []int{4}) {
					t.Fatalf("Caption = %v, want [4]", r.Caption)
				}
				if len(r.Labels) != 0 {
					t.Fatalf("Labels = %v, want none", r.Labels)
				}
				// Path rect(100,300,150,360) strokeWidth 4 pads 3.5pt to
				// [96.5,296.5,153.5,363.5]; the tiny arrowhead at 156..157.8
				// joins the crop box; then the 3.365 region pad applies.
				wantBox := rect(96.5-3.365, 296.5-3.365, 157.8+3.365, 363.5+3.365)
				if !rectNear(r.BBox, wantBox, 1e-9) {
					t.Fatalf("BBox = %v, want %v", r.BBox, wantBox)
				}
			}),
		detectingCase("crop safety caps huge scaled stroke widths", cropSafetyCapDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				r := expectOneRegion(t, doc, regions)
				if !reflect.DeepEqual(r.Caption, []int{4}) {
					t.Fatalf("Caption = %v, want [4]", r.Caption)
				}
				// Half of strokeWidth 400 is capped at 6pt plus 1.5pt = 7.5pt.
				wantBox := rect(100-7.5-3.365, 300-7.5-3.365, 150+7.5+3.365, 360+7.5+3.365)
				if !rectNear(r.BBox, wantBox, 1e-9) {
					t.Fatalf("BBox = %v, want %v", r.BBox, wantBox)
				}
			}),
		detectingCase("in-crop gap annotations become labels; body prose and Figure mention stay text", inCropLabelsDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				r := expectOneRegion(t, doc, regions)
				if !reflect.DeepEqual(r.Caption, []int{4}) {
					t.Fatalf("Caption = %v, want [4]", r.Caption)
				}
				if !reflect.DeepEqual(r.Labels, []int{5, 6}) {
					t.Fatalf("Labels = %v, want [5 6]", r.Labels)
				}
			}),
		detectingCase("wrapped callout lines grow transitively but body line stops", calloutContinuationDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				r := expectOneRegion(t, doc, regions)
				if !reflect.DeepEqual(r.Caption, []int{4}) {
					t.Fatalf("Caption = %v, want [4]", r.Caption)
				}
				if !reflect.DeepEqual(r.Labels, []int{5, 6, 7}) {
					t.Fatalf("Labels = %v, want [5 6 7]", r.Labels)
				}
				if r.BBox.Y1 < 363 {
					t.Fatalf("BBox = %v, want to include the grown callout line", r.BBox)
				}
			}),
		detectingCase("p27-like tiled screenshot with callouts", p27Document,
			func(t *testing.T, doc idm.Document, regions []Region) {
				r := expectOneRegion(t, doc, regions)
				if !r.Raster {
					t.Fatalf("Raster = false, want true: %+v", r)
				}
				if r.PassThrough != -1 {
					t.Fatalf("PassThrough = %d, want -1", r.PassThrough)
				}
				if !reflect.DeepEqual(r.Images, []int{0, 1, 2}) {
					t.Fatalf("Images = %v, want [0 1 2]", r.Images)
				}
				if !reflect.DeepEqual(r.Labels, []int{5, 6}) {
					t.Fatalf("Labels = %v, want [5 6]", r.Labels)
				}
				if !reflect.DeepEqual(r.Caption, []int{7, 8}) {
					t.Fatalf("Caption = %v, want [7 8]", r.Caption)
				}
				wantBox := rect(90-3.365, 350-3.365, 440+3.365, 611.4+3.365)
				if !rectNear(r.BBox, wantBox, 1e-9) {
					t.Fatalf("BBox = %v, want %v", r.BBox, wantBox)
				}
			}),
		detectingCase("p34/p280-like right-side caption", rightCaptionDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				r := expectOneRegion(t, doc, regions)
				if !reflect.DeepEqual(r.Caption, []int{4, 5}) {
					t.Fatalf("Caption = %v, want [4 5]", r.Caption)
				}
				if len(r.Labels) != 0 {
					t.Fatalf("Labels = %v, want none", r.Labels)
				}
				wantBox := rect(80-3.365, 300-3.365, 200+3.365, 320+3.365)
				if !rectNear(r.BBox, wantBox, 1e-9) {
					t.Fatalf("BBox = %v, want %v", r.BBox, wantBox)
				}
			}),
		detectingCase("caption at 6.45pt (0.96x body) accepted", caption645Document,
			func(t *testing.T, doc idm.Document, regions []Region) {
				r := expectOneRegion(t, doc, regions)
				if !reflect.DeepEqual(r.Caption, []int{4}) {
					t.Fatalf("Caption = %v, want [4]", r.Caption)
				}
			}),
		detectingCase("0.90x body annotation line is not a band boundary", subBodyBoundaryBandDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				r := expectOneRegion(t, doc, regions)
				if !reflect.DeepEqual(r.Caption, []int{4}) {
					t.Fatalf("Caption = %v, want [4]", r.Caption)
				}
				wantBox := rect(100-3.365, 200-3.365, 300+3.365, 420+3.365)
				if !rectNear(r.BBox, wantBox, 1e-9) {
					t.Fatalf("BBox = %v, want %v (upper panel included)", r.BBox, wantBox)
				}
			}),
		detectingCase("stacked small wordmark stays out of screenshot region", verticalWordmarkNotMergedDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				r := expectOneRegion(t, doc, regions)
				wantBox := rect(150-3.365, 400-3.365, 370+3.365, 540+3.365)
				if !rectNear(r.BBox, wantBox, 1e-9) {
					t.Fatalf("BBox = %v, want %v (wordmark excluded)", r.BBox, wantBox)
				}
			}),
		detectingCase("caption line inside cluster bbox is never a label", captionInsideClusterDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				r := expectOneRegion(t, doc, regions)
				if !reflect.DeepEqual(r.Caption, []int{4}) {
					t.Fatalf("Caption = %v, want [4]", r.Caption)
				}
				if len(r.Labels) != 0 {
					t.Fatalf("Labels = %v, want none (caption excluded)", r.Labels)
				}
			}),
		detectingCase("below caption gap 21.2pt (p28-like) anchored", func() idm.Document {
			return belowCaptionDocument(21.2, "Figure 1.3 Pretraining corpus pipeline", 5.5)
		}, func(t *testing.T, doc idm.Document, regions []Region) {
			r := expectOneRegion(t, doc, regions)
			if !reflect.DeepEqual(r.Caption, []int{4}) {
				t.Fatalf("Caption = %v, want [4]", r.Caption)
			}
		}),
		detectingCase("below caption gap 71pt (p235-like) anchored", func() idm.Document {
			return belowCaptionDocument(71, "Figure A.12 Deep appendix figure", 5.5)
		}, func(t *testing.T, doc idm.Document, regions []Region) {
			r := expectOneRegion(t, doc, regions)
			if !reflect.DeepEqual(r.Caption, []int{4}) {
				t.Fatalf("Caption = %v, want [4]", r.Caption)
			}
		}),
		detectingCase("below caption gap beyond 11x body rejected", func() idm.Document {
			return belowCaptionDocument(75, "Figure 1.3 Too far below the figure", 5.5)
		}, func(t *testing.T, doc idm.Document, regions []Region) {
			expectNoRegions(t, doc, regions)
		}),
		detectingCase("appendix caption Figure A.6 accepted", func() idm.Document {
			return belowCaptionDocument(15, "Figure A.6 Tensors with different ranks", 5.5)
		}, func(t *testing.T, doc idm.Document, regions []Region) {
			r := expectOneRegion(t, doc, regions)
			if !reflect.DeepEqual(r.Caption, []int{4}) {
				t.Fatalf("Caption = %v, want [4]", r.Caption)
			}
		}),
		detectingCase("appendix prose mention at body size rejected", func() idm.Document {
			return belowCaptionDocument(15, "Figure E.1 illustrates the model layout", testBody)
		}, func(t *testing.T, doc idm.Document, regions []Region) {
			expectNoRegions(t, doc, regions)
		}),
		detectingCase("mixed caption sizes 6.45 to 5.45 (p81-like)", func() idm.Document {
			return mixedCaptionDocument([]float64{6.45, 5.45},
				[]string{"Figure 3.9 Attention matrix", "second caption line in smaller type"}, false)
		}, func(t *testing.T, doc idm.Document, regions []Region) {
			r := expectOneRegion(t, doc, regions)
			if !reflect.DeepEqual(r.Caption, []int{4, 5}) {
				t.Fatalf("Caption = %v, want [4 5]", r.Caption)
			}
		}),
		detectingCase("mixed caption sizes 5.50 to 6.45 (p83-like)", func() idm.Document {
			return mixedCaptionDocument([]float64{5.5, 6.45},
				[]string{"Figure 3.11 Attention mask", "second caption line in larger type"}, false)
		}, func(t *testing.T, doc idm.Document, regions []Region) {
			r := expectOneRegion(t, doc, regions)
			if !reflect.DeepEqual(r.Caption, []int{4, 5}) {
				t.Fatalf("Caption = %v, want [4 5]", r.Caption)
			}
		}),
		detectingCase("mixed caption sizes 5.63 to 6.33 (p51-like)", func() idm.Document {
			return mixedCaptionDocument([]float64{5.63, 6.33},
				[]string{"Figure 2.8 Training loss", "second caption line in slightly larger type"}, false)
		}, func(t *testing.T, doc idm.Document, regions []Region) {
			r := expectOneRegion(t, doc, regions)
			if !reflect.DeepEqual(r.Caption, []int{4, 5}) {
				t.Fatalf("Caption = %v, want [4 5]", r.Caption)
			}
		}),
		detectingCase("continuation font difference over 1.2 rejected", func() idm.Document {
			return mixedCaptionDocument([]float64{5.3, 6.6},
				[]string{"Figure 2.9 Too different", "second line outside tolerance"}, false)
		}, func(t *testing.T, doc idm.Document, regions []Region) {
			r := expectOneRegion(t, doc, regions)
			if !reflect.DeepEqual(r.Caption, []int{4}) {
				t.Fatalf("Caption = %v, want [4]", r.Caption)
			}
		}),
		detectingCase("continuation font above body size rejected", func() idm.Document {
			return mixedCaptionDocument([]float64{6.5, 7.0},
				[]string{"Figure 2.10 Slightly below body", "line above body size"}, false)
		}, func(t *testing.T, doc idm.Document, regions []Region) {
			r := expectOneRegion(t, doc, regions)
			if !reflect.DeepEqual(r.Caption, []int{4}) {
				t.Fatalf("Caption = %v, want [4]", r.Caption)
			}
		}),
		detectingCase("spatial continuation skips interleaved block", func() idm.Document {
			return mixedCaptionDocument([]float64{5.5, 5.5},
				[]string{"Figure 2.11 Interleaved extraction", "second line belongs to caption"}, true)
		}, func(t *testing.T, doc idm.Document, regions []Region) {
			r := expectOneRegion(t, doc, regions)
			if !reflect.DeepEqual(r.Caption, []int{4, 6}) {
				t.Fatalf("Caption = %v, want [4 6]", r.Caption)
			}
		}),
		detectingCase("caption band captures both sub-panels", bandBelowDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				r := expectOneRegion(t, doc, regions)
				if !reflect.DeepEqual(r.Caption, []int{4}) {
					t.Fatalf("Caption = %v, want [4]", r.Caption)
				}
				wantBox := rect(100-3.365, 260-3.365, 310+3.365, 340+3.365)
				if !rectNear(r.BBox, wantBox, 1e-9) {
					t.Fatalf("BBox = %v, want %v", r.BBox, wantBox)
				}
			}),
		detectingCase("callout centres outside expansion still label via line intersection", orNearCalloutDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				r := expectOneRegion(t, doc, regions)
				if !reflect.DeepEqual(r.Caption, []int{5}) {
					t.Fatalf("Caption = %v, want [5]", r.Caption)
				}
				if !reflect.DeepEqual(r.Labels, []int{4}) {
					t.Fatalf("Labels = %v, want [4]", r.Labels)
				}
			}),
		detectingCase("unanchored caption line inside cluster is never a label", unanchoredCaptionInsideDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				r := expectOneRegion(t, doc, regions)
				if len(r.Caption) != 0 {
					t.Fatalf("Caption = %v, want none (line is unanchored)", r.Caption)
				}
				if len(r.Labels) != 0 {
					t.Fatalf("Labels = %v, want none (regex caption line excluded)", r.Labels)
				}
			}),
		detectingCase("nil-Image figure block does not suppress cover detection", coverNilImageBlockDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				r := expectOneRegion(t, doc, regions)
				if !r.Cover {
					t.Fatalf("Cover = false, want true: %+v", r)
				}
			}),
		detectingCase("cluster below caption stays outside caption band", bandBelowCaptionDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				if len(regions) != 2 {
					t.Fatalf("got %d regions, want 2 (captioned figure + separate lower diagram): %+v", len(regions), regions)
				}
				captioned := 0
				for _, r := range regions {
					if len(r.Caption) > 0 {
						captioned++
						wantBox := rect(100-3.365, 300-3.365, 300+3.365, 400+3.365)
						if !rectNear(r.BBox, wantBox, 1e-9) {
							t.Fatalf("captioned BBox = %v, want %v (lower cluster excluded)", r.BBox, wantBox)
						}
					}
				}
				if captioned != 1 {
					t.Fatalf("got %d captioned regions, want 1", captioned)
				}
			}),
		detectingCase("image dominance complexity uses exact image union", imageUnionComplexityDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				expectNoRegions(t, doc, regions)
			}),
		detectingCase("labels never test the hollow union between clusters", hollowUnionDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				r := expectOneRegion(t, doc, regions)
				if !reflect.DeepEqual(r.Caption, []int{4}) {
					t.Fatalf("Caption = %v, want [4]", r.Caption)
				}
				if len(r.Labels) != 0 {
					t.Fatalf("Labels = %v, want none (gap body line is not a label)", r.Labels)
				}
			}),
		detectingCase("body boundary stops caption band growth", boundaryBandDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				r := expectOneRegion(t, doc, regions)
				if !reflect.DeepEqual(r.Caption, []int{4}) {
					t.Fatalf("Caption = %v, want [4]", r.Caption)
				}
				wantBox := rect(100-3.365, 300-3.365, 200+3.365, 340+3.365)
				if !rectNear(r.BBox, wantBox, 1e-9) {
					t.Fatalf("BBox = %v, want %v (upper cluster must stay separate)", r.BBox, wantBox)
				}
			}),
		detectingCase("appendix side caption captures all left clusters in band", sideBandDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				r := expectOneRegion(t, doc, regions)
				if !reflect.DeepEqual(r.Caption, []int{4}) {
					t.Fatalf("Caption = %v, want [4]", r.Caption)
				}
				wantBox := rect(100-3.365, 300-3.365, 200+3.365, 400+3.365)
				if !rectNear(r.BBox, wantBox, 1e-9) {
					t.Fatalf("BBox = %v, want %v", r.BBox, wantBox)
				}
			}),
		detectingCase("two stacked figures with captions give two regions", stackedCaptionsDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				if len(regions) != 2 {
					t.Fatalf("got %d regions, want 2: %+v", len(regions), regions)
				}
				for i, r := range regions {
					if len(r.Caption) != 1 {
						t.Fatalf("region %d Caption = %v, want one caption line", i, r.Caption)
					}
				}
				if regions[0].Caption[0] == regions[1].Caption[0] {
					t.Fatalf("regions share caption: %+v", regions)
				}
			}),
		detectingCase("small figure-side leftover fragment merges into captioned region", leftoverMergeDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				r := expectOneRegion(t, doc, regions)
				if !reflect.DeepEqual(r.Caption, []int{5}) {
					t.Fatalf("Caption = %v, want [5]", r.Caption)
				}
				if !reflect.DeepEqual(r.Labels, []int{4}) {
					t.Fatalf("Labels = %v, want [4]", r.Labels)
				}
				wantBox := rect(20-3.365, 300-3.365, 300+3.365, 400+3.365)
				if !rectNear(r.BBox, wantBox, 1e-9) {
					t.Fatalf("BBox = %v, want %v", r.BBox, wantBox)
				}
			}),
		detectingCase("NOTE box below caption stays out of Labels", noteBoxBelowDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				r := expectOneRegion(t, doc, regions)
				if !reflect.DeepEqual(r.Caption, []int{4}) {
					t.Fatalf("Caption = %v, want [4]", r.Caption)
				}
				if len(r.Labels) != 0 {
					t.Fatalf("Labels = %v, want none", r.Labels)
				}
				wantBox := rect(100-3.365, 300-3.365, 300+3.365, 400+3.365)
				if !rectNear(r.BBox, wantBox, 1e-9) {
					t.Fatalf("BBox = %v, want %v (NOTE box excluded)", r.BBox, wantBox)
				}
			}),
		detectingCase("listing title bar below caption stays out of Labels", listingBarBelowDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				r := expectOneRegion(t, doc, regions)
				if !reflect.DeepEqual(r.Caption, []int{4}) {
					t.Fatalf("Caption = %v, want [4]", r.Caption)
				}
				if len(r.Labels) != 0 {
					t.Fatalf("Labels = %v, want none", r.Labels)
				}
				wantBox := rect(100-3.365, 300-3.365, 300+3.365, 400+3.365)
				if !rectNear(r.BBox, wantBox, 1e-9) {
					t.Fatalf("BBox = %v, want %v (listing bar excluded)", r.BBox, wantBox)
				}
			}),
		detectingCase("exercise box above figure with body lines stays text", exerciseBoxAboveDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				r := expectOneRegion(t, doc, regions)
				if !reflect.DeepEqual(r.Caption, []int{4}) {
					t.Fatalf("Caption = %v, want [4]", r.Caption)
				}
				if len(r.Labels) != 0 {
					t.Fatalf("Labels = %v, want none", r.Labels)
				}
				wantBox := rect(100-3.365, 200-3.365, 300+3.365, 260+3.365)
				if !rectNear(r.BBox, wantBox, 1e-9) {
					t.Fatalf("BBox = %v, want %v (exercise box excluded)", r.BBox, wantBox)
				}
			}),
		detectingCase("body-size prose mention is not a caption", proseMentionDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				expectNoRegions(t, doc, regions)
			}),
		detectingCase("Table caption and colored-header ruled table rejected", tableDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				expectNoRegions(t, doc, regions)
			}),
		detectingCase("page frame background is ignored, inner figure detected", frameFilterDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				r := expectOneRegion(t, doc, regions)
				wantBox := rect(148, 248, 272, 292)
				if !rectNear(r.BBox, wantBox, 1e-9) {
					t.Fatalf("BBox = %v, want %v", r.BBox, wantBox)
				}
			}),
		detectingCase("rule connector merges two clusters into one region", ruleConnectorDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				r := expectOneRegion(t, doc, regions)
				wantBox := rect(98, 198, 192, 236)
				if !rectNear(r.BBox, wantBox, 1e-9) {
					t.Fatalf("BBox = %v, want %v", r.BBox, wantBox)
				}
			}),
		detectingCase("sub-4pt speck does not complete path complexity", speckRejectedDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				expectNoRegions(t, doc, regions)
			}),
		detectingCase("complex cluster below 2500pt region rejected", smallComplexDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				expectNoRegions(t, doc, regions)
			}),
		detectingCase("raw cluster area below 2500 rejected despite padded region", rawAreaBelowFloorDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				expectNoRegions(t, doc, regions)
			}),
		detectingCase("three same-fill uncurved paths lack complexity", sameFillPathsDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				expectNoRegions(t, doc, regions)
			}),
		detectingCase("sidebar panel with embedded logo rejected by rect guard", sidebarWithLogoDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				expectNoRegions(t, doc, regions)
			}),
		detectingCase("three 0.90x body annotation lines stay labels", subBodyAnnotationLinesDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				r := expectOneRegion(t, doc, regions)
				if len(r.Labels) != 3 {
					t.Fatalf("Labels = %v, want 3 annotation lines", r.Labels)
				}
			}),
		detectingCase("image-dominant cluster passes complexity via image area", imageDominantDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				r := expectOneRegion(t, doc, regions)
				if !r.Raster {
					t.Fatalf("Raster = false, want true for image-dominant region")
				}
			}),
		detectingCase("small non-dominant image with two paths rejected", smallImageNotDominantDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				expectNoRegions(t, doc, regions)
			}),
		detectingCase("split uncaptioned diagram halves merge into one region", splitDiagramDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				r := expectOneRegion(t, doc, regions)
				wantBox := rect(100-3.365, 200-3.365, 264+3.365, 250+3.365)
				if !rectNear(r.BBox, wantBox, 1e-9) {
					t.Fatalf("BBox = %v, want %v", r.BBox, wantBox)
				}
			}),
		detectingCase("body boundary stops split-diagram merge", splitDiagramBoundaryDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				if len(regions) != 2 {
					t.Fatalf("got %d regions, want 2: %+v", len(regions), regions)
				}
			}),
		detectingCase("nested diagram boxes with short labels stay a region", p7LikeDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				r := expectOneRegion(t, doc, regions)
				if len(r.Labels) != 2 {
					t.Fatalf("Labels = %v, want 2 short labels", r.Labels)
				}
			}),
		detectingCase("slide text card with nested badge paths rejected by rect guard", textCardDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				expectNoRegions(t, doc, regions)
			}),
		detectingCase("slide text card with two body lines rejected by D2", twoBodyLinesDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				expectNoRegions(t, doc, regions)
			}),
		detectingCase("large uncaptioned diagram uses raw cluster area for page cap", largeDiagramDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				r := expectOneRegion(t, doc, regions)
				wantBox := rect(10-3.365, 100-3.365, 500+3.365, 525+3.365)
				if !rectNear(r.BBox, wantBox, 1e-9) {
					t.Fatalf("BBox = %v, want %v", r.BBox, wantBox)
				}
			}),
		detectingCase("Raster uses exact union of overlapping image graphics", exactRasterDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				r := expectOneRegion(t, doc, regions)
				if r.Raster {
					t.Fatalf("Raster = true, want false for 9600/31616 exact image union")
				}
			}),
		detectingCase("sidebar box stays text", sidebarDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				expectNoRegions(t, doc, regions)
			}),
		detectingCase("listing title bar stays text", listingBarDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				expectNoRegions(t, doc, regions)
			}),
		detectingCase("chapter opener title rejects cluster", chapterOpenerDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				expectNoRegions(t, doc, regions)
			}),
		detectingCase("annotated code with mono lines rejected", annotatedCodeDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				expectNoRegions(t, doc, regions)
			}),
		detectingCase("annotated body-size lines rejected by D2", annotatedBodyTextDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				expectNoRegions(t, doc, regions)
			}),
		detectingCase("captioned region may hold code-like lines", captionedCodeDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				r := expectOneRegion(t, doc, regions)
				if !reflect.DeepEqual(r.Caption, []int{9}) {
					t.Fatalf("Caption = %v, want [9]", r.Caption)
				}
				if !reflect.DeepEqual(r.Labels, []int{4, 5, 6, 7, 8}) {
					t.Fatalf("Labels = %v, want [4 5 6 7 8]", r.Labels)
				}
			}),
		detectingCase("whole-slide uncaptioned cluster rejected", slideDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				expectNoRegions(t, doc, regions)
			}),
		detectingCase("small complex uncaptioned diagram accepted (zero Box fallback)", smallDiagramDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				r := expectOneRegion(t, doc, regions)
				if r.Caption != nil || len(r.Labels) != 0 || len(r.Images) != 0 {
					t.Fatalf("unexpected members: %+v", r)
				}
				if r.Raster || r.Cover || r.PassThrough != -1 {
					t.Fatalf("unexpected flags: %+v", r)
				}
				wantBox := rect(100-2, 200-2, 250+2, 240+2)
				if !rectNear(r.BBox, wantBox, 1e-9) {
					t.Fatalf("BBox = %v, want %v", r.BBox, wantBox)
				}
			}),
		detectingCase("region padding clamps to a non-zero-origin page box", clampedBoxDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				r := expectOneRegion(t, doc, regions)
				wantBox := rect(50, 50, 150+2, 120+2)
				if !rectNear(r.BBox, wantBox, 1e-9) {
					t.Fatalf("BBox = %v, want %v", r.BBox, wantBox)
				}
			}),
		detectingCase("single upright image passes through", func() idm.Document {
			return passThroughDocument(true, 0, false)
		}, func(t *testing.T, doc idm.Document, regions []Region) {
			r := expectOneRegion(t, doc, regions)
			if !reflect.DeepEqual(r.Images, []int{0}) || r.PassThrough != 0 {
				t.Fatalf("Images=%v PassThrough=%d, want [0] and 0", r.Images, r.PassThrough)
			}
			if !r.Raster || r.Cover {
				t.Fatalf("unexpected flags: %+v", r)
			}
		}),
		detectingCase("non-upright image rasterizes", func() idm.Document {
			return passThroughDocument(false, 0, false)
		}, func(t *testing.T, doc idm.Document, regions []Region) {
			r := expectOneRegion(t, doc, regions)
			if !reflect.DeepEqual(r.Images, []int{0}) || r.PassThrough != -1 {
				t.Fatalf("Images=%v PassThrough=%d, want [0] and -1", r.Images, r.PassThrough)
			}
		}),
		detectingCase("image with label inside rasterizes", func() idm.Document {
			return passThroughDocument(true, 0, true)
		}, func(t *testing.T, doc idm.Document, regions []Region) {
			r := expectOneRegion(t, doc, regions)
			if !reflect.DeepEqual(r.Images, []int{0}) || !reflect.DeepEqual(r.Labels, []int{1}) {
				t.Fatalf("Images=%v Labels=%v, want [0] and [1]", r.Images, r.Labels)
			}
			if r.PassThrough != -1 {
				t.Fatalf("PassThrough = %d, want -1", r.PassThrough)
			}
		}),
		detectingCase("rotated page image rasterizes", func() idm.Document {
			return passThroughDocument(true, 90, false)
		}, func(t *testing.T, doc idm.Document, regions []Region) {
			r := expectOneRegion(t, doc, regions)
			if r.PassThrough != -1 {
				t.Fatalf("PassThrough = %d, want -1", r.PassThrough)
			}
		}),
		detectingCase("llm page 1-like cover", coverLLMDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				r := expectOneRegion(t, doc, regions)
				if !r.Cover || !r.Raster || r.PassThrough != -1 {
					t.Fatalf("unexpected flags: %+v", r)
				}
				if r.Page != 1 || !rectNear(r.BBox, doc.Pages[0].Box, 1e-9) {
					t.Fatalf("Page=%d BBox=%v, want page 1 box %v", r.Page, r.BBox, doc.Pages[0].Box)
				}
				if !reflect.DeepEqual(r.Labels, []int{0, 1}) {
					t.Fatalf("Labels = %v, want [0 1]", r.Labels)
				}
				if len(r.Images) != 0 || r.Caption != nil {
					t.Fatalf("unexpected images/caption: %+v", r)
				}
			}),
		detectingCase("overlapping non-white rects use exact cover union", overlappingCoverDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				expectNoRegions(t, doc, regions)
			}),
		detectingCase("white-fill-only page is not a cover", whiteCoverDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				expectNoRegions(t, doc, regions)
			}),
		detectingCase("invoice page 2-like white rects are not a cover", coverInvoiceP2Document,
			func(t *testing.T, doc idm.Document, regions []Region) {
				expectNoRegions(t, doc, regions)
			}),
		detectingCase("invoice page 1-like rules are not a cover", coverInvoiceP1Document,
			func(t *testing.T, doc idm.Document, regions []Region) {
				expectNoRegions(t, doc, regions)
			}),
		detectingCase("Harry-like raw image cover is not re-detected", coverHarryDocument,
			func(t *testing.T, doc idm.Document, regions []Region) {
				expectNoRegions(t, doc, regions)
			}),
		detectingCase("cover candidate on page 4 is ignored", coverPage4Document,
			func(t *testing.T, doc idm.Document, regions []Region) {
				expectNoRegions(t, doc, regions)
			}),
	}
}

func rectNear(a, b idm.Rect, eps float64) bool {
	abs := func(v float64) float64 {
		if v < 0 {
			return -v
		}
		return v
	}
	return abs(a.X0-b.X0) <= eps && abs(a.Y0-b.Y0) <= eps &&
		abs(a.X1-b.X1) <= eps && abs(a.Y1-b.Y1) <= eps
}

func regionMentions(r Region, idx int) bool {
	for _, v := range r.Caption {
		if v == idx {
			return true
		}
	}
	for _, v := range r.Labels {
		if v == idx {
			return true
		}
	}
	for _, v := range r.Images {
		if v == idx {
			return true
		}
	}
	return false
}

func TestUnionAreaExact(t *testing.T) {
	tests := []struct {
		name  string
		rects []idm.Rect
		want  float64
	}{
		{
			name: "empty",
		},
		{
			name:  "single rect",
			rects: []idm.Rect{rect(0, 0, 10, 10)},
			want:  100,
		},
		{
			name: "overlapping rects count overlap once not sum or bbox",
			// sum = 200, bbox = 225, exact union = 175
			rects: []idm.Rect{rect(0, 0, 10, 10), rect(5, 5, 15, 15)},
			want:  175,
		},
		{
			name:  "identical rects",
			rects: []idm.Rect{rect(0, 0, 10, 10), rect(0, 0, 10, 10)},
			want:  100,
		},
		{
			name:  "disjoint rects",
			rects: []idm.Rect{rect(0, 0, 10, 10), rect(20, 0, 30, 10)},
			want:  200,
		},
		{
			name:  "touching rects do not double count",
			rects: []idm.Rect{rect(0, 0, 10, 10), rect(10, 0, 20, 10)},
			want:  200,
		},
		{
			name:  "thin rules",
			rects: []idm.Rect{rect(0, 0, 100, 1.5), rect(0, 10, 100, 11.5)},
			want:  300,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := unionAreaExact(tt.rects); !rectNear(rect(0, 0, got, 1), rect(0, 0, tt.want, 1), 1e-9) {
				t.Errorf("unionAreaExact = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestPageTextColumnWidthFallback(t *testing.T) {
	const body = 10.0
	page1 := testPage(1)
	page2 := testPage(2)
	box := page1.Box
	tests := []struct {
		name      string
		pageWidth float64
		docWidth  float64
		want      float64
	}{
		{
			name:      "widest candidate below 35% page falls back to document width",
			pageWidth: 120,
			docWidth:  400,
			want:      400,
		},
		{
			name:      "widest candidate between 35% and 99% page is kept",
			pageWidth: 300,
			docWidth:  400,
			want:      300,
		},
		{
			name:      "narrow candidate without wider document line uses page margins",
			pageWidth: 120,
			docWidth:  0,
			want:      box.Width() - 2*pageFallbackMargin,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc := idm.Document{Pages: []idm.Page{page1, page2}}
			doc.Blocks = append(doc.Blocks, para(1, "one two three four five", rect(10, 600, 10+tt.pageWidth, 606), body))
			if tt.docWidth > 0 {
				doc.Blocks = append(doc.Blocks, para(2, "one two three four five", rect(10, 600, 10+tt.docWidth, 606), body))
			}
			got := pageTextColumnWidth(doc, []int{0}, nil, map[int]bool{}, box, body)
			if got != tt.want {
				t.Errorf("pageTextColumnWidth = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestDetect(t *testing.T) {
	for _, tc := range detectCases() {
		t.Run(tc.name, func(t *testing.T) {
			doc := tc.build()
			regions := Detect(doc)
			tc.check(t, doc, regions)
		})
	}
}

func TestDetectDeterminismAndDisjointness(t *testing.T) {
	for _, tc := range detectCases() {
		t.Run(tc.name, func(t *testing.T) {
			doc := tc.build()
			first := Detect(doc)
			second := Detect(doc)
			if !reflect.DeepEqual(first, second) {
				t.Fatalf("Detect is not deterministic:\nfirst  %+v\nsecond %+v", first, second)
			}

			seen := make(map[int]string)
			claim := func(kind string, ri, idx int) {
				if prev, ok := seen[idx]; ok {
					t.Fatalf("block %d claimed by both %s and region %d %s", idx, prev, ri, kind)
				}
				seen[idx] = "region " + string(rune('0'+ri)) + " " + kind
			}
			for ri, r := range first {
				if r.Page < 1 || r.Page > len(doc.Pages) {
					t.Fatalf("region %d page = %d out of range", ri, r.Page)
				}
				box := pageBox(doc.Pages[r.Page-1])
				if !r.BBox.Valid() || r.BBox.Area() <= 0 {
					t.Fatalf("region %d has invalid bbox %v", ri, r.BBox)
				}
				if r.BBox.X0 < box.X0-1e-9 || r.BBox.Y0 < box.Y0-1e-9 ||
					r.BBox.X1 > box.X1+1e-9 || r.BBox.Y1 > box.Y1+1e-9 {
					t.Fatalf("region %d bbox %v escapes page box %v", ri, r.BBox, box)
				}
				for _, idx := range r.Caption {
					if idx < 0 || idx >= len(doc.Blocks) || doc.Blocks[idx].Page != r.Page {
						t.Fatalf("region %d caption index %d invalid", ri, idx)
					}
					claim("caption", ri, idx)
				}
				for _, idx := range r.Labels {
					if idx < 0 || idx >= len(doc.Blocks) || doc.Blocks[idx].Page != r.Page {
						t.Fatalf("region %d label index %d invalid", ri, idx)
					}
					if isImageBlock(doc.Blocks[idx]) {
						t.Fatalf("region %d labels image block %d", ri, idx)
					}
					claim("label", ri, idx)
				}
				for _, idx := range r.Images {
					if idx < 0 || idx >= len(doc.Blocks) || !isImageBlock(doc.Blocks[idx]) ||
						doc.Blocks[idx].Page != r.Page {
						t.Fatalf("region %d image index %d invalid", ri, idx)
					}
					claim("image", ri, idx)
				}
				if r.PassThrough >= 0 {
					if r.Cover {
						t.Fatalf("region %d cover has PassThrough %d", ri, r.PassThrough)
					}
					found := false
					for _, idx := range r.Images {
						if idx == r.PassThrough {
							found = true
						}
					}
					if !found {
						t.Fatalf("region %d PassThrough %d not in Images %v", ri, r.PassThrough, r.Images)
					}
					if len(r.Labels) != 0 {
						t.Fatalf("region %d PassThrough with labels %v", ri, r.Labels)
					}
					b := doc.Blocks[r.PassThrough]
					if b.Image == nil || !b.Image.Upright || doc.Pages[r.Page-1].Rotation != 0 {
						t.Fatalf("region %d PassThrough not allowed for block %+v", ri, b)
					}
				}
				for i := 1; i < len(r.Caption); i++ {
					if doc.Blocks[r.Caption[i]].BBox.Y1 > doc.Blocks[r.Caption[i-1]].BBox.Y1 {
						t.Fatalf("region %d captions not top to bottom: %v", ri, r.Caption)
					}
				}
				for i := 1; i < len(r.Labels); i++ {
					if r.Labels[i] <= r.Labels[i-1] {
						t.Fatalf("region %d labels not ascending: %v", ri, r.Labels)
					}
				}
				for i := 1; i < len(r.Images); i++ {
					if r.Images[i] <= r.Images[i-1] {
						t.Fatalf("region %d images not ascending: %v", ri, r.Images)
					}
				}
			}
			for i := 1; i < len(first); i++ {
				a, b := first[i-1], first[i]
				if a.Page > b.Page {
					t.Fatalf("regions not sorted by page: %d before %d", a.Page, b.Page)
				}
				if a.Page == b.Page && a.BBox.Y1 < b.BBox.Y1 {
					t.Fatalf("regions not top to bottom on page %d: %v before %v", a.Page, a.BBox, b.BBox)
				}
			}
			covers := 0
			for _, r := range first {
				if r.Cover {
					covers++
					if r.Page > coverScanPages {
						t.Fatalf("cover on page %d beyond scan range", r.Page)
					}
				}
			}
			if covers > 1 {
				t.Fatalf("got %d cover regions, want at most 1", covers)
			}
		})
	}
}
