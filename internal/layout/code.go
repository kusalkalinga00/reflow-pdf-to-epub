package layout

import (
	"math"
	"sort"
	"strings"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

// Code grouping thresholds, relative to a run's median line pitch.
const (
	// codePitchBreak is the largest consecutive pitch that still belongs to
	// the same run. A larger gap is a separate listing.
	codePitchBreak = 2.5
	// codeBlankGap is the pitch above which the gap stands for a blank line
	// in the source listing.
	codeBlankGap = 1.6
	// codeMinAdvanceFraction is the smallest plausible advance as a fraction
	// of the line's em size (or ink font size when no em size is known).
	// Rotated or heavily scaled labels can report a near-zero advance, which
	// would turn a few points of x offset into millions of spaces.
	codeMinAdvanceFraction = 0.25
	// codeMaxIndent caps a single line's recovered indentation as a final
	// safety net against bad geometry.
	codeMaxIndent = 200
)

// GroupCode turns consecutive monospaced line blocks into verbatim code blocks.
//
// Extraction emits one block per visual line, and a code listing is a run of
// those lines on one page and column. Every run, including a single line,
// becomes a KindCode block so its indentation and line breaks survive into the
// EPUB. Non-monospaced blocks are never consumed, and reading order is
// otherwise unchanged.
func GroupCode(doc idm.Document) idm.Document {
	blocks := doc.Blocks
	plan := detectCodeAnnotations(doc)
	scan := newDiagramScan(doc)

	kept := make([]int, 0, len(blocks))
	for i := range blocks {
		if plan.skip[i] {
			continue
		}
		kept = append(kept, i)
	}

	out := make([]idm.Block, 0, len(kept))
	for pos := 0; pos < len(kept); {
		idx := kept[pos]
		if !isCodeLine(blocks[idx]) {
			out = append(out, blocks[idx])
			pos++
			continue
		}

		// A diagram's labels may be split across layout columns, so consider
		// the whole contiguous same-page mono span before column grouping.
		spanEnd := pos + 1
		for spanEnd < len(kept) {
			next := kept[spanEnd]
			if !isCodeLine(blocks[next]) || blocks[next].Page != blocks[idx].Page {
				break
			}
			spanEnd++
		}
		if spanEnd > pos+1 {
			if diagram, ok := groupDiagramLabels(doc, scan, kept[pos:spanEnd], plan); ok {
				out = append(out, diagram...)
				pos = spanEnd
				continue
			}
		}

		start := pos
		pos++
		for pos < len(kept) {
			next := kept[pos]
			if !isCodeLine(blocks[next]) ||
				blocks[next].Page != blocks[idx].Page ||
				blocks[next].Column != blocks[idx].Column {
				break
			}
			pos++
		}
		out = append(out, annotateCodeRuns(blocks, kept[start:pos], plan, scan)...)
	}

	return doc.WithBlocks(out)
}

// annotateCodeRuns splits one consecutive same-page, same-column monospaced
// sequence into runs, builds each KindCode block and attaches any planned
// annotations whose anchor line belongs to that run.
func annotateCodeRuns(blocks []idm.Block, idxs []int, plan codeAnnotationPlan, scan *diagramScan) []idm.Block {
	if len(idxs) == 0 {
		return nil
	}
	lines := make([]idm.Block, len(idxs))
	for i, idx := range idxs {
		lines[i] = blocks[idx]
	}
	breaks := codeRunBreakPositions(idxs, lines)

	var out []idm.Block
	appendRun := func(subIdx []int, subLines []idm.Block) {
		styles := codeLineStyles(blocks, subIdx)
		orderedIdx, orderedLines := orderCodeLines(subIdx, subLines)
		joined := planCodeRows(scan, subIdx, subLines)
		units := orderCodeRowUnits(orderedIdx, orderedLines, joined)
		styleIdx := make([]int, len(units))
		unitLines := make([]idm.Block, len(units))
		for i, unit := range units {
			styleIdx[i] = unit.styleIdx
			unitLines[i] = unit.line
		}
		code, nums := makeStyledCodeBlock(styleIdx, unitLines, styles)
		type attachedAnnotation struct {
			ann  idm.CodeAnnotation
			topY float64
			topX float64
		}
		var items []attachedAnnotation
		for i, unit := range units {
			for _, blockIdx := range unit.idxs {
				for _, item := range plan.byAnchor[blockIdx] {
					items = append(items, attachedAnnotation{
						ann:  idm.CodeAnnotation{Line: nums[i], Text: item.text},
						topY: item.topY,
						topX: item.topX,
					})
				}
			}
		}
		if len(items) > 0 {
			sort.SliceStable(items, func(i, j int) bool {
				if items[i].topY != items[j].topY {
					return items[i].topY > items[j].topY
				}
				return items[i].topX < items[j].topX
			})
			anns := make([]idm.CodeAnnotation, len(items))
			for i, item := range items {
				anns[i] = item.ann
			}
			code.Annotations = anns
		}
		out = append(out, code)
	}

	start := 0
	for _, b := range breaks {
		appendRun(idxs[start:b], lines[start:b])
		start = b
	}
	appendRun(idxs[start:], lines[start:])
	return out
}

// codeRunBreakPositions returns the positions where a code segment splits into
// separate runs. Pitch breaks are judged inside each originally contiguous
// chunk, so a wide first gap that was part of an intact baseline chunk cannot
// split it after annotation blocks have been absorbed.
func codeRunBreakPositions(idxs []int, lines []idm.Block) []int {
	var breaks []int
	for start := 0; start < len(idxs); {
		end := start + 1
		for end < len(idxs) && idxs[end] == idxs[end-1]+1 {
			end++
		}
		chunk := lines[start:end]
		median := medianPitch(chunk)
		for j := 1; j < len(chunk); j++ {
			if pitchBreakAt(chunk, j, median) {
				breaks = append(breaks, start+j)
			}
		}
		start = end
	}
	return breaks
}

// orderCodeLines puts the lines of a run in top-down source order within
// their column, keeping side-by-side fragments on one baseline ordered left
// to right. A run with staggered lines, which overlap vertically without
// sharing a baseline, is a diagram set in a monospaced font rather than a
// listing: a top-down sort would interleave its columns, so its source order
// is kept.
func orderCodeLines(idxs []int, lines []idm.Block) ([]int, []idm.Block) {
	if staggeredCodeLines(lines) {
		return idxs, lines
	}
	type item struct {
		idx  int
		line idm.Block
	}
	items := make([]item, len(idxs))
	for i := range idxs {
		items[i] = item{idx: idxs[i], line: lines[i]}
	}
	sort.SliceStable(items, func(i, j int) bool {
		return items[i].line.BBox.Y0 > items[j].line.BBox.Y0
	})
	const baselineTolerance = 1.0
	var rows [][]item
	for _, it := range items {
		if n := len(rows); n > 0 {
			row := rows[n-1]
			if math.Abs(it.line.BBox.Y0-row[0].line.BBox.Y0) <= baselineTolerance {
				rows[n-1] = append(row, it)
				continue
			}
		}
		rows = append(rows, []item{it})
	}
	outIdx := make([]int, 0, len(items))
	outLines := make([]idm.Block, 0, len(items))
	for _, row := range rows {
		sort.SliceStable(row, func(i, j int) bool {
			return row[i].line.BBox.X0 < row[j].line.BBox.X0
		})
		for _, it := range row {
			outIdx = append(outIdx, it.idx)
			outLines = append(outLines, it.line)
		}
	}
	return outIdx, outLines
}

// staggeredCodeLines reports whether two lines overlap vertically by more
// than a third of the shorter line's height while their baselines differ.
// Lines of a listing either share a row or stack without real overlap.
func staggeredCodeLines(lines []idm.Block) bool {
	const baselineTolerance = 1.0
	for i, a := range lines {
		for _, b := range lines[i+1:] {
			if math.Abs(a.BBox.Y0-b.BBox.Y0) <= baselineTolerance {
				continue
			}
			overlap := math.Min(a.BBox.Y1, b.BBox.Y1) - math.Max(a.BBox.Y0, b.BBox.Y0)
			if overlap > staggerOverlapFraction*math.Min(a.BBox.Height(), b.BBox.Height()) {
				return true
			}
		}
	}
	return false
}

// staggerOverlapFraction is the vertical overlap, as a fraction of the
// shorter line's height, above which two lines on different baselines are
// staggered diagram labels.
const staggerOverlapFraction = 0.3

// pitchBreakAt reports whether the gap before lines[i] separates two runs.
// A gap that has another line of the same segment vertically inside it is not
// a real break: the lines arrived out of vertical order, as happens when
// layout interleaves margin notes with the code they annotate.
func pitchBreakAt(lines []idm.Block, i int, median float64) bool {
	if i <= 0 || i >= len(lines) || median <= 0 {
		return false
	}
	if linePitch(lines[i-1], lines[i]) <= codePitchBreak*median {
		return false
	}
	return !lineBetween(lines, i)
}

// lineBetween reports whether any other line of the segment has its baseline
// between the previous line's baseline and lines[i]'s baseline.
func lineBetween(lines []idm.Block, i int) bool {
	upper := lines[i-1].BBox.Y0
	lower := lines[i].BBox.Y0
	for j, line := range lines {
		if j == i-1 || j == i {
			continue
		}
		y := line.BBox.Y0
		if y < upper && y > lower {
			return true
		}
	}
	return false
}

// codeLineStyle is how one source line is rendered in its code block: its
// leading indentation and whether a blank line precedes it.
type codeLineStyle struct {
	prefix      string
	blankBefore bool
}

// codeLineStyles computes the indentation and blank-line style of every line
// in idxs. Lines separated by an annotation block belonged to separate code
// blocks before annotations were absorbed; each original chunk keeps its own
// pitch and blank-line rules, but indentation is measured from the left edge
// of the whole listing, so a chunk that starts inside a nested block keeps
// its indent once the chunks are joined.
func codeLineStyles(blocks []idm.Block, idxs []int) map[int]codeLineStyle {
	styles := make(map[int]codeLineStyle, len(idxs))
	if len(idxs) == 0 {
		return styles
	}
	listingMinX0 := blocks[idxs[0]].BBox.X0
	for _, idx := range idxs[1:] {
		listingMinX0 = math.Min(listingMinX0, blocks[idx].BBox.X0)
	}
	start := 0
	for i := 1; i <= len(idxs); i++ {
		if i == len(idxs) || idxs[i] != idxs[i-1]+1 {
			styleOriginalChunk(blocks, idxs[start:i], listingMinX0, styles)
			start = i
		}
	}
	return styles
}

// styleOriginalChunk renders one run of originally adjacent code lines with
// the same pitch splitting as codeRuns/makeCodeBlock, indenting from minX0.
func styleOriginalChunk(blocks []idm.Block, idxs []int, minX0 float64, styles map[int]codeLineStyle) {
	if len(idxs) == 0 {
		return
	}
	lines := make([]idm.Block, len(idxs))
	for i, idx := range idxs {
		lines[i] = blocks[idx]
	}
	median := medianPitch(lines)
	styleRun := func(sub []int, subLines []idm.Block) {
		if len(subLines) == 0 {
			return
		}
		advance := medianValue(subLines, func(b idm.Block) float64 { return b.Advance })
		emSize := medianValue(subLines, func(b idm.Block) float64 { return b.EmSize })
		fontSize := medianValue(subLines, func(b idm.Block) float64 { return b.FontSize })
		scale := emSize
		if scale <= 0 {
			scale = fontSize
		}
		indent := advance > 0 && scale > 0 && advance >= codeMinAdvanceFraction*scale
		pitch := medianPitch(subLines)
		for i, b := range subLines {
			style := codeLineStyle{}
			if indent {
				spaces := int(math.Round((b.BBox.X0 - minX0) / advance))
				if spaces > codeMaxIndent {
					spaces = codeMaxIndent
				}
				if spaces > 0 {
					style.prefix = strings.Repeat(" ", spaces)
				}
			}
			if i > 0 && pitch > 0 && linePitch(subLines[i-1], b) > codeBlankGap*pitch {
				style.blankBefore = true
			}
			styles[sub[i]] = style
		}
	}
	runStart := 0
	for i := 1; i < len(idxs); i++ {
		if median > 0 && linePitch(lines[i-1], lines[i]) > codePitchBreak*median {
			styleRun(idxs[runStart:i], lines[runStart:i])
			runStart = i
		}
	}
	styleRun(idxs[runStart:], lines[runStart:])
}

// makeStyledCodeBlock builds one KindCode block using precomputed per-line
// styles, and returns the 1-based text line number of each source line.
func makeStyledCodeBlock(subIdx []int, lines []idm.Block, styles map[int]codeLineStyle) (idm.Block, []int) {
	first := lines[0]
	box := first.BBox
	confidence := first.Confidence
	for _, b := range lines[1:] {
		box = unionRect(box, b.BBox)
		confidence = math.Min(confidence, b.Confidence)
	}
	advance := medianValue(lines, func(b idm.Block) float64 { return b.Advance })
	emSize := medianValue(lines, func(b idm.Block) float64 { return b.EmSize })
	fontSize := medianValue(lines, func(b idm.Block) float64 { return b.FontSize })

	var text strings.Builder
	nums := make([]int, len(lines))
	lineNo := 1
	for i, b := range lines {
		if i > 0 {
			text.WriteByte('\n')
			lineNo++
			if styles[subIdx[i]].blankBefore {
				text.WriteByte('\n')
				lineNo++
			}
		}
		text.WriteString(styles[subIdx[i]].prefix)
		text.WriteString(b.Text)
		nums[i] = lineNo
	}
	block := idm.Block{
		Kind:       idm.KindCode,
		Text:       text.String(),
		Page:       first.Page,
		BBox:       box,
		Confidence: confidence,
		FontSize:   fontSize,
		Mono:       true,
		EmSize:     emSize,
		Advance:    advance,
		Column:     first.Column,
	}
	return block, nums
}

// isCodeLine reports whether a block is a monospaced line that GroupCode may
// consume. Furniture is not body code, and an existing KindCode block is
// already grouped.
func isCodeLine(b idm.Block) bool {
	if !b.Mono || b.Kind.IsFurniture() || b.Kind == idm.KindCode {
		return false
	}
	return strings.TrimSpace(b.Text) != ""
}

// codeRuns splits one consecutive same-page, same-column monospaced sequence
// into runs and turns each run into a KindCode block.
func codeRuns(lines []idm.Block) []idm.Block {
	if len(lines) == 0 {
		return nil
	}

	median := medianPitch(lines)
	var runs []idm.Block
	start := 0
	for i := 1; i < len(lines); i++ {
		if pitchBreakAt(lines, i, median) {
			runs = append(runs, makeCodeBlock(lines[start:i]))
			start = i
		}
	}
	return append(runs, makeCodeBlock(lines[start:]))
}

// linePitch is the vertical distance from one line down to the next. It is
// positive when the next line sits below the previous one.
func linePitch(prev, next idm.Block) float64 {
	return prev.BBox.Y0 - next.BBox.Y0
}

// medianPitch returns the typical positive line-to-line pitch of a run.
//
// Non-positive deltas are excluded: side-by-side fragments of one visual line
// share a baseline, and a marginal note can pull a line out of vertical order,
// so counting those zeros would drag the median down and split the listing.
func medianPitch(lines []idm.Block) float64 {
	if len(lines) < 2 {
		return 0
	}
	pitches := make([]float64, 0, len(lines)-1)
	for i := 1; i < len(lines); i++ {
		if p := linePitch(lines[i-1], lines[i]); p > 0 {
			pitches = append(pitches, p)
		}
	}
	if len(pitches) == 0 {
		return 0
	}
	return medianFloats(pitches)
}

// makeCodeBlock joins one run into a KindCode block. Lines keep their reading
// order; indentation is recovered from each line's left edge against the
// run's leftmost edge, and a gap wider than a normal line pitch leaves a blank
// line in the text.
func makeCodeBlock(lines []idm.Block) idm.Block {
	first := lines[0]
	box := first.BBox
	minX0 := first.BBox.X0
	confidence := first.Confidence
	for _, b := range lines[1:] {
		box = unionRect(box, b.BBox)
		minX0 = math.Min(minX0, b.BBox.X0)
		confidence = math.Min(confidence, b.Confidence)
	}

	advance := medianValue(lines, func(b idm.Block) float64 { return b.Advance })
	emSize := medianValue(lines, func(b idm.Block) float64 { return b.EmSize })
	fontSize := medianValue(lines, func(b idm.Block) float64 { return b.FontSize })
	scale := emSize
	if scale <= 0 {
		scale = fontSize
	}
	indent := advance > 0 && scale > 0 && advance >= codeMinAdvanceFraction*scale
	pitch := medianPitch(lines)

	var text strings.Builder
	for i, b := range lines {
		if i > 0 {
			text.WriteByte('\n')
			if pitch > 0 && linePitch(lines[i-1], b) > codeBlankGap*pitch && !lineBetween(lines, i) {
				text.WriteByte('\n')
			}
		}
		if indent {
			spaces := int(math.Round((b.BBox.X0 - minX0) / advance))
			if spaces > codeMaxIndent {
				spaces = codeMaxIndent
			}
			if spaces > 0 {
				text.WriteString(strings.Repeat(" ", spaces))
			}
		}
		text.WriteString(b.Text)
	}

	return idm.Block{
		Kind:       idm.KindCode,
		Text:       text.String(),
		Page:       first.Page,
		BBox:       box,
		Confidence: confidence,
		FontSize:   fontSize,
		Mono:       true,
		EmSize:     emSize,
		Advance:    advance,
		Column:     first.Column,
	}
}

// medianValue returns the median of one field across the lines.
func medianValue(lines []idm.Block, value func(idm.Block) float64) float64 {
	if len(lines) == 0 {
		return 0
	}
	values := make([]float64, len(lines))
	for i, b := range lines {
		values[i] = value(b)
	}
	return medianFloats(values)
}

func medianFloats(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	mid := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return sorted[mid]
	}
	return (sorted[mid-1] + sorted[mid]) / 2
}
