package equations

import (
	"reflect"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/extract"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/figures"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

func TestRequestsMapRegionsToPNGAt288DPI(t *testing.T) {
	bbox := idm.Rect{X0: 100, Y0: 400, X1: 300, Y1: 460}
	regions := []Region{
		{Page: 2, BBox: bbox},
		{Page: 4, BBox: idm.Rect{X0: 80, Y0: 200, X1: 320, Y1: 250}},
	}
	got := Requests(regions)
	want := []extract.RegionRequest{
		{Page: 2, BBox: bbox, JPEG: false, DPI: 288},
		{Page: 4, BBox: idm.Rect{X0: 80, Y0: 200, X1: 320, Y1: 250}, JPEG: false, DPI: 288},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Requests = %+v, want %+v", got, want)
	}
	if len(Requests(nil)) != 0 {
		t.Errorf("Requests(nil) returned %d requests, want 0", len(Requests(nil)))
	}
}

func TestStubsAreNoOps(t *testing.T) {
	doc := idm.Document{
		Meta:   idm.Metadata{Title: "T", Language: "en"},
		Blocks: []idm.Block{{Kind: idm.KindParagraph, Text: "Body."}},
	}
	if got := Detect(doc, nil); got != nil {
		t.Errorf("Detect = %+v, want nil", got)
	}
	if got := Apply(doc, []Region{{Page: 1}}, nil); !reflect.DeepEqual(got, doc) {
		t.Errorf("Apply changed the document: %+v", got)
	}
}

func eqPageDoc(blocks []idm.Block, graphics []idm.Graphic) idm.Document {
	return idm.Document{
		Meta:     idm.Metadata{Title: "T", Language: "en"},
		Pages:    []idm.Page{{Number: 1, Width: 612, Height: 792}},
		Blocks:   blocks,
		Graphics: graphics,
	}
}

func eqPara(y0, y1, x0, x1 float64, text string) idm.Block {
	return idm.Block{
		Kind:     idm.KindParagraph,
		Text:     text,
		Page:     1,
		BBox:     idm.Rect{X0: x0, Y0: y0, X1: x1, Y1: y1},
		FontSize: 10,
	}
}

func eqGlyph(box idm.Rect, curved bool) idm.Graphic {
	return idm.Graphic{
		Page:   1,
		Kind:   idm.GraphicPath,
		BBox:   box,
		Filled: true,
		Fill:   [3]uint8{18, 18, 18},
		Curved: curved,
	}
}

// eqCluster places three curved dark glyph paths whose union is a 28x14
// cluster at (x0, y0).
func eqCluster(x0, y0 float64) []idm.Graphic {
	return []idm.Graphic{
		eqGlyph(idm.Rect{X0: x0, Y0: y0, X1: x0 + 8, Y1: y0 + 10}, true),
		eqGlyph(idm.Rect{X0: x0 + 10, Y0: y0, X1: x0 + 18, Y1: y0 + 12}, true),
		eqGlyph(idm.Rect{X0: x0 + 20, Y0: y0 - 2, X1: x0 + 28, Y1: y0 + 10}, true),
	}
}

func eqBaseBlocks(leadIn, next, leadText string) []idm.Block {
	return []idm.Block{
		eqPara(560, 570, 60, 500, "This full width paragraph sets the body size and the page text column."),
		eqPara(500, 510, 60, 200, leadIn),
		eqPara(400, 410, 60, 480, next),
	}
}

func TestDetectFindsClusterUnderHorizontallyDisjointColonLeadIn(t *testing.T) {
	doc := eqPageDoc(
		eqBaseBlocks("The lantern rule reads like this:", "In code, the operation is a simple matrix product.", ""),
		eqCluster(240, 450),
	)
	got := Detect(doc, nil)
	if len(got) != 1 {
		t.Fatalf("Detect = %+v, want 1 region", got)
	}
	want := Region{Page: 1, BBox: idm.Rect{X0: 237, Y0: 445, X1: 271, Y1: 465}}
	if got[0] != want {
		t.Errorf("region = %+v, want %+v", got[0], want)
	}
}

func TestDetectRejectsWhenFigureLabelLeadInAndUppercaseNext(t *testing.T) {
	doc := eqPageDoc(
		eqBaseBlocks("Figure 3", "In code, the operation is a simple matrix product.", ""),
		eqCluster(240, 450),
	)
	if got := Detect(doc, nil); len(got) != 0 {
		t.Errorf("Detect = %+v, want no regions", got)
	}
}

func TestDetectRejectsClusterOverlappingFigureRegion(t *testing.T) {
	doc := eqPageDoc(
		eqBaseBlocks("The lantern rule reads like this:", "In code, the operation is a simple matrix product.", ""),
		eqCluster(240, 450),
	)
	figs := []figures.Region{{Page: 1, BBox: idm.Rect{X0: 230, Y0: 440, X1: 280, Y1: 470}}}
	if got := Detect(doc, figs); len(got) != 0 {
		t.Errorf("Detect = %+v, want no regions inside a figure", got)
	}
}

func TestDetectRejectsNonFormulaGraphics(t *testing.T) {
	lead := eqBaseBlocks("The lantern rule reads like this:", "In code, the operation is a simple matrix product.", "")

	t.Run("rule", func(t *testing.T) {
		rule := eqGlyph(idm.Rect{X0: 200, Y0: 455, X1: 360, Y1: 456}, false)
		if got := Detect(eqPageDoc(lead, []idm.Graphic{rule}), nil); len(got) != 0 {
			t.Errorf("Detect = %+v, want the rule ignored", got)
		}
	})

	t.Run("pale box", func(t *testing.T) {
		box := eqGlyph(idm.Rect{X0: 230, Y0: 430, X1: 400, Y1: 480}, false)
		box.Fill = [3]uint8{247, 245, 232}
		if got := Detect(eqPageDoc(lead, []idm.Graphic{box}), nil); len(got) != 0 {
			t.Errorf("Detect = %+v, want the pale box ignored", got)
		}
	})

	t.Run("light gray icon", func(t *testing.T) {
		icon := eqCluster(240, 450)
		for i := range icon {
			icon[i].Fill = [3]uint8{190, 190, 190}
		}
		if got := Detect(eqPageDoc(lead, icon), nil); len(got) != 0 {
			t.Errorf("Detect = %+v, want the light gray icon ignored", got)
		}
	})

	t.Run("large diagram", func(t *testing.T) {
		diagram := []idm.Graphic{
			eqGlyph(idm.Rect{X0: 150, Y0: 400, X1: 450, Y1: 444}, true),
			eqGlyph(idm.Rect{X0: 200, Y0: 405, X1: 220, Y1: 415}, true),
			eqGlyph(idm.Rect{X0: 250, Y0: 420, X1: 270, Y1: 430}, true),
		}
		if got := Detect(eqPageDoc(lead, diagram), nil); len(got) != 0 {
			t.Errorf("Detect = %+v, want the 13200 pt² diagram ignored", got)
		}
	})
}

func TestDetectAcceptsLowercaseNextProse(t *testing.T) {
	doc := eqPageDoc(
		eqBaseBlocks("Figure 3", "where the terms are the smaller matrices.", ""),
		eqCluster(240, 450),
	)
	if got := Detect(doc, nil); len(got) != 1 {
		t.Errorf("Detect = %+v, want 1 region from lowercase next prose", got)
	}
}

func TestDetectRejectsTextIntersectingGrownCluster(t *testing.T) {
	blocks := append(eqBaseBlocks("The lantern rule reads like this:", "In code, the operation is a simple matrix product.", ""),
		idm.Block{
			Kind: idm.KindParagraph, Text: "x", Page: 1, FontSize: 7,
			BBox: idm.Rect{X0: 250, Y0: 463, X1: 260, Y1: 466},
		})
	if got := Detect(eqPageDoc(blocks, eqCluster(240, 450)), nil); len(got) != 0 {
		t.Errorf("Detect = %+v, want no regions when text intersects the cluster", got)
	}
}

func TestDetectIgnoresEdgeTextAndAcceptsBottomBandFormula(t *testing.T) {
	blocks := []idm.Block{
		eqPara(560, 570, 60, 500, "This full width paragraph sets the body size and the page text column."),
		eqPara(100, 110, 60, 200, "the L2 norm is"),
		eqPara(50, 60, 240, 270, "12"), // edge-zone block overlapping the formula
	}
	doc := eqPageDoc(blocks, eqCluster(240, 50))
	got := Detect(doc, nil)
	if len(got) != 1 {
		t.Fatalf("Detect = %+v, want 1 region in the bottom band", got)
	}
	want := Region{Page: 1, BBox: idm.Rect{X0: 237, Y0: 45, X1: 271, Y1: 65}}
	if got[0] != want {
		t.Errorf("region = %+v, want %+v", got[0], want)
	}
}

func TestDetectOrdersTwoEquationsTopDown(t *testing.T) {
	blocks := []idm.Block{
		eqPara(620, 630, 60, 500, "This full width paragraph sets the body size and the page text column."),
		eqPara(580, 590, 60, 250, "The first formula is defined as follows:"),
		eqPara(470, 480, 60, 480, "where each term is a smaller matrix."),
		eqPara(410, 420, 60, 250, "The second formula is given by"),
		eqPara(300, 310, 60, 480, "In code, we compute both matrices."),
	}
	graphics := append(eqCluster(240, 350), eqCluster(240, 520)...)
	got := Detect(eqPageDoc(blocks, graphics), nil)
	if len(got) != 2 {
		t.Fatalf("Detect = %+v, want 2 regions", got)
	}
	if got[0].BBox.Y1 <= got[1].BBox.Y1 {
		t.Errorf("regions not ordered top-down: %+v", got)
	}
	if got[0].BBox.Y1 != 535 || got[1].BBox.Y1 != 365 {
		t.Errorf("region tops = %.0f, %.0f; want 535, 365", got[0].BBox.Y1, got[1].BBox.Y1)
	}
}

func TestDetectOrdersRegionsByPage(t *testing.T) {
	blocks := []idm.Block{
		eqPara(620, 630, 60, 500, "This full width paragraph sets the body size and the page text column."),
		eqPara(500, 510, 60, 200, "The lantern rule reads like this:"),
		eqPara(400, 410, 60, 480, "In code, the operation is a simple matrix product."),
	}
	page2Blocks := make([]idm.Block, len(blocks))
	for i, b := range blocks {
		b.Page = 2
		page2Blocks[i] = b
	}
	graphics := append(eqCluster(240, 450), eqCluster(240, 450)...)
	for i := 3; i < len(graphics); i++ {
		graphics[i].Page = 2
	}
	doc := idm.Document{
		Meta:     idm.Metadata{Title: "T", Language: "en"},
		Pages:    []idm.Page{{Number: 1, Width: 612, Height: 792}, {Number: 2, Width: 612, Height: 792}},
		Blocks:   append(blocks, page2Blocks...),
		Graphics: graphics,
	}
	got := Detect(doc, nil)
	if len(got) != 2 || got[0].Page != 1 || got[1].Page != 2 {
		t.Fatalf("Detect = %+v, want one region per page in page order", got)
	}
}

func TestApplyInsertsEquationsInReadingOrder(t *testing.T) {
	img1 := &idm.Image{Data: []byte("eq-1"), MediaType: "image/png"}
	img2 := &idm.Image{Data: []byte("eq-2"), MediaType: "image/png"}
	img3 := &idm.Image{Data: []byte("eq-3"), MediaType: "image/png"}
	blocks := []idm.Block{
		{Kind: idm.KindParagraph, Text: "p1 top", Page: 1, BBox: idm.Rect{X0: 60, Y0: 700, X1: 400, Y1: 720}},
		{Kind: idm.KindParagraph, Text: "p1 lead", Page: 1, BBox: idm.Rect{X0: 60, Y0: 600, X1: 400, Y1: 620}},
		{Kind: idm.KindParagraph, Text: "p1 below", Page: 1, BBox: idm.Rect{X0: 60, Y0: 400, X1: 400, Y1: 420}},
		{Kind: idm.KindParagraph, Text: "p1 bottom", Page: 1, BBox: idm.Rect{X0: 60, Y0: 200, X1: 400, Y1: 220}},
		{Kind: idm.KindParagraph, Text: "p2 top", Page: 2, BBox: idm.Rect{X0: 60, Y0: 500, X1: 400, Y1: 520}},
		{Kind: idm.KindParagraph, Text: "p2 bottom", Page: 2, BBox: idm.Rect{X0: 60, Y0: 200, X1: 400, Y1: 220}},
	}
	doc := idm.Document{
		Meta:   idm.Metadata{Title: "T", Language: "en"},
		Pages:  []idm.Page{{Number: 1, Width: 612, Height: 792}, {Number: 2, Width: 612, Height: 792}},
		Blocks: blocks,
	}
	regions := []Region{
		{Page: 2, BBox: idm.Rect{X0: 100, Y0: 600, X1: 300, Y1: 640}}, // above all page 2 blocks
		{Page: 1, BBox: idm.Rect{X0: 100, Y0: 500, X1: 300, Y1: 560}}, // between lead and below
		{Page: 2, BBox: idm.Rect{X0: 100, Y0: 100, X1: 300, Y1: 120}}, // below all page 2 blocks
	}
	savedBlocks := append([]idm.Block(nil), doc.Blocks...)
	out := Apply(doc, regions, []*idm.Image{img1, img2, img3})

	// Expected order: p1 top, p1 lead, eq page1, p1 below, p1 bottom,
	// eq page2 top, p2 top, p2 bottom, eq page2 bottom.
	wantOrder := []string{"p1 top", "p1 lead", "eq", "p1 below", "p1 bottom", "eq", "p2 top", "p2 bottom", "eq"}
	if len(out.Blocks) != len(wantOrder) {
		t.Fatalf("blocks = %d, want %d: %+v", len(out.Blocks), len(wantOrder), out.Blocks)
	}
	for i, b := range out.Blocks {
		label := b.Text
		if b.Kind == idm.KindEquation {
			label = "eq"
		}
		if label != wantOrder[i] {
			t.Errorf("block %d = %q (kind %s), want %q", i, label, b.Kind, wantOrder[i])
		}
	}
	// Check the inserted equation fields and image identity by position.
	eq1 := out.Blocks[2]
	if eq1.Page != 1 || eq1.BBox != regions[1].BBox || eq1.Image != img2 ||
		eq1.Confidence != 0.85 || eq1.Alt != "Equation" || eq1.Text != "" {
		t.Errorf("equation 1 = %+v, want page 1 fields with img2", eq1)
	}
	if eq2 := out.Blocks[5]; eq2.Page != 2 || eq2.Image != img1 || eq2.Alt != "Equation" {
		t.Errorf("equation 2 = %+v, want first on page 2 with img1", eq2)
	}
	if eq3 := out.Blocks[8]; eq3.Page != 2 || eq3.Image != img3 || eq3.BBox != regions[2].BBox {
		t.Errorf("equation 3 = %+v, want last on page 2 with img3", eq3)
	}
	// The document's original blocks are not mutated in place.
	if !reflect.DeepEqual(doc.Blocks, savedBlocks) {
		t.Errorf("Apply mutated doc.Blocks: %+v", doc.Blocks)
	}
}

func TestApplySkipsNilAndMissingImages(t *testing.T) {
	doc := eqPageDoc(
		[]idm.Block{{Kind: idm.KindParagraph, Text: "body", Page: 1, BBox: idm.Rect{X0: 60, Y0: 400, X1: 400, Y1: 420}}},
		nil,
	)
	img := &idm.Image{Data: []byte("png"), MediaType: "image/png"}
	regions := []Region{
		{Page: 1, BBox: idm.Rect{X0: 100, Y0: 500, X1: 200, Y1: 520}},
		{Page: 1, BBox: idm.Rect{X0: 100, Y0: 300, X1: 200, Y1: 320}},
		{Page: 1, BBox: idm.Rect{X0: 100, Y0: 200, X1: 200, Y1: 220}},
	}
	out := Apply(doc, regions, []*idm.Image{nil, img})
	eqs := 0
	for _, b := range out.Blocks {
		if b.Kind == idm.KindEquation {
			eqs++
			if b.Image != img {
				t.Errorf("inserted equation has wrong image: %+v", b.Image)
			}
		}
	}
	if eqs != 1 {
		t.Errorf("equations = %d, want 1 from the single non-nil image", eqs)
	}
}
