package index

import (
	"reflect"
	"strings"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

func TestMarkStubLeavesDocumentUnchanged(t *testing.T) {
	doc := idm.Document{
		Meta:   idm.Metadata{Title: "T", Language: "en"},
		Blocks: []idm.Block{{Kind: idm.KindParagraph, Text: "Index"}},
	}
	if got := Mark(doc); !reflect.DeepEqual(got, doc) {
		t.Errorf("Mark changed the document: %+v", got)
	}
}

func idxPages(n int) []idm.Page {
	pages := make([]idm.Page, n)
	for i := range pages {
		pages[i] = idm.Page{Number: i + 1, Width: 600, Height: 800, Provenance: idm.ProvenanceDigital, TextCoverage: 0.5}
	}
	return pages
}

func idxBlock(page, col int, x0, y0 float64, text string, spans ...idm.Span) idm.Block {
	return idm.Block{
		Kind:       idm.KindParagraph,
		Text:       text,
		Page:       page,
		Column:     col,
		BBox:       idm.Rect{X0: x0, Y0: y0, X1: x0 + 120, Y1: y0 + 9},
		Confidence: 1,
		FontSize:   7,
		Spans:      spans,
	}
}

func idxOutlineIndex(page int) []idm.OutlineEntry {
	return []idm.OutlineEntry{{Title: "index", Page: page, Level: 1}}
}

func idxEntries(blocks []idm.Block) []idm.Block {
	var out []idm.Block
	for _, b := range blocks {
		if b.Kind == idm.KindIndexEntry {
			out = append(out, b)
		}
	}
	return out
}

func idxTexts(blocks []idm.Block) []string {
	out := make([]string, len(blocks))
	for i, b := range blocks {
		out[i] = b.Text
	}
	return out
}

func idxIndexPages(n int, entriesPerPage int) []idm.Block {
	var blocks []idm.Block
	for pg := 1; pg <= n; pg++ {
		for i := 0; i < entriesPerPage; i++ {
			blocks = append(blocks, idxBlock(pg, 0, 60, 740-float64(i)*14,
				"widget"+strings.Repeat("x", i+1)+" 10"))
		}
	}
	return blocks
}

func TestMarkTwoColumnsUsePerColumnMarginAndLayoutOrder(t *testing.T) {
	doc := idm.Document{
		Meta:    idm.Metadata{Title: "T", Language: "en"},
		Pages:   idxPages(1),
		Outline: idxOutlineIndex(1),
		Blocks: []idm.Block{
			// Left column: margin 60, sub-entry at 69.
			idxBlock(1, 0, 60, 700, "wombat 10"),
			idxBlock(1, 0, 60, 686, "sprocket 12"),
			idxBlock(1, 0, 69, 672, "sprocket child 14"),
			idxBlock(1, 0, 60, 658, "gadget 16"),
			idxBlock(1, 0, 60, 644, "blorp 18"),
			// Right column: its own margin is 300, not 60.
			idxBlock(1, 1, 300, 700, "quux 20"),
			idxBlock(1, 1, 309, 686, "quux child 22"),
			idxBlock(1, 1, 300, 672, "snork 24"),
			idxBlock(1, 1, 300, 658, "flange 26"),
			idxBlock(1, 1, 300, 644, "gasket 28"),
		},
	}

	got := idxEntries(Mark(doc).Blocks)
	wantTexts := []string{
		"wombat 10", "sprocket 12", "sprocket child 14", "gadget 16", "blorp 18",
		"quux 20", "quux child 22", "snork 24", "flange 26", "gasket 28",
	}
	if !reflect.DeepEqual(idxTexts(got), wantTexts) {
		t.Fatalf("entry texts = %v, want %v", idxTexts(got), wantTexts)
	}
	wantDepths := []int{0, 0, 1, 0, 0, 0, 1, 0, 0, 0}
	for i, b := range got {
		if b.Index == nil || b.Index.Depth != wantDepths[i] {
			t.Errorf("entry %d %q depth = %+v, want %d", i, b.Text, b.Index, wantDepths[i])
		}
	}
}

func TestMarkHangingIndentSubEntryDepthsCapAtThree(t *testing.T) {
	xs := []float64{60, 69, 78, 87, 96, 60, 60, 69, 78, 87, 60, 69}
	wantDepths := []int{0, 1, 2, 3, 3, 0, 0, 1, 2, 3, 0, 1}
	var blocks []idm.Block
	for i, x := range xs {
		y := float64(700 - i*14)
		blocks = append(blocks, idxBlock(1, 0, x, y, "item"+strings.Repeat("x", i+1)+" 10"))
	}
	doc := idm.Document{
		Meta:    idm.Metadata{Title: "T", Language: "en"},
		Pages:   idxPages(1),
		Outline: idxOutlineIndex(1),
		Blocks:  blocks,
	}
	got := idxEntries(Mark(doc).Blocks)
	if len(got) != len(xs) {
		t.Fatalf("entries = %d, want %d", len(got), len(xs))
	}
	for i, b := range got {
		if b.Index == nil || b.Index.Depth != wantDepths[i] {
			t.Errorf("entry %d at x=%v depth = %+v, want %d", i, xs[i], b.Index, wantDepths[i])
		}
	}
}

func TestMarkJoinsWrappedContinuationsAndParentLines(t *testing.T) {
	wrapSpans := []idm.Span{
		{Text: "fragment "},
		{Text: "31", Href: "#page-31"},
		{Text: "–"},
		{Text: "33", Href: "#page-33"},
	}
	commaSpans := []idm.Span{
		{Text: "quux listing "},
		{Text: "41", Href: "#page-41"},
		{Text: ","},
	}
	commaContSpans := []idm.Span{
		{Text: "42", Href: "#page-42"},
		{Text: ", "},
		{Text: "43", Href: "#page-43"},
	}
	blocks := []idm.Block{
		idxBlock(1, 0, 60, 700, "wombat entry 10"),
		idxBlock(1, 0, 69, 686, "wombat child 11"),
		// A parent line without a page reference stays its own entry because
		// the following line is one level deeper and starts a new child word.
		idxBlock(1, 0, 60, 672, "sprocket group"),
		idxBlock(1, 0, 69, 658, "widget child 21–24"),
		// A no-ref line whose next line is one level deeper but starts with a
		// lowercase connective is a wrapped headword, not a parent.
		idxBlock(1, 0, 60, 644, "sigma topic"),
		idxBlock(1, 0, 69, 630, "and detail 71–73"),
		// A parent whose wording ends in "for" is still a parent; only the
		// next line's opening word decides.
		// A real sub-entry may begin with a preposition; it stays a child.
		idxBlock(1, 0, 60, 623, "gizmo group"),
		idxBlock(1, 0, 69, 619, "of widgets 12"),
		idxBlock(1, 0, 60, 616, "setup for"),
		idxBlock(1, 0, 69, 602, "adding gadget 75"),
		// Wrapped continuation deeper than the entry it continues.
		idxBlock(1, 0, 69, 588, "frobnitz wrapped topic"),
		idxBlock(1, 0, 87, 574, "fragment 31–33", wrapSpans...),
		// Comma-ending continuation joining two spanned lines.
		idxBlock(1, 0, 69, 560, "quux listing 41,", commaSpans...),
		idxBlock(1, 0, 87, 546, "42, 43", commaContSpans...),
		// Hyphen-joined wrap.
		idxBlock(1, 0, 60, 532, "flange-"),
		idxBlock(1, 0, 60, 518, "gasket 51"),
		idxBlock(1, 0, 60, 504, "cached 61"),
		idxBlock(1, 0, 69, 490, "caching 62"),
		idxBlock(1, 0, 60, 476, "delta 63"),
		idxBlock(1, 0, 69, 462, "zeta 64"),
	}
	doc := idm.Document{
		Meta:    idm.Metadata{Title: "T", Language: "en"},
		Pages:   idxPages(1),
		Outline: idxOutlineIndex(1),
		Blocks:  blocks,
	}

	got := idxEntries(Mark(doc).Blocks)
	want := []string{
		"wombat entry 10",
		"wombat child 11",
		"sprocket group",
		"widget child 21–24",
		"sigma topic and detail 71–73",
		"gizmo group",
		"of widgets 12",
		"setup for",
		"adding gadget 75",
		"frobnitz wrapped topic fragment 31–33",
		"quux listing 41, 42, 43",
		"flange-gasket 51",
		"cached 61",
		"caching 62",
		"delta 63",
		"zeta 64",
	}
	if !reflect.DeepEqual(idxTexts(got), want) {
		t.Fatalf("entry texts = %#v, want %#v", idxTexts(got), want)
	}

	byText := map[string]idm.Block{}
	for _, b := range got {
		byText[b.Text] = b
	}
	for _, text := range []string{
		"frobnitz wrapped topic fragment 31–33",
		"quux listing 41, 42, 43",
	} {
		b := byText[text]
		if len(b.Spans) == 0 || spanText(b.Spans) != b.Text {
			t.Errorf("%q spans do not reconstruct text: %+v", text, b.Spans)
		}
	}
	wantLinks := map[string]int{
		"frobnitz wrapped topic fragment 31–33": 2,
		"quux listing 41, 42, 43":               3,
	}
	for text, wantLinks := range wantLinks {
		b := byText[text]
		links := 0
		for _, s := range b.Spans {
			if s.Href != "" {
				links++
			}
		}
		if links != wantLinks {
			t.Errorf("%q has %d link spans, want %d: %+v", text, links, wantLinks, b.Spans)
		}
	}
	wantDepths := map[string]int{
		"wombat entry 10":                       0,
		"wombat child 11":                       1,
		"sprocket group":                        0,
		"widget child 21–24":                    1,
		"sigma topic and detail 71–73":          0,
		"setup for":                             0,
		"adding gadget 75":                      1,
		"frobnitz wrapped topic fragment 31–33": 1,
		"quux listing 41, 42, 43":               1,
		"flange-gasket 51":                      0,
		"cached 61":                             0,
		"caching 62":                            1,
		"delta 63":                              0,
		"zeta 64":                               1,
	}
	for text, want := range wantDepths {
		if b := byText[text]; b.Index == nil || b.Index.Depth != want {
			t.Errorf("%q depth = %+v, want %d", text, b.Index, want)
		}
	}
}

func TestMarkParentLineWithoutPageRefStaysOwnEntry(t *testing.T) {
	blocks := []idm.Block{
		idxBlock(1, 0, 60, 700, "sprocket group"),
		idxBlock(1, 0, 69, 686, "widget child 21–24"),
		idxBlock(1, 0, 69, 672, "gadget child 25, 27"),
		idxBlock(1, 0, 60, 658, "wombat 10"),
		idxBlock(1, 0, 60, 644, "sprocket 11"),
		idxBlock(1, 0, 60, 630, "gadget 12"),
		idxBlock(1, 0, 60, 616, "blorp 13"),
		idxBlock(1, 0, 60, 602, "quux 14"),
		idxBlock(1, 0, 60, 588, "flange 15"),
		idxBlock(1, 0, 60, 574, "gasket 16"),
	}
	doc := idm.Document{
		Meta:    idm.Metadata{Title: "T", Language: "en"},
		Pages:   idxPages(1),
		Outline: idxOutlineIndex(1),
		Blocks:  blocks,
	}
	got := idxEntries(Mark(doc).Blocks)
	want := []string{
		"sprocket group", "widget child 21–24", "gadget child 25, 27",
		"wombat 10", "sprocket 11", "gadget 12", "blorp 13", "quux 14", "flange 15", "gasket 16",
	}
	if !reflect.DeepEqual(idxTexts(got), want) {
		t.Fatalf("entry texts = %#v, want %#v", idxTexts(got), want)
	}
	if got[0].Index.Depth != 0 || got[1].Index.Depth != 1 || got[2].Index.Depth != 1 {
		t.Errorf("depths = %d/%d/%d, want 0/1/1",
			got[0].Index.Depth, got[1].Index.Depth, got[2].Index.Depth)
	}
}

func TestMarkCarriesContinuationAcrossColumnBreak(t *testing.T) {
	doc := idm.Document{
		Meta:    idm.Metadata{Title: "T", Language: "en"},
		Pages:   idxPages(1),
		Outline: idxOutlineIndex(1),
		Blocks: []idm.Block{
			// Left column: the last line has no page reference.
			idxBlock(1, 0, 60, 700, "wombat 10"),
			idxBlock(1, 0, 60, 686, "sprocket 11"),
			idxBlock(1, 0, 60, 672, "gadget 12"),
			idxBlock(1, 0, 60, 658, "blorp 13"),
			idxBlock(1, 0, 60, 644, "quux partial"),
			// Right column: the first line continues it, the rest are entries.
			idxBlock(1, 1, 300, 700, "fragment 81–83"),
			idxBlock(1, 1, 300, 686, "flange 84"),
			idxBlock(1, 1, 300, 672, "gasket 85"),
			idxBlock(1, 1, 300, 658, "snork 86"),
			idxBlock(1, 1, 300, 644, "widget 87"),
			idxBlock(1, 1, 309, 630, "widget child 88"),
		},
	}
	out := Mark(doc).Blocks
	got := idxEntries(out)
	want := []string{
		"wombat 10", "sprocket 11", "gadget 12", "blorp 13",
		"quux partial fragment 81–83",
		"flange 84", "gasket 85", "snork 86", "widget 87", "widget child 88",
	}
	if !reflect.DeepEqual(idxTexts(got), want) {
		t.Fatalf("entry texts = %#v, want %#v", idxTexts(got), want)
	}
	joined := got[4]
	if joined.Index.Depth != 0 {
		t.Errorf("joined entry depth = %d, want 0 from its column-0 start", joined.Index.Depth)
	}
	if joined.Column != 0 || joined.Page != 1 {
		t.Errorf("joined entry page/column = %d/%d, want 1/0", joined.Page, joined.Column)
	}
	if got[len(got)-1].Index.Depth != 1 {
		t.Errorf("right-column child depth = %d, want 1", got[len(got)-1].Index.Depth)
	}
}

func TestMarkCarriesContinuationAcrossPageBreak(t *testing.T) {
	var blocks []idm.Block
	for i := 0; i < 9; i++ {
		blocks = append(blocks, idxBlock(1, 0, 60, 740-float64(i)*14, "wombat"+strings.Repeat("x", i+1)+" 10"))
	}
	blocks = append(blocks, idxBlock(1, 0, 60, 580, "sprocket partial"))
	blocks = append(blocks, idxBlock(2, 0, 60, 740, "fragment 91–93"))
	for i := 0; i < 9; i++ {
		blocks = append(blocks, idxBlock(2, 0, 60, 726-float64(i)*14, "gadget"+strings.Repeat("x", i+1)+" 20"))
	}
	doc := idm.Document{
		Meta:    idm.Metadata{Title: "T", Language: "en"},
		Pages:   idxPages(2),
		Outline: idxOutlineIndex(1),
		Blocks:  blocks,
	}
	out := Mark(doc).Blocks
	byPage := map[int][]idm.Block{}
	for _, b := range out {
		byPage[b.Page] = append(byPage[b.Page], b)
	}
	p1 := idxEntries(byPage[1])
	p2 := idxEntries(byPage[2])
	if len(p1) != 10 {
		t.Fatalf("page 1 entries = %d, want 10: %v", len(p1), idxTexts(p1))
	}
	if p1[9].Text != "sprocket partial fragment 91–93" {
		t.Errorf("page-1 joined entry = %q", p1[9].Text)
	}
	if p1[9].Index.Depth != 0 {
		t.Errorf("page-1 joined entry depth = %d, want 0", p1[9].Index.Depth)
	}
	if len(p2) != 9 {
		t.Fatalf("page 2 entries = %d, want 9 (first line was consumed): %v", len(p2), idxTexts(p2))
	}
	for _, b := range p2 {
		if b.Text == "fragment 91–93" {
			t.Errorf("continuation line stayed a separate entry on page 2")
		}
	}
}

func TestMarkOutlineMatchedLetterHeadingStaysParagraph(t *testing.T) {
	outline := []idm.OutlineEntry{
		{Title: "index", Page: 1, Level: 1},
		{Title: "A", Page: 1, Level: 2},
	}
	blocks := []idm.Block{
		idxBlock(1, 0, 60, 740, "index"),
		idxBlock(1, 0, 60, 720, "A"),
		idxBlock(1, 0, 60, 700, "widget 10"),
		idxBlock(1, 0, 69, 686, "widget child 11"),
		idxBlock(1, 0, 60, 672, "sprocket 12"),
		idxBlock(1, 0, 60, 658, "gadget 13"),
		idxBlock(1, 0, 60, 644, "blorp 14"),
		idxBlock(1, 0, 60, 630, "quux 15"),
		idxBlock(1, 0, 60, 616, "flange 16"),
		idxBlock(1, 0, 60, 602, "gasket 17"),
	}
	doc := idm.Document{
		Meta:    idm.Metadata{Title: "T", Language: "en"},
		Pages:   idxPages(1),
		Outline: outline,
		Blocks:  blocks,
	}
	out := Mark(doc).Blocks
	for i, wantText := range []string{"index", "A"} {
		if out[i].Kind != idm.KindParagraph || out[i].Text != wantText {
			t.Errorf("block %d = kind %q text %q, want paragraph %q",
				i, out[i].Kind, out[i].Text, wantText)
		}
	}
	if got := len(idxEntries(out)); got != 8 {
		t.Errorf("entries = %d, want 8", got)
	}
}

func TestMarkRangeStopsAtAdPage(t *testing.T) {
	indexPage := func(page int, yBase float64) []idm.Block {
		blocks := []idm.Block{idxBlock(page, 0, 60, yBase, "index")}
		for i := 0; i < 10; i++ {
			blocks = append(blocks, idxBlock(page, 0, 60, yBase-20-float64(i)*14,
				"widget"+strings.Repeat("x", i+1)+" 10"))
		}
		return blocks
	}
	adPage := func(page int) []idm.Block {
		var blocks []idm.Block
		lines := []string{
			"SYNTHETIC PRESS CATALOG",
			"Fictional Handbook One",
			"by Dana Example",
			"ISBN 9780000000001",
			"320 pages, $39.99",
			"March 2030",
			"Fictional Handbook Two",
			"by Morgan Sample",
			"480 pages, $49.99",
			"Visit example.invalid/catalog",
			"for catalog requests",
			"and preview pages",
		}
		for i, text := range lines {
			blocks = append(blocks, idxBlock(page, 0, 60, 720-float64(i)*16, text))
		}
		return blocks
	}

	var blocks []idm.Block
	blocks = append(blocks, indexPage(1, 780)...)
	blocks = append(blocks, adPage(2)...)
	// A later index-like page must stay untouched: the run stops at the ad.
	blocks = append(blocks, indexPage(3, 780)...)
	doc := idm.Document{
		Meta:    idm.Metadata{Title: "T", Language: "en"},
		Pages:   idxPages(3),
		Outline: idxOutlineIndex(1),
		Blocks:  blocks,
	}
	out := Mark(doc).Blocks
	byPage := map[int][]idm.Block{}
	for _, b := range out {
		byPage[b.Page] = append(byPage[b.Page], b)
	}
	if got := len(idxEntries(byPage[1])); got != 10 {
		t.Errorf("page 1 entries = %d, want 10", got)
	}
	if got := len(idxEntries(byPage[2])); got != 0 {
		t.Errorf("ad page entries = %d, want 0", got)
	}
	if got := len(idxEntries(byPage[3])); got != 0 {
		t.Errorf("page after ad entries = %d, want 0", got)
	}
	for _, b := range byPage[2] {
		if b.Kind != idm.KindParagraph {
			t.Errorf("ad page block changed to %q: %q", b.Kind, b.Text)
		}
	}
}

func TestMarkRangeStopsAtNumericEndingAdPage(t *testing.T) {
	doc := idm.Document{
		Meta:    idm.Metadata{Title: "T", Language: "en"},
		Pages:   idxPages(2),
		Outline: idxOutlineIndex(1),
		Blocks:  idxIndexPages(1, 10),
	}
	// Each odd line lacks a page reference but is followed by a line ending
	// in digits. That alone is prose, not index continuation evidence.
	ad := []string{
		"author one", "series 2024",
		"author two", "volume 2025",
		"author three", "issue 2026",
		"editor four", "edition 2027",
		"editor five", "edition 2028",
		"editor six", "edition 2029",
	}
	for i, text := range ad {
		doc.Blocks = append(doc.Blocks, idxBlock(2, 0, 60, 720-float64(i)*14, text))
	}
	if got := len(idxEntries(Mark(doc).Blocks)); got != 10 {
		t.Fatalf("entries = %d, want only page 1's 10 entries", got)
	}
	if pageLooksLikeIndex(blocksByPage(doc.Blocks)[2]) {
		t.Errorf("numeric-ending ad page accepted as index page")
	}
}

func TestMarkNeedsEnoughLinesAndPageRefs(t *testing.T) {
	doc := idm.Document{
		Meta:    idm.Metadata{Title: "T", Language: "en"},
		Pages:   idxPages(1),
		Outline: idxOutlineIndex(1),
		Blocks: []idm.Block{
			idxBlock(1, 0, 60, 700, "wombat 10"),
			idxBlock(1, 0, 60, 686, "sprocket 11"),
		},
	}
	if got := idxEntries(Mark(doc).Blocks); len(got) != 0 {
		t.Fatalf("two-line page produced %d entries, want 0", len(got))
	}

	var blocks []idm.Block
	for i := 0; i < 12; i++ {
		blocks = append(blocks, idxBlock(1, 0, 60, 700-float64(i)*14,
			"ordinary prose line "+strings.Repeat("x", i+1)))
	}
	doc.Blocks = blocks
	if got := idxEntries(Mark(doc).Blocks); len(got) != 0 {
		t.Fatalf("prose page produced %d entries, want 0", len(got))
	}
}
