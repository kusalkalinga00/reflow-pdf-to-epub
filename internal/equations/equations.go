// Package equations finds display equations on pages and turns them into
// rasterised equation blocks.
package equations

import (
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/extract"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/figures"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

// equationDPI is the resolution display equations are rasterised at: twice
// the base figure DPI so subscripts and superscripts stay legible.
const equationDPI = 288

// Region is one equation candidate on a page. Regions are ordered by page,
// then top-down.
type Region struct {
	Page int
	BBox idm.Rect
}

// Detect returns the display equation regions of doc, excluding figure regions.
func Detect(doc idm.Document, figs []figures.Region) []Region {
	return nil
}

// Requests turns equation regions into one render request each: PNG at 288 DPI
// over the region's bbox.
func Requests(regions []Region) []extract.RegionRequest {
	reqs := make([]extract.RegionRequest, len(regions))
	for i, r := range regions {
		reqs[i] = extract.RegionRequest{
			Page: r.Page,
			BBox: r.BBox,
			JPEG: false,
			DPI:  equationDPI,
		}
	}
	return reqs
}

// Apply inserts the rendered equation regions into doc as KindEquation blocks.
func Apply(doc idm.Document, regions []Region, images []*idm.Image) idm.Document {
	return doc
}
