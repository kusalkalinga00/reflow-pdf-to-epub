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

// isAsideListItem reports whether block opens a bulleted item in an aside body.
// Bullets outside asides stay body prose for now.
func isAsideListItem(b idm.Block) bool {
	return b.Aside != nil && b.Aside.Role == "body" && startsBullet(b.Text)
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

// stripBullet removes the leading bullet marker and the spacing after it from
// a paragraph, adjusting spans so they still concatenate to the text. The
// glyph becomes structure: it stays in Paragraph.Text for metrics but is
// dropped from the XHTML.
func stripBullet(p Paragraph) (string, []idm.Span) {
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
	if !strings.ContainsRune(itemBullets, r) {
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
func listXHTML(items []Paragraph, refs map[int]*noteref, base int, resolve func(string) (string, bool)) string {
	var b strings.Builder
	b.WriteString("<ul class=\"bullets\">\n")
	for k, p := range items {
		text, spans := stripBullet(p)
		fmt.Fprintf(&b, "<li>%s</li>\n", inlineXHTML(text, spans, refs[base+k], resolve))
	}
	b.WriteString("</ul>\n")
	return b.String()
}
