package render

import (
	"maps"
	"math"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/normalize"
)

// ListItem marks a paragraph as one item of a bulleted list. The bullet glyph
// stays in Paragraph.Text so text metrics do not change; only the XHTML drops
// it. BulletX is the item's bullet left edge and TextX the continuation text
// margin, learned from the first wrapped line (zero until one arrives).
type ListItem struct {
	Depth          int
	BulletX, TextX float64
}

// Paragraph is a run of consecutive line blocks that belong together.
//
// Extraction produces one block per visual line. Merging them is the first
// piece of structure the reader actually notices: a book rendered as one
// paragraph per line is technically readable and unpleasant to read.
type Paragraph struct {
	Kind     idm.Kind // KindParagraph, KindHeading, KindCode or KindFigure
	Level    int      // 1..3, headings only
	Text     string
	Page     int
	Box      idm.Rect
	FontSize float64
	// EmSize is the font's rendered em size in points, taken from the source
	// blocks. Zero means unknown; it is never compared with FontSize, which
	// measures ink height.
	EmSize float64
	// Image is set for figures.
	Image *idm.Image
	// Alt is the text drawn inside a figure, used as its alternative text.
	Alt string
	// Cover marks a figure as the book's cover rather than content.
	Cover bool
	// Table is set for recovered tables.
	Table *idm.TableGrid
	// Spans carry inline styling, when the source had any. They concatenate
	// to Text exactly, or they are nil.
	Spans []idm.Span
	// Aside is the aside membership metadata, copied from the block.
	Aside *idm.Aside
	// TOC and Index carry the structured entry for printed contents and index
	// entries.
	TOC   *idm.TOCEntry
	Index *idm.IndexEntry
	// Annotations are the margin notes attached to a code listing.
	Annotations []idm.CodeAnnotation
	// ListItem is set when the paragraph is one bulleted list item.
	ListItem *ListItem

	// column is the source column index, kept to stop same-baseline joins
	// from crossing columns.
	column int
	// tail is the box of the last source line merged into the paragraph.
	// A same-baseline fragment is measured against that line, not against
	// the paragraph's wider union box.
	tail idm.Rect
	// tailText is the last source line's text, kept for the first-line
	// indent and list guards.
	tailText string
	// listItem marks a paragraph whose first line is a list item marker.
	listItem bool
	// mono marks a paragraph containing monospace prose (not code kind).
	mono bool
	// emRunes counts the runes set at each trusted em size once pieces have
	// been merged; nil while the paragraph is a single piece.
	emRunes map[float64]int
	// tailEmSize is the trusted rendered em size of the last source line.
	tailEmSize float64
	// tailFontSize is the ink-height FontSize of the last source line.
	tailFontSize float64
	// ascenderlessTail marks a last merge that used the ascenderless prose
	// fallback; the next stacked-line merge keeps its original size guard.
	ascenderlessTail bool
	// minListGap is the smallest line gap already accepted inside a list
	// item. The list-exit guard uses it before any page-wide pitch.
	minListGap float64
	// columnLeft and columnRight are the local text column's bounds. The
	// list-exit guard uses them to tell a wrapped item continuation from an
	// ordinary indented paragraph after the list.
	columnLeft  float64
	columnRight float64
}

// openList tracks the depth-0 item a nested dash line can attach to. It stays
// open across wrapped lines and nested items, and closes when prose or another
// block interrupts the list or the page changes.
type openList struct {
	bulletX  float64
	fontSize float64
	page     int
	aside    string
}

// columnKey identifies one local text column: page, source column and aside.
type columnKey struct {
	page   int
	column int
	aside  string
}

// textColumns estimates text column bounds per page and per local group
// (page + source column + aside key). A tenth of the lines are ignored at each
// edge in larger groups so a centred title or a long display line does not
// move the column. A group with fewer than two lines falls back to the page's
// right edge, which is the only bound it cannot estimate from itself.
func textColumns(blocks []idm.Block) (map[columnKey]columnBounds, map[int]columnBounds) {
	type samples struct {
		lefts  []float64
		rights []float64
	}
	pages := make(map[int]*samples, 32)
	groups := make(map[columnKey]*samples, 64)
	add := func(s *samples, b idm.Block) {
		s.lefts = append(s.lefts, b.BBox.X0)
		s.rights = append(s.rights, b.BBox.X1)
	}
	for _, b := range blocks {
		if b.Kind != idm.KindParagraph || b.Mono || strings.TrimSpace(b.Text) == "" {
			continue
		}
		if b.BBox.X1 <= b.BBox.X0 {
			continue
		}
		ps := pages[b.Page]
		if ps == nil {
			ps = &samples{}
			pages[b.Page] = ps
		}
		add(ps, b)
		key := columnKey{page: b.Page, column: b.Column, aside: asideKey(b.Aside)}
		gs := groups[key]
		if gs == nil {
			gs = &samples{}
			groups[key] = gs
		}
		add(gs, b)
	}

	pageBounds := make(map[int]columnBounds, len(pages))
	for page, s := range pages {
		sort.Float64s(s.lefts)
		sort.Float64s(s.rights)
		pageBounds[page] = columnBounds{
			left:  s.lefts[len(s.lefts)/10],
			right: s.rights[len(s.rights)*9/10],
		}
	}
	groupBounds := make(map[columnKey]columnBounds, len(groups))
	for key, s := range groups {
		sort.Float64s(s.lefts)
		sort.Float64s(s.rights)
		right := pageBounds[key.page].right
		if len(s.rights) >= 2 {
			right = s.rights[len(s.rights)*9/10]
		}
		groupBounds[key] = columnBounds{
			left:  s.lefts[len(s.lefts)/10],
			right: right,
		}
	}
	return groupBounds, pageBounds
}

// columnsFor returns the local column bounds for a block, falling back to the
// page bounds if its group has no text lines.
func columnsFor(b idm.Block, groups map[columnKey]columnBounds, pages map[int]columnBounds) columnBounds {
	key := columnKey{page: b.Page, column: b.Column, aside: asideKey(b.Aside)}
	if c, ok := groups[key]; ok {
		return c
	}
	return pages[b.Page]
}

// columnBounds are one page's estimated text column edges.
type columnBounds struct {
	left, right float64
}

// GroupParagraphs merges line blocks into paragraphs and classifies headings.
//
// The heading rule is deliberately simple: a paragraph is a heading when it is
// at least 1.2x the body text size and short enough to be a title. The layout
// stage will replace this with a rule that uses position and surrounding
// context as well; until then, a conservative rule beats no structure at all.
func GroupParagraphs(blocks []idm.Block) []Paragraph {
	return groupParagraphs(blocks, nil)
}

// groupParagraphs is GroupParagraphs with hyphenation evidence; nil evidence
// joins lines with normalize.JoinLines.
func groupParagraphs(blocks []idm.Block, ev *normalize.HyphenEvidence) []Paragraph {
	pitch := pagePitch(blocks)
	groupColumns, pageColumns := textColumns(blocks)
	bodySizes := pageBodySizes(blocks)
	var out []Paragraph
	var open *openList

	for bi, b := range blocks {
		if b.Kind.IsFurniture() {
			continue
		}
		if b.Kind == idm.KindCode {
			// Code is already verbatim: keep its indentation and line breaks
			// exactly as layout grouped them, and never merge it into prose.
			open = nil
			out = append(out, Paragraph{
				Kind:        idm.KindCode,
				Text:        b.Text,
				Page:        b.Page,
				Box:         b.BBox,
				FontSize:    b.FontSize,
				EmSize:      b.EmSize,
				Aside:       b.Aside,
				Annotations: b.Annotations,
			})
			continue
		}
		if b.Kind == idm.KindFigure && b.Image != nil {
			open = nil
			out = append(out, Paragraph{
				Kind: idm.KindFigure, Text: b.Text, Alt: b.Alt, Cover: b.Cover,
				Page: b.Page, Box: b.BBox, Image: b.Image, Spans: b.Spans,
				Aside: b.Aside,
			})
			continue
		}
		if b.Kind == idm.KindEquation && b.Image != nil {
			open = nil
			out = append(out, Paragraph{
				Kind: idm.KindEquation, Text: b.Text, Alt: b.Alt,
				Page: b.Page, Box: b.BBox, FontSize: b.FontSize, EmSize: b.EmSize,
				Image: b.Image, Spans: b.Spans, Aside: b.Aside,
			})
			continue
		}

		if b.Kind == idm.KindTable && b.Table != nil {
			open = nil
			out = append(out, Paragraph{
				Kind: idm.KindTable, Page: b.Page, Box: b.BBox, Table: b.Table,
				Aside: b.Aside,
			})
			continue
		}

		// Printed contents and index entries are complete standalone rows:
		// they never merge with a neighbour and are never heading-classified.
		// Text is kept byte-for-byte so copied Spans still reconstruct it.
		if b.Kind == idm.KindTOCEntry || b.Kind == idm.KindIndexEntry {
			open = nil
			if strings.TrimSpace(b.Text) == "" {
				continue
			}
			out = append(out, Paragraph{
				Kind: b.Kind, Text: b.Text, Page: b.Page, Box: b.BBox,
				FontSize: b.FontSize, EmSize: b.EmSize, Spans: b.Spans, Aside: b.Aside,
				TOC: b.TOC, Index: b.Index,
			})
			continue
		}

		if text := strings.TrimSpace(b.Text); text == "" {
			continue
		}

		// A bullet line opens a Depth 0 item. A dash line opens a Depth 1
		// item only when a depth-0 item is still open on the same page and
		// aside, and the dash is indented far enough from that item's bullet.
		if b.Page != pageOf(open) {
			open = nil
		}
		depth := -1
		if isListItemBlock(b) {
			depth = 0
		} else if nestedItemDepth(b, open) == 1 {
			depth = 1
		}
		if depth >= 0 {
			kind := b.Kind
			if kind != idm.KindList || depth > 0 {
				kind = idm.KindParagraph
			}
			item := &ListItem{Depth: depth, BulletX: b.BBox.X0}
			cols := columnsFor(b, groupColumns, pageColumns)
			out = append(out, Paragraph{
				Kind:         kind,
				Text:         strings.TrimSpace(b.Text),
				Page:         b.Page,
				Box:          b.BBox,
				FontSize:     b.FontSize,
				EmSize:       b.EmSize,
				Spans:        b.Spans,
				Aside:        b.Aside,
				ListItem:     item,
				column:       b.Column,
				tail:         b.BBox,
				tailText:     strings.TrimSpace(b.Text),
				listItem:     startsListItem(b.Text),
				mono:         b.Mono,
				columnLeft:   cols.left,
				columnRight:  cols.right,
				tailEmSize:   b.EmSize,
				tailFontSize: b.FontSize,
			})
			if depth == 0 {
				open = &openList{
					bulletX: b.BBox.X0, fontSize: b.FontSize,
					page: b.Page, aside: asideKey(b.Aside),
				}
			}
			continue
		}

		if n := len(out); n > 0 {
			prev := out[n-1]
			swallowedProse := prev.ListItem != nil && indentedProseAfterList(prev, b, blocks, bi, pitch[b.Page], bodySizes[b.Page])
			dashProse := prev.ListItem != nil && startsNestedMarker(b.Text)
			if !swallowedProse && !dashProse && shouldMerge(prev, b, pitch[b.Page]) {
				out[n-1] = merge(prev, b, ev)
				continue
			}
		}

		open = nil
		kind := b.Kind
		if kind != idm.KindList {
			kind = idm.KindParagraph
		}
		out = append(out, Paragraph{
			Kind:         kind,
			Text:         strings.TrimSpace(b.Text),
			Page:         b.Page,
			Box:          b.BBox,
			FontSize:     b.FontSize,
			EmSize:       b.EmSize,
			Spans:        b.Spans,
			Aside:        b.Aside,
			column:       b.Column,
			tail:         b.BBox,
			tailText:     strings.TrimSpace(b.Text),
			listItem:     startsListItem(b.Text),
			mono:         b.Mono,
			tailEmSize:   b.EmSize,
			tailFontSize: b.FontSize,
		})
	}

	classifyHeadings(out)
	return out
}

// pageOf is the page an open list lives on, or zero when no list is open.
func pageOf(open *openList) int {
	if open == nil {
		return 0
	}
	return open.page
}

// nestedItemDepth reports whether b can be a Depth 1 item under open. A dash
// marker must sit at least half the item's font size right of the depth-0
// item's bullet; otherwise it stays prose.
func nestedItemDepth(b idm.Block, open *openList) int {
	if open == nil || !isNestedItemBlock(b) {
		return 0
	}
	if b.Page != open.page || asideKey(b.Aside) != open.aside {
		return 0
	}
	size := open.fontSize
	if size <= 0 {
		size = b.FontSize
	}
	if size <= 0 || b.BBox.X0 < open.bulletX+0.5*size {
		return 0
	}
	return 1
}

// shouldMerge reports whether next continues the paragraph that prev ends.
// pagePitch is the typical baseline distance between consecutive lines on a
// page.
//
// Merging on the ink gap between boxes is fragile: a line with no descender is
// 2-3 points shorter than the one above it, which is the same difference a
// paragraph break makes. The baseline distance is constant for a page, so a
// paragraph break is a *departure* from it rather than an absolute number.
func pagePitch(blocks []idm.Block) map[int]float64 {
	samples := make(map[int][]float64, 32)
	byPage := make(map[int]idm.Block, 32)
	pagesWithCode := make(map[int]bool, 32)

	for _, b := range blocks {
		if b.Kind == idm.KindCode {
			pagesWithCode[b.Page] = true
			continue
		}
		if b.Kind != idm.KindParagraph || b.Text == "" {
			continue
		}
		prev, ok := byPage[b.Page]
		byPage[b.Page] = b
		if !ok {
			continue
		}

		delta := prev.BBox.Y0 - b.BBox.Y0
		lineHeight := math.Max(prev.FontSize, b.FontSize)
		if delta <= 0 || lineHeight <= 0 || delta > 3*lineHeight {
			continue
		}
		samples[b.Page] = append(samples[b.Page], delta)
	}

	out := make(map[int]float64, len(samples))
	for page, values := range samples {
		if pagesWithCode[page] || len(values) < 3 {
			// Code interrupts the prose flow, so paragraph gaps across a
			// listing look like loose leading. Fall back to the default
			// 2.2x line-height limit on those pages instead of raising it.
			continue
		}
		out[page] = medianFloat(values)
	}
	return out
}

func medianFloat(values []float64) float64 {
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	mid := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return sorted[mid]
	}
	return (sorted[mid-1] + sorted[mid]) / 2
}

// asideKey identifies one aside membership. A nil Aside is its own value,
// distinct from any named aside.
func asideKey(a *idm.Aside) string {
	if a == nil {
		return "\x00"
	}
	return a.ID
}

// isTitleAside reports whether a is a title-role aside block.
func isTitleAside(a *idm.Aside) bool {
	return a != nil && a.Role == "title"
}

func shouldMerge(prev Paragraph, next idm.Block, pitchLimit float64) bool {
	if prev.Kind != idm.KindParagraph || next.Kind != idm.KindParagraph || prev.Page != next.Page {
		return false
	}

	// An aside is a box of its own: never merge across an ID boundary (nil
	// counts as its own value) or a title-role line into what follows.
	if asideKey(prev.Aside) != asideKey(next.Aside) {
		return false
	}
	if isTitleAside(prev.Aside) || isTitleAside(next.Aside) {
		return false
	}

	// A bulleted line opens a new item; wrapped continuation lines do not
	// start with a bullet and are handled below.
	if isListItemBlock(next) {
		return false
	}

	// Two blocks on one visual baseline are fragments of a line, not
	// consecutive lines: join them only when they sit in the same column and
	// touch horizontally, with any other same-baseline pair left apart. The
	// fragment can be set smaller than the line it hangs off, but a drop cap
	// is a display initial, not a fragment, so a large size ratio keeps the
	// two blocks apart.
	tail := paragraphTail(prev)
	size := geometrySize(prev, next)
	if size > 0 && sameLineBand(tail, next.BBox, size) {
		if !sameLineSizes(prev.FontSize, next.FontSize) {
			return false
		}
		gap := next.BBox.X0 - tail.X1
		if gap >= -1 && gap <= 0.3*size {
			if prev.column != next.Column {
				return false
			}
			return true
		}
		// Not a touching fragment: leave the pair to the stacked-line rules
		// below so same-baseline columns keep their previous grouping.
	}

	// A wrapped list-item line must sit at the item's text margin. Anything
	// else (trailing prose at the bullet margin, a different indent) ends the
	// item and starts a new paragraph.
	if prev.ListItem != nil && !listContinues(prev, next) {
		return false
	}

	// A size change means a different role: a heading, a caption, a footnote.
	if prev.FontSize <= 0 || next.FontSize <= 0 {
		return false
	}
	if prev.ascenderlessTail && prev.tailFontSize > 0 {
		if math.Abs(prev.tailFontSize-next.FontSize) > 0.15*math.Max(prev.tailFontSize, next.FontSize) {
			return false
		}
	}
	if math.Abs(prev.FontSize-next.FontSize) > 0.15*math.Max(prev.FontSize, next.FontSize) &&
		!ascenderlessProseMerge(prev, next) {
		return false
	}
	lineHeight := math.Max(prev.FontSize, next.FontSize)

	// An attribution line starting with an em dash or horizontal bar after a
	// closing quote starts its own paragraph; it is never the quote's body.
	if startsDashAttribution(next.Text) && endsClosingQuote(prev.Text) {
		return false
	}

	// A first-line indent starts a new paragraph: the next line begins a
	// noticeable step to the right of the previous line's left edge after the
	// previous line closed a sentence. A continuation line returns to the
	// paragraph margin or stays left of it. List items, margin notes and
	// centred display lines are not first-line indents.
	if next.BBox.X0 > tail.X0+lineHeight && endsClosedParagraph(prev.Text) &&
		!startsListItem(next.Text) && !prev.listItem &&
		next.BBox.X0 <= tail.X0+3*lineHeight &&
		!isCenteredNextLine(tail, next.BBox, lineHeight) {
		return false
	}

	// Next must start no further right than the previous line ends, or the two
	// are side by side on the same baseline: a title and its right-aligned
	// date, or two columns that share a band.
	if next.BBox.X0 >= prev.Box.X1 {
		return false
	}

	// Positive pitch means next sits below prev. Overlap or reordering is not a
	// continuation.
	pitch := prev.Box.Y0 - next.BBox.Y0
	if pitch < -0.5*lineHeight {
		return false
	}

	// A page has one leading; a paragraph break adds to it. 1.3 leaves room
	// for a page whose lines are set on a slightly uneven grid.
	limit := 2.2 * lineHeight
	if pitchLimit > 0 && 1.3*pitchLimit > limit {
		limit = 1.3 * pitchLimit
	}
	// Without a measured page pitch (a page with code), a line ending in a
	// hyphen is a word broken across lines; give its continuation the slack
	// of descenders, which the ink-bottom pitch includes and lineHeight does not.
	if pitchLimit == 0 && strings.HasSuffix(strings.TrimSpace(prev.Text), "-") {
		limit = 2.4 * lineHeight
	}

	// The second bound matters on pages that mix sizes: a slide's wrapped
	// heading is set far looser than the code beneath it, and judging it by
	// the page's median pitch would cut the heading into one chapter per word.
	return pitch <= limit
}

// ascenderlessProseMerge allows a paragraph line whose ink contains only
// x-height letters to merge with its neighbour when both are non-mono prose
// with the same trusted EmSize. Inline code and role changes keep their
// EmSize/role differences, so this only repairs ascenderless wrapped lines
// whose max-top cap height is inherently small.
func ascenderlessProseMerge(prev Paragraph, next idm.Block) bool {
	if prev.mono || next.Mono || startsListItem(next.Text) {
		return false
	}
	if prev.tailEmSize <= 0 || next.EmSize <= 0 {
		return false
	}
	if math.Abs(prev.tailEmSize-next.EmSize) > 0.001 {
		return false
	}
	return isAscenderlessLine(prev.tailText, prev.FontSize, prev.tailEmSize) ||
		isAscenderlessLine(next.Text, next.FontSize, next.EmSize)
}

// isAscenderlessLine reports whether a line's ink is x-height only: no caps
// and no lowercase ascender glyphs, with a FontSize/EmSize ratio well below a
// cap-height line. Digits and punctuation do not count as letters.
func isAscenderlessLine(text string, fontSize, emSize float64) bool {
	if emSize <= 0 || fontSize <= 0 || fontSize > 0.63*emSize {
		return false
	}
	hasLetter := false
	for _, r := range text {
		if unicode.IsUpper(r) {
			return false
		}
		if !unicode.IsLetter(r) {
			continue
		}
		hasLetter = true
		if strings.ContainsRune("bdfhijkl", unicode.ToLower(r)) {
			return false
		}
	}
	return hasLetter
}

// startsListItem reports whether text begins with a bullet, an arrow, an en
// or em dash, or a numbered list marker such as "1." or "2)".
func startsListItem(text string) bool {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return false
	}
	r, size := utf8.DecodeRuneInString(trimmed)
	if strings.ContainsRune("•–—→●▪◦‣", r) {
		return true
	}
	if r >= '0' && r <= '9' {
		i := size
		for i < len(trimmed) && trimmed[i] >= '0' && trimmed[i] <= '9' {
			i++
		}
		if i < len(trimmed) && (trimmed[i] == '.' || trimmed[i] == ')') {
			return true
		}
	}
	return false
}

// startsDashAttribution reports whether text begins with an em dash or
// horizontal bar, the dash used before an attribution after a quote.
func startsDashAttribution(text string) bool {
	r, _ := utf8.DecodeRuneInString(strings.TrimSpace(text))
	return r == '—' || r == '―'
}

// centeredLineMaxShift is the largest left-edge shift, in line heights, that
// a centred display line may have relative to the line above it.
const centeredLineMaxShift = 1.6

// endsClosingQuote reports whether text ends with a closing quotation mark.
func endsClosingQuote(text string) bool {
	r, _ := utf8.DecodeLastRuneInString(strings.TrimSpace(text))
	return r == '”' || r == '’' || r == '"'
}

// isCenteredNextLine reports whether next is a centred display line relative
// to the previous line: its left edge shifts right like an indent, but its
// midpoint stays put and its right edge pulls back to match. Ragged/centred
// quotation lines are typography, not first-line paragraph indents. The shift
// must stay small: a full first-line indent (about two line heights) under a
// short closing line can share its midpoint by chance.
func isCenteredNextLine(tail, next idm.Rect, lineHeight float64) bool {
	if next.X0 <= tail.X0 || next.X0-tail.X0 > centeredLineMaxShift*lineHeight {
		return false
	}
	tailCenter := (tail.X0 + tail.X1) / 2
	nextCenter := (next.X0 + next.X1) / 2
	return math.Abs(nextCenter-tailCenter) <= 0.25*lineHeight &&
		tail.X1-next.X1 >= 0.3*lineHeight
}

// endsClosedParagraph reports whether text ends with sentence-closing
// punctuation (optionally followed by closing quotes or brackets), marking the
// end of a paragraph rather than a wrapped line.
func endsClosedParagraph(text string) bool {
	runes := []rune(strings.TrimSpace(text))
	for len(runes) > 0 && strings.ContainsRune(`”’"'")]}»`, runes[len(runes)-1]) {
		runes = runes[:len(runes)-1]
	}
	if len(runes) == 0 {
		return false
	}
	switch runes[len(runes)-1] {
	case '.', '!', '?', ':':
		return true
	}
	return false
}

// sameLineSizes reports whether two same-baseline blocks have compatible ink
// sizes. A fragment may be smaller than the line it hangs off; a ratio over
// 1.6 is a display initial or a different role rather than a fragment.
func sameLineSizes(a, b float64) bool {
	if a <= 0 || b <= 0 {
		return false
	}
	small, large := a, b
	if small > large {
		small, large = large, small
	}
	return large <= 1.6*small
}

// geometrySize is the line size same-baseline fragments are measured against:
// the larger of the two ink-heights.
func geometrySize(prev Paragraph, next idm.Block) float64 {
	return math.Max(prev.FontSize, next.FontSize)
}

// sameLineBand reports whether two boxes belong to one visual line: their
// baselines, approximated by their bottom edges, differ by at most a quarter
// of the line size. Ink boxes differ with ascenders, descenders and raised or
// lowered math, so a strong vertical overlap is accepted as the same band too.
func sameLineBand(a, b idm.Rect, size float64) bool {
	if math.Abs(a.Y0-b.Y0) <= 0.25*size {
		return true
	}
	minHeight := math.Min(a.Height(), b.Height())
	if minHeight <= 0 {
		return false
	}
	return a.VerticalOverlap(b) >= 0.75*minHeight
}

// paragraphTail is the box of the paragraph's last source line. Paragraphs
// built by groupParagraphs carry it; hand-built Paragraph values in tests fall
// back to their union Box.
func paragraphTail(prev Paragraph) idm.Rect {
	if prev.tail.X1 > prev.tail.X0 && prev.tail.Y1 > prev.tail.Y0 {
		return prev.tail
	}
	return prev.Box
}

// emRuneCounts is the paragraph's rune count per trusted em size.
func (p Paragraph) emRuneCounts() map[float64]int {
	if p.emRunes != nil || p.EmSize <= 0 {
		return p.emRunes
	}
	return map[float64]int{p.EmSize: len([]rune(strings.TrimSpace(p.Text)))}
}

// mergeEmSizes adds two pieces' rune counts and returns the em size that covers
// the most runes, so the order pieces are merged in does not matter. Text with
// no trusted em size is not counted, and a tie keeps the smaller size.
func mergeEmSizes(a, b Paragraph) (float64, map[float64]int) {
	counts := map[float64]int{}
	maps.Copy(counts, a.emRuneCounts())
	for em, n := range b.emRuneCounts() {
		counts[em] += n
	}
	var best float64
	for em, n := range counts {
		if best == 0 || n > counts[best] || (n == counts[best] && em < best) {
			best = em
		}
	}
	return best, counts
}

func merge(prev Paragraph, next idm.Block, ev *normalize.HyphenEvidence) Paragraph {
	before := prev.Text
	nextText := strings.TrimSpace(next.Text)
	prev.EmSize, prev.emRunes = mergeEmSizes(prev, Paragraph{Text: next.Text, EmSize: next.EmSize})
	tail := paragraphTail(prev)
	size := geometrySize(prev, next)
	touching := false
	if size > 0 && sameLineBand(tail, next.BBox, size) &&
		sameLineSizes(prev.FontSize, next.FontSize) && prev.column == next.Column {
		gap := next.BBox.X0 - tail.X1
		touching = gap >= -1 && gap <= 0.3*size
	}
	if touching {
		// Same-baseline fragments continue the line with no inserted
		// separator: the gap was already small enough to be one run of text.
		prev.Text = before + nextText
		prev.Spans = concatSpans(before, prev.Spans, nextText, next.Spans)
	} else {
		prev.Text = ev.JoinLines(before, next.Text)
		prev.Spans = mergeSpans(before, prev.Text, prev.Spans, before, next.Spans, nextText)
	}
	if !touching && prev.ListItem != nil {
		if gap := tail.Y0 - next.BBox.Y0; gap > 0 && (prev.minListGap == 0 || gap < prev.minListGap) {
			prev.minListGap = gap
		}
		if prev.ListItem.TextX == 0 {
			item := *prev.ListItem
			item.TextX = next.BBox.X0
			prev.ListItem = &item
		}
	}
	prev.Box = idm.Rect{
		X0: math.Min(prev.Box.X0, next.BBox.X0),
		Y0: math.Min(prev.Box.Y0, next.BBox.Y0),
		X1: math.Max(prev.Box.X1, next.BBox.X1),
		Y1: math.Max(prev.Box.Y1, next.BBox.Y1),
	}
	usedAscenderless := !touching && math.Abs(prev.FontSize-next.FontSize) > 0.15*math.Max(prev.FontSize, next.FontSize)
	prev.tail = next.BBox
	prev.tailText = nextText
	prev.mono = prev.mono || next.Mono
	prev.tailEmSize = next.EmSize
	prev.tailFontSize = next.FontSize
	prev.ascenderlessTail = usedAscenderless
	if next.FontSize > prev.FontSize {
		prev.FontSize = next.FontSize
	}
	return prev
}

// concatSpans joins two same-baseline fragments' styling with no separator.
// Runs are copied unchanged, so Sub and Super survive the join.
func concatSpans(prevText string, prev []idm.Span, nextText string, next []idm.Span) []idm.Span {
	if len(prev) == 0 && len(next) == 0 {
		return nil
	}
	left := prev
	if len(left) == 0 {
		left = []idm.Span{{Text: prevText}}
	}
	right := next
	if len(right) == 0 {
		right = []idm.Span{{Text: nextText}}
	}
	out := make([]idm.Span, 0, len(left)+len(right))
	out = append(out, left...)
	out = append(out, right...)
	if spanText(out) != prevText+nextText {
		return nil
	}
	return out
}

// mergeSpans joins the inline styling of two merged lines.
//
// A line with styling is merged with one without it all the time: a sentence
// carries a link on its first line and continues plain on the next. The plain
// side becomes one unstyled run, so the styling survives the merge instead of
// being thrown away with the whole paragraph.
//
// The join changes only the seam between the lines: it inserts a space, or
// removes a line-break hyphen so "con-" + "veniently" is one word. The runs keep
// concatenating to the text because that change is applied to the last run of
// the first line. Any other mismatch drops the styling rather than keeping
// runs that do not describe the paragraph.
func mergeSpans(prevText, after string, prev []idm.Span, before string, next []idm.Span, nextText string) []idm.Span {
	if len(prev) == 0 && len(next) == 0 {
		return nil
	}

	left := prev
	if len(left) == 0 {
		left = []idm.Span{{Text: prevText}}
	}
	right := next
	if len(right) == 0 {
		right = []idm.Span{{Text: nextText}}
	}

	// The joined text is the first line's text with its tail rewritten,
	// followed by the second line's runs unchanged.
	head, ok := strings.CutSuffix(after, spanText(right))
	leftText := spanText(left)
	last := left[len(left)-1].Text
	keep := commonPrefix(leftText, head)
	if !ok || keep < len(leftText)-len(last) {
		return nil
	}

	out := make([]idm.Span, 0, len(left)+len(right))
	out = append(out, left...)
	out[len(out)-1].Text = last[:keep-(len(leftText)-len(last))] + head[keep:]
	if out[len(out)-1].Text == "" {
		out = out[:len(out)-1]
	}
	return append(out, right...)
}

// commonPrefix is the length in bytes of the longest common prefix of a and b
// that ends on a rune boundary.
func commonPrefix(a, b string) int {
	n := 0
	for n < len(a) && n < len(b) && a[n] == b[n] {
		n++
	}
	for n > 0 && n < len(a) && !utf8.RuneStart(a[n]) {
		n--
	}
	return n
}

// spanText is the text a span list describes.
func spanText(spans []idm.Span) string {
	var b strings.Builder
	for _, s := range spans {
		b.WriteString(s.Text)
	}
	return b.String()
}

func classifyHeadings(paras []Paragraph) {
	if len(paras) == 0 {
		return
	}
	emBody := emBodySize(paras)
	inkBody := inkBodySize(paras)
	pageEm := pagesWithEmSize(paras)

	for i := range paras {
		p := &paras[i]
		// Code, figures, equations and printed contents/index rows are
		// separate roles already: a big label inside a figure, a short code
		// line or a contents row is not a section title.
		if p.Kind == idm.KindCode || p.Kind == idm.KindFigure ||
			p.Kind == idm.KindEquation || p.Kind == idm.KindTOCEntry ||
			p.Kind == idm.KindIndexEntry || p.ListItem != nil {
			continue
		}
		// A title-role aside line is a box title, not a section heading.
		if isTitleAside(p.Aside) {
			continue
		}
		if len([]rune(p.Text)) > 120 {
			continue
		}

		// Em and ink sizes are different measures: a trusted em size is
		// compared only with the em body size, and an ink-height FontSize only
		// with the ink body size. An em-less paragraph on a page that has
		// trusted em sizes is skipped: its ink height cannot be compared with
		// an em body, and a word-based rescue was measured to re-admit false
		// headings (3 to 36 per document on four maths PDFs). A heading whose
		// own line lost its glyph metrics on such a page therefore stays
		// unclassified.
		var body, size float64
		switch {
		case p.EmSize > 0:
			body, size = emBody, p.EmSize
		case !pageEm[p.Page]:
			body, size = inkBody, p.FontSize
		default:
			continue
		}
		if body <= 0 || size <= 0 || size < 1.2*body {
			continue
		}

		p.Kind = idm.KindHeading
		switch {
		case size >= headingLevel1Ratio*body:
			p.Level = 1
		case size >= 1.4*body:
			p.Level = 2
		default:
			p.Level = 3
		}
	}
}

// headingLevel1Ratio is the size ratio above which a heading is level 1.
const headingLevel1Ratio = 1.8

// pagesWithEmSize reports which pages carry any trusted rendered em size.
// On a page with no trusted em size at all the old ink-height rule still
// applies to its paragraphs; on a page that has trusted em sizes an em-less
// paragraph is not compared with the em body size.
func pagesWithEmSize(paras []Paragraph) map[int]bool {
	pages := make(map[int]bool, 32)
	for _, p := range paras {
		if p.Kind != idm.KindCode && p.EmSize > 0 {
			pages[p.Page] = true
		}
	}
	return pages
}

// pageBodySizes estimates each page's body text size the same way bodySize
// does for the document: character-weighted rather than paragraph-weighted.
func pageBodySizes(blocks []idm.Block) map[int]float64 {
	chars := make(map[int]map[float64]int, 32)
	totals := make(map[int]int, 32)
	for _, b := range blocks {
		if b.Kind != idm.KindParagraph {
			continue
		}
		size := b.EmSize
		if size <= 0 {
			size = b.FontSize
		}
		if size <= 0 {
			continue
		}
		n := len([]rune(b.Text))
		if n == 0 {
			continue
		}
		if chars[b.Page] == nil {
			chars[b.Page] = make(map[float64]int, 4)
		}
		chars[b.Page][size] += n
		totals[b.Page] += n
	}
	out := make(map[int]float64, len(chars))
	for page, counts := range chars {
		total := totals[page]
		sizes := make([]float64, 0, len(counts))
		for size := range counts {
			sizes = append(sizes, size)
		}
		sort.Float64s(sizes)
		seen := 0
		for _, size := range sizes {
			seen += counts[size]
			if seen*2 >= total {
				out[page] = size
				break
			}
		}
	}
	return out
}

// emBodySize returns the trusted-em body size: the character-weighted median
// of EmSize over non-code paragraphs that carry one. Paragraphs without a
// trusted em size are ignored so the units are never mixed.
func emBodySize(paras []Paragraph) float64 {
	chars := make(map[float64]int, 8)
	total := 0
	for _, p := range paras {
		if p.Kind == idm.KindCode || p.EmSize <= 0 {
			continue
		}
		n := len([]rune(p.Text))
		chars[p.EmSize] += n
		total += n
	}
	return weightedMedianSize(chars, total)
}

// inkBodySize returns the body size measured from ink-height FontSize, the
// original calculation. It skips code only and is kept separate from the em
// body because the two measures are not comparable.
func inkBodySize(paras []Paragraph) float64 {
	chars := make(map[float64]int, 8)
	total := 0
	for _, p := range paras {
		if p.Kind == idm.KindCode || p.FontSize <= 0 {
			continue
		}
		n := len([]rune(p.Text))
		chars[p.FontSize] += n
		total += n
	}
	return weightedMedianSize(chars, total)
}

// weightedMedianSize returns the size at which half the weighted characters
// are reached, or the largest size if the total is zero.
func weightedMedianSize(chars map[float64]int, total int) float64 {
	if total == 0 {
		return 0
	}
	sizes := make([]float64, 0, len(chars))
	for size := range chars {
		sizes = append(sizes, size)
	}
	sort.Float64s(sizes)
	seen := 0
	for _, size := range sizes {
		seen += chars[size]
		if seen*2 >= total {
			return size
		}
	}
	return sizes[len(sizes)-1]
}
