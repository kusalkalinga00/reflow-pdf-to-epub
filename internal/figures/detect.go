package figures

import (
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

// Detector thresholds. The measurements behind them come from llm.pdf (370
// pages, body font 6.733 pt) and the private corpus (Invoice 2, CV, slides).
const (
	// Captions on llm.pdf measure 5.3-6.47 pt against body 6.733 pt; the two
	// largest captions sit at 0.96x body (pages 80/81), so 0.97 admits them
	// while still rejecting body-size prose mentions of "Figure 3.7 shows".
	captionMaxFontRatio = 0.97
	// A caption sits below its figure: measured caption-to-cluster gaps on
	// llm.pdf range up to 71 pt (median 33.7 pt for the captions missed by the
	// old 3x threshold); 11x body = 74 pt anchors every real caption.
	captionAboveGapBodies = 11.0
	// Caption bands and leftover fragments reach 11x body vertically; side
	// captions also gather all clusters left of the caption in this band.
	captionBandPadBodies = 11.0
	// Right-side captions (p34/p280) start 13-20 pt right of the figure; allow
	// the cluster edge to reach 4 pt past the caption's left edge.
	captionRightEdgeSlack = 4.0
	// Right-side captions vertically overlap their figure; allow 2x body of
	// vertical separation for a caption set just above or below the band.
	captionSideGapBodies = 2.0
	captionColumnX0Tol   = 4.0
	captionColumnOverlap = 0.5
	// Real captions mix sizes by up to 1.2 pt (p51/p81/p83/p87 on llm.pdf);
	// a continuation also never exceeds body size.
	captionFontTol              = 1.2
	captionContinuationMaxRatio = 1.0
	// Line pitch on llm.pdf is ~1.2x font size; 2.2x admits larger leading
	// while stopping before the next paragraph.
	captionLineGapFactor = 2.2

	// Graphics closer than max(6, body) pt merge into one cluster; p25 labels
	// and p27 callout arrows sit within this distance of the figure body.
	clusterMinPad = 6.0
	// Ignore sub-4 pt² specks (bullets, stray glyphs); thin rules are kept as
	// connectors even when their bbox area is small.
	minGraphicArea = 4.0
	// A RuleLike path joins a cluster only when within 4 pt of a drawn
	// element; table rules and underlines stay out of figure clusters.
	ruleConnectorGap = 4.0
	// Frame/background paths covering >= 90% of the page are not artwork;
	// mirrors the extraction drop rule in M2-C5.
	framePageAreaFraction = 0.9
	// Crops pad path bounds by this much plus half the stroke width so stroke
	// edges and arrowheads are not clipped at the region border. The half
	// stroke term is capped: slide producers store huge unscaled stroke
	// widths (hundreds of pt) under a form matrix, which must not balloon
	// the crop or swallow surrounding slide text. Maximum crop slack is
	// 1.5 + 6.0 = 7.5 pt.
	pathStrokeSlack   = 1.5
	pathStrokeHalfCap = 6.0

	// Region padding keeps italic labels from clipping at the crop edge:
	// max(2, 0.5x body) = 3.37 pt on llm.pdf.
	regionPadMin        = 2.0
	regionPadBodyFactor = 0.5
	// A text line belongs to a figure when at least 60% of its word centres
	// fall inside the padded region.
	labelWordCenterFraction = 0.6
	// Callout continuations: a bold multi-line annotation wraps within 1.6x
	// its line height at nearly the same size; the size tolerance is relative
	// for larger callouts (at least 0.6 pt, or 15% of the label size). Text
	// fragments on the same line to the right grow across a gap up to 1.5x
	// the line height.
	calloutGapFactor         = 1.6
	calloutFontSizeTol       = 0.6
	calloutFontSizeScale     = 0.15
	calloutSameLineGapFactor = 1.5
	// A text block straddling the final crop edge (intersecting the bbox or
	// within 2 pt of it) is also a label: otherwise it stays in body text and
	// gets clipped at the image edge.
	straddleGap = 2.0
	// Punctuation-only mono fragments (JSON braces beside labelled code) are
	// claimed when they sit within max(12, 2x body) pt of the region, overlap
	// mono labels vertically, and are not separated by a body boundary.
	punctuationMaxRunes    = 3
	punctuationMinReach    = 12.0
	punctuationReachBodies = 2.0
	// A body line is body-size text spanning at least 60% of the text
	// column. Bold callouts are narrow, so even body-size callouts qualify
	// as labels rather than prose.
	bodyLineFontRatio   = 0.95
	bodyLineWidthFactor = 0.6
	// Sparse pages estimate their text column from normal body lines instead
	// of narrow callouts: candidates below 35% of the page width fall back to
	// the document's typical body line or the page width less 72 pt margins.
	pageColumnMinFraction = 0.35
	pageFallbackMargin    = 72.0
	// A text block whose bbox is at least half inside a region's final crop is
	// already inside the rasterized figure; if it is not full body prose it is
	// an internal label rather than text that should appear twice.
	inCropMinInsideFraction = 0.5

	// Uncaptioned regions must be big enough to be a figure: real figures are
	// > 2,500 pt² while llm tensor cells and token boxes are smaller (the v3
	// threshold kills 42-67 fragment regions from review round 1). The upper
	// bound keeps whole-slide clusters as text (D5: > 0.6 page is rejected).
	uncaptionedMinArea        = 2500.0
	uncaptionedMaxPageFrac    = 0.6
	uncaptionedImageDominance = 0.4
	uncaptionedMinPathCount   = 3
	uncaptionedMaxMonoLines   = 4
	// D2 allows at most one body-size multi-word line; two reject the cluster.
	// Its body-size factor is 0.95x body (v3.1): p2's STAGE annotations are
	// 0.902x body and stay labels, while Devops card prose is >=1.02x body.
	uncaptionedMaxBodyLines   = 2
	uncaptionedBodyMinWords   = 5
	uncaptionedBodyFontFactor = 0.95
	// Nested rect paths collapse only for panels holding a >= 0.9x body,
	// >= 5-word line (text cards), not for nested diagram boxes.
	rectCollapseBodyFontFactor = 0.9
	// Tables carry >= 3 RuleLike rows/columns spanning half the cluster.
	tableRuleMinCount = 3
	tableRuleMinSpan  = 0.5
	// Chapter opener titles measure 28 pt vs 6.733 pt body (> 4x).
	chapterTitleFontFactor = 1.25

	// Raster regions (screenshots/photos) need image graphics covering at
	// least 40% of the region; Figure 1.2's three tiles exceed this, p25's
	// vector diagram does not.
	rasterImageAreaFraction = 0.4

	// Cover scan (D3): pages 1..3, graphics union >= 60% of the page box,
	// text coverage < 10% and < 400 non-figure runes. llm p1 is 1.00 / 0.026 /
	// 48 chars; Invoice p1 is 0.01 / 0.077 / 586, Invoice p2 0.00 / 0.021 /
	// 205, CV p1 0.229 / 1959, Devops p1 0.124 / 111, Harry p1 raw image 0.87.
	coverScanPages       = 3
	coverMinGraphicFrac  = 0.60
	coverMaxTextCoverage = 0.10
	coverMaxRunes        = 400
	coverRawImageMinFrac = 0.5
)

// pageBox returns the page's unrotated user-space box, falling back to
// [0,0,Width,Height] for hand-built documents with a zero Box.
func pageBox(p idm.Page) idm.Rect {
	if !p.Box.IsZero() {
		return p.Box
	}
	return idm.Rect{X0: 0, Y0: 0, X1: p.Width, Y1: p.Height}
}

// expandRect grows r by d on every side.
func expandRect(r idm.Rect, d float64) idm.Rect {
	return idm.Rect{X0: r.X0 - d, Y0: r.Y0 - d, X1: r.X1 + d, Y1: r.Y1 + d}
}

// intersectRect returns the overlap of a and b. ok is false when they are
// disjoint; zero-area contacts are reported as ok so zero-thickness rules
// still survive clipping.
func intersectRect(a, b idm.Rect) (idm.Rect, bool) {
	r := idm.Rect{
		X0: math.Max(a.X0, b.X0),
		Y0: math.Max(a.Y0, b.Y0),
		X1: math.Min(a.X1, b.X1),
		Y1: math.Min(a.Y1, b.Y1),
	}
	if r.X1 < r.X0 || r.Y1 < r.Y0 {
		return idm.Rect{}, false
	}
	return r, true
}

// unionRect returns the smallest rect containing both a and b.
func unionRect(a, b idm.Rect) idm.Rect {
	return idm.Rect{
		X0: math.Min(a.X0, b.X0),
		Y0: math.Min(a.Y0, b.Y0),
		X1: math.Max(a.X1, b.X1),
		Y1: math.Max(a.Y1, b.Y1),
	}
}

// gapX is the horizontal distance between a and b, or 0 when they overlap.
func gapX(a, b idm.Rect) float64 {
	if a.X1 < b.X0 {
		return b.X0 - a.X1
	}
	if b.X1 < a.X0 {
		return a.X0 - b.X1
	}
	return 0
}

// gapY is the vertical distance between a and b, or 0 when they overlap.
func gapY(a, b idm.Rect) float64 {
	if a.Y1 < b.Y0 {
		return b.Y0 - a.Y1
	}
	if b.Y1 < a.Y0 {
		return a.Y0 - b.Y1
	}
	return 0
}

// overlapX is the width of the shared horizontal band, or 0 when disjoint.
func overlapX(a, b idm.Rect) float64 {
	x := math.Min(a.X1, b.X1) - math.Max(a.X0, b.X0)
	if x <= 0 {
		return 0
	}
	return x
}

// overlapY is the height of the shared vertical band, or 0 when disjoint.
func overlapY(a, b idm.Rect) float64 {
	y := math.Min(a.Y1, b.Y1) - math.Max(a.Y0, b.Y0)
	if y <= 0 {
		return 0
	}
	return y
}

// rectCenter returns the centre point of r.
func rectCenter(r idm.Rect) (x, y float64) {
	return (r.X0 + r.X1) / 2, (r.Y0 + r.Y1) / 2
}

// pointInRect reports whether (x,y) lies inside or on the edge of r.
func pointInRect(r idm.Rect, x, y float64) bool {
	return x >= r.X0 && x <= r.X1 && y >= r.Y0 && y <= r.Y1
}

// unionAreaExact returns the area covered by the union of rects, counting
// overlaps once (not a bbox union and not a sum). Rects are expected to be
// clipped to the page box; degenerate rects contribute nothing.
func unionAreaExact(rects []idm.Rect) float64 {
	return unionAreaExactUpTo(rects, math.Inf(1))
}

// unionAreaExactAtLeast reports whether the exact union area reaches threshold,
// stopping the sweep as soon as enough strips are covered. Cover checks on
// dense first pages do not need the exact total once the 60% threshold is met.
func unionAreaExactAtLeast(rects []idm.Rect, threshold float64) bool {
	if threshold <= 0 {
		return true
	}
	return unionAreaExactUpTo(rects, threshold) >= threshold
}

func unionAreaExactUpTo(rects []idm.Rect, limit float64) float64 {
	if len(rects) == 0 {
		return 0
	}
	xs := make([]float64, 0, 2*len(rects))
	for _, r := range rects {
		if r.X1 <= r.X0 || r.Y1 <= r.Y0 {
			continue
		}
		xs = append(xs, r.X0, r.X1)
	}
	if len(xs) < 2 {
		return 0
	}
	sort.Float64s(xs)
	xs = uniqueFloats(xs)

	total := 0.0
	intervals := make([][2]float64, 0, len(rects))
	for i := 0; i+1 < len(xs); i++ {
		x0, x1 := xs[i], xs[i+1]
		if x1 <= x0 {
			continue
		}
		intervals = intervals[:0]
		for _, r := range rects {
			if r.X0 <= x0 && r.X1 >= x1 && r.Y1 > r.Y0 {
				intervals = append(intervals, [2]float64{r.Y0, r.Y1})
			}
		}
		if len(intervals) == 0 {
			continue
		}
		sort.Slice(intervals, func(a, b int) bool {
			if intervals[a][0] != intervals[b][0] {
				return intervals[a][0] < intervals[b][0]
			}
			return intervals[a][1] < intervals[b][1]
		})
		covered := 0.0
		curStart, curEnd := intervals[0][0], intervals[0][1]
		for _, iv := range intervals[1:] {
			if iv[0] > curEnd {
				covered += curEnd - curStart
				curStart, curEnd = iv[0], iv[1]
				continue
			}
			if iv[1] > curEnd {
				curEnd = iv[1]
			}
		}
		covered += curEnd - curStart
		total += (x1 - x0) * covered
		if total >= limit {
			return total
		}
	}
	return total
}

// uniqueFloats removes adjacent duplicates from a sorted slice.
func uniqueFloats(xs []float64) []float64 {
	if len(xs) == 0 {
		return xs
	}
	out := xs[:1]
	for _, x := range xs[1:] {
		if x != out[len(out)-1] {
			out = append(out, x)
		}
	}
	return out
}

// clusterElem is one graphic accepted into clustering, with its bbox clipped
// to the page box.
type clusterElem struct {
	g        idm.Graphic
	rect     idm.Rect
	cropRect idm.Rect
	rule     bool
}

// graphicCropBounds pads stroked/filled path bounds by half the stroke width
// plus 1.5 pt so the crop keeps stroke edges that PDFium's tight bounds can
// omit. Bare single-segment strokes rely on the region pad, and paths without
// a stroke width keep their geometry unchanged; image bounds are already
// their painted rectangle.
func graphicCropBounds(g idm.Graphic) idm.Rect {
	if g.Kind != idm.GraphicPath || g.StrokeWidth <= 0 {
		return g.BBox
	}
	if g.Stroked && !g.Filled && !g.Curved && g.Segments <= 2 {
		return g.BBox
	}
	half := 0.5 * g.StrokeWidth
	if math.IsNaN(half) || math.IsInf(half, 0) || half > pathStrokeHalfCap {
		half = pathStrokeHalfCap
	}
	slack := pathStrokeSlack + half
	return expandRect(g.BBox, slack)
}

// graphicCluster is a union of nearby drawn graphics on one page.
type graphicCluster struct {
	page       int
	bbox       idm.Rect
	cropBBox   idm.Rect
	elems      []clusterElem
	hasNonRule bool
	hasBBox    bool
	hasCrop    bool
	order      int // lowest document graphic index in the cluster
}

// buildClusters groups a page's visible graphics into clusters. Non-rule
// elements join when their bboxes are within max(6, body) pt on both axes;
// RuleLike paths only act as connectors within 4 pt of a non-rule element, so
// rule-only rows (table grids, underlines) never become clusters.
func buildClusters(graphics []idm.Graphic, page int, box idm.Rect, body float64) []graphicCluster {
	pageArea := box.Area()
	if pageArea <= 0 {
		return nil
	}

	var elems []clusterElem
	var tinies []clusterElem
	for _, g := range graphics {
		if WhiteFill(g) {
			continue
		}
		if g.Kind == idm.GraphicPath && g.BBox.Area() >= framePageAreaFraction*pageArea {
			continue
		}
		rule := RuleLike(g)
		tiny := g.Kind == idm.GraphicPath && !rule && g.BBox.Area() < minGraphicArea
		if !rule && !tiny && g.BBox.Area() < minGraphicArea {
			continue
		}
		rect, ok := intersectRect(g.BBox, box)
		if !ok {
			continue
		}
		if !rule && rect.Area() <= 0 {
			continue
		}
		cropRect, ok := intersectRect(graphicCropBounds(g), box)
		if !ok {
			cropRect = rect
		}
		elem := clusterElem{g: g, rect: rect, cropRect: cropRect, rule: rule}
		if tiny {
			// Arrowheads and small path tips do not seed or bridge clusters;
			// they are folded into the crop box of a nearby cluster below.
			tinies = append(tinies, elem)
			continue
		}
		elems = append(elems, elem)
	}
	if len(elems) == 0 {
		return nil
	}

	n := len(elems)
	parent := make([]int, n)
	for i := range parent {
		parent[i] = i
	}
	find := func(x int) int {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	union := func(a, b int) {
		ra, rb := find(a), find(b)
		if ra == rb {
			return
		}
		if ra < rb {
			parent[rb] = ra
		} else {
			parent[ra] = rb
		}
	}

	var nonRules []int
	for i, e := range elems {
		if !e.rule {
			nonRules = append(nonRules, i)
		}
	}
	pad := math.Max(clusterMinPad, body)
	for a := 0; a < len(nonRules); a++ {
		ia := nonRules[a]
		for b := a + 1; b < len(nonRules); b++ {
			ib := nonRules[b]
			if gapX(elems[ia].rect, elems[ib].rect) <= pad &&
				gapY(elems[ia].rect, elems[ib].rect) <= pad {
				union(ia, ib)
			}
		}
	}
	for i, e := range elems {
		if !e.rule {
			continue
		}
		for _, j := range nonRules {
			if gapX(e.rect, elems[j].rect) <= ruleConnectorGap &&
				gapY(e.rect, elems[j].rect) <= ruleConnectorGap {
				union(i, j)
			}
		}
	}

	byRoot := make(map[int]int, n)
	var clusters []graphicCluster
	for i, e := range elems {
		r := find(i)
		pos, ok := byRoot[r]
		if !ok {
			pos = len(clusters)
			byRoot[r] = pos
			clusters = append(clusters, graphicCluster{
				page:  page,
				order: i,
			})
		}
		c := &clusters[pos]
		c.elems = append(c.elems, e)
		if !c.hasBBox {
			c.bbox = e.rect
			c.hasBBox = true
		} else {
			c.bbox = unionRect(c.bbox, e.rect)
		}
		if !c.hasCrop {
			c.cropBBox = e.cropRect
			c.hasCrop = true
		} else {
			c.cropBBox = unionRect(c.cropBBox, e.cropRect)
		}
		if !e.rule {
			c.hasNonRule = true
		}
		if i < c.order {
			c.order = i
		}
	}

	out := clusters[:0]
	for _, c := range clusters {
		if c.hasNonRule {
			out = append(out, c)
		}
	}
	clusters = out
	// Small attached path tips (arrowheads) expand a nearby cluster's crop
	// box, but never its detection geometry or complexity.
	for i := range clusters {
		for _, ty := range tinies {
			if gapX(ty.cropRect, clusters[i].cropBBox) <= pad &&
				gapY(ty.cropRect, clusters[i].cropBBox) <= pad {
				clusters[i].cropBBox = unionRect(clusters[i].cropBBox, ty.cropRect)
			}
		}
	}
	sort.Slice(clusters, func(i, j int) bool {
		a, b := clusters[i], clusters[j]
		if a.bbox.Y1 != b.bbox.Y1 {
			return a.bbox.Y1 > b.bbox.Y1
		}
		if a.bbox.X0 != b.bbox.X0 {
			return a.bbox.X0 < b.bbox.X0
		}
		if a.bbox.Y0 != b.bbox.Y0 {
			return a.bbox.Y0 > b.bbox.Y0
		}
		if a.bbox.X1 != b.bbox.X1 {
			return a.bbox.X1 < b.bbox.X1
		}
		return a.order < b.order
	})
	return clusters
}

// images returns the image graphics in c.
func (c *graphicCluster) images() []clusterElem {
	var out []clusterElem
	for _, e := range c.elems {
		if e.g.Kind == idm.GraphicImage {
			out = append(out, e)
		}
	}
	return out
}

// nonRulePaths returns the drawn (non-rule) path graphics in c.
func (c *graphicCluster) nonRulePaths() []clusterElem {
	var out []clusterElem
	for _, e := range c.elems {
		if e.g.Kind == idm.GraphicPath && !e.rule {
			out = append(out, e)
		}
	}
	return out
}

// hasNonRulePath reports whether c contains any drawn path.
func (c *graphicCluster) hasNonRulePath() bool {
	for _, e := range c.elems {
		if e.g.Kind == idm.GraphicPath && !e.rule {
			return true
		}
	}
	return false
}

// imageUnionArea returns the exact union area of the cluster's image graphics.
func (c *graphicCluster) imageUnionArea() float64 {
	var rects []idm.Rect
	for _, e := range c.elems {
		if e.g.Kind == idm.GraphicImage {
			rects = append(rects, e.rect)
		}
	}
	return unionAreaExact(rects)
}

// distinctFillCount counts distinct fill colours among filled drawn paths.
func (c *graphicCluster) distinctFillCount() int {
	fills := make(map[[3]uint8]struct{}, 4)
	for _, e := range c.elems {
		if e.g.Kind == idm.GraphicPath && !e.rule && e.g.Filled {
			fills[e.g.Fill] = struct{}{}
		}
	}
	return len(fills)
}

// hasCurvedPath reports whether any drawn path in c has a curve.
func (c *graphicCluster) hasCurvedPath() bool {
	for _, e := range c.elems {
		if e.g.Kind == idm.GraphicPath && !e.rule && e.g.Curved {
			return true
		}
	}
	return false
}

// tableRulesSpanning counts RuleLike graphics whose long axis spans at least
// half of the cluster's extent on that axis (table rows/columns).
func (c *graphicCluster) tableRulesSpanning() int {
	cw, ch := c.bbox.Width(), c.bbox.Height()
	n := 0
	for _, e := range c.elems {
		if !e.rule {
			continue
		}
		w, h := e.rect.Width(), e.rect.Height()
		if w >= h {
			if cw > 0 && w >= tableRuleMinSpan*cw {
				n++
			}
		} else if ch > 0 && h >= tableRuleMinSpan*ch {
			n++
		}
	}
	return n
}

// rectContains reports whether outer contains inner (with a small epsilon).
func rectContains(outer, inner idm.Rect) bool {
	const eps = 1e-6
	return outer.X0 <= inner.X0+eps && outer.Y0 <= inner.Y0+eps &&
		outer.X1 >= inner.X1-eps && outer.Y1 >= inner.Y1-eps
}

// topLevelPathCount counts paths not contained inside another path's bbox.
func topLevelPathCount(paths []clusterElem) int {
	top := 0
	for i, p := range paths {
		nested := false
		for j, q := range paths {
			if i == j {
				continue
			}
			if !rectContains(q.rect, p.rect) {
				continue
			}
			qa, pa := q.rect.Area(), p.rect.Area()
			if qa > pa+1e-9 || (qa == pa && j < i) {
				nested = true
				break
			}
		}
		if !nested {
			top++
		}
	}
	return top
}

// rectBoxGuard reports a sidebar, listing bar or slide text card: at most two
// non-image drawn paths with no curve. Paths nested in another path are
// collapsed into their enclosing box only when the cluster contains a body
// line (>= 0.9x body, >= 5 words), so text cards stay rejected while nested
// diagram boxes with short labels still count individually (v3.1). An
// embedded logo image does not exempt the panel.
func (c *graphicCluster) rectBoxGuard(labels map[int]float64, doc idm.Document, body float64) bool {
	paths := c.nonRulePaths()
	if len(paths) == 0 {
		return false
	}
	for _, e := range paths {
		if e.g.Curved {
			return false
		}
	}
	hasBodyLine := false
	if body > 0 {
		for idx := range labels {
			b := doc.Blocks[idx]
			if b.FontSize >= rectCollapseBodyFontFactor*body &&
				len(strings.Fields(b.Text)) >= uncaptionedBodyMinWords {
				hasBodyLine = true
				break
			}
		}
	}
	count := len(paths)
	if hasBodyLine {
		count = topLevelPathCount(paths)
	}
	return count >= 1 && count <= 2
}

// clusterLooksLikeBox reports a plain uncurved rectangle panel; NOTE boxes,
// exercise boxes and listing bars are never leftover figure fragments.
func clusterLooksLikeBox(c *graphicCluster) bool {
	paths := c.nonRulePaths()
	if len(paths) == 0 {
		return false
	}
	for _, e := range paths {
		if e.g.Curved {
			return false
		}
	}
	if len(c.images()) > 0 {
		return false
	}
	top := topLevelPathCount(paths)
	return top >= 1 && top <= 2
}

// figureCaptionPattern matches the first line of a figure caption, including
// appendix forms such as "Figure A.6" and "Figure A6". "Table ..." lines
// deliberately do not match: tables stay text for applyTables.
var figureCaptionPattern = regexp.MustCompile(`^Figure\s+(?:[A-Z]\.?)?\d+(?:\.\d+)*\b`)

// isCaptionStart reports whether b can open a figure caption: the Figure
// pattern at a font size at most 0.97x body.
func isCaptionStart(b idm.Block, body float64) bool {
	if body <= 0 || b.Kind == idm.KindFigure {
		return false
	}
	if b.FontSize > captionMaxFontRatio*body {
		return false
	}
	return figureCaptionPattern.MatchString(b.Text)
}

// sameColumn reports whether two line boxes share a text column: their left
// edges within 4 pt or at least half their narrower width overlapping.
func sameColumn(a, b idm.Rect) bool {
	if math.Abs(a.X0-b.X0) <= captionColumnX0Tol {
		return true
	}
	minW := math.Min(a.Width(), b.Width())
	if minW <= 0 {
		return false
	}
	return overlapX(a, b) >= captionColumnOverlap*minW
}

// isCaptionContinuation reports whether nb continues the caption on the
// previous line prev, whose first line had size fs0.
func isCaptionContinuation(nb, prev idm.Block, fs0, body float64) bool {
	if nb.Kind == idm.KindFigure || strings.TrimSpace(nb.Text) == "" {
		return false
	}
	if math.Abs(nb.FontSize-fs0) > captionFontTol {
		return false
	}
	if body > 0 && nb.FontSize > captionContinuationMaxRatio*body {
		return false
	}
	if !sameColumn(prev.BBox, nb.BBox) {
		return false
	}
	if nb.BBox.Y1 >= prev.BBox.Y1 {
		return false
	}
	gap := prev.BBox.Y0 - nb.BBox.Y1
	return gap <= captionLineGapFactor*fs0
}

// bestClusterForCaption returns the cluster a caption box anchors to, either
// directly above it or directly left of it, choosing the nearest match. side is
// true when the right-side caption rule selected the cluster.
func bestClusterForCaption(capBox idm.Rect, clusters []graphicCluster, body float64) (int, bool, bool) {
	best := -1
	bestDist := math.Inf(1)
	bestSide := false
	for i := range clusters {
		c := clusters[i].bbox
		dist := math.Inf(1)
		side := false

		// Cluster above caption: its top extends above the caption and its
		// bottom is within 11x body of the caption top, with horizontal overlap.
		aboveGap := c.Y0 - capBox.Y1
		if c.Y1 > capBox.Y1 && math.Abs(aboveGap) <= captionAboveGapBodies*body && overlapX(c, capBox) > 0 {
			dist = math.Abs(aboveGap)
		}

		// Cluster left of caption (p34/p280): right edge reaches at most 4 pt
		// into the caption and vertical bands are within 2x body.
		if c.X1 <= capBox.X0+captionRightEdgeSlack &&
			gapY(c, capBox) <= captionSideGapBodies*body {
			d := math.Max(0, capBox.X0-c.X1)
			if d < dist {
				dist = d
				side = true
			}
		}

		if dist < bestDist {
			bestDist = dist
			best = i
			bestSide = side
		}
	}
	return best, bestSide, best >= 0
}

// spatialOrder returns pageBlocks ordered top to bottom, with left-to-right
// and block-index tie-breakers. Caption continuation scans use this ordering
// so an extraction-order interleave cannot cut a caption short.
func spatialOrder(doc idm.Document, pageBlocks []int) []int {
	out := append([]int(nil), pageBlocks...)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := doc.Blocks[out[i]], doc.Blocks[out[j]]
		if a.BBox.Y1 != b.BBox.Y1 {
			return a.BBox.Y1 > b.BBox.Y1
		}
		if a.BBox.Y0 != b.BBox.Y0 {
			return a.BBox.Y0 > b.BBox.Y0
		}
		if a.BBox.X0 != b.BBox.X0 {
			return a.BBox.X0 < b.BBox.X0
		}
		return out[i] < out[j]
	})
	return out
}

// captionGroup is one caption first line plus its accepted continuation lines,
// with the cluster it anchors to.
type captionGroup struct {
	lines  []int
	bbox   idm.Rect
	anchor int
	side   bool
}

// findCaptionGroups groups caption first lines with their continuation lines
// and anchors each group to its nearest cluster. The returned set contains
// every regex+size caption line (anchored or not) plus accepted continuation
// lines, so labels never claim caption text.
func findCaptionGroups(doc idm.Document, body float64, clusters []graphicCluster, spatial []int) ([]captionGroup, map[int]bool) {
	neverLabel := make(map[int]bool)
	if body <= 0 {
		return nil, neverLabel
	}
	for _, idx := range spatial {
		if isCaptionStart(doc.Blocks[idx], body) {
			neverLabel[idx] = true
		}
	}
	if len(clusters) == 0 {
		return nil, neverLabel
	}
	var groups []captionGroup
	consumed := make(map[int]bool)
	for pos, idx := range spatial {
		if consumed[idx] {
			continue
		}
		first := doc.Blocks[idx]
		if !isCaptionStart(first, body) {
			continue
		}
		lines := []int{idx}
		groupBox := first.BBox
		prev := first
		fs0 := first.FontSize
		for k := pos + 1; k < len(spatial); k++ {
			j := spatial[k]
			if consumed[j] {
				continue
			}
			next := doc.Blocks[j]
			if next.BBox.Y1 >= prev.BBox.Y1 {
				continue
			}
			if prev.BBox.Y0-next.BBox.Y1 > captionLineGapFactor*fs0 {
				break
			}
			if !isCaptionContinuation(next, prev, fs0, body) {
				continue
			}
			lines = append(lines, j)
			groupBox = unionRect(groupBox, next.BBox)
			prev = next
		}
		ci, side, ok := bestClusterForCaption(groupBox, clusters, body)
		if !ok {
			continue
		}
		for _, line := range lines {
			consumed[line] = true
			neverLabel[line] = true
		}
		groups = append(groups, captionGroup{lines: lines, bbox: groupBox, anchor: ci, side: side})
	}
	return groups, neverLabel
}

// bodyBoundaryLine is a full body-text line (or another anchored caption
// line) that can separate figure panels.
type bodyBoundaryLine struct {
	idx     int
	box     idm.Rect
	caption bool
}

// lineNearAnyCluster reports whether a line box is inside or within pad of a
// cluster bbox.
func lineNearAnyCluster(r idm.Rect, clusters []graphicCluster, pad float64) bool {
	for i := range clusters {
		if gapX(r, clusters[i].bbox) <= pad && gapY(r, clusters[i].bbox) <= pad {
			return true
		}
	}
	return false
}

// bodyBoundaryLines returns body-size, multi-word text lines on the page that
// are not inside or adjacent to any cluster; these stop a caption band from
// growing across body prose.
func bodyBoundaryLines(doc idm.Document, clusters []graphicCluster, spatial []int, neverLabel map[int]bool, body float64) []bodyBoundaryLine {
	if body <= 0 {
		return nil
	}
	pad := math.Max(clusterMinPad, body)
	var out []bodyBoundaryLine
	for _, idx := range spatial {
		if neverLabel[idx] {
			continue
		}
		b := doc.Blocks[idx]
		if isImageBlock(b) || strings.TrimSpace(b.Text) == "" {
			continue
		}
		if b.FontSize < uncaptionedBodyFontFactor*body {
			continue
		}
		if len(strings.Fields(b.Text)) < uncaptionedBodyMinWords {
			continue
		}
		if lineNearAnyCluster(b.BBox, clusters, pad) {
			continue
		}
		out = append(out, bodyBoundaryLine{idx: idx, box: b.BBox})
	}
	return out
}

// separatedByBodyBoundary reports whether a captured body line sits in the
// vertical gap between cand and unionBox.
func separatedByBodyBoundary(cand, unionBox idm.Rect, boundaries []bodyBoundaryLine) bool {
	var low, high float64
	switch {
	case cand.Y0 >= unionBox.Y1:
		low, high = unionBox.Y1, cand.Y0
	case unionBox.Y0 >= cand.Y1:
		low, high = cand.Y1, unionBox.Y0
	default:
		return false
	}
	if high <= low {
		return false
	}
	for _, bl := range boundaries {
		cy := (bl.box.Y0 + bl.box.Y1) / 2
		if cy <= low || cy >= high {
			continue
		}
		if overlapX(bl.box, cand) > 0 || overlapX(bl.box, unionBox) > 0 {
			return true
		}
	}
	return false
}

// boundaryBetween reports whether a boundary line separates two bboxes, either
// across a vertical gap or across a horizontal gap.
func boundaryBetween(a, b idm.Rect, boundaries []bodyBoundaryLine) bool {
	if a.Y0 >= b.Y1 || b.Y0 >= a.Y1 {
		return separatedByBodyBoundary(a, b, boundaries)
	}
	if a.X1 < b.X0 || b.X1 < a.X0 {
		low, high := a.X1, b.X0
		if b.X1 < a.X0 {
			low, high = b.X1, a.X0
		}
		if high <= low {
			return false
		}
		for _, bl := range boundaries {
			cx := (bl.box.X0 + bl.box.X1) / 2
			if cx <= low || cx >= high {
				continue
			}
			if overlapY(bl.box, a) > 0 || overlapY(bl.box, b) > 0 {
				return true
			}
		}
	}
	return false
}

// captionBandClusters expands a caption's anchor cluster into the whole band
// of clusters that belong to the figure: clusters above the caption connected
// by x-overlap and not separated by a body boundary, or, for side captions,
// every cluster left of the caption overlapping its vertical band of 11x body.
func captionBandClusters(clusters []graphicCluster, anchor int, side bool, capBox idm.Rect, body float64, boundaries []bodyBoundaryLine) []int {
	if side {
		var captionBounds []bodyBoundaryLine
		for _, bl := range boundaries {
			if bl.caption {
				captionBounds = append(captionBounds, bl)
			}
		}
		selected := map[int]bool{anchor: true}
		unionBox := clusters[anchor].bbox
		for {
			added := false
			for i := range clusters {
				if selected[i] {
					continue
				}
				c := clusters[i].bbox
				if c.X1 > capBox.X0+captionRightEdgeSlack {
					continue
				}
				if gapY(c, capBox) > captionBandPadBodies*body {
					continue
				}
				if separatedByBodyBoundary(c, unionBox, captionBounds) {
					continue
				}
				selected[i] = true
				unionBox = unionRect(unionBox, c)
				added = true
			}
			if !added {
				break
			}
		}
		out := make([]int, 0, len(selected))
		for i := range clusters {
			if selected[i] {
				out = append(out, i)
			}
		}
		return out
	}
	selected := map[int]bool{anchor: true}
	unionBox := clusters[anchor].bbox
	for {
		added := false
		for i := range clusters {
			if selected[i] {
				continue
			}
			c := clusters[i].bbox
			if c.Y0 < capBox.Y1 {
				continue
			}
			if overlapX(c, unionBox) <= 0 && overlapX(c, capBox) <= 0 {
				continue
			}
			if separatedByBodyBoundary(c, unionBox, boundaries) {
				continue
			}
			selected[i] = true
			unionBox = unionRect(unionBox, c)
			added = true
		}
		if !added {
			break
		}
	}
	out := make([]int, 0, len(selected))
	for i := range clusters {
		if selected[i] {
			out = append(out, i)
		}
	}
	return out
}

// captionPlan is a set of clusters and caption lines merged into one region.
type captionPlan struct {
	clusters   map[int]bool
	lines      []int
	captionBox idm.Rect
	side       bool
	dead       bool
}

// buildCaptionPlans grows each caption group into a band and merges groups
// whose bands share a cluster, so one figure yields one captioned region. Each
// anchored caption line is a boundary for every other caption's band, so two
// stacked captions never share one region.
func buildCaptionPlans(doc idm.Document, groups []captionGroup, clusters []graphicCluster, body float64, boundaries []bodyBoundaryLine) []captionPlan {
	var plans []captionPlan
	owner := make(map[int]int)
	for gi, g := range groups {
		groupBoundaries := append([]bodyBoundaryLine(nil), boundaries...)
		for gj, other := range groups {
			if gj == gi {
				continue
			}
			for _, line := range other.lines {
				groupBoundaries = append(groupBoundaries, bodyBoundaryLine{
					idx:     line,
					box:     doc.Blocks[line].BBox,
					caption: true,
				})
			}
		}
		band := captionBandClusters(clusters, g.anchor, g.side, g.bbox, body, groupBoundaries)
		touched := make(map[int]bool)
		for _, ci := range band {
			if pi, ok := owner[ci]; ok {
				touched[pi] = true
			}
		}
		target := -1
		if len(touched) == 0 {
			target = len(plans)
			plans = append(plans, captionPlan{clusters: make(map[int]bool), captionBox: g.bbox, side: g.side})
		} else {
			for pi := range touched {
				if target == -1 || pi < target {
					target = pi
				}
			}
			for pi := range touched {
				if pi == target {
					continue
				}
				for ci := range plans[pi].clusters {
					plans[target].clusters[ci] = true
					owner[ci] = target
				}
				plans[target].lines = append(plans[target].lines, plans[pi].lines...)
				plans[target].captionBox = unionRect(plans[target].captionBox, plans[pi].captionBox)
				plans[pi].dead = true
			}
		}
		for _, ci := range band {
			plans[target].clusters[ci] = true
			owner[ci] = target
		}
		plans[target].lines = append(plans[target].lines, g.lines...)
		plans[target].captionBox = unionRect(plans[target].captionBox, g.bbox)
	}
	var out []captionPlan
	for _, p := range plans {
		if !p.dead && len(p.clusters) > 0 {
			out = append(out, p)
		}
	}
	return out
}

// isImageBlock reports whether b is an extracted image block (KindFigure).
func isImageBlock(b idm.Block) bool {
	return b.Kind == idm.KindFigure
}

// wordCenterFraction returns the share of b's word centres inside region.
// Blocks without word boxes fall back to the block centre as one word.
func wordCenterFraction(b idm.Block, region idm.Rect) float64 {
	if len(b.Words) == 0 {
		x, y := rectCenter(b.BBox)
		if pointInRect(region, x, y) {
			return 1
		}
		return 0
	}
	inside := 0
	for _, w := range b.Words {
		x, y := rectCenter(w.Box)
		if pointInRect(region, x, y) {
			inside++
		}
	}
	return float64(inside) / float64(len(b.Words))
}

// isBodyLine reports whether b is full-width body text: at least 0.95x the
// body font size and spanning at least 60% of limit. limit is the page's text
// column width for callout growth, or a region's width for in-crop labels.
func isBodyLine(b idm.Block, body, limit float64) bool {
	if body <= 0 || limit <= 0 || b.FontSize < bodyLineFontRatio*body {
		return false
	}
	return b.BBox.Width() >= bodyLineWidthFactor*limit
}

// pageTextColumnWidth estimates the page's text column width from the widest
// real body-size, multi-word line on the page. Captions and lines near any
// cluster are excluded so callouts cannot define the column themselves. When
// the best candidate is narrower than 35% of the page width (a sparse page of
// annotations), fall back to the widest body line in the document, then to
// the page width less 72 pt margins.
func pageTextColumnWidth(doc idm.Document, pageBlocks []int, clusters []graphicCluster, neverLabel map[int]bool, box idm.Rect, body float64) float64 {
	pageW := box.Width()
	if body <= 0 {
		if pageW > 0 {
			return pageW
		}
		return 0
	}
	pad := math.Max(clusterMinPad, body)
	maxW := 0.0
	for _, idx := range pageBlocks {
		b := doc.Blocks[idx]
		if neverLabel[idx] || b.Kind == idm.KindFigure || b.Mono || strings.TrimSpace(b.Text) == "" {
			continue
		}
		if b.FontSize < bodyLineFontRatio*body || len(strings.Fields(b.Text)) < uncaptionedBodyMinWords {
			continue
		}
		if lineNearAnyCluster(b.BBox, clusters, pad) {
			continue
		}
		if w := b.BBox.Width(); w > maxW {
			maxW = w
		}
	}
	minCandidate := pageColumnMinFraction * pageW
	if maxW > 0 && maxW >= minCandidate {
		return maxW
	}
	docW := 0.0
	for _, b := range doc.Blocks {
		if b.Kind == idm.KindFigure || b.Mono || strings.TrimSpace(b.Text) == "" {
			continue
		}
		if b.FontSize < bodyLineFontRatio*body || len(strings.Fields(b.Text)) < uncaptionedBodyMinWords {
			continue
		}
		if w := b.BBox.Width(); w > docW {
			docW = w
		}
	}
	if docW > 0 && docW >= minCandidate {
		return docW
	}
	if w := pageW - 2*pageFallbackMargin; w > 0 {
		return w
	}
	return pageW
}

// calloutFontTol returns the allowed font-size difference for a callout line
// relative to its parent label.
func calloutFontTol(fs float64) float64 {
	return math.Max(calloutFontSizeTol, calloutFontSizeScale*fs)
}

// growCalloutLabels extends labels transitively to wrapped callout lines: a
// non-caption text line either within 1.6x its line height vertically of an
// existing label with horizontal overlap, or overlapping it vertically with a
// horizontal gap up to 1.5x its line height. The candidate must be within the
// relative font tolerance, not a body line, and not separated by a body
// boundary. Grown lines inherit the label score.
func growCalloutLabels(doc idm.Document, labels map[int]float64, pageBlocks []int, neverLabel map[int]bool, boundaries []bodyBoundaryLine, columnWidth, body float64) {
	if len(labels) == 0 {
		return
	}
	queue := make([]int, 0, len(labels))
	for idx := range labels {
		queue = append(queue, idx)
	}
	sort.Ints(queue)
	for len(queue) > 0 {
		parentIdx := queue[0]
		queue = queue[1:]
		parent := doc.Blocks[parentIdx]
		parentScore := labels[parentIdx]
		lineHeight := parent.BBox.Height()
		if lineHeight <= 0 {
			lineHeight = parent.FontSize
		}
		for _, idx := range pageBlocks {
			if _, ok := labels[idx]; ok {
				continue
			}
			if neverLabel[idx] {
				continue
			}
			b := doc.Blocks[idx]
			if isImageBlock(b) || strings.TrimSpace(b.Text) == "" {
				continue
			}
			if figureCaptionPattern.MatchString(b.Text) {
				continue
			}
			if math.Abs(b.FontSize-parent.FontSize) > calloutFontTol(parent.FontSize) {
				continue
			}
			if isBodyLine(b, body, columnWidth) {
				continue
			}
			verticalAdjacent := overlapX(b.BBox, parent.BBox) > 0 &&
				gapY(b.BBox, parent.BBox) <= calloutGapFactor*lineHeight
			sameLineFragment := overlapY(b.BBox, parent.BBox) > 0 &&
				gapX(b.BBox, parent.BBox) <= calloutSameLineGapFactor*lineHeight
			if !verticalAdjacent && !sameLineFragment {
				continue
			}
			if boundaryBetween(b.BBox, parent.BBox, boundaries) {
				continue
			}
			labels[idx] = parentScore
			queue = append(queue, idx)
		}
	}
}

// labelFractions returns the text blocks captured by the selected clusters. A
// line is a label when, for ANY single cluster, at least 60% of its word
// centres fall inside that cluster's bbox expanded by max(6, body), or the
// line bbox intersects that expanded box (callouts just past arrow tips). The
// hollow union of several clusters is never tested, so body text between two
// panels stays body text. Captions and image blocks are never labels.
func labelFractions(doc idm.Document, clusterBoxes []idm.Rect, pageBlocks []int, neverLabel map[int]bool, body float64) map[int]float64 {
	out := make(map[int]float64)
	if len(clusterBoxes) == 0 {
		return out
	}
	pad := math.Max(clusterMinPad, body)
	captures := make([]idm.Rect, len(clusterBoxes))
	for i, box := range clusterBoxes {
		captures[i] = expandRect(box, pad)
	}
	for _, idx := range pageBlocks {
		if neverLabel[idx] {
			continue
		}
		b := doc.Blocks[idx]
		if isImageBlock(b) {
			continue
		}
		if strings.TrimSpace(b.Text) == "" && len(b.Words) == 0 {
			continue
		}
		score := 0.0
		matched := false
		for i, capture := range captures {
			f := wordCenterFraction(b, capture)
			if f > score {
				score = f
			}
			if f >= labelWordCenterFraction-1e-9 {
				matched = true
			}
			if gapX(b.BBox, clusterBoxes[i]) <= pad && gapY(b.BBox, clusterBoxes[i]) <= pad {
				matched = true
				if score < labelWordCenterFraction {
					score = labelWordCenterFraction
				}
			}
		}
		if matched {
			out[idx] = score
		}
	}
	return out
}

// regionParts holds the label set and final padded bbox for a cluster union.
type regionParts struct {
	clusterBox idm.Rect
	bbox       idm.Rect
	labels     map[int]float64
}

// clusterSetBBox returns the union bbox of the selected clusters.
func clusterSetBBox(clusters []graphicCluster, ids []int) idm.Rect {
	box := clusters[ids[0]].bbox
	for _, ci := range ids[1:] {
		box = unionRect(box, clusters[ci].bbox)
	}
	return box
}

// insideFraction returns the share of inner's bbox area lying inside outer.
// Degenerate boxes count as fully inside when their centre is inside.
func insideFraction(inner, outer idm.Rect) float64 {
	area := inner.Area()
	if area <= 0 {
		x, y := rectCenter(inner)
		if pointInRect(outer, x, y) {
			return 1
		}
		return 0
	}
	inter, ok := intersectRect(inner, outer)
	if !ok {
		return 0
	}
	return inter.Area() / area
}

// addInCropLabels claims non-caption text lines lying at least half inside
// the final region bbox, unless they are body prose (>=0.95x body size and
// at least 60% of the region width) or separated from the region's clusters
// by a body boundary. It reports whether any block was added.
func addInCropLabels(doc idm.Document, labels map[int]float64, pageBlocks []int, neverLabel map[int]bool, boundaries []bodyBoundaryLine, clusterBox, regionBox idm.Rect, body float64) bool {
	regionWidth := regionBox.Width()
	if regionWidth <= 0 {
		return false
	}
	// Lines already promoted to labels are no longer body prose and must
	// not block neighbouring labels inside the same callout.
	active := make([]bodyBoundaryLine, 0, len(boundaries))
	boundaryIdx := make(map[int]bool, len(boundaries))
	for _, bl := range boundaries {
		if _, ok := labels[bl.idx]; ok {
			continue
		}
		active = append(active, bl)
		boundaryIdx[bl.idx] = true
	}
	added := false
	for _, idx := range pageBlocks {
		if _, ok := labels[idx]; ok {
			continue
		}
		if neverLabel[idx] || boundaryIdx[idx] {
			continue
		}
		b := doc.Blocks[idx]
		if isImageBlock(b) || strings.TrimSpace(b.Text) == "" {
			continue
		}
		if figureCaptionPattern.MatchString(b.Text) {
			continue
		}
		if insideFraction(b.BBox, regionBox) < inCropMinInsideFraction {
			continue
		}
		if body > 0 && b.FontSize >= bodyLineFontRatio*body &&
			b.BBox.Width() >= bodyLineWidthFactor*regionWidth {
			continue
		}
		if boundaryBetween(b.BBox, clusterBox, active) {
			continue
		}
		labels[idx] = labelWordCenterFraction
		added = true
	}
	return added
}

// addStraddleLabels claims non-caption text blocks whose bbox intersects the
// final region bbox or lies within 2 pt of it, unless they are full-width body
// prose or separated from the region by a body boundary. These lines straddle
// the crop edge and would otherwise stay in body text while also being clipped
// at the image border. It reports whether any block was added.
func addStraddleLabels(doc idm.Document, labels map[int]float64, pageBlocks []int, neverLabel map[int]bool, boundaries []bodyBoundaryLine, clusterBox, regionBox idm.Rect, body float64) bool {
	regionWidth := regionBox.Width()
	if regionWidth <= 0 {
		return false
	}
	active := make([]bodyBoundaryLine, 0, len(boundaries))
	for _, bl := range boundaries {
		if _, ok := labels[bl.idx]; ok {
			continue
		}
		active = append(active, bl)
	}
	added := false
	for _, idx := range pageBlocks {
		if _, ok := labels[idx]; ok {
			continue
		}
		if neverLabel[idx] {
			continue
		}
		b := doc.Blocks[idx]
		if isImageBlock(b) || strings.TrimSpace(b.Text) == "" {
			continue
		}
		if figureCaptionPattern.MatchString(b.Text) {
			continue
		}
		// Blocks at least half inside were already offered to the in-crop
		// pass; the straddle rule only handles blocks crossing or bordering
		// the crop edge.
		if insideFraction(b.BBox, regionBox) >= inCropMinInsideFraction {
			continue
		}
		if gapX(b.BBox, regionBox) > straddleGap || gapY(b.BBox, regionBox) > straddleGap {
			continue
		}
		if body > 0 && b.FontSize >= bodyLineFontRatio*body &&
			b.BBox.Width() >= bodyLineWidthFactor*regionWidth {
			continue
		}
		if boundaryBetween(b.BBox, regionBox, active) ||
			boundaryBetween(b.BBox, clusterBox, active) {
			continue
		}
		labels[idx] = labelWordCenterFraction
		added = true
	}
	return added
}

// isPunctuationOnly reports whether b is a short fragment with no letters or
// digits, such as a JSON brace or bracket.
func isPunctuationOnly(b idm.Block) bool {
	text := strings.TrimSpace(b.Text)
	if text == "" {
		return false
	}
	runes := []rune(text)
	if len(runes) > punctuationMaxRunes {
		return false
	}
	for _, r := range runes {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

// addPunctuationLabels claims punctuation-only blocks near the region (within
// max(12, 2x body) pt) that overlap the vertical span of the region's mono
// labels, unless a body boundary separates them. It reports whether any block
// was added.
func addPunctuationLabels(doc idm.Document, labels map[int]float64, pageBlocks []int, neverLabel map[int]bool, boundaries []bodyBoundaryLine, clusterBox, regionBox idm.Rect, body float64) bool {
	regionWidth := regionBox.Width()
	if regionWidth <= 0 {
		return false
	}
	spanY0, spanY1 := math.Inf(1), math.Inf(-1)
	hasMono := false
	for idx := range labels {
		b := doc.Blocks[idx]
		if !b.Mono {
			continue
		}
		hasMono = true
		if b.BBox.Y0 < spanY0 {
			spanY0 = b.BBox.Y0
		}
		if b.BBox.Y1 > spanY1 {
			spanY1 = b.BBox.Y1
		}
	}
	if !hasMono {
		return false
	}
	reach := math.Max(punctuationMinReach, punctuationReachBodies*body)
	active := make([]bodyBoundaryLine, 0, len(boundaries))
	for _, bl := range boundaries {
		if _, ok := labels[bl.idx]; ok {
			continue
		}
		active = append(active, bl)
	}
	added := false
	for _, idx := range pageBlocks {
		if _, ok := labels[idx]; ok {
			continue
		}
		if neverLabel[idx] {
			continue
		}
		b := doc.Blocks[idx]
		if isImageBlock(b) || !isPunctuationOnly(b) {
			continue
		}
		if gapX(b.BBox, regionBox) > reach || gapY(b.BBox, regionBox) > reach {
			continue
		}
		if b.BBox.Y1 <= spanY0 || b.BBox.Y0 >= spanY1 {
			continue
		}
		if boundaryBetween(b.BBox, regionBox, active) ||
			boundaryBetween(b.BBox, clusterBox, active) {
			continue
		}
		labels[idx] = labelWordCenterFraction
		added = true
	}
	return added
}

// computeRegionPartsForClusters captures labels around the selected clusters,
// grows wrapped callouts and same-line fragments, adds in-crop and straddling
// labels, and derives the final region bbox until fixed point. Labels use the
// clusters' raw boxes; the crop/region bbox uses their stroke-padded crop
// boxes. Final bbox: union(crop bbox, label bboxes) + pad max(2, 0.5x body),
// clamped to the page box.
func computeRegionPartsForClusters(doc idm.Document, clusters []graphicCluster, ids []int, pageBlocks []int, neverLabel map[int]bool, boundaries []bodyBoundaryLine, pageBox idm.Rect, columnWidth, body float64) (regionParts, bool) {
	if len(ids) == 0 {
		return regionParts{}, false
	}
	boxes := make([]idm.Rect, len(ids))
	rawUnion := clusters[ids[0]].bbox
	cropBox := clusters[ids[0]].cropBBox
	for i, ci := range ids {
		boxes[i] = clusters[ci].bbox
		if i > 0 {
			rawUnion = unionRect(rawUnion, clusters[ci].bbox)
			cropBox = unionRect(cropBox, clusters[ci].cropBBox)
		}
	}
	labels := labelFractions(doc, boxes, pageBlocks, neverLabel, body)
	growCalloutLabels(doc, labels, pageBlocks, neverLabel, boundaries, columnWidth, body)
	for {
		bbox, ok := finalRegionBBox(doc, cropBox, labels, pageBox, body)
		if !ok {
			return regionParts{}, false
		}
		changed := addInCropLabels(doc, labels, pageBlocks, neverLabel, boundaries, rawUnion, bbox, body)
		if addStraddleLabels(doc, labels, pageBlocks, neverLabel, boundaries, rawUnion, bbox, body) {
			changed = true
		}
		if addPunctuationLabels(doc, labels, pageBlocks, neverLabel, boundaries, rawUnion, bbox, body) {
			changed = true
		}
		if !changed {
			return regionParts{clusterBox: rawUnion, bbox: bbox, labels: labels}, true
		}
		growCalloutLabels(doc, labels, pageBlocks, neverLabel, boundaries, columnWidth, body)
	}
}

// clusterSetCropBBox returns the union of the selected clusters' crop boxes.
func clusterSetCropBBox(clusters []graphicCluster, ids []int) idm.Rect {
	box := clusters[ids[0]].cropBBox
	for _, ci := range ids[1:] {
		box = unionRect(box, clusters[ci].cropBBox)
	}
	return box
}

// finalRegionBBox expands the cluster union and its labels by the region pad
// and clamps the result to the page box.
func finalRegionBBox(doc idm.Document, clusterBox idm.Rect, labels map[int]float64, pageBox idm.Rect, body float64) (idm.Rect, bool) {
	content := clusterBox
	for idx := range labels {
		content = unionRect(content, doc.Blocks[idx].BBox)
	}
	pad := math.Max(regionPadMin, regionPadBodyFactor*body)
	bbox, ok := intersectRect(expandRect(content, pad), pageBox)
	if !ok || bbox.Area() <= 0 {
		return idm.Rect{}, false
	}
	return bbox, true
}

// groupAdjacentClusters unions unconsumed clusters that sit adjacent on the
// same row/column with no boundary line between them. Box-like clusters never
// join a group.
func groupAdjacentClusters(clusters []graphicCluster, ids []int, boundaries []bodyBoundaryLine, mergeGap float64) [][]int {
	if len(ids) == 0 {
		return nil
	}
	parent := make(map[int]int, len(ids))
	for _, id := range ids {
		parent[id] = id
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
		if ra == rb {
			return
		}
		if ra < rb {
			parent[rb] = ra
		} else {
			parent[ra] = rb
		}
	}
	for a := 0; a < len(ids); a++ {
		ia := ids[a]
		if clusterLooksLikeBox(&clusters[ia]) {
			continue
		}
		for b := a + 1; b < len(ids); b++ {
			ib := ids[b]
			if clusterLooksLikeBox(&clusters[ib]) {
				continue
			}
			ba, bb := clusters[ia].bbox, clusters[ib].bbox
			// Only side-by-side halves in the same vertical band merge; this
			// keeps stacked wordmarks and panels from fusing into neighbours.
			if overlapY(ba, bb) <= 0 {
				continue
			}
			if gapX(ba, bb) > mergeGap {
				continue
			}
			// At least one half must clear the area floor on its own; tiny
			// formula fragments never fuzz together into a figure.
			if ba.Area() < uncaptionedMinArea && bb.Area() < uncaptionedMinArea {
				continue
			}
			if boundaryBetween(ba, bb, boundaries) {
				continue
			}
			union(ia, ib)
		}
	}
	byRoot := make(map[int][]int)
	var roots []int
	for _, id := range ids {
		r := find(id)
		if _, ok := byRoot[r]; !ok {
			roots = append(roots, r)
		}
		byRoot[r] = append(byRoot[r], id)
	}
	groups := make([][]int, 0, len(roots))
	for _, r := range roots {
		groups = append(groups, byRoot[r])
	}
	return groups
}

// mergeClusterSet builds a synthetic cluster spanning the selected clusters
// so combined uncaptioned guards see all paths and image graphics.
func mergeClusterSet(clusters []graphicCluster, ids []int) graphicCluster {
	mc := graphicCluster{
		page:  clusters[ids[0]].page,
		bbox:  clusterSetBBox(clusters, ids),
		order: clusters[ids[0]].order,
	}
	for _, ci := range ids {
		c := &clusters[ci]
		mc.elems = append(mc.elems, c.elems...)
		if c.hasNonRule {
			mc.hasNonRule = true
		}
		if c.order < mc.order {
			mc.order = c.order
		}
	}
	return mc
}

// clusterImageUnionArea returns the exact union area of image graphics in the
// selected clusters.
func clusterImageUnionArea(clusters []graphicCluster, ids []int) float64 {
	var rects []idm.Rect
	for _, ci := range ids {
		for _, e := range clusters[ci].elems {
			if e.g.Kind == idm.GraphicImage {
				rects = append(rects, e.rect)
			}
		}
	}
	return unionAreaExact(rects)
}

// clusterSetHasNonRulePath reports whether any selected cluster has a drawn
// (non-rule) path graphic.
func clusterSetHasNonRulePath(clusters []graphicCluster, ids []int) bool {
	for _, ci := range ids {
		if clusters[ci].hasNonRulePath() {
			return true
		}
	}
	return false
}

// sortedClusterIDs turns a cluster set into sorted slice order.
func sortedClusterIDs(set map[int]bool) []int {
	ids := make([]int, 0, len(set))
	for ci := range set {
		ids = append(ids, ci)
	}
	sort.Ints(ids)
	return ids
}

// insertSortedInt inserts v into a sorted slice if missing.
func insertSortedInt(ids []int, v int) []int {
	for i, x := range ids {
		if x == v {
			return ids
		}
		if x > v {
			ids = append(ids, 0)
			copy(ids[i+1:], ids[i:])
			ids[i] = v
			return ids
		}
	}
	return append(ids, v)
}

// imageBlockScores returns the image blocks whose centre lies inside region,
// scored by the overlap area of the block and region for deterministic
// ownership resolution.
func imageBlockScores(doc idm.Document, region idm.Rect, pageBlocks []int) map[int]float64 {
	out := make(map[int]float64)
	for _, idx := range pageBlocks {
		b := doc.Blocks[idx]
		if !isImageBlock(b) {
			continue
		}
		x, y := rectCenter(b.BBox)
		if !pointInRect(region, x, y) {
			continue
		}
		score := 0.0
		if inter, ok := intersectRect(b.BBox, region); ok && inter.Area() > 0 {
			score = inter.Area()
		}
		out[idx] = score
	}
	return out
}

// clusterMeetsComplexity applies the uncaptioned complexity predicate: image
// graphics cover at least 40% of the cluster, or three drawn paths with a
// curve or two fills.
func clusterMeetsComplexity(c *graphicCluster) bool {
	area := c.bbox.Area()
	if area > 0 && c.imageUnionArea() >= uncaptionedImageDominance*area {
		return true
	}
	if len(c.nonRulePaths()) < uncaptionedMinPathCount {
		return false
	}
	return c.hasCurvedPath() || c.distinctFillCount() >= 2
}

// acceptUncaptioned reports whether a cluster without a caption is a figure.
// All guards must hold: size range (D5), drawn complexity, not a ruled table,
// D2 text stays outside, not a sidebar/listing box, not a chapter opener.
func acceptUncaptioned(c *graphicCluster, pageBox idm.Rect, labels map[int]float64, doc idm.Document, body float64) bool {
	// Both bounds use the raw cluster bbox (v3.1); padding and labels never
	// count toward the 2500 pt² floor or the 0.6-page D5 cap.
	rawArea := c.bbox.Area()
	if rawArea < uncaptionedMinArea || rawArea > uncaptionedMaxPageFrac*pageBox.Area() {
		return false
	}
	if !clusterMeetsComplexity(c) {
		return false
	}
	if c.tableRulesSpanning() >= tableRuleMinCount {
		return false
	}

	monoLines, bodyLines := 0, 0
	maxFont := 0.0
	for idx := range labels {
		b := doc.Blocks[idx]
		if b.Mono {
			monoLines++
			if monoLines >= uncaptionedMaxMonoLines {
				return false
			}
		}
		if body > 0 && b.FontSize >= uncaptionedBodyFontFactor*body &&
			len(strings.Fields(b.Text)) >= uncaptionedBodyMinWords {
			bodyLines++
			if bodyLines >= uncaptionedMaxBodyLines {
				return false
			}
		}
		if b.FontSize > maxFont {
			maxFont = b.FontSize
		}
	}

	if c.rectBoxGuard(labels, doc, body) {
		return false
	}
	if body > 0 && maxFont >= chapterTitleFontFactor*body {
		return false
	}
	return true
}

// regionCandidate is one cluster set that will become a region once
// overlapping label and image claims are resolved.
type regionCandidate struct {
	clusters  []int
	bbox      idm.Rect
	captioned bool
	caption   []int
	labels    map[int]float64
	images    map[int]float64
}

// captionRegionState is a live captioned region on one page.
type captionRegionState struct {
	ids        []int
	lines      []int
	parts      regionParts
	captionBox idm.Rect
	side       bool
}

// resolveLabelOwners keeps each text block in at most one region: the region
// containing the highest fraction of its word centres wins, ties go to the
// earlier region.
func resolveLabelOwners(cands []*regionCandidate) {
	type claim struct {
		region int
		score  float64
	}
	owners := make(map[int]claim)
	for ri, c := range cands {
		for idx, score := range c.labels {
			o, ok := owners[idx]
			if !ok || score > o.score || (score == o.score && ri < o.region) {
				owners[idx] = claim{region: ri, score: score}
			}
		}
	}
	for ri, c := range cands {
		for idx := range c.labels {
			if owners[idx].region != ri {
				delete(c.labels, idx)
			}
		}
	}
}

// resolveImageOwners keeps each image block in at most one region: the region
// overlapping it most wins, ties go to the earlier region.
func resolveImageOwners(cands []*regionCandidate) {
	type claim struct {
		region int
		score  float64
	}
	owners := make(map[int]claim)
	for ri, c := range cands {
		for idx, score := range c.images {
			o, ok := owners[idx]
			if !ok || score > o.score || (score == o.score && ri < o.region) {
				owners[idx] = claim{region: ri, score: score}
			}
		}
	}
	for ri, c := range cands {
		for idx := range c.images {
			if owners[idx].region != ri {
				delete(c.images, idx)
			}
		}
	}
}

// sortedCaptionLines returns a copy of lines ordered top to bottom.
func sortedCaptionLines(doc idm.Document, lines []int) []int {
	out := append([]int(nil), lines...)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := doc.Blocks[out[i]], doc.Blocks[out[j]]
		if a.BBox.Y1 != b.BBox.Y1 {
			return a.BBox.Y1 > b.BBox.Y1
		}
		if a.BBox.Y0 != b.BBox.Y0 {
			return a.BBox.Y0 > b.BBox.Y0
		}
		return out[i] < out[j]
	})
	return out
}

// sortedScores returns the sorted block indexes of a score map.
func sortedScores(m map[int]float64) []int {
	if len(m) == 0 {
		return nil
	}
	out := make([]int, 0, len(m))
	for idx := range m {
		out = append(out, idx)
	}
	sort.Ints(out)
	return out
}

// regionMinMember returns the lowest doc.Blocks index a region references.
func regionMinMember(r Region) int {
	min := math.MaxInt
	for _, idx := range r.Caption {
		if idx < min {
			min = idx
		}
	}
	for _, idx := range r.Labels {
		if idx < min {
			min = idx
		}
	}
	for _, idx := range r.Images {
		if idx < min {
			min = idx
		}
	}
	return min
}

// sortRegions orders regions by page, then top to bottom, then left to right,
// with block membership as the final deterministic tie-breaker.
func sortRegions(regions []Region) {
	sort.SliceStable(regions, func(i, j int) bool {
		a, b := regions[i], regions[j]
		if a.Page != b.Page {
			return a.Page < b.Page
		}
		if a.BBox.Y1 != b.BBox.Y1 {
			return a.BBox.Y1 > b.BBox.Y1
		}
		if a.BBox.X0 != b.BBox.X0 {
			return a.BBox.X0 < b.BBox.X0
		}
		if a.BBox.Y0 != b.BBox.Y0 {
			return a.BBox.Y0 > b.BBox.Y0
		}
		if a.BBox.X1 != b.BBox.X1 {
			return a.BBox.X1 < b.BBox.X1
		}
		return regionMinMember(a) < regionMinMember(b)
	})
}

// hasRawImageCoverBlock reports whether an existing image block already
// covers at least half the page box; takeCover handles those raw-image covers.
func hasRawImageCoverBlock(doc idm.Document, page int, box idm.Rect, area float64) bool {
	for _, b := range doc.Blocks {
		if b.Page != page || !isImageBlock(b) || b.Image == nil {
			continue
		}
		inter, ok := intersectRect(b.BBox, box)
		if ok && inter.Area() >= coverRawImageMinFrac*area {
			return true
		}
	}
	return false
}

// nonFigureRuneCount counts the runes of non-figure text on page.
func nonFigureRuneCount(doc idm.Document, page int) int {
	n := 0
	for _, b := range doc.Blocks {
		if b.Page != page || isImageBlock(b) {
			continue
		}
		n += utf8.RuneCountInString(b.Text)
	}
	return n
}

// nonWhiteGraphicCoverageAtLeast reports whether the exact union of non-white
// graphics clipped to box covers at least minFrac of the box.
func nonWhiteGraphicCoverageAtLeast(graphics []idm.Graphic, box idm.Rect, minFrac float64) bool {
	area := box.Area()
	if area <= 0 || minFrac <= 0 {
		return minFrac <= 0
	}
	var rects []idm.Rect
	for _, g := range graphics {
		if WhiteFill(g) {
			continue
		}
		inter, ok := intersectRect(g.BBox, box)
		if !ok || inter.Area() <= 0 {
			continue
		}
		rects = append(rects, inter)
	}
	return unionAreaExactAtLeast(rects, minFrac*area)
}

// findCoverPage returns the first page n in 1..3 that qualifies as a
// whole-page cover under D3, or 0 when none does.
func findCoverPage(doc idm.Document, boxes []idm.Rect, graphicsByPage [][]idm.Graphic) int {
	scan := coverScanPages
	if len(doc.Pages) < scan {
		scan = len(doc.Pages)
	}
	for i := 0; i < scan; i++ {
		box := boxes[i]
		area := box.Area()
		if area <= 0 {
			continue
		}
		if doc.Pages[i].TextCoverage >= coverMaxTextCoverage {
			continue
		}
		page := i + 1
		if nonFigureRuneCount(doc, page) >= coverMaxRunes {
			continue
		}
		if hasRawImageCoverBlock(doc, page, box, area) {
			continue
		}
		if !nonWhiteGraphicCoverageAtLeast(graphicsByPage[i], box, coverMinGraphicFrac) {
			continue
		}
		return page
	}
	return 0
}

// buildCoverRegion builds the cover region for a qualifying page: the whole
// page box, every text block as a label and every image block as an image.
func buildCoverRegion(doc idm.Document, page int, box idm.Rect) Region {
	region := Region{
		Page:        page,
		BBox:        box,
		PassThrough: -1,
		Raster:      true,
		Cover:       true,
	}
	for i, b := range doc.Blocks {
		if b.Page != page {
			continue
		}
		if isImageBlock(b) {
			region.Images = append(region.Images, i)
		} else {
			region.Labels = append(region.Labels, i)
		}
	}
	return region
}

// Detect finds figure regions in a document.
//
// The input is the document after normalize.Apply and before layout.Apply: one
// block per extracted line, unordered beyond extraction order. Region indexes
// are into doc.Blocks, and the returned regions are disjoint in block indexes.
// Detect is pure and reads only Blocks, Pages and Graphics.
func Detect(doc idm.Document) []Region {
	if len(doc.Pages) == 0 {
		return nil
	}
	boxes := make([]idm.Rect, len(doc.Pages))
	for i := range doc.Pages {
		boxes[i] = pageBox(doc.Pages[i])
	}
	body := BodyFontSize(doc.Blocks)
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
	coverPage := findCoverPage(doc, boxes, graphicsByPage)

	var regions []Region
	for pi := range doc.Pages {
		page := pi + 1
		box := boxes[pi]
		if box.Area() <= 0 {
			continue
		}
		if page == coverPage {
			regions = append(regions, buildCoverRegion(doc, page, box))
			continue
		}
		clusters := buildClusters(graphicsByPage[pi], page, box, body)
		if len(clusters) == 0 {
			continue
		}
		pageBlocks := blocksByPage[pi]
		spatial := spatialOrder(doc, pageBlocks)
		groups, neverLabel := findCaptionGroups(doc, body, clusters, spatial)
		columnWidth := pageTextColumnWidth(doc, pageBlocks, clusters, neverLabel, box, body)
		boundaries := bodyBoundaryLines(doc, clusters, spatial, neverLabel, body)
		plans := buildCaptionPlans(doc, groups, clusters, body, boundaries)

		consumed := make(map[int]bool)
		var states []captionRegionState
		for _, p := range plans {
			ids := sortedClusterIDs(p.clusters)
			parts, ok := computeRegionPartsForClusters(doc, clusters, ids, pageBlocks, neverLabel, boundaries, box, columnWidth, body)
			if !ok {
				continue
			}
			states = append(states, captionRegionState{
				ids:        ids,
				lines:      p.lines,
				parts:      parts,
				captionBox: p.captionBox,
				side:       p.side,
			})
			for _, ci := range ids {
				consumed[ci] = true
			}
		}

		mergeBoundaries := append([]bodyBoundaryLine(nil), boundaries...)
		for _, st := range states {
			for _, line := range st.lines {
				mergeBoundaries = append(mergeBoundaries, bodyBoundaryLine{
					idx:     line,
					box:     doc.Blocks[line].BBox,
					caption: true,
				})
			}
		}

		// Leftover fragments (only clusters with raw area < 2500 pt²) on the
		// figure side of a caption merge into that captioned region, unless a
		// body boundary or another anchored caption separates them.
		if len(states) > 0 {
			for changed := true; changed; {
				changed = false
				for ci := range clusters {
					if consumed[ci] {
						continue
					}
					cb := clusters[ci].bbox
					if cb.Area() >= uncaptionedMinArea {
						continue
					}
					if clusterLooksLikeBox(&clusters[ci]) {
						continue
					}
					best := -1
					bestGap := math.Inf(1)
					for si := range states {
						st := &states[si]
						rbox := st.parts.bbox
						if overlapX(cb, rbox) <= 0 {
							continue
						}
						g := gapY(cb, rbox)
						if g > captionBandPadBodies*body {
							continue
						}
						if st.side {
							if cb.X1 > st.captionBox.X0+captionRightEdgeSlack {
								continue
							}
						} else if cb.Y0 < st.captionBox.Y1 {
							continue
						}
						if separatedByBodyBoundary(cb, rbox, mergeBoundaries) {
							continue
						}
						if best == -1 || g < bestGap {
							best = si
							bestGap = g
						}
					}
					if best < 0 {
						continue
					}
					consumed[ci] = true
					states[best].ids = insertSortedInt(states[best].ids, ci)
					if parts, ok := computeRegionPartsForClusters(doc, clusters, states[best].ids, pageBlocks, neverLabel, boundaries, box, columnWidth, body); ok {
						states[best].parts = parts
					}
					changed = true
				}
			}
		}

		var cands []*regionCandidate
		for _, st := range states {
			cands = append(cands, &regionCandidate{
				clusters:  append([]int(nil), st.ids...),
				bbox:      st.parts.bbox,
				captioned: len(st.lines) > 0,
				caption:   st.lines,
				labels:    st.parts.labels,
				images:    make(map[int]float64),
			})
		}
		// Adjacent uncaptioned diagram clusters with no boundary between them
		// (p369's two halves) are one figure: group them before acceptance so a
		// small half below the area floor can join its larger neighbour.
		mergeGap := captionBandPadBodies * body
		if mergeGap < clusterMinPad {
			mergeGap = clusterMinPad
		}
		var unconsumed []int
		for ci := range clusters {
			if !consumed[ci] {
				unconsumed = append(unconsumed, ci)
			}
		}
		for _, ids := range groupAdjacentClusters(clusters, unconsumed, mergeBoundaries, mergeGap) {
			merged := mergeClusterSet(clusters, ids)
			parts, ok := computeRegionPartsForClusters(doc, clusters, ids, pageBlocks, neverLabel, boundaries, box, columnWidth, body)
			if !ok {
				continue
			}
			if !acceptUncaptioned(&merged, box, parts.labels, doc, body) {
				continue
			}
			cands = append(cands, &regionCandidate{
				clusters: ids,
				bbox:     parts.bbox,
				labels:   parts.labels,
				images:   make(map[int]float64),
			})
		}
		if len(cands) == 0 {
			continue
		}
		resolveLabelOwners(cands)

		var kept []*regionCandidate
		for _, cd := range cands {
			cbox := clusterSetBBox(clusters, cd.clusters)
			cropBox := clusterSetCropBBox(clusters, cd.clusters)
			bbox, ok := finalRegionBBox(doc, cropBox, cd.labels, box, body)
			if !ok {
				continue
			}
			cd.bbox = bbox
			if !cd.captioned {
				rawArea := cbox.Area()
				if rawArea < uncaptionedMinArea || rawArea > uncaptionedMaxPageFrac*box.Area() {
					continue
				}
			}
			cd.images = imageBlockScores(doc, bbox, pageBlocks)
			kept = append(kept, cd)
		}
		cands = kept
		if len(cands) == 0 {
			continue
		}
		resolveImageOwners(cands)

		rotation := doc.Pages[pi].Rotation
		for _, cd := range cands {
			region := Region{
				Page:        page,
				BBox:        cd.bbox,
				Caption:     sortedCaptionLines(doc, cd.caption),
				Labels:      sortedScores(cd.labels),
				Images:      sortedScores(cd.images),
				PassThrough: -1,
				Raster:      clusterImageUnionArea(clusters, cd.clusters) >= rasterImageAreaFraction*cd.bbox.Area(),
			}
			if rotation == 0 && len(region.Images) == 1 && len(region.Labels) == 0 &&
				!clusterSetHasNonRulePath(clusters, cd.clusters) {
				img := doc.Blocks[region.Images[0]]
				if img.Image != nil && img.Image.Upright {
					region.PassThrough = region.Images[0]
				}
			}
			regions = append(regions, region)
		}
	}
	sortRegions(regions)
	return regions
}
