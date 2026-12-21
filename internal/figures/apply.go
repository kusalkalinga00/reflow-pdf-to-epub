package figures

import (
	"sort"
	"strings"
	"unicode"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/normalize"
)

// altMaxRunes caps figure Alt text so a dense diagram's labels cannot bloat
// every XHTML alt attribute.
const altMaxRunes = 250

// Apply replaces detected figure regions with KindFigure blocks using the
// rendered images aligned with regions.
//
// Precondition: len(images) == len(regions); otherwise doc is returned
// unchanged. For each region i:
//   - PassThrough >= 0: keep that image block (its Image, BBox and position),
//     set Text to the caption and Alt to the labels; drop caption, label and
//     the other Images blocks. Caption spans, when every caption line carries
//     consistent styling, become the kept block's Spans.
//   - else images[i] == nil: leave the region untouched.
//   - else emit Block{Kind: KindFigure, Page, BBox: Region.BBox, Confidence: 1,
//     Image: images[i], Text: caption, Alt: labels, Cover: Region.Cover,
//     Column: first member's, Words nil, Spans from the caption lines} at the
//     position of the
//     region's lowest member index, and drop all members.
//
// Caption lines are joined with normalize.CollectHyphenEvidence(doc.Body())
// and (*HyphenEvidence).JoinLines. Alt is the label text in block order joined
// by a single space, at most 250 runes, cut at the last space within 250 (hard
// cut if none). Cover regions carry Alt = "" and Text = "" because cover text
// is dropped rather than captioned.
//
// Detect promises disjoint regions, but Apply is defensive: when regions share
// a block index the first region wins and later regions are skipped, so no
// block is dropped twice or claimed by two figures.
func Apply(doc idm.Document, regions []Region, images []*idm.Image) idm.Document {
	if len(images) != len(regions) || len(regions) == 0 {
		return doc
	}

	ev := normalize.CollectHyphenEvidence(doc.Body())
	claimed := make(map[int]bool)
	drop := make(map[int]bool)
	emit := make(map[int]idm.Block)

	for i, r := range regions {
		members, ok := regionMembers(r, len(doc.Blocks))
		if !ok || len(members) == 0 {
			continue
		}
		if overlapsAny(members, claimed) {
			continue
		}
		for _, idx := range members {
			claimed[idx] = true
		}

		caption, alt, spans := regionTexts(doc, r, ev)
		if r.PassThrough >= 0 {
			kept := doc.Blocks[r.PassThrough]
			kept.Text = caption
			kept.Alt = alt
			kept.Spans = spans
			emit[r.PassThrough] = kept
			for _, idx := range members {
				if idx != r.PassThrough {
					drop[idx] = true
				}
			}
			continue
		}
		if images[i] == nil {
			continue
		}

		first := members[0]
		block := idm.Block{
			Kind:       idm.KindFigure,
			Page:       r.Page,
			BBox:       r.BBox,
			Confidence: 1,
			Image:      images[i],
			Text:       caption,
			Alt:        alt,
			Cover:      r.Cover,
			Column:     doc.Blocks[first].Column,
			Spans:      spans,
		}
		emit[first] = block
		for _, idx := range members {
			drop[idx] = true
		}
	}

	if len(emit) == 0 && len(drop) == 0 {
		return doc
	}

	blocks := make([]idm.Block, 0, len(doc.Blocks))
	for i, b := range doc.Blocks {
		if replacement, ok := emit[i]; ok {
			blocks = append(blocks, replacement)
			continue
		}
		if drop[i] {
			continue
		}
		blocks = append(blocks, b)
	}
	return doc.WithBlocks(blocks)
}

// regionMembers returns the sorted unique block indexes a region owns,
// including its pass-through image and caption, label and image members. ok is
// false when any index falls outside [0, blockCount), which lets a malformed
// region be skipped instead of panicking or dropping the wrong block.
func regionMembers(r Region, blockCount int) ([]int, bool) {
	seen := make(map[int]bool, len(r.Caption)+len(r.Labels)+len(r.Images)+1)
	add := func(idx int) bool {
		if idx < 0 || idx >= blockCount {
			return false
		}
		seen[idx] = true
		return true
	}
	for _, idx := range r.Caption {
		if !add(idx) {
			return nil, false
		}
	}
	for _, idx := range r.Labels {
		if !add(idx) {
			return nil, false
		}
	}
	for _, idx := range r.Images {
		if !add(idx) {
			return nil, false
		}
	}
	if r.PassThrough >= 0 && !add(r.PassThrough) {
		return nil, false
	}
	members := make([]int, 0, len(seen))
	for idx := range seen {
		members = append(members, idx)
	}
	sort.Ints(members)
	return members, true
}

// overlapsAny reports whether any member index was already claimed by an
// earlier region.
func overlapsAny(members []int, claimed map[int]bool) bool {
	for _, idx := range members {
		if claimed[idx] {
			return true
		}
	}
	return false
}

// regionTexts derives the block's caption, Alt text and caption spans. Cover
// regions drop their text entirely: the page is the artwork, not a captioned
// figure.
//
// Caption spans are kept only when every styled line is self-consistent and the
// lines can be concatenated exactly as the caption text is: each join appends
// its separator to the previous line's last span (or trims a hyphen the join
// removed), then appends the next line's runs. Any mismatch drops the spans
// entirely, because styling that does not describe the caption is worse than
// plain caption text.
func regionTexts(doc idm.Document, r Region, ev *normalize.HyphenEvidence) (caption, alt string, spans []idm.Span) {
	if r.Cover {
		return "", "", nil
	}

	seenCaption := make(map[int]bool, len(r.Caption))
	firstCaption := true
	styled := false
	spansOK := true
	for _, idx := range r.Caption {
		if seenCaption[idx] {
			continue
		}
		seenCaption[idx] = true
		block := doc.Blocks[idx]
		line := block.Text
		lineSpans := block.Spans
		if len(lineSpans) > 0 {
			styled = true
			if captionSpanText(lineSpans) != line {
				spansOK = false
			}
		}
		if firstCaption {
			caption = line
			firstCaption = false
			if spansOK {
				if len(lineSpans) > 0 {
					spans = append([]idm.Span(nil), lineSpans...)
				} else {
					spans = []idm.Span{{Text: line}}
				}
			}
			continue
		}
		before := caption
		caption = ev.JoinLines(caption, line)
		if !spansOK {
			spans = nil
			continue
		}
		if spans == nil {
			spans = []idm.Span{{Text: before}}
		}
		nextSpans := lineSpans
		if len(nextSpans) == 0 {
			nextSpans = []idm.Span{{Text: line}}
		} else {
			nextSpans = append([]idm.Span(nil), nextSpans...)
		}
		spans = joinCaptionSpans(before, caption, line, spans, nextSpans)
		if spans == nil {
			spansOK = false
		}
	}
	if !styled || !spansOK || len(spans) == 0 || captionSpanText(spans) != caption {
		spans = nil
	}

	labels := append([]int(nil), r.Labels...)
	sort.Ints(labels)
	parts := make([]string, 0, len(labels))
	prev := -1
	for _, idx := range labels {
		if idx == prev {
			continue
		}
		prev = idx
		if text := strings.TrimSpace(doc.Blocks[idx].Text); text != "" {
			parts = append(parts, text)
		}
	}
	return caption, truncateAlt(strings.Join(parts, " ")), spans
}

// joinCaptionSpans joins the spans of two caption lines. before and after are
// the caption texts before and after the join, and line is the new line's
// text. prefix is whatever the hyphen-aware join left of the old caption at
// the front of after: unchanged, a trailing space added, or a trailing hyphen
// removed. The styling mismatch cases return nil.
func joinCaptionSpans(before, after, line string, prev, next []idm.Span) []idm.Span {
	if captionSpanText(prev) != before || captionSpanText(next) != line {
		return nil
	}
	if !strings.HasSuffix(after, line) {
		return nil
	}
	prefix := after[:len(after)-len(line)]
	out := append([]idm.Span(nil), prev...)
	switch {
	case prefix == before:
	case prefix == before+" ":
		if len(out) == 0 {
			return nil
		}
		out[len(out)-1].Text += " "
	case strings.HasPrefix(before, prefix) && captionJoinHyphen(before[len(prefix):]):
		if len(out) == 0 {
			return nil
		}
		out = trimSpanTail(out, len(before)-len(prefix))
		if out == nil {
			return nil
		}
	default:
		return nil
	}
	out = append(out, next...)
	if captionSpanText(out) != after {
		return nil
	}
	return out
}

// captionJoinHyphen reports whether removed is exactly one trailing hyphen the
// hyphen-aware join dropped from the earlier caption line.
func captionJoinHyphen(removed string) bool {
	switch removed {
	case "-", "\u2010", "\u2011":
		return true
	}
	return false
}

// trimSpanTail removes n bytes from the end of a span list, dropping spans
// that become empty. It returns nil when the spans are shorter than n.
func trimSpanTail(spans []idm.Span, n int) []idm.Span {
	out := append([]idm.Span(nil), spans...)
	for n > 0 && len(out) > 0 {
		last := &out[len(out)-1]
		if len(last.Text) <= n {
			n -= len(last.Text)
			out = out[:len(out)-1]
			continue
		}
		last.Text = last.Text[:len(last.Text)-n]
		n = 0
	}
	if n != 0 || len(out) == 0 {
		return nil
	}
	for _, s := range out {
		if s.Text == "" {
			return nil
		}
	}
	return out
}

// captionSpanText concatenates a span list's text.
func captionSpanText(spans []idm.Span) string {
	var b strings.Builder
	for _, s := range spans {
		b.WriteString(s.Text)
	}
	return b.String()
}

// truncateAlt limits Alt to altMaxRunes runes, preferring the last word
// boundary within the limit and falling back to a hard cut for long unbroken
// text.
func truncateAlt(s string) string {
	runes := []rune(s)
	if len(runes) <= altMaxRunes {
		return s
	}
	head := runes[:altMaxRunes]
	for i := len(head) - 1; i >= 0; i-- {
		if unicode.IsSpace(head[i]) {
			return strings.TrimRightFunc(string(head[:i]), unicode.IsSpace)
		}
	}
	return string(head)
}
