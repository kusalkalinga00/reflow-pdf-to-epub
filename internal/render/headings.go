package render

import (
	"math"
	"strings"
	"unicode"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

// outlineDemotionPercent is the percentage of positioned outline entries that
// must match before the outline is trusted to override font-size headings.
const outlineDemotionPercent = 60

// workItem tracks the fate of one paragraph while the outline is applied.
// Items are marked removed rather than deleted so indexes stay stable.
type workItem struct {
	p       Paragraph
	matched bool
	removed bool
}

// ApplyOutlineHeadings uses the PDF's outline as the authoritative heading
// structure: a paragraph matching an outline entry becomes a heading at that
// entry's level, and split number + title headings are joined back together.
//
// The outline is only trusted when most of its positioned entries actually
// matched text; otherwise small font-size headings are left alone.
func ApplyOutlineHeadings(paras []Paragraph, outline []idm.OutlineEntry) []Paragraph {
	if len(paras) == 0 || len(outline) == 0 {
		return paras
	}

	items := make([]workItem, len(paras))
	for i, p := range paras {
		items[i] = workItem{p: p}
	}
	// Use the same body size grouping used, before any joins change the
	// character weighting.
	body := inkBodySize(paras)

	positioned, matched := 0, 0
	for _, entry := range outline {
		if entry.Page <= 0 {
			continue
		}
		positioned++

		index := findOutlineMatch(items, entry)
		if index < 0 && entry.Y > 0 {
			if merged := findMergedHeading(items, entry); merged >= 0 {
				items = splitMergedHeading(items, merged, entry)
				matched++
				continue
			}
		}
		if index < 0 {
			continue
		}
		matched++

		items[index].matched = true
		items[index].p.Kind = idm.KindHeading
		items[index].p.ListItem = nil
		items[index].p.Level = clampLevel(entry.Level)

		if sibling := findSplitSibling(items, index, entry); sibling >= 0 {
			items = joinSplitHeading(items, index, sibling)
		}
	}

	if positioned > 0 && matched*100 >= outlineDemotionPercent*positioned && body > 0 {
		demoteUnmatchedHeadings(items, outline)
	}

	out := make([]Paragraph, 0, len(items))
	for _, item := range items {
		if !item.removed {
			out = append(out, item.p)
		}
	}
	return out
}

// findOutlineMatch returns the first unmatched paragraph the entry describes.
// A positioned entry must fall inside its heading window; an entry without a
// position simply takes the first matching paragraph on the page.
func findOutlineMatch(items []workItem, entry idm.OutlineEntry) int {
	for i := range items {
		item := &items[i]
		if item.removed || item.matched {
			continue
		}
		p := item.p
		if p.Page != entry.Page || (!matchableKind(p) && !bulletItemHeadingCandidate(p)) {
			continue
		}
		if !outlineTitleMatches(p, entry.Title) {
			continue
		}
		if entry.Y > 0 && !headingAtEntry(p, entry) {
			continue
		}
		return i
	}
	return -1
}

// headingAtEntry reports whether paragraph p can be the printed heading the
// outline entry points at. A single-line heading matches when its top edge is
// inside the entry's heading window. A heading wrapped over several lines is
// one paragraph whose box spans all its line tops; the destination may point
// at any of those lines, so the entry's window matches when its position
// falls inside the paragraph's vertical extent. Only an already-classified
// heading takes the wrapped fallback: a body paragraph whose text happens to
// match an outline title must stay body text.
func headingAtEntry(p Paragraph, entry idm.OutlineEntry) bool {
	if idm.InHeadingWindow(entry, p.Box.Y1) {
		return true
	}
	if p.Kind != idm.KindHeading {
		return false
	}
	if p.FontSize <= 0 || p.Box.Height() < 1.6*p.FontSize {
		return false
	}
	return entry.Y >= p.Box.Y0 && entry.Y <= p.Box.Y1
}

// findMergedHeading looks for a paragraph that begins with the entry's title
// because grouping merged the heading line into its first body paragraph. The
// paragraph can only be the heading when its top line sits in the entry's
// heading window.
func findMergedHeading(items []workItem, entry idm.OutlineEntry) int {
	for i := range items {
		item := &items[i]
		if item.removed || item.matched {
			continue
		}
		p := item.p
		if p.Page != entry.Page || !matchableKind(p) {
			continue
		}
		if !idm.InHeadingWindow(entry, p.Box.Y1) {
			continue
		}
		if _, _, ok := mergedHeadingPrefix(p.Text, entry.Title); !ok {
			continue
		}
		return i
	}
	return -1
}

// mergedHeadingPrefix recognises a paragraph whose title prefix is followed by
// body text rather than a sentence that happens to open with the title. The
// remainder must have at least two words and start like a new sentence or
// block (uppercase, digit, opening quote or bracket), so "Chapter one body."
// and "A.1.3 Installing PyTorch is a library." are not split.
func mergedHeadingPrefix(text, title string) (int, string, bool) {
	n := titlePrefixWords(text, title)
	if n == 0 {
		return 0, "", false
	}
	_, rest, _, _ := splitLeadingWords(text, n)
	if len(strings.Fields(rest)) < 2 || !startsNewBlock(rest) {
		return 0, "", false
	}
	return n, rest, true
}

// startsNewBlock reports whether text opens like the start of a sentence or
// block: an uppercase letter, a digit, or an opening quote or bracket.
func startsNewBlock(text string) bool {
	for _, r := range text {
		if unicode.IsUpper(r) || unicode.IsDigit(r) {
			return true
		}
		switch r {
		case '"', '\'', '`', '“', '‘', '«', '‹', '(', '[', '{',
			'（', '［', '｛', '「', '『', '〈', '《', '【', '〖':
			return true
		}
		return false
	}
	return false
}

// titlePrefixWords returns how many leading words of text form the entry's
// title under the same normalisation idm.TitleMatches uses, or zero when the
// text does not start with that title. The normalised title's word count is
// the prefix; a leading section number present on only one side is the one
// word allowance, because TitleMatches strips it either way.
func titlePrefixWords(text, title string) int {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return 0
	}
	titleWords := len(strings.Fields(idm.NormalizeTitle(title)))
	if titleWords == 0 {
		return 0
	}
	candidates := []int{titleWords}
	if idm.IsSectionNumber(fields[0]) {
		candidates = append(candidates, titleWords+1)
	}
	if cue := strings.Fields(idm.NormalizeTitle(title)); len(cue) > 1 && idm.IsSectionNumber(cue[0]) {
		candidates = append(candidates, titleWords-1)
	}
	for _, n := range candidates {
		if n <= 0 || n >= len(fields) {
			continue
		}
		if idm.TitleMatches(strings.Join(fields[:n], " "), title) {
			return n
		}
	}
	return 0
}

// splitMergedHeading turns the title prefix of a merged paragraph into a
// heading at the entry's level and leaves the rest as a paragraph below it.
// The top line of the old box belongs to the heading; the remainder keeps the
// rest of the box's height.
func splitMergedHeading(items []workItem, index int, entry idm.OutlineEntry) []workItem {
	p := items[index].p
	n := titlePrefixWords(p.Text, entry.Title)
	headText, restText, headEnd, restStart := splitLeadingWords(p.Text, n)
	headSpans, restSpans := splitParagraphSpans(p, headText, restText, headEnd, restStart)

	lineHeight := p.FontSize * 1.2
	heading := p
	heading.Kind = idm.KindHeading
	heading.Level = clampLevel(entry.Level)
	heading.Text = headText
	heading.Box = idm.Rect{
		X0: p.Box.X0, Y0: p.Box.Y1 - lineHeight,
		X1: p.Box.X1, Y1: p.Box.Y1,
	}
	heading.Spans = headSpans

	rest := p
	rest.Kind = idm.KindParagraph
	rest.Level = 0
	rest.Text = restText
	rest.Box = idm.Rect{
		X0: p.Box.X0, Y0: p.Box.Y0,
		X1: p.Box.X1, Y1: p.Box.Y1 - lineHeight,
	}
	rest.Spans = restSpans

	out := make([]workItem, 0, len(items)+1)
	out = append(out, items[:index]...)
	out = append(out,
		workItem{p: heading, matched: true},
		workItem{p: rest},
	)
	out = append(out, items[index+1:]...)
	return out
}

// splitLeadingWords splits text after its first n whitespace-separated words
// and returns the head, trimmed remainder and the byte offsets of the boundary
// in text. Offsets always fall on rune boundaries.
func splitLeadingWords(text string, n int) (head, rest string, headEnd, restStart int) {
	count := 0
	inWord := false
	headEnd, restStart = -1, -1
	for i, r := range text {
		space := unicode.IsSpace(r)
		if !space && !inWord {
			if count == n && restStart < 0 {
				restStart = i
			}
			count++
			inWord = true
		} else if space && inWord {
			inWord = false
			if count == n && headEnd < 0 {
				headEnd = i
			}
		}
	}
	if headEnd < 0 {
		headEnd = len(text)
	}
	if restStart < 0 {
		restStart = len(text)
	}
	return strings.TrimSpace(text[:headEnd]), strings.TrimSpace(text[restStart:]), headEnd, restStart
}

// splitParagraphSpans cuts the inline styling at the heading boundary. Spans
// that no longer concatenate to their paragraph text are dropped rather than
// describing the wrong text.
func splitParagraphSpans(p Paragraph, head, rest string, headEnd, restStart int) ([]idm.Span, []idm.Span) {
	if len(p.Spans) == 0 {
		return nil, nil
	}
	if spanText(p.Spans) != p.Text {
		return nil, nil
	}
	headSpans := sliceSpans(p.Spans, 0, headEnd)
	restSpans := sliceSpans(p.Spans, restStart, len(p.Text))
	if spanText(headSpans) != head || spanText(restSpans) != rest {
		return nil, nil
	}
	return headSpans, restSpans
}

// sliceSpans returns the runs covering the byte range [start, end) of the
// concatenated span text, splitting a run at either boundary when needed.
func sliceSpans(spans []idm.Span, start, end int) []idm.Span {
	if start < 0 || end < start {
		return nil
	}
	var out []idm.Span
	offset := 0
	for _, span := range spans {
		spanStart, spanEnd := offset, offset+len(span.Text)
		offset = spanEnd
		lo, hi := max(start, spanStart), min(end, spanEnd)
		if lo >= hi {
			continue
		}
		part := span
		part.Text = span.Text[lo-spanStart : hi-spanStart]
		out = append(out, part)
	}
	return out
}

// matchableKind reports whether a paragraph may be reclassified from the
// outline. Code, figures, tables, footnotes, equations and printed
// contents/index entries are deliberately excluded, as are title-role aside
// lines.
func matchableKind(p Paragraph) bool {
	if isTitleAside(p.Aside) || p.ListItem != nil {
		return false
	}
	switch p.Kind {
	case idm.KindParagraph, idm.KindHeading:
		return true
	}
	return false
}

// bulletItemHeadingCandidate reports whether a bulleted paragraph may be a
// real heading the outline names rather than a list item: grouping can see
// the bullet but not the outline, so ApplyOutlineHeadings restores the heading
// when the text after its marker matches an outline entry.
func bulletItemHeadingCandidate(p Paragraph) bool {
	return p.ListItem != nil && startsBullet(p.Text)
}

// outlineTitleMatches matches a paragraph against an outline title, comparing
// the text after a bullet marker for a heading candidate so "• Title" matches
// an outline entry "Title".
func outlineTitleMatches(p Paragraph, title string) bool {
	if idm.TitleMatches(p.Text, title) {
		return true
	}
	if bulletItemHeadingCandidate(p) {
		stripped, _ := stripBullet(p)
		return idm.TitleMatches(stripped, title)
	}
	return false
}

// findSplitSibling looks for a same-baseline neighbour that together with the
// matched paragraph forms one numbered heading.
func findSplitSibling(items []workItem, index int, entry idm.OutlineEntry) int {
	for _, direction := range []int{-1, 1} {
		j := index + direction
		for j >= 0 && j < len(items) && items[j].removed {
			j += direction
		}
		if j < 0 || j >= len(items) {
			continue
		}
		if items[j].matched || !matchableKind(items[j].p) {
			continue
		}
		if !sameBaseline(items[index].p, items[j].p) {
			continue
		}
		if !splitPieces(items[index].p, items[j].p, entry) {
			continue
		}
		return j
	}
	return -1
}

// sameBaseline reports whether two paragraphs are side by side on one text
// line. Their ink boxes overlap vertically even when one has a descender.
func sameBaseline(a, b Paragraph) bool {
	if a.Page != b.Page {
		return false
	}
	overlap := math.Min(a.Box.Y1, b.Box.Y1) - math.Max(a.Box.Y0, b.Box.Y0)
	minHeight := math.Min(a.Box.Y1-a.Box.Y0, b.Box.Y1-b.Box.Y0)
	if minHeight <= 0 {
		return math.Abs(a.Box.Y0-b.Box.Y0) <= 1 && math.Abs(a.Box.Y1-b.Box.Y1) <= 1
	}
	return overlap >= 0.5*minHeight
}

// splitPieces reports whether one paragraph is the section number and the
// other the title of the entry, in either order.
func splitPieces(matched, sibling Paragraph, entry idm.OutlineEntry) bool {
	matchedText := strings.TrimSpace(matched.Text)
	siblingText := strings.TrimSpace(sibling.Text)
	if isSectionNumber(matchedText) == isSectionNumber(siblingText) {
		return false
	}
	return idm.TitleMatches(matchedText+" "+siblingText, entry.Title) ||
		idm.TitleMatches(siblingText+" "+matchedText, entry.Title)
}

func isSectionNumber(text string) bool {
	return idm.IsSectionNumber(text)
}

// joinSplitHeading merges two adjacent paragraphs into one and removes the
// consumed piece. The merged paragraph keeps the matched entry's kind and
// level and takes a union box and spans that still concatenate to the text.
func joinSplitHeading(items []workItem, index, sibling int) []workItem {
	left, right := index, sibling
	if left > right {
		left, right = right, left
	}
	a, b := items[left].p, items[right].p
	matched := items[index].p

	// Order the text by role: the section number goes before its title even
	// when extraction emitted the title piece first.
	first, second := a, b
	if isSectionNumber(second.Text) && !isSectionNumber(first.Text) {
		first, second = second, first
	}

	merged := first
	merged.Kind = matched.Kind
	merged.Level = matched.Level
	merged.Text = strings.TrimSpace(first.Text) + " " + strings.TrimSpace(second.Text)
	merged.Spans = joinOutlineSpans(first, second, merged.Text)
	merged.Box = idm.Rect{
		X0: math.Min(a.Box.X0, b.Box.X0),
		Y0: math.Min(a.Box.Y0, b.Box.Y0),
		X1: math.Max(a.Box.X1, b.Box.X1),
		Y1: math.Max(a.Box.Y1, b.Box.Y1),
	}
	merged.FontSize = math.Max(a.FontSize, b.FontSize)
	merged.EmSize = mergedEmSize(first.EmSize, first.Text, second.EmSize, second.Text)

	items[left] = workItem{p: merged, matched: true}
	items[right] = workItem{p: items[right].p, removed: true}
	return items
}

// joinOutlineSpans joins the inline styling of the two split pieces with the
// single space inserted between them. Runs that do not concatenate to the
// joined text are dropped rather than describing the wrong text.
func joinOutlineSpans(left, right Paragraph, joined string) []idm.Span {
	if len(left.Spans) == 0 && len(right.Spans) == 0 {
		return nil
	}
	leftSpans := left.Spans
	if len(leftSpans) == 0 {
		leftSpans = []idm.Span{{Text: left.Text}}
	}
	rightSpans := right.Spans
	if len(rightSpans) == 0 {
		rightSpans = []idm.Span{{Text: right.Text}}
	}

	out := make([]idm.Span, 0, len(leftSpans)+len(rightSpans))
	out = append(out, leftSpans...)
	out[len(out)-1].Text += " "
	out = append(out, rightSpans...)
	if spanText(out) != joined {
		return nil
	}
	return out
}

func clampLevel(level int) int {
	switch {
	case level < 1:
		return 1
	case level > 6:
		return 6
	default:
		return level
	}
}

// demoteUnmatchedHeadings turns every heading the outline does not mention
// back into body text once the outline has proved it describes the document.
// Whatever its size, a heading absent from a trusted outline is display text
// or a callout rather than a section heading.
//
// The title page is the one exception: the outline's first entry usually
// points at the cover rather than the printed title, so the largest heading
// on pages 1-5 matching entry 0 keeps its h1 (a tie goes to the later page,
// the title after its half-title). Every other match is demoted.
func demoteUnmatchedHeadings(items []workItem, outline []idm.OutlineEntry) {
	keep := -1
	for i := range items {
		if items[i].removed || items[i].matched || items[i].p.Kind != idm.KindHeading {
			continue
		}
		p := items[i].p
		if !titlePageHeading(p, outline) {
			continue
		}
		if keep < 0 {
			keep = i
			continue
		}
		best := items[keep].p
		if p.FontSize > best.FontSize || (p.FontSize == best.FontSize && p.Page > best.Page) {
			keep = i
		}
	}

	for i := range items {
		if items[i].removed || items[i].matched || items[i].p.Kind != idm.KindHeading {
			continue
		}
		p := &items[i].p
		if i == keep {
			p.Level = 1
			continue
		}
		p.Kind = idm.KindParagraph
		p.Level = 0
	}
}

// titlePageHeading reports whether p is the printed title on pages 1-5 that
// matches the outline's first entry.
func titlePageHeading(p Paragraph, outline []idm.OutlineEntry) bool {
	if p.Page < 1 || p.Page > 5 || len(outline) == 0 {
		return false
	}
	return idm.TitleMatches(p.Text, outline[0].Title)
}
