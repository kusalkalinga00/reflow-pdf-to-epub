package render

import (
	"fmt"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

// itemBullets are the glyphs a producer sets as a bulleted list marker.
// Dashes, arrows, numbers and "·" are omitted: they are list markers too, but
// not bulleted items, and a plain middle dot is ordinary punctuation.
const itemBullets = "•●▪■◦"

// nestedBullets mark a nested list item under an open bullet item. They are
// not bullets on their own: a dash before anything else is ordinary prose.
const nestedBullets = "-–"

// listXTolerance is the small alignment slack, in points, allowed when
// comparing a line's left edge with a bullet margin.
const listXTolerance = 1.0

// startsBullet reports whether text opens with one of the bullet glyphs
// followed by a space. A glyph glued to a word ("•word") is not a marker.
func startsBullet(text string) bool {
	trimmed := strings.TrimLeftFunc(text, unicode.IsSpace)
	if trimmed == "" {
		return false
	}
	r, size := utf8.DecodeRuneInString(trimmed)
	if !strings.ContainsRune(itemBullets, r) {
		return false
	}
	if size >= len(trimmed) {
		return false
	}
	next, _ := utf8.DecodeRuneInString(trimmed[size:])
	return unicode.IsSpace(next)
}

// startsNestedMarker reports whether text opens with an en dash or hyphen and
// a space. A dash glued to a word or an em dash is ordinary prose.
func startsNestedMarker(text string) bool {
	trimmed := strings.TrimLeftFunc(text, unicode.IsSpace)
	if trimmed == "" {
		return false
	}
	r, size := utf8.DecodeRuneInString(trimmed)
	if !strings.ContainsRune(nestedBullets, r) || size >= len(trimmed) {
		return false
	}
	next, _ := utf8.DecodeRuneInString(trimmed[size:])
	return unicode.IsSpace(next)
}

// isListItemBlock reports whether block opens a bulleted list item.
//
// Boxed lists keep their existing rule: a body-role aside line with a bullet.
// Body text opens an item only when a paragraph block is non-monospace and
// starts with a bullet glyph followed by a space. Other kinds (headings,
// captions, footnotes, contents/index rows, code and furniture) stay as they
// are, and bullets in non-body aside roles stay prose.
func isListItemBlock(b idm.Block) bool {
	if b.Aside != nil {
		return b.Aside.Role == "body" && startsBullet(b.Text)
	}
	return b.Kind == idm.KindParagraph && !b.Mono && startsBullet(b.Text)
}

// isNestedItemBlock reports whether block can be a nested list item marker.
// Whether the dash really opens a Depth 1 item depends on the open list item
// before it, which grouping decides.
func isNestedItemBlock(b idm.Block) bool {
	if b.Kind != idm.KindParagraph || b.Mono {
		return false
	}
	if b.Aside != nil && b.Aside.Role != "body" {
		return false
	}
	return startsNestedMarker(b.Text)
}

// listContinues reports whether next is a wrapped continuation of prev's list
// item. TextX is learned from the first continuation line because the bullet
// line only carries the bullet margin; later lines must stay at that text
// margin. A line at the bullet margin itself (trailing prose) ends the list.
func listContinues(prev Paragraph, next idm.Block) bool {
	if prev.ListItem == nil {
		return false
	}
	if next.BBox.X0 <= prev.ListItem.BulletX+listXTolerance {
		return false
	}
	if prev.ListItem.TextX > 0 {
		size := next.FontSize
		if size <= 0 {
			size = prev.FontSize
		}
		return math.Abs(next.BBox.X0-prev.ListItem.TextX) <= 0.5*size
	}
	return true
}

// itemLinePitchFactor estimates a line pitch from an item's font size when
// no in-item gap and no usable page pitch exist. The trusted em size is used
// when known; llm gives a median pitch of about 1.31x the em size, while the
// synthetic fixtures use 1.2 line-height multiples.
const itemLinePitchFactor = 1.2

// listGapSlack is how far, in em sizes, a gap may exceed the expected pitch
// before it ends an item. It must stay above the swing from a line without
// descenders to a line with them, about 0.25 em.
const listGapSlack = 0.4

// fontSizesMatch reports whether two font sizes describe the same text role.
func fontSizesMatch(a, b float64) bool {
	if a <= 0 || b <= 0 {
		return false
	}
	return math.Abs(a-b) <= 0.15*math.Max(a, b)
}

// expectedItemPitch is the line pitch the list-exit guard compares a gap to:
// the smallest line gap already accepted inside the item, else the page pitch
// when the item's font size matches the page body size, else a fixed multiple
// of the item's font size. It never uses the candidate gap.
func expectedItemPitch(prev Paragraph, pagePitch, pageBodySize float64) float64 {
	itemSize := prev.tailEmSize
	if itemSize <= 0 {
		itemSize = prev.FontSize
	}
	if itemSize <= 0 {
		itemSize = prev.tailFontSize
	}
	if prev.minListGap > 0 {
		// Subscript ink can shrink a measured gap below any real line pitch.
		return math.Max(prev.minListGap, itemLinePitchFactor*itemSize)
	}
	if itemSize <= 0 {
		return 0
	}
	if pagePitch > 0 && fontSizesMatch(itemSize, pageBodySize) {
		return pagePitch
	}
	return itemLinePitchFactor * itemSize
}

// indentedProseAfterList reports whether next opens an ordinary prose
// paragraph after a list item instead of continuing the item.
//
// The item's last line must first close a sentence and stop well short of the
// column's right edge (a wrapped line would not stop there). Then the item
// ends either:
//
//   - when the gap to next is clearly larger than the item's expected pitch
//     (with slack larger than any descender difference), or
//   - when the item is still one line (its text margin is unknown), the gap is
//     normal, and next opens like a sentence on an indented line followed by a line returning
//     to the local left margin.
//
// Otherwise the line stays in the item. A wrapped item with a normal gap is
// never cut.
func indentedProseAfterList(prev Paragraph, next idm.Block, blocks []idm.Block, index int, pagePitch, pageBodySize float64) bool {
	if prev.ListItem == nil || !listContinues(prev, next) {
		return false
	}
	tail := paragraphTail(prev)
	size := next.FontSize
	if prev.tailFontSize > size {
		size = prev.tailFontSize
	}
	if size <= 0 {
		size = prev.FontSize
	}
	if size <= 0 {
		return false
	}
	gap := tail.Y0 - next.BBox.Y0
	if gap <= 0.5*size {
		// Same-baseline fragments are part of the line, not a new paragraph.
		return false
	}
	if !endsClosedParagraph(prev.tailText) {
		return false
	}
	width := prev.columnRight - prev.columnLeft
	if width <= 0 || prev.columnRight-tail.X1 <= math.Max(3*size, 0.15*width) {
		return false
	}
	expected := expectedItemPitch(prev, pagePitch, pageBodySize)
	if expected <= 0 {
		return false
	}
	em := math.Max(size, math.Max(prev.tailEmSize, next.EmSize))
	maxGap := expected + math.Max(1.0, listGapSlack*em)
	if gap > maxGap {
		return true
	}
	if prev.ListItem.TextX == 0 && startsNewBlock(strings.TrimSpace(next.Text)) {
		tol := math.Max(listXTolerance, 0.25*size)
		if next.BBox.X0 > prev.columnLeft+tol &&
			linesReturnToColumnLeft(blocks, index+1, next, prev.columnLeft, prev.ListItem.BulletX, size, maxGap) {
			return true
		}
	}
	return false
}

// linesReturnToColumnLeft looks for a following line of the same paragraph at
// the local column's left margin or the item's bullet margin, left of next's
// indented first line. A line beyond maxGap starts another paragraph, so it says
// nothing about next.
func linesReturnToColumnLeft(blocks []idm.Block, start int, next idm.Block, columnLeft, bulletX, size, maxGap float64) bool {
	tol := math.Max(listXTolerance, 0.25*size)
	above := next.BBox.Y0
	for k := start; k < len(blocks) && k < start+3; k++ {
		nb := blocks[k]
		if nb.Kind.IsFurniture() {
			continue
		}
		if nb.Page != next.Page || asideKey(nb.Aside) != asideKey(next.Aside) {
			return false
		}
		if nb.Kind != idm.KindParagraph || nb.Mono {
			return false
		}
		if strings.TrimSpace(nb.Text) == "" {
			continue
		}
		if startsBullet(nb.Text) || startsNestedMarker(nb.Text) {
			return false
		}
		if above-nb.BBox.Y0 > maxGap {
			return false
		}
		above = nb.BBox.Y0
		x0 := nb.BBox.X0
		if x0 < next.BBox.X0-tol && (x0 <= columnLeft+tol || x0 <= bulletX+tol) {
			return true
		}
		if math.Abs(x0-next.BBox.X0) <= 0.5*size {
			continue
		}
		return false
	}
	return false
}

// stripBullet removes the leading item marker and the spacing after it from
// a paragraph, adjusting spans so they still concatenate to the text. The
// marker becomes structure: it stays in Paragraph.Text for metrics but is
// dropped from the XHTML. A Depth 1 item drops its dash marker the same way.
func stripBullet(p Paragraph) (string, []idm.Span) {
	markers := itemBullets
	if p.ListItem != nil && p.ListItem.Depth > 0 {
		markers = nestedBullets
	}
	start := 0
	for start < len(p.Text) {
		r, size := utf8.DecodeRuneInString(p.Text[start:])
		if !unicode.IsSpace(r) {
			break
		}
		start += size
	}
	if start >= len(p.Text) {
		return p.Text, p.Spans
	}
	r, size := utf8.DecodeRuneInString(p.Text[start:])
	if !strings.ContainsRune(markers, r) {
		return p.Text, p.Spans
	}
	cut := start + size
	for cut < len(p.Text) {
		r, size := utf8.DecodeRuneInString(p.Text[cut:])
		if !unicode.IsSpace(r) {
			break
		}
		cut += size
	}
	end := len(p.Text)
	for end > cut {
		r, size := utf8.DecodeLastRuneInString(p.Text[:end])
		if !unicode.IsSpace(r) {
			break
		}
		end -= size
	}
	out := p.Text[cut:end]
	if len(p.Spans) == 0 || spanText(p.Spans) != p.Text {
		return out, nil
	}
	spans := sliceSpans(p.Spans, cut, end)
	if spanText(spans) != out {
		return out, nil
	}
	return out, spans
}

// listXHTML renders one run of bulleted list items as a single <ul>. refs is
// the chapter's inline note references keyed by paragraph index, and base is
// the index of items[0], so the note reference for items[k] is refs[base+k].
// Depth 1 items render as a nested <ul class="bullets"> inside their parent's
// <li>.
func listXHTML(items []Paragraph, refs map[int]*noteref, base int, resolve func(string) (string, bool)) string {
	var b strings.Builder
	b.WriteString("<ul class=\"bullets\">\n")
	for k := 0; k < len(items); {
		p := items[k]
		text, spans := stripBullet(p)
		if listItemDepth(p) > 0 {
			// Defensive: a run that starts on a nested item (for example
			// after a section anchor split the list) still renders as a
			// top-level item rather than a stray nested <ul>.
			fmt.Fprintf(&b, "<li>%s</li>\n", inlineXHTML(text, spans, refs[base+k], resolve))
			k++
			continue
		}
		b.WriteString("<li>")
		b.WriteString(inlineXHTML(text, spans, refs[base+k], resolve))
		j := k + 1
		if j < len(items) && listItemDepth(items[j]) > 0 {
			b.WriteString("<ul class=\"bullets\">")
			for j < len(items) && listItemDepth(items[j]) > 0 {
				childText, childSpans := stripBullet(items[j])
				b.WriteString("<li>")
				b.WriteString(inlineXHTML(childText, childSpans, refs[base+j], resolve))
				b.WriteString("</li>")
				j++
			}
			b.WriteString("</ul>")
		}
		b.WriteString("</li>\n")
		k = j
	}
	b.WriteString("</ul>\n")
	return b.String()
}

// listItemDepth is the nesting depth of a list item; hand-built paragraphs
// without ListItem metadata are Depth 0 items.
func listItemDepth(p Paragraph) int {
	if p.ListItem == nil {
		return 0
	}
	return p.ListItem.Depth
}
