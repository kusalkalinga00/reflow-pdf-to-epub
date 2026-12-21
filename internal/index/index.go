// Package index recovers printed back-of-book index pages as structure.
package index

import (
	"math"
	"sort"
	"strings"
	"unicode"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

const (
	// minIndexLines is the fewest non-furniture lines a page in the index run
	// must carry.
	minIndexLines = 10
	// minIndexRefPercent is the share of lines that must end in a page
	// reference or lead into one.
	minIndexRefPercent = 60
	maxIndexDepth      = 3
)

// Mark converts printed index pages into KindIndexEntry blocks. Pages are
// selected from the outline entry that names the index and from the density of
// page references on the pages that follow it.
func Mark(doc idm.Document) idm.Document {
	start, ok := indexStartPage(doc.Outline)
	if !ok || start < 1 || (len(doc.Pages) > 0 && start > len(doc.Pages)) {
		return doc
	}

	pages := blocksByPage(doc.Blocks)
	maxPage := len(doc.Pages)
	if maxPage == 0 {
		maxPage = maxBlockPage(doc.Blocks)
		if maxPage < start {
			return doc
		}
	}

	// Pages are contiguous and every page in the run must look like index
	// matter. The run stops at the first page that does not (for example the
	// publisher's advertising pages after the index).
	end := start - 1
	for pg := start; pg <= maxPage; pg++ {
		if !pageLooksLikeIndex(pages[pg]) {
			break
		}
		end = pg
	}
	if end < start {
		return doc
	}

	runPages := make(map[int][]idm.Block, end-start+1)
	for pg := start; pg <= end; pg++ {
		runPages[pg] = pages[pg]
	}
	step := initialStep(runPages)
	if step <= 0 {
		step = 1
	}

	var parsed map[int][]idm.Block
	for iter := 0; iter < 5; iter++ {
		parsed = parsePages(runPages, step, doc.Outline)
		next := entryStep(runPages, parsed)
		if next <= 0 || math.Abs(next-step) < 1e-9 {
			break
		}
		step = next
	}

	// Splice the rewritten index pages back into the document, preserving the
	// relative order of every block that was not part of an index entry.
	out := make([]idm.Block, 0, len(doc.Blocks))
	for i := 0; i < len(doc.Blocks); {
		pg := doc.Blocks[i].Page
		j := i + 1
		for j < len(doc.Blocks) && doc.Blocks[j].Page == pg {
			j++
		}
		if rewritten, ok := parsed[pg]; ok {
			out = append(out, rewritten...)
		} else {
			out = append(out, doc.Blocks[i:j]...)
		}
		i = j
	}
	return doc.WithBlocks(out)
}

func maxBlockPage(blocks []idm.Block) int {
	max := 0
	for _, b := range blocks {
		if b.Page > max {
			max = b.Page
		}
	}
	return max
}

func indexStartPage(outline []idm.OutlineEntry) (int, bool) {
	for _, entry := range outline {
		if entry.Page < 1 {
			continue
		}
		switch idm.NormalizeTitle(entry.Title) {
		case "index", "subject index", "author index":
			return entry.Page, true
		}
	}
	return 0, false
}

func blocksByPage(blocks []idm.Block) map[int][]idm.Block {
	out := make(map[int][]idm.Block)
	for _, b := range blocks {
		if b.Page < 1 {
			continue
		}
		out[b.Page] = append(out[b.Page], b)
	}
	return out
}

// pageLooksLikeIndex reports whether a page has enough lines, and enough
// page-reference evidence, to belong to an index run.
func pageLooksLikeIndex(blocks []idm.Block) bool {
	cols := textLinesByColumn(blocks)
	total := 0
	for _, lines := range cols {
		total += len(lines)
	}
	if total < minIndexLines {
		return false
	}

	qualified := 0
	for _, lines := range cols {
		for i, b := range lines {
			if endsWithPageRef(b.Text) {
				qualified++
				continue
			}
			if hasContinuationShape(lines, i) {
				qualified++
			}
		}
	}
	return qualified*100 >= total*minIndexRefPercent
}

// hasContinuationShape reports whether a line without a complete page
// reference looks like the first half of a wrapped index entry: it ends in
// continuation punctuation, or the next line in the column is indented deeper
// like a hanging continuation. A next line that merely ends in digits is not
// evidence of a continuation; ordinary prose and advertising copy does that.
func hasContinuationShape(lines []idm.Block, i int) bool {
	t := strings.TrimSpace(lines[i].Text)
	if t == "" {
		return false
	}
	if strings.HasSuffix(t, ",") || strings.HasSuffix(t, "–") || strings.HasSuffix(t, "-") {
		return true
	}
	if i+1 >= len(lines) {
		return false
	}
	return lines[i+1].BBox.X0 > lines[i].BBox.X0+2.0
}

// textLinesByColumn groups the page's text-bearing, non-furniture blocks by
// column, keeping layout order inside each column.
func textLinesByColumn(blocks []idm.Block) map[int][]idm.Block {
	out := make(map[int][]idm.Block)
	for _, b := range blocks {
		if b.Kind.IsFurniture() || strings.TrimSpace(b.Text) == "" {
			continue
		}
		out[b.Column] = append(out[b.Column], b)
	}
	return out
}

// indexLine reports whether a block on an index page is a candidate entry
// line. Furniture, figures, tables, code, equations and headings that match an
// outline entry on the page are left untouched.
func indexLine(b idm.Block, page int, outline []idm.OutlineEntry) bool {
	if b.Kind.IsFurniture() {
		return false
	}
	if strings.TrimSpace(b.Text) == "" {
		return false
	}
	switch b.Kind {
	case idm.KindFigure, idm.KindTable, idm.KindCode, idm.KindEquation,
		idm.KindTOCEntry, idm.KindIndexEntry, idm.KindCaption:
		return false
	}
	return !matchesOutlineOnPage(b.Text, page, outline)
}

func matchesOutlineOnPage(text string, page int, outline []idm.OutlineEntry) bool {
	for _, entry := range outline {
		if entry.Page == page && idm.TitleMatches(text, entry.Title) {
			return true
		}
	}
	return false
}

// parsePages rewrites the entry lines of every index page using the supplied
// indent step. Continuation state carries across columns and pages: the last
// line of one run can be continued by the first line of the next.
func parsePages(pages map[int][]idm.Block, step float64, outline []idm.OutlineEntry) map[int][]idm.Block {
	pageNums := make([]int, 0, len(pages))
	for pg := range pages {
		pageNums = append(pageNums, pg)
	}
	sort.Ints(pageNums)

	type pageParse struct {
		startAt  map[int]idm.Block
		consumed map[int]bool
	}
	results := make(map[int]*pageParse, len(pages))
	margins := make(map[int]map[int]float64, len(pages))
	for _, pg := range pageNums {
		results[pg] = &pageParse{startAt: make(map[int]idm.Block), consumed: make(map[int]bool)}
		m := make(map[int]float64)
		for _, b := range pages[pg] {
			if !indexLine(b, pg, outline) {
				continue
			}
			if cur, ok := m[b.Column]; !ok || b.BBox.X0 < cur {
				m[b.Column] = b.BBox.X0
			}
		}
		margins[pg] = m
	}

	var (
		acc       *indexEntry
		startPage int
		startPos  int
		prevLine  idm.Block
		prevDepth int
	)
	flush := func() {
		if acc == nil {
			return
		}
		raw := rawDepth(acc.x0, margins[startPage][acc.column], step)
		if raw < 0 {
			raw = 0
		}
		if raw > maxIndexDepth {
			raw = maxIndexDepth
		}
		results[startPage].startAt[startPos] = acc.block(raw)
		acc = nil
	}
	startEntry := func(pg, pos int, b idm.Block, depth int) {
		acc = newIndexEntry(pos, b)
		startPage = pg
		startPos = pos
		prevLine = b
		prevDepth = depth
	}

	for _, pg := range pageNums {
		blocks := pages[pg]
		for i := 0; i < len(blocks); {
			if !indexLine(blocks[i], pg, outline) {
				// Running headers and footers do not break a continuation
				// across a page boundary; a heading or other real block does.
				if !blocks[i].Kind.IsFurniture() {
					flush()
				}
				i++
				continue
			}
			col := blocks[i].Column
			runStart := i
			for i < len(blocks) && indexLine(blocks[i], pg, outline) && blocks[i].Column == col {
				i++
			}
			margin := margins[pg][col]
			for pos := runStart; pos < i; pos++ {
				b := blocks[pos]
				depth := rawDepth(b.BBox.X0, margin, step)
				if acc == nil {
					startEntry(pg, pos, b, depth)
				} else if isContinuation(prevLine, prevDepth, b, depth) {
					acc.appendLine(b)
					results[pg].consumed[pos] = true
					prevLine = b
					prevDepth = depth
				} else {
					flush()
					startEntry(pg, pos, b, depth)
				}
			}
			if acc != nil && !lineCanContinue(prevLine.Text) {
				flush()
			}
		}
	}
	flush()

	out := make(map[int][]idm.Block, len(pages))
	for _, pg := range pageNums {
		blocks := pages[pg]
		res := results[pg]
		rewritten := make([]idm.Block, 0, len(blocks))
		for pos, b := range blocks {
			if entry, ok := res.startAt[pos]; ok {
				rewritten = append(rewritten, entry)
				continue
			}
			if res.consumed[pos] {
				continue
			}
			rewritten = append(rewritten, b)
		}
		out[pg] = rewritten
	}
	return out
}

// lineCanContinue reports whether a line may still be waiting for wrapped text
// on the next line: it lacks a complete page reference, or ends in continuation
// punctuation.
func lineCanContinue(text string) bool {
	t := strings.TrimSpace(text)
	if t == "" {
		return false
	}
	if strings.HasSuffix(t, ",") || strings.HasSuffix(t, "–") || strings.HasSuffix(t, "-") {
		return true
	}
	return !endsWithPageRef(t)
}

// indexEntry accumulates one printed entry across wrapped lines.
type indexEntry struct {
	text      string
	spans     []idm.Span
	hasSpans  bool
	bbox      idm.Rect
	page      int
	column    int
	x0        float64
	first     idm.Block
	startPos  int
	firstLine bool
}

func newIndexEntry(pos int, b idm.Block) *indexEntry {
	e := &indexEntry{
		text:      b.Text,
		bbox:      b.BBox,
		page:      b.Page,
		column:    b.Column,
		x0:        b.BBox.X0,
		first:     b,
		startPos:  pos,
		firstLine: true,
	}
	if spans, ok := validSpans(b); ok {
		e.spans = append([]idm.Span(nil), spans...)
		e.hasSpans = true
	}
	return e
}

func (e *indexEntry) appendLine(b idm.Block) {
	sep := joinSeparator(e.text, b.Text)
	newText := e.text + sep + b.Text
	lineSpans, hasLineSpans := validSpans(b)
	if !e.hasSpans && !hasLineSpans {
		e.text = newText
		e.bbox = unionRect(e.bbox, b.BBox)
		return
	}
	if !e.hasSpans {
		e.spans = []idm.Span{{Text: e.text + sep}}
		e.hasSpans = true
	} else if sep != "" {
		e.spans = append(e.spans, idm.Span{Text: sep})
	}
	if hasLineSpans {
		e.spans = append(e.spans, lineSpans...)
	} else {
		e.spans = append(e.spans, idm.Span{Text: b.Text})
	}
	e.text = newText
	e.bbox = unionRect(e.bbox, b.BBox)
}

func (e *indexEntry) block(depth int) idm.Block {
	block := idm.Block{
		Kind:       idm.KindIndexEntry,
		Text:       e.text,
		Page:       e.page,
		BBox:       e.bbox,
		Confidence: e.first.Confidence,
		FontSize:   e.first.FontSize,
		EmSize:     e.first.EmSize,
		Column:     e.column,
		Index:      &idm.IndexEntry{Depth: depth},
	}
	if e.hasSpans && spanText(e.spans) == e.text {
		block.Spans = append([]idm.Span(nil), e.spans...)
	}
	return block
}

// isContinuation reports whether cur continues the entry started on prev.
// A line continues when the previous line lacks a complete page reference or
// ends in continuation punctuation. A line with no page reference is its own
// parent entry when the next line steps exactly one level deeper, unless the
// next line starts with a lowercase connective and is therefore part of the
// same wrapped headword ("sprocket" / "and gadget 10"). A wrapped continuation
// indented farther than one level is always a continuation.
func isContinuation(prev idm.Block, prevDepth int, cur idm.Block, curDepth int) bool {
	pt := strings.TrimSpace(prev.Text)
	if pt == "" {
		return false
	}
	if strings.HasSuffix(pt, ",") || strings.HasSuffix(pt, "–") || strings.HasSuffix(pt, "-") {
		return true
	}
	if endsWithPageRef(pt) {
		return false
	}
	if curDepth < prevDepth {
		return false
	}
	if curDepth == prevDepth+1 {
		return startsWithContinuationWord(cur.Text)
	}
	return true
}

// continuationStarts holds only coordinating conjunctions: a wrapped headword
// continues as "X / and Y", while a sub-entry may well begin with a
// preposition ("of widgets 12"), so prepositions never force a join.
var continuationStarts = map[string]bool{"and": true, "or": true}

func startsWithContinuationWord(text string) bool {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return false
	}
	word := strings.Trim(fields[0], ",.;:()[]\"'")
	return continuationStarts[word]
}

func rawDepth(x0, margin, step float64) int {
	if step <= 0 {
		return 0
	}
	return int(math.Round((x0 - margin) / step))
}

func unionRect(a, b idm.Rect) idm.Rect {
	if b.X0 < a.X0 {
		a.X0 = b.X0
	}
	if b.Y0 < a.Y0 {
		a.Y0 = b.Y0
	}
	if b.X1 > a.X1 {
		a.X1 = b.X1
	}
	if b.Y1 > a.Y1 {
		a.Y1 = b.Y1
	}
	return a
}

// joinSeparator is the text inserted between a wrapped line and the line that
// continues it: no space after a word-breaking hyphen or dash, one space
// otherwise.
func joinSeparator(a, b string) string {
	if strings.HasSuffix(a, "-") || strings.HasSuffix(a, "–") {
		return ""
	}
	if strings.HasSuffix(a, " ") || strings.HasPrefix(b, " ") {
		return ""
	}
	return " "
}

func validSpans(b idm.Block) ([]idm.Span, bool) {
	if len(b.Spans) == 0 || spanText(b.Spans) != b.Text {
		return nil, false
	}
	return b.Spans, true
}

func spanText(spans []idm.Span) string {
	var b strings.Builder
	for _, s := range spans {
		b.WriteString(s.Text)
	}
	return b.String()
}

func endsWithPageRef(text string) bool {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return false
	}
	tok := fields[len(fields)-1]
	if i := strings.IndexRune(tok, '–'); i >= 0 {
		if strings.Count(tok, "–") != 1 {
			return false
		}
		return allDigits(tok[:i]) && allDigits(tok[i+len("–"):])
	}
	return allDigits(tok)
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

// initialStep estimates the indent step from the line offsets before the
// entries are known. The smallest positive offset cluster gives the sub-entry
// and continuation indentation; it is refined by entryStep after continuation
// lines are folded into entries.
func initialStep(pages map[int][]idm.Block) float64 {
	counts := make(map[int]int)
	for _, blocks := range pages {
		cols := textLinesByColumn(blocks)
		for _, lines := range cols {
			if len(lines) == 0 {
				continue
			}
			margin := lines[0].BBox.X0
			for _, b := range lines[1:] {
				if b.BBox.X0 < margin {
					margin = b.BBox.X0
				}
			}
			for _, b := range lines {
				offset := b.BBox.X0 - margin
				// Sub-point differences are kerning noise, not indentation.
				if offset <= 2 {
					continue
				}
				counts[int(math.Round(offset*2))]++
			}
		}
	}
	if len(counts) == 0 {
		return 0
	}
	buckets := make([]int, 0, len(counts))
	for bucket := range counts {
		buckets = append(buckets, bucket)
	}
	sort.Ints(buckets)
	// The first cluster of offsets is the first indentation level; later
	// clusters are deeper levels or continuation indents.
	end := 0
	for end+1 < len(buckets) && buckets[end+1]-buckets[end] <= 4 {
		end++
	}
	best, bestCount := 0, 0
	for _, bucket := range buckets[:end+1] {
		if counts[bucket] > bestCount {
			best, bestCount = bucket, counts[bucket]
		}
	}
	return float64(best) / 2
}

// entryStep returns the most common positive x0 difference between
// consecutive entry starts, rounded to 0.5 pt.
func entryStep(pages map[int][]idm.Block, parsed map[int][]idm.Block) float64 {
	var diffs []float64
	for pg := range pages {
		cols := make(map[int][]float64)
		for _, b := range parsed[pg] {
			if b.Kind == idm.KindIndexEntry {
				cols[b.Column] = append(cols[b.Column], b.BBox.X0)
			}
		}
		for _, xs := range cols {
			for i := 1; i < len(xs); i++ {
				dx := xs[i] - xs[i-1]
				if dx > 0.75 {
					diffs = append(diffs, dx)
				}
			}
		}
	}
	return modeHalfPoint(diffs)
}

func modeHalfPoint(diffs []float64) float64 {
	if len(diffs) == 0 {
		return 0
	}
	counts := make(map[int]int)
	for _, dx := range diffs {
		bucket := int(math.Round(dx * 2))
		if bucket <= 0 {
			continue
		}
		counts[bucket]++
	}
	if len(counts) == 0 {
		return 0
	}
	bestBucket, bestCount := 0, 0
	for bucket, count := range counts {
		if count > bestCount || (count == bestCount && (bestBucket == 0 || bucket < bestBucket)) {
			bestBucket, bestCount = bucket, count
		}
	}
	return float64(bestBucket) / 2
}
