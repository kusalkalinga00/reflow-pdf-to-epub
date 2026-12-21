// Package layout puts extracted blocks into reading order and removes page
// furniture.
//
// Extraction returns text in the order the PDF drew it, which is close to
// reading order for simple documents and wrong for anything with columns: a
// two-column page alternates between columns, line by line. This stage fixes
// the order and strips the running headers and footers that would otherwise
// appear in the middle of the text.
//
// Columns are found per band, not per page. A page mixes structures — an
// invoice carries a two-column header over a one-grid table over paired
// totals — and a page-wide gutter search sees their union, which is neither
// structure. The page is cut into horizontal bands at its clear vertical
// gaps, and each band is ordered by its own shape: parallel text columns read
// column by column, paired short cells read row by row, and everything else
// reads line by line.
package layout

import (
	"crypto/sha256"
	"encoding/hex"
	"math"
	"sort"
	"strings"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/figures"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

// Apply returns a copy of doc with blocks in reading order and page furniture
// marked. The input document is not modified.
func Apply(doc idm.Document) idm.Document {
	byPage := make([][]idm.Block, len(doc.Pages))
	for _, b := range doc.Blocks {
		if b.Page < 1 || b.Page > len(byPage) {
			continue
		}
		byPage[b.Page-1] = append(byPage[b.Page-1], b)
	}

	// Mark furniture before joining leaders: a running head that shares a
	// page with dot leaders would otherwise be merged into the leader row, and
	// joinRow refuses to merge furniture.
	markFurniture(byPage, doc.Pages, doc.Outline)
	markSingleOccurrenceHeads(byPage, doc.Pages, doc.Outline)

	// Dot leaders arrive as separate text runs, one per dot. Joining them
	// keeps a table of contents a table of contents instead of one paragraph
	// per dot.
	for i := range byPage {
		byPage[i] = joinLeaderRuns(byPage[i])
	}

	for i := range byPage {
		byPage[i] = orderPage(byPage[i], doc.Pages[i])
	}

	var blocks []idm.Block
	for _, page := range byPage {
		blocks = append(blocks, page...)
	}

	return doc.WithBlocks(blocks)
}

// joinLeaderRuns rebuilds table-of-contents lines.
//
// A TOC row is text, then a run of dots set as one text object per dot, then a
// page number. PDFium reports each as its own block, and the page-number
// column is often set a couple of points off the entry's baseline, so the row
// is grouped by baseline first and only then joined left to right.
func joinLeaderRuns(blocks []idm.Block) []idm.Block {
	leaders := 0
	for _, b := range blocks {
		if leaderOnly(b.Text) {
			leaders++
		}
	}
	if leaders < 2 {
		return blocks
	}

	sorted := append([]idm.Block(nil), blocks...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if math.Abs(sorted[i].BBox.Y0-sorted[j].BBox.Y0) > 4 {
			return sorted[i].BBox.Y0 > sorted[j].BBox.Y0
		}
		return sorted[i].BBox.X0 < sorted[j].BBox.X0
	})

	var out []idm.Block
	for start := 0; start < len(sorted); {
		end := start + 1
		for end < len(sorted) && sameLine(sorted[start], sorted[end]) {
			end++
		}
		out = append(out, joinRow(sorted[start:end])...)
		start = end
	}
	return out
}

// joinRow joins one baseline's mergeable blocks into contents entries. A
// block that cannot take part in a row — a figure, an image, furniture, or a
// block without text — is emitted untouched in place instead of being merged
// or dropped, so every block on the page survives.
func joinRow(row []idm.Block) []idm.Block {
	if len(row) == 0 {
		return nil
	}
	sort.SliceStable(row, func(i, j int) bool { return row[i].BBox.X0 < row[j].BBox.X0 })

	// The dots are 1-2pt tall, so the gap limit has to come from the entry's
	// text, not from the punctuation between the dot pairs.
	font := 0.0
	for _, b := range row {
		if !leaderOnly(b.Text) && b.FontSize > font {
			font = b.FontSize
		}
	}
	if font <= 0 {
		for _, b := range row {
			if b.FontSize > font {
				font = b.FontSize
			}
		}
	}

	var out []idm.Block
	merged := row[0]
	leader := leaderOnly(merged.Text)
	joinable := joinableRowBlock(merged)
	mono, emSize, advance := merged.Mono, merged.EmSize, merged.Advance
	sameMono, sameEm, sameAdvance := true, true, true

	flush := func() {
		if leader && joinable {
			merged.Kind = idm.KindList
		}
		if !sameMono {
			merged.Mono = false
		}
		if !sameEm {
			merged.EmSize = 0
		}
		if !sameAdvance {
			merged.Advance = 0
		}
		out = append(out, merged)
	}

	for _, b := range row[1:] {
		if joinable && joinableRowBlock(b) && closeTogether(merged, b, font) {
			appendText(&merged, " "+b.Text)
			merged.BBox = unionRect(merged.BBox, b.BBox)
			merged.FontSize = math.Max(merged.FontSize, b.FontSize)
			leader = leader || leaderOnly(b.Text)
			if b.Mono != mono {
				sameMono = false
			}
			if b.EmSize != emSize {
				sameEm = false
			}
			if b.Advance != advance {
				sameAdvance = false
			}
			continue
		}
		flush()
		merged = b
		leader = leaderOnly(b.Text)
		joinable = joinableRowBlock(b)
		mono, emSize, advance = b.Mono, b.EmSize, b.Advance
		sameMono, sameEm, sameAdvance = true, true, true
	}
	flush()
	return out
}

// joinableRowBlock reports whether a block may be part of a joined row.
// Furniture is marked before leaders join, so running heads and folios are
// never swept into a row; figures, images and blocks with no text are
// rejected too because their content lives elsewhere.
func joinableRowBlock(b idm.Block) bool {
	if b.Kind == idm.KindFigure || b.Image != nil || b.Kind.IsFurniture() {
		return false
	}
	return strings.TrimSpace(b.Text) != ""
}

// sameLine reports whether two blocks sit on one baseline.
func sameLine(a, b idm.Block) bool {
	// A contents page right-aligns its page numbers, and producers often set
	// that column a couple of points off the entry's baseline.
	return a.Page == b.Page && math.Abs(a.BBox.Y0-b.BBox.Y0) <= 4
}

// closeTogether reports whether two blocks on one line are separated by less
// than a column gutter, measured against the line's text size.
func closeTogether(a, b idm.Block, font float64) bool {
	if font <= 0 {
		return false
	}
	gap := b.BBox.X0 - a.BBox.X1
	return gap >= -2 && gap <= 1.75*font
}

// appendText adds text to a block and keeps its spans consistent.
func appendText(b *idm.Block, text string) {
	b.Text += text
	if len(b.Spans) == 0 {
		return
	}
	b.Spans = append(b.Spans, idm.Span{Text: text})
}

// leaderOnly reports whether text is nothing but leader dots and space.
func leaderOnly(text string) bool {
	sawDot := false
	for _, r := range text {
		switch r {
		case '.', '\u00b7', '\u2026':
			sawDot = true
		case ' ', '\t':
		default:
			return false
		}
	}
	return sawDot
}

func unionRect(a, b idm.Rect) idm.Rect {
	return idm.Rect{
		X0: math.Min(a.X0, b.X0),
		Y0: math.Min(a.Y0, b.Y0),
		X1: math.Max(a.X1, b.X1),
		Y1: math.Max(a.Y1, b.Y1),
	}
}

// orderPage puts one page's blocks into reading order.
func orderPage(blocks []idm.Block, page idm.Page) []idm.Block {
	body := make([]idm.Block, 0, len(blocks))
	var furniture []idm.Block

	for _, b := range blocks {
		if b.Kind.IsFurniture() {
			furniture = append(furniture, b)
			continue
		}
		body = append(body, b)
	}

	var out []idm.Block
	margin := contentMargin(body)
	for _, band := range splitBands(body) {
		out = append(out, orderBand(band, page.Width, margin)...)
	}
	return append(out, furniture...)
}

// contentMargin is the left edge of the page's text: where its paragraphs
// and tables start.
func contentMargin(blocks []idm.Block) float64 {
	margin := math.Inf(1)
	for _, b := range blocks {
		margin = math.Min(margin, b.BBox.X0)
	}
	if math.IsInf(margin, 1) {
		return 0
	}
	return margin
}

// bandGap is the vertical whitespace that separates two structures on a
// page. Lines inside one structure sit closer than this — a line pitch is
// its height plus a few points of leading, so lines gap by single digits —
// while the gap around a heading, between an address block and the table
// below it, or before a boxed total starts in the high teens.
const bandGap = 15

// splitBands cuts blocks into horizontal bands: runs of blocks whose vertical
// extents come within bandGap of the run below, top-down.
func splitBands(blocks []idm.Block) [][]idm.Block {
	sorted := append([]idm.Block(nil), blocks...)
	sortTopDown(sorted)

	var bands [][]idm.Block
	var cur []idm.Block
	bottom := 0.0

	for _, b := range sorted {
		if len(cur) > 0 && bottom-b.BBox.Y1 > bandGap {
			bands = append(bands, cur)
			cur = nil
		}
		if len(cur) == 0 {
			bottom = b.BBox.Y0
		} else if b.BBox.Y0 < bottom {
			bottom = b.BBox.Y0
		}
		cur = append(cur, b)
	}
	if len(cur) > 0 {
		bands = append(bands, cur)
	}
	return bands
}

// orderBand orders one band by its own shape. margin is the page's text
// margin, which tells a page's own columns from a structure floating inside
// it.
func orderBand(blocks []idm.Block, pageWidth, margin float64) []idm.Block {
	start, end, ok := findGutter(blocks, pageWidth)
	if !ok {
		return singleColumn(lineOrder(blocks))
	}

	left, right, _ := splitColumns(blocks, start, end)

	// Paired cells away from the page's text margin are a floating grid —
	// an invoice's totals box, each label beside its value below the table —
	// and read row by row so each label keeps its value. Paired columns at
	// the margin are the page's own text, however short their lines, and
	// read column by column.
	if rowsPaired(left, right) && columnStart(left) > margin+marginTolerance {
		return singleColumn(lineOrder(blocks))
	}

	return orderColumns(blocks, start, end)
}

// marginTolerance is how far right of the page's text margin a column pair
// may start and still be the page's own text flow.
const marginTolerance = 15

// columnStart is a column's left edge.
func columnStart(blocks []idm.Block) float64 {
	if len(blocks) == 0 {
		return 0
	}
	x0 := blocks[0].BBox.X0
	for _, b := range blocks[1:] {
		x0 = math.Min(x0, b.BBox.X0)
	}
	return x0
}

// wideColumn is the width at which a column holds running text rather than a
// label or a number. Two columns this wide are parallel text; two narrower
// paired ones are a grid.
const wideColumn = 150

// splitColumns divides blocks at a gutter. A block that crosses the gutter
// belongs to neither column: it spans them.
func splitColumns(blocks []idm.Block, gutterStart, gutterEnd float64) (left, right, spanning []idm.Block) {
	for _, b := range blocks {
		switch {
		case b.BBox.X0 < gutterEnd && b.BBox.X1 > gutterStart:
			spanning = append(spanning, b)
		case b.BBox.X1 <= gutterStart+2:
			b.Column = 0
			left = append(left, b)
		default:
			b.Column = 1
			right = append(right, b)
		}
	}
	return left, right, spanning
}

// rowsPaired reports whether the two columns form a row grid: the same
// number of lines, each left line sharing its vertical position with a right
// one. A label/value grid pairs up this way; parallel text columns do not,
// because one runs longer or carries a heading the other lacks.
func rowsPaired(left, right []idm.Block) bool {
	if len(left) == 0 || len(right) == 0 {
		return false
	}

	llines, rlines := linesOf(left), linesOf(right)
	if len(llines) != len(rlines) {
		return false
	}
	for i := range llines {
		lBottom, lTop := lineRange(llines[i])
		rBottom, rTop := lineRange(rlines[i])
		if rTop < lBottom || lTop < rBottom {
			return false
		}
	}
	return true
}

// columnWidth is the horizontal span of a column's blocks.
func columnWidth(blocks []idm.Block) float64 {
	if len(blocks) == 0 {
		return 0
	}
	x0, x1 := blocks[0].BBox.X0, blocks[0].BBox.X1
	for _, b := range blocks[1:] {
		x0 = math.Min(x0, b.BBox.X0)
		x1 = math.Max(x1, b.BBox.X1)
	}
	return x1 - x0
}

// findGutter looks for a vertical band that no narrow block crosses. A full
// width title covers the whole page, so wide blocks are ignored; otherwise one
// heading would hide the gutter of the columns beneath it.
func findGutter(blocks []idm.Block, pageWidth float64) (start, end float64, ok bool) {
	if pageWidth <= 0 {
		return 0, 0, false
	}

	const bin = 1.0
	bins := int(pageWidth / bin)
	if bins <= 0 {
		return 0, 0, false
	}

	covered := make([]bool, bins)
	for _, b := range blocks {
		if b.BBox.Width() >= 0.6*pageWidth {
			continue
		}
		from := clampInt(int(b.BBox.X0/bin), 0, bins-1)
		to := clampInt(int(b.BBox.X1/bin), 0, bins-1)
		for i := from; i <= to; i++ {
			covered[i] = true
		}
	}

	bestStart, bestEnd, bestWidth := -1, -1, 0
	runStart := -1

	for i := 0; i <= bins; i++ {
		if i < bins && !covered[i] {
			if runStart < 0 {
				runStart = i
			}
			continue
		}
		if runStart >= 0 {
			width := float64(i-runStart) * bin
			// The gutter must sit in the middle of the page and be wide
			// enough that it cannot be a word space.
			mid := float64(runStart)*bin + width/2
			if width >= 10 && mid > 0.2*pageWidth && mid < 0.8*pageWidth && width > float64(bestWidth) {
				bestStart, bestEnd, bestWidth = runStart, i, int(width)
			}
			runStart = -1
		}
	}

	if bestStart < 0 {
		return 0, 0, false
	}

	start = float64(bestStart) * bin
	end = float64(bestEnd) * bin

	// A gutter is only real if both sides carry text. One right-hand block
	// is enough when it sits on a line of the left column: a date or a
	// figure set flush right beside a heading ("Engineer ... Jun 2026 -
	// Present"), which belongs after the left-hand entry it annotates.
	var left, right []idm.Block
	for _, b := range blocks {
		switch {
		case b.BBox.X1 <= start+2:
			left = append(left, b)
		case b.BBox.X0 >= end-2:
			right = append(right, b)
		}
	}
	if len(left) < 2 || len(right) == 0 {
		return 0, 0, false
	}
	if len(right) == 1 && !sharesLine(right[0], left) {
		return 0, 0, false
	}

	return start, end, true
}

// sharesLine reports whether b overlaps the vertical extent of any block in
// others by at least half of the shorter of the two.
func sharesLine(b idm.Block, others []idm.Block) bool {
	for _, o := range others {
		overlap := math.Min(b.BBox.Y1, o.BBox.Y1) - math.Max(b.BBox.Y0, o.BBox.Y0)
		shorter := math.Min(b.BBox.Height(), o.BBox.Height())
		if shorter > 0 && overlap >= shorter/2 {
			return true
		}
	}
	return false
}

// orderColumns emits the left column, then the right column, keeping any
// block that spans the gutter at its vertical position.
func orderColumns(blocks []idm.Block, gutterStart, gutterEnd float64) []idm.Block {
	left, right, spanning := splitColumns(blocks, gutterStart, gutterEnd)

	left = lineOrder(left)
	right = lineOrder(right)
	sortTopDown(spanning)

	// A narrow strip beside a left column is an annotation on that column's
	// header — dates beside a résumé entry, a total beside a label — and
	// reads with the header, not after the body below it.
	if header, ok := stripHeader(left); ok && columnWidth(right) < wideColumn {
		return orderWithStrip(left, right, spanning, header)
	}

	out := make([]idm.Block, 0, len(blocks))
	li, ri := 0, 0

	for _, s := range spanning {
		// Everything above the spanning block is read before it.
		for li < len(left) && left[li].BBox.Y1 > s.BBox.Y1 {
			out = append(out, left[li])
			li++
		}
		for ri < len(right) && right[ri].BBox.Y1 > s.BBox.Y1 {
			out = append(out, right[ri])
			ri++
		}
		out = append(out, s)
	}

	out = append(out, left[li:]...)
	out = append(out, right[ri:]...)
	return out
}

// indentTolerance is how far right of a column's margin a line may start and
// still be part of the column's header. Indented bodies — bulleted duties,
// list items — start further in than this.
const indentTolerance = 8

// stripHeader reports whether the left column begins with a header run: the
// leading lines that start at the column's left margin. It returns the
// number of lines in the run.
//
// The header is what a margin annotation belongs to. A résumé entry's title
// and employer sit at the margin; its duties are indented below them; the
// dates beside the entry read between the two.
func stripHeader(left []idm.Block) (int, bool) {
	lines := linesOf(left)
	if len(lines) == 0 {
		return 0, false
	}

	margin := left[0].BBox.X0
	for _, b := range left[1:] {
		margin = math.Min(margin, b.BBox.X0)
	}

	header := 0
	for _, line := range lines {
		if line[0].BBox.X0 > margin+indentTolerance {
			break
		}
		header++
	}
	if header == 0 {
		return 0, false
	}
	return header, true
}

// orderWithStrip emits the left column's header, then the right-hand strip
// that annotates it, then the body: the indented left lines and the spanning
// blocks, in reading order.
func orderWithStrip(left, right, spanning []idm.Block, header int) []idm.Block {
	var out []idm.Block

	// Spanning blocks above the header come first.
	top := left[0].BBox.Y1
	var below []idm.Block
	for _, s := range spanning {
		if s.BBox.Y1 > top {
			out = append(out, s)
		} else {
			below = append(below, s)
		}
	}

	out = append(out, left[:header]...)
	out = append(out, right...)

	body := left[header:]
	li := 0
	for _, s := range below {
		for li < len(body) && body[li].BBox.Y1 > s.BBox.Y1 {
			out = append(out, body[li])
			li++
		}
		out = append(out, s)
	}
	out = append(out, body[li:]...)
	return out
}

// singleColumn marks blocks as one column.
func singleColumn(blocks []idm.Block) []idm.Block {
	for i := range blocks {
		blocks[i].Column = 0
	}
	return blocks
}

// lineOrder orders blocks by line: lines top-down, and left to right within a
// line. Blocks on one line do not share a baseline exactly — a label and the
// value beside it sit a fraction of a point apart — so a plain top-down sort
// interleaves them by whichever is a hair higher. Line grouping reads them
// the way the page shows them.
func lineOrder(blocks []idm.Block) []idm.Block {
	var out []idm.Block
	for _, line := range linesOf(blocks) {
		sorted := append([]idm.Block(nil), line...)
		sort.SliceStable(sorted, func(i, j int) bool {
			return sorted[i].BBox.X0 < sorted[j].BBox.X0
		})
		out = append(out, sorted...)
	}
	return out
}

// linesOf groups blocks whose vertical extents overlap into lines, top-down.
// Overlap chains: three blocks that each overlap a neighbour are one line
// even where the first and last do not overlap each other.
func linesOf(blocks []idm.Block) [][]idm.Block {
	sorted := append([]idm.Block(nil), blocks...)
	sortTopDown(sorted)

	var lines [][]idm.Block
	var cur []idm.Block
	bottom := 0.0

	for _, b := range sorted {
		if len(cur) > 0 && b.BBox.Y1 < bottom {
			lines = append(lines, cur)
			cur = nil
		}
		if len(cur) == 0 {
			bottom = b.BBox.Y0
		} else if b.BBox.Y0 < bottom {
			bottom = b.BBox.Y0
		}
		cur = append(cur, b)
	}
	if len(cur) > 0 {
		lines = append(lines, cur)
	}
	return lines
}

// lineRange is a line's vertical extent.
func lineRange(line []idm.Block) (bottom, top float64) {
	bottom, top = line[0].BBox.Y0, line[0].BBox.Y1
	for _, b := range line[1:] {
		bottom = math.Min(bottom, b.BBox.Y0)
		top = math.Max(top, b.BBox.Y1)
	}
	return bottom, top
}

func sortTopDown(blocks []idm.Block) {
	sort.SliceStable(blocks, func(i, j int) bool {
		if blocks[i].BBox.Y1 != blocks[j].BBox.Y1 {
			return blocks[i].BBox.Y1 > blocks[j].BBox.Y1
		}
		return blocks[i].BBox.X0 < blocks[j].BBox.X0
	})
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// furnitureZone is the fraction of the page height at the top and bottom where
// a running header or footer can live. Five percent is a header at 95% of the
// page; anything further in is body text, and treating it as furniture silently
// deletes content.
const furnitureZone = 0.90

// furnitureKey identifies repeated edge text: the same masked text in the
// same edge band.
type furnitureKey struct {
	top  bool
	text string
}

// titleKey identifies an outline-title running head: the same outline title
// at the same edge.
type titleKey struct {
	top   bool
	title string
}

// edgeBlock is one unprotected edge-band occurrence considered for furniture.
type edgeBlock struct {
	pageIndex  int
	blockIndex int
	top        bool
	masked     string
	titleKey   string
	hasTitle   bool
	y1         float64
}

// lineTolerance is how far apart two occurrences of the same furniture line
// may sit vertically and still count as the same running head.
const lineTolerance = 3

// markFurniture flags running headers and footers in place.
//
// A block is furniture when it sits at the top or bottom of the page and its
// text repeats there as a running head or folio. Printed section headings are
// protected first: a real heading can sit inside the top furniture band, so
// outline geometry decides which copy is the heading and which is the running
// head, and protected blocks never count toward repetition either.
func markFurniture(byPage [][]idm.Block, pages []idm.Page, outline []idm.OutlineEntry) {
	if len(pages) < 3 {
		return
	}

	// A third of the pages, not half: books alternate their running heads
	// ("THE BOOK TITLE" on verso, the author on recto), so each variant covers
	// only half the pages and a half-page threshold rejects both.
	threshold := (len(pages) + 2) / 3
	if len(pages) >= 3 && threshold < 2 {
		threshold = 2
	}

	var occurrences []edgeBlock
	byText := make(map[furnitureKey][]int)
	byTitle := make(map[titleKey][]int)

	for pageIndex, blocks := range byPage {
		if pageIndex >= len(pages) {
			continue
		}
		page := pages[pageIndex]
		for blockIndex, b := range blocks {
			// A table is content, and a figure repeats only when the same
			// image does: matching either on empty text would turn every
			// edge-band figure into a running header. Equations, contents
			// entries and index entries are never furniture.
			if b.Kind.IsFurniture() || b.Kind == idm.KindTable ||
				b.Kind == idm.KindEquation || b.Kind == idm.KindTOCEntry || b.Kind == idm.KindIndexEntry ||
				b.BBox.Height() <= 0 {
				continue
			}
			key, ok := furnitureKeyFor(b)
			if !ok {
				continue
			}

			top := b.BBox.Y1 >= furnitureZone*page.Height
			bottom := b.BBox.Y0 <= (1-furnitureZone)*page.Height
			if !top && !bottom {
				continue
			}
			// Figures repeat by image data, never by caption text: outline
			// title matching is for running heads and would either shield a
			// repeated logo or delete distinct figures whose captions happen
			// to match a section title.
			isFigure := b.Kind == idm.KindFigure
			if !isFigure && isPrintedHeading(b, outline) {
				continue
			}

			oc := edgeBlock{
				pageIndex:  pageIndex,
				blockIndex: blockIndex,
				top:        top,
				masked:     key,
				y1:         b.BBox.Y1,
			}
			if !isFigure {
				if title, ok := matchingOutlineTitle(b, outline); ok {
					oc.titleKey, oc.hasTitle = title, true
				}
			}

			idx := len(occurrences)
			occurrences = append(occurrences, oc)
			k := furnitureKey{top: top, text: oc.masked}
			byText[k] = append(byText[k], idx)
			if oc.hasTitle {
				tk := titleKey{top: top, title: oc.titleKey}
				byTitle[tk] = append(byTitle[tk], idx)
			}
		}
	}
	if len(occurrences) == 0 {
		return
	}

	marks := make([]bool, len(occurrences))

	for _, group := range byText {
		pageSet := make(map[int]bool)
		for _, idx := range group {
			pageSet[occurrences[idx].pageIndex] = true
		}
		if len(pageSet) >= threshold || hasConsecutiveRun(pageSet, furnitureRun) {
			for _, idx := range group {
				marks[idx] = true
			}
			continue
		}
		markStrideTwo(occurrences, group, marks)
	}

	// Outline-title running heads: a book prints the current section title at
	// the page edge, and the same title shows up on at least two pages. Only
	// unprotected edge blocks reach here, so the printed heading itself is safe.
	for _, group := range byTitle {
		for i := 0; i < len(group); i++ {
			a := occurrences[group[i]]
			for j := i + 1; j < len(group); j++ {
				b := occurrences[group[j]]
				if a.pageIndex == b.pageIndex {
					continue
				}
				if math.Abs(a.y1-b.y1) <= lineTolerance {
					marks[group[i]] = true
					marks[group[j]] = true
				}
			}
		}
	}

	for idx, marked := range marks {
		if !marked {
			continue
		}
		oc := occurrences[idx]
		b := &byPage[oc.pageIndex][oc.blockIndex]
		if oc.top {
			b.Kind = idm.KindHeader
		} else {
			b.Kind = idm.KindFooter
		}
	}
}

// furnitureKeyFor returns the key repeated edge blocks are matched on. Text
// blocks use their digit-masked text; a figure uses the hash of its image data
// so a repeated logo is still furniture while distinct empty-text figures in
// the band survive. A figure without image data has no repeatable content and
// is never treated as furniture.
func furnitureKeyFor(b idm.Block) (string, bool) {
	if b.Kind != idm.KindFigure {
		return maskDigits(b.Text), true
	}
	if b.Image == nil || len(b.Image.Data) == 0 {
		return "", false
	}
	sum := sha256.Sum256(b.Image.Data)
	return hex.EncodeToString(sum[:]), true
}

// singleHeadZone is the fraction of the page height above which a section
// running head that appears only once sits at the top edge. It is narrower
// than the general furniture band so body text near the top cannot qualify.
const singleHeadZone = 0.94

// runningHeadMaxRunes bounds the length of a single-occurrence running head.
const runningHeadMaxRunes = 120

// markSingleOccurrenceHeads flags running heads whose outline title appears
// at the page top only once. Repeated running heads are handled by
// markFurniture; a section spanning a single spread prints its title at the
// edge on just one page, which no repetition rule can see.
//
// The guards keep printed headings and body text safe. The document needs at
// least three pages, the block must sit in the top six percent of the page,
// hold at most runningHeadMaxRunes runes and be set no larger than body text.
// It must match an outline entry on this or an earlier page. A match on the
// same page counts only when the entry has a position and the block lies
// outside the entry's heading window, where the printed heading sits.
func markSingleOccurrenceHeads(byPage [][]idm.Block, pages []idm.Page, outline []idm.OutlineEntry) {
	if len(pages) < 3 || len(outline) == 0 {
		return
	}

	var content []idm.Block
	for _, blocks := range byPage {
		for _, b := range blocks {
			if !b.Kind.IsFurniture() {
				content = append(content, b)
			}
		}
	}
	body := figures.BodyFontSize(content)
	if body <= 0 {
		return
	}

	for pageIndex, blocks := range byPage {
		if pageIndex >= len(pages) {
			continue
		}
		page := pages[pageIndex]
		if page.Height <= 0 {
			continue
		}
		for i := range blocks {
			b := &blocks[i]
			if b.Kind.IsFurniture() || b.Kind == idm.KindFigure || b.Kind == idm.KindTable ||
				b.Kind == idm.KindEquation || b.Kind == idm.KindTOCEntry || b.Kind == idm.KindIndexEntry ||
				b.BBox.Height() <= 0 {
				continue
			}
			if b.BBox.Y1 < singleHeadZone*page.Height ||
				len([]rune(b.Text)) > runningHeadMaxRunes ||
				b.FontSize > body {
				continue
			}
			if matchesOutlineRunningHead(*b, outline) {
				b.Kind = idm.KindHeader
			}
		}
	}
}

// matchesOutlineRunningHead reports whether b's text matches an outline entry
// on the same or an earlier page, outside that entry's heading window when
// the entry is on the same page. A same-page match inside the window is the
// printed heading and protects it even when an earlier entry shares its
// title. Positionless same-page entries cannot tell the printed heading from
// a running head copy, so they do not qualify either.
func matchesOutlineRunningHead(b idm.Block, outline []idm.OutlineEntry) bool {
	samePage := false
	for _, e := range outline {
		if e.Page != b.Page || !idm.TitleMatches(b.Text, e.Title) {
			continue
		}
		if e.Y <= 0 || idm.InHeadingWindow(e, b.BBox.Y1) {
			return false
		}
		samePage = true
	}
	if samePage {
		return true
	}
	for _, e := range outline {
		if e.Page > 0 && e.Page < b.Page && idm.TitleMatches(b.Text, e.Title) {
			return true
		}
	}
	return false
}

// isPrintedHeading reports whether b is the printed heading an outline entry
// points at on its own page: same page, inside the heading window, matching
// title.
func isPrintedHeading(b idm.Block, outline []idm.OutlineEntry) bool {
	for _, e := range outline {
		if e.Page == b.Page && idm.InHeadingWindow(e, b.BBox.Y1) && idm.TitleMatches(b.Text, e.Title) {
			return true
		}
	}
	return false
}

// matchingOutlineTitle returns the normalised title of an outline entry that
// b can be a running head for: the entry points at this page or an earlier one
// and its title matches b's text.
func matchingOutlineTitle(b idm.Block, outline []idm.OutlineEntry) (string, bool) {
	for _, e := range outline {
		if e.Page <= b.Page && idm.TitleMatches(b.Text, e.Title) {
			return idm.NormalizeTitle(e.Title), true
		}
	}
	return "", false
}

// markStrideTwo flags alternating running heads: the same masked text in the
// same edge band, at the same height within lineTolerance, on pages p, p+2,
// p+4 (at least three occurrences of the stride-2 pattern). Books with
// different even and odd running heads repeat each variant only on every other
// page, so the consecutive-page run test misses them.
func markStrideTwo(occurrences []edgeBlock, group []int, marks []bool) {
	byPage := make(map[int][]int)
	for _, idx := range group {
		p := occurrences[idx].pageIndex
		byPage[p] = append(byPage[p], idx)
	}

	for _, a := range group {
		p := occurrences[a].pageIndex
		for _, b := range byPage[p+2] {
			for _, c := range byPage[p+4] {
				lo := math.Min(occurrences[a].y1, math.Min(occurrences[b].y1, occurrences[c].y1))
				hi := math.Max(occurrences[a].y1, math.Max(occurrences[b].y1, occurrences[c].y1))
				if hi-lo <= lineTolerance {
					marks[a], marks[b], marks[c] = true, true, true
				}
			}
		}
	}
}

// furnitureRun is the number of consecutive pages at whose edge the same text
// makes it running furniture, even when it is not the book's majority form.
//
// A producer can change the header or footer partway through, or put it in
// two blocks for the first chapter and one block after that. A global "half
// the pages" test then leaves the minority variant in the text: one real book
// kept its footer on the first eight pages, where the page number and title
// were separate blocks. Text repeated at the page edge on consecutive pages
// is still repetition.
const furnitureRun = 3

// hasConsecutiveRun reports whether the page set contains a run of at least
// n consecutive page indices.
func hasConsecutiveRun(pages map[int]bool, n int) bool {
	if n <= 1 || len(pages) < n {
		return false
	}

	last := 0
	for page := range pages {
		if page > last {
			last = page
		}
	}

	count := 0
	for page := 0; page <= last; page++ {
		if !pages[page] {
			count = 0
			continue
		}
		count++
		if count >= n {
			return true
		}
	}
	return false
}

// maskDigits replaces digit runs with a placeholder so that "Page 42" and
// "Page 43" are recognised as the same running header. A whole-block strict
// roman numeral i..xxxix is a folio too, so it masks to the same placeholder;
// words that merely contain roman letters ("civil", "mix") are left alone.
func maskDigits(s string) string {
	trimmed := strings.TrimSpace(s)
	if isStrictRomanNumeral(trimmed) {
		return "#"
	}

	var b strings.Builder
	inDigits := false

	for _, r := range strings.ToLower(trimmed) {
		if r >= '0' && r <= '9' {
			if !inDigits {
				b.WriteByte('#')
				inDigits = true
			}
			continue
		}
		inDigits = false
		b.WriteRune(r)
	}

	return strings.Join(strings.Fields(b.String()), " ")
}

// isStrictRomanNumeral reports whether s is a canonical roman numeral for a
// front-matter folio, i through xxxix, case-insensitive. Canonical form is
// required so "iiii" and "ic" are not mistaken for page numbers.
func isStrictRomanNumeral(s string) bool {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return false
	}
	for n := 1; n <= 39; n++ {
		if romanNumeral(n) == s {
			return true
		}
	}
	return false
}

func romanNumeral(n int) string {
	ones := [...]string{"", "i", "ii", "iii", "iv", "v", "vi", "vii", "viii", "ix"}
	tens := [...]string{"", "x", "xx", "xxx"}
	if n < 1 || n > 39 {
		return ""
	}
	return tens[n/10] + ones[n%10]
}
