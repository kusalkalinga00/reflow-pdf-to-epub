// Package asides marks boxed asides and inset notes on the document.
package asides

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/figures"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/layout"
)

var (
	// noteLabel matches the label that opens an inset note run.
	noteLabel = regexp.MustCompile(`^(NOTE|TIP|WARNING|CAUTION|IMPORTANT)\s`)
	// exerciseTitle matches the printed exercise title opening a box.
	exerciseTitle = regexp.MustCompile(`^Exercise\s+[A-Z0-9]+\.\d+`)
	// captionLine matches a figure, table or listing caption line that must
	// never be pulled into an inset note run.
	captionLine = regexp.MustCompile(`^(Listing|Figure|Table)\s+\d`)
)

const (
	// boxMinColumnFraction is the smallest share of the document's prose column
	// a pale box must span to read as a deliberate aside box.
	boxMinColumnFraction = 0.85
	// memberInsideFraction is how much of a block's box must lie inside a pale
	// rectangle for the block to belong to that box.
	memberInsideFraction = 0.90
	// titleSizeFactor is the size advantage a title line must have over the
	// other members of its box.
	titleSizeFactor = 1.04
	// bodySizeCeiling caps a title at 1.2x the document body size so
	// slide-size display text cannot become an aside title.
	bodySizeCeiling = 1.2
	// maxTitleRunes bounds a title line.
	maxTitleRunes = 120
	// noteInset is the minimum left inset of an unfilled note.
	noteInset = 6.0
	// noteInsetTolerance is how closely following note lines must align.
	noteInsetTolerance = 2.0
	// noteGapFactor bounds the vertical gap between note lines as a multiple
	// of the page's line pitch.
	noteGapFactor = 1.5
)

// entity is one aside candidate: a pale filled box or an inset note run.
type entity struct {
	isNote   bool
	page     int
	firstIdx int
	lastIdx  int
	members  []int // original block indexes, in reading order
	rect     idm.Rect
	label    string // note label, e.g. "NOTE"

	// Box classification and continuation fragment fields.
	titleOK        bool
	bodyLike       bool
	acceptedBox    bool
	isContinuation bool
	parent         *entity
	sameParent     bool

	// Assigned metadata.
	id        string
	kind      string
	title     string
	continued bool
	hasTitle  bool
}

// Mark attaches aside metadata to the blocks belonging to each boxed or inset
// aside. Boxes are the pale filled rectangles reported by layout.PaleBoxes;
// inset notes are unfilled runs opened by NOTE/TIP/WARNING/CAUTION/IMPORTANT.
func Mark(doc idm.Document) idm.Document {
	if len(doc.Blocks) == 0 {
		return doc
	}

	body := figures.BodyFontSize(doc.Blocks)
	columnWidth := docColumnWidth(doc.Blocks, body)

	pale := layout.PaleBoxes(doc)

	// Build one entity for every pale rectangle, including ones too small to
	// be a box, so "nearest preceding pale box" sees the real neighbour.
	var paleOrder []*entity
	for _, page := range sortedPages(pale) {
		for _, rect := range pale[page] {
			members := boxMembers(doc.Blocks, page, rect)
			ent := &entity{page: page, members: members, rect: rect, firstIdx: -1, lastIdx: -1}
			if len(members) > 0 {
				ent.firstIdx = members[0]
				ent.lastIdx = members[len(members)-1]
			}
			paleOrder = append(paleOrder, ent)
		}
	}
	sort.SliceStable(paleOrder, func(i, j int) bool {
		a, b := paleOrder[i], paleOrder[j]
		if a.page != b.page {
			return a.page < b.page
		}
		if a.rect.Y1 != b.rect.Y1 {
			return a.rect.Y1 > b.rect.Y1
		}
		return a.rect.X0 < b.rect.X0
	})

	// Any block inside a pale rectangle belongs to the box layer, not the
	// unfilled note layer.
	paleMember := make(map[int]bool)
	var entities []*entity
	candidate := make(map[*entity]bool)
	for _, ent := range paleOrder {
		for _, idx := range ent.members {
			paleMember[idx] = true
		}
		if len(ent.members) >= 2 {
			entities = append(entities, ent)
			candidate[ent] = true
		}
	}

	// Classify each candidate box as a titled box, a body-like continuation
	// candidate, or rejected.
	for _, ent := range entities {
		blocks := doc.Blocks
		members := ent.members
		first := blocks[members[0]]

		if membersContainKind(members, blocks, idm.KindFigure) {
			continue
		}
		if allMonoOrBullets(members, blocks) {
			continue
		}

		summaryBox := strings.HasPrefix(strings.TrimSpace(first.Text), "This chapter covers")
		if !summaryBox && columnWidth > 0 && ent.rect.Width() < boxMinColumnFraction*columnWidth {
			continue
		}

		titleOK := isBoxTitle(first, members, blocks, body)
		bodyLike := !titleOK && looksLikeContinuation(first, blocks, members)
		if membersContainKind(members, blocks, idm.KindTable) && !titleOK {
			continue
		}
		if titleOK {
			ent.titleOK = true
			ent.hasTitle = true
			title := strings.TrimSpace(first.Text)
			ent.title = title
			switch {
			case exerciseTitle.MatchString(title):
				ent.kind = "exercise"
			case summaryBox || title == "This chapter covers":
				ent.kind = "summary"
			default:
				ent.kind = "sidebar"
			}
			ent.acceptedBox = true
			continue
		}
		if bodyLike {
			ent.bodyLike = true
		}
	}

	// A box is a continuation fragment when the nearest preceding pale box is
	// an accepted aside box that reaches the bottom of the immediately
	// preceding page, the fragment is on the next page with a similar width,
	// and its first line is body-like. It keeps the parent's ID only when no
	// non-furniture block sits between them in reading order; otherwise it is
	// an untitled Continued fragment with a new ID. Other untitled boxes are
	// rejected.
	var prevPale *entity
	for _, ent := range paleOrder {
		if candidate[ent] && ent.bodyLike && !ent.titleOK {
			if prevPale != nil && prevPale.acceptedBox &&
				prevPale.page+1 == ent.page &&
				similarBoxWidth(prevPale.rect, ent.rect) &&
				endsAtPageBottom(prevPale, doc.Pages) {
				ent.acceptedBox = true
				ent.isContinuation = true
				ent.parent = prevPale
				if isConsecutiveAfter(prevPale, ent, doc.Blocks) {
					ent.sameParent = true
				}
			}
		}
		prevPale = ent
	}

	// Unfilled inset notes.
	consumed := make(map[int]bool)
	marginCache := make(map[int]float64)
	pitchCache := make(map[int]float64)
	for i := 0; i < len(doc.Blocks); i++ {
		if consumed[i] || paleMember[i] {
			continue
		}
		b := doc.Blocks[i]
		if b.Kind != idm.KindParagraph || b.Mono || strings.TrimSpace(b.Text) == "" {
			continue
		}
		m := noteLabel.FindStringSubmatch(b.Text)
		if m == nil || !withinBody(b.FontSize, body) {
			continue
		}
		margin, ok := marginCache[b.Page]
		if !ok {
			margin, ok = pageBodyLeftMargin(doc.Blocks, b.Page, body)
			marginCache[b.Page] = margin
		}
		if !ok || b.BBox.X0-margin < noteInset {
			continue
		}
		pitch, ok := pitchCache[b.Page]
		if !ok {
			pitch = pageLinePitch(doc.Blocks, b.Page, body)
			pitchCache[b.Page] = pitch
		}
		if pitch <= 0 {
			pitch = 1.2 * b.FontSize
		}
		ent := &entity{
			isNote:   true,
			page:     b.Page,
			firstIdx: i,
			lastIdx:  i,
			members:  []int{i},
			label:    m[1],
		}
		prev := b
		for j := i + 1; j < len(doc.Blocks); j++ {
			if consumed[j] {
				break
			}
			n := doc.Blocks[j]
			if n.Page != b.Page {
				break
			}
			if n.Kind.IsFurniture() {
				continue
			}
			if n.Kind != idm.KindParagraph || n.Mono || strings.TrimSpace(n.Text) == "" {
				break
			}
			if paleMember[j] || noteLabel.MatchString(n.Text) || captionLine.MatchString(n.Text) {
				break
			}
			if math.Abs(n.BBox.X0-b.BBox.X0) > noteInsetTolerance {
				break
			}
			if math.Abs(n.FontSize-prev.FontSize) > 0.15*math.Max(n.FontSize, prev.FontSize) {
				break
			}
			baseline := prev.BBox.Y0 - n.BBox.Y0
			if baseline <= 0 || baseline > noteGapFactor*pitch {
				break
			}
			ent.members = append(ent.members, j)
			ent.lastIdx = j
			prev = n
		}
		ent.isNote = true
		for _, idx := range ent.members {
			consumed[idx] = true
		}
		entities = append(entities, ent)
	}

	// Assign IDs in document order. A continuation fragment that is the next
	// non-furniture block after its parent's last member reuses the parent ID;
	// otherwise it opens a new untitled aside marked Continued.
	sort.SliceStable(entities, func(i, j int) bool {
		return entities[i].firstIdx < entities[j].firstIdx
	})
	nextID := 1
	accepted := make([]*entity, 0, len(entities))
	for _, ent := range entities {
		if ent.isNote {
			ent.id = fmt.Sprintf("aside-%d", nextID)
			nextID++
			ent.kind = "note"
			ent.title = ent.label
			ent.hasTitle = true
			accepted = append(accepted, ent)
			continue
		}
		if !ent.acceptedBox {
			continue
		}
		if ent.isContinuation {
			if ent.sameParent && ent.parent != nil {
				parent := ent.parent
				ent.id = parent.id
				ent.kind = parent.kind
				ent.title = parent.title
				ent.continued = parent.continued
				ent.hasTitle = parent.hasTitle
			} else {
				ent.id = fmt.Sprintf("aside-%d", nextID)
				nextID++
				ent.continued = true
				ent.kind = "sidebar"
				ent.title = ""
				ent.hasTitle = false
			}
			accepted = append(accepted, ent)
			continue
		}
		ent.id = fmt.Sprintf("aside-%d", nextID)
		nextID++
		accepted = append(accepted, ent)
	}

	// Apply metadata, splitting note first blocks into title and body.
	noteStart := make(map[int]*entity)
	noteMember := make(map[int]*entity)
	for _, ent := range accepted {
		if !ent.isNote {
			continue
		}
		noteStart[ent.firstIdx] = ent
		for _, idx := range ent.members {
			noteMember[idx] = ent
		}
	}
	boxMemberEnt := make(map[int]*entity)
	for _, ent := range accepted {
		if ent.isNote {
			continue
		}
		for _, idx := range ent.members {
			boxMemberEnt[idx] = ent
		}
	}

	out := make([]idm.Block, 0, len(doc.Blocks)+len(noteStart))
	for i, b := range doc.Blocks {
		if ent, ok := noteStart[i]; ok {
			title, bodyBlock := splitNoteBlock(b, ent.label)
			title.Aside = &idm.Aside{ID: ent.id, Kind: ent.kind, Title: ent.title, Role: "title"}
			bodyBlock.Aside = &idm.Aside{ID: ent.id, Kind: ent.kind, Title: ent.title, Role: "body"}
			out = append(out, title, bodyBlock)
			continue
		}
		if ent, ok := noteMember[i]; ok {
			b.Aside = &idm.Aside{ID: ent.id, Kind: ent.kind, Title: ent.title, Role: "body"}
			out = append(out, b)
			continue
		}
		if ent, ok := boxMemberEnt[i]; ok {
			role := "body"
			if ent.hasTitle && !ent.isContinuation && i == ent.firstIdx {
				role = "title"
			}
			b.Aside = &idm.Aside{
				ID: ent.id, Kind: ent.kind, Title: ent.title,
				Role: role, Continued: ent.continued,
			}
			out = append(out, b)
			continue
		}
		out = append(out, b)
	}
	return doc.WithBlocks(out)
}

func sortedPages(boxes map[int][]idm.Rect) []int {
	pages := make([]int, 0, len(boxes))
	for p := range boxes {
		pages = append(pages, p)
	}
	sort.Ints(pages)
	return pages
}

func sortedBoxPages(boxes map[int][]*entity) []int {
	pages := make([]int, 0, len(boxes))
	for p := range boxes {
		pages = append(pages, p)
	}
	sort.Ints(pages)
	return pages
}

// boxMembers returns the indexes of non-furniture blocks on page that lie at
// least 90% inside rect, in document order.
func boxMembers(blocks []idm.Block, page int, rect idm.Rect) []int {
	var out []int
	for i, b := range blocks {
		if b.Page != page || b.Kind.IsFurniture() {
			continue
		}
		if insideFraction(b.BBox, rect) >= memberInsideFraction {
			out = append(out, i)
		}
	}
	return out
}

func insideFraction(b, r idm.Rect) float64 {
	if !b.Valid() {
		return 0
	}
	area := b.Area()
	x0 := math.Max(b.X0, r.X0)
	y0 := math.Max(b.Y0, r.Y0)
	x1 := math.Min(b.X1, r.X1)
	y1 := math.Min(b.Y1, r.Y1)
	if x1 <= x0 || y1 <= y0 {
		return 0
	}
	if area <= 0 {
		cx := (b.X0 + b.X1) / 2
		cy := (b.Y0 + b.Y1) / 2
		if cx >= r.X0 && cx <= r.X1 && cy >= r.Y0 && cy <= r.Y1 {
			return 1
		}
		return 0
	}
	return (x1 - x0) * (y1 - y0) / area
}

func membersContainKind(members []int, blocks []idm.Block, kind idm.Kind) bool {
	for _, idx := range members {
		if blocks[idx].Kind == kind {
			return true
		}
	}
	return false
}

func allMonoOrBullets(members []int, blocks []idm.Block) bool {
	for _, idx := range members {
		b := blocks[idx]
		if !b.Mono && !isBulletBlock(b) {
			return false
		}
	}
	return true
}

func isBulletBlock(b idm.Block) bool {
	t := strings.TrimSpace(b.Text)
	if t == "" {
		return false
	}
	r, _ := utf8.DecodeRuneInString(t)
	switch r {
	case '•', '·', '▪', '◦', '‣', '∙', '●', '○', '■', '\uf0a1', '\uf0b7', '\uf0d8', '\uf0a7':
		return true
	}
	return false
}

// looksLikeContinuation reports whether the first member of a box reads as
// body prose continuing a box from an earlier page: it is non-mono prose with
// no size advantage over the box's own body lines.
func looksLikeContinuation(first idm.Block, blocks []idm.Block, members []int) bool {
	if first.Mono || first.FontSize <= 0 || strings.TrimSpace(first.Text) == "" {
		return false
	}
	if first.Kind == idm.KindTable || first.Kind == idm.KindFigure ||
		first.Kind == idm.KindCode || first.Kind == idm.KindEquation {
		return false
	}
	var others []float64
	for _, idx := range members[1:] {
		m := blocks[idx]
		if m.Mono || m.FontSize <= 0 || m.Kind == idm.KindFigure || m.Kind == idm.KindTable {
			continue
		}
		others = append(others, m.FontSize)
	}
	if len(others) == 0 {
		return false
	}
	return first.FontSize < titleSizeFactor*medianFloat(others)
}

func similarBoxWidth(a, b idm.Rect) bool {
	diff := math.Abs(a.Width() - b.Width())
	return diff <= math.Max(6, 0.05*math.Max(a.Width(), b.Width()))
}

// isBoxTitle reports whether first is the title line of a box. The title must
// be short, non-mono, set noticeably larger than the box's other members, and
// no larger than 1.2x the document body size.
func isBoxTitle(first idm.Block, members []int, blocks []idm.Block, body float64) bool {
	if first.Mono || first.FontSize <= 0 {
		return false
	}
	if first.Kind == idm.KindTable || first.Kind == idm.KindFigure ||
		first.Kind == idm.KindCode || first.Kind == idm.KindEquation {
		return false
	}
	if strings.TrimSpace(first.Text) == "" || utf8.RuneCountInString(first.Text) > maxTitleRunes {
		return false
	}
	var others []float64
	for _, idx := range members[1:] {
		if fs := blocks[idx].FontSize; fs > 0 {
			others = append(others, fs)
		}
	}
	if len(others) == 0 {
		return false
	}
	if first.FontSize < titleSizeFactor*medianFloat(others) {
		return false
	}
	// The chapter-opener summary label, and only the exact label, is a
	// recognized aside title even though its display size sits right at the
	// body-size cap boundary.
	summaryLabel := strings.TrimSpace(first.Text) == "This chapter covers"
	if body > 0 && first.FontSize > bodySizeCeiling*body && !summaryLabel {
		return false
	}
	return true
}

// endsAtPageBottom reports whether a box reaches the bottom band of its page,
// which is what lets a fragment continue on the next page.
func endsAtPageBottom(ent *entity, pages []idm.Page) bool {
	if ent.page < 1 || ent.page > len(pages) {
		return false
	}
	h := pages[ent.page-1].Height
	if h <= 0 {
		return false
	}
	return ent.rect.Y0 <= 0.25*h
}

// isConsecutiveAfter reports whether child's first block is the next
// non-furniture block in reading order after parent's last member.
func isConsecutiveAfter(parent, child *entity, blocks []idm.Block) bool {
	idx := parent.lastIdx + 1
	for idx < len(blocks) && blocks[idx].Kind.IsFurniture() {
		idx++
	}
	return idx == child.firstIdx
}

// docColumnWidth estimates the document's prose column width from the 10th and
// 90th percentiles of body-size line edges.
func docColumnWidth(blocks []idm.Block, body float64) float64 {
	if body <= 0 {
		return 0
	}
	var x0s, x1s []float64
	for _, b := range blocks {
		if b.Kind.IsFurniture() || b.Mono || b.FontSize <= 0 || strings.TrimSpace(b.Text) == "" {
			continue
		}
		if math.Abs(b.FontSize-body) > 0.15*body {
			continue
		}
		if b.Kind == idm.KindFigure || b.Kind == idm.KindCode || b.Kind == idm.KindTable || b.Kind == idm.KindEquation {
			continue
		}
		x0s = append(x0s, b.BBox.X0)
		x1s = append(x1s, b.BBox.X1)
	}
	if len(x0s) == 0 {
		return 0
	}
	return percentile(x1s, 0.90) - percentile(x0s, 0.10)
}

func percentile(values []float64, p float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	k := float64(len(sorted)-1) * p
	lo := int(math.Floor(k))
	hi := int(math.Ceil(k))
	if lo == hi {
		return sorted[lo]
	}
	frac := k - float64(lo)
	return sorted[lo]*(1-frac) + sorted[hi]*frac
}

// pageBodyLeftMargin estimates the page's body-left margin as the modal left
// edge of full-width body-size prose lines.
func pageBodyLeftMargin(blocks []idm.Block, page int, body float64) (float64, bool) {
	type line struct {
		x0, width float64
	}
	// Exclude lines aligned with a note label: those are inset note lines,
	// not the page's flush-left prose column.
	var noteX0s []float64
	for _, b := range blocks {
		if b.Page != page || b.Kind != idm.KindParagraph || b.Mono || strings.TrimSpace(b.Text) == "" {
			continue
		}
		if body > 0 && !withinBody(b.FontSize, body) {
			continue
		}
		if noteLabel.MatchString(b.Text) {
			noteX0s = append(noteX0s, b.BBox.X0)
		}
	}
	alignedWithNote := func(x float64) bool {
		for _, x0 := range noteX0s {
			if math.Abs(x-x0) <= noteInsetTolerance {
				return true
			}
		}
		return false
	}
	var lines []line
	maxWidth := 0.0
	for _, b := range blocks {
		if b.Page != page || b.Kind.IsFurniture() || b.Mono {
			continue
		}
		if b.Kind != idm.KindParagraph || strings.TrimSpace(b.Text) == "" {
			continue
		}
		if body > 0 && !withinBody(b.FontSize, body) {
			continue
		}
		if alignedWithNote(b.BBox.X0) {
			continue
		}
		w := b.BBox.Width()
		if w <= 0 {
			continue
		}
		lines = append(lines, line{b.BBox.X0, w})
		if w > maxWidth {
			maxWidth = w
		}
	}
	if len(lines) == 0 || maxWidth <= 0 {
		return 0, false
	}
	// Full-width lines are those within 8% of the widest prose line on the
	// page; inset box/note lines are narrower.
	var xs []float64
	for _, l := range lines {
		if l.width >= 0.92*maxWidth {
			xs = append(xs, l.x0)
		}
	}
	if len(xs) == 0 {
		return 0, false
	}
	sort.Float64s(xs)
	// Cluster edges within 2.5 pt and keep the largest; ties go to the
	// leftmost (body) edge.
	bestStart, bestEnd := 0, 0
	start := 0
	for i := 1; i <= len(xs); i++ {
		if i == len(xs) || xs[i]-xs[i-1] > 2.5 {
			if i-start > bestEnd-bestStart {
				bestStart, bestEnd = start, i
			}
			start = i
		}
	}
	selected := xs[bestStart:bestEnd]
	// Median of the selected cluster.
	mid := len(selected) / 2
	if len(selected)%2 == 1 {
		return selected[mid], true
	}
	return (selected[mid-1] + selected[mid]) / 2, true
}

// pageLinePitch returns the page's typical positive line-to-line pitch.
func pageLinePitch(blocks []idm.Block, page int, body float64) float64 {
	var deltas []float64
	var prev *idm.Block
	// Blocks are in reading order; look at consecutive prose blocks on the
	// page. Multi-column jumps are filtered by the 3x size bound.
	for i := range blocks {
		b := &blocks[i]
		if b.Page != page || b.Kind.IsFurniture() || b.Mono {
			continue
		}
		if b.Kind != idm.KindParagraph || strings.TrimSpace(b.Text) == "" {
			continue
		}
		if body > 0 && !withinBody(b.FontSize, body) {
			continue
		}
		if prev != nil {
			d := prev.BBox.Y0 - b.BBox.Y0
			size := math.Max(prev.FontSize, b.FontSize)
			if size <= 0 {
				size = body
			}
			if d > 0 && size > 0 && d <= 3*size {
				deltas = append(deltas, d)
			}
		}
		prev = b
	}
	if len(deltas) == 0 {
		return 0
	}
	return medianFloat(deltas)
}

func withinBody(size, body float64) bool {
	if body <= 0 {
		return true
	}
	if size <= 0 {
		return false
	}
	return math.Abs(size-body) <= 0.15*body
}

func medianFloat(values []float64) float64 {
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

// splitNoteBlock splits the label line of an unfilled note into its title
// block ("NOTE") and body block (the rest of the line), slicing spans and
// words at the split.
func splitNoteBlock(b idm.Block, label string) (title, body idm.Block) {
	text := b.Text
	titleEndByte := len(label)
	rest := strings.TrimLeftFunc(text[titleEndByte:], unicode.IsSpace)
	bodyStartByte := len(text) - len(rest)
	titleEndRune := utf8.RuneCountInString(text[:titleEndByte])
	bodyStartRune := utf8.RuneCountInString(text[:bodyStartByte])
	totalRunes := utf8.RuneCountInString(text)

	titleSpans, bodySpans, spansOK := sliceNoteSpans(b.Spans, text, titleEndRune, bodyStartRune)
	if !spansOK {
		titleSpans, bodySpans = nil, nil
	}
	titleWords, bodyWords, wordsOK := sliceNoteWords(b.Words, text, titleEndRune, bodyStartRune)

	title = b
	title.Kind = idm.KindParagraph
	title.Text = label
	title.Spans = titleSpans
	title.Words = titleWords
	if wordsOK && len(titleWords) > 0 {
		title.BBox = unionWordBoxes(titleWords)
	} else {
		title.BBox = proportionalSplitBox(b.BBox, 0, titleEndRune, totalRunes)
	}

	body = b
	body.Kind = idm.KindParagraph
	body.Text = rest
	body.Spans = bodySpans
	body.Words = bodyWords
	if wordsOK && len(bodyWords) > 0 {
		body.BBox = unionWordBoxes(bodyWords)
	} else {
		body.BBox = proportionalSplitBox(b.BBox, bodyStartRune, totalRunes, totalRunes)
	}
	return title, body
}

// sliceNoteSpans cuts the span list at the title/body rune offsets. Both
// returned span lists concatenate exactly to their text, or spansOK is false.
func sliceNoteSpans(spans []idm.Span, text string, titleEnd, bodyStart int) (title, body []idm.Span, ok bool) {
	if len(spans) == 0 {
		return nil, nil, true
	}
	if spansText(spans) != text {
		return nil, nil, false
	}
	title = cutSpans(spans, 0, titleEnd)
	body = cutSpans(spans, bodyStart, utf8.RuneCountInString(text))
	runes := []rune(text)
	if spansText(title) != string(runes[:titleEnd]) {
		return nil, nil, false
	}
	if spansText(body) != string(runes[bodyStart:]) {
		return nil, nil, false
	}
	return title, body, true
}

func cutSpans(spans []idm.Span, start, end int) []idm.Span {
	if start >= end {
		return nil
	}
	var out []idm.Span
	pos := 0
	for _, s := range spans {
		runes := []rune(s.Text)
		n := len(runes)
		lo := pos
		hi := pos + n
		pos = hi
		if hi <= start || lo >= end {
			continue
		}
		from := 0
		if start > lo {
			from = start - lo
		}
		to := n
		if end < hi {
			to = end - lo
		}
		if from >= to {
			continue
		}
		ns := s
		ns.Text = string(runes[from:to])
		out = append(out, ns)
	}
	return out
}

func spansText(spans []idm.Span) string {
	var b strings.Builder
	for _, s := range spans {
		b.WriteString(s.Text)
	}
	return b.String()
}

type mappedWord struct {
	word  idm.Word
	start int // rune offset in text
	end   int
}

// sliceNoteWords divides words into title and body groups by character offset.
func sliceNoteWords(words []idm.Word, text string, titleEnd, bodyStart int) (title, body []idm.Word, ok bool) {
	if len(words) == 0 {
		return nil, nil, true
	}
	runes := []rune(text)
	var mapped []mappedWord
	cursor := 0
	for _, w := range words {
		if w.Text == "" {
			continue
		}
		// Find the word's occurrence at or after the cursor in rune space.
		idx := -1
		for p := cursor; p+utf8.RuneCountInString(w.Text) <= len(runes); p++ {
			if string(runes[p:p+utf8.RuneCountInString(w.Text)]) == w.Text {
				idx = p
				break
			}
		}
		if idx < 0 {
			return nil, nil, false
		}
		end := idx + utf8.RuneCountInString(w.Text)
		mapped = append(mapped, mappedWord{word: w, start: idx, end: end})
		cursor = end
	}
	splitWord := func(mw mappedWord, at int) (idm.Word, idm.Word) {
		runes := []rune(mw.word.Text)
		cut := at - mw.start
		if cut <= 0 {
			return idm.Word{}, mw.word
		}
		if cut >= len(runes) {
			return mw.word, idm.Word{}
		}
		left := mw.word
		left.Text = string(runes[:cut])
		right := mw.word
		right.Text = string(runes[cut:])
		w := mw.word.Box.Width()
		total := len(runes)
		left.Box = idm.Rect{X0: mw.word.Box.X0, Y0: mw.word.Box.Y0, X1: mw.word.Box.X0 + w*float64(cut)/float64(total), Y1: mw.word.Box.Y1}
		right.Box = idm.Rect{X0: left.Box.X1, Y0: mw.word.Box.Y0, X1: mw.word.Box.X1, Y1: mw.word.Box.Y1}
		return left, right
	}
	for _, mw := range mapped {
		// Title side.
		if mw.start < titleEnd {
			if mw.end <= titleEnd {
				title = append(title, mw.word)
			} else {
				l, _ := splitWord(mw, titleEnd)
				if l.Text != "" {
					title = append(title, l)
				}
			}
		}
		// Body side.
		if mw.end > bodyStart {
			if mw.start >= bodyStart {
				body = append(body, mw.word)
			} else {
				_, r := splitWord(mw, bodyStart)
				if r.Text != "" {
					body = append(body, r)
				}
			}
		}
	}
	return title, body, true
}

func unionWordBoxes(words []idm.Word) idm.Rect {
	r := words[0].Box
	for _, w := range words[1:] {
		r = idm.Rect{
			X0: math.Min(r.X0, w.Box.X0),
			Y0: math.Min(r.Y0, w.Box.Y0),
			X1: math.Max(r.X1, w.Box.X1),
			Y1: math.Max(r.Y1, w.Box.Y1),
		}
	}
	return r
}

func proportionalSplitBox(box idm.Rect, from, to, total int) idm.Rect {
	if total <= 0 || box.Width() <= 0 {
		return box
	}
	w := box.Width()
	x0 := box.X0 + w*float64(from)/float64(total)
	x1 := box.X0 + w*float64(to)/float64(total)
	return idm.Rect{X0: x0, Y0: box.Y0, X1: x1, Y1: box.Y1}
}
