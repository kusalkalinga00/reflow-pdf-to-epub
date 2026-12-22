package layout

import (
	"math"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

// Diagram label clustering thresholds.
const (
	// diagramBoxAreaFraction is the largest drawn box, as a fraction of the
	// page area, that can be a label container. Slide backgrounds and code
	// panels cover much more of the page; the Devops label boxes occupy
	// 2.5–9.7% of a 720x405 pt page.
	diagramBoxAreaFraction = 0.10
	// diagramBoxPad is the tolerance (pt) when testing whether a drawn box
	// contains a text line. Box shadows and rounded outlines sit a point or
	// two outside the text bbox.
	diagramBoxPad = 2.0
	// diagramBoxSegments is the segment count of a label box: a closed
	// four-sided path (four sides plus the closing segment). Arrows, rules
	// and other open or many-sided artwork do not qualify.
	diagramBoxSegments = 5
	// diagramMinBoxedFraction is the smallest share of a mono span's lines
	// that must sit inside label boxes before the span is treated as a
	// diagram. Devops diagram pages are at 100%; prose-book listings and
	// tables fall well below.
	diagramMinBoxedFraction = 0.8
	// diagramMaxProseRunes is the longest run of non-monospaced body text a
	// page may carry for its mono blocks to be considered diagram labels.
	// At layout time prose arrives as one block per visual line, so the test
	// sums consecutive same-size lines rather than inspecting single blocks.
	// Measured over all six books: Devops diagram pages peak at 231 runes
	// (p77 bullets); book pages with boxed mono labels reach 321 (llm/LLM299
	// p146), 352 (p132), 498 (p178) and 1446 (p244). The nearest rejected
	// page is 321, leaving a 90-rune gap around 280. A scale-free candidate,
	// counting near-full-width prose lines of one size, did not separate
	// cleanly (Devops p118 has 2 lines at >=60% page width while llm p132
	// and p146 have 3, and at >=50% width both sides reach 3). Runs break at
	// any non-qualifying block (inline monospaced snippets, figures), which
	// can undercount prose, so this is only a coarse safety net. No page in
	// the six books is decided by this guard today: the box, coverage and
	// cluster guards reject every non-Devops page first (llm p146 already
	// fails the 80% boxed rule); it stays for future books.
	diagramMaxProseRunes = 280
	// diagramProseSizeTolerance is the size difference (pt) within which two
	// consecutive body lines count as the same text size.
	diagramProseSizeTolerance = 0.5
	// diagramLabelCentreTolerance (pt) and diagramLabelLeftTolerance (pt) are
	// how far a multi-line label's lines may drift from being centred in
	// their box, or from sharing a left edge, before the label looks like an
	// indented code panel instead of diagram typography. Devops multi-line
	// labels are centred within 1.39 pt (p211/p225) or share x0 within
	// 0.84 pt (p78; p174 is exact).
	diagramLabelCentreTolerance = 2.0
	diagramLabelLeftTolerance   = 1.5
	// diagramConnectorMaxThickness is the largest short side (pt) of a thin
	// drawn path that can be a connector between label boxes. Devops
	// connector shafts are 0.00-0.94 pt thick; separate arrowheads are at
	// least 4.51 pt thick, and stroke-bounds artifacts from scaled form
	// objects are 1.5 pt or more and their ends fall short of the boxes.
	diagramConnectorMaxThickness = 3.0
	// diagramConnectorMinLength is the smallest length (pt) of a connector
	// shaft. Arrowheads and dots are shorter; Devops shafts are at least
	// 28 pt long.
	diagramConnectorMinLength = 8.0
	// diagramConnectorReach is how close (pt) each connector end must come to
	// a label box. Clean Devops shafts touch their boxes within 0.01 pt;
	// scaled-form stroke artifacts stop 3.74-3.85 pt short at the arrowhead,
	// so 2 pt accepts every real link and rejects those artifacts.
	diagramConnectorReach = 2.0
	// diagramConnectorCornerMargin keeps connector ends off label box
	// corners: an end must touch the interior of a side, at least this far
	// (pt) from either corner. Real Devops shafts land on side interiors
	// (tens of points from corners); thin grid border segments meet boxes at
	// corners and are ignored.
	diagramConnectorCornerMargin = 2.0
	// diagramBoxNearAreaFraction is the area tolerance within which two boxes
	// holding a label count as near-equal. Shadow copies have the same area
	// as the real box; the box whose centre best matches the label's lines is
	// preferred.
	diagramBoxNearAreaFraction = 0.02
	// diagramLabelMaxPitchFactor bounds the vertical baseline pitch between a
	// multi-line label's own lines relative to its line size. Devops labels
	// peak at 1.80x em size (p78); the 2.5x limit leaves room for them while
	// rejecting code panels with blank-line gaps, whose missing line would
	// otherwise be dropped.
	diagramLabelMaxPitchFactor = 2.5
	// diagramRowOverlapFraction is the vertical overlap, as a fraction of the
	// shorter box, above which two label boxes share a grid row.
	diagramRowOverlapFraction = 0.15
	// diagramColumnCentreFraction is the x distance, as a fraction of the
	// median label width, within which two label centres share a grid column.
	diagramColumnCentreFraction = 0.15
	// diagramColumnMinTolerance is the smallest x distance (pt) within which
	// two label centres still share a grid column.
	diagramColumnMinTolerance = 8.0
)

// diagramLabel is one label cluster: the lines enclosed by one drawn box.
type diagramLabel struct {
	box   idm.Rect   // the enclosing drawn box, used for grid placement
	match []idm.Rect // near-coincident boxes holding the same lines (shadows)
	lines []idm.Block
	col   int
}

// diagramScan caches page-level lookups shared by every mono span in one
// GroupCode pass, so a page's prose and graphics are not rescanned once per
// span.
type diagramScan struct {
	blocks         []idm.Block
	graphicsByPage map[int][]idm.Graphic
	proseByPage    map[int]bool
}

func newDiagramScan(doc idm.Document) *diagramScan {
	s := &diagramScan{
		blocks:         doc.Blocks,
		graphicsByPage: make(map[int][]idm.Graphic),
		proseByPage:    make(map[int]bool),
	}
	for _, g := range doc.Graphics {
		s.graphicsByPage[g.Page] = append(s.graphicsByPage[g.Page], g)
	}
	return s
}

func (s *diagramScan) pageHasLongProse(page int) bool {
	if v, ok := s.proseByPage[page]; ok {
		return v
	}
	v := pageHasLongProse(s.blocks, page)
	s.proseByPage[page] = v
	return v
}

// groupDiagramLabels tries to read a same-page mono span as a diagram whose
// labels sit in drawn boxes. It returns one KindCode block per label, with
// each label's own lines kept together and labels ordered in grid reading
// order. ok is false when the span is not a diagram, so the caller falls back
// to the ordinary listing path unchanged.
func groupDiagramLabels(doc idm.Document, scan *diagramScan, span []int, plan codeAnnotationPlan) ([]idm.Block, bool) {
	blocks := scan.blocks
	if len(span) < 2 {
		return nil, false
	}
	page := blocks[span[0]].Page
	if page < 1 || page > len(doc.Pages) {
		return nil, false
	}
	// Margin-note annotations are a listing feature; do not restructure a
	// span whose annotations are already planned.
	for _, idx := range span {
		if len(plan.byAnchor[idx]) > 0 {
			return nil, false
		}
	}
	if scan.pageHasLongProse(page) {
		return nil, false
	}

	pageArea := doc.Pages[page-1].Width * doc.Pages[page-1].Height
	if pageArea <= 0 {
		return nil, false
	}
	boxes := labelBoxes(scan.graphicsByPage[page], page, pageArea)

	var labels []*diagramLabel
	byBox := make(map[idm.Rect]*diagramLabel)
	var unboxed []int
	boxed := 0
	for _, idx := range span {
		b := blocks[idx]
		// Every line of a label must pick the same box, so ties keep the first
		// one listed; diagramRefineLabelBox then replaces a shadow copy using
		// the whole label.
		best := -1
		bestArea := math.Inf(1)
		for i, r := range boxes {
			if !rectContainsRect(r, b.BBox, diagramBoxPad) {
				continue
			}
			if a := r.Area(); a < bestArea {
				best, bestArea = i, a
			}
		}
		if best < 0 {
			unboxed = append(unboxed, idx)
			continue
		}
		boxed++
		r := boxes[best]
		l := byBox[r]
		if l == nil {
			l = &diagramLabel{box: r}
			byBox[r] = l
			labels = append(labels, l)
		}
		l.lines = append(l.lines, b)
	}
	if float64(boxed) < diagramMinBoxedFraction*float64(len(span)) || len(labels) < 2 {
		return nil, false
	}
	for _, l := range labels {
		diagramRefineLabelBox(boxes, l)
	}
	labels = mergeShadowSplitLabels(boxes, labels)
	if len(labels) < 2 {
		return nil, false
	}
	for _, l := range labels {
		if !diagramLabelOrderedLines(l) {
			return nil, false
		}
	}
	// A few lines may sit just outside their label boxes (up to the unboxed
	// share allowed above). Keep each as its own single-line label so no
	// source line is dropped and it still joins the grid in reading order.
	for _, idx := range unboxed {
		b := blocks[idx]
		labels = append(labels, &diagramLabel{
			box:   b.BBox,
			lines: []idm.Block{b},
		})
	}

	ordered := orderDiagramLabels(labels)
	if len(unboxed) == 0 {
		if chain, ok := diagramChainOrder(ordered, scan.graphicsByPage[page], page); ok {
			ordered = chain
		}
	}
	out := make([]idm.Block, 0, len(ordered))
	for _, l := range ordered {
		out = append(out, makeDiagramLabelBlock(l))
	}
	return out, true
}

// diagramLabelOrderedLines reports whether the lines of a label sit like
// diagram typography in their box: centred on the box, or sharing a left
// edge with no vertical gap clearly wider than the label's own line pitch. No
// line may carry leading whitespace in its text. A listing panel whose
// indented code lines, leading spaces or blank-line gaps are neither centred
// nor plain labels would lose that formatting if split into labels, so the
// span stays on the ordinary listing path.
func diagramLabelOrderedLines(l *diagramLabel) bool {
	if len(l.lines) < 2 {
		return true
	}
	sorted := append([]idm.Block(nil), l.lines...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].BBox.Y0 != sorted[j].BBox.Y0 {
			return sorted[i].BBox.Y0 > sorted[j].BBox.Y0
		}
		return sorted[i].BBox.X0 < sorted[j].BBox.X0
	})
	for _, b := range sorted {
		if diagramLineHasLeadingSpace(b) {
			return false
		}
	}
	wideGap := false
	for i := 1; i < len(sorted); i++ {
		pitch := sorted[i-1].BBox.Y0 - sorted[i].BBox.Y0
		if pitch <= 0 {
			continue
		}
		size := math.Max(diagramLabelLineSize(sorted[i-1]), diagramLabelLineSize(sorted[i]))
		if size > 0 && pitch > diagramLabelMaxPitchFactor*size {
			wideGap = true
		}
	}
	boxCentre := (l.box.X0 + l.box.X1) / 2
	minX0, maxX0 := math.Inf(1), math.Inf(-1)
	centred := true
	for _, b := range sorted {
		lineCentre := (b.BBox.X0 + b.BBox.X1) / 2
		if math.Abs(lineCentre-boxCentre) > diagramLabelCentreTolerance {
			centred = false
		}
		minX0 = math.Min(minX0, b.BBox.X0)
		maxX0 = math.Max(maxX0, b.BBox.X0)
	}
	return centred || (!wideGap && maxX0-minX0 <= diagramLabelLeftTolerance)
}

func diagramLineHasLeadingSpace(b idm.Block) bool {
	if b.Text == "" {
		return false
	}
	r, _ := utf8.DecodeRuneInString(b.Text)
	return unicode.IsSpace(r)
}

// diagramLabelLineSize is the line size used for a label's own line pitch:
// the largest of its trusted em size, ink font size and box height.
func diagramLabelLineSize(b idm.Block) float64 {
	size := b.BBox.Height()
	if b.EmSize > size {
		size = b.EmSize
	}
	if b.FontSize > size {
		size = b.FontSize
	}
	return size
}

// diagramRefineLabelBox updates a grouped label to the best box holding all
// of its lines: the smallest area, with near-equal areas broken by the box
// whose centre is closest to the union of the label's lines. That keeps a
// shadow copy listed before the real box from becoming the label's box.
func diagramRefineLabelBox(boxes []idm.Rect, l *diagramLabel) {
	if len(l.lines) == 0 {
		return
	}
	union := l.lines[0].BBox
	for _, b := range l.lines[1:] {
		union = unionRect(union, b.BBox)
	}
	minArea := math.Inf(1)
	for _, r := range boxes {
		if !diagramBoxHoldsLines(r, l.lines) {
			continue
		}
		if a := r.Area(); a < minArea {
			minArea = a
		}
	}
	if math.IsInf(minArea, 1) {
		return
	}
	limit := minArea * (1 + diagramBoxNearAreaFraction)
	var best idm.Rect
	bestDist := math.Inf(1)
	l.match = l.match[:0]
	for _, r := range boxes {
		if !diagramBoxHoldsLines(r, l.lines) || r.Area() > limit {
			continue
		}
		l.match = append(l.match, r)
		d := diagramBoxCentreDistSq(r, union)
		if d < bestDist || (d == bestDist && diagramRectLess(r, best)) {
			best, bestDist = r, d
		}
	}
	l.box = best
}

// mergeShadowSplitLabels joins labels that share a matching box. A shadow copy
// can hold only some lines of a label near the box edge, which leaves the
// label's lines in two clusters until the real box brings them together.
func mergeShadowSplitLabels(boxes []idm.Rect, labels []*diagramLabel) []*diagramLabel {
	var out []*diagramLabel
	for _, l := range labels {
		i := slices.IndexFunc(out, func(o *diagramLabel) bool {
			return slices.ContainsFunc(l.match, func(r idm.Rect) bool { return slices.Contains(o.match, r) })
		})
		if i < 0 {
			out = append(out, l)
			continue
		}
		out[i].lines = append(out[i].lines, l.lines...)
		diagramRefineLabelBox(boxes, out[i])
	}
	return out
}

func diagramBoxHoldsLines(r idm.Rect, lines []idm.Block) bool {
	for _, b := range lines {
		if !rectContainsRect(r, b.BBox, diagramBoxPad) {
			return false
		}
	}
	return true
}

func diagramBoxCentreDistSq(r, inner idm.Rect) float64 {
	dx := (r.X0+r.X1)/2 - (inner.X0+inner.X1)/2
	dy := (r.Y0+r.Y1)/2 - (inner.Y0+inner.Y1)/2
	return dx*dx + dy*dy
}

func diagramRectLess(a, b idm.Rect) bool {
	if a.X0 != b.X0 {
		return a.X0 < b.X0
	}
	if a.Y0 != b.Y0 {
		return a.Y0 < b.Y0
	}
	if a.X1 != b.X1 {
		return a.X1 < b.X1
	}
	return a.Y1 < b.Y1
}

// pageHasLongProse reports whether a page carries running prose, judged by
// the total text of consecutive same-size body lines. At layout time prose
// arrives as one block per visual line, so a single-block length test would
// let ordinary book paragraphs through; summing a paragraph-sized run keeps
// diagram slides (titles, short bullets and captions) below the threshold.
func pageHasLongProse(blocks []idm.Block, page int) bool {
	runRunes := 0
	runSize := 0.0
	for _, b := range blocks {
		if b.Page != page {
			runRunes = 0
			runSize = 0
			continue
		}
		if !isProseLine(b) {
			runRunes = 0
			runSize = 0
			continue
		}
		size := proseLineSize(b)
		if runRunes > 0 && size > 0 && runSize > 0 &&
			math.Abs(size-runSize) <= diagramProseSizeTolerance {
			runRunes += utf8.RuneCountInString(strings.TrimSpace(b.Text))
		} else {
			runRunes = utf8.RuneCountInString(strings.TrimSpace(b.Text))
			runSize = size
		}
		if runRunes > diagramMaxProseRunes {
			return true
		}
	}
	return false
}

// isProseLine reports whether b can be a line of body prose: a non-monospaced
// paragraph, heading or list line in the content flow.
func isProseLine(b idm.Block) bool {
	if b.Mono || b.Kind.IsFurniture() {
		return false
	}
	switch b.Kind {
	case idm.KindParagraph, idm.KindHeading, idm.KindList:
		return true
	}
	return false
}

// proseLineSize is the text size used to group consecutive prose lines,
// preferring the trusted em size and falling back to the ink font size.
func proseLineSize(b idm.Block) float64 {
	if b.EmSize > 0 {
		return b.EmSize
	}
	return b.FontSize
}

// labelBoxes returns the candidate label containers on one page: filled,
// uncurved, closed four-sided drawn paths no larger than
// diagramBoxAreaFraction of the page. Stroked-only rules, arrows and table
// artwork do not qualify.
func labelBoxes(graphics []idm.Graphic, page int, pageArea float64) []idm.Rect {
	var out []idm.Rect
	for _, g := range graphics {
		if g.Page != page || g.Kind != idm.GraphicPath {
			continue
		}
		if !g.Filled || g.Curved || g.Segments != diagramBoxSegments {
			continue
		}
		r := g.BBox
		if !r.Valid() || r.Width() <= 0 || r.Height() <= 0 {
			continue
		}
		if r.Area() > diagramBoxAreaFraction*pageArea {
			continue
		}
		out = append(out, r)
	}
	return out
}

func rectContainsRect(outer, inner idm.Rect, pad float64) bool {
	return outer.X0 <= inner.X0+pad && outer.X1 >= inner.X1-pad &&
		outer.Y0 <= inner.Y0+pad && outer.Y1 >= inner.Y1-pad
}

// orderDiagramLabels places label boxes in grid reading order: columns by
// x-centre within a tolerance scaled to the median label width, and rows by
// vertical overlap. A grid taller than it is wide reads column by column,
// top-down within each column; otherwise it reads row by row, left to right
// within each row.
func orderDiagramLabels(labels []*diagramLabel) []*diagramLabel {
	if len(labels) == 0 {
		return nil
	}

	widths := make([]float64, len(labels))
	for i, l := range labels {
		widths[i] = l.box.Width()
	}
	sort.Float64s(widths)
	tol := math.Max(diagramColumnMinTolerance, diagramColumnCentreFraction*widths[len(widths)/2])

	byCentre := append([]*diagramLabel(nil), labels...)
	sort.SliceStable(byCentre, func(i, j int) bool {
		ci, cj := labelCentreX(byCentre[i]), labelCentreX(byCentre[j])
		if ci != cj {
			return ci < cj
		}
		return labelBoxLess(byCentre[i], byCentre[j])
	})
	type colGroup struct {
		centre float64
		labels []*diagramLabel
	}
	var cols []colGroup
	for _, l := range byCentre {
		c := labelCentreX(l)
		if n := len(cols); n > 0 && math.Abs(c-cols[n-1].centre) <= tol {
			cols[n-1].labels = append(cols[n-1].labels, l)
		} else {
			cols = append(cols, colGroup{centre: c, labels: []*diagramLabel{l}})
		}
	}
	for ci := range cols {
		for _, l := range cols[ci].labels {
			l.col = ci
		}
	}

	// Rows are clusters of boxes whose vertical extents overlap noticeably.
	byTop := append([]*diagramLabel(nil), labels...)
	sort.SliceStable(byTop, func(i, j int) bool { return diagramTopDown(byTop[i], byTop[j]) })
	var rows [][]*diagramLabel
	for _, l := range byTop {
		placed := false
		for ri := range rows {
			for _, other := range rows[ri] {
				overlap := math.Min(l.box.Y1, other.box.Y1) - math.Max(l.box.Y0, other.box.Y0)
				shorter := math.Min(l.box.Height(), other.box.Height())
				if shorter > 0 && overlap > diagramRowOverlapFraction*shorter {
					rows[ri] = append(rows[ri], l)
					placed = true
					break
				}
			}
			if placed {
				break
			}
		}
		if !placed {
			rows = append(rows, []*diagramLabel{l})
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		ti, tj := diagramRowTop(rows[i]), diagramRowTop(rows[j])
		if ti != tj {
			return ti > tj
		}
		return diagramRowLeft(rows[i]) < diagramRowLeft(rows[j])
	})

	var ordered []*diagramLabel
	if len(rows) > len(cols) {
		for _, col := range cols {
			ls := append([]*diagramLabel(nil), col.labels...)
			sort.SliceStable(ls, func(i, j int) bool { return diagramTopDown(ls[i], ls[j]) })
			ordered = append(ordered, ls...)
		}
		return ordered
	}
	for _, row := range rows {
		ls := append([]*diagramLabel(nil), row...)
		sort.SliceStable(ls, func(i, j int) bool {
			if ls[i].col != ls[j].col {
				return ls[i].col < ls[j].col
			}
			return diagramTopDown(ls[i], ls[j])
		})
		ordered = append(ordered, ls...)
	}
	return ordered
}

func labelCentreX(l *diagramLabel) float64 {
	return (l.box.X0 + l.box.X1) / 2
}

// diagramTopDown orders labels top-down, then left to right.
func diagramTopDown(a, b *diagramLabel) bool {
	if a.box.Y1 != b.box.Y1 {
		return a.box.Y1 > b.box.Y1
	}
	if a.box.X0 != b.box.X0 {
		return a.box.X0 < b.box.X0
	}
	return labelBoxLess(a, b)
}

// labelBoxLess is a deterministic tie-breaker for labels with equal centres.
func labelBoxLess(a, b *diagramLabel) bool {
	if a.box.X0 != b.box.X0 {
		return a.box.X0 < b.box.X0
	}
	if a.box.Y1 != b.box.Y1 {
		return a.box.Y1 > b.box.Y1
	}
	if a.box.Y0 != b.box.Y0 {
		return a.box.Y0 < b.box.Y0
	}
	return a.box.X1 < b.box.X1
}

func diagramRowTop(row []*diagramLabel) float64 {
	top := row[0].box.Y1
	for _, l := range row[1:] {
		if l.box.Y1 > top {
			top = l.box.Y1
		}
	}
	return top
}

func diagramRowLeft(row []*diagramLabel) float64 {
	left := row[0].box.X0
	for _, l := range row[1:] {
		if l.box.X0 < left {
			left = l.box.X0
		}
	}
	return left
}

// diagramPoint is one connector end in PDF user space.
type diagramPoint struct {
	x, y float64
}

// diagramChainOrder follows connectors between label boxes when they join
// every label into one simple chain. grid is the labels in grid reading
// order; the returned slice is the chain read from the endpoint that comes
// first in grid order. ok is false when the connectors do not form one
// simple, connected chain without branches or cycles, in which case the
// caller keeps the grid order. Arrowhead direction is not read: the chain is
// always read from the grid-first end, whatever way the arrowheads point.
func diagramChainOrder(grid []*diagramLabel, graphics []idm.Graphic, page int) ([]*diagramLabel, bool) {
	n := len(grid)
	if n < 2 {
		return nil, false
	}
	adj := make([][]int, n)
	seen := make(map[[2]int]struct{})
	for _, g := range graphics {
		if g.Page != page || g.Kind != idm.GraphicPath {
			continue
		}
		a, b, thin := diagramConnectorEnds(g.BBox)
		if !thin {
			continue
		}
		ia, okA := diagramEndLabel(grid, a)
		if !okA {
			continue
		}
		ib, okB := diagramEndLabel(grid, b)
		if !okB || ia == ib {
			continue
		}
		// A shaft passing through the interior of another label box is not
		// a connector between its own endpoints: a header rule or long arrow
		// crossing a box in between would otherwise link across the row.
		throughOther := false
		for k, l := range grid {
			if k == ia || k == ib {
				continue
			}
			// A real crossing hits every copy of the box; touching only a
			// shadow does not count.
			if !slices.ContainsFunc(l.match, func(r idm.Rect) bool { return !g.BBox.Intersects(r) }) {
				throughOther = true
				break
			}
		}
		if throughOther {
			continue
		}
		if ia > ib {
			ia, ib = ib, ia
		}
		link := [2]int{ia, ib}
		if _, dup := seen[link]; dup {
			continue
		}
		seen[link] = struct{}{}
		adj[ia] = append(adj[ia], ib)
		adj[ib] = append(adj[ib], ia)
	}
	return diagramSimpleChain(grid, adj)
}

// diagramConnectorEnds returns the two ends of a thin drawn path, or false
// when the path is too thick or too short to be a connector shaft. Only the
// path's bounding box is available here, so a shaft must be axis-aligned:
// its ends are the midpoints of the short sides.
func diagramConnectorEnds(r idm.Rect) (diagramPoint, diagramPoint, bool) {
	if !r.Valid() {
		return diagramPoint{}, diagramPoint{}, false
	}
	w, h := r.Width(), r.Height()
	if math.Min(w, h) > diagramConnectorMaxThickness {
		return diagramPoint{}, diagramPoint{}, false
	}
	if math.Max(w, h) < diagramConnectorMinLength {
		return diagramPoint{}, diagramPoint{}, false
	}
	if w >= h {
		midY := (r.Y0 + r.Y1) / 2
		return diagramPoint{r.X0, midY}, diagramPoint{r.X1, midY}, true
	}
	midX := (r.X0 + r.X1) / 2
	return diagramPoint{midX, r.Y0}, diagramPoint{midX, r.Y1}, true
}

// diagramEndLabel returns the label whose box side interior comes within
// connector reach of p, with corners excluded. Ties keep the earlier grid
// label.
func diagramEndLabel(grid []*diagramLabel, p diagramPoint) (int, bool) {
	best := -1
	bestDist := math.Inf(1)
	for i, l := range grid {
		boxes := l.match
		if len(boxes) == 0 {
			boxes = []idm.Rect{l.box}
		}
		for _, r := range boxes {
			d, ok := diagramSideAttachment(r, p)
			if !ok || d > diagramConnectorReach {
				continue
			}
			if d < bestDist {
				best, bestDist = i, d
			}
		}
	}
	if best < 0 {
		return 0, false
	}
	return best, true
}

// diagramSideAttachment returns the distance from p to the nearest side of r
// whose interior excludes the corners by diagramConnectorCornerMargin. A
// point near a corner or beyond the side's span does not attach.
func diagramSideAttachment(r idm.Rect, p diagramPoint) (float64, bool) {
	margin := diagramConnectorCornerMargin
	best := math.Inf(1)
	if r.Height() > 2*margin && p.y >= r.Y0+margin && p.y <= r.Y1-margin {
		best = math.Min(best, math.Abs(p.x-r.X0))
		best = math.Min(best, math.Abs(p.x-r.X1))
	}
	if r.Width() > 2*margin && p.x >= r.X0+margin && p.x <= r.X1-margin {
		best = math.Min(best, math.Abs(p.y-r.Y0))
		best = math.Min(best, math.Abs(p.y-r.Y1))
	}
	if math.IsInf(best, 1) {
		return 0, false
	}
	return best, true
}

// diagramSimpleChain reports whether adj is one simple path over every label:
// n-1 links, two degree-1 ends, every other label degree 2, and a walk from
// the earlier end in grid order visiting all n labels. grid indices are grid
// reading positions, so the numerically smaller endpoint is the one that
// comes first in grid order.
func diagramSimpleChain(grid []*diagramLabel, adj [][]int) ([]*diagramLabel, bool) {
	n := len(adj)
	links := 0
	ends := make([]int, 0, 2)
	for i, nb := range adj {
		links += len(nb)
		switch len(nb) {
		case 0:
			return nil, false
		case 1:
			ends = append(ends, i)
		case 2:
		default:
			return nil, false
		}
	}
	if links != 2*(n-1) || len(ends) != 2 {
		return nil, false
	}
	start := ends[0]
	if ends[1] < start {
		start = ends[1]
	}
	order := make([]*diagramLabel, 0, n)
	prev, cur := -1, start
	for {
		order = append(order, grid[cur])
		next := -1
		for _, nb := range adj[cur] {
			if nb != prev {
				next = nb
				break
			}
		}
		if next < 0 {
			break
		}
		prev, cur = cur, next
	}
	if len(order) != n {
		return nil, false
	}
	return order, true
}

// makeDiagramLabelBlock joins one label's lines top-down into a KindCode block.
// No x-offset indentation is added: the label's lines are already the whole
// label, and indenting them by their position in the diagram only adds leading
// whitespace once the labels are read one at a time.
func makeDiagramLabelBlock(l *diagramLabel) idm.Block {
	lines := append([]idm.Block(nil), l.lines...)
	sort.SliceStable(lines, func(i, j int) bool {
		if lines[i].BBox.Y0 != lines[j].BBox.Y0 {
			return lines[i].BBox.Y0 > lines[j].BBox.Y0
		}
		return lines[i].BBox.X0 < lines[j].BBox.X0
	})
	first := lines[0]
	box := first.BBox
	confidence := first.Confidence
	for _, b := range lines[1:] {
		box = unionRect(box, b.BBox)
		confidence = math.Min(confidence, b.Confidence)
	}
	var text strings.Builder
	for i, b := range lines {
		if i > 0 {
			text.WriteByte('\n')
		}
		text.WriteString(strings.TrimSpace(b.Text))
	}
	return idm.Block{
		Kind:       idm.KindCode,
		Text:       text.String(),
		Page:       first.Page,
		BBox:       box,
		Confidence: confidence,
		FontSize:   medianValue(lines, func(b idm.Block) float64 { return b.FontSize }),
		Mono:       true,
		EmSize:     medianValue(lines, func(b idm.Block) float64 { return b.EmSize }),
		Advance:    medianValue(lines, func(b idm.Block) float64 { return b.Advance }),
		Column:     first.Column,
	}
}
