package layout

import (
	"math"
	"sort"
	"strings"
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
	// Measured over all books: Devops diagram pages peak at 231 runes
	// (p77 bullets); the nearest book page with boxed mono labels, llm p146,
	// reaches 321. 280 sits in that gap.
	diagramMaxProseRunes = 280
	// diagramProseSizeTolerance is the size difference (pt) within which two
	// consecutive body lines count as the same text size.
	diagramProseSizeTolerance = 0.5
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
	box   idm.Rect // the enclosing drawn box, used for grid placement
	lines []idm.Block
	col   int
}

// groupDiagramLabels tries to read a same-page mono span as a diagram whose
// labels sit in drawn boxes. It returns one KindCode block per label, with
// each label's own lines kept together and labels ordered in grid reading
// order. ok is false when the span is not a diagram, so the caller falls back
// to the ordinary listing path unchanged.
func groupDiagramLabels(doc idm.Document, blocks []idm.Block, span []int, plan codeAnnotationPlan) ([]idm.Block, bool) {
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
	if pageHasLongProse(blocks, page) {
		return nil, false
	}

	pageArea := doc.Pages[page-1].Width * doc.Pages[page-1].Height
	if pageArea <= 0 {
		return nil, false
	}
	boxes := labelBoxes(doc.Graphics, page, pageArea)
	if len(boxes) == 0 {
		return nil, false
	}

	var labels []*diagramLabel
	byBox := make(map[idm.Rect]*diagramLabel)
	var unboxed []int
	boxed := 0
	for _, idx := range span {
		b := blocks[idx]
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
	out := make([]idm.Block, 0, len(ordered))
	for _, l := range ordered {
		out = append(out, makeDiagramLabelBlock(l))
	}
	return out, true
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
