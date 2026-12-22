package render

import (
	"strings"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

func listAside(id, role string) *idm.Aside {
	return &idm.Aside{ID: id, Kind: "summary", Title: "This box covers", Role: role}
}

func boxLine(text string, page int, y0, x0, size float64, aside *idm.Aside) idm.Block {
	return idm.Block{
		Kind: idm.KindParagraph, Text: text, Page: page,
		BBox:     idm.Rect{X0: x0, Y0: y0, X1: x0 + 240, Y1: y0 + size},
		FontSize: size, EmSize: size, Aside: aside,
	}
}

func TestStartsBulletAcceptsOnlyContractGlyphsAndSpacing(t *testing.T) {
	cases := []struct {
		name string
		text string
		want bool
	}{
		{"filled bullet", "• invented item", true},
		{"black circle", "● invented item", true},
		{"small square", "▪ invented item", true},
		{"black square", "■ invented item", true},
		{"white bullet", "◦ invented item", true},
		{"leading whitespace", "  • invented item", true},
		{"tab after glyph", "•\tinvented item", true},
		{"glued to word", "•word", false},
		{"middle dot", "· invented item", false},
		{"middle dot alone", "·", false},
		{"numbered dot", "1. invented item", false},
		{"numbered paren", "2) invented item", false},
		{"arrow", "→ invented item", false},
		{"em dash", "— invented item", false},
		{"en dash", "– invented item", false},
		{"hyphen", "- invented item", false},
		{"mid-sentence glyph", "Invented data include • one and • two in the middle.", false},
		{"glyph without text", "•", false},
		{"empty", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := startsBullet(tc.text); got != tc.want {
				t.Errorf("startsBullet(%q) = %v, want %v", tc.text, got, tc.want)
			}
		})
	}
}

func TestGroupParagraphsSplitsAsideBulletsAndJoinsContinuations(t *testing.T) {
	box := listAside("aside-1", "body")
	blocks := []idm.Block{
		boxLine("This box covers", 1, 560, 72, 10, listAside("aside-1", "title")),
		boxLine("• First invented item that", 1, 540, 72, 10, box),
		boxLine("wraps onto a second line.", 1, 528, 84, 10, box),
		boxLine("• Second invented item with", 1, 516, 72, 10, box),
		boxLine("a first wrapped line", 1, 504, 84, 10, box),
		boxLine("and a second wrapped line.", 1, 492, 84, 10, box),
		boxLine("• Third invented item.", 1, 480, 72, 10, box),
	}

	paras := GroupParagraphs(blocks)
	if len(paras) != 4 {
		t.Fatalf("got %d paragraphs, want title + 3 items: %v", len(paras), texts(paras))
	}
	if paras[0].ListItem != nil || paras[0].Text != "This box covers" || paras[0].Kind != idm.KindParagraph {
		t.Errorf("title paragraph = %+v", paras[0])
	}
	wantText := []string{
		"• First invented item that wraps onto a second line.",
		"• Second invented item with a first wrapped line and a second wrapped line.",
		"• Third invented item.",
	}
	wantX := []float64{84, 84, 0}
	for i, want := range wantText {
		p := paras[i+1]
		if p.Kind != idm.KindParagraph {
			t.Errorf("item %d kind = %q, want %q", i, p.Kind, idm.KindParagraph)
		}
		if p.Text != want {
			t.Errorf("item %d text = %q, want %q", i, p.Text, want)
		}
		if p.ListItem == nil {
			t.Fatalf("item %d has no ListItem", i)
		}
		if p.ListItem.Depth != 0 || p.ListItem.BulletX != 72 || p.ListItem.TextX != wantX[i] {
			t.Errorf("item %d ListItem = %+v, want Depth 0 BulletX 72 TextX %v",
				i, *p.ListItem, wantX[i])
		}
	}
	// The glyph stays in Paragraph.Text so text metrics do not change.
	if got := ParagraphText(paras); !strings.Contains(got, "• First invented item that") {
		t.Errorf("ParagraphText lost the bullet glyph: %q", got)
	}
}

func TestGroupParagraphsListContinuationSharesLearnedTextMargin(t *testing.T) {
	box := listAside("aside-1", "body")
	paras := GroupParagraphs([]idm.Block{
		boxLine("• Invented item whose wrapped", 1, 540, 72, 10, box),
		boxLine("continuation sets the text margin.", 1, 528, 84, 10, box),
		boxLine("another line within half a size.", 1, 516, 86, 10, box),
		boxLine("a line indented too far.", 1, 504, 92, 10, box),
	})
	if len(paras) != 2 {
		t.Fatalf("got %d paragraphs, want item + misaligned paragraph: %v", len(paras), texts(paras))
	}
	if paras[0].ListItem == nil || paras[0].ListItem.TextX != 84 {
		t.Errorf("item = %+v, want TextX 84", paras[0])
	}
	if want := "• Invented item whose wrapped continuation sets the text margin. another line within half a size."; paras[0].Text != want {
		t.Errorf("item text = %q, want %q", paras[0].Text, want)
	}
	if paras[1].ListItem != nil || paras[1].Text != "a line indented too far." {
		t.Errorf("too-far line = %+v, want plain paragraph", paras[1])
	}
}

func TestGroupParagraphsListEndsAtBulletMarginTrailingProse(t *testing.T) {
	box := listAside("aside-1", "body")
	paras := GroupParagraphs([]idm.Block{
		boxLine("• Only invented bullet item", 1, 540, 72, 10, box),
		boxLine("Trailing invented prose returns to the bullet margin.", 1, 528, 72, 10, box),
	})
	if len(paras) != 2 {
		t.Fatalf("got %d paragraphs, want item + trailing prose: %v", len(paras), texts(paras))
	}
	if paras[0].ListItem == nil || paras[0].Text != "• Only invented bullet item" {
		t.Errorf("item = %+v", paras[0])
	}
	if paras[1].ListItem != nil || paras[1].Text != "Trailing invented prose returns to the bullet margin." {
		t.Errorf("trailing prose = %+v, want plain paragraph", paras[1])
	}

	body, _ := structureRenderChapter(paras)
	want := "<ul class=\"bullets\">\n<li>Only invented bullet item</li>\n</ul>\n" +
		"<p>Trailing invented prose returns to the bullet margin.</p>\n"
	if !strings.Contains(body, want) {
		t.Errorf("trailing prose merged into list markup:\n%s", body)
	}
}

func TestGroupParagraphsTwoListsAroundInterveningProse(t *testing.T) {
	box := listAside("aside-1", "body")
	paras := GroupParagraphs([]idm.Block{
		boxLine("• First list item one.", 1, 540, 72, 10, box),
		boxLine("• First list item two.", 1, 528, 72, 10, box),
		boxLine("A line of invented prose between the lists.", 1, 516, 72, 10, box),
		boxLine("• Second list item one.", 1, 504, 72, 10, box),
		boxLine("• Second list item two.", 1, 492, 72, 10, box),
	})
	if len(paras) != 5 {
		t.Fatalf("got %d paragraphs, want 5: %v", len(paras), texts(paras))
	}
	for i := range paras {
		isItem := paras[i].ListItem != nil
		wantItem := i == 0 || i == 1 || i == 3 || i == 4
		if isItem != wantItem {
			t.Errorf("paragraph %d ListItem set = %v, want %v (%q)", i, isItem, wantItem, paras[i].Text)
		}
	}

	body, _ := structureRenderChapter(paras)
	want := "<ul class=\"bullets\">\n<li>First list item one.</li>\n<li>First list item two.</li>\n</ul>\n" +
		"<p>A line of invented prose between the lists.</p>\n" +
		"<ul class=\"bullets\">\n<li>Second list item one.</li>\n<li>Second list item two.</li>\n</ul>\n"
	if !strings.Contains(body, want) {
		t.Errorf("two lists around prose not rendered as expected:\n%s", body)
	}
}

func TestGroupParagraphsLeavesNonBulletMarkersAsProse(t *testing.T) {
	cases := []struct {
		name string
		text string
	}{
		{"glued glyph", "•word is not a marker"},
		{"middle dot", "· an invented item with a middle dot"},
		{"numbered dot", "1. an invented numbered item"},
		{"numbered paren", "2) another invented numbered item"},
		{"arrow", "→ an invented arrow item"},
		{"em dash", "— an invented em dash item"},
		{"mid-sentence glyph", "Invented data include • one and • two in the middle."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			box := listAside("aside-1", "body")
			paras := GroupParagraphs([]idm.Block{boxLine(tc.text, 1, 520, 72, 10, box)})
			if len(paras) != 1 {
				t.Fatalf("got %d paragraphs, want 1: %v", len(paras), texts(paras))
			}
			if paras[0].ListItem != nil {
				t.Fatalf("%q became a list item: %+v", tc.text, paras[0])
			}
			if paras[0].Kind != idm.KindParagraph {
				t.Errorf("%q kind = %q, want paragraph", tc.text, paras[0].Kind)
			}
			body, _ := structureRenderChapter(paras)
			if strings.Contains(body, "<ul") || strings.Contains(body, "<li") {
				t.Errorf("%q rendered as a list:\n%s", tc.text, body)
			}
			if want := "<p>" + escape(tc.text) + "</p>\n"; !strings.Contains(body, want) {
				t.Errorf("%q rendered without its original text %q:\n%s", tc.text, want, body)
			}
		})
	}
}

func TestStripBulletPreservesSpansAcrossOffsets(t *testing.T) {
	cases := []struct {
		name      string
		p         Paragraph
		wantText  string
		wantSpans []idm.Span
	}{
		{
			name:     "plain glyph",
			p:        Paragraph{Text: "• Invented plain item."},
			wantText: "Invented plain item.",
		},
		{
			name: "leading whitespace with spans not starting at cut",
			p: Paragraph{
				Text: "  • Use code here.",
				Spans: []idm.Span{
					{Text: "  "},
					{Text: "• Use "},
					{Text: "code", Mono: true},
					{Text: " here."},
				},
			},
			wantText: "Use code here.",
			wantSpans: []idm.Span{
				{Text: "Use "},
				{Text: "code", Mono: true},
				{Text: " here."},
			},
		},
		{
			name: "span straddles glyph and keeps style",
			p: Paragraph{
				Text: "• Entire item is linked.",
				Spans: []idm.Span{
					{Text: "• Entire item is linked.", Href: "https://example.test/item"},
				},
			},
			wantText: "Entire item is linked.",
			wantSpans: []idm.Span{
				{Text: "Entire item is linked.", Href: "https://example.test/item"},
			},
		},
		{
			name: "spans that do not describe text are dropped",
			p: Paragraph{
				Text:  "• Invented item.",
				Spans: []idm.Span{{Text: "different"}},
			},
			wantText: "Invented item.",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			text, spans := stripBullet(tc.p)
			if text != tc.wantText {
				t.Fatalf("text = %q, want %q", text, tc.wantText)
			}
			if len(tc.wantSpans) == 0 {
				if spans != nil {
					t.Errorf("spans = %+v, want nil", spans)
				}
				return
			}
			if len(spans) != len(tc.wantSpans) {
				t.Fatalf("spans = %+v, want %+v", spans, tc.wantSpans)
			}
			for i := range spans {
				if spans[i] != tc.wantSpans[i] {
					t.Errorf("span %d = %+v, want %+v", i, spans[i], tc.wantSpans[i])
				}
			}
			if spanText(spans) != text {
				t.Errorf("spans %+v do not describe %q", spans, text)
			}
		})
	}
}

func TestListXHTMLRendersInlineMarkupAndNoteRefs(t *testing.T) {
	items := []Paragraph{
		{
			Text: "• See code here.",
			Spans: []idm.Span{
				{Text: "• See "},
				{Text: "code", Mono: true},
				{Text: " here."},
			},
		},
		{
			Text: "  • Use link and note 1.",
			Spans: []idm.Span{
				{Text: "  "},
				{Text: "• Use "},
				{Text: "link", Href: "https://example.test/x"},
				{Text: " and note "},
				{Text: "1", Super: true},
				{Text: "."},
			},
		},
		{
			Text: "• Formula H2O.",
			Spans: []idm.Span{
				{Text: "• Formula H"},
				{Text: "2", Sub: true},
				{Text: "O."},
			},
		},
	}
	refs := map[int]*noteref{
		11: {marker: "1", noteID: "fn-1", refID: "ref-fn-1"},
	}
	resolve := func(href string) (string, bool) { return href, true }
	got := listXHTML(items, refs, 10, resolve)
	want := "<ul class=\"bullets\">\n" +
		"<li>See <code>code</code> here.</li>\n" +
		"<li>Use <a href=\"https://example.test/x\">link</a> and note " +
		"<a class=\"noteref\" epub:type=\"noteref\" role=\"doc-noteref\" id=\"ref-fn-1\" href=\"#fn-1\"><sup>1</sup></a>.</li>\n" +
		"<li>Formula H<sub>2</sub>O.</li>\n" +
		"</ul>\n"
	if got != want {
		t.Errorf("listXHTML =\n%s\nwant:\n%s", got, want)
	}
}

func TestHeadingSizeBulletStaysListItem(t *testing.T) {
	box := listAside("aside-1", "body")
	blocks := []idm.Block{
		line("Invented body prose establishes the twelve point size.", 1, 700, 712, 10),
		line("Another invented body line is separate from the first.", 1, 660, 672, 10),
		line("A third invented body line keeps the weighting stable.", 1, 620, 632, 10),
		boxLine("• Heading-size bullet item", 1, 500, 72, 20, box),
	}
	paras := GroupParagraphs(blocks)
	var item *Paragraph
	for i := range paras {
		if paras[i].ListItem != nil {
			item = &paras[i]
		}
	}
	if item == nil {
		t.Fatalf("heading-size bullet did not become a list item: %v", texts(paras))
	}
	if item.Kind != idm.KindParagraph || item.Level != 0 {
		t.Errorf("heading-size bullet was classified as %q level %d, want paragraph",
			item.Kind, item.Level)
	}
}

func TestHeadingStructuresSkipListItems(t *testing.T) {
	item := Paragraph{
		Kind: idm.KindParagraph, Text: "Invented Part", Page: 1,
		Box:      idm.Rect{X0: 72, Y0: 490, X1: 200, Y1: 500},
		FontSize: 10, ListItem: &ListItem{BulletX: 72},
	}
	if matchableKind(item) {
		t.Errorf("matchableKind accepted a list item")
	}

	entry := idm.OutlineEntry{Title: "Invented Part", Page: 1, Y: 500, Level: 1}
	if got := findOutlineMatch([]workItem{{p: item}}, entry); got != -1 {
		t.Errorf("findOutlineMatch matched a list item at %d, want -1", got)
	}

	out := ApplyOutlineHeadings([]Paragraph{item}, []idm.OutlineEntry{entry})
	if len(out) != 1 || out[0].Kind != idm.KindParagraph || out[0].ListItem == nil {
		t.Errorf("ApplyOutlineHeadings reclassified a list item: %+v", out)
	}

	// A list item next to a matched heading must not be consumed as the
	// section-number piece of a split heading.
	matched := Paragraph{
		Kind: idm.KindParagraph, Text: "Invented Part", Page: 1,
		Box:      idm.Rect{X0: 72, Y0: 490, X1: 200, Y1: 500},
		FontSize: 10,
	}
	numberItem := Paragraph{
		Kind: idm.KindParagraph, Text: "1", Page: 1,
		Box:      idm.Rect{X0: 40, Y0: 490, X1: 68, Y1: 500},
		FontSize: 10, ListItem: &ListItem{BulletX: 40},
	}
	out = ApplyOutlineHeadings([]Paragraph{matched, numberItem}, []idm.OutlineEntry{
		{Title: "1 Invented Part", Page: 1, Y: 500, Level: 1},
	})
	if len(out) != 2 {
		t.Fatalf("split heading consumed the list item: %+v", out)
	}
	if out[0].Kind != idm.KindHeading {
		t.Errorf("matched heading kind = %q, want heading", out[0].Kind)
	}
	if out[1].ListItem == nil || out[1].Kind != idm.KindParagraph || out[1].Text != "1" {
		t.Errorf("split sibling list item = %+v, want untouched item", out[1])
	}
}

func TestChapterListClosesBeforePageAnchor(t *testing.T) {
	box := listAside("aside-1", "body")
	mk := func(text string, page int) Paragraph {
		return Paragraph{
			Kind: idm.KindParagraph, Text: text, Page: page,
			Box:      idm.Rect{X0: 72, Y0: 500, X1: 300, Y1: 510},
			FontSize: 10, Aside: box, ListItem: &ListItem{BulletX: 72},
		}
	}
	body, pages := structureRenderChapter([]Paragraph{mk("• One", 1), mk("• Two", 2)})
	if len(pages) != 2 || pages[0] != 1 || pages[1] != 2 {
		t.Fatalf("pages = %v, want [1 2]", pages)
	}
	if strings.Count(body, "<ul class=\"bullets\">") != 2 || strings.Count(body, "</ul>") != 2 {
		t.Fatalf("list was not split across pages:\n%s", body)
	}
	firstClose := strings.Index(body, "</ul>")
	page2 := strings.Index(body, `id="page-2"`)
	secondOpen := -1
	if firstClose >= 0 {
		if idx := strings.Index(body[firstClose:], "<ul class=\"bullets\">"); idx >= 0 {
			secondOpen = firstClose + idx
		}
	}
	if firstClose < 0 || page2 < 0 || secondOpen < 0 || !(firstClose < page2 && page2 < secondOpen) {
		t.Errorf("page anchor not between the two lists (close %d, anchor %d, open %d):\n%s",
			firstClose, page2, secondOpen, body)
	}
}

func TestChapterListClosesBeforeSectionAnchor(t *testing.T) {
	box := listAside("aside-1", "body")
	mk := func(text string, y0 float64) Paragraph {
		return Paragraph{
			Kind: idm.KindParagraph, Text: text, Page: 1,
			Box:      idm.Rect{X0: 72, Y0: y0, X1: 300, Y1: y0 + 10},
			FontSize: 10, Aside: box, ListItem: &ListItem{BulletX: 72},
		}
	}
	paras := []Paragraph{mk("• One", 512), mk("• Two", 500)}
	sections := []section{{
		title: "Invented section", anchor: "sec-01", level: 2,
		startPage: 1, startY: 510,
	}}
	body, _ := structureRenderChapterSections(paras, sections)
	if strings.Count(body, "<ul class=\"bullets\">") != 2 || strings.Count(body, "</ul>") != 2 {
		t.Fatalf("list was not split at the section anchor:\n%s", body)
	}
	firstClose := strings.Index(body, "</ul>")
	anchor := strings.Index(body, `id="sec-01"`)
	secondOpen := -1
	if firstClose >= 0 {
		if idx := strings.Index(body[firstClose:], "<ul class=\"bullets\">"); idx >= 0 {
			secondOpen = firstClose + idx
		}
	}
	if firstClose < 0 || anchor < 0 || secondOpen < 0 || !(firstClose < anchor && anchor < secondOpen) {
		t.Errorf("section anchor not between the two lists (close %d, anchor %d, open %d):\n%s",
			firstClose, anchor, secondOpen, body)
	}
}

func TestChapterListRunsStopAtAsideBoundary(t *testing.T) {
	a1 := listAside("aside-1", "body")
	a2 := &idm.Aside{ID: "aside-2", Kind: "note", Title: "NOTE", Role: "body"}
	mk := func(text string, aside *idm.Aside) Paragraph {
		return Paragraph{
			Kind: idm.KindParagraph, Text: text, Page: 1,
			Box:      idm.Rect{X0: 72, Y0: 500, X1: 300, Y1: 510},
			FontSize: 10, Aside: aside, ListItem: &ListItem{BulletX: 72},
		}
	}
	body, _ := structureRenderChapter([]Paragraph{mk("• One", a1), mk("• Two", a2)})
	if strings.Count(body, "<ul class=\"bullets\">") != 2 || strings.Count(body, "<aside ") != 2 {
		t.Fatalf("aside boundary did not start a new list:\n%s", body)
	}
	if !strings.Contains(body, "</aside>\n<aside class=\"note\">\n<ul class=\"bullets\">\n<li>Two</li>") {
		t.Errorf("second aside/list order wrong:\n%s", body)
	}
}

func TestGroupParagraphsBulletsOutsideBodyAsideUnchanged(t *testing.T) {
	blocks := []idm.Block{
		boxLine("• First invented item.", 1, 540, 72, 10, nil),
		boxLine("• Second invented item.", 1, 528, 72, 10, nil),
	}
	paras := GroupParagraphs(blocks)
	if len(paras) != 1 {
		t.Fatalf("outside-aside bullets got %d paragraphs, want the merged prose paragraph: %v", len(paras), texts(paras))
	}
	if paras[0].ListItem != nil || paras[0].Text != "• First invented item. • Second invented item." {
		t.Errorf("outside-aside paragraph = %+v, want unchanged prose", paras[0])
	}
	body, _ := structureRenderChapter(paras)
	if strings.Contains(body, "<ul") {
		t.Errorf("outside-aside bullets rendered as a list:\n%s", body)
	}
	if !strings.Contains(body, "<p>• First invented item. • Second invented item.</p>") {
		t.Errorf("outside-aside bullets lost their glyphs:\n%s", body)
	}

	caption := &idm.Aside{ID: "aside-1", Kind: "note", Title: "NOTE", Role: "caption"}
	block := boxLine("• Caption-role bullet stays prose.", 1, 500, 72, 10, caption)
	paras = GroupParagraphs([]idm.Block{block})
	if len(paras) != 1 || paras[0].ListItem != nil || paras[0].Text != "• Caption-role bullet stays prose." {
		t.Errorf("non-body aside bullet = %+v, want plain prose", paras)
	}
}

func TestListNoteReferenceStaysOnMarkerAfterBulletStripped(t *testing.T) {
	t.Run("with spans", func(t *testing.T) {
		item := Paragraph{
			Kind: idm.KindParagraph, Page: 1,
			Text: "• Invented item note1 continues here.",
			Spans: []idm.Span{
				{Text: "• Invented item note"},
				{Text: "1", Super: true},
				{Text: " continues here."},
			},
			Box:      idm.Rect{X0: 72, Y0: 500, X1: 300, Y1: 510},
			FontSize: 10, ListItem: &ListItem{BulletX: 72},
		}
		note := Paragraph{
			Kind: idm.KindFootnote, Page: 1,
			Text: "1 Invented note text for the item.",
			Box:  idm.Rect{X0: 72, Y0: 400, X1: 300, Y1: 410}, FontSize: 8,
		}
		paras := []Paragraph{item, note}
		refs := chapterRefs(paras, chapterNotes(paras))
		if refs.inline[0] == nil {
			t.Fatal("chapterRefs did not locate the reference inside the list item")
		}
		body, _ := structureRenderChapter(paras)
		want := `<li>Invented item note<a class="noteref" epub:type="noteref" role="doc-noteref" id="ref-fn-1" href="#fn-1"><sup>1</sup></a> continues here.</li>`
		if !strings.Contains(body, want) {
			t.Errorf("note reference did not stay on its marker after bullet stripping:\n%s", body)
		}
	})

	t.Run("without spans", func(t *testing.T) {
		item := Paragraph{
			Kind: idm.KindParagraph, Page: 1,
			Text:     "• Invented item note1 continues here.",
			Box:      idm.Rect{X0: 72, Y0: 500, X1: 300, Y1: 510},
			FontSize: 10, ListItem: &ListItem{BulletX: 72},
		}
		refs := map[int]*noteref{0: {marker: "1", noteID: "fn-1", refID: "ref-fn-1"}}
		got := listXHTML([]Paragraph{item}, refs, 0, func(h string) (string, bool) { return h, true })
		want := "<ul class=\"bullets\">\n<li>Invented item note1 continues here.</li>\n</ul>\n"
		if got != want {
			t.Errorf("listXHTML without spans =\n%s\nwant:\n%s", got, want)
		}
		if strings.Contains(got, "noteref") {
			t.Errorf("without spans a reference attached to the wrong place:\n%s", got)
		}
	})
}
