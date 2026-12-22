package extract

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"testing"

	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/testpdf"
)

const llmPDFPath = "/Users/kusalkalinga/Developer/personal/tool-factory-epub-converter/.swarm/llm.pdf"

func extractGraphicsDoc(t *testing.T, pdf []byte) idm.Document {
	t.Helper()

	e, err := NewPDFium(Options{})
	if err != nil {
		t.Fatalf("NewPDFium: %v", err)
	}
	defer e.Close()

	doc, err := e.Extract(context.Background(), bytes.NewReader(pdf), int64(len(pdf)))
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	return doc
}

func graphicsOnPage(doc idm.Document, page int) []idm.Graphic {
	var out []idm.Graphic
	for _, g := range doc.Graphics {
		if g.Page == page {
			out = append(out, g)
		}
	}
	return out
}

func graphicsOfKind(gs []idm.Graphic, kind idm.GraphicKind) []idm.Graphic {
	var out []idm.Graphic
	for _, g := range gs {
		if g.Kind == kind {
			out = append(out, g)
		}
	}
	return out
}

func imageBlocks(doc idm.Document) []idm.Block {
	var out []idm.Block
	for _, b := range doc.Blocks {
		if b.Image != nil {
			out = append(out, b)
		}
	}
	return out
}

func approxBox(t *testing.T, name string, got, want idm.Rect, tol float64) {
	t.Helper()
	if math.Abs(got.X0-want.X0) > tol || math.Abs(got.Y0-want.Y0) > tol ||
		math.Abs(got.X1-want.X1) > tol || math.Abs(got.Y1-want.Y1) > tol {
		t.Errorf("%s = %+v, want %+v (±%v)", name, got, want, tol)
	}
}

func approxValue(t *testing.T, name string, got, want, tol float64) {
	t.Helper()
	if math.Abs(got-want) > tol {
		t.Errorf("%s = %v, want %v (±%v)", name, got, want, tol)
	}
}

func TestPageGraphicsPathFields(t *testing.T) {
	t.Run("filled rect", func(t *testing.T) {
		pdf := testpdf.Build(1,
			testpdf.WithPages(nil),
			testpdf.WithPaths(1, testpdf.Path{
				Ops:     []testpdf.PathOp{{Op: "re", Args: []float64{50, 100, 120, 60}}},
				Fill:    true,
				FillRGB: [3]float64{0.8, 0.2, 0.1},
			}),
		)
		doc := extractGraphicsDoc(t, pdf)
		gs := graphicsOnPage(doc, 1)
		if len(gs) != 1 {
			t.Fatalf("graphics = %d, want 1", len(gs))
		}
		g := gs[0]
		if g.Kind != idm.GraphicPath || g.Page != 1 {
			t.Errorf("kind/page = %q/%d, want path/1", g.Kind, g.Page)
		}
		approxBox(t, "bbox", g.BBox, idm.Rect{X0: 50, Y0: 100, X1: 170, Y1: 160}, 0.1)
		if !g.Filled || g.Stroked {
			t.Errorf("filled/stroked = %v/%v, want true/false", g.Filled, g.Stroked)
		}
		if g.Segments <= 0 {
			t.Errorf("segments = %d, want > 0", g.Segments)
		}
		if g.Curved {
			t.Error("rectangle reported as curved")
		}
		if g.InForm {
			t.Error("top-level path marked InForm")
		}
		// 0.8, 0.2, 0.1 of 255 with PDFium's own rounding.
		for i, want := range []float64{204, 51, 25.5} {
			approxValue(t, fmt.Sprintf("fill[%d]", i), float64(g.Fill[i]), want, 1)
		}
	})

	t.Run("stroked line", func(t *testing.T) {
		pdf := testpdf.Build(1,
			testpdf.WithPages(nil),
			testpdf.WithPaths(1, testpdf.Path{
				Ops: []testpdf.PathOp{
					{Op: "m", Args: []float64{100, 200}},
					{Op: "l", Args: []float64{300, 200}},
				},
				Stroke:    true,
				StrokeRGB: [3]float64{0, 0, 1},
				LineWidth: 2,
			}),
		)
		doc := extractGraphicsDoc(t, pdf)
		gs := graphicsOnPage(doc, 1)
		if len(gs) != 1 {
			t.Fatalf("graphics = %d, want 1", len(gs))
		}
		g := gs[0]
		if g.Kind != idm.GraphicPath {
			t.Fatalf("kind = %q, want path", g.Kind)
		}
		if g.Filled || !g.Stroked {
			t.Errorf("filled/stroked = %v/%v, want false/true", g.Filled, g.Stroked)
		}
		if g.Segments != 2 {
			t.Errorf("segments = %d, want 2", g.Segments)
		}
		if g.Curved {
			t.Error("line reported as curved")
		}
		// PDFium expands stroked bounds by the full line width.
		approxBox(t, "bbox", g.BBox, idm.Rect{X0: 98, Y0: 198, X1: 302, Y1: 202}, 0.2)
		approxValue(t, "strokeWidth", g.StrokeWidth, 2, 0.05)
		if g.Stroke != [3]uint8{0, 0, 255} {
			t.Errorf("stroke = %v, want [0 0 255]", g.Stroke)
		}
	})

	t.Run("curved path", func(t *testing.T) {
		pdf := testpdf.Build(1,
			testpdf.WithPages(nil),
			testpdf.WithPaths(1, testpdf.Path{
				Ops: []testpdf.PathOp{
					{Op: "m", Args: []float64{50, 50}},
					{Op: "c", Args: []float64{50, 100, 100, 100, 100, 50}},
					{Op: "h"},
				},
				Fill:    true,
				FillRGB: [3]float64{0, 1, 0},
			}),
		)
		doc := extractGraphicsDoc(t, pdf)
		gs := graphicsOnPage(doc, 1)
		if len(gs) != 1 {
			t.Fatalf("graphics = %d, want 1", len(gs))
		}
		g := gs[0]
		if !g.Curved {
			t.Error("Bezier path is not marked Curved")
		}
		if !g.Filled || g.Stroked {
			t.Errorf("filled/stroked = %v/%v, want true/false", g.Filled, g.Stroked)
		}
		if g.Segments < 2 {
			t.Errorf("segments = %d, want at least 2 (move + curve)", g.Segments)
		}
		if g.Fill != [3]uint8{0, 255, 0} {
			t.Errorf("fill = %v, want [0 255 0]", g.Fill)
		}
		if !g.BBox.Valid() || g.BBox.Area() <= 0 {
			t.Errorf("bbox = %+v, want a positive valid box", g.BBox)
		}
	})
}

func TestPageGraphicsFormMatrix(t *testing.T) {
	rgb := make([]byte, 120*120*3)
	pdf := testpdf.Build(1,
		testpdf.WithPages(nil),
		testpdf.WithFormPaths(1, [6]float64{0.24, 0, 0, -0.24, 0, 850.08},
			testpdf.Path{
				Ops:     []testpdf.PathOp{{Op: "re", Args: []float64{100, 200, 200, 200}}},
				Fill:    true,
				FillRGB: [3]float64{0.9, 0.9, 0.9},
			}),
		testpdf.WithFormImage(1,
			testpdf.FlateImage(rgb, 120, 120),
			[6]float64{80, 0, 0, 60, 100, 300},
		),
	)

	doc := extractGraphicsDoc(t, pdf)

	paths := graphicsOfKind(graphicsOnPage(doc, 1), idm.GraphicPath)
	if len(paths) != 1 {
		t.Fatalf("form paths = %d, want 1: %+v", len(paths), doc.Graphics)
	}
	// Child bounds [100,200,300,400] in form space map through the matrix to
	// [24,754.08,72,802.08] on the page, not the raw form-space numbers.
	approxBox(t, "form path bbox", paths[0].BBox, idm.Rect{X0: 24, Y0: 754.08, X1: 72, Y1: 802.08}, 0.05)
	if !paths[0].InForm {
		t.Error("form path is not marked InForm")
	}
	if !paths[0].Filled {
		t.Error("form path lost its fill flag")
	}

	images := graphicsOfKind(graphicsOnPage(doc, 1), idm.GraphicImage)
	if len(images) != 1 {
		t.Fatalf("form images = %d, want 1: %+v", len(images), doc.Graphics)
	}
	if !images[0].InForm {
		t.Error("form image is not marked InForm")
	}
	approxBox(t, "form image bbox", images[0].BBox, idm.Rect{X0: 100, Y0: 300, X1: 180, Y1: 360}, 0.05)
	if images[0].PixelWidth != 120 || images[0].PixelHeight != 120 {
		t.Errorf("form image pixels = %dx%d, want 120x120", images[0].PixelWidth, images[0].PixelHeight)
	}

	// images() stays top-level only: the form image must not become a block.
	if blocks := imageBlocks(doc); len(blocks) != 0 {
		t.Errorf("form image produced %d blocks, want 0", len(blocks))
	}
	if doc.Features.ImagesSkipped != 0 {
		t.Errorf("ImagesSkipped = %d, want 0", doc.Features.ImagesSkipped)
	}
}

func TestGraphicsDropsFramesBackgroundsAndOffPagePaths(t *testing.T) {
	pdf := testpdf.Build(1,
		testpdf.WithPages(nil),
		testpdf.WithPaths(1,
			// A path whose bounding box covers the whole page is a frame.
			testpdf.Path{
				Ops:     []testpdf.PathOp{{Op: "re", Args: []float64{0, 0, 595, 842}}},
				Fill:    true,
				FillRGB: [3]float64{0.5, 0.5, 0.5},
			},
			// A white path covering ~81% of the page is a paper background.
			testpdf.Path{
				Ops:     []testpdf.PathOp{{Op: "re", Args: []float64{30, 40, 535, 758}}},
				Fill:    true,
				FillRGB: [3]float64{1, 1, 1},
			},
			// A small white path is real artwork (white boxes in diagrams).
			testpdf.Path{
				Ops:     []testpdf.PathOp{{Op: "re", Args: []float64{50, 100, 100, 60}}},
				Fill:    true,
				FillRGB: [3]float64{1, 1, 1},
			},
			// Completely off the page.
			testpdf.Path{
				Ops:     []testpdf.PathOp{{Op: "re", Args: []float64{700, 100, 100, 100}}},
				Fill:    true,
				FillRGB: [3]float64{0, 0, 1},
			},
			// Exactly half its area is inside the page: kept (drop is < 50%).
			testpdf.Path{
				Ops:     []testpdf.PathOp{{Op: "re", Args: []float64{-100, 200, 200, 100}}},
				Fill:    true,
				FillRGB: [3]float64{0, 1, 0},
			},
			// 49% inside: dropped.
			testpdf.Path{
				Ops:     []testpdf.PathOp{{Op: "re", Args: []float64{-102, 200, 200, 100}}},
				Fill:    true,
				FillRGB: [3]float64{1, 0, 0},
			},
		),
	)

	doc := extractGraphicsDoc(t, pdf)
	gs := graphicsOnPage(doc, 1)
	if len(gs) != 2 {
		t.Fatalf("graphics = %d, want 2 (small white box and half-on-page box): %+v", len(gs), gs)
	}
	approxBox(t, "small white bbox", gs[0].BBox, idm.Rect{X0: 50, Y0: 100, X1: 150, Y1: 160}, 0.1)
	if gs[0].Fill != [3]uint8{255, 255, 255} {
		t.Errorf("small white fill = %v, want white", gs[0].Fill)
	}
	approxBox(t, "half-on-page bbox", gs[1].BBox, idm.Rect{X0: -100, Y0: 200, X1: 100, Y1: 300}, 0.1)
	if gs[1].Fill != [3]uint8{0, 255, 0} {
		t.Errorf("half-on-page fill = %v, want green", gs[1].Fill)
	}
}

func TestExtractImageBoundaryAndOffPage(t *testing.T) {
	rgb := make([]byte, 120*120*3)
	spec := testpdf.FlateImage(rgb, 120, 120)

	tests := []struct {
		name        string
		matrix      [6]float64
		wantGraphic int
		wantBlocks  int
	}{
		{
			name:        "fully off page",
			matrix:      [6]float64{120, 0, 0, 120, 700, 400},
			wantGraphic: 0,
			wantBlocks:  0,
		},
		{
			name:        "less than half on page",
			matrix:      [6]float64{120, 0, 0, 120, -70, 400},
			wantGraphic: 0,
			wantBlocks:  0,
		},
		{
			name:        "exactly half on page",
			matrix:      [6]float64{120, 0, 0, 120, -60, 400},
			wantGraphic: 1,
			wantBlocks:  1,
		},
		{
			name:        "fully on page",
			matrix:      [6]float64{120, 0, 0, 120, 100, 400},
			wantGraphic: 1,
			wantBlocks:  1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pdf := testpdf.Build(1,
				testpdf.WithPages(nil),
				testpdf.WithImageAt(1, spec, tt.matrix),
			)
			doc := extractGraphicsDoc(t, pdf)

			if got := len(graphicsOfKind(graphicsOnPage(doc, 1), idm.GraphicImage)); got != tt.wantGraphic {
				t.Errorf("image graphics = %d, want %d", got, tt.wantGraphic)
			}
			blocks := imageBlocks(doc)
			if len(blocks) != tt.wantBlocks {
				t.Errorf("image blocks = %d, want %d", len(blocks), tt.wantBlocks)
			}
			// Off-page and partially off-page images are skipped by geometry,
			// not failed encodings, so they must not be counted as skipped.
			if doc.Features.ImagesSkipped != 0 {
				t.Errorf("ImagesSkipped = %d, want 0", doc.Features.ImagesSkipped)
			}
			if len(blocks) == 1 {
				approxBox(t, "block bbox", blocks[0].BBox, idm.Rect{
					X0: tt.matrix[4], Y0: tt.matrix[5],
					X1: tt.matrix[4] + tt.matrix[0], Y1: tt.matrix[5] + tt.matrix[3],
				}, 0.1)
				if blocks[0].Image.PixelWidth != 120 || blocks[0].Image.PixelHeight != 120 {
					t.Errorf("pixel size = %dx%d, want 120x120",
						blocks[0].Image.PixelWidth, blocks[0].Image.PixelHeight)
				}
			}
		})
	}
}

func TestExtractImageUpright(t *testing.T) {
	rgb := make([]byte, 120*120*3)
	spec := testpdf.FlateImage(rgb, 120, 120)

	tests := []struct {
		name   string
		matrix [6]float64
		rotate int
		want   bool
	}{
		{
			name:   "positive scale matrix",
			matrix: [6]float64{100, 0, 0, 80, 50, 300},
			want:   true,
		},
		{
			name:   "negative vertical scale",
			matrix: [6]float64{100, 0, 0, -80, 50, 700},
			want:   false,
		},
		{
			name:   "negative horizontal scale",
			matrix: [6]float64{-100, 0, 0, 80, 450, 300},
			want:   false,
		},
		{
			name:   "quarter-turn object matrix",
			matrix: [6]float64{0, 100, -100, 0, 300, 200},
			want:   false,
		},
		{
			name:   "rotated page with positive matrix",
			matrix: [6]float64{100, 0, 0, 80, 50, 300},
			rotate: 90,
			want:   false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts := []testpdf.Option{
				testpdf.WithPages(nil),
				testpdf.WithImageAt(1, spec, tt.matrix),
			}
			if tt.rotate != 0 {
				opts = append(opts, testpdf.WithRotate(1, tt.rotate))
			}
			doc := extractGraphicsDoc(t, testpdf.Build(1, opts...))
			blocks := imageBlocks(doc)
			if len(blocks) != 1 {
				t.Fatalf("image blocks = %d, want 1", len(blocks))
			}
			if got := blocks[0].Image.Upright; got != tt.want {
				t.Errorf("Upright = %v, want %v", got, tt.want)
			}
		})
	}
}

// nestedFormPDF builds a one-page PDF whose single path sits inside the given
// number of nested Form XObjects. Each inner form is placed by a 10pt x
// translation in its parent, so the path's page position proves the composed
// chain. testpdf has no nested-form option, so the fixture is assembled here.
func nestedFormPDF(levels int) []byte {
	if levels < 1 {
		levels = 1
	}
	matrices := make([][6]float64, levels)
	matrices[0] = [6]float64{1, 0, 0, 1, 0, 0}
	for i := 1; i < levels; i++ {
		matrices[i] = [6]float64{1, 0, 0, 1, 10, 0}
	}
	return nestedFormPDFWithMatrices(matrices, [4]float64{0, 0, 4, 4})
}

// nestedFormPDFWithMatrices builds a one-page PDF whose single path with
// bounds childBounds sits inside len(matrices) nested Form XObjects.
// matrices[0] places the outermost form in page space; matrices[i] places
// form i inside form i-1.
func nestedFormPDFWithMatrices(matrices [][6]float64, childBounds [4]float64) []byte {
	if len(matrices) == 0 {
		matrices = [][6]float64{{1, 0, 0, 1, 0, 0}}
	}
	levels := len(matrices)
	contents := make([]string, levels)
	for i := 0; i < levels; i++ {
		if i == levels-1 {
			contents[i] = fmt.Sprintf("q 1 0 0 1 0 0 cm\n%g %g %g %g re f\nQ\n",
				childBounds[0], childBounds[1],
				childBounds[2]-childBounds[0], childBounds[3]-childBounds[1])
		} else {
			contents[i] = fmt.Sprintf("q %s cm /F%d Do Q\n", matrixString(matrices[i+1]), i+1)
		}
	}

	pageContent := fmt.Sprintf("q %s cm /F0 Do Q\n", matrixString(matrices[0]))
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /XObject << /F0 5 0 R >> >> /Contents 4 0 R >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(pageContent), pageContent),
	}
	for i := 0; i < levels; i++ {
		resources := "<< >>"
		if i+1 < levels {
			resources = fmt.Sprintf("<< /XObject << /F%d %d 0 R >> >>", i+1, 5+i+1)
		}
		objects = append(objects, fmt.Sprintf(
			"<< /Type /XObject /Subtype /Form /FormType 1 /BBox [0 0 100 100] /Resources %s /Length %d >>\nstream\n%sendstream",
			resources, len(contents[i]), contents[i]))
	}
	return assemblePDF(objects)
}

// assemblePDF writes numbered objects, the first being the catalog, as a PDF.
func assemblePDF(objects []string) []byte {
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.7\n")
	offsets := make([]int, len(objects))
	for i, obj := range objects {
		offsets[i] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", i+1, obj)
	}
	xrefAt := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n", len(objects)+1)
	buf.WriteString("0000000000 65535 f \n")
	for _, off := range offsets {
		fmt.Fprintf(&buf, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xrefAt)
	return buf.Bytes()
}

func matrixString(m [6]float64) string {
	return fmt.Sprintf("%g %g %g %g %g %g", m[0], m[1], m[2], m[3], m[4], m[5])
}

func TestPageGraphicsNestedFormDepthCap(t *testing.T) {
	tests := []struct {
		name       string
		levels     int
		want       int
		wantBBox   idm.Rect
		wantInForm bool
	}{
		{
			name:       "single form",
			levels:     1,
			want:       1,
			wantBBox:   idm.Rect{X0: 0, Y0: 0, X1: 4, Y1: 4},
			wantInForm: true,
		},
		{
			name:       "four nested forms compose translations",
			levels:     4,
			want:       1,
			wantBBox:   idm.Rect{X0: 30, Y0: 0, X1: 34, Y1: 4},
			wantInForm: true,
		},
		{
			name:   "five nested forms stop at the depth cap",
			levels: 5,
			want:   0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc := extractGraphicsDoc(t, nestedFormPDF(tt.levels))
			gs := graphicsOnPage(doc, 1)
			if len(gs) != tt.want {
				t.Fatalf("graphics = %d, want %d: %+v", len(gs), tt.want, gs)
			}
			if tt.want == 0 {
				return
			}
			approxBox(t, "nested bbox", gs[0].BBox, tt.wantBBox, 0.1)
			if gs[0].InForm != tt.wantInForm {
				t.Errorf("InForm = %v, want %v", gs[0].InForm, tt.wantInForm)
			}
		})
	}
}

func TestPageGraphicsNestedFormNonCommutingMatrices(t *testing.T) {
	// The outer form scales by 2 and the inner form translates by 10 in the
	// outer form's space. Applying inner then outer maps the child rect
	// [0,0,5,5] to [20,0,30,10]; reversing the composition gives [10,0,20,10].
	pdf := nestedFormPDFWithMatrices(
		[][6]float64{
			{2, 0, 0, 2, 0, 0},
			{1, 0, 0, 1, 10, 0},
		},
		[4]float64{0, 0, 5, 5},
	)

	doc := extractGraphicsDoc(t, pdf)
	gs := graphicsOnPage(doc, 1)
	if len(gs) != 1 {
		t.Fatalf("graphics = %d, want 1: %+v", len(gs), gs)
	}
	if !gs[0].InForm {
		t.Error("nested path is not marked InForm")
	}
	approxBox(t, "non-commuting nested bbox", gs[0].BBox, idm.Rect{X0: 20, Y0: 0, X1: 30, Y1: 10}, 0.1)
}

func TestPageGraphicsNonZeroOriginMediaBox(t *testing.T) {
	pdf := testpdf.Build(1,
		testpdf.WithMediaBox(func(int) string { return "[100 100 695 942]" }),
		testpdf.WithPages(nil),
		testpdf.WithPaths(1,
			// Inside the raw user-space page box.
			testpdf.Path{
				Ops:     []testpdf.PathOp{{Op: "re", Args: []float64{150, 200, 100, 50}}},
				Fill:    true,
				FillRGB: [3]float64{0, 0, 1},
			},
			// Positive coordinates, but left of and below the page box.
			testpdf.Path{
				Ops:     []testpdf.PathOp{{Op: "re", Args: []float64{10, 10, 50, 50}}},
				Fill:    true,
				FillRGB: [3]float64{1, 0, 0},
			},
			// Half inside the page box's left edge (x 50..150 vs x0 = 100).
			testpdf.Path{
				Ops:     []testpdf.PathOp{{Op: "re", Args: []float64{50, 300, 100, 100}}},
				Fill:    true,
				FillRGB: [3]float64{0, 1, 0},
			},
		),
	)

	doc := extractGraphicsDoc(t, pdf)
	if want := (idm.Rect{X0: 100, Y0: 100, X1: 695, Y1: 942}); doc.Pages[0].Box != want {
		t.Fatalf("Page.Box = %+v, want %+v", doc.Pages[0].Box, want)
	}
	gs := graphicsOnPage(doc, 1)
	if len(gs) != 2 {
		t.Fatalf("graphics = %d, want 2: %+v", len(gs), gs)
	}
	approxBox(t, "inside bbox", gs[0].BBox, idm.Rect{X0: 150, Y0: 200, X1: 250, Y1: 250}, 0.1)
	approxBox(t, "half-inside bbox", gs[1].BBox, idm.Rect{X0: 50, Y0: 300, X1: 150, Y1: 400}, 0.1)
}

func TestExtractGraphicsInPageOrder(t *testing.T) {
	pdf := testpdf.Build(2,
		testpdf.WithPages(nil, nil),
		testpdf.WithPaths(1, testpdf.Path{
			Ops:     []testpdf.PathOp{{Op: "re", Args: []float64{10, 10, 20, 20}}},
			Fill:    true,
			FillRGB: [3]float64{1, 0, 0},
		}),
		testpdf.WithPaths(2, testpdf.Path{
			Ops:     []testpdf.PathOp{{Op: "re", Args: []float64{30, 30, 20, 20}}},
			Fill:    true,
			FillRGB: [3]float64{0, 1, 0},
		}),
	)

	doc := extractGraphicsDoc(t, pdf)
	if len(doc.Graphics) != 2 {
		t.Fatalf("graphics = %d, want 2: %+v", len(doc.Graphics), doc.Graphics)
	}
	if doc.Graphics[0].Page != 1 || doc.Graphics[1].Page != 2 {
		t.Errorf("graphics pages = [%d %d], want [1 2]", doc.Graphics[0].Page, doc.Graphics[1].Page)
	}
}

func TestGraphicsOnLLMBook(t *testing.T) {
	f, err := os.Open(llmPDFPath)
	if err != nil {
		if os.IsNotExist(err) {
			t.Skip("private llm.pdf is not available")
		}
		t.Fatalf("open llm.pdf: %v", err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		t.Fatalf("stat llm.pdf: %v", err)
	}

	e, err := NewPDFium(Options{})
	if err != nil {
		t.Fatalf("NewPDFium: %v", err)
	}
	defer e.Close()
	doc, err := e.Extract(context.Background(), f, info.Size())
	if err != nil {
		t.Fatalf("Extract llm.pdf: %v", err)
	}

	t.Run("page 27 screenshot tiles and callout paths", func(t *testing.T) {
		gs := graphicsOnPage(doc, 27)
		images := graphicsOfKind(gs, idm.GraphicImage)
		paths := graphicsOfKind(gs, idm.GraphicPath)
		if len(images) != 3 {
			t.Errorf("page 27 image graphics = %d, want 3", len(images))
		}
		if len(paths) < 4 {
			t.Errorf("page 27 path graphics = %d, want at least 4", len(paths))
		}
	})

	t.Run("page 2 off-page 3500x2335 image is dropped", func(t *testing.T) {
		for _, g := range graphicsOnPage(doc, 2) {
			if g.Kind == idm.GraphicImage && g.PixelWidth == 3500 && g.PixelHeight == 2335 {
				t.Errorf("off-page 3500x2335 image survived as graphic %+v", g)
			}
		}
		for _, b := range imageBlocks(doc) {
			if b.Image.PixelWidth == 3500 && b.Image.PixelHeight == 2335 {
				t.Errorf("off-page 3500x2335 image survived as block on page %d", b.Page)
			}
		}
	})

	t.Run("page 1 form cover image is a graphic", func(t *testing.T) {
		var found bool
		for _, g := range graphicsOnPage(doc, 1) {
			if g.Kind != idm.GraphicImage || !g.InForm {
				continue
			}
			if g.PixelWidth == 2222 && g.PixelHeight == 2784 {
				found = true
			}
		}
		if !found {
			t.Errorf("page 1 full-page 2222x2784 form image missing from graphics: %+v", graphicsOnPage(doc, 1))
		}
	})
}

func openTestDocument(t *testing.T, e *PDFium, pdf []byte) references.FPDF_DOCUMENT {
	t.Helper()

	doc, err := e.instance.OpenDocument(&requests.OpenDocument{
		FileReader:     bytes.NewReader(pdf),
		FileReaderSize: int64(len(pdf)),
	})
	if err != nil {
		t.Fatalf("open pdf: %v", err)
	}
	t.Cleanup(func() {
		_, _ = e.instance.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: doc.Document})
	})
	return doc.Document
}

func TestPageGraphicsZeroBoxKeepsAllObjects(t *testing.T) {
	rgb := make([]byte, 120*120*3)
	pdf := testpdf.Build(1,
		testpdf.WithPages(nil),
		testpdf.WithPaths(1,
			// Full-page frame, white background and off-page path: each is
			// dropped when a usable page box is available.
			testpdf.Path{
				Ops:     []testpdf.PathOp{{Op: "re", Args: []float64{0, 0, 595, 842}}},
				Fill:    true,
				FillRGB: [3]float64{0.5, 0.5, 0.5},
			},
			testpdf.Path{
				Ops:     []testpdf.PathOp{{Op: "re", Args: []float64{30, 40, 535, 758}}},
				Fill:    true,
				FillRGB: [3]float64{1, 1, 1},
			},
			testpdf.Path{
				Ops:     []testpdf.PathOp{{Op: "re", Args: []float64{700, 100, 100, 100}}},
				Fill:    true,
				FillRGB: [3]float64{0, 0, 1},
			},
		),
		testpdf.WithImageAt(1,
			testpdf.FlateImage(rgb, 120, 120),
			[6]float64{120, 0, 0, 120, 700, 400},
		),
	)

	e, err := NewPDFium(Options{})
	if err != nil {
		t.Fatalf("NewPDFium: %v", err)
	}
	defer e.Close()

	doc := openTestDocument(t, e, pdf)
	page := requests.Page{ByIndex: &requests.PageByIndex{Document: doc, Index: 0}}

	gs := e.pageGraphics(page, 1, idm.Rect{})
	paths := graphicsOfKind(gs, idm.GraphicPath)
	images := graphicsOfKind(gs, idm.GraphicImage)
	if len(paths) != 3 || len(images) != 1 {
		t.Fatalf("zero-box graphics = %d paths, %d images; want 3 paths and 1 image: %+v",
			len(paths), len(images), gs)
	}

	// The valid box still applies every drop rule.
	box := idm.Rect{X0: 0, Y0: 0, X1: 595, Y1: 842}
	if got := e.pageGraphics(page, 1, box); len(got) != 0 {
		t.Errorf("valid-box graphics = %d, want 0: %+v", len(got), got)
	}
}

func TestImagesZeroBoxKeepsOffPageImage(t *testing.T) {
	rgb := make([]byte, 120*120*3)
	pdf := testpdf.Build(1,
		testpdf.WithPages(nil),
		testpdf.WithImageAt(1,
			testpdf.FlateImage(rgb, 120, 120),
			[6]float64{120, 0, 0, 120, 700, 400},
		),
	)

	e, err := NewPDFium(Options{})
	if err != nil {
		t.Fatalf("NewPDFium: %v", err)
	}
	defer e.Close()

	doc := openTestDocument(t, e, pdf)

	blocks, skipped := e.images(doc, 0, 0, idm.Rect{})
	if len(blocks) != 1 || skipped != 0 {
		t.Fatalf("zero-box images = %d blocks, %d skipped; want 1 block and 0 skipped", len(blocks), skipped)
	}

	blocks, skipped = e.images(doc, 0, 0, idm.Rect{X0: 0, Y0: 0, X1: 595, Y1: 842})
	if len(blocks) != 0 || skipped != 0 {
		t.Errorf("valid-box images = %d blocks, %d skipped; want 0 and 0", len(blocks), skipped)
	}
}

func BenchmarkGraphicsWalkLLM(b *testing.B) {
	f, err := os.Open(llmPDFPath)
	if err != nil {
		b.Skip("private llm.pdf is not available")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		b.Fatalf("stat llm.pdf: %v", err)
	}

	e, err := NewPDFium(Options{})
	if err != nil {
		b.Fatalf("NewPDFium: %v", err)
	}
	defer e.Close()

	doc, err := e.instance.OpenDocument(&requests.OpenDocument{
		FileReader:     io.NewSectionReader(f, 0, info.Size()),
		FileReaderSize: info.Size(),
	})
	if err != nil {
		b.Fatalf("open pdf: %v", err)
	}
	defer e.instance.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: doc.Document})

	count, err := e.instance.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: doc.Document})
	if err != nil {
		b.Fatalf("page count: %v", err)
	}

	b.ResetTimer()
	total := 0
	for i := 0; i < b.N; i++ {
		for p := 0; p < count.PageCount; p++ {
			page := requests.Page{ByIndex: &requests.PageByIndex{Document: doc.Document, Index: p}}
			box := e.pageBox(page)
			total += len(e.pageGraphics(page, p+1, box))
		}
	}
	b.ReportMetric(float64(total)/float64(b.N), "graphics/op")
}
