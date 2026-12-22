package render

import (
	"strings"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

func line(text string, page int, y0, y1, size float64) idm.Block {
	return idm.Block{
		Kind:     idm.KindParagraph,
		Text:     text,
		Page:     page,
		BBox:     idm.Rect{X0: 72, Y0: y0, X1: 300, Y1: y1},
		FontSize: size,
	}
}

func heading(text string, page int, y float64, size float64) idm.Block {
	return idm.Block{
		Kind:     idm.KindParagraph,
		Text:     text,
		Page:     page,
		BBox:     idm.Rect{X0: 72, Y0: y, X1: 300, Y1: y + size},
		FontSize: size,
	}
}

func texts(paras []Paragraph) []string {
	out := make([]string, len(paras))
	for i, p := range paras {
		out[i] = p.Text
	}
	return out
}

func TestGroupParagraphsMergesConsecutiveLines(t *testing.T) {
	paras := GroupParagraphs([]idm.Block{
		line("The road bent north", 1, 600, 610, 10),
		line("and the engine never", 1, 588, 598, 10),
		line("stalled.", 1, 576, 586, 10),
	})

	if len(paras) != 1 {
		t.Fatalf("got %d paragraphs, want 1: %v", len(paras), texts(paras))
	}
	if want := "The road bent north and the engine never stalled."; paras[0].Text != want {
		t.Errorf("text = %q, want %q", paras[0].Text, want)
	}
}

func TestGroupParagraphsSplitsOnParagraphGap(t *testing.T) {
	paras := GroupParagraphs([]idm.Block{
		line("First paragraph.", 1, 600, 610, 10),
		line("Second paragraph.", 1, 570, 580, 10), // 20pt gap: a paragraph break
	})

	if len(paras) != 2 {
		t.Fatalf("got %d paragraphs, want 2: %v", len(paras), texts(paras))
	}
}

func TestGroupParagraphsSplitsOnFontSizeChange(t *testing.T) {
	paras := GroupParagraphs([]idm.Block{
		line("Body text at ten points.", 1, 600, 610, 10),
		line("A caption at twelve.", 1, 590, 602, 13),
	})

	if len(paras) != 2 {
		t.Fatalf("got %d paragraphs, want 2: %v", len(paras), texts(paras))
	}
}

func TestGroupParagraphsSplitsAcrossPages(t *testing.T) {
	paras := GroupParagraphs([]idm.Block{
		line("Ends on page one", 1, 100, 110, 10),
		line("starts on page two", 2, 700, 710, 10),
	})

	if len(paras) != 2 {
		t.Fatalf("got %d paragraphs, want 2: %v", len(paras), texts(paras))
	}
}

func TestGroupParagraphsDehyphenatesLineBreaks(t *testing.T) {
	paras := GroupParagraphs([]idm.Block{
		line("an effi-", 1, 600, 610, 10),
		line("cient engine", 1, 588, 598, 10),
	})

	if len(paras) != 1 {
		t.Fatalf("got %d paragraphs, want 1", len(paras))
	}
	if want := "an efficient engine"; paras[0].Text != want {
		t.Errorf("text = %q, want %q", paras[0].Text, want)
	}
}

func TestGroupParagraphsDetectsHeadings(t *testing.T) {
	paras := GroupParagraphs([]idm.Block{
		heading("Chapter One", 1, 700, 20),
		line("Body text at ten points.", 1, 660, 670, 10),
		line("More body text at ten.", 1, 648, 658, 10),
	})

	// The two body lines merge into one paragraph; the heading does not.
	if len(paras) != 2 {
		t.Fatalf("got %d paragraphs, want 2: %v", len(paras), texts(paras))
	}
	if paras[0].Kind != idm.KindHeading {
		t.Fatalf("first paragraph kind = %q, want heading", paras[0].Kind)
	}
	if paras[0].Level != 1 {
		t.Errorf("heading level = %d, want 1", paras[0].Level)
	}
	if paras[1].Kind == idm.KindHeading {
		t.Error("body text was classified as a heading")
	}
	if want := "Body text at ten points. More body text at ten."; paras[1].Text != want {
		t.Errorf("body = %q, want %q", paras[1].Text, want)
	}
}

func TestGroupParagraphsLeavesUniformTextAlone(t *testing.T) {
	paras := GroupParagraphs([]idm.Block{
		line("One line.", 1, 600, 610, 10),
		line("Another line.", 1, 588, 598, 10),
	})

	for _, p := range paras {
		if p.Kind != idm.KindParagraph {
			t.Errorf("%q was classified as %q", p.Text, p.Kind)
		}
	}
}

func TestGroupParagraphsSkipsFurniture(t *testing.T) {
	header := line("The Long Road", 1, 800, 810, 8)
	header.Kind = idm.KindHeader

	footer := line("42", 1, 30, 40, 8)
	footer.Kind = idm.KindFooter

	paras := GroupParagraphs([]idm.Block{header, line("Body.", 1, 600, 610, 10), footer})

	if len(paras) != 1 || paras[0].Text != "Body." {
		t.Fatalf("got %v, want just the body paragraph", texts(paras))
	}
}

func TestBodySizeIsWeightedByText(t *testing.T) {
	tests := []struct {
		name  string
		paras []Paragraph
		want  float64
	}{
		{
			name:  "single size",
			paras: []Paragraph{{Text: "text", FontSize: 10}},
			want:  10,
		},
		{
			name: "one short title among body text",
			paras: []Paragraph{
				{Text: "Chapter One", FontSize: 20},
				{Text: "A long body paragraph that is set in the normal size.", FontSize: 10},
			},
			want: 10,
		},
		{
			name: "body dominates several headings",
			paras: []Paragraph{
				{Text: "Part", FontSize: 30},
				{Text: "Chapter", FontSize: 20},
				{Text: "Body text that goes on for a while, as body text does.", FontSize: 11},
			},
			want: 11,
		},
		{
			name:  "no sizes",
			paras: []Paragraph{{Text: "text"}},
			want:  0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := inkBodySize(tt.paras); got != tt.want {
				t.Errorf("inkBodySize() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestGroupParagraphsEmptyInput(t *testing.T) {
	if got := GroupParagraphs(nil); len(got) != 0 {
		t.Errorf("got %d paragraphs, want 0", len(got))
	}
}

func TestGroupParagraphsSkipsBlankText(t *testing.T) {
	paras := GroupParagraphs([]idm.Block{
		line("   ", 1, 600, 610, 10),
		line("real text", 1, 580, 590, 10),
	})

	if len(paras) != 1 || strings.TrimSpace(paras[0].Text) != "real text" {
		t.Fatalf("got %v", texts(paras))
	}
}

func TestLinesWithUnevenInkHeightStillFormOneParagraph(t *testing.T) {
	// The ink box of a line depends on whether it happens to contain ascenders
	// or descenders, so the gap to the next line varies by a few points even
	// when the leading is constant. Merging on that gap splits mid-sentence.
	blocks := []idm.Block{
		line("The first line of the paragraph", 1, 700, 710, 10),
		line("the second, set with no descenders at all", 1, 680, 688, 10),
		line("the third line with a descender in it", 1, 660, 672, 10),
		line("and the fourth line closing the paragraph.", 1, 640, 650, 10),
		line("A new paragraph starts here.", 1, 600, 610, 10),
	}

	paras := GroupParagraphs(blocks)
	if len(paras) != 2 {
		t.Fatalf("paragraphs = %d, want 2: %+v", len(paras), paras)
	}
	if !strings.Contains(paras[0].Text, "no descenders") {
		t.Errorf("first paragraph = %q", paras[0].Text)
	}
}

func TestSideBySideBlocksDoNotMerge(t *testing.T) {
	// A job title and its right-aligned date share a baseline. They are not
	// consecutive lines, and joining them reorders the reader's text.
	title := idm.Block{
		Kind: idm.KindParagraph, Text: "Software Engineer", Page: 1,
		BBox: idm.Rect{X0: 72, Y0: 700, X1: 220, Y1: 710}, FontSize: 10,
	}
	date := idm.Block{
		Kind: idm.KindParagraph, Text: "Jun 2026 - Present", Page: 1,
		BBox: idm.Rect{X0: 400, Y0: 700, X1: 520, Y1: 710}, FontSize: 10,
	}

	paras := GroupParagraphs([]idm.Block{title, date})
	if len(paras) != 2 {
		t.Fatalf("paragraphs = %d, want 2: %+v", len(paras), paras)
	}
}

func TestWrappedHeadingMergesOnAPageOfSmallerText(t *testing.T) {
	// A slide's heading is set much looser than its body; judging it by the
	// page's median leading cut one heading into a chapter per word.
	blocks := []idm.Block{
		{Kind: idm.KindParagraph, Text: "Ingress with", Page: 1,
			BBox: idm.Rect{X0: 72, Y0: 700, X1: 300, Y1: 730}, FontSize: 30},
		{Kind: idm.KindParagraph, Text: "Multiple", Page: 1,
			BBox: idm.Rect{X0: 72, Y0: 664, X1: 240, Y1: 694}, FontSize: 30},
		{Kind: idm.KindParagraph, Text: "Services", Page: 1,
			BBox: idm.Rect{X0: 72, Y0: 628, X1: 220, Y1: 658}, FontSize: 30},
		line("code line one", 1, 560, 568, 10),
		line("code line two", 1, 548, 556, 10),
		line("code line three", 1, 536, 544, 10),
		line("code line four", 1, 524, 532, 10),
	}

	paras := GroupParagraphs(blocks)
	if len(paras) == 0 || paras[0].Text != "Ingress with Multiple Services" {
		t.Fatalf("heading paragraphs = %+v", paras)
	}
}

func sizedLine(text string, page int, y0, y1, fontSize, emSize float64, x0, x1 float64) idm.Block {
	return idm.Block{
		Kind: idm.KindParagraph, Text: text, Page: page,
		BBox:     idm.Rect{X0: x0, Y0: y0, X1: x1, Y1: y1},
		FontSize: fontSize, EmSize: emSize,
	}
}

func TestGroupParagraphsUsesFontSizeNotEmSizeForStackedLines(t *testing.T) {
	// A paragraph line with inline code can have a lower median EmSize while
	// its ink-height FontSize still matches the following line. Stacked-line
	// equality is the original FontSize test, so they stay one paragraph.
	paras := GroupParagraphs([]idm.Block{
		sizedLine("the amber lantern glowed beside the inline code line", 1, 700, 710, 7.1, 8.46, 72, 460),
		sizedLine("while the small boat drifted past the marker.", 1, 688, 698, 7.15, 9.96, 72, 460),
	})
	if len(paras) != 1 {
		t.Fatalf("got %d paragraphs, want 1: %v", len(paras), texts(paras))
	}
	if want := "the amber lantern glowed beside the inline code line while the small boat drifted past the marker."; paras[0].Text != want {
		t.Errorf("text = %q, want %q", paras[0].Text, want)
	}

	// Equal EmSize does not override a FontSize change of more than 15%: the
	// original role guard is kept.
	paras = GroupParagraphs([]idm.Block{
		sizedLine("A line set in a normal body size.", 1, 700, 710, 7.1, 10, 72, 300),
		sizedLine("A line set in a larger role size.", 1, 688, 698, 8.5, 10, 72, 300),
	})
	if len(paras) != 2 {
		t.Fatalf("font size change merged because EmSize matched: %v", texts(paras))
	}
}

func TestGroupParagraphsSplitsIndentedNewParagraph(t *testing.T) {
	paras := GroupParagraphs([]idm.Block{
		sizedLine("The harbor glows under a pale moon.", 1, 700, 710, 10, 10, 72, 300),
		sizedLine("A new paragraph starts on an indented line.", 1, 688, 698, 10, 10, 90, 300),
	})
	if len(paras) != 2 {
		t.Fatalf("indented new paragraph was not split: %v", texts(paras))
	}
	if paras[0].Text != "The harbor glows under a pale moon." || paras[1].Text != "A new paragraph starts on an indented line." {
		t.Errorf("paragraph texts changed: %v", texts(paras))
	}
}

func TestGroupParagraphsJoinsSameBaselineMathFragment(t *testing.T) {
	prev := sizedLine("the slow river bends past marker m", 1, 186, 196, 7.5, 10, 96, 300)
	prev.Spans = []idm.Span{{Text: "the slow river bends past marker "}, {Text: "m", Italic: true}}
	next := sizedLine("(7) marks the turning point on the map", 1, 186, 196, 8.5, 10, 301, 460)
	next.Spans = []idm.Span{{Text: "(7)", Sub: true}, {Text: " marks the turning point on the map"}}

	paras := GroupParagraphs([]idm.Block{prev, next})
	if len(paras) != 1 {
		t.Fatalf("got %d paragraphs, want 1: %v", len(paras), texts(paras))
	}
	if want := "the slow river bends past marker m(7) marks the turning point on the map"; paras[0].Text != want {
		t.Errorf("text = %q, want %q", paras[0].Text, want)
	}
	if spanText(paras[0].Spans) != paras[0].Text {
		t.Fatalf("spans %+v do not describe %q", paras[0].Spans, paras[0].Text)
	}
	foundSub := false
	for _, s := range paras[0].Spans {
		if s.Text == "(7)" && s.Sub {
			foundSub = true
		}
		if s.Sub && s.Super {
			t.Errorf("span %+v is both sub and super", s)
		}
	}
	if !foundSub {
		t.Errorf("merged spans lost the subscript run: %+v", paras[0].Spans)
	}
}

func TestGroupParagraphsSameBaselineJoinGuards(t *testing.T) {
	base := sizedLine("marker m", 1, 186, 196, 7.5, 10, 96, 300)
	tail := func() idm.Block {
		return sizedLine("(7) marks the turning point on the map", 1, 186, 196, 8.5, 10, 301, 460)
	}

	t.Run("no join across columns", func(t *testing.T) {
		next := tail()
		next.Column = 1
		if paras := GroupParagraphs([]idm.Block{base, next}); len(paras) != 2 {
			t.Fatalf("cross-column paragraphs merged: %v", texts(paras))
		}
	})

	t.Run("no join across aside IDs", func(t *testing.T) {
		prev := base
		prev.Aside = &idm.Aside{ID: "aside-1", Kind: "note", Title: "NOTE", Role: "body"}
		next := tail()
		next.Aside = &idm.Aside{ID: "aside-2", Kind: "note", Title: "NOTE", Role: "body"}
		if paras := GroupParagraphs([]idm.Block{prev, next}); len(paras) != 2 {
			t.Fatalf("paragraphs from different asides merged: %v", texts(paras))
		}
	})

	t.Run("same aside ID merges", func(t *testing.T) {
		prev := base
		prev.Aside = &idm.Aside{ID: "aside-1", Kind: "note", Title: "NOTE", Role: "body"}
		next := tail()
		next.Aside = &idm.Aside{ID: "aside-1", Kind: "note", Title: "NOTE", Role: "body"}
		if paras := GroupParagraphs([]idm.Block{prev, next}); len(paras) != 1 {
			t.Fatalf("same-aside fragments did not merge: %v", texts(paras))
		}
	})

	t.Run("wide gap does not join", func(t *testing.T) {
		next := tail()
		next.BBox.X0, next.BBox.X1 = 340, 500
		if paras := GroupParagraphs([]idm.Block{base, next}); len(paras) != 2 {
			t.Fatalf("far-apart same-baseline blocks merged: %v", texts(paras))
		}
	})

	t.Run("different baseline bands do not join", func(t *testing.T) {
		next := tail()
		// Bottom differs by 5pt (> 0.25*10) and the ink boxes overlap only
		// half their height, so this is not one visual line.
		next.BBox = idm.Rect{X0: 301, Y0: 191, X1: 460, Y1: 201}
		if paras := GroupParagraphs([]idm.Block{base, next}); len(paras) != 2 {
			t.Fatalf("different baseline blocks merged: %v", texts(paras))
		}
	})

	t.Run("drop cap size ratio does not join", func(t *testing.T) {
		prev := base
		prev.FontSize = 32
		prev.Text = "P"
		next := tail()
		next.FontSize = 10
		next.Text = "ale moonlight crossed the quiet harbor."
		if paras := GroupParagraphs([]idm.Block{prev, next}); len(paras) != 2 {
			t.Fatalf("drop cap joined onto its sentence: %v", texts(paras))
		}
	})

	nonParagraph := []struct {
		name  string
		block func() idm.Block
	}{
		{"table", func() idm.Block {
			b := tail()
			b.Kind = idm.KindTable
			b.Table = &idm.TableGrid{Cells: [][]string{{"a", "b"}}}
			return b
		}},
		{"code", func() idm.Block {
			b := tail()
			b.Kind = idm.KindCode
			b.Mono = true
			return b
		}},
		{"toc", func() idm.Block {
			b := tail()
			b.Kind = idm.KindTOCEntry
			b.TOC = &idm.TOCEntry{Depth: 0, Title: b.Text}
			return b
		}},
		{"index", func() idm.Block {
			b := tail()
			b.Kind = idm.KindIndexEntry
			b.Index = &idm.IndexEntry{Depth: 0}
			return b
		}},
		{"equation", func() idm.Block {
			b := tail()
			b.Kind = idm.KindEquation
			b.Image = &idm.Image{Data: []byte("img"), MediaType: "image/png"}
			return b
		}},
		{"figure", func() idm.Block {
			b := tail()
			b.Kind = idm.KindFigure
			b.Image = &idm.Image{Data: []byte("img"), MediaType: "image/png"}
			return b
		}},
	}
	for _, tc := range nonParagraph {
		t.Run("no join into "+tc.name, func(t *testing.T) {
			paras := GroupParagraphs([]idm.Block{base, tc.block()})
			if len(paras) != 2 {
				t.Fatalf("paragraph merged into %s: %+v", tc.name, paras)
			}
			if paras[0].Text != base.Text {
				t.Errorf("first paragraph changed: %q", paras[0].Text)
			}
			if paras[1].Kind == idm.KindParagraph && tc.name != "code" {
				t.Errorf("second block kind = %q, want %s kept separate", paras[1].Kind, tc.name)
			}
		})
	}
}

func TestMergeSpansKeepsSubAndSuper(t *testing.T) {
	// Stacked-line merge: the seam gains a space, the Sub and Super flags on
	// the second line's runs survive.
	first := line("alpha", 1, 700, 710, 10)
	first.Spans = []idm.Span{{Text: "alpha"}}
	second := line("21", 1, 688, 698, 10)
	second.Spans = []idm.Span{{Text: "2", Sub: true}, {Text: "1", Super: true}}

	paras := GroupParagraphs([]idm.Block{first, second})
	if len(paras) != 1 {
		t.Fatalf("got %d paragraphs, want 1: %v", len(paras), texts(paras))
	}
	if spanText(paras[0].Spans) != paras[0].Text {
		t.Fatalf("spans %+v do not describe %q", paras[0].Spans, paras[0].Text)
	}
	var sawSub, sawSuper bool
	for _, s := range paras[0].Spans {
		if s.Text == "2" && s.Sub && !s.Super {
			sawSub = true
		}
		if s.Text == "1" && s.Super && !s.Sub {
			sawSuper = true
		}
	}
	if !sawSub || !sawSuper {
		t.Errorf("merged spans = %+v, want Sub and Super runs kept", paras[0].Spans)
	}
}

func TestGroupParagraphsSameBaselineWideGapKeepsSeparator(t *testing.T) {
	// The previous paragraph's union box is wide because its first line was
	// wide, while its last line is short. A non-touching block on the same
	// baseline as that last line falls through to the stacked-line rules (as
	// the baseline did); when it merges, the seam must still get a space
	// rather than being treated as a touching same-baseline fragment.
	wideFirst := sizedLine("the harbor lights glowed across the wide bay", 1, 700, 710, 10, 0, 72, 600)
	shortLast := sizedLine("the small boat", 1, 688, 698, 10, 0, 72, 200)
	towardRight := sizedLine("drifted past the marker.", 1, 688, 698, 10, 0, 210, 420)

	paras := GroupParagraphs([]idm.Block{wideFirst, shortLast, towardRight})
	if len(paras) != 1 {
		t.Fatalf("got %d paragraphs, want 1: %v", len(paras), texts(paras))
	}
	if want := "the harbor lights glowed across the wide bay the small boat drifted past the marker."; paras[0].Text != want {
		t.Errorf("text = %q, want %q (missing separator at wide-gap seam)", paras[0].Text, want)
	}
}

func TestGroupParagraphsIndentSkipsListItemsAndMarginNotes(t *testing.T) {
	prose := func(text string, x0, x1 float64) idm.Block {
		return sizedLine(text, 1, 700, 710, 10, 10, x0, x1)
	}
	nextLine := func(text string, x0, x1 float64) idm.Block {
		return sizedLine(text, 1, 688, 698, 10, 10, x0, x1)
	}

	t.Run("next line starts a list marker", func(t *testing.T) {
		for _, marker := range []string{"– nested bullet item", "— dash item", "→ arrow item", "1. numbered item", "2) parenthesised number"} {
			paras := GroupParagraphs([]idm.Block{
				prose("A lead-in line closes with a colon:", 72, 300),
				nextLine(marker, 90, 300),
			})
			if len(paras) != 1 {
				t.Errorf("marker %q caused an indent split: %v", marker, texts(paras))
			}
		}
		// A body bullet is a list item now, so the lead-in prose stays its
		// own paragraph and the bullet opens a separate item.
		for _, marker := range []string{"• bullet item starts here", "● dot item"} {
			paras := GroupParagraphs([]idm.Block{
				prose("A lead-in line closes with a colon:", 72, 300),
				nextLine(marker, 90, 300),
			})
			if len(paras) != 2 || paras[0].ListItem != nil || paras[1].ListItem == nil {
				t.Errorf("body marker %q did not open a separate item: %v", marker, texts(paras))
			}
		}
	})

	t.Run("previous paragraph is a list item or hanging continuation", func(t *testing.T) {
		paras := GroupParagraphs([]idm.Block{
			prose("• To begin, the lanterns are hung along the pier.", 72, 300),
			nextLine("Later, each lantern is lit by hand at dusk.", 90, 320),
		})
		if len(paras) != 1 {
			t.Fatalf("bullet continuation was split: %v", texts(paras))
		}
	})

	t.Run("far-right margin note is not a first-line indent", func(t *testing.T) {
		// Next x0 is more than 3 line-heights right of the previous left edge.
		paras := GroupParagraphs([]idm.Block{
			prose("A prose line ends with a closed sentence.", 72, 300),
			nextLine("A margin note sits far to the right.", 140, 320),
		})
		if len(paras) != 1 {
			t.Fatalf("margin note was split as an indent: %v", texts(paras))
		}
	})

	t.Run("centred display line is not a first-line indent", func(t *testing.T) {
		// Same centre as the previous line, left edge shifted right and right
		// edge pulled back: a centred/ragged quote line, not an indent.
		prev := sizedLine("the harbor glimmers under pale moonlight!", 1, 700, 710, 10, 10, 300, 440)
		next := sizedLine("every boat returns to shore safely", 1, 688, 698, 10, 10, 312, 428)
		paras := GroupParagraphs([]idm.Block{prev, next})
		if len(paras) != 1 {
			t.Fatalf("centred line was split as an indent: %v", texts(paras))
		}
	})
}

func TestGroupParagraphsKeepsDashAttributionSeparateFromQuote(t *testing.T) {
	quote := sizedLine("The harbor glows after midnight! The boats are safely home.”", 1, 700, 710, 9.2, 0, 72, 460)
	attribution := sizedLine("—A. Writer, author of many books", 1, 688, 698, 8.1, 0, 72, 300)
	paras := GroupParagraphs([]idm.Block{quote, attribution})
	if len(paras) != 2 {
		t.Fatalf("attribution merged into its quote: %v", texts(paras))
	}
	if paras[0].Text != quote.Text || paras[1].Text != attribution.Text {
		t.Errorf("paragraph texts changed: %v", texts(paras))
	}
}

func TestGroupParagraphsAscenderlessLineMergesByEqualEmSize(t *testing.T) {
	normal := sizedLine("the harbor glides past the", 1, 700, 710, 7.15, 10, 72, 300)
	ascenderless := sizedLine("moor.", 1, 688, 698, 5.72, 10, 72, 300)
	paras := GroupParagraphs([]idm.Block{normal, ascenderless})
	if len(paras) != 1 {
		t.Fatalf("ascenderless wrapped line did not merge: %v", texts(paras))
	}
	if want := "the harbor glides past the moor."; paras[0].Text != want {
		t.Errorf("text = %q, want %q", paras[0].Text, want)
	}

	// Different EmSize, monospace, or a list-marker line must not use this fallback.
	wrongEm := ascenderless
	wrongEm.EmSize = 9
	if got := GroupParagraphs([]idm.Block{normal, wrongEm}); len(got) != 2 {
		t.Errorf("different EmSize merged: %v", texts(got))
	}
	monoNext := ascenderless
	monoNext.Mono = true
	if got := GroupParagraphs([]idm.Block{normal, monoNext}); len(got) != 2 {
		t.Errorf("mono block merged through prose fallback: %v", texts(got))
	}
	leadIn := sizedLine("A list lead-in line:", 1, 700, 710, 7.15, 10, 72, 300)
	bulletLow := sizedLine("• short marks", 1, 688, 698, 5.72, 10, 90, 300)
	if got := GroupParagraphs([]idm.Block{leadIn, bulletLow}); len(got) != 2 {
		t.Errorf("bullet line merged through ascenderless fallback: %v", texts(got))
	}
}

func TestGroupParagraphsKeepsFullIndentUnderShortCentredLine(t *testing.T) {
	// A short closing line and an indented next line can share a midpoint by
	// chance. A shift of two line heights is a first-line indent, not a
	// centred display line.
	prev := sizedLine("(The harbor log keeps the rest of the details.)", 1, 700, 710, 10, 10, 100, 480)
	next := sizedLine("First, the crew counts every boat at the pier.", 1, 688, 698, 10, 10, 121, 459)
	paras := GroupParagraphs([]idm.Block{prev, next})
	if len(paras) != 2 {
		t.Fatalf("indented paragraph merged as a centred line: %v", texts(paras))
	}
}

func emLine(text string, page int, y0, fontSize, emSize float64) idm.Block {
	return idm.Block{
		Kind: idm.KindParagraph, Text: text, Page: page,
		BBox:     idm.Rect{X0: 72, Y0: y0, X1: 300, Y1: y0 + fontSize},
		FontSize: fontSize, EmSize: emSize,
	}
}

func TestGroupParagraphsTallInkAtBodyEmIsNotHeading(t *testing.T) {
	paras := GroupParagraphs([]idm.Block{
		emLine("Tall bracket line", 1, 700, 16, 10),
		emLine("Body text that sets the document size in prose.", 1, 650, 7, 10),
	})
	if len(paras) != 2 {
		t.Fatalf("got %d paragraphs, want 2: %v", len(paras), texts(paras))
	}
	if paras[0].Kind == idm.KindHeading {
		t.Errorf("tall-ink line at body em was classified as a heading: %+v", paras[0])
	}
}

func TestGroupParagraphsShortAndNonLatinHeadingsAtLargerEm(t *testing.T) {
	for _, text := range []string{"1", "A", "IV", "C++", "第1章 序論"} {
		t.Run(text, func(t *testing.T) {
			paras := GroupParagraphs([]idm.Block{
				emLine(text, 1, 700, 14, 20),
				emLine("Body prose that sets the document body size well below the title.", 1, 640, 7, 10),
			})
			if len(paras) != 2 {
				t.Fatalf("got %d paragraphs, want 2: %v", len(paras), texts(paras))
			}
			if paras[0].Kind != idm.KindHeading {
				t.Errorf("%q at em 20 vs body em 10 is not a heading: kind=%q", text, paras[0].Kind)
			}
		})
	}
}

func TestGroupParagraphsFallsBackToFontSizeWhenEmSizeMissing(t *testing.T) {
	paras := GroupParagraphs([]idm.Block{
		emLine("Chapter One", 1, 700, 20, 0),
		line("Body text sets the body size at ten points.", 1, 640, 650, 10),
	})
	if len(paras) != 2 {
		t.Fatalf("got %d paragraphs, want 2: %v", len(paras), texts(paras))
	}
	if paras[0].Kind != idm.KindHeading || paras[0].Level != 1 {
		t.Errorf("missing EmSize did not fall back to FontSize: kind=%q level=%d", paras[0].Kind, paras[0].Level)
	}
}

func TestGroupParagraphsUntrustedEmIsNotHeadingWhenDocumentHasEm(t *testing.T) {
	// A paragraph whose source line has no trusted em size must not use its
	// ink height against the document's em body size: a bracket-heavy body em
	// 10 line has ink 16 and would otherwise look like a heading.
	paras := GroupParagraphs([]idm.Block{
		emLine("Body prose with a trusted em size sets the document body.", 1, 700, 7, 10),
		emLine("∑ (x + y) [z]", 1, 650, 16, 0),
	})
	if len(paras) != 2 {
		t.Fatalf("got %d paragraphs, want 2: %v", len(paras), texts(paras))
	}
	if paras[1].Kind == idm.KindHeading {
		t.Errorf("paragraph without trusted em was promoted to heading: %+v", paras[1])
	}
}

func TestBodySizeWithMixedEmSizes(t *testing.T) {
	paras := []Paragraph{
		{Text: "A long body paragraph set at em ten.", FontSize: 7, EmSize: 10},
		{Text: "Another body paragraph set at em ten.", FontSize: 7, EmSize: 10},
		{Text: "Tall ink fragment with no trusted em.", FontSize: 18, EmSize: 0},
	}
	if got := emBodySize(paras); got != 10 {
		t.Errorf("emBodySize mixed em = %v, want 10 (only trusted em paragraphs, em ten dominates)", got)
	}
	if got := inkBodySize(paras); got != 7 {
		t.Errorf("inkBodySize mixed em = %v, want 7 (exact ink calculation over all prose)", got)
	}
	// The old ink calculation still applies when no paragraph has an em size.
	fallback := []Paragraph{
		{Text: "A long body paragraph at ten points.", FontSize: 10},
		{Text: "Chapter One", FontSize: 20},
	}
	if got := emBodySize(fallback); got != 0 {
		t.Errorf("emBodySize with no trusted em = %v, want 0", got)
	}
	if got := inkBodySize(fallback); got != 10 {
		t.Errorf("inkBodySize fallback = %v, want 10", got)
	}
}

func TestGroupParagraphsCarriesEmSizeOntoMergedParagraph(t *testing.T) {
	paras := GroupParagraphs([]idm.Block{
		emLine("The first line of the paragraph", 1, 700, 7, 10),
		emLine("and the second line of it.", 1, 688, 7, 10),
	})
	if len(paras) != 1 {
		t.Fatalf("got %d paragraphs, want 1: %v", len(paras), texts(paras))
	}
	if paras[0].EmSize != 10 {
		t.Errorf("merged paragraph EmSize = %v, want 10", paras[0].EmSize)
	}
}

func touchingBlocks(prevText string, prevFont, prevEm float64, nextText string, nextFont, nextEm float64) []idm.Block {
	prev := idm.Block{
		Kind: idm.KindParagraph, Text: prevText, Page: 1,
		BBox:     idm.Rect{X0: 72, Y0: 700, X1: 300, Y1: 700 + prevFont},
		FontSize: prevFont, EmSize: prevEm,
	}
	next := idm.Block{
		Kind: idm.KindParagraph, Text: nextText, Page: 1,
		BBox:     idm.Rect{X0: 300, Y0: 700, X1: 340, Y1: 700 + nextFont},
		FontSize: nextFont, EmSize: nextEm,
	}
	return []idm.Block{prev, next}
}

func TestMergeLargeGlyphTouchingShortBodyLineStaysBody(t *testing.T) {
	blocks := touchingBlocks("A body line that carries the sentence on.", 7, 10, "A", 7, 30)
	blocks = append(blocks, emLine("Another body line sets the em body size at ten.", 1, 650, 7, 10))
	paras := GroupParagraphs(blocks)
	if len(paras) != 2 {
		t.Fatalf("got %d paragraphs, want 2: %v", len(paras), texts(paras))
	}
	if paras[0].EmSize != 10 {
		t.Errorf("merged EmSize = %v, want 10 from the longer body side", paras[0].EmSize)
	}
	if paras[0].Kind == idm.KindHeading {
		t.Errorf("touching large glyph promoted the body line to a heading: %+v", paras[0])
	}
}

func TestMergeChapterLargerOneKeepsHeadingLevel(t *testing.T) {
	blocks := touchingBlocks("Chapter", 14, 16, "One", 14, 20)
	blocks = append(blocks, emLine("Body prose that sets the document body em at ten.", 1, 650, 7, 10))
	// Keep the two heading fragments on the same baseline and ascending in
	// size; same ink FontSize lets them merge as one heading line.
	blocks[0].BBox = idm.Rect{X0: 72, Y0: 700, X1: 200, Y1: 714}
	blocks[1].BBox = idm.Rect{X0: 200, Y0: 700, X1: 260, Y1: 714}
	paras := GroupParagraphs(blocks)
	if len(paras) != 2 {
		t.Fatalf("got %d paragraphs, want 2: %v", len(paras), texts(paras))
	}
	if paras[0].Kind != idm.KindHeading {
		t.Fatalf("merged heading not classified as heading: %+v", paras[0])
	}
	if paras[0].Level != 2 {
		t.Errorf("heading level = %d, want 2 (kept em 16 from the longer Chapter side)", paras[0].Level)
	}
}

func TestMergeDropCapDoesNotPromoteBody(t *testing.T) {
	blocks := touchingBlocks("T", 10, 30, "he body text continues after a large drop cap.", 7, 10)
	blocks = append(blocks, emLine("Another body line sets the em body size at ten.", 1, 650, 7, 10))
	paras := GroupParagraphs(blocks)
	if len(paras) != 2 {
		t.Fatalf("got %d paragraphs, want 2: %v", len(paras), texts(paras))
	}
	if paras[0].EmSize != 10 {
		t.Errorf("drop-cap paragraph EmSize = %v, want 10 from the longer body side", paras[0].EmSize)
	}
	if paras[0].Kind == idm.KindHeading {
		t.Errorf("drop cap promoted body paragraph to heading: %+v", paras[0])
	}
}

func TestGroupParagraphsPageWithoutTrustedEmKeepsInkHeadings(t *testing.T) {
	// Page 1 has no trusted em sizes at all (glyph metrics failed), so its
	// headings keep the old ink rule even though page 2 has trusted em sizes.
	paras := GroupParagraphs([]idm.Block{
		emLine("Chapter One", 1, 700, 20, 0),
		emLine("Body text sets the page's ink body size at ten points.", 1, 640, 10, 0),
		emLine("A second page of body prose set at em ten.", 2, 700, 7, 10),
	})
	var page1Heading bool
	for _, p := range paras {
		if p.Page == 1 && p.Text == "Chapter One" && p.Kind == idm.KindHeading {
			page1Heading = true
		}
	}
	if !page1Heading {
		t.Errorf("heading on page without trusted em was lost: %+v", paras)
	}
}

func TestMergeEmSizeIgnoresPieceOrder(t *testing.T) {
	pieces := []idm.Block{
		{Text: "AA", EmSize: 20}, {Text: "BB", EmSize: 10}, {Text: "C", EmSize: 10}, {Text: "DDDD"},
	}
	orders := [][]int{{0, 1, 2, 3}, {1, 2, 0, 3}, {2, 0, 3, 1}, {3, 0, 1, 2}}
	for _, order := range orders {
		first := pieces[order[0]]
		p := Paragraph{Text: first.Text, EmSize: first.EmSize}
		for _, i := range order[1:] {
			p = merge(p, pieces[i], nil)
		}
		if p.EmSize != 10 {
			t.Errorf("order %v: EmSize = %v, want 10, which covers the most runes", order, p.EmSize)
		}
	}
}
