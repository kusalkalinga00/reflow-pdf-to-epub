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

func TestGroupParagraphsBodyBulletsBecomeItemsAndNonBodyStayProse(t *testing.T) {
	blocks := []idm.Block{
		boxLine("• First invented item.", 1, 540, 72, 10, nil),
		boxLine("• Second invented item.", 1, 528, 72, 10, nil),
	}
	paras := GroupParagraphs(blocks)
	if len(paras) != 2 {
		t.Fatalf("body bullets got %d paragraphs, want two items: %v", len(paras), texts(paras))
	}
	for i, want := range []string{"• First invented item.", "• Second invented item."} {
		if paras[i].ListItem == nil || paras[i].ListItem.Depth != 0 || paras[i].Text != want {
			t.Errorf("body item %d = %+v, want Depth 0 item %q", i, paras[i], want)
		}
	}
	body, _ := structureRenderChapter(paras)
	want := "<ul class=\"bullets\">\n" +
		"<li>First invented item.</li>\n" +
		"<li>Second invented item.</li>\n" +
		"</ul>\n"
	if !strings.Contains(body, want) {
		t.Errorf("body bullets not rendered as a list:\n%s", body)
	}

	// A caption-role aside line is not body text: its bullet stays prose.
	caption := &idm.Aside{ID: "aside-1", Kind: "note", Title: "NOTE", Role: "caption"}
	block := boxLine("• Caption-role bullet stays prose.", 1, 500, 72, 10, caption)
	paras = GroupParagraphs([]idm.Block{block})
	if len(paras) != 1 || paras[0].ListItem != nil || paras[0].Text != "• Caption-role bullet stays prose." {
		t.Errorf("non-body aside bullet = %+v, want plain prose", paras)
	}

	// Bullets in kinds other than a paragraph stay as they are.
	for _, kind := range []idm.Kind{idm.KindHeading, idm.KindCaption, idm.KindFootnote, idm.KindList} {
		b := boxLine("• Non-paragraph bullet stays as it is.", 1, 500, 72, 10, nil)
		b.Kind = kind
		paras = GroupParagraphs([]idm.Block{b})
		if len(paras) != 1 || paras[0].ListItem != nil {
			t.Errorf("%s bullet became an item: %+v", kind, paras)
		}
	}

	// Monospace body bullets are listings, not list items.
	mono := boxLine("• Code-like bullet stays prose.", 1, 500, 72, 10, nil)
	mono.Mono = true
	paras = GroupParagraphs([]idm.Block{mono})
	if len(paras) != 1 || paras[0].ListItem != nil {
		t.Errorf("monospace bullet became an item: %+v", paras)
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

// bodyLine builds an invented paragraph line with explicit horizontal bounds
// so list tests can control column geometry.
func bodyLine(text string, page int, y0, x0, x1, size float64) idm.Block {
	return idm.Block{
		Kind: idm.KindParagraph, Text: text, Page: page,
		BBox:     idm.Rect{X0: x0, Y0: y0, X1: x1, Y1: y0 + size},
		FontSize: size, EmSize: size,
	}
}

func TestGroupParagraphsBodyListWrapsAndHyphenatedWord(t *testing.T) {
	paras := GroupParagraphs([]idm.Block{
		bodyLine("Invented lead-in prose before the list.", 1, 560, 72, 320, 10),
		bodyLine("• First invented item that", 1, 540, 72, 320, 10),
		bodyLine("wraps onto a second line.", 1, 528, 84, 320, 10),
		bodyLine("• Second invented item with an exam-", 1, 516, 72, 320, 10),
		bodyLine("ple hyphenated word.", 1, 504, 84, 320, 10),
	})
	if len(paras) != 3 {
		t.Fatalf("got %d paragraphs, want lead-in + two items: %v", len(paras), texts(paras))
	}
	if paras[0].ListItem != nil {
		t.Errorf("lead-in prose became an item: %+v", paras[0])
	}
	want := []struct {
		text  string
		textX float64
	}{
		{"• First invented item that wraps onto a second line.", 84},
		{"• Second invented item with an example hyphenated word.", 84},
	}
	for i, tc := range want {
		p := paras[i+1]
		if p.ListItem == nil || p.ListItem.Depth != 0 || p.ListItem.BulletX != 72 || p.ListItem.TextX != tc.textX {
			t.Errorf("item %d metadata = %+v, want Depth 0 BulletX 72 TextX %v", i, p.ListItem, tc.textX)
		}
		if p.Text != tc.text {
			t.Errorf("item %d text = %q, want %q", i, p.Text, tc.text)
		}
	}
	// The bullet glyphs stay in Paragraph.Text for text metrics.
	if got := ParagraphText(paras); !strings.Contains(got, "• First invented item") {
		t.Errorf("ParagraphText lost the bullet glyph: %q", got)
	}
	body, _ := structureRenderChapter(paras)
	wantBody := "<ul class=\"bullets\">\n" +
		"<li>First invented item that wraps onto a second line.</li>\n" +
		"<li>Second invented item with an example hyphenated word.</li>\n" +
		"</ul>\n"
	if !strings.Contains(body, wantBody) {
		t.Errorf("body list markup =\n%s\nwant:\n%s", body, wantBody)
	}
}

func TestGroupParagraphsBodyItemKeepsLinkAndCodeSpans(t *testing.T) {
	b := bodyLine("• Use code and link here.", 1, 540, 72, 320, 10)
	b.Spans = []idm.Span{
		{Text: "• Use "},
		{Text: "code", Mono: true},
		{Text: " and "},
		{Text: "link", Href: "https://example.test/item"},
		{Text: " here."},
	}
	paras := GroupParagraphs([]idm.Block{b})
	if len(paras) != 1 || paras[0].ListItem == nil {
		t.Fatalf("paragraph = %+v, want one list item", paras)
	}
	body, _ := structureRenderChapter(paras)
	want := "<li>Use <code>code</code> and <a href=\"https://example.test/item\">link</a> here.</li>\n"
	if !strings.Contains(body, want) {
		t.Errorf("inline spans lost in list item:\n%s\nwant %q", body, want)
	}
	if strings.Contains(body, "•") {
		t.Errorf("bullet glyph leaked into rendered item:\n%s", body)
	}
}

func TestGroupParagraphsNestedItemsAndReturnToDepthZero(t *testing.T) {
	paras := GroupParagraphs([]idm.Block{
		bodyLine("• Invented models are trained in steps:", 1, 540, 72, 320, 10),
		bodyLine("– First, an invented nested step wraps", 1, 528, 84, 320, 10),
		bodyLine("onto a second line.", 1, 516, 96, 320, 10),
		bodyLine("– Then, an invented nested step.", 1, 504, 84, 320, 10),
		bodyLine("• A later invented item returns to depth zero.", 1, 492, 72, 320, 10),
	})
	if len(paras) != 4 {
		t.Fatalf("got %d paragraphs, want parent + two nested + return: %v", len(paras), texts(paras))
	}
	wantDepths := []int{0, 1, 1, 0}
	wantBulletX := []float64{72, 84, 84, 72}
	for i, wantDepth := range wantDepths {
		p := paras[i]
		if p.ListItem == nil {
			t.Fatalf("paragraph %d is not an item: %q", i, p.Text)
		}
		if p.ListItem.Depth != wantDepth || p.ListItem.BulletX != wantBulletX[i] {
			t.Errorf("item %d = %+v, want Depth %d BulletX %v", i, *p.ListItem, wantDepth, wantBulletX[i])
		}
	}
	if paras[1].ListItem.TextX != 96 {
		t.Errorf("nested item text margin = %v, want 96", paras[1].ListItem.TextX)
	}
	if paras[1].Text != "– First, an invented nested step wraps onto a second line." {
		t.Errorf("nested text = %q", paras[1].Text)
	}
	if !strings.Contains(ParagraphText(paras), "– First, an invented nested step") {
		t.Errorf("ParagraphText lost the nested dash glyph")
	}
	body, _ := structureRenderChapter(paras)
	want := "<ul class=\"bullets\">\n" +
		"<li>Invented models are trained in steps:<ul class=\"bullets\"><li>First, an invented nested step wraps onto a second line.</li><li>Then, an invented nested step.</li></ul></li>\n" +
		"<li>A later invented item returns to depth zero.</li>\n" +
		"</ul>\n"
	if !strings.Contains(body, want) {
		t.Errorf("nested list markup =\n%s\nwant:\n%s", body, want)
	}
	if strings.Contains(body, "– First") || strings.Contains(body, "– Then") {
		t.Errorf("nested dash marker leaked into rendered item:\n%s", body)
	}
}

func TestGroupParagraphsDashLinesWithoutOpenItemStayProse(t *testing.T) {
	cases := []struct {
		name      string
		lines     []idm.Block
		wantItems int
	}{
		{"en dash alone", []idm.Block{
			bodyLine("– Invented dialogue line with no list above.", 1, 540, 84, 320, 10),
		}, 0},
		{"hyphen dialogue", []idm.Block{
			bodyLine("- Invented dialogue line said the speaker.", 1, 540, 72, 320, 10),
			bodyLine("– Another invented dialogue reply.", 1, 528, 72, 320, 10),
		}, 0},
		{"dash after item indented too little", []idm.Block{
			bodyLine("• Invented item stays one line.", 1, 540, 72, 320, 10),
			bodyLine("– Too close to the item bullet.", 1, 528, 74, 320, 10),
		}, 1},
		{"em dash attribution", []idm.Block{
			bodyLine("“An invented quotation closes here.”", 1, 540, 72, 320, 10),
			bodyLine("—An Invented Author, some invented book", 1, 528, 72, 320, 10),
		}, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			paras := GroupParagraphs(tc.lines)
			items := 0
			for _, p := range paras {
				if p.ListItem != nil {
					items++
				}
			}
			if items != tc.wantItems {
				t.Errorf("%s items = %d, want %d: %v", tc.name, items, tc.wantItems, texts(paras))
			}
			if tc.wantItems == 1 {
				if len(paras) != 2 || paras[1].ListItem != nil || paras[1].Text != "– Too close to the item bullet." {
					t.Errorf("under-indented dash did not stay its own prose paragraph: %+v", paras)
				}
			}
			body, _ := structureRenderChapter(paras)
			if tc.wantItems == 0 && (strings.Contains(body, "<ul") || strings.Contains(body, "<li")) {
				t.Errorf("%s rendered as a list:\n%s", tc.name, body)
			}
		})
	}
}

func TestGroupParagraphsIndentedProseAfterListStaysOwnParagraph(t *testing.T) {
	lines := []idm.Block{
		bodyLine("• Invented item that wraps", 1, 600, 72, 300, 10),
		bodyLine("onto a second line.", 1, 588, 84, 200, 10),
		bodyLine("A new invented prose paragraph starts", 1, 568, 84, 300, 10),
		bodyLine("at the column left margin and", 1, 556, 72, 300, 10),
		bodyLine("keeps its own lines together.", 1, 544, 72, 300, 10),
	}
	paras := GroupParagraphs(lines)
	if len(paras) != 2 {
		t.Fatalf("got %d paragraphs, want item + prose: %v", len(paras), texts(paras))
	}
	if paras[0].ListItem == nil || paras[0].Text != "• Invented item that wraps onto a second line." {
		t.Errorf("item = %+v", paras[0])
	}
	if paras[1].ListItem != nil {
		t.Fatalf("indented prose was swallowed into the item: %+v", paras[1])
	}
	want := "A new invented prose paragraph starts at the column left margin and keeps its own lines together."
	if paras[1].Text != want {
		t.Errorf("prose text = %q, want %q", paras[1].Text, want)
	}
	body, _ := structureRenderChapter(paras)
	if !strings.Contains(body, "</ul>\n<p>A new invented prose paragraph starts") {
		t.Errorf("prose did not stay its own paragraph after the list:\n%s", body)
	}
}

func TestGroupParagraphsBodyMidLineGlyphStaysProse(t *testing.T) {
	paras := GroupParagraphs([]idm.Block{
		bodyLine("Invented data include • one and • two in the middle.", 1, 540, 72, 320, 10),
	})
	if len(paras) != 1 || paras[0].ListItem != nil {
		t.Fatalf("mid-line glyph became a list item: %+v", paras)
	}
	body, _ := structureRenderChapter(paras)
	if strings.Contains(body, "<ul") {
		t.Errorf("mid-line glyph rendered a list:\n%s", body)
	}
	if !strings.Contains(body, "Invented data include • one and • two in the middle.") {
		t.Errorf("mid-line glyph text changed:\n%s", body)
	}
}

func TestGroupParagraphsBulletHeadingMatchedByOutlineStaysHeading(t *testing.T) {
	b := bodyLine("• Invented Part", 1, 700, 72, 320, 20)
	b.EmSize = 20
	body := bodyLine("Invented body prose sets the twelve point reading size.", 1, 650, 72, 320, 10)
	body.EmSize = 10
	doc := idm.Document{
		Blocks: []idm.Block{b, body},
		Outline: []idm.OutlineEntry{{
			Title: "Invented Part", Page: 1, Level: 1, Y: 720,
		}},
	}
	paras := BuildParagraphs(doc)
	if len(paras) != 2 {
		t.Fatalf("got %d paragraphs, want heading + body: %v", len(paras), texts(paras))
	}
	if paras[0].Kind != idm.KindHeading || paras[0].Level != 1 || paras[0].ListItem != nil {
		t.Errorf("bullet heading = %+v, want heading level 1 without list item", paras[0])
	}
	if paras[1].Kind != idm.KindParagraph {
		t.Errorf("body paragraph = %+v, want prose", paras[1])
	}
	rendered, _ := structureRenderChapter(paras)
	if !strings.Contains(rendered, "<h1>• Invented Part</h1>") {
		t.Errorf("bullet heading not rendered as heading:\n%s", rendered)
	}
	if strings.Contains(rendered, "<ul") {
		t.Errorf("bullet heading became a list:\n%s", rendered)
	}
}

func TestGroupParagraphsListInterruptedByCodeFigureOrTable(t *testing.T) {
	for _, kind := range []idm.Kind{idm.KindCode, idm.KindFigure, idm.KindTable} {
		t.Run(string(kind), func(t *testing.T) {
			blocker := idm.Block{
				Kind: kind, Page: 1, Text: "x = 1",
				BBox: idm.Rect{X0: 72, Y0: 570, X1: 320, Y1: 590}, FontSize: 10,
			}
			switch kind {
			case idm.KindCode:
				blocker.Mono = true
			case idm.KindFigure:
				blocker.Image = &idm.Image{Data: []byte("png"), MediaType: "image/png"}
			case idm.KindTable:
				blocker.Table = &idm.TableGrid{Cells: [][]string{{"one", "two"}}}
			}
			paras := GroupParagraphs([]idm.Block{
				bodyLine("• Invented item before the interruption.", 1, 600, 72, 320, 10),
				blocker,
				bodyLine("• Invented item after the interruption.", 1, 550, 72, 320, 10),
			})
			if len(paras) != 3 {
				t.Fatalf("got %d paragraphs, want item + %s + item: %v", len(paras), kind, texts(paras))
			}
			if paras[0].ListItem == nil || paras[1].ListItem != nil || paras[2].ListItem == nil {
				t.Errorf("interrupted list items = %+v, want items around %s", paras, kind)
			}
			body, _ := structureRenderChapter(paras)
			if strings.Count(body, "<ul class=\"bullets\">") != 2 || strings.Count(body, "</ul>") != 2 {
				t.Errorf("%s did not split the list into two:\n%s", kind, body)
			}
		})
	}
}

func TestGroupParagraphsBodyListAcrossPageBreakAndContinuationPageRule(t *testing.T) {
	paras := GroupParagraphs([]idm.Block{
		bodyLine("• Invented last item on page one.", 1, 120, 72, 320, 10),
		bodyLine("• Invented first item on page two.", 2, 700, 72, 320, 10),
	})
	if len(paras) != 2 || paras[0].ListItem == nil || paras[1].ListItem == nil {
		t.Fatalf("across-page items = %+v, want two items", paras)
	}
	body, pages := structureRenderChapter(paras)
	if len(pages) != 2 || pages[0] != 1 || pages[1] != 2 {
		t.Fatalf("pages = %v, want [1 2]", pages)
	}
	if strings.Count(body, "<ul class=\"bullets\">") != 2 || strings.Count(body, "</ul>") != 2 {
		t.Fatalf("list was not split across the page break:\n%s", body)
	}
	closeFirst := strings.Index(body, "</ul>")
	anchor := strings.Index(body, `id="page-2"`)
	openSecond := -1
	if closeFirst >= 0 {
		if idx := strings.Index(body[closeFirst:], "<ul class=\"bullets\">"); idx >= 0 {
			openSecond = closeFirst + idx
		}
	}
	if closeFirst < 0 || anchor < 0 || openSecond < 0 || !(closeFirst < anchor && anchor < openSecond) {
		t.Errorf("page anchor is not outside the lists:\n%s", body)
	}

	// Paragraphs do not merge across pages today, so an item's continuation
	// on the next page stays its own paragraph without losing text.
	continued := GroupParagraphs([]idm.Block{
		bodyLine("• Invented item starts on page one and", 1, 120, 72, 320, 10),
		bodyLine("continues on page two.", 2, 700, 84, 320, 10),
	})
	if len(continued) != 2 {
		t.Fatalf("across-page continuation got %d paragraphs, want 2: %v", len(continued), texts(continued))
	}
	if continued[0].ListItem == nil || continued[1].ListItem != nil {
		t.Errorf("across-page continuation paragraphs = %+v, want item + plain continuation", continued)
	}
	if got := ParagraphText(continued); !strings.Contains(got, "starts on page one and") || !strings.Contains(got, "continues on page two.") {
		t.Errorf("across-page continuation lost text: %q", got)
	}
}

func TestGroupParagraphsDescenderGapDoesNotCutItem(t *testing.T) {
	paras := GroupParagraphs([]idm.Block{
		bodyLine("• Invented item opens and", 1, 560, 72, 300, 10),
		bodyLine("Ends here.", 1, 548, 84, 150, 10),
		bodyLine("a third invented item line with descenders", 1, 534, 84, 300, 10),
		bodyLine("Next invented paragraph line one.", 1, 524, 72, 300, 10),
		bodyLine("Next invented paragraph line two.", 1, 512, 72, 300, 10),
	})
	if len(paras) != 2 {
		t.Fatalf("got %d paragraphs, want item + paragraph: %v", len(paras), texts(paras))
	}
	wantItem := "• Invented item opens and Ends here. a third invented item line with descenders"
	if paras[0].ListItem == nil || paras[0].Text != wantItem {
		t.Errorf("item = %+v, want %q", paras[0], wantItem)
	}
	if paras[1].ListItem != nil || paras[1].Text != "Next invented paragraph line one. Next invented paragraph line two." {
		t.Errorf("paragraph = %+v", paras[1])
	}
}

func TestGroupParagraphsSingleLineItemDoesNotSwallowIndentedProse(t *testing.T) {
	paras := GroupParagraphs([]idm.Block{
		bodyLine("• Short single-line invented item.", 1, 560, 72, 180, 10),
		bodyLine("Invented prose paragraph first line", 1, 548, 84, 300, 10),
		bodyLine("and its second line at the margin.", 1, 536, 72, 300, 10),
	})
	if len(paras) != 2 {
		t.Fatalf("got %d paragraphs, want item + paragraph: %v", len(paras), texts(paras))
	}
	if paras[0].ListItem == nil || paras[0].Text != "• Short single-line invented item." {
		t.Errorf("item = %+v, want single-line item", paras[0])
	}
	if paras[1].ListItem != nil || paras[1].Text != "Invented prose paragraph first line and its second line at the margin." {
		t.Errorf("prose paragraph = %+v", paras[1])
	}
}

func TestGroupParagraphsOneLineIndentedParagraphAfterList(t *testing.T) {
	paras := GroupParagraphs([]idm.Block{
		bodyLine("A separate invented lead-in above the list.", 1, 632, 72, 300, 10),
		bodyLine("• Invented item that wraps", 1, 620, 72, 300, 10),
		bodyLine("and closes here.", 1, 608, 84, 180, 10),
		bodyLine("A one-line invented paragraph after the list.", 1, 588, 84, 300, 10),
	})
	if len(paras) != 3 {
		t.Fatalf("got %d paragraphs, want lead-in + item + one-line paragraph: %v", len(paras), texts(paras))
	}
	if paras[1].ListItem == nil || paras[1].Text != "• Invented item that wraps and closes here." {
		t.Errorf("item = %+v", paras[1])
	}
	if paras[2].ListItem != nil || paras[2].Text != "A one-line invented paragraph after the list." {
		t.Errorf("one-line paragraph = %+v", paras[2])
	}
}

func TestGroupParagraphsSentenceCloseRequiredForListExit(t *testing.T) {
	paras := GroupParagraphs([]idm.Block{
		bodyLine("• Invented item continues mid-sentence and", 1, 600, 72, 200, 10),
		bodyLine("wraps with a larger invented gap.", 1, 580, 84, 300, 10),
		bodyLine("A normal invented line below one.", 1, 568, 72, 300, 10),
		bodyLine("A normal invented line below two.", 1, 556, 72, 300, 10),
		bodyLine("A normal invented line below three.", 1, 544, 72, 300, 10),
	})
	if len(paras) != 2 {
		t.Fatalf("got %d paragraphs, want item + paragraph: %v", len(paras), texts(paras))
	}
	if paras[0].ListItem == nil || paras[0].Text != "• Invented item continues mid-sentence and wraps with a larger invented gap." {
		t.Errorf("item was cut mid-sentence: %+v", paras[0])
	}
}

func TestGroupParagraphsShortRightEdgeRequiredForListExit(t *testing.T) {
	paras := GroupParagraphs([]idm.Block{
		bodyLine("• Invented item that fills the full column width.", 1, 600, 72, 300, 10),
		bodyLine("wraps to a second line with a larger gap.", 1, 580, 84, 300, 10),
		bodyLine("A normal invented line below one.", 1, 568, 72, 300, 10),
		bodyLine("A normal invented line below two.", 1, 556, 72, 300, 10),
		bodyLine("A normal invented line below three.", 1, 544, 72, 300, 10),
	})
	if len(paras) != 2 {
		t.Fatalf("got %d paragraphs, want item + paragraph: %v", len(paras), texts(paras))
	}
	if paras[0].ListItem == nil || paras[0].Text != "• Invented item that fills the full column width. wraps to a second line with a larger gap." {
		t.Errorf("full-width item line was cut: %+v", paras[0])
	}
}

func TestListXHTMLNestedItemUsesBaseOffsetForNoteReference(t *testing.T) {
	items := []Paragraph{
		{
			Kind: idm.KindParagraph, Text: "• Parent invented item.", Page: 1,
			Box:      idm.Rect{X0: 72, Y0: 500, X1: 300, Y1: 510},
			FontSize: 10, ListItem: &ListItem{Depth: 0, BulletX: 72},
		},
		{
			Kind: idm.KindParagraph, Text: "– Nested invented item notes 1.", Page: 1,
			Spans: []idm.Span{
				{Text: "– Nested invented item notes "},
				{Text: "1", Super: true},
				{Text: "."},
			},
			Box:      idm.Rect{X0: 84, Y0: 488, X1: 300, Y1: 498},
			FontSize: 10, ListItem: &ListItem{Depth: 1, BulletX: 84},
		},
	}
	refs := map[int]*noteref{
		11: {marker: "1", noteID: "fn-1", refID: "ref-fn-1"},
	}
	got := listXHTML(items, refs, 10, func(href string) (string, bool) { return href, true })
	want := "<ul class=\"bullets\">\n" +
		"<li>Parent invented item.<ul class=\"bullets\"><li>Nested invented item notes " +
		"<a class=\"noteref\" epub:type=\"noteref\" role=\"doc-noteref\" id=\"ref-fn-1\" href=\"#fn-1\"><sup>1</sup></a>.</li></ul></li>\n" +
		"</ul>\n"
	if got != want {
		t.Errorf("nested item note reference =\n%s\nwant:\n%s", got, want)
	}
}

func TestChapterListRunStartingAtNestedItemAfterAnchor(t *testing.T) {
	parent := Paragraph{
		Kind: idm.KindParagraph, Text: "• Parent invented item.", Page: 1,
		Box:      idm.Rect{X0: 72, Y0: 500, X1: 300, Y1: 510},
		FontSize: 10, ListItem: &ListItem{Depth: 0, BulletX: 72},
	}
	childOnPage2 := parent
	childOnPage2.Text = "– Nested invented item on page two."
	childOnPage2.Page = 2
	childOnPage2.Box = idm.Rect{X0: 84, Y0: 700, X1: 300, Y1: 710}
	childOnPage2.ListItem = &ListItem{Depth: 1, BulletX: 84}

	body, pages := structureRenderChapter([]Paragraph{parent, childOnPage2})
	if len(pages) != 2 || pages[0] != 1 || pages[1] != 2 {
		t.Fatalf("pages = %v, want [1 2]", pages)
	}
	if strings.Count(body, "<ul class=\"bullets\">") != 2 || strings.Count(body, "</ul>") != 2 {
		t.Fatalf("run starting at Depth 1 rendered a stray nested list:\n%s", body)
	}
	if !strings.Contains(body, "</ul>\n<span id=\"page-2\"") ||
		!strings.Contains(body, "<ul class=\"bullets\">\n<li>Nested invented item on page two.</li>\n</ul>") {
		t.Errorf("Depth 1 run after page anchor is malformed:\n%s", body)
	}

	childAfterSection := childOnPage2
	childAfterSection.Page = 1
	childAfterSection.Box = idm.Rect{X0: 84, Y0: 488, X1: 300, Y1: 498}
	sections := []section{{
		title: "Invented section", anchor: "sec-01", level: 2,
		startPage: 1, startY: 497,
	}}
	body, _ = structureRenderChapterSections([]Paragraph{parent, childAfterSection}, sections)
	if strings.Count(body, "<ul class=\"bullets\">") != 2 || strings.Count(body, "</ul>") != 2 {
		t.Fatalf("run starting at Depth 1 after a section anchor rendered a stray nested list:\n%s", body)
	}
	if !strings.Contains(body, "</ul>\n<span id=\"sec-01\"></span>\n<ul class=\"bullets\">\n<li>Nested invented item on page two.</li>\n</ul>") {
		t.Errorf("Depth 1 run after section anchor is malformed:\n%s", body)
	}
}

func TestGroupParagraphsParentContinuationAfterNestedItem(t *testing.T) {
	paras := GroupParagraphs([]idm.Block{
		bodyLine("• Parent invented item.", 1, 600, 72, 300, 10),
		bodyLine("– Nested invented item.", 1, 588, 84, 300, 10),
		bodyLine("Parent invented continuation line.", 1, 576, 84, 300, 10),
	})
	if len(paras) != 3 {
		t.Fatalf("got %d paragraphs, want parent + nested + continuation: %v", len(paras), texts(paras))
	}
	if paras[0].ListItem == nil || paras[0].ListItem.Depth != 0 || paras[0].Text != "• Parent invented item." {
		t.Errorf("parent = %+v", paras[0])
	}
	if paras[1].ListItem == nil || paras[1].ListItem.Depth != 1 || paras[1].Text != "– Nested invented item." {
		t.Errorf("nested = %+v", paras[1])
	}
	if paras[2].ListItem != nil || paras[2].Text != "Parent invented continuation line." {
		t.Errorf("continuation = %+v, want own paragraph after the list", paras[2])
	}
	got := ParagraphText(paras)
	want := "• Parent invented item. – Nested invented item. Parent invented continuation line."
	if got != want {
		t.Errorf("text = %q, want %q (no loss, order kept)", got, want)
	}
	body, _ := structureRenderChapter(paras)
	wantBody := "<ul class=\"bullets\">\n" +
		"<li>Parent invented item.<ul class=\"bullets\"><li>Nested invented item.</li></ul></li>\n" +
		"</ul>\n<p>Parent invented continuation line.</p>\n"
	if !strings.Contains(body, wantBody) {
		t.Errorf("parent continuation markup =\n%s\nwant:\n%s", body, wantBody)
	}
}

func TestGroupParagraphsSingleLineItemWithNormalWrapStaysItem(t *testing.T) {
	paras := GroupParagraphs([]idm.Block{
		bodyLine("• Invented single-line item ends its sentence here.", 1, 560, 72, 180, 10),
		bodyLine("Its normal wrapped line continues the same item.", 1, 548, 84, 300, 10),
	})
	if len(paras) != 1 {
		t.Fatalf("got %d paragraphs, want one wrapped item: %v", len(paras), texts(paras))
	}
	want := "• Invented single-line item ends its sentence here. Its normal wrapped line continues the same item."
	if paras[0].ListItem == nil || paras[0].Text != want {
		t.Errorf("wrapped single-line item = %+v, want %q", paras[0], want)
	}
}

func TestGroupParagraphsInItemGapBeatsSparsePageMedian(t *testing.T) {
	paras := GroupParagraphs([]idm.Block{
		bodyLine("• Invented item opens here,", 1, 600, 72, 300, 10),
		bodyLine("ends its sentence.", 1, 588, 84, 180, 10),
		bodyLine("Invented one-line paragraph after item.", 1, 568, 84, 300, 10),
	})
	if len(paras) != 2 {
		t.Fatalf("got %d paragraphs, want item + paragraph: %v", len(paras), texts(paras))
	}
	if paras[0].ListItem == nil || paras[0].Text != "• Invented item opens here, ends its sentence." {
		t.Errorf("item = %+v", paras[0])
	}
	if paras[1].ListItem != nil || paras[1].Text != "Invented one-line paragraph after item." {
		t.Errorf("paragraph = %+v", paras[1])
	}
}

func TestGroupParagraphsFixedPitchExitsWithoutPagePitch(t *testing.T) {
	paras := GroupParagraphs([]idm.Block{
		bodyLine("• Invented item closes its sentence.", 1, 600, 72, 180, 10),
		bodyLine("Invented one-line paragraph after a clear gap.", 1, 580, 84, 300, 10),
	})
	if len(paras) != 2 {
		t.Fatalf("got %d paragraphs, want item + paragraph: %v", len(paras), texts(paras))
	}
	if paras[0].ListItem == nil || paras[0].Text != "• Invented item closes its sentence." {
		t.Errorf("item = %+v", paras[0])
	}
	if paras[1].ListItem != nil || paras[1].Text != "Invented one-line paragraph after a clear gap." {
		t.Errorf("paragraph = %+v", paras[1])
	}
}

func TestGroupParagraphsTwelvePointItemIgnoresTenPointPagePitch(t *testing.T) {
	paras := GroupParagraphs([]idm.Block{
		bodyLine("A long invented ten point prose line one.", 1, 700, 72, 300, 10),
		bodyLine("A long invented ten point prose line two.", 1, 688, 72, 300, 10),
		bodyLine("A long invented ten point prose line three.", 1, 676, 72, 300, 10),
		bodyLine("A long invented ten point prose line four.", 1, 664, 72, 300, 10),
		bodyLine("• Invented twelve point item ends here.", 1, 652, 72, 200, 12),
		bodyLine("Invented item continuation with a gap nineteen.", 1, 633, 84, 300, 12),
		bodyLine("More invented item text at a normal gap.", 1, 621, 84, 300, 12),
	})
	if len(paras) != 2 {
		t.Fatalf("got %d paragraphs, want prose + item: %v", len(paras), texts(paras))
	}
	if paras[0].ListItem != nil {
		t.Errorf("ten point prose became an item: %+v", paras[0])
	}
	want := "• Invented twelve point item ends here. Invented item continuation with a gap nineteen. More invented item text at a normal gap."
	if paras[1].ListItem == nil || paras[1].Text != want {
		t.Errorf("twelve point item = %+v, want %q", paras[1], want)
	}
}

func TestGroupParagraphsPagePitchUsedWhenItemMatchesBodySize(t *testing.T) {
	paras := GroupParagraphs([]idm.Block{
		bodyLine("An invented ten point prose line one.", 1, 700, 72, 300, 10),
		bodyLine("An invented ten point prose line two.", 1, 684, 72, 300, 10),
		bodyLine("An invented ten point prose line three.", 1, 668, 72, 300, 10),
		bodyLine("An invented ten point prose line four.", 1, 652, 72, 300, 10),
		bodyLine("• Invented item closes its sentence.", 1, 636, 72, 200, 10),
		bodyLine("Continuation line with a gap nineteen.", 1, 617, 84, 300, 10),
		bodyLine("Another continuation line at normal pitch.", 1, 601, 84, 300, 10),
	})
	if len(paras) != 2 {
		t.Fatalf("got %d paragraphs, want prose + item: %v", len(paras), texts(paras))
	}
	want := "• Invented item closes its sentence. Continuation line with a gap nineteen. Another continuation line at normal pitch."
	if paras[1].ListItem == nil || paras[1].Text != want {
		t.Errorf("item = %+v, want %q", paras[1], want)
	}
}

func TestGroupParagraphsSmallestInItemGapBeatsPagePitch(t *testing.T) {
	paras := GroupParagraphs([]idm.Block{
		bodyLine("• Invented item opens with a full first line", 1, 600, 72, 300, 10),
		bodyLine("ends its sentence here.", 1, 588, 84, 180, 10),
		bodyLine("Invented prose paragraph first line after item.", 1, 568, 84, 300, 10),
		bodyLine("Invented prose paragraph second line.", 1, 552, 72, 300, 10),
		bodyLine("Invented prose paragraph third line.", 1, 536, 72, 300, 10),
		bodyLine("Invented prose paragraph fourth line.", 1, 520, 72, 300, 10),
	})
	if len(paras) != 2 {
		t.Fatalf("got %d paragraphs, want item + paragraph: %v", len(paras), texts(paras))
	}
	if paras[0].ListItem == nil || paras[0].Text != "• Invented item opens with a full first line ends its sentence here." {
		t.Errorf("item = %+v", paras[0])
	}
	want := "Invented prose paragraph first line after item. Invented prose paragraph second line. Invented prose paragraph third line. Invented prose paragraph fourth line."
	if paras[1].ListItem != nil || paras[1].Text != want {
		t.Errorf("paragraph = %+v, want %q", paras[1], want)
	}
}

func TestGroupParagraphsRightColumnSingleLineItemDoesNotSwallowProse(t *testing.T) {
	left := bodyLine("Left-column invented prose line.", 1, 560, 72, 480, 10)
	item := bodyLine("• Right-column invented item ends here.", 1, 560, 332, 430, 10)
	item.Column = 1
	p1 := bodyLine("Right-column invented paragraph first line", 1, 548, 344, 500, 10)
	p1.Column = 1
	p2 := bodyLine("returns to the right-column left margin.", 1, 536, 332, 500, 10)
	p2.Column = 1
	paras := GroupParagraphs([]idm.Block{left, item, p1, p2})
	if len(paras) != 3 {
		t.Fatalf("got %d paragraphs, want left prose + item + right paragraph: %v", len(paras), texts(paras))
	}
	if paras[1].ListItem == nil || paras[1].Text != "• Right-column invented item ends here." {
		t.Errorf("right-column item = %+v", paras[1])
	}
	if paras[2].ListItem != nil || paras[2].Text != "Right-column invented paragraph first line returns to the right-column left margin." {
		t.Errorf("right-column paragraph = %+v", paras[2])
	}
}

func TestGroupParagraphsBoxSingleLineItemDoesNotSwallowBoxProse(t *testing.T) {
	body := bodyLine("Body prose on the shared page.", 1, 560, 72, 300, 10)
	box := listAside("aside-1", "body")
	item := bodyLine("• Box invented item ends here.", 1, 560, 105, 180, 10)
	item.Aside = box
	p1 := bodyLine("Box invented paragraph first line", 1, 548, 117, 300, 10)
	p1.Aside = box
	p2 := bodyLine("Box invented paragraph second line", 1, 536, 105, 300, 10)
	p2.Aside = box
	paras := GroupParagraphs([]idm.Block{body, item, p1, p2})
	if len(paras) != 3 {
		t.Fatalf("got %d paragraphs, want body + item + box paragraph: %v", len(paras), texts(paras))
	}
	if paras[1].ListItem == nil || paras[1].Text != "• Box invented item ends here." {
		t.Errorf("box item = %+v", paras[1])
	}
	if paras[2].ListItem != nil || paras[2].Text != "Box invented paragraph first line Box invented paragraph second line" {
		t.Errorf("box paragraph = %+v", paras[2])
	}
}

func TestGroupParagraphsWrappedItemInRightColumnNotCut(t *testing.T) {
	left := bodyLine("Left-column invented prose line.", 1, 560, 72, 550, 10)
	item1 := bodyLine("• Right-column invented item opens and", 1, 560, 332, 430, 10)
	item1.Column = 1
	item2 := bodyLine("Ends here.", 1, 548, 344, 430, 10)
	item2.Column = 1
	item3 := bodyLine("third right-column item line.", 1, 528, 344, 430, 10)
	item3.Column = 1
	next := bodyLine("Following right-column paragraph line.", 1, 516, 332, 430, 10)
	next.Column = 1
	paras := GroupParagraphs([]idm.Block{left, item1, item2, item3, next})
	if len(paras) != 3 {
		t.Fatalf("got %d paragraphs, want left prose + item + paragraph: %v", len(paras), texts(paras))
	}
	want := "• Right-column invented item opens and Ends here. third right-column item line."
	if paras[1].ListItem == nil || paras[1].Text != want {
		t.Errorf("right-column wrapped item = %+v, want %q", paras[1], want)
	}
	if paras[2].ListItem != nil || paras[2].Text != "Following right-column paragraph line." {
		t.Errorf("following right-column paragraph = %+v", paras[2])
	}
}

func TestGroupParagraphsWrappedItemInBoxNotCut(t *testing.T) {
	body := bodyLine("Body prose on the shared page runs wide.", 1, 600, 72, 550, 10)
	box := listAside("aside-1", "body")
	item1 := bodyLine("• Box invented item opens and", 1, 560, 105, 300, 10)
	item1.Aside = box
	item2 := bodyLine("Ends here.", 1, 548, 117, 300, 10)
	item2.Aside = box
	item3 := bodyLine("third box item line.", 1, 528, 117, 300, 10)
	item3.Aside = box
	next := bodyLine("Box invented paragraph after item.", 1, 516, 105, 300, 10)
	next.Aside = box
	paras := GroupParagraphs([]idm.Block{body, item1, item2, item3, next})
	if len(paras) != 3 {
		t.Fatalf("got %d paragraphs, want body + item + box paragraph: %v", len(paras), texts(paras))
	}
	want := "• Box invented item opens and Ends here. third box item line."
	if paras[1].ListItem == nil || paras[1].Text != want {
		t.Errorf("box wrapped item = %+v, want %q", paras[1], want)
	}
	if paras[2].ListItem != nil || paras[2].Text != "Box invented paragraph after item." {
		t.Errorf("box paragraph = %+v", paras[2])
	}
}

func TestGroupParagraphsSameBaselineFragmentStaysWithItem(t *testing.T) {
	paras := GroupParagraphs([]idm.Block{
		bodyLine("• Invented item ends here!", 1, 600, 72, 180, 10),
		bodyLine("Same-baseline continued fragment.", 1, 600, 180, 300, 10),
		bodyLine("Following invented paragraph line.", 1, 588, 72, 300, 10),
	})
	if len(paras) != 2 {
		t.Fatalf("got %d paragraphs, want item + paragraph: %v", len(paras), texts(paras))
	}
	want := "• Invented item ends here!Same-baseline continued fragment."
	if paras[0].ListItem == nil || paras[0].Text != want {
		t.Errorf("item with same-baseline fragment = %+v, want %q", paras[0], want)
	}
	if paras[1].ListItem != nil || paras[1].Text != "Following invented paragraph line." {
		t.Errorf("following paragraph = %+v", paras[1])
	}
}

func TestGroupParagraphsShortFirstLineKeepsItsContinuation(t *testing.T) {
	for _, lead := range []string{"• Read the invented manual:", "• Read the invented manual."} {
		paras := GroupParagraphs([]idm.Block{
			bodyLine("Invented lead-in prose before the list.", 1, 620, 72, 400, 10),
			bodyLine(lead, 1, 600, 72, 250, 10),
			bodyLine("https://example.test/invented/manual", 1, 588, 84, 300, 10),
			bodyLine("An invented paragraph follows the item.", 1, 568, 72, 400, 10),
			bodyLine("Its second line returns to the left margin.", 1, 556, 72, 400, 10),
		})
		if len(paras) != 3 || paras[1].ListItem == nil ||
			paras[1].Text != lead+" https://example.test/invented/manual" {
			t.Errorf("item was split: %v", texts(paras))
		}
	}
	// A capitalised line set apart from the next paragraph belongs to the item.
	paras := GroupParagraphs([]idm.Block{
		bodyLine("• Read the invented manual:", 1, 600, 72, 250, 10),
		bodyLine("Invented Manual, second edition", 1, 588, 84, 300, 10),
		bodyLine("An invented paragraph follows the item.", 1, 568, 72, 400, 10),
	})
	if len(paras) != 2 || paras[0].Text != "• Read the invented manual: Invented Manual, second edition" {
		t.Errorf("item was split: %v", texts(paras))
	}
}

func TestGroupParagraphsSubscriptInkDoesNotCutItem(t *testing.T) {
	first := bodyLine("• Invented item opens with an H2O subscript", 1, 600, 72, 300, 10)
	first.BBox.Y0, first.BBox.Y1 = 596, 612
	fragment := bodyLine("and subscript", 1, 596, 302, 400, 10)
	fragment.BBox.Y1 = 610
	tall := bodyLine("• Invented item opens with a long clause", 1, 600, 72, 300, 10)
	tall.BBox.Y1 = 612
	rest := []idm.Block{
		bodyLine("Ends its sentence.", 1, 588, 84, 180, 10),
		bodyLine("and continues with a subscript H2O here.", 1, 574, 84, 300, 10),
	}
	for name, lead := range map[string][]idm.Block{"ink": {first}, "fragment": {tall, fragment}} {
		paras := GroupParagraphs(append(lead, rest...))
		if len(paras) != 1 || paras[0].ListItem == nil {
			t.Errorf("%s: item was cut: %v", name, texts(paras))
		}
	}
}

func TestGroupParagraphsColonItemDoesNotSwallowIndentedParagraph(t *testing.T) {
	for _, gap := range []float64{12, 20} {
		paras := GroupParagraphs([]idm.Block{
			bodyLine("• Invented item ends with a colon:", 1, 600, 72, 250, 10),
			bodyLine("Invented prose paragraph first line", 1, 600-gap, 84, 300, 10),
			bodyLine("and its second line at the margin.", 1, 588-gap, 72, 300, 10),
		})
		if len(paras) != 2 || paras[0].Text != "• Invented item ends with a colon:" ||
			paras[1].Text != "Invented prose paragraph first line and its second line at the margin." {
			t.Errorf("gap %v: paragraph lost its first line: %v", gap, texts(paras))
		}
	}
}

func TestGroupParagraphsSubscriptItemDoesNotSwallowNextParagraph(t *testing.T) {
	first := bodyLine("• Invented item opens with an H2O subscript", 1, 600, 72, 300, 10)
	first.BBox.Y0, first.BBox.Y1 = 596, 612
	paras := GroupParagraphs([]idm.Block{
		first,
		bodyLine("Ends its sentence.", 1, 588, 84, 180, 10),
		bodyLine("Invented fresh prose paragraph starts", 1, 571, 84, 300, 10),
		bodyLine("and continues at the column margin.", 1, 559, 72, 300, 10),
	})
	if len(paras) != 2 || paras[0].Text != "• Invented item opens with an H2O subscript Ends its sentence." ||
		paras[1].Text != "Invented fresh prose paragraph starts and continues at the column margin." {
		t.Errorf("paragraph stuck to item: %v", texts(paras))
	}
}

func TestGroupParagraphsWrappedItemKeepsLinkContinuation(t *testing.T) {
	// FontSize is the cap height here, well below the em, as extract reports it.
	line := func(text string, x0, x1, baseline, desc float64) idm.Block {
		b := bodyLine(text, 1, baseline-desc, x0, x1, 8)
		b.EmSize = 12
		b.BBox.Y1 = baseline + 8
		return b
	}
	paras := GroupParagraphs([]idm.Block{
		line("An invented prose line sets the body page pitch.", 72, 360, 740, 1.2),
		line("Another invented prose line keeps the page pitch.", 72, 360, 724.4, 1.2),
		line("A third invented prose line does the same.", 72, 360, 708.8, 1.2),
		line("A fourth invented prose line sets the column.", 72, 360, 693.2, 1.2),
		line("• Configure the service using the options", 72, 360, 600, 2.4),
		line("shown below:", 84, 180, 584.4, 0),
		line("https://example.test/configuration/reference/options", 84, 360, 568.8, 2.4),
		line("use it to check the settings.", 84, 360, 553.2, 2.4),
	})
	want := "• Configure the service using the options shown below: https://example.test/configuration/reference/options use it to check the settings."
	if len(paras) != 2 || paras[1].ListItem == nil || paras[1].Text != want {
		t.Errorf("item continuation was cut: %v", texts(paras))
	}
}
