// Package equations finds display equations on pages and turns them into
// rasterised equation blocks.
package equations

import (
	"math"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/extract"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/figures"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

// equationDPI is the resolution display equations are rasterised at: twice
// the base figure DPI so subscripts and superscripts stay legible.
const equationDPI = 288

const (
	// Equation thresholds, measured on llm.pdf (body font 6.733 pt).
	edgeTopFraction      = 0.06
	edgeBottomFraction   = 0.10
	bodyFontTolerance    = 0.15
	clusterGapBodies     = 2.5
	minPaths             = 3
	minCurvedFraction    = 0.5
	maxHeightBodies      = 4.5
	maxWidthColumnFactor = 0.85
	minArea              = 150.0
	maxArea              = 12000.0
	textIntersectPad     = 2.0
	figureOverlapSlack   = 2.0
	regionPad            = 3.0
	equationConfidence   = 0.85
	darkInkMaxChannel    = 80
	ruleMaxHeight        = 1.5
	ruleMinWidth         = 20.0
)

// Region is one equation candidate on a page. Regions are ordered by page,
// then top-down.
type Region struct {
	Page int
	BBox idm.Rect
}

// Detect returns the display equation regions of doc, excluding figure regions.
func Detect(doc idm.Document, figs []figures.Region) []Region {
	if len(doc.Pages) == 0 {
		return nil
	}
	body := figures.BodyFontSize(doc.Blocks)
	if body <= 0 {
		return nil
	}

	boxes := make([]idm.Rect, len(doc.Pages))
	for i := range doc.Pages {
		boxes[i] = pageBox(doc.Pages[i])
	}
	blocksByPage := make([][]int, len(doc.Pages))
	for i, b := range doc.Blocks {
		if b.Page >= 1 && b.Page <= len(doc.Pages) {
			blocksByPage[b.Page-1] = append(blocksByPage[b.Page-1], i)
		}
	}
	graphicsByPage := make([][]idm.Graphic, len(doc.Pages))
	for _, g := range doc.Graphics {
		if g.Page >= 1 && g.Page <= len(doc.Pages) {
			graphicsByPage[g.Page-1] = append(graphicsByPage[g.Page-1], g)
		}
	}

	var regions []Region
	threshold := clusterGapBodies * body
	for pi := range doc.Pages {
		page := pi + 1
		box := boxes[pi]
		if !box.Valid() || box.Area() <= 0 || len(graphicsByPage[pi]) == 0 {
			continue
		}

		pageH := box.Height()
		topLimit := box.Y1 - edgeTopFraction*pageH
		bottomLimit := box.Y0 + edgeBottomFraction*pageH

		var textBlocks []idm.Block
		var proseBlocks []idm.Block
		colMin, colMax := math.Inf(1), math.Inf(-1)
		for _, bi := range blocksByPage[pi] {
			b := doc.Blocks[bi]
			if !isTextBlock(b) {
				continue
			}
			cy := (b.BBox.Y0 + b.BBox.Y1) / 2
			if cy > topLimit || cy < bottomLimit {
				// Running heads and folios are not marked yet at this stage.
				continue
			}
			textBlocks = append(textBlocks, b)
			if isBodySize(b, body) {
				proseBlocks = append(proseBlocks, b)
				if b.BBox.X0 < colMin {
					colMin = b.BBox.X0
				}
				if b.BBox.X1 > colMax {
					colMax = b.BBox.X1
				}
			}
		}
		colWidth := box.Width()
		if colMax > colMin {
			colWidth = colMax - colMin
		}

		var paths []idm.Graphic
		for _, g := range graphicsByPage[pi] {
			if !candidatePath(g, page, textBlocks, figs) {
				continue
			}
			paths = append(paths, g)
		}
		if len(paths) < minPaths {
			continue
		}

		for _, cluster := range clusterPaths(paths, threshold) {
			bbox := clusterBBox(cluster)
			if !acceptCluster(cluster, bbox, body, colWidth, textBlocks, proseBlocks) {
				continue
			}
			region := clampRect(expandRect(bbox, regionPad), box)
			if !region.Valid() || region.Width() <= 0 || region.Height() <= 0 {
				continue
			}
			regions = append(regions, Region{Page: page, BBox: region})
		}
	}

	sort.SliceStable(regions, func(i, j int) bool {
		if regions[i].Page != regions[j].Page {
			return regions[i].Page < regions[j].Page
		}
		if regions[i].BBox.Y1 != regions[j].BBox.Y1 {
			return regions[i].BBox.Y1 > regions[j].BBox.Y1
		}
		if regions[i].BBox.X0 != regions[j].BBox.X0 {
			return regions[i].BBox.X0 < regions[j].BBox.X0
		}
		return regions[i].BBox.Y0 > regions[j].BBox.Y0
	})
	return regions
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
	type addition struct {
		region Region
		image  *idm.Image
	}
	adds := make([]addition, 0, len(regions))
	for i, r := range regions {
		if i >= len(images) || images[i] == nil {
			continue
		}
		adds = append(adds, addition{region: r, image: images[i]})
	}
	if len(adds) == 0 {
		return doc
	}
	sort.SliceStable(adds, func(i, j int) bool {
		a, b := adds[i].region, adds[j].region
		if a.Page != b.Page {
			return a.Page < b.Page
		}
		if a.BBox.Y1 != b.BBox.Y1 {
			return a.BBox.Y1 > b.BBox.Y1
		}
		if a.BBox.X0 != b.BBox.X0 {
			return a.BBox.X0 < b.BBox.X0
		}
		return a.BBox.Y0 > b.BBox.Y0
	})

	blocks := append([]idm.Block(nil), doc.Blocks...)
	for _, a := range adds {
		r := a.region
		eq := idm.Block{
			Kind:       idm.KindEquation,
			Page:       r.Page,
			BBox:       r.BBox,
			Confidence: equationConfidence,
			Image:      a.image,
			Alt:        "Equation",
		}

		// Right after the last block of the same page whose BBox.Y0 is at or
		// above the region's top edge; the page's first block when none is.
		insertAfter := -1
		for i, b := range blocks {
			if b.Page == r.Page && b.BBox.Y0 >= r.BBox.Y1 {
				insertAfter = i
			}
		}
		if insertAfter >= 0 {
			pos := insertAfter + 1
			blocks = append(blocks, idm.Block{})
			copy(blocks[pos+1:], blocks[pos:])
			blocks[pos] = eq
			continue
		}

		pos := len(blocks)
		for i, b := range blocks {
			if b.Page >= r.Page {
				pos = i
				break
			}
		}
		blocks = append(blocks, idm.Block{})
		copy(blocks[pos+1:], blocks[pos:])
		blocks[pos] = eq
	}
	return doc.WithBlocks(blocks)
}

// pageBox returns the page's unrotated user-space box, falling back to
// [0,0,Width,Height] for hand-built documents with a zero Box.
func pageBox(p idm.Page) idm.Rect {
	if !p.Box.IsZero() {
		return p.Box
	}
	return idm.Rect{X0: 0, Y0: 0, X1: p.Width, Y1: p.Height}
}

func isTextBlock(b idm.Block) bool {
	if b.Mono || strings.TrimSpace(b.Text) == "" {
		return false
	}
	switch b.Kind {
	case idm.KindFigure, idm.KindTable, idm.KindEquation, idm.KindCode,
		idm.KindTOCEntry, idm.KindIndexEntry, idm.KindHeader, idm.KindFooter:
		return false
	}
	return b.BBox.Valid()
}

func isBodySize(b idm.Block, body float64) bool {
	fs := b.FontSize
	return fs >= body*(1-bodyFontTolerance) && fs <= body*(1+bodyFontTolerance)
}

func candidatePath(g idm.Graphic, page int, textBlocks []idm.Block, figs []figures.Region) bool {
	if g.Kind != idm.GraphicPath || g.InForm || !g.Filled {
		return false
	}
	if g.Fill[0] > darkInkMaxChannel || g.Fill[1] > darkInkMaxChannel || g.Fill[2] > darkInkMaxChannel {
		return false
	}
	if !g.BBox.Valid() || g.BBox.Width() <= 0 || g.BBox.Height() <= 0 {
		return false
	}
	if g.BBox.Height() <= ruleMaxHeight && g.BBox.Width() > ruleMinWidth {
		return false
	}
	if !outsideFigures(g.BBox, page, figs) {
		return false
	}
	for _, b := range textBlocks {
		if g.BBox.Intersects(b.BBox) {
			return false
		}
	}
	return true
}

func outsideFigures(r idm.Rect, page int, figs []figures.Region) bool {
	for _, f := range figs {
		if f.Page != page {
			continue
		}
		// Overlap up to figureOverlapSlack at the region border is tolerated;
		// anything reaching deeper into the figure belongs to it.
		inset := idm.Rect{
			X0: f.BBox.X0 + figureOverlapSlack,
			Y0: f.BBox.Y0 + figureOverlapSlack,
			X1: f.BBox.X1 - figureOverlapSlack,
			Y1: f.BBox.Y1 - figureOverlapSlack,
		}
		if inset.Valid() && r.Intersects(inset) {
			return false
		}
	}
	return true
}

// clusterPaths unions candidate paths whose bounding-box gap is at most
// threshold both horizontally and vertically (transitively).
func clusterPaths(paths []idm.Graphic, threshold float64) [][]idm.Graphic {
	n := len(paths)
	if n == 0 {
		return nil
	}
	order := make([]int, n)
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool {
		return paths[order[i]].BBox.X0 < paths[order[j]].BBox.X0
	})

	parent := make([]int, n)
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(x int) int {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	union := func(a, b int) {
		ra, rb := find(a), find(b)
		if ra != rb {
			parent[rb] = ra
		}
	}

	for ii := 0; ii < n; ii++ {
		i := order[ii]
		ri := paths[i].BBox
		for jj := ii + 1; jj < n; jj++ {
			j := order[jj]
			rj := paths[j].BBox
			if rj.X0-ri.X1 > threshold {
				break
			}
			if gapX(ri, rj) <= threshold && gapY(ri, rj) <= threshold {
				union(i, j)
			}
		}
	}

	byRoot := make(map[int][]idm.Graphic)
	var roots []int
	for i := range paths {
		root := find(i)
		if _, ok := byRoot[root]; !ok {
			roots = append(roots, root)
		}
		byRoot[root] = append(byRoot[root], paths[i])
	}
	out := make([][]idm.Graphic, 0, len(roots))
	for _, root := range roots {
		out = append(out, byRoot[root])
	}
	return out
}

func acceptCluster(cluster []idm.Graphic, bbox idm.Rect, body, colWidth float64, textBlocks, proseBlocks []idm.Block) bool {
	if len(cluster) < minPaths {
		return false
	}
	curved := 0
	for _, g := range cluster {
		if g.Curved {
			curved++
		}
	}
	if float64(curved) < minCurvedFraction*float64(len(cluster)) {
		return false
	}
	w, h := bbox.Width(), bbox.Height()
	if h > maxHeightBodies*body {
		return false
	}
	if colWidth <= 0 || w > maxWidthColumnFactor*colWidth {
		return false
	}
	area := bbox.Area()
	if area < minArea || area > maxArea {
		return false
	}

	grown := expandRect(bbox, textIntersectPad)
	for _, b := range textBlocks {
		if grown.Intersects(b.BBox) {
			return false
		}
	}

	var prev, next *idm.Block
	prevGap, nextGap := math.Inf(1), math.Inf(1)
	for i := range proseBlocks {
		b := &proseBlocks[i]
		if b.BBox.Y0 >= bbox.Y1 {
			if gap := b.BBox.Y0 - bbox.Y1; gap < prevGap {
				prev, prevGap = b, gap
			}
		}
		if b.BBox.Y1 <= bbox.Y0 {
			if gap := bbox.Y0 - b.BBox.Y1; gap < nextGap {
				next, nextGap = b, gap
			}
		}
	}
	if prev != nil && leadInEnds(prev.Text) {
		return true
	}
	if next != nil && startsLowercase(next.Text) {
		return true
	}
	return false
}

func leadInEnds(text string) bool {
	t := strings.TrimSpace(text)
	if strings.HasSuffix(t, ":") {
		return true
	}
	fields := strings.Fields(t)
	if len(fields) == 0 {
		return false
	}
	word := strings.ToLower(strings.TrimRight(fields[len(fields)-1], ".,;:!?\"'”’)]}"))
	switch word {
	case "is", "as", "by", "becomes", "follows", "following", "defined", "approximation", "given":
		return true
	}
	return false
}

func startsLowercase(text string) bool {
	t := strings.TrimSpace(text)
	if t == "" {
		return false
	}
	r, _ := utf8.DecodeRuneInString(t)
	return unicode.IsLower(r)
}

func clusterBBox(cluster []idm.Graphic) idm.Rect {
	r := cluster[0].BBox
	for _, g := range cluster[1:] {
		r = unionRect(r, g.BBox)
	}
	return r
}

func expandRect(r idm.Rect, d float64) idm.Rect {
	return idm.Rect{X0: r.X0 - d, Y0: r.Y0 - d, X1: r.X1 + d, Y1: r.Y1 + d}
}

func unionRect(a, b idm.Rect) idm.Rect {
	return idm.Rect{
		X0: math.Min(a.X0, b.X0),
		Y0: math.Min(a.Y0, b.Y0),
		X1: math.Max(a.X1, b.X1),
		Y1: math.Max(a.Y1, b.Y1),
	}
}

func clampRect(r, box idm.Rect) idm.Rect {
	return idm.Rect{
		X0: math.Max(r.X0, box.X0),
		Y0: math.Max(r.Y0, box.Y0),
		X1: math.Min(r.X1, box.X1),
		Y1: math.Min(r.Y1, box.Y1),
	}
}

func gapX(a, b idm.Rect) float64 {
	if a.X1 < b.X0 {
		return b.X0 - a.X1
	}
	if b.X1 < a.X0 {
		return a.X0 - b.X1
	}
	return 0
}

func gapY(a, b idm.Rect) float64 {
	if a.Y1 < b.Y0 {
		return b.Y0 - a.Y1
	}
	if b.Y1 < a.Y0 {
		return a.Y0 - b.Y1
	}
	return 0
}
