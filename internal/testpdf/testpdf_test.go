package testpdf_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/enums"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/responses"
	"github.com/klippa-app/go-pdfium/single_threaded"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/extract"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/testpdf"
)

// openPDF starts a single-threaded PDFium instance and opens data in it. Both
// are closed when the test finishes.
func openPDF(t *testing.T, data []byte) (pdfium.Pdfium, references.FPDF_DOCUMENT) {
	t.Helper()

	pool := single_threaded.Init(single_threaded.Config{})
	t.Cleanup(func() { _ = pool.Close() })

	instance, err := pool.GetInstance(10 * time.Second)
	if err != nil {
		t.Fatalf("start pdfium: %v", err)
	}
	doc, err := instance.OpenDocument(&requests.OpenDocument{
		FileReader:     io.NewSectionReader(bytes.NewReader(data), 0, int64(len(data))),
		FileReaderSize: int64(len(data)),
	})
	if err != nil {
		t.Fatalf("open document: %v", err)
	}
	t.Cleanup(func() {
		instance.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: doc.Document})
	})
	return instance, doc.Document
}

func pageAt(doc references.FPDF_DOCUMENT, index int) requests.Page {
	return requests.Page{ByIndex: &requests.PageByIndex{Document: doc, Index: index}}
}

func pageRotation(t *testing.T, instance pdfium.Pdfium, doc references.FPDF_DOCUMENT, index int) int {
	t.Helper()

	rotation, err := instance.FPDFPage_GetRotation(&requests.FPDFPage_GetRotation{
		Page: pageAt(doc, index),
	})
	if err != nil {
		t.Fatalf("page %d rotation: %v", index+1, err)
	}
	return int(rotation.PageRotation) * 90
}

func structuredChars(t *testing.T, instance pdfium.Pdfium, doc references.FPDF_DOCUMENT, index int) []*responses.GetPageTextStructuredChar {
	t.Helper()

	text, err := instance.GetPageTextStructured(&requests.GetPageTextStructured{
		Page:                   pageAt(doc, index),
		Mode:                   requests.GetPageTextStructuredModeChars,
		CollectFontInformation: true,
	})
	if err != nil {
		t.Fatalf("structured text on page %d: %v", index+1, err)
	}
	return text.Chars
}

func pageText(t *testing.T, instance pdfium.Pdfium, doc references.FPDF_DOCUMENT, index int) string {
	t.Helper()

	var text strings.Builder
	for _, c := range structuredChars(t, instance, doc, index) {
		text.WriteString(c.Text)
	}
	return text.String()
}

func extractDocument(t *testing.T, data []byte) idm.Document {
	t.Helper()

	extractor, err := extract.NewPDFium(extract.Options{})
	if err != nil {
		t.Fatalf("NewPDFium: %v", err)
	}
	t.Cleanup(func() { _ = extractor.Close() })
	doc, err := extractor.Extract(context.Background(), bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	return doc
}

func roundedRectPath(x, y, w, h, r float64) testpdf.Path {
	const k = 0.5522847498
	return testpdf.Path{
		Ops: []testpdf.PathOp{
			{Op: "m", Args: []float64{x + r, y}},
			{Op: "l", Args: []float64{x + w - r, y}},
			{Op: "c", Args: []float64{x + w - r + k*r, y, x + w, y + r - k*r, x + w, y + r}},
			{Op: "l", Args: []float64{x + w, y + h - r}},
			{Op: "c", Args: []float64{x + w, y + h - r + k*r, x + w - r + k*r, y + h, x + w - r, y + h}},
			{Op: "l", Args: []float64{x + r, y + h}},
			{Op: "c", Args: []float64{x + r - k*r, y + h, x, y + h - r + k*r, x, y + h - r}},
			{Op: "l", Args: []float64{x, y + r}},
			{Op: "c", Args: []float64{x, y + r - k*r, x + r - k*r, y, x + r, y}},
			{Op: "h"},
		},
		Fill:    true,
		FillRGB: [3]float64{0.85, 0.92, 1},
	}
}

func fontNames(chars []*responses.GetPageTextStructuredChar) []string {
	seen := make(map[string]bool)
	var names []string
	for _, c := range chars {
		if c == nil || c.FontInformation == nil {
			continue
		}
		name := c.FontInformation.Name
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		names = append(names, name)
	}
	return names
}

func hasFont(namePart string, names []string) bool {
	for _, name := range names {
		if strings.Contains(name, namePart) {
			return true
		}
	}
	return false
}

func pageObjects(t *testing.T, instance pdfium.Pdfium, doc references.FPDF_DOCUMENT, index int) []references.FPDF_PAGEOBJECT {
	t.Helper()

	count, err := instance.FPDFPage_CountObjects(&requests.FPDFPage_CountObjects{Page: pageAt(doc, index)})
	if err != nil {
		t.Fatalf("count objects on page %d: %v", index+1, err)
	}
	objects := make([]references.FPDF_PAGEOBJECT, 0, count.Count)
	for i := 0; i < count.Count; i++ {
		obj, err := instance.FPDFPage_GetObject(&requests.FPDFPage_GetObject{
			Page:  pageAt(doc, index),
			Index: i,
		})
		if err != nil {
			t.Fatalf("object %d on page %d: %v", i, index+1, err)
		}
		objects = append(objects, obj.PageObject)
	}
	return objects
}

func objectType(t *testing.T, instance pdfium.Pdfium, object references.FPDF_PAGEOBJECT) enums.FPDF_PAGEOBJ {
	t.Helper()

	kind, err := instance.FPDFPageObj_GetType(&requests.FPDFPageObj_GetType{PageObject: object})
	if err != nil {
		t.Fatalf("object type: %v", err)
	}
	return kind.Type
}

func objectBounds(t *testing.T, instance pdfium.Pdfium, object references.FPDF_PAGEOBJECT) *responses.FPDFPageObj_GetBounds {
	t.Helper()

	bounds, err := instance.FPDFPageObj_GetBounds(&requests.FPDFPageObj_GetBounds{PageObject: object})
	if err != nil {
		t.Fatalf("object bounds: %v", err)
	}
	return bounds
}

func approx(t *testing.T, name string, got, want, tolerance float64) {
	t.Helper()

	if math.Abs(got-want) > tolerance {
		t.Errorf("%s = %v, want %v (±%v)", name, got, want, tolerance)
	}
}

func makeJPEG(t *testing.T) []byte {
	t.Helper()

	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	for y := 0; y < 2; y++ {
		for x := 0; x < 2; x++ {
			img.Set(x, y, color.RGBA{R: 200, G: 30, B: 30, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	return buf.Bytes()
}

func objectMatrix(t *testing.T, instance pdfium.Pdfium, object references.FPDF_PAGEOBJECT) [6]float64 {
	t.Helper()

	matrix, err := instance.FPDFPageObj_GetMatrix(&requests.FPDFPageObj_GetMatrix{PageObject: object})
	if err != nil {
		t.Fatalf("object matrix: %v", err)
	}
	m := matrix.Matrix
	return [6]float64{float64(m.A), float64(m.B), float64(m.C), float64(m.D), float64(m.E), float64(m.F)}
}

func fillColor(t *testing.T, instance pdfium.Pdfium, object references.FPDF_PAGEOBJECT) [4]int {
	t.Helper()

	color, err := instance.FPDFPageObj_GetFillColor(&requests.FPDFPageObj_GetFillColor{PageObject: object})
	if err != nil {
		t.Fatalf("fill color: %v", err)
	}
	c := color.FillColor
	return [4]int{int(c.R), int(c.G), int(c.B), int(c.A)}
}

func strokeColor(t *testing.T, instance pdfium.Pdfium, object references.FPDF_PAGEOBJECT) [4]int {
	t.Helper()

	color, err := instance.FPDFPageObj_GetStrokeColor(&requests.FPDFPageObj_GetStrokeColor{PageObject: object})
	if err != nil {
		t.Fatalf("stroke color: %v", err)
	}
	c := color.StrokeColor
	return [4]int{int(c.R), int(c.G), int(c.B), int(c.A)}
}

func strokeWidth(t *testing.T, instance pdfium.Pdfium, object references.FPDF_PAGEOBJECT) float64 {
	t.Helper()

	width, err := instance.FPDFPageObj_GetStrokeWidth(&requests.FPDFPageObj_GetStrokeWidth{PageObject: object})
	if err != nil {
		t.Fatalf("stroke width: %v", err)
	}
	return float64(width.StrokeWidth)
}

func TestMonoLineUsesCourier(t *testing.T) {
	t.Run("mono", func(t *testing.T) {
		pdf := testpdf.Build(1, testpdf.WithPages([]testpdf.Line{
			{Text: "if x := 1 {}", Size: 12, X: 72, Y: 700, Font: "mono"},
		}))
		instance, doc := openPDF(t, pdf)
		names := fontNames(structuredChars(t, instance, doc, 0))
		if !hasFont("Courier", names) {
			t.Errorf("fonts = %v, want one containing Courier", names)
		}
		if hasFont("Helvetica", names) {
			t.Errorf("fonts = %v, do not want Helvetica on a mono-only page", names)
		}
	})

	t.Run("default", func(t *testing.T) {
		pdf := testpdf.Build(1, testpdf.WithPages([]testpdf.Line{
			{Text: "Helvetica line", Size: 12, X: 72, Y: 700},
		}))
		instance, doc := openPDF(t, pdf)
		names := fontNames(structuredChars(t, instance, doc, 0))
		if !hasFont("Helvetica", names) {
			t.Errorf("fonts = %v, want one containing Helvetica", names)
		}
		if hasFont("Courier", names) {
			t.Errorf("fonts = %v, do not want Courier on a Helvetica-only page", names)
		}
	})
}

// TestHelveticaLineEndHyphenDocumentsPDFiumQuirk pins how PDFium reports a
// line-end hyphen in the non-embedded base-14 Helvetica face: when a line
// ending in "-" is followed by another line, PDFium replaces the hyphen and
// line break with a single U+0002 (STX). A lone final line still extracts the
// literal "-". Later regression tests rely on this exact behaviour when they
// build hyphenated line-end fixtures.
func TestHelveticaLineEndHyphenDocumentsPDFiumQuirk(t *testing.T) {
	pdf := testpdf.Build(1, testpdf.WithPages([]testpdf.Line{
		{Text: "broken-", Size: 12, X: 72, Y: 700},
		{Text: "next", Size: 12, X: 72, Y: 660},
	}))
	instance, doc := openPDF(t, pdf)
	chars := structuredChars(t, instance, doc, 0)

	var got strings.Builder
	for _, c := range chars {
		got.WriteString(c.Text)
	}
	const want = "broken\u0002next"
	if got.String() != want {
		t.Errorf("extracted text = %q, want %q", got.String(), want)
	}
}

func TestWithRotateSetsPageRotation(t *testing.T) {
	cases := []struct {
		name    string
		degrees int
		want    int
	}{
		{name: "zero", degrees: 0, want: 0},
		{name: "90", degrees: 90, want: 90},
		{name: "180", degrees: 180, want: 180},
		{name: "270", degrees: 270, want: 270},
		{name: "normalized", degrees: 450, want: 90},
		{name: "negative", degrees: -90, want: 270},
		{name: "invalid ignored", degrees: 45, want: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pdf := testpdf.Build(2,
				testpdf.WithPages(nil, nil),
				testpdf.WithRotate(2, tc.degrees),
			)
			instance, doc := openPDF(t, pdf)
			if got := pageRotation(t, instance, doc, 0); got != 0 {
				t.Errorf("page 1 rotation = %d, want 0", got)
			}
			if got := pageRotation(t, instance, doc, 1); got != tc.want {
				t.Errorf("page 2 rotation = %d, want %d", got, tc.want)
			}
		})
	}

	t.Run("out of range ignored", func(t *testing.T) {
		base := testpdf.Build(1, testpdf.WithPages(nil))
		withIgnored := testpdf.Build(1,
			testpdf.WithPages(nil),
			testpdf.WithRotate(0, 90),
			testpdf.WithRotate(2, 180),
		)
		if !bytes.Equal(base, withIgnored) {
			t.Error("out-of-range rotations changed the output PDF")
		}
	})

	t.Run("last call wins", func(t *testing.T) {
		pdf := testpdf.Build(1,
			testpdf.WithPages(nil),
			testpdf.WithRotate(1, 90),
			testpdf.WithRotate(1, 270),
		)
		instance, doc := openPDF(t, pdf)
		if got := pageRotation(t, instance, doc, 0); got != 270 {
			t.Errorf("page 1 rotation = %d, want 270", got)
		}
	})
}

func TestWithCropBoxSetsPageCropBox(t *testing.T) {
	pdf := testpdf.Build(3,
		testpdf.WithPages(nil, nil, nil),
		testpdf.WithMediaBox(func(int) string { return "[0 0 600 800]" }),
		testpdf.WithCropBox(func(page int) string {
			switch page {
			case 1:
				return "[10 20 500 700]"
			case 2:
				return "[30 40 580 780]"
			default:
				return ""
			}
		}),
	)
	if got := bytes.Count(pdf, []byte("/CropBox")); got != 2 {
		t.Fatalf("PDF contains %d /CropBox entries, want 2", got)
	}

	instance, doc := openPDF(t, pdf)
	cases := []struct {
		page   int
		bounds [4]float64 // left, bottom, right, top
	}{
		{page: 0, bounds: [4]float64{10, 20, 500, 700}},
		{page: 1, bounds: [4]float64{30, 40, 580, 780}},
	}
	for _, tc := range cases {
		box, err := instance.FPDFPage_GetCropBox(&requests.FPDFPage_GetCropBox{
			Page: pageAt(doc, tc.page),
		})
		if err != nil {
			t.Fatalf("page %d crop box: %v", tc.page+1, err)
		}
		approx(t, "crop left", float64(box.Left), tc.bounds[0], 0.01)
		approx(t, "crop bottom", float64(box.Bottom), tc.bounds[1], 0.01)
		approx(t, "crop right", float64(box.Right), tc.bounds[2], 0.01)
		approx(t, "crop top", float64(box.Top), tc.bounds[3], 0.01)
	}
}

func TestWithFormPathsDrawsPathsInFormXObject(t *testing.T) {
	cases := []struct {
		name       string
		matrix     [6]float64
		paths      []testpdf.Path
		wantBBox   string
		childCount int
		bounds     [4]float64 // left, bottom, right, top
	}{
		{
			name:   "identity",
			matrix: [6]float64{1, 0, 0, 1, 50, 100},
			paths: []testpdf.Path{{
				Ops:     []testpdf.PathOp{{Op: "re", Args: []float64{10, 20, 100, 40}}},
				Fill:    true,
				FillRGB: [3]float64{0.8, 0.1, 0.1},
			}},
			wantBBox:   "[10 20 110 60]",
			childCount: 1,
			bounds:     [4]float64{60, 120, 160, 160},
		},
		{
			name:   "flipped scaled",
			matrix: [6]float64{0.24, 0, 0, -0.24, 0, 850.08},
			paths: []testpdf.Path{{
				Ops:     []testpdf.PathOp{{Op: "re", Args: []float64{100, 200, 200, 200}}},
				Fill:    true,
				FillRGB: [3]float64{0.9, 0.9, 0.9},
			}},
			wantBBox:   "[100 200 300 400]",
			childCount: 1,
			bounds:     [4]float64{24, 754.08, 72, 802.08},
		},
		{
			name:   "stroke and fill",
			matrix: [6]float64{2, 0, 0, 2, 10, 20},
			paths: []testpdf.Path{
				{
					Ops:     []testpdf.PathOp{{Op: "re", Args: []float64{0, 0, 10, 10}}},
					Fill:    true,
					FillRGB: [3]float64{1, 0, 0},
				},
				{
					Ops: []testpdf.PathOp{
						{Op: "m", Args: []float64{0, 0}},
						{Op: "l", Args: []float64{0, 20}},
					},
					Stroke:    true,
					StrokeRGB: [3]float64{0, 0, 0},
					LineWidth: 4,
				},
			},
			wantBBox:   "[-4 -4 10 24]",
			childCount: 2,
			bounds:     [4]float64{2, 12, 30, 68},
		},
		{
			name:   "curve",
			matrix: [6]float64{1, 0, 0, 1, 0, 0},
			paths: []testpdf.Path{{
				Ops: []testpdf.PathOp{
					{Op: "m", Args: []float64{0, 0}},
					{Op: "c", Args: []float64{0, 100, 100, 100, 100, 0}},
				},
				Fill:    true,
				FillRGB: [3]float64{0, 0, 1},
			}},
			wantBBox:   "[0 0 100 100]",
			childCount: 1,
			bounds:     [4]float64{0, 0, 100, 100},
		},
		{
			name:   "rotated",
			matrix: [6]float64{0, 1, -1, 0, 100, 200},
			paths: []testpdf.Path{{
				Ops:     []testpdf.PathOp{{Op: "re", Args: []float64{10, 20, 30, 40}}},
				Fill:    true,
				FillRGB: [3]float64{0, 0, 0},
			}},
			wantBBox:   "[10 20 40 60]",
			childCount: 1,
			bounds:     [4]float64{40, 210, 80, 240},
		},
		{
			name:   "default stroke width",
			matrix: [6]float64{1, 0, 0, 1, 0, 0},
			paths: []testpdf.Path{{
				Ops:       []testpdf.PathOp{{Op: "re", Args: []float64{10, 20, 30, 40}}},
				Stroke:    true,
				StrokeRGB: [3]float64{0, 0, 0},
			}},
			wantBBox:   "[9 19 41 61]",
			childCount: 1,
			bounds:     [4]float64{9, 19, 41, 61},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pdf := testpdf.Build(1,
				testpdf.WithPages(nil),
				testpdf.WithFormPaths(1, tc.matrix, tc.paths...),
			)
			if !bytes.Contains(pdf, []byte("/Subtype /Form /FormType 1 /BBox "+tc.wantBBox+" ")) {
				t.Errorf("form XObject is missing the expected /BBox %s", tc.wantBBox)
			}

			instance, doc := openPDF(t, pdf)
			objects := pageObjects(t, instance, doc, 0)
			if len(objects) != 1 {
				t.Fatalf("page has %d objects, want 1 form", len(objects))
			}
			form := objects[0]
			if got := objectType(t, instance, form); got != enums.FPDF_PAGEOBJ_FORM {
				t.Fatalf("page object type = %v, want form", got)
			}
			count, err := instance.FPDFFormObj_CountObjects(&requests.FPDFFormObj_CountObjects{PageObject: form})
			if err != nil {
				t.Fatalf("form object count: %v", err)
			}
			if count.Count != tc.childCount {
				t.Fatalf("form has %d objects, want %d", count.Count, tc.childCount)
			}
			for i := 0; i < count.Count; i++ {
				child, err := instance.FPDFFormObj_GetObject(&requests.FPDFFormObj_GetObject{PageObject: form, Index: uint64(i)})
				if err != nil {
					t.Fatalf("form child %d: %v", i, err)
				}
				if got := objectType(t, instance, child.PageObject); got != enums.FPDF_PAGEOBJ_PATH {
					t.Errorf("form child %d type = %v, want path", i, got)
				}
			}

			formMatrix := objectMatrix(t, instance, form)
			for i, want := range tc.matrix {
				approx(t, "form matrix component", formMatrix[i], want, 0.01)
			}
			bounds := objectBounds(t, instance, form)
			approx(t, "form left", float64(bounds.Left), tc.bounds[0], 0.5)
			approx(t, "form bottom", float64(bounds.Bottom), tc.bounds[1], 0.5)
			approx(t, "form right", float64(bounds.Right), tc.bounds[2], 0.5)
			approx(t, "form top", float64(bounds.Top), tc.bounds[3], 0.5)
		})
	}
}

func TestWithFormPathsRepeatedCallsAddForms(t *testing.T) {
	rect := func(x, y float64) testpdf.Path {
		return testpdf.Path{
			Ops:     []testpdf.PathOp{{Op: "re", Args: []float64{x, y, 10, 10}}},
			Fill:    true,
			FillRGB: [3]float64{0, 0, 0},
		}
	}
	pdf := testpdf.Build(2,
		testpdf.WithPages(nil, nil),
		testpdf.WithFormPaths(1, [6]float64{1, 0, 0, 1, 10, 10}, rect(0, 0)),
		testpdf.WithFormPaths(1, [6]float64{1, 0, 0, 1, 100, 100}, rect(5, 5)),
	)
	instance, doc := openPDF(t, pdf)
	if got := len(pageObjects(t, instance, doc, 0)); got != 2 {
		t.Fatalf("page 1 has %d objects, want 2 forms", got)
	}
	if got := len(pageObjects(t, instance, doc, 1)); got != 0 {
		t.Fatalf("page 2 has %d objects, want 0", got)
	}

	forms := pageObjects(t, instance, doc, 0)
	wantBounds := [][4]float64{
		{10, 10, 20, 20},
		{105, 105, 115, 115},
	}
	for i, form := range forms {
		if got := objectType(t, instance, form); got != enums.FPDF_PAGEOBJ_FORM {
			t.Fatalf("object %d type = %v, want form", i, got)
		}
		bounds := objectBounds(t, instance, form)
		approx(t, "form left", float64(bounds.Left), wantBounds[i][0], 0.5)
		approx(t, "form bottom", float64(bounds.Bottom), wantBounds[i][1], 0.5)
		approx(t, "form right", float64(bounds.Right), wantBounds[i][2], 0.5)
		approx(t, "form top", float64(bounds.Top), wantBounds[i][3], 0.5)
	}
}

func TestWithFormPathsOutOfRangePagesIgnored(t *testing.T) {
	path := testpdf.Path{
		Ops:     []testpdf.PathOp{{Op: "re", Args: []float64{0, 0, 10, 10}}},
		Fill:    true,
		FillRGB: [3]float64{0, 0, 0},
	}
	base := testpdf.Build(1, testpdf.WithPages(nil))
	withIgnored := testpdf.Build(1,
		testpdf.WithPages(nil),
		testpdf.WithFormPaths(0, [6]float64{1, 0, 0, 1, 0, 0}, path),
		testpdf.WithFormPaths(2, [6]float64{1, 0, 0, 1, 0, 0}, path),
	)
	if !bytes.Equal(base, withIgnored) {
		t.Error("out-of-range forms changed the output PDF")
	}
}

func TestVectorFigureFixtureComposesPathsAndLabels(t *testing.T) {
	pdf := testpdf.Build(1,
		testpdf.WithPages([]testpdf.Line{
			{Text: "The pipeline has two stages.", Size: 12, X: 72, Y: 760},
			{Text: "Input", Size: 8, X: 108, Y: 542},
			{Text: "Output", Size: 8, X: 304, Y: 542},
			{Text: "Figure 1.1 Pipeline overview.", Size: 9, X: 90, Y: 480},
		}),
		testpdf.WithPaths(1,
			roundedRectPath(90, 520, 100, 50, 8),
			roundedRectPath(290, 520, 100, 50, 8),
			testpdf.Path{
				Ops: []testpdf.PathOp{
					{Op: "m", Args: []float64{200, 545}},
					{Op: "l", Args: []float64{280, 545}},
				},
				Stroke:    true,
				StrokeRGB: [3]float64{0, 0, 0},
				LineWidth: 1,
			},
			testpdf.Path{
				Ops: []testpdf.PathOp{
					{Op: "m", Args: []float64{292, 545}},
					{Op: "l", Args: []float64{278, 552}},
					{Op: "l", Args: []float64{278, 538}},
					{Op: "h"},
				},
				Fill:    true,
				FillRGB: [3]float64{0, 0, 0},
			},
		),
	)

	if !bytes.Contains(pdf, []byte("c\n")) {
		t.Error("content stream is missing the rounded-corner curves")
	}
	instance, doc := openPDF(t, pdf)
	objects := pageObjects(t, instance, doc, 0)
	paths, texts := 0, 0
	for _, obj := range objects {
		switch objectType(t, instance, obj) {
		case enums.FPDF_PAGEOBJ_PATH:
			paths++
		case enums.FPDF_PAGEOBJ_TEXT:
			texts++
		}
	}
	if paths != 4 || texts != 4 {
		t.Errorf("page has %d paths and %d text objects, want 4 and 4", paths, texts)
	}
	text := pageText(t, instance, doc, 0)
	for _, want := range []string{"Input", "Output", "Figure 1.1 Pipeline overview."} {
		if !strings.Contains(text, want) {
			t.Errorf("extracted text %q is missing %q", text, want)
		}
	}
}

func TestSidebarBoxFixture(t *testing.T) {
	pdf := testpdf.Build(1,
		testpdf.WithPages([]testpdf.Line{
			{Text: "First body line.", Size: 12, X: 86, Y: 740},
			{Text: "Second body line.", Size: 12, X: 86, Y: 722},
			{Text: "Third body line.", Size: 12, X: 86, Y: 704},
			{Text: "Fourth body line.", Size: 12, X: 86, Y: 686},
		}),
		testpdf.WithPaths(1, testpdf.Path{
			Ops:     []testpdf.PathOp{{Op: "re", Args: []float64{72, 670, 240, 92}}},
			Fill:    true,
			FillRGB: [3]float64{0.95, 0.95, 0.95},
		}),
	)
	instance, doc := openPDF(t, pdf)
	paths := 0
	for _, obj := range pageObjects(t, instance, doc, 0) {
		if objectType(t, instance, obj) == enums.FPDF_PAGEOBJ_PATH {
			paths++
			bounds := objectBounds(t, instance, obj)
			approx(t, "sidebar left", float64(bounds.Left), 72, 0.5)
			approx(t, "sidebar bottom", float64(bounds.Bottom), 670, 0.5)
			approx(t, "sidebar right", float64(bounds.Right), 312, 0.5)
			approx(t, "sidebar top", float64(bounds.Top), 762, 0.5)
		}
	}
	if paths != 1 {
		t.Fatalf("page has %d paths, want 1 sidebar box", paths)
	}
	text := pageText(t, instance, doc, 0)
	for _, want := range []string{"First body line.", "Second body line.", "Third body line.", "Fourth body line."} {
		if !strings.Contains(text, want) {
			t.Errorf("extracted text %q is missing %q", text, want)
		}
	}
}

func TestListingTitleBarFixture(t *testing.T) {
	pdf := testpdf.Build(1,
		testpdf.WithPages([]testpdf.Line{
			{Text: "listing.py", Size: 9, X: 76, Y: 704},
			{Text: "x = 1", Size: 9, X: 76, Y: 684, Font: "mono"},
		}),
		testpdf.WithPaths(1, testpdf.Path{
			Ops:     []testpdf.PathOp{{Op: "re", Args: []float64{72, 700, 372, 14}}},
			Fill:    true,
			FillRGB: [3]float64{0.2, 0.2, 0.2},
		}),
	)
	instance, doc := openPDF(t, pdf)
	paths := 0
	for _, obj := range pageObjects(t, instance, doc, 0) {
		if objectType(t, instance, obj) == enums.FPDF_PAGEOBJ_PATH {
			paths++
			bounds := objectBounds(t, instance, obj)
			approx(t, "title bar left", float64(bounds.Left), 72, 0.5)
			approx(t, "title bar bottom", float64(bounds.Bottom), 700, 0.5)
			approx(t, "title bar right", float64(bounds.Right), 444, 0.5)
			approx(t, "title bar top", float64(bounds.Top), 714, 0.5)
		}
	}
	if paths != 1 {
		t.Fatalf("page has %d paths, want 1 title bar", paths)
	}
	if text := pageText(t, instance, doc, 0); !strings.Contains(text, "listing.py") {
		t.Errorf("extracted text %q is missing the listing title", text)
	}
}

func TestTiledNegativeDImages(t *testing.T) {
	spec := testpdf.FlateImage([]byte{255, 0, 0, 0, 255, 0, 0, 0, 255, 255, 255, 0}, 2, 2)
	pdf := testpdf.Build(1,
		testpdf.WithPages(nil),
		testpdf.WithImageAt(1, spec, [6]float64{100, 0, 0, -60, 50, 700}),
		testpdf.WithImageAt(1, spec, [6]float64{80, 0, 0, -50, 160, 700}),
		testpdf.WithImageAt(1, spec, [6]float64{120, 0, 0, -80, 250, 700}),
	)
	instance, doc := openPDF(t, pdf)
	objects := pageObjects(t, instance, doc, 0)
	if len(objects) != 3 {
		t.Fatalf("page has %d objects, want 3 tiled images", len(objects))
	}
	cases := []struct {
		matrix [6]float64
		bounds [4]float64
	}{
		{matrix: [6]float64{100, 0, 0, -60, 50, 700}, bounds: [4]float64{50, 640, 150, 700}},
		{matrix: [6]float64{80, 0, 0, -50, 160, 700}, bounds: [4]float64{160, 650, 240, 700}},
		{matrix: [6]float64{120, 0, 0, -80, 250, 700}, bounds: [4]float64{250, 620, 370, 700}},
	}
	for i, tc := range cases {
		if got := objectType(t, instance, objects[i]); got != enums.FPDF_PAGEOBJ_IMAGE {
			t.Errorf("object %d type = %v, want image", i, got)
		}
		gotMatrix := objectMatrix(t, instance, objects[i])
		for j, want := range tc.matrix {
			approx(t, "tile matrix component", gotMatrix[j], want, 0.01)
		}
		bounds := objectBounds(t, instance, objects[i])
		approx(t, "tile left", float64(bounds.Left), tc.bounds[0], 0.5)
		approx(t, "tile bottom", float64(bounds.Bottom), tc.bounds[1], 0.5)
		approx(t, "tile right", float64(bounds.Right), tc.bounds[2], 0.5)
		approx(t, "tile top", float64(bounds.Top), tc.bounds[3], 0.5)
	}
}

func TestOffPageImage(t *testing.T) {
	spec := testpdf.FlateImage([]byte{255, 0, 0, 0, 255, 0, 0, 0, 255, 255, 255, 0}, 2, 2)
	pdf := testpdf.Build(1,
		testpdf.WithPages(nil),
		testpdf.WithImageAt(1, spec, [6]float64{120, 0, 0, -100, 700, 400}),
	)
	instance, doc := openPDF(t, pdf)
	objects := pageObjects(t, instance, doc, 0)
	if len(objects) != 1 {
		t.Fatalf("page has %d objects, want 1 off-page image", len(objects))
	}
	if got := objectType(t, instance, objects[0]); got != enums.FPDF_PAGEOBJ_IMAGE {
		t.Fatalf("object type = %v, want image", got)
	}
	bounds := objectBounds(t, instance, objects[0])
	approx(t, "off-page left", float64(bounds.Left), 700, 0.5)
	approx(t, "off-page bottom", float64(bounds.Bottom), 300, 0.5)
	approx(t, "off-page right", float64(bounds.Right), 820, 0.5)
	approx(t, "off-page top", float64(bounds.Top), 400, 0.5)
}

func TestWithPathsDrawsOnRequestedPage(t *testing.T) {
	pdf := testpdf.Build(2,
		testpdf.WithPages(nil, nil),
		testpdf.WithPaths(2,
			testpdf.Path{
				Ops:     []testpdf.PathOp{{Op: "re", Args: []float64{50, 60, 100, 40}}},
				Fill:    true,
				FillRGB: [3]float64{0.8, 0.1, 0.1},
			},
			testpdf.Path{
				Ops: []testpdf.PathOp{
					{Op: "m", Args: []float64{40, 300}},
					{Op: "l", Args: []float64{140, 300}},
				},
				Stroke:    true,
				StrokeRGB: [3]float64{0.1, 0.2, 0.8},
				LineWidth: 2,
			},
			testpdf.Path{
				Ops: []testpdf.PathOp{
					{Op: "m", Args: []float64{300, 100}},
					{Op: "c", Args: []float64{350, 200, 400, 200, 450, 100}},
				},
				Stroke:    true,
				StrokeRGB: [3]float64{0, 0, 0},
				LineWidth: 1,
			},
			testpdf.Path{
				Ops: []testpdf.PathOp{
					{Op: "m", Args: []float64{200, 400}},
					{Op: "l", Args: []float64{260, 400}},
					{Op: "l", Args: []float64{260, 460}},
					{Op: "l", Args: []float64{200, 460}},
					{Op: "h"},
				},
				Fill:      true,
				Stroke:    true,
				FillRGB:   [3]float64{1, 0, 0},
				StrokeRGB: [3]float64{0, 0, 1},
				LineWidth: 3,
			},
		),
	)

	if !bytes.Contains(pdf, []byte("\nh\nB\n")) {
		t.Error("content stream is missing the closepath and fill+stroke operators")
	}

	instance, doc := openPDF(t, pdf)
	if got := len(pageObjects(t, instance, doc, 0)); got != 0 {
		t.Errorf("page 1 has %d objects, want 0", got)
	}

	objects := pageObjects(t, instance, doc, 1)
	if len(objects) != 4 {
		t.Fatalf("page 2 has %d objects, want 4", len(objects))
	}
	for i, obj := range objects {
		if got := objectType(t, instance, obj); got != enums.FPDF_PAGEOBJ_PATH {
			t.Errorf("object %d type = %v, want path", i, got)
		}
	}

	rect := objectBounds(t, instance, objects[0])
	approx(t, "rect left", float64(rect.Left), 50, 0.5)
	approx(t, "rect bottom", float64(rect.Bottom), 60, 0.5)
	approx(t, "rect right", float64(rect.Right), 150, 0.5)
	approx(t, "rect top", float64(rect.Top), 100, 0.5)

	// PDFium expands a stroked path's bounds by its line width, so allow the
	// 2-point stroke on each side of the segment's geometry.
	line := objectBounds(t, instance, objects[1])
	approx(t, "line left", float64(line.Left), 40, 2.5)
	approx(t, "line bottom", float64(line.Bottom), 300, 2.5)
	approx(t, "line right", float64(line.Right), 140, 2.5)
	approx(t, "line top", float64(line.Top), 300, 2.5)

	// PDFium's curve bounds include the control points, so the reported top is
	// the control-point y of 200 rather than the tight Bezier top of 175.
	curve := objectBounds(t, instance, objects[2])
	approx(t, "curve left", float64(curve.Left), 300, 2)
	approx(t, "curve bottom", float64(curve.Bottom), 100, 2)
	approx(t, "curve right", float64(curve.Right), 450, 2)
	approx(t, "curve top", float64(curve.Top), 200, 1)

	closed := objectBounds(t, instance, objects[3])
	approx(t, "closed path left", float64(closed.Left), 200, 4)
	approx(t, "closed path bottom", float64(closed.Bottom), 400, 4)
	approx(t, "closed path right", float64(closed.Right), 260, 4)
	approx(t, "closed path top", float64(closed.Top), 460, 4)

	gradient := fillColor(t, instance, objects[3])
	if gradient[0] != 255 || gradient[1] != 0 || gradient[2] != 0 {
		t.Errorf("closed path fill = %v, want red", gradient)
	}
	stroke := strokeColor(t, instance, objects[3])
	if stroke[0] != 0 || stroke[1] != 0 || stroke[2] != 255 {
		t.Errorf("closed path stroke = %v, want blue", stroke)
	}
	approx(t, "closed path line width", strokeWidth(t, instance, objects[3]), 3, 0.01)
}

func TestDefaultPageSeparatesPathsFromText(t *testing.T) {
	pdf := testpdf.Build(1, testpdf.WithPaths(1, testpdf.Path{
		Ops:     []testpdf.PathOp{{Op: "re", Args: []float64{50, 60, 100, 40}}},
		Fill:    true,
		FillRGB: [3]float64{0.8, 0.1, 0.1},
	}))

	if bytes.Contains(pdf, []byte("ETq")) {
		t.Fatal("content stream joins the default text end to the path start")
	}
	if !bytes.Contains(pdf, []byte("Tj ET\nq\n")) {
		t.Error("content stream does not separate the default text from the path")
	}

	instance, doc := openPDF(t, pdf)
	objects := pageObjects(t, instance, doc, 0)
	if len(objects) != 2 {
		t.Fatalf("page has %d objects, want text and path", len(objects))
	}
	var paths []references.FPDF_PAGEOBJECT
	for _, obj := range objects {
		if objectType(t, instance, obj) == enums.FPDF_PAGEOBJ_PATH {
			paths = append(paths, obj)
		}
	}
	if len(paths) != 1 {
		t.Fatalf("page has %d path objects, want 1", len(paths))
	}
	bounds := objectBounds(t, instance, paths[0])
	approx(t, "path left", float64(bounds.Left), 50, 0.5)
	approx(t, "path bottom", float64(bounds.Bottom), 60, 0.5)
	approx(t, "path right", float64(bounds.Right), 150, 0.5)
	approx(t, "path top", float64(bounds.Top), 100, 0.5)
}

func TestDefaultPageSeparatesRulesFromText(t *testing.T) {
	pdf := testpdf.Build(1, testpdf.WithRules(testpdf.LineRule{X0: 45, Y0: 680, X1: 549, Y1: 680}))

	if bytes.Contains(pdf, []byte("ET45.00")) {
		t.Fatal("content stream joins the default text end to the rule start")
	}
	if !bytes.Contains(pdf, []byte("Tj ET\n45.00 680.00 m 549.00 680.00 l S\n")) {
		t.Error("content stream does not separate the default text from the rule")
	}
}

func TestNonFiniteNumbersBecomeZero(t *testing.T) {
	pdf := testpdf.Build(1,
		testpdf.WithPages(nil),
		testpdf.WithPaths(1, testpdf.Path{
			Ops: []testpdf.PathOp{
				{Op: "m", Args: []float64{math.NaN(), math.Inf(1)}},
				{Op: "l", Args: []float64{math.Inf(-1), 100}},
			},
			Fill:      true,
			FillRGB:   [3]float64{math.NaN(), math.Inf(1), math.Inf(-1)},
			LineWidth: math.Inf(1),
		}),
		testpdf.WithImageAt(1,
			testpdf.JPEGImage([]byte("x"), 1, 1),
			[6]float64{math.NaN(), 0, 0, 50, 100, 300},
		),
		testpdf.WithFormPaths(1, [6]float64{1, 0, 0, 1, 0, 0}, testpdf.Path{
			Ops:       []testpdf.PathOp{{Op: "re", Args: []float64{10, 20, 30, 40}}},
			Stroke:    true,
			StrokeRGB: [3]float64{0, 0, 0},
			LineWidth: math.NaN(),
		}),
	)

	for _, bad := range []string{"NaN", "+Inf", "-Inf"} {
		if bytes.Contains(pdf, []byte(bad)) {
			t.Errorf("PDF contains invalid numeric token %q", bad)
		}
	}
	for _, want := range []string{"0 w\n", "0 0 0 rg\n", "0 0 m\n0 100 l\n", "0 0 0 50 100 300 cm", "/BBox [9 19 41 61] "} {
		if !bytes.Contains(pdf, []byte(want)) {
			t.Errorf("content stream is missing %q", want)
		}
	}
}

func TestOutOfRangeImagesAreIgnored(t *testing.T) {
	base := testpdf.Build(1, testpdf.WithPages(nil))
	withIgnored := testpdf.Build(1,
		testpdf.WithPages(nil),
		testpdf.WithImageAt(0, testpdf.FlateImage([]byte{1, 2, 3, 4, 5, 6}, 2, 1), [6]float64{10, 0, 0, 10, 0, 0}),
		testpdf.WithImageAt(2, testpdf.FlateImage([]byte{1, 2, 3, 4, 5, 6}, 2, 1), [6]float64{10, 0, 0, 10, 0, 0}),
		testpdf.WithFormImage(5, testpdf.FlateImage([]byte{1, 2, 3, 4, 5, 6}, 2, 1), [6]float64{10, 0, 0, 10, 0, 0}),
	)
	if !bytes.Equal(base, withIgnored) {
		t.Error("out-of-range images changed the output PDF")
	}
}

func TestWithImageAtPlacesImagesOnRequestedPages(t *testing.T) {
	jpegData := makeJPEG(t)
	pdf := testpdf.Build(3,
		testpdf.WithPages(nil, nil, nil),
		testpdf.WithImageAt(1,
			testpdf.FlateImage([]byte{255, 0, 0, 0, 255, 0, 0, 0, 255, 255, 255, 0}, 2, 2),
			[6]float64{60, 0, 0, 40, 100, 500},
		),
		testpdf.WithImageAt(1,
			testpdf.JPEGImage(jpegData, 2, 2),
			[6]float64{50, 0, 0, -50, 200, 400},
		),
		testpdf.WithImageAt(2,
			testpdf.FlateImage([]byte{255, 0, 0, 0, 255, 0, 0, 0, 255, 255, 255, 0}, 2, 2),
			[6]float64{0, 30, -30, 0, 200, 300},
		),
		testpdf.WithImageAt(3,
			testpdf.IndexedImage([]byte{0, 1, 1, 0}, [][3]byte{{10, 20, 30}, {40, 50, 60}}, 2, 2),
			[6]float64{30, 0, 0, 30, 150, 250},
		),
	)

	instance, doc := openPDF(t, pdf)

	page1 := pageObjects(t, instance, doc, 0)
	if len(page1) != 2 {
		t.Fatalf("page 1 has %d objects, want 2 images", len(page1))
	}
	for i, obj := range page1 {
		if got := objectType(t, instance, obj); got != enums.FPDF_PAGEOBJ_IMAGE {
			t.Errorf("page 1 object %d type = %v, want image", i, got)
		}
	}

	meta, err := instance.FPDFImageObj_GetImageMetadata(&requests.FPDFImageObj_GetImageMetadata{
		ImageObject: page1[0],
		Page:        pageAt(doc, 0),
	})
	if err != nil {
		t.Fatalf("image metadata: %v", err)
	}
	if meta.ImageMetadata.Width != 2 || meta.ImageMetadata.Height != 2 {
		t.Errorf("page 1 image 0 pixel size = %dx%d, want 2x2",
			meta.ImageMetadata.Width, meta.ImageMetadata.Height)
	}

	upright := objectMatrix(t, instance, page1[0])
	for i, want := range [6]float64{60, 0, 0, 40, 100, 500} {
		approx(t, "upright matrix component", upright[i], want, 0.01)
	}

	flipped := objectMatrix(t, instance, page1[1])
	for i, want := range [6]float64{50, 0, 0, -50, 200, 400} {
		approx(t, "flipped matrix component", flipped[i], want, 0.01)
	}
	if flipped[3] >= 0 {
		t.Errorf("flipped image d = %v, want a negative value", flipped[3])
	}
	flippedBounds := objectBounds(t, instance, page1[1])
	approx(t, "flipped image left", float64(flippedBounds.Left), 200, 0.5)
	approx(t, "flipped image bottom", float64(flippedBounds.Bottom), 350, 0.5)
	approx(t, "flipped image right", float64(flippedBounds.Right), 250, 0.5)
	approx(t, "flipped image top", float64(flippedBounds.Top), 400, 0.5)

	page2 := pageObjects(t, instance, doc, 1)
	if len(page2) != 1 {
		t.Fatalf("page 2 has %d objects, want 1 rotated image", len(page2))
	}
	if got := objectType(t, instance, page2[0]); got != enums.FPDF_PAGEOBJ_IMAGE {
		t.Errorf("page 2 object type = %v, want image", got)
	}
	rotated := objectMatrix(t, instance, page2[0])
	for i, want := range [6]float64{0, 30, -30, 0, 200, 300} {
		approx(t, "rotated matrix component", rotated[i], want, 0.01)
	}
	rotatedBounds := objectBounds(t, instance, page2[0])
	approx(t, "rotated image left", float64(rotatedBounds.Left), 170, 0.5)
	approx(t, "rotated image bottom", float64(rotatedBounds.Bottom), 300, 0.5)
	approx(t, "rotated image right", float64(rotatedBounds.Right), 200, 0.5)
	approx(t, "rotated image top", float64(rotatedBounds.Top), 330, 0.5)

	page3 := pageObjects(t, instance, doc, 2)
	if len(page3) != 1 {
		t.Fatalf("page 3 has %d objects, want 1 image", len(page3))
	}
	if got := objectType(t, instance, page3[0]); got != enums.FPDF_PAGEOBJ_IMAGE {
		t.Errorf("page 3 object type = %v, want image", got)
	}
	page3Matrix := objectMatrix(t, instance, page3[0])
	for i, want := range [6]float64{30, 0, 0, 30, 150, 250} {
		approx(t, "page 3 matrix component", page3Matrix[i], want, 0.01)
	}
}

func TestImageSpecsAreReadableByPDFium(t *testing.T) {
	cases := []struct {
		name string
		spec testpdf.ImageSpec
	}{
		{name: "jpeg", spec: testpdf.JPEGImage(makeJPEG(t), 2, 2)},
		{name: "flate-rgb", spec: testpdf.FlateImage([]byte{255, 0, 0, 0, 255, 0, 0, 0, 255, 255, 255, 0}, 2, 2)},
		{name: "flate-gray", spec: testpdf.FlateGrayImage([]byte{0, 85, 170, 255}, 2, 2)},
		{name: "indexed", spec: testpdf.IndexedImage([]byte{0, 1, 1, 0}, [][3]byte{{10, 20, 30}, {40, 50, 60}}, 2, 2)},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pdf := testpdf.Build(1,
				testpdf.WithPages(nil),
				testpdf.WithImageAt(1, tc.spec, [6]float64{40, 0, 0, 40, 50, 400}),
			)
			instance, doc := openPDF(t, pdf)
			objects := pageObjects(t, instance, doc, 0)
			if len(objects) != 1 {
				t.Fatalf("objects = %d, want 1 image", len(objects))
			}
			if got := objectType(t, instance, objects[0]); got != enums.FPDF_PAGEOBJ_IMAGE {
				t.Fatalf("object type = %v, want image", got)
			}
			meta, err := instance.FPDFImageObj_GetImageMetadata(&requests.FPDFImageObj_GetImageMetadata{
				ImageObject: objects[0],
				Page:        pageAt(doc, 0),
			})
			if err != nil {
				t.Fatalf("image metadata: %v", err)
			}
			if meta.ImageMetadata.Width != 2 || meta.ImageMetadata.Height != 2 {
				t.Errorf("pixel size = %dx%d, want 2x2",
					meta.ImageMetadata.Width, meta.ImageMetadata.Height)
			}
		})
	}
}

func TestWithFormImageWrapsImageInFormXObject(t *testing.T) {
	pdf := testpdf.Build(1,
		testpdf.WithPages(nil),
		testpdf.WithFormImage(1,
			testpdf.FlateImage([]byte{255, 0, 0, 0, 255, 0, 0, 0, 255, 255, 255, 0}, 2, 2),
			[6]float64{80, 0, 0, 60, 100, 300},
		),
		testpdf.WithFormImage(1,
			testpdf.IndexedImage([]byte{0, 1, 1, 0}, [][3]byte{{10, 20, 30}, {40, 50, 60}}, 2, 2),
			[6]float64{50, 0, 0, 40, 250, 100},
		),
	)
	// PDFium reports a form's bounds from its matrix whatever the /BBox says,
	// so the unit-square clip is pinned on the dictionary itself.
	if !bytes.Contains(pdf, []byte("/Subtype /Form /FormType 1 /BBox [0 0 1 1] /Resources")) {
		t.Fatal("form XObject does not declare the unit-square /BBox")
	}
	instance, doc := openPDF(t, pdf)

	objects := pageObjects(t, instance, doc, 0)
	if len(objects) != 2 {
		t.Fatalf("page 1 has %d objects, want 2 forms", len(objects))
	}

	cases := []struct {
		name   string
		matrix [6]float64
		bounds [4]float64 // left, bottom, right, top
	}{
		{
			name:   "flate",
			matrix: [6]float64{80, 0, 0, 60, 100, 300},
			bounds: [4]float64{100, 300, 180, 360},
		},
		{
			name:   "indexed",
			matrix: [6]float64{50, 0, 0, 40, 250, 100},
			bounds: [4]float64{250, 100, 300, 140},
		},
	}

	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			form := objects[i]
			if got := objectType(t, instance, form); got != enums.FPDF_PAGEOBJ_FORM {
				t.Fatalf("page object type = %v, want form", got)
			}

			count, err := instance.FPDFFormObj_CountObjects(&requests.FPDFFormObj_CountObjects{PageObject: form})
			if err != nil {
				t.Fatalf("form object count: %v", err)
			}
			if count.Count != 1 {
				t.Fatalf("form has %d objects, want 1", count.Count)
			}

			child, err := instance.FPDFFormObj_GetObject(&requests.FPDFFormObj_GetObject{PageObject: form, Index: 0})
			if err != nil {
				t.Fatalf("form child: %v", err)
			}
			if got := objectType(t, instance, child.PageObject); got != enums.FPDF_PAGEOBJ_IMAGE {
				t.Errorf("form child type = %v, want image", got)
			}

			formMatrix := objectMatrix(t, instance, form)
			for j, want := range tc.matrix {
				approx(t, "form matrix component", formMatrix[j], want, 0.01)
			}
			bounds := objectBounds(t, instance, form)
			approx(t, "form left", float64(bounds.Left), tc.bounds[0], 0.5)
			approx(t, "form bottom", float64(bounds.Bottom), tc.bounds[1], 0.5)
			approx(t, "form right", float64(bounds.Right), tc.bounds[2], 0.5)
			approx(t, "form top", float64(bounds.Top), tc.bounds[3], 0.5)
		})
	}
}

func TestWithLinksAnnotatesPages(t *testing.T) {
	pdf := testpdf.Build(2,
		testpdf.WithPages(
			[]testpdf.Line{
				{Text: "Go to chapter two", Size: 12, X: 72, Y: 700},
				{Text: "Visit example", Size: 12, X: 72, Y: 670},
			},
			[]testpdf.Line{
				{Text: "Target page", Size: 12, X: 72, Y: 700},
			},
		),
		testpdf.WithLinks(
			testpdf.Link{Page: 1, X0: 60, Y0: 690, X1: 260, Y1: 720, TargetPage: 2, TargetY: 650},
			testpdf.Link{Page: 1, X0: 60, Y0: 660, X1: 260, Y1: 690, URI: "https://example.com/read"},
		),
	)

	for _, want := range []string{
		"/Subtype /Link",
		"/Border [0 0 0]",
		"/Dest [7 0 R /XYZ 0 650 0]",
		"/A << /S /URI /URI (https://example.com/read) >>",
	} {
		if !bytes.Contains(pdf, []byte(want)) {
			t.Errorf("PDF is missing %q", want)
		}
	}

	doc := extractDocument(t, pdf)
	got := make(map[string]string)
	for _, b := range doc.Blocks {
		for _, s := range b.Spans {
			if s.Href != "" {
				got[s.Href] += s.Text
			}
		}
	}
	want := map[string]string{
		"#page-2":                  "Go to chapter two",
		"https://example.com/read": "Visit example",
	}
	for href, text := range want {
		if got[href] != text {
			t.Errorf("span with href %q = %q, want %q (all spans: %+v)", href, got[href], text, got)
		}
	}
}

func TestWithLinksEscapesURIAndIgnoresInvalid(t *testing.T) {
	base := testpdf.Build(1, testpdf.WithPages(nil))
	withIgnored := testpdf.Build(1,
		testpdf.WithPages(nil),
		testpdf.WithLinks(
			testpdf.Link{Page: 0, TargetPage: 1, URI: "https://ignored.example"},
			testpdf.Link{Page: 2, TargetPage: 1, URI: "https://ignored.example"},
			testpdf.Link{Page: 1, TargetPage: 4, URI: "https://ignored.example"},
		),
	)
	if !bytes.Equal(base, withIgnored) {
		t.Error("invalid links changed the output PDF")
	}

	pdf := testpdf.Build(1,
		testpdf.WithPages(nil),
		testpdf.WithLinks(testpdf.Link{Page: 1, X0: 10, Y0: 20, X1: 30, Y1: 40, URI: `https://example.com/a(b)\c`}),
	)
	if !bytes.Contains(pdf, []byte(`/URI (https://example.com/a\(b\)\\c)`)) {
		t.Error("URI is not escaped inside the PDF string")
	}
	doc := extractDocument(t, pdf)
	if len(doc.Links) != 1 || doc.Links[0].Href != `https://example.com/a(b)\c` {
		t.Errorf("extracted links = %+v, want the original URI", doc.Links)
	}
}

func TestBoldAndSymbolFonts(t *testing.T) {
	t.Run("bold", func(t *testing.T) {
		pdf := testpdf.Build(1, testpdf.WithPages([]testpdf.Line{
			{Text: "Strong text", Size: 12, X: 72, Y: 700, Font: "bold"},
		}))
		if !bytes.Contains(pdf, []byte("/BaseFont /Helvetica-Bold")) {
			t.Fatal("PDF is missing the Helvetica-Bold font")
		}
		instance, rawDoc := openPDF(t, pdf)
		names := fontNames(structuredChars(t, instance, rawDoc, 0))
		if !hasFont("Helvetica-Bold", names) {
			t.Errorf("fonts = %v, want Helvetica-Bold", names)
		}
		doc := extractDocument(t, pdf)
		if got := doc.Text(); !strings.Contains(got, "Strong text") {
			t.Errorf("extracted text = %q, want it to contain the bold line", got)
		}
	})

	t.Run("symbol", func(t *testing.T) {
		pdf := testpdf.Build(1, testpdf.WithPages([]testpdf.Line{
			{Text: "aw", Size: 12, X: 72, Y: 700, Font: "symbol"},
		}))
		if !bytes.Contains(pdf, []byte("/BaseFont /Symbol")) {
			t.Fatal("PDF is missing the Symbol font")
		}
		instance, rawDoc := openPDF(t, pdf)
		if got := pageText(t, instance, rawDoc, 0); got != "αω" {
			t.Errorf("PDFium page text = %q, want %q", got, "αω")
		}
		doc := extractDocument(t, pdf)
		if got := doc.Text(); !strings.Contains(got, "αω") {
			t.Errorf("extracted text = %q, want it to contain %q", got, "αω")
		}
	})
}

// TestExistingOptionOutputBytesUnchanged pins the exact bytes of every
// pre-existing option. Later tasks rely on testpdf being deterministic, and
// the claims in the package docs are about the file as a whole, not just its
// rendered text.
func TestExistingOptionOutputBytesUnchanged(t *testing.T) {
	cases := []struct {
		name string
		pdf  []byte
		want string
	}{
		{
			name: "default1",
			pdf:  testpdf.Build(1),
			want: "289f8b7795df917dcdb2100c092416c47a2ebdf66adc34994e00903de5f02edc",
		},
		{
			name: "default3",
			pdf:  testpdf.Build(3),
			want: "525a3c11db12cdfba8297acea9937bfe3d384e5a8e437b6c187c269631458d07",
		},
		{
			name: "mediabox2",
			pdf: testpdf.Build(2, testpdf.WithMediaBox(func(page int) string {
				return "[0 0 612 792]"
			})),
			want: "25848f76ebb839d2ba7bca6315670e941fc9ce843704ff82ae59a429399826c8",
		},
		{
			name: "lines1",
			pdf: testpdf.Build(1, testpdf.WithLines(
				testpdf.Line{Text: "Chapter One", Size: 24, X: 72, Y: 700},
				testpdf.Line{Text: "Body (text).", Size: 10, X: 72, Y: 660},
			)),
			want: "2638cbccf871737cd87626f5fef8b66cafce37ddbe8c16fd5392edef0d4f3a4c",
		},
		{
			name: "pages2",
			pdf: testpdf.Build(2, testpdf.WithPages(
				[]testpdf.Line{{Text: "First", Size: 12, X: 72, Y: 700}},
				[]testpdf.Line{{Text: "Second", Size: 12, X: 72, Y: 700}},
			)),
			want: "57212363f953107922d206f54260dda7541b356a6323edd5c570ac9d3bb91567",
		},
		{
			name: "rules1",
			pdf: testpdf.Build(1,
				testpdf.WithPages([]testpdf.Line{{Text: "Table", Size: 12, X: 72, Y: 700}}),
				testpdf.WithRules(
					testpdf.LineRule{X0: 45, Y0: 680, X1: 549, Y1: 680},
					testpdf.LineRule{X0: 45, Y0: 600, X1: 549, Y1: 600},
				),
			),
			want: "9ac98a0fad9ddee870ccb0f90bdfebfe747d817da68da7b9c12f824e4a2134e1",
		},
		{
			name: "outline2",
			pdf: testpdf.Build(2, testpdf.WithOutline(
				testpdf.Bookmark{Title: "Chapter One", Page: 1},
				testpdf.Bookmark{Title: "Chapter Two", Page: 2, Y: 400},
			)),
			want: "cd32cdc3ab79cb285b73d9470c9d641f0c58ec42bfb110fdb669675509da0d5f",
		},
		{
			name: "image1",
			pdf:  testpdf.Build(1, testpdf.WithImage([]byte("jpegdata"), 2, 3, 10, 20)),
			want: "d828e88fc337326521a18e3fe3bdbc340522d33d35a4515bca3a9fb17b6ea3c1",
		},
		{
			name: "flate1",
			pdf:  testpdf.Build(1, testpdf.WithFlateImage([]byte{1, 2, 3, 4, 5, 6}, 2, 1, 10, 20)),
			want: "d65f7df44353eaca154711dc6047ee944d22ce28281b8d8e75ae71e67183ad08",
		},
		{
			name: "indexed1",
			pdf: testpdf.Build(1, testpdf.WithIndexedImage(
				[]byte{0, 1, 1, 0},
				[][3]byte{{10, 20, 30}, {40, 50, 60}},
				2, 2, 30, 40,
			)),
			want: "1d74c0deb126e31f48f3cee2bf871c3992f01a65e07ac3ca09528002142305e3",
		},
		{
			name: "combined2",
			pdf: testpdf.Build(2,
				testpdf.WithLines(testpdf.Line{Text: "One", Size: 12, X: 72, Y: 700}),
				testpdf.WithRules(testpdf.LineRule{X0: 0, Y0: 0, X1: 100, Y1: 100}),
				testpdf.WithImage([]byte("jpegdata"), 2, 2, 10, 20),
				testpdf.WithOutline(testpdf.Bookmark{Title: "One", Page: 1}),
			),
			want: "45c753dfeb9b9ee0947ce38356d478a561f7eaa201de0ee565537f13f712795e",
		},
		{
			name: "mono1",
			pdf: testpdf.Build(1, testpdf.WithLines(
				testpdf.Line{Text: "if x := 1 {}", Size: 12, X: 72, Y: 700, Font: "mono"},
			)),
			want: "8dd0062338d40c6d024895da9e8cee9247bb84082e1e5bc7dae4452e10b68445",
		},
		{
			name: "paths1",
			pdf: testpdf.Build(2,
				testpdf.WithPages(nil, nil),
				testpdf.WithPaths(2,
					testpdf.Path{
						Ops:     []testpdf.PathOp{{Op: "re", Args: []float64{50, 60, 100, 40}}},
						Fill:    true,
						FillRGB: [3]float64{0.8, 0.1, 0.1},
					},
					testpdf.Path{
						Ops:       []testpdf.PathOp{{Op: "m", Args: []float64{40, 300}}, {Op: "l", Args: []float64{140, 300}}},
						Stroke:    true,
						StrokeRGB: [3]float64{0.1, 0.2, 0.8},
						LineWidth: 2,
					},
					testpdf.Path{
						Ops:       []testpdf.PathOp{{Op: "m", Args: []float64{300, 100}}, {Op: "c", Args: []float64{350, 200, 400, 200, 450, 100}}},
						Stroke:    true,
						StrokeRGB: [3]float64{0, 0, 0},
						LineWidth: 1,
					},
				),
			),
			want: "54ecd87c5415566dbaa11ea242cddd14d70c830aaebbae244a7131db30fb5693",
		},
		{
			name: "imageAt1",
			pdf: testpdf.Build(2,
				testpdf.WithPages(nil, nil),
				testpdf.WithImageAt(1,
					testpdf.FlateImage([]byte{255, 0, 0, 0, 255, 0, 0, 0, 255, 255, 255, 0}, 2, 2),
					[6]float64{60, 0, 0, 40, 100, 500},
				),
				testpdf.WithImageAt(1,
					testpdf.IndexedImage([]byte{0, 1, 1, 0}, [][3]byte{{10, 20, 30}, {40, 50, 60}}, 2, 2),
					[6]float64{50, 0, 0, -50, 200, 400},
				),
			),
			want: "cbc0620b9f00155bdd7f2dca2c70ede6c9d1a9cf3cdc9395033dea26fea1af17",
		},
		{
			name: "formImage1",
			pdf: testpdf.Build(1,
				testpdf.WithPages(nil),
				testpdf.WithFormImage(1,
					testpdf.FlateImage([]byte{255, 0, 0, 0, 255, 0, 0, 0, 255, 255, 255, 0}, 2, 2),
					[6]float64{80, 0, 0, 60, 100, 300},
				),
				testpdf.WithFormImage(1,
					testpdf.IndexedImage([]byte{0, 1, 1, 0}, [][3]byte{{10, 20, 30}, {40, 50, 60}}, 2, 2),
					[6]float64{50, 0, 0, 40, 250, 100},
				),
			),
			want: "910c1286a27b2072cfa514d59956694c2fe4cff841c3854acaed13001a38cb86",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sum := sha256.Sum256(tc.pdf)
			if got := hex.EncodeToString(sum[:]); got != tc.want {
				t.Errorf("sha256 = %s, want %s", got, tc.want)
			}
		})
	}
}
