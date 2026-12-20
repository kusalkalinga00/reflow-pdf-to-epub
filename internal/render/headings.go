package render

import "github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"

// workItem tracks the fate of one paragraph while the outline is applied.
// Items are marked removed rather than deleted so indexes stay stable.
type workItem struct {
	p       Paragraph
	matched bool
	removed bool
}

// ApplyOutlineHeadings uses the PDF's outline as the authoritative heading
// structure: a paragraph matching an outline entry becomes a heading at that
// entry's level.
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
