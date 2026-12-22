package layout

import (
	"math"
	"sort"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/width"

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
	// codeRowWideGapFactor is the minimum ink gap (in em sizes) for a fragment
	// split to be a wide gap. It matches extract's splitRunByGap threshold of
	// 2x Em; narrower separate runs (such as scattered dots) are not split
	// lines and stay untouched. The gap is only tested here; restored spaces
	// come from the character cell grid.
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
	em := codeRunEmSize(lines)
	if em <= 0 {
		return nil
	}
	groups := groupCodeRows(idxs, lines, em)
	if len(groups) == 0 {
		return nil
	}

	graphics := scan.graphicsByPage[page]
	joined := make(map[int]*codeRow)
	for _, g := range groups {
		if len(g.idxs) < 2 {
			continue
		}
		// Every multi-fragment row must qualify. One that does not means a
		// second column or a table, and the whole run stays as it is today.
		row, ok := joinCodeRow(g.idxs, g.lines, graphics, em)
		if !ok {
			return nil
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
	if !codeRowFragmentsQualify(lines) {
		return nil, false
	}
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
		if right.Advance >= codeMinAdvanceFraction*em && right.Advance < advance {
			// Double-width text advances two cells per rune.
			advance = right.Advance
		}
		if advance <= 0 || advance < codeMinAdvanceFraction*em {
			advance = medianValue(lines, func(b idm.Block) float64 { return b.Advance })
			if advance <= 0 || advance < codeMinAdvanceFraction*em {
				return nil, false
			}
		}
		// Restore the gap on the character cell grid: the right fragment's
		// cell column minus the cells the left fragment occupies.
		n := int(math.Round((right.BBox.X0-left.BBox.X0)/advance)) - codeCells(left.Text)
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

// codeRowFragmentsQualify reports whether every fragment after the first
// looks like the continuation of the line to its left: a trailing comment,
// an assignment/arrow operator, a tree-drawing branch, or text following a
// fragment that is nothing but an operator.
func codeRowFragmentsQualify(lines []idm.Block) bool {
	for i := 1; i < len(lines); i++ {
		if !codeRowFragmentQualifies(lines, i) {
			return false
		}
	}
	return true
}

func codeRowFragmentQualifies(lines []idm.Block, i int) bool {
	right := strings.TrimSpace(lines[i].Text)
	if codeRowCommentStart(right) || codeRowOperatorStart(right) {
		return true
	}
	if codeRowTreeStart(right) && codeRowTreeOnlyBefore(lines, i) {
		return true
	}
	return i > 0 && codeRowOperatorOnly(strings.TrimSpace(lines[i-1].Text))
}

// codeRowCommentStart reports a trailing comment. The markers that also open
// other tokens (--flag, ## heading, #include) need a space after them.
func codeRowCommentStart(text string) bool {
	if strings.HasPrefix(text, "//") || strings.HasPrefix(text, "/*") {
		return true
	}
	first, _, _ := strings.Cut(text, " ")
	return first == "#" || first == "--" || first == ";"
}

// codeCells counts the character cells text fills on a monospaced grid.
func codeCells(text string) int {
	n := 0
	for _, r := range text {
		n++
		if k := width.LookupRune(r).Kind(); k == width.EastAsianWide || k == width.EastAsianFullwidth {
			n++
		}
	}
	return n
}

func codeRowOperatorStart(text string) bool {
	for _, op := range []string{":=", "->", "=>", "="} {
		if strings.HasPrefix(text, op) {
			return true
		}
	}
	return false
}

func codeRowOperatorOnly(text string) bool {
	switch text {
	case "=", ":=", "->", "=>":
		return true
	}
	return false
}

func codeRowTreeStart(text string) bool {
	if text == "" {
		return false
	}
	r, _ := utf8.DecodeRuneInString(text)
	return codeRowTreeRune(r)
}

func codeRowTreeOnly(text string) bool {
	text = strings.TrimSpace(text)
	if text == "" {
		return false
	}
	for _, r := range text {
		if !codeRowTreeRune(r) {
			return false
		}
	}
	return true
}

func codeRowTreeOnlyBefore(lines []idm.Block, i int) bool {
	for j := 0; j < i; j++ {
		if !codeRowTreeOnly(lines[j].Text) {
			return false
		}
	}
	return true
}

func codeRowTreeRune(r rune) bool {
	return r >= 0x2500 && r <= 0x257f
}

// sameCodeRowPanel reports whether all fragments sit in one drawn panel, or
// none sits in any panel. It returns the shared panel's graphic indices so
// the between-fragments test can ignore the panel holding them.
func sameCodeRowPanel(lines []idm.Block, graphics []idm.Graphic) (map[int]bool, bool) {
	var common map[int]bool
	sawPanel, sawNone := false, false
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
			sawNone = true
			continue
		}
		sawPanel = true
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
	if sawNone && sawPanel {
		return nil, false
	}
	if !sawPanel {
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
