package layout

import (
	"math"
	"sort"
	"strings"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

// Code row joining thresholds, measured on the six-book corpus.
const (
	// codeRowBaselineFraction is how far apart (as a fraction of the line's
	// em size) two fragments' top edges may sit and still share a baseline.
	// Glyph boxes with descenders drag Y0 down, so the top edge is the stable
	// baseline reference. Target rows differ by at most 0.50 pt; a slightly
	// different baseline is rejected.
	codeRowBaselineFraction = 0.10
	// codeRowMinBaselineTolerance is the smallest baseline tolerance (pt),
	// used for small fonts.
	codeRowMinBaselineTolerance = 0.5
	// codeRowMinSingleShare is the smallest share of the run's other rows
	// that must be single-fragment rows before a row may join. Measured over
	// the books: rejected token/table rows peak at 0.50 (Devops p151) and
	// 0.38 (llm p117), while accepted rows start at 0.67 (Devops p188) and
	// 0.75 (Devops p173). The threshold sits in the 0.50..0.67 gap.
	codeRowMinSingleShare = 0.5
	// codeRowWideGapFactor is the minimum gap (in em sizes) for a fragment
	// split to be a wide gap. It matches extract's splitRunByGap threshold of
	// 2x Em; narrower separate runs (such as llm's scattered dots) are not
	// split lines and stay untouched.
	codeRowWideGapFactor = 2.0
	// codeRowPanelPad is the tolerance (pt) when testing whether a drawn
	// panel holds a fragment.
	codeRowPanelPad = 2.0
	// codeRowGraphicEps keeps a panel edge that only touches a fragment's
	// bbox from counting as lying between fragments.
	codeRowGraphicEps = 0.05
)

// codeRow is one joined row: the original fragments, left to right, and the
// combined line block built from them.
type codeRow struct {
	idxs     []int
	line     idm.Block
	styleIdx int
}

// codeRowUnit is one output line of a listing run: either a single original
// line or a joined row of fragments. styleIdx is the original line whose
// indentation/blank-line style applies.
type codeRowUnit struct {
	idxs     []int
	line     idm.Block
	styleIdx int
}

// planCodeRows finds same-baseline fragment rows in one listing run that may
// be joined into single rows. The returned map points every fragment index of
// a joined row at that row's plan.
func planCodeRows(scan *diagramScan, idxs []int, lines []idm.Block) map[int]*codeRow {
	if scan == nil || len(lines) < 2 {
		return nil
	}
	page := lines[0].Page
	// Book pages carry long prose beside their listings; the corpus books
	// keep their listings byte-identical, so joining is limited to pages
	// without running prose, where the slide listings live.
	if scan.pageHasLongProse(page) {
		return nil
	}

	em := codeRunEmSize(lines)
	if em <= 0 {
		return nil
	}
	groups := groupCodeRows(idxs, lines, em)
	if len(groups) < 2 {
		return nil
	}
	single := 0
	for _, g := range groups {
		if len(g.idxs) == 1 {
			single++
		}
	}
	if single == 0 {
		return nil
	}
	share := float64(single) / float64(len(groups)-1)
	if share <= codeRowMinSingleShare {
		return nil
	}

	graphics := scan.graphicsByPage[page]
	joined := make(map[int]*codeRow)
	for _, g := range groups {
		if len(g.idxs) < 2 {
			continue
		}
		row, ok := joinCodeRow(g.idxs, g.lines, graphics, em)
		if !ok {
			continue
		}
		for _, idx := range row.idxs {
			joined[idx] = row
		}
	}
	if len(joined) == 0 {
		return nil
	}
	return joined
}

// codeRowGroup is one baseline group of a run, ordered left to right.
type codeRowGroup struct {
	idxs  []int
	lines []idm.Block
}

// groupCodeRows groups a run's lines by baseline, top-down, left to right.
func groupCodeRows(idxs []int, lines []idm.Block, em float64) []codeRowGroup {
	order := make([]int, len(lines))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool {
		a, b := lines[order[i]], lines[order[j]]
		if a.BBox.Y1 != b.BBox.Y1 {
			return a.BBox.Y1 > b.BBox.Y1
		}
		return a.BBox.X0 < b.BBox.X0
	})

	var groups []codeRowGroup
	for _, k := range order {
		if n := len(groups); n > 0 && sameCodeRowBaseline(groups[n-1].lines[0], lines[k], em) {
			groups[n-1].idxs = append(groups[n-1].idxs, idxs[k])
			groups[n-1].lines = append(groups[n-1].lines, lines[k])
			continue
		}
		groups = append(groups, codeRowGroup{
			idxs:  []int{idxs[k]},
			lines: []idm.Block{lines[k]},
		})
	}
	for i := range groups {
		sortCodeRowGroup(&groups[i])
	}
	return groups
}

// sortCodeRowGroup orders one baseline group's fragments left to right.
func sortCodeRowGroup(g *codeRowGroup) {
	order := make([]int, len(g.lines))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool {
		return g.lines[order[i]].BBox.X0 < g.lines[order[j]].BBox.X0
	})
	lines := make([]idm.Block, len(order))
	idxs := make([]int, len(order))
	for i, k := range order {
		lines[i] = g.lines[k]
		idxs[i] = g.idxs[k]
	}
	g.lines = lines
	g.idxs = idxs
}

// sameCodeRowBaseline reports whether two fragments sit on one baseline.
// The top edge of a monospaced line is stable for its em size, while the
// bottom edge moves with descenders.
func sameCodeRowBaseline(a, b idm.Block, em float64) bool {
	if em <= 0 {
		return false
	}
	tol := codeRowBaselineFraction * em
	if tol < codeRowMinBaselineTolerance {
		tol = codeRowMinBaselineTolerance
	}
	return math.Abs(a.BBox.Y1-b.BBox.Y1) <= tol
}

// codeRunEmSize is the run's trusted em size. Glyph ink boxes of punctuation
// such as a lone dot have no trusted em size, so the run's median is used
// rather than the tiny ink height; when the whole run lacks one, the fixed
// monospace advance recovers it (advance is about 0.6 em).
func codeRunEmSize(lines []idm.Block) float64 {
	if em := medianValue(lines, func(b idm.Block) float64 { return b.EmSize }); em > 0 {
		return em
	}
	if adv := medianValue(lines, func(b idm.Block) float64 { return b.Advance }); adv > 0 {
		return adv / 0.6
	}
	return medianValue(lines, func(b idm.Block) float64 { return b.FontSize })
}

// joinCodeRow tests the guards for one multi-fragment row and builds its
// combined line block.
func joinCodeRow(idxs []int, lines []idm.Block, graphics []idm.Graphic, em float64) (*codeRow, bool) {
	common, ok := sameCodeRowPanel(lines, graphics)
	if !ok {
		return nil, false
	}
	spaces := make([]int, len(lines)-1)
	for i := 0; i+1 < len(lines); i++ {
		left, right := lines[i], lines[i+1]
		gap := right.BBox.X0 - left.BBox.X1
		if em <= 0 || gap <= codeRowWideGapFactor*em {
			return nil, false
		}
		advance := left.Advance
		if advance <= 0 || advance < codeMinAdvanceFraction*em {
			advance = medianValue(lines, func(b idm.Block) float64 { return b.Advance })
			if advance <= 0 || advance < codeMinAdvanceFraction*em {
				return nil, false
			}
		}
		n := int(math.Round(gap / advance))
		if n < 1 {
			n = 1
		}
		spaces[i] = n
		if codeRowHasGraphicBetween(graphics, common, left, right, lines) {
			return nil, false
		}
	}
	return &codeRow{
		idxs:     append([]int(nil), idxs...),
		line:     joinCodeRowBlock(lines, spaces),
		styleIdx: idxs[0],
	}, true
}

// sameCodeRowPanel reports whether all fragments sit in one drawn panel, or
// none sits in any panel. It returns the shared panel's graphic indices so
// the between-fragments test can ignore the panel holding them.
func sameCodeRowPanel(lines []idm.Block, graphics []idm.Graphic) (map[int]bool, bool) {
	var common map[int]bool
	anyPanel := false
	for _, b := range lines {
		var panels []int
		for gi, g := range graphics {
			if g.Kind != idm.GraphicPath || !g.BBox.Valid() {
				continue
			}
			if rectContainsRect(g.BBox, b.BBox, codeRowPanelPad) {
				panels = append(panels, gi)
			}
		}
		if len(panels) == 0 {
			continue
		}
		anyPanel = true
		if common == nil {
			common = make(map[int]bool, len(panels))
			for _, gi := range panels {
				common[gi] = true
			}
			continue
		}
		for gi := range common {
			found := false
			for _, p := range panels {
				if p == gi {
					found = true
					break
				}
			}
			if !found {
				delete(common, gi)
			}
		}
		if len(common) == 0 {
			return nil, false
		}
	}
	if !anyPanel {
		return nil, true
	}
	return common, true
}

// codeRowHasGraphicBetween reports whether any drawn object other than the
// shared panel crosses the open gap between two fragments at the row's height.
func codeRowHasGraphicBetween(graphics []idm.Graphic, common map[int]bool, left, right idm.Block, row []idm.Block) bool {
	gapX0, gapX1 := left.BBox.X1, right.BBox.X0
	if gapX1 <= gapX0 {
		return true
	}
	rowY0, rowY1 := row[0].BBox.Y0, row[0].BBox.Y1
	for _, b := range row[1:] {
		rowY0 = math.Min(rowY0, b.BBox.Y0)
		rowY1 = math.Max(rowY1, b.BBox.Y1)
	}
	for gi, g := range graphics {
		if common[gi] || !g.BBox.Valid() {
			continue
		}
		gb := g.BBox
		if gb.X1 > gapX0+codeRowGraphicEps && gb.X0 < gapX1-codeRowGraphicEps &&
			gb.Y1 > rowY0+codeRowGraphicEps && gb.Y0 < rowY1-codeRowGraphicEps {
			return true
		}
	}
	return false
}

// joinCodeRowBlock combines one row's fragments with whole-advance spaces
// between them, preserving spans (with a plain span for the gap), links,
// words and the other block fields.
func joinCodeRowBlock(lines []idm.Block, spaces []int) idm.Block {
	joined := lines[0]
	var text strings.Builder
	hasSpans := false
	hasWords := false
	for _, b := range lines {
		if len(b.Spans) > 0 {
			hasSpans = true
		}
		if len(b.Words) > 0 {
			hasWords = true
		}
	}
	var spans []idm.Span
	var words []idm.Word
	for i, b := range lines {
		if i > 0 {
			gap := strings.Repeat(" ", spaces[i-1])
			text.WriteString(gap)
			if hasSpans {
				spans = append(spans, idm.Span{Text: gap})
			}
		}
		text.WriteString(b.Text)
		if hasSpans {
			if len(b.Spans) > 0 {
				spans = append(spans, b.Spans...)
			} else {
				spans = append(spans, idm.Span{Text: b.Text})
			}
		}
		if hasWords {
			words = append(words, b.Words...)
		}
	}
	joined.Text = text.String()
	if hasSpans {
		joined.Spans = spans
	} else {
		joined.Spans = nil
	}
	if hasWords {
		joined.Words = words
	} else {
		joined.Words = nil
	}
	box := lines[0].BBox
	confidence := lines[0].Confidence
	for _, b := range lines[1:] {
		box = unionRect(box, b.BBox)
		confidence = math.Min(confidence, b.Confidence)
	}
	joined.BBox = box
	joined.Confidence = confidence
	joined.FontSize = medianValue(lines, func(b idm.Block) float64 { return b.FontSize })
	joined.EmSize = medianValue(lines, func(b idm.Block) float64 { return b.EmSize })
	joined.Advance = medianValue(lines, func(b idm.Block) float64 { return b.Advance })
	return joined
}

// orderCodeRowUnits collapses the ordered lines of a run into output units:
// joined rows become one unit, other lines stay one unit each.
func orderCodeRowUnits(orderedIdx []int, orderedLines []idm.Block, joined map[int]*codeRow) []codeRowUnit {
	units := make([]codeRowUnit, 0, len(orderedIdx))
	emitted := make(map[*codeRow]bool)
	for i, idx := range orderedIdx {
		row := joined[idx]
		if row == nil {
			units = append(units, codeRowUnit{
				idxs:     []int{idx},
				line:     orderedLines[i],
				styleIdx: idx,
			})
			continue
		}
		if emitted[row] {
			continue
		}
		emitted[row] = true
		units = append(units, codeRowUnit{
			idxs:     append([]int(nil), row.idxs...),
			line:     row.line,
			styleIdx: row.styleIdx,
		})
	}
	return units
}
