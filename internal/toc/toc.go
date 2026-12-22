// Package toc recovers printed table-of-contents pages as structure.
package toc

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/figures"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

const (
	// depthClusterTolerance is the x0 tolerance for clustering entry starts.
	depthClusterTolerance = 4.0
	// continuationEdgeTolerance is the x0 tolerance for a continuation page's
	// left-edge row cluster.
	continuationEdgeTolerance = 6.0
	// continuationMinLines is the minimum number of labeled rows a continuation
	// page must keep.
	continuationMinLines = 3
	// continuationMinCluster is the minimum number of labeled rows sharing a
	// left edge on a continuation page.
	continuationMinCluster = 3
)

// canonical lowercase Roman numerals, strict: rejects "mix", "a", "iiii".
var romanNumeral = regexp.MustCompile(`^m{0,3}(cm|cd|d?c{0,3})(xc|xl|l?x{0,3})(ix|iv|v?i{0,3})$`)

// Mark converts printed contents pages into KindTOCEntry blocks.
func Mark(doc idm.Document) idm.Document {
	if len(doc.Pages) == 0 {
		return withStrayListsConverted(doc, nil, nil)
	}

	blocks := doc.Blocks
	byPage := make([][]int, len(doc.Pages)+1)
	for i, b := range blocks {
		if b.Page >= 1 && b.Page <= len(doc.Pages) {
			byPage[b.Page] = append(byPage[b.Page], i)
		}
	}

	anchors := map[int]bool{}
	for _, entry := range doc.Outline {
		if entry.Page >= 1 && entry.Page <= len(doc.Pages) && isContentsTitle(entry.Title) {
			anchors[entry.Page] = true
		}
	}

	body := figures.BodyFontSize(blocks)
	for p := 1; p <= len(doc.Pages); p++ {
		if anchors[p] {
			continue
		}
		page := doc.Pages[p-1]
		if page.Height <= 0 || body <= 0 {
			continue
		}
		for _, idx := range byPage[p] {
			b := blocks[idx]
			if !isLineBlock(b) || !isContentsTitle(b.Text) {
				continue
			}
			if b.FontSize < 1.5*body {
				continue
			}
			// The title must reach into the top quarter of the page.
			if b.BBox.Y1 < 0.75*page.Height {
				continue
			}
			anchors[p] = true
			break
		}
	}

	used := map[int]bool{}
	var items []emittedItem
	parser := &runParser{used: used}

	parseBlock := func(page, idx int) {
		b := blocks[idx]
		if !isLineBlock(b) || isTitleBlock(b, page, doc.Outline) {
			return
		}
		src := makeSource(idx, b)
		segments := splitSegments(src.runs, '■')
		for si, rawSeg := range segments {
			segRuns := normalizeRuns(rawSeg)
			segText := runsText(segRuns)
			if segText == "" {
				continue
			}
			used[idx] = true
			beforeSep := si < len(segments)-1

			// A standalone number or capital letter before ■ is the next
			// entry's printed prefix, not an entry of its own.
			if beforeSep && isStandalonePrefix(segText) &&
				(parser.pending == nil || (!parser.pending.hasPrefix && !parser.pending.hasContent())) {
				if parser.pending == nil {
					parser.pending = parser.newPending(page, src)
				}
				parser.pending.setPrefix(segRuns, segText, src)
				continue
			}

			_, _, ends := trailingPageLabel(segText)
			if ends {
				if parser.pending == nil {
					parser.pending = parser.newPending(page, src)
				}
				if parser.pending.hasContent() {
					parser.pending.addContinuation(segRuns, segText, src)
				} else {
					parser.pending.setFirstContent(segRuns, segText, src)
				}
				e := parser.pending.finalize()
				items = append(items, emittedItem{idx: e.emitIdx, order: e.startOrder, entry: e})
				parser.pending = nil
				continue
			}

			if parser.pending == nil {
				parser.pending = parser.newPending(page, src)
				parser.pending.setFirstContent(segRuns, segText, src)
			} else if parser.pending.hasContent() {
				parser.pending.addContinuation(segRuns, segText, src)
			} else {
				parser.pending.setFirstContent(segRuns, segText, src)
			}
		}
	}

	p := 1
	for p <= len(doc.Pages) {
		if !anchors[p] {
			p++
			continue
		}
		runPages := []int{p}
		for q := p + 1; q <= len(doc.Pages); q++ {
			if anchors[q] {
				break
			}
			if !isContinuationPage(q, blocks, byPage[q]) {
				break
			}
			runPages = append(runPages, q)
		}
		for _, page := range runPages {
			for _, idx := range byPage[page] {
				parseBlock(page, idx)
			}
		}
		if parser.pending != nil {
			plain := parser.pending.finalizeIncomplete()
			items = append(items, emittedItem{
				idx:   parser.pending.emitIdx,
				order: parser.pending.startOrder,
				plain: &plain,
			})
			parser.pending = nil
		}
		p = runPages[len(runPages)-1] + 1
	}

	var entries []*parsedEntry
	for _, it := range items {
		if it.entry != nil {
			entries = append(entries, it.entry)
		}
	}
	assignDepths(entries)

	emit := map[int][]idm.Block{}
	for _, it := range items {
		if it.entry != nil {
			e := it.entry
			toc := &idm.TOCEntry{
				Depth:  e.depth,
				Prefix: e.prefix,
				Title:  e.title,
				Label:  e.label,
				Href:   e.href,
			}
			block := idm.Block{
				Kind:       idm.KindTOCEntry,
				Text:       e.text,
				Spans:      e.spans,
				Page:       e.page,
				BBox:       e.bbox,
				Confidence: e.confidence,
				FontSize:   e.fontSize,
				EmSize:     e.emSize,
				Column:     e.column,
				TOC:        toc,
			}
			emit[it.idx] = append(emit[it.idx], block)
		} else if it.plain != nil {
			emit[it.idx] = append(emit[it.idx], *it.plain)
		}
	}

	return withStrayListsConverted(doc, used, emit)
}

func withStrayListsConverted(doc idm.Document, used map[int]bool, emit map[int][]idm.Block) idm.Document {
	var blocks []idm.Block
	for i, b := range doc.Blocks {
		if emit != nil {
			if adds, ok := emit[i]; ok {
				blocks = append(blocks, adds...)
				continue
			}
		}
		if used != nil && used[i] {
			continue
		}
		if b.Kind == idm.KindList {
			b.Kind = idm.KindParagraph
		}
		blocks = append(blocks, b)
	}
	return doc.WithBlocks(blocks)
}

type parsedEntry struct {
	emitIdx    int
	startOrder int
	page       int
	startX     float64
	bbox       idm.Rect
	column     int
	fontSize   float64
	emSize     float64
	confidence float64
	prefix     string
	title      string
	label      string
	text       string
	spans      []idm.Span
	href       string
	depth      int
}

type emittedItem struct {
	idx   int
	order int
	entry *parsedEntry
	plain *idm.Block
}

type runParser struct {
	order   int
	used    map[int]bool
	pending *pendingEntry
}

type pendingEntry struct {
	startOrder int
	emitIdx    int
	page       int
	startX     float64
	bbox       idm.Rect
	column     int
	fontSize   float64
	emSize     float64
	confidence float64

	prefix      string
	prefixRuns  []idm.Span
	hasPrefix   bool
	contentRuns []idm.Span

	hadSpans             bool
	spansBad             bool
	anyHref              string
	firstFragmentHadHref bool
	continuationHref     string
}

func (rp *runParser) newPending(page int, src blockSource) *pendingEntry {
	b := src.block
	rp.order++
	anyHref := ""
	if src.invalidSpans {
		anyHref = src.anyHref
	}
	return &pendingEntry{
		startOrder: rp.order,
		emitIdx:    src.idx,
		page:       page,
		startX:     b.BBox.X0,
		bbox:       b.BBox,
		column:     b.Column,
		fontSize:   b.FontSize,
		emSize:     b.EmSize,
		confidence: b.Confidence,
		hadSpans:   src.hadSpans,
		spansBad:   src.invalidSpans,
		anyHref:    anyHref,
	}
}

func (p *pendingEntry) hasContent() bool { return len(p.contentRuns) > 0 }

func (p *pendingEntry) setPrefix(runs []idm.Span, text string, src blockSource) {
	p.hasPrefix = true
	p.prefix = text
	p.prefixRuns = cloneRuns(runs)
	p.hadSpans = p.hadSpans || src.hadSpans
	p.spansBad = p.spansBad || src.invalidSpans
	if p.anyHref == "" {
		if h := segmentHref(runs, src); h != "" {
			p.anyHref = h
		}
	}
}

func (p *pendingEntry) setFirstContent(runs []idm.Span, text string, src blockSource) {
	p.contentRuns = cloneRuns(runs)
	p.hadSpans = p.hadSpans || src.hadSpans
	p.spansBad = p.spansBad || src.invalidSpans
	p.growBBox(src.block.BBox)
	if h := segmentHref(runs, src); h != "" {
		p.firstFragmentHadHref = true
		if p.anyHref == "" {
			p.anyHref = h
		}
	}
}

func (p *pendingEntry) addContinuation(runs []idm.Span, text string, src blockSource) {
	before := runsText(p.contentRuns)
	joined := joinEntryText(before, text)
	combined, ok := joinFragmentRuns(p.contentRuns, before, runs, text, joined)
	if !ok {
		p.spansBad = true
		combined = []idm.Span{{Text: joined}}
	}
	p.contentRuns = combined
	p.hadSpans = p.hadSpans || src.hadSpans
	p.spansBad = p.spansBad || src.invalidSpans
	p.growBBox(src.block.BBox)
	if h := segmentHref(runs, src); h != "" {
		if p.anyHref == "" {
			p.anyHref = h
		}
		if p.continuationHref == "" {
			p.continuationHref = h
		}
	}
}

func (p *pendingEntry) growBBox(r idm.Rect) {
	p.bbox = idm.Rect{
		X0: minf(p.bbox.X0, r.X0),
		Y0: minf(p.bbox.Y0, r.Y0),
		X1: maxf(p.bbox.X1, r.X1),
		Y1: maxf(p.bbox.Y1, r.Y1),
	}
}

func (p *pendingEntry) finalize() *parsedEntry {
	contentText := runsText(p.contentRuns)
	labelStart, label, ok := trailingPageLabel(contentText)
	titleEnd := labelStart
	for titleEnd > 0 {
		r, size := utf8.DecodeLastRuneInString(contentText[:titleEnd])
		if !unicode.IsSpace(r) {
			break
		}
		titleEnd -= size
	}
	titleText := contentText[:titleEnd]
	if !ok {
		titleText = contentText
		label = ""
		labelStart = len(contentText)
	}
	titleRuns := sliceRuns(p.contentRuns, 0, titleEnd)
	labelRuns := sliceRuns(p.contentRuns, labelStart, len(contentText))

	text, runs, titleStartPos, titleEndPos := composeEntry(
		p.prefix, p.prefixRuns, titleText, titleRuns, label, labelRuns,
	)
	if runs != nil {
		if !p.firstFragmentHadHref && p.continuationHref != "" {
			offset := 0
			for i := range runs {
				start := offset
				end := start + len(runs[i].Text)
				if end > titleStartPos && start < titleEndPos && runs[i].Href == "" {
					runs[i].Href = p.continuationHref
				}
				offset = end
			}
		}
		runs = mergeRuns(runs)
	}
	var spans []idm.Span
	if p.hadSpans && !p.spansBad && runs != nil && runsText(runs) == text {
		spans = runs
	}
	href := ""
	if spans == nil || firstHref(spans) == "" {
		href = p.anyHref
		if href == "" {
			href = p.continuationHref
		}
	}
	return &parsedEntry{
		emitIdx:    p.emitIdx,
		startOrder: p.startOrder,
		page:       p.page,
		startX:     p.startX,
		bbox:       p.bbox,
		column:     p.column,
		fontSize:   p.fontSize,
		emSize:     p.emSize,
		confidence: p.confidence,
		prefix:     p.prefix,
		title:      titleText,
		label:      label,
		text:       text,
		spans:      spans,
		href:       href,
	}
}

func (p *pendingEntry) finalizeIncomplete() idm.Block {
	var text string
	var runs []idm.Span
	if p.hasPrefix {
		text = p.prefix
		runs = cloneRuns(p.prefixRuns)
	}
	contentText := runsText(p.contentRuns)
	if contentText != "" {
		if text != "" {
			sep := idm.Span{Text: " "}
			if len(runs) > 0 {
				sep = styleSpan(runs[len(runs)-1], " ")
			}
			runs = appendRaw(runs, sep)
			text += " "
		}
		runs = appendRaw(runs, cloneRuns(p.contentRuns)...)
		text += contentText
	}
	var spans []idm.Span
	if p.hadSpans && !p.spansBad && runsText(runs) == text {
		spans = mergeRuns(runs)
	}
	return idm.Block{
		Kind:       idm.KindParagraph,
		Text:       text,
		Spans:      spans,
		Page:       p.page,
		BBox:       p.bbox,
		Confidence: p.confidence,
		FontSize:   p.fontSize,
		EmSize:     p.emSize,
		Column:     p.column,
	}
}

func composeEntry(prefix string, prefixRuns []idm.Span, title string, titleRuns []idm.Span, label string, labelRuns []idm.Span) (string, []idm.Span, int, int) {
	var b strings.Builder
	var runs []idm.Span
	titleStart, titleEnd := 0, 0
	addPiece := func(piece string, pieceRuns []idm.Span) (int, int) {
		if piece == "" {
			return b.Len(), b.Len()
		}
		if b.Len() > 0 {
			sep := idm.Span{Text: " "}
			if len(runs) > 0 {
				sep = styleSpan(runs[len(runs)-1], " ")
			} else if len(pieceRuns) > 0 {
				sep = styleSpan(pieceRuns[0], " ")
			}
			runs = appendRaw(runs, sep)
			b.WriteByte(' ')
		}
		start := b.Len()
		runs = appendRaw(runs, cloneRuns(pieceRuns)...)
		b.WriteString(piece)
		return start, b.Len()
	}
	addPiece(prefix, prefixRuns)
	titleStart, titleEnd = addPiece(title, titleRuns)
	addPiece(label, labelRuns)
	return b.String(), runs, titleStart, titleEnd
}

// assignDepths clusters entry start x positions at ±4 pt across the contents
// run and ranks each page's clusters left to right, capped at depth 3.
func assignDepths(entries []*parsedEntry) {
	if len(entries) == 0 {
		return
	}
	type pair struct {
		i int
		x float64
	}
	pairs := make([]pair, len(entries))
	for i, e := range entries {
		pairs[i] = pair{i: i, x: e.startX}
	}
	sort.SliceStable(pairs, func(a, b int) bool { return pairs[a].x < pairs[b].x })
	cluster := make([]int, len(entries))
	next := 0
	groupStart := 0.0
	for i, p := range pairs {
		if i == 0 || p.x-groupStart > depthClusterTolerance+1e-9 {
			groupStart = p.x
			if i > 0 {
				next++
			}
		}
		cluster[p.i] = next
	}
	byPage := map[int][]int{}
	for i, e := range entries {
		byPage[e.page] = append(byPage[e.page], i)
	}
	for _, idxs := range byPage {
		seen := map[int]bool{}
		for _, i := range idxs {
			seen[cluster[i]] = true
		}
		ids := make([]int, 0, len(seen))
		for id := range seen {
			ids = append(ids, id)
		}
		sort.Ints(ids)
		rank := make(map[int]int, len(ids))
		for r, id := range ids {
			if r > 3 {
				r = 3
			}
			rank[id] = r
		}
		for _, i := range idxs {
			entries[i].depth = rank[cluster[i]]
		}
	}
}

// --- page and row detection helpers ---

func isContentsTitle(s string) bool {
	switch idm.NormalizeTitle(s) {
	case "contents", "brief contents", "table of contents":
		return true
	}
	return false
}

func isLineBlock(b idm.Block) bool {
	if b.Kind.IsFurniture() {
		return false
	}
	switch b.Kind {
	case idm.KindParagraph, idm.KindList, idm.KindHeading:
		return strings.TrimSpace(b.Text) != ""
	}
	return false
}

func isTitleBlock(b idm.Block, page int, outline []idm.OutlineEntry) bool {
	if isContentsTitle(b.Text) {
		return true
	}
	for _, entry := range outline {
		if entry.Page == page && idm.TitleMatches(b.Text, entry.Title) {
			return true
		}
	}
	return false
}

func isContinuationPage(page int, blocks []idm.Block, idxs []int) bool {
	labels := 0
	var xs []float64
	contentsHeader := false
	for _, idx := range idxs {
		b := blocks[idx]
		if b.Kind.IsFurniture() {
			if b.Kind == idm.KindHeader && isContentsTitle(b.Text) {
				contentsHeader = true
			}
			continue
		}
		if !isLineBlock(b) {
			continue
		}
		if _, _, ok := trailingPageLabel(strings.TrimSpace(b.Text)); ok {
			labels++
			xs = append(xs, b.BBox.X0)
		}
	}
	if labels < continuationMinLines {
		return false
	}
	if contentsHeader {
		return true
	}
	return hasLeftEdgeCluster(xs, continuationEdgeTolerance, continuationMinCluster)
}

func hasLeftEdgeCluster(xs []float64, tolerance float64, min int) bool {
	if len(xs) < min {
		return false
	}
	sorted := append([]float64(nil), xs...)
	sort.Float64s(sorted)
	for i := 0; i < len(sorted); i++ {
		n := 0
		for j := 0; j < len(sorted); j++ {
			if sorted[j] >= sorted[i]-tolerance && sorted[j] <= sorted[i]+tolerance {
				n++
			}
		}
		if n >= min {
			return true
		}
	}
	return false
}

func isStandalonePrefix(s string) bool {
	if s == "" {
		return false
	}
	if strings.Trim(s, "0123456789") == "" {
		return true
	}
	return len(s) == 1 && s[0] >= 'A' && s[0] <= 'Z'
}

// trailingPageLabel reports the byte start and text of the trailing page-label
// token when the last whitespace-separated token is a page label.
func trailingPageLabel(s string) (int, string, bool) {
	trimmed := strings.TrimRightFunc(s, unicode.IsSpace)
	if trimmed == "" {
		return 0, "", false
	}
	start := strings.LastIndexFunc(trimmed, unicode.IsSpace) + 1
	token := trimmed[start:]
	if !isPageLabel(token) {
		return 0, "", false
	}
	return start, token, true
}

func isPageLabel(token string) bool {
	if token == "" {
		return false
	}
	digits := true
	for i := 0; i < len(token); i++ {
		if token[i] < '0' || token[i] > '9' {
			digits = false
			break
		}
	}
	if digits {
		return true
	}
	if !romanNumeral.MatchString(token) {
		return false
	}
	// Front-matter folios do not reach four digits; bounding the value keeps
	// word-like strings such as "mix" (MIX = 1009) from ending an entry.
	return romanValue(token) <= 1000
}

func romanValue(token string) int {
	values := [...]int{'i': 1, 'v': 5, 'x': 10, 'l': 50, 'c': 100, 'd': 500, 'm': 1000}
	total := 0
	for i := 0; i < len(token); i++ {
		v := values[token[i]]
		if i+1 < len(token) && v < values[token[i+1]] {
			total -= v
		} else {
			total += v
		}
	}
	return total
}

// --- styled-run helpers ---

type blockSource struct {
	idx          int
	block        idm.Block
	runs         []idm.Span
	hadSpans     bool
	invalidSpans bool
	anyHref      string
}

func makeSource(idx int, b idm.Block) blockSource {
	src := blockSource{idx: idx, block: b}
	for _, s := range b.Spans {
		if s.Href != "" {
			src.anyHref = s.Href
			break
		}
	}
	if len(b.Spans) > 0 && spanText(b.Spans) == b.Text {
		src.runs = cloneRuns(b.Spans)
		src.hadSpans = true
		return src
	}
	if len(b.Spans) > 0 {
		src.invalidSpans = true
	}
	src.runs = []idm.Span{{Text: b.Text}}
	return src
}

func segmentHref(runs []idm.Span, src blockSource) string {
	if h := firstHref(runs); h != "" {
		return h
	}
	if src.invalidSpans {
		return src.anyHref
	}
	return ""
}

func styleSpan(src idm.Span, text string) idm.Span {
	return idm.Span{
		Text:   text,
		Bold:   src.Bold,
		Italic: src.Italic,
		Mono:   src.Mono,
		Super:  src.Super,
		Sub:    src.Sub,
		Href:   src.Href,
	}
}

func sameStyle(a, b idm.Span) bool {
	return a.Bold == b.Bold && a.Italic == b.Italic && a.Mono == b.Mono &&
		a.Super == b.Super && a.Sub == b.Sub && a.Href == b.Href
}

func spanText(spans []idm.Span) string {
	var b strings.Builder
	for _, s := range spans {
		b.WriteString(s.Text)
	}
	return b.String()
}

func runsText(runs []idm.Span) string { return spanText(runs) }

func firstHref(runs []idm.Span) string {
	for _, s := range runs {
		if s.Href != "" {
			return s.Href
		}
	}
	return ""
}

func cloneRuns(runs []idm.Span) []idm.Span {
	if len(runs) == 0 {
		return nil
	}
	return append([]idm.Span(nil), runs...)
}

func appendRaw(dst []idm.Span, src ...idm.Span) []idm.Span {
	for _, s := range src {
		if s.Text != "" {
			dst = append(dst, s)
		}
	}
	return dst
}

func appendMerged(dst []idm.Span, s idm.Span) []idm.Span {
	if s.Text == "" {
		return dst
	}
	if n := len(dst); n > 0 && sameStyle(dst[n-1], s) {
		dst[n-1].Text += s.Text
		return dst
	}
	return append(dst, s)
}

func mergeRuns(runs []idm.Span) []idm.Span {
	var out []idm.Span
	for _, s := range runs {
		out = appendMerged(out, s)
	}
	return out
}

// normalizeRuns trims and collapses whitespace to single spaces while keeping
// each rune's styling and href.
func normalizeRuns(runs []idm.Span) []idm.Span {
	var out []idm.Span
	hasContent := false
	pendingSpace := false
	var spaceStyle idm.Span
	for _, sp := range runs {
		for _, r := range sp.Text {
			if unicode.IsSpace(r) {
				if hasContent && !pendingSpace {
					pendingSpace = true
					spaceStyle = styleSpan(sp, " ")
				}
				continue
			}
			if pendingSpace {
				out = appendMerged(out, spaceStyle)
				pendingSpace = false
			}
			out = appendMerged(out, styleSpan(sp, string(r)))
			hasContent = true
		}
	}
	return out
}

func splitSegments(runs []idm.Span, sep rune) [][]idm.Span {
	segments := [][]idm.Span{nil}
	for _, sp := range runs {
		start := 0
		for i, r := range sp.Text {
			if r != sep {
				continue
			}
			if i > start {
				segments[len(segments)-1] = appendMerged(segments[len(segments)-1], styleSpan(sp, sp.Text[start:i]))
			}
			segments = append(segments, nil)
			start = i + utf8.RuneLen(r)
		}
		if start < len(sp.Text) {
			segments[len(segments)-1] = appendMerged(segments[len(segments)-1], styleSpan(sp, sp.Text[start:]))
		}
	}
	return segments
}

func sliceRuns(runs []idm.Span, start, end int) []idm.Span {
	if start < 0 {
		start = 0
	}
	if start >= end {
		return nil
	}
	var out []idm.Span
	pos := 0
	for _, sp := range runs {
		next := pos + len(sp.Text)
		if next <= start {
			pos = next
			continue
		}
		if pos >= end {
			break
		}
		from := start - pos
		if from < 0 {
			from = 0
		}
		to := end - pos
		if to > len(sp.Text) {
			to = len(sp.Text)
		}
		if from < to {
			c := sp
			c.Text = sp.Text[from:to]
			out = appendRaw(out, c)
		}
		pos = next
	}
	return out
}

// joinEntryText joins a wrapped title fragment to its continuation: directly
// when the text ends in a hyphen after a letter (keeping that hyphen), or with
// a single space otherwise.
func joinEntryText(a, b string) string {
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	runes := []rune(a)
	if len(runes) >= 2 && runes[len(runes)-1] == '-' && unicode.IsLetter(runes[len(runes)-2]) {
		return a + b
	}
	return a + " " + b
}

func joinFragmentRuns(aRuns []idm.Span, aText string, bRuns []idm.Span, bText, joined string) ([]idm.Span, bool) {
	if aText == "" {
		return cloneRuns(bRuns), runsText(bRuns) == joined
	}
	if bText == "" {
		return cloneRuns(aRuns), runsText(aRuns) == joined
	}
	switch {
	case joined == aText+bText:
		out := cloneRuns(aRuns)
		out = appendRaw(out, cloneRuns(bRuns)...)
		return mergeRuns(out), true
	case joined == aText+" "+bText:
		out := cloneRuns(aRuns)
		sep := idm.Span{Text: " "}
		if len(out) > 0 {
			sep = styleSpan(out[len(out)-1], " ")
		} else if len(bRuns) > 0 {
			sep = styleSpan(bRuns[0], " ")
		}
		out = appendRaw(out, sep)
		out = appendRaw(out, cloneRuns(bRuns)...)
		return mergeRuns(out), true
	}
	return nil, false
}

func minf(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

func maxf(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}
