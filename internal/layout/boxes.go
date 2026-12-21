package layout

import (
	"math"
	"sort"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

// PaleBoxes returns the pale filled rectangles on each page (keyed by 1-based
// page number), deduplicated and ordered top-down.
//
// A box qualifies when it is an uncurved filled path with at most five
// segments whose fill is pale (every channel ≥ 200 but not all ≥ 250), whose
// width is between 0.45 and 0.95 of the page width and whose height is at
// least 25 pt. Near-white full-slide backgrounds and large colored figure
// panels are excluded by those bounds.
func PaleBoxes(doc idm.Document) map[int][]idm.Rect {
	out := make(map[int][]idm.Rect)
	for _, g := range doc.Graphics {
		if g.Kind != idm.GraphicPath || !g.Filled || g.Curved || g.Segments > 5 {
			continue
		}
		if g.Fill[0] < 200 || g.Fill[1] < 200 || g.Fill[2] < 200 {
			continue
		}
		if g.Fill[0] >= 250 && g.Fill[1] >= 250 && g.Fill[2] >= 250 {
			continue
		}
		if g.Page < 1 || g.Page > len(doc.Pages) {
			continue
		}
		if !g.BBox.Valid() {
			continue
		}
		pageWidth := doc.Pages[g.Page-1].Width
		if pageWidth <= 0 {
			continue
		}
		w, h := g.BBox.Width(), g.BBox.Height()
		if w < 0.45*pageWidth || w > 0.95*pageWidth || h < 25 {
			continue
		}
		if containsRect(out[g.Page], g.BBox) {
			continue
		}
		out[g.Page] = append(out[g.Page], g.BBox)
	}
	for page := range out {
		rects := out[page]
		sort.SliceStable(rects, func(i, j int) bool {
			if rects[i].Y1 != rects[j].Y1 {
				return rects[i].Y1 > rects[j].Y1
			}
			if rects[i].X0 != rects[j].X0 {
				return rects[i].X0 < rects[j].X0
			}
			return rects[i].Y0 > rects[j].Y0
		})
		out[page] = rects
	}
	return out
}

// containsRect reports whether rects already holds r within ±1 pt on every
// coordinate.
func containsRect(rects []idm.Rect, r idm.Rect) bool {
	for _, other := range rects {
		if math.Abs(other.X0-r.X0) <= 1 && math.Abs(other.Y0-r.Y0) <= 1 &&
			math.Abs(other.X1-r.X1) <= 1 && math.Abs(other.Y1-r.Y1) <= 1 {
			return true
		}
	}
	return false
}
