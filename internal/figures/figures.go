// Package figures finds figure regions on pages and turns them into figure
// blocks.
//
// It sits between normalization and layout. Detect reads the normalized
// document before layout reorders or merges lines and returns disjoint regions
// of drawn graphics, caption lines, label lines and existing image blocks.
// Apply then consumes one rendered image per region from extract.RenderRegions
// and replaces the region's text and image tiles with a single KindFigure
// block. Keeping detection pure and separate from rendering lets the detector
// be tested on hand-built documents without PDFium.
package figures

import (
	"math"
	"sort"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

// Region is one figure candidate on a page. All block indexes refer to
// doc.Blocks after normalize.Apply and before layout.Apply.
type Region struct {
	Page        int      // 1-based
	BBox        idm.Rect // padded, clamped to Page.Box (Cover: Page.Box)
	Caption     []int    // doc.Blocks indexes of caption lines, top to bottom
	Labels      []int    // doc.Blocks indexes of text lines inside the figure (dropped)
	Images      []int    // doc.Blocks indexes of KindFigure image blocks inside (incl. PassThrough)
	PassThrough int      // doc.Blocks index of the one image block shown as-is; -1 = rasterize
	Raster      bool     // raster-dominant (image area >= 0.4 region area): JPEG
	Cover       bool     // whole-page cover
}

// BodyFontSize returns the character-weighted median font size of non-mono
// paragraph lines. Weighting by character count answers what size the body text
// is set in and is stable on short documents, where a plain median over blocks
// is pulled around by headings. Blocks with no text or no font size are
// ignored. A document with no qualifying text returns 0.
func BodyFontSize(blocks []idm.Block) float64 {
	chars := make(map[float64]int, 8)
	total := 0

	for _, b := range blocks {
		if b.Kind != idm.KindParagraph || b.Mono ||
			b.FontSize <= 0 || math.IsNaN(b.FontSize) || math.IsInf(b.FontSize, 0) {
			continue
		}
		n := len([]rune(b.Text))
		if n == 0 {
			continue
		}
		chars[b.FontSize] += n
		total += n
	}
	if total == 0 {
		return 0
	}

	sizes := make([]float64, 0, len(chars))
	for size := range chars {
		sizes = append(sizes, size)
	}
	sort.Float64s(sizes)

	seen := 0
	for i, size := range sizes {
		seen += chars[size]
		if seen*2 > total {
			return size
		}
		if seen*2 == total {
			if i+1 < len(sizes) {
				return (size + sizes[i+1]) / 2
			}
			return size
		}
	}
	return sizes[len(sizes)-1]
}

// RuleLike reports whether g is a thin horizontal or vertical path, the shape
// of a table rule, underline or frame line rather than a drawn figure.
func RuleLike(g idm.Graphic) bool {
	if g.Kind != idm.GraphicPath {
		return false
	}
	w, h := g.BBox.Width(), g.BBox.Height()
	return (w >= 20 && h <= 2) || (h >= 20 && w <= 2)
}

// WhiteFill reports whether g is a filled path painted (near) white, which is
// paper-coloured background covering rather than visible artwork.
func WhiteFill(g idm.Graphic) bool {
	return g.Filled &&
		g.Fill[0] >= 250 && g.Fill[1] >= 250 && g.Fill[2] >= 250
}
