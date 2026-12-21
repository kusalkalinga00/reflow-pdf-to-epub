package extract

import (
	"math"

	"github.com/klippa-app/go-pdfium/enums"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

// maxFormDepth caps how deep FORM XObject nesting is followed. Real producers
// nest a form or two at most; the cap keeps a malformed or cyclic tree from
// recursing without bound.
const maxFormDepth = 4

// matrix is a PDF affine transform laid out as a matrix operator [a b c d e f]:
// x' = a*x + c*y + e and y' = b*x + d*y + f.
type matrix [6]float64

var identityMatrix = matrix{1, 0, 0, 1, 0, 0}

func (m matrix) apply(x, y float64) (float64, float64) {
	return m[0]*x + m[2]*y + m[4], m[1]*x + m[3]*y + m[5]
}

// compose returns the transform that applies child first and then m, which is
// how a form object's matrix relates a nested child to the page.
func (m matrix) compose(child matrix) matrix {
	return matrix{
		m[0]*child[0] + m[2]*child[1],
		m[1]*child[0] + m[3]*child[1],
		m[0]*child[2] + m[2]*child[3],
		m[1]*child[2] + m[3]*child[3],
		m[0]*child[4] + m[2]*child[5] + m[4],
		m[1]*child[4] + m[3]*child[5] + m[5],
	}
}

// transformRect maps the four corners of r through m and returns their
// axis-aligned bounding box. Corners rather than opposite points are used
// because rotation and flips can swap which corner is the minimum.
func transformRect(m matrix, r idm.Rect) idm.Rect {
	x0, y0 := m.apply(r.X0, r.Y0)
	x1, y1 := m.apply(r.X1, r.Y0)
	x2, y2 := m.apply(r.X1, r.Y1)
	x3, y3 := m.apply(r.X0, r.Y1)
	return idm.Rect{
		X0: math.Min(math.Min(x0, x1), math.Min(x2, x3)),
		Y0: math.Min(math.Min(y0, y1), math.Min(y2, y3)),
		X1: math.Max(math.Max(x0, x1), math.Max(x2, x3)),
		Y1: math.Max(math.Max(y0, y1), math.Max(y2, y3)),
	}
}

// objectMatrix returns the object's placement matrix. The call is an
// experimental PDFium API and fails on plain builds; callers must treat a
// false result as "matrix unknown" rather than as the identity.
func (e *PDFium) objectMatrix(obj references.FPDF_PAGEOBJECT) (matrix, bool) {
	resp, err := e.instance.FPDFPageObj_GetMatrix(&requests.FPDFPageObj_GetMatrix{PageObject: obj})
	if err != nil {
		return matrix{}, false
	}
	m := matrix{
		float64(resp.Matrix.A), float64(resp.Matrix.B),
		float64(resp.Matrix.C), float64(resp.Matrix.D),
		float64(resp.Matrix.E), float64(resp.Matrix.F),
	}
	for _, v := range m {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return matrix{}, false
		}
	}
	return m, true
}

// pageGraphics returns the drawn paths and images of one page in page user
// space, in walk order.
//
// Top-level bounds are already in page space. A Form XObject's children,
// however, report bounds in that form's own coordinate space, so each FORM
// object's matrix is composed down the tree and child bounds are transformed
// before taking their axis-aligned box. Without the experimental matrix API
// the form's children cannot be placed reliably and are skipped; the page's
// top-level objects are still collected.
func (e *PDFium) pageGraphics(page requests.Page, pageNumber int, pageBox idm.Rect) []idm.Graphic {
	count, err := e.instance.FPDFPage_CountObjects(&requests.FPDFPage_CountObjects{Page: page})
	if err != nil {
		return nil
	}

	var out []idm.Graphic
	for i := 0; i < count.Count; i++ {
		obj, err := e.instance.FPDFPage_GetObject(&requests.FPDFPage_GetObject{Page: page, Index: i})
		if err != nil {
			continue
		}
		out = e.addGraphicObject(page, pageNumber, pageBox, obj.PageObject, identityMatrix, 0, false, out)
	}
	return out
}

// addGraphicObject inspects one page object, appending a Graphic for paths and
// images and descending into forms. formDepth counts how many FORM levels
// enclose the object; top-level page objects sit at zero.
func (e *PDFium) addGraphicObject(
	page requests.Page,
	pageNumber int,
	pageBox idm.Rect,
	obj references.FPDF_PAGEOBJECT,
	parent matrix,
	formDepth int,
	inForm bool,
	out []idm.Graphic,
) []idm.Graphic {
	kind, err := e.instance.FPDFPageObj_GetType(&requests.FPDFPageObj_GetType{PageObject: obj})
	if err != nil {
		return out
	}

	switch kind.Type {
	case enums.FPDF_PAGEOBJ_PATH:
		if g, ok := e.pathGraphic(pageNumber, obj, parent, inForm); ok && keepGraphic(g, pageBox) {
			out = append(out, g)
		}
	case enums.FPDF_PAGEOBJ_IMAGE:
		if g, ok := e.imageGraphic(page, pageNumber, obj, parent, inForm); ok && keepGraphic(g, pageBox) {
			out = append(out, g)
		}
	case enums.FPDF_PAGEOBJ_FORM:
		if formDepth >= maxFormDepth {
			return out
		}
		placement, ok := e.objectMatrix(obj)
		if !ok {
			return out
		}
		children, err := e.instance.FPDFFormObj_CountObjects(&requests.FPDFFormObj_CountObjects{PageObject: obj})
		if err != nil {
			return out
		}
		composed := parent.compose(placement)
		for i := 0; i < children.Count; i++ {
			child, err := e.instance.FPDFFormObj_GetObject(&requests.FPDFFormObj_GetObject{
				PageObject: obj,
				Index:      uint64(i),
			})
			if err != nil {
				continue
			}
			out = e.addGraphicObject(page, pageNumber, pageBox, child.PageObject, composed, formDepth+1, true, out)
		}
	}
	return out
}

func (e *PDFium) pathGraphic(pageNumber int, obj references.FPDF_PAGEOBJECT, m matrix, inForm bool) (idm.Graphic, bool) {
	bounds, err := e.instance.FPDFPageObj_GetBounds(&requests.FPDFPageObj_GetBounds{PageObject: obj})
	if err != nil {
		return idm.Graphic{}, false
	}
	box := transformRect(m, idm.Rect{
		X0: float64(bounds.Left), Y0: float64(bounds.Bottom),
		X1: float64(bounds.Right), Y1: float64(bounds.Top),
	})
	if !box.Valid() {
		return idm.Graphic{}, false
	}

	g := idm.Graphic{
		Page:   pageNumber,
		Kind:   idm.GraphicPath,
		BBox:   box,
		InForm: inForm,
	}

	if count, err := e.instance.FPDFPath_CountSegments(&requests.FPDFPath_CountSegments{PageObject: obj}); err == nil {
		g.Segments = count.Count
		// Curved only needs one Bezier segment, so the loop stops at the first.
		for s := 0; s < count.Count; s++ {
			segment, err := e.instance.FPDFPath_GetPathSegment(&requests.FPDFPath_GetPathSegment{PageObject: obj, Index: s})
			if err != nil {
				continue
			}
			segmentType, err := e.instance.FPDFPathSegment_GetType(&requests.FPDFPathSegment_GetType{PathSegment: segment.PathSegment})
			if err != nil {
				continue
			}
			if segmentType.Type == enums.FPDF_SEGMENT_BEZIERTO {
				g.Curved = true
				break
			}
		}
	}

	if mode, err := e.instance.FPDFPath_GetDrawMode(&requests.FPDFPath_GetDrawMode{PageObject: obj}); err == nil {
		g.Filled = mode.FillMode != enums.FPDF_FILLMODE_NONE
		g.Stroked = mode.Stroke
	}
	if fill, err := e.instance.FPDFPageObj_GetFillColor(&requests.FPDFPageObj_GetFillColor{PageObject: obj}); err == nil {
		g.Fill = rgb(fill.FillColor.R, fill.FillColor.G, fill.FillColor.B)
	}
	if stroke, err := e.instance.FPDFPageObj_GetStrokeColor(&requests.FPDFPageObj_GetStrokeColor{PageObject: obj}); err == nil {
		g.Stroke = rgb(stroke.StrokeColor.R, stroke.StrokeColor.G, stroke.StrokeColor.B)
	}
	if width, err := e.instance.FPDFPageObj_GetStrokeWidth(&requests.FPDFPageObj_GetStrokeWidth{PageObject: obj}); err == nil {
		g.StrokeWidth = float64(width.StrokeWidth)
	}

	return g, true
}

func (e *PDFium) imageGraphic(page requests.Page, pageNumber int, obj references.FPDF_PAGEOBJECT, m matrix, inForm bool) (idm.Graphic, bool) {
	bounds, err := e.instance.FPDFPageObj_GetBounds(&requests.FPDFPageObj_GetBounds{PageObject: obj})
	if err != nil {
		return idm.Graphic{}, false
	}
	box := transformRect(m, idm.Rect{
		X0: float64(bounds.Left), Y0: float64(bounds.Bottom),
		X1: float64(bounds.Right), Y1: float64(bounds.Top),
	})
	if !box.Valid() {
		return idm.Graphic{}, false
	}

	g := idm.Graphic{
		Page:   pageNumber,
		Kind:   idm.GraphicImage,
		BBox:   box,
		InForm: inForm,
	}
	// The metadata call reports pixel dimensions for every image, including
	// small icons that images() later refuses to embed as blocks.
	if meta, err := e.instance.FPDFImageObj_GetImageMetadata(&requests.FPDFImageObj_GetImageMetadata{
		ImageObject: obj,
		Page:        page,
	}); err == nil {
		g.PixelWidth = int(meta.ImageMetadata.Width)
		g.PixelHeight = int(meta.ImageMetadata.Height)
	}
	return g, true
}

// keepGraphic applies the geometry filters shared by Graphics: an object has
// to lie mostly on the page, and a full-page frame or white background is
// page furniture rather than drawn artwork.
func keepGraphic(g idm.Graphic, pageBox idm.Rect) bool {
	// Without a usable page box there is nothing to measure against, so keep
	// the object rather than silently erasing the page.
	if !hasPageBox(pageBox) {
		return true
	}
	if overlapFraction(g.BBox, pageBox) < 0.5 {
		return false
	}
	if g.Kind != idm.GraphicPath {
		return true
	}
	pageArea := pageBox.Area()
	if g.BBox.Area() >= 0.9*pageArea {
		return false
	}
	if whiteFill(g) && intersectionArea(g.BBox, pageBox) >= 0.75*pageArea {
		return false
	}
	return true
}

// hasPageBox reports whether a page box is usable for geometry filters. A
// zero box is allowed for hand-built documents, so callers fall back to
// keeping everything rather than dropping all objects.
func hasPageBox(box idm.Rect) bool {
	return box.Valid() && box.Area() > 0
}

// whiteFill mirrors figures.WhiteFill. Extraction stays below figures in the
// package graph, so the rule is duplicated here rather than imported.
func whiteFill(g idm.Graphic) bool {
	return g.Filled && g.Fill[0] >= 250 && g.Fill[1] >= 250 && g.Fill[2] >= 250
}

// overlapFraction returns the share of box's area that lies inside page. A
// zero-area box (a degenerate line) counts as fully inside when its corners
// are within the page.
func overlapFraction(box, page idm.Rect) float64 {
	area := box.Area()
	if area <= 0 {
		if box.X0 >= page.X0 && box.X1 <= page.X1 && box.Y0 >= page.Y0 && box.Y1 <= page.Y1 {
			return 1
		}
		return 0
	}
	return intersectionArea(box, page) / area
}

func intersectionArea(a, b idm.Rect) float64 {
	w := math.Min(a.X1, b.X1) - math.Max(a.X0, b.X0)
	h := math.Min(a.Y1, b.Y1) - math.Max(a.Y0, b.Y0)
	if w <= 0 || h <= 0 {
		return 0
	}
	return w * h
}

func rgb(r, g, b uint) [3]uint8 {
	return [3]uint8{clampChannel(r), clampChannel(g), clampChannel(b)}
}

func clampChannel(v uint) uint8 {
	if v > 255 {
		return 255
	}
	return uint8(v)
}

// uprightMatrix reports whether a top-level image with this matrix can reuse
// its encoded bytes as-is: positive scales with no rotation or shear.
func uprightMatrix(m matrix, known bool) bool {
	return known && m[0] > 0 && m[3] > 0 && m[1] == 0 && m[2] == 0
}
