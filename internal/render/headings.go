package render

import (
	"math"
	"regexp"
	"strings"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

// pureSectionNumber matches a paragraph that holds only a section number, such
// as "2", "2.2" or "3.6.1.". Split headings keep the number and title in
// separate blocks, and the number alone is not a title.
var pureSectionNumber = regexp.MustCompile(`^\d+(\.\d+)*\.?$`)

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
func ApplyOutlineHeadings(paras []Paragraph, outline []idm.OutlineEntry) []Paragraph {
	if len(paras) == 0 || len(outline) == 0 {
		return paras
	}

	items := make([]workItem, len(paras))
	for i, p := range paras {
		items[i] = workItem{p: p}
	}

	for _, entry := range outline {
		if entry.Page <= 0 {
			continue
		}

		index := findOutlineMatch(items, entry)
		if index < 0 {
			continue
		}

		items[index].matched = true
		items[index].p.Kind = idm.KindHeading
		items[index].p.Level = clampLevel(entry.Level)

		if sibling := findSplitSibling(items, index, entry); sibling >= 0 {
			items = joinSplitHeading(items, index, sibling)
		}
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
		if p.Page != entry.Page || !matchableKind(p.Kind) {
			continue
		}
		if !idm.TitleMatches(p.Text, entry.Title) {
			continue
		}
		if entry.Y <= 0 || idm.InHeadingWindow(entry, p.Box.Y1) {
			return i
		}
	}
	return -1
}

// matchableKind reports whether a paragraph may be reclassified from the
// outline. Code, figures, tables and footnotes are deliberately excluded.
func matchableKind(kind idm.Kind) bool {
	return kind == idm.KindParagraph || kind == idm.KindHeading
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
		if items[j].matched || !matchableKind(items[j].p.Kind) {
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
	return pureSectionNumber.MatchString(text)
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

	merged := a
	merged.Kind = matched.Kind
	merged.Level = matched.Level
	merged.Text = strings.TrimSpace(a.Text) + " " + strings.TrimSpace(b.Text)
	merged.Spans = joinOutlineSpans(a, b, merged.Text)
	merged.Box = idm.Rect{
		X0: math.Min(a.Box.X0, b.Box.X0),
		Y0: math.Min(a.Box.Y0, b.Box.Y0),
		X1: math.Max(a.Box.X1, b.Box.X1),
		Y1: math.Max(a.Box.Y1, b.Box.Y1),
	}
	if b.FontSize > merged.FontSize {
		merged.FontSize = b.FontSize
	}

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
