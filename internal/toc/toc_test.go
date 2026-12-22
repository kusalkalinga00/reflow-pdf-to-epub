package toc

import (
	"strings"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

func tocDoc(pages int, outline []idm.OutlineEntry, blocks ...idm.Block) idm.Document {
	doc := idm.Document{
		Meta:    idm.Metadata{Title: "T", Language: "en"},
		Outline: outline,
		Blocks:  blocks,
	}
	for i := 1; i <= pages; i++ {
		doc.Pages = append(doc.Pages, idm.Page{
			Number: i, Width: 595, Height: 842,
			Provenance: idm.ProvenanceDigital, TextCoverage: 0.5,
		})
	}
	return doc
}

func tocLine(page int, text string, x, y, size float64, spans ...idm.Span) idm.Block {
	return idm.Block{
		Kind:       idm.KindParagraph,
		Text:       text,
		Spans:      spans,
		Page:       page,
		BBox:       idm.Rect{X0: x, Y0: y, X1: x + 250, Y1: y + size},
		Confidence: 0.9,
		FontSize:   size,
	}
}

func tocTitle(page int, text string, x, y, size float64) idm.Block {
	return tocLine(page, text, x, y, size)
}

func tocEntries(blocks []idm.Block) []idm.Block {
	var out []idm.Block
	for _, b := range blocks {
		if b.Kind == idm.KindTOCEntry {
			out = append(out, b)
		}
	}
	return out
}

func tocValidate(t *testing.T, doc idm.Document) {
	t.Helper()
	if err := doc.Validate(); err != nil {
		t.Fatalf("document invalid after Mark: %v", err)
	}
}

func TestMarkParsesContentsRowsWithPrefixesAndLinks(t *testing.T) {
	doc := tocDoc(1,
		[]idm.OutlineEntry{{Title: "Table of Contents", Page: 1, Level: 1, Y: 780}},
		tocTitle(1, "Table of Contents", 72, 760, 20),
		tocLine(1, "1 ■ Gadgets and widgets 11", 72, 700, 10,
			idm.Span{Text: "1 ■ "},
			idm.Span{Text: "Gadgets and widgets 11", Href: "#page-40"},
		),
		tocLine(1, "A ■ Curious contraptions 307", 72, 680, 10,
			idm.Span{Text: "A ■ "},
			idm.Span{Text: "Curious contraptions 307", Href: "#page-140"},
		),
		tocLine(1, "Opening remarks xxii", 96, 660, 10,
			idm.Span{Text: "Opening remarks xxii", Href: "#page-20"},
		),
	)
	got := Mark(doc)
	tocValidate(t, got)

	entries := tocEntries(got.Blocks)
	if len(entries) != 3 {
		t.Fatalf("got %d TOC entries, want 3: %+v", len(entries), entries)
	}
	want := []struct {
		prefix, title, label, text, href string
		depth                            int
	}{
		{"1", "Gadgets and widgets", "11", "1 Gadgets and widgets 11", "#page-40", 0},
		{"A", "Curious contraptions", "307", "A Curious contraptions 307", "#page-140", 0},
		{"", "Opening remarks", "xxii", "Opening remarks xxii", "#page-20", 1},
	}
	for i, w := range want {
		e := entries[i]
		if e.TOC == nil {
			t.Fatalf("entry %d has no TOC metadata", i)
		}
		if e.TOC.Prefix != w.prefix || e.TOC.Title != w.title || e.TOC.Label != w.label || e.Text != w.text {
			t.Errorf("entry %d = prefix %q title %q label %q text %q, want %+v",
				i, e.TOC.Prefix, e.TOC.Title, e.TOC.Label, e.Text, w)
		}
		if e.TOC.Depth != w.depth {
			t.Errorf("entry %d depth = %d, want %d", i, e.TOC.Depth, w.depth)
		}
		if strings.Contains(e.Text, "■") {
			t.Errorf("entry %d still contains ■: %q", i, e.Text)
		}
		if e.TOC.Href != "" {
			t.Errorf("entry %d fallback href = %q, want empty because spans carry links", i, e.TOC.Href)
		}
		if spanText(e.Spans) != e.Text {
			t.Errorf("entry %d spans %q do not concatenate to %q", i, spanText(e.Spans), e.Text)
		}
		if firstHref(e.Spans) != w.href {
			t.Errorf("entry %d href = %q, want %q", i, firstHref(e.Spans), w.href)
		}
	}
	// The page title and the furniture-free content survive.
	if got.Blocks[0].Kind != idm.KindParagraph || got.Blocks[0].Text != "Table of Contents" {
		t.Errorf("title block changed: %+v", got.Blocks[0])
	}
}

func TestMarkJoinsWrappedRowWithContinuationOnlyLink(t *testing.T) {
	doc := tocDoc(1,
		[]idm.OutlineEntry{{Title: "Contents", Page: 1, Level: 1, Y: 780}},
		tocTitle(1, "Contents", 72, 760, 20),
		tocLine(1, "4 ■ Building a brass automaton from scavenged", 72, 700, 10),
		tocLine(1, "gears 37", 100, 684, 10,
			idm.Span{Text: "gears 37", Href: "#page-84"},
		),
	)
	got := Mark(doc)
	tocValidate(t, got)

	entries := tocEntries(got.Blocks)
	if len(entries) != 1 {
		t.Fatalf("got %d entries, want 1: %+v", len(entries), entries)
	}
	e := entries[0]
	if e.Text != "4 Building a brass automaton from scavenged gears 37" {
		t.Errorf("text = %q", e.Text)
	}
	if e.TOC.Prefix != "4" || e.TOC.Title != "Building a brass automaton from scavenged gears" || e.TOC.Label != "37" {
		t.Errorf("TOC = %+v", e.TOC)
	}
	if e.TOC.Href != "" {
		t.Errorf("fallback Href = %q, want empty when span carries the link", e.TOC.Href)
	}
	if spanText(e.Spans) != e.Text {
		t.Fatalf("spans %q do not match text %q", spanText(e.Spans), e.Text)
	}
	// The href on the continuation fragment is propagated to every title span.
	for _, s := range e.Spans {
		if strings.Contains(s.Text, "Building") || strings.Contains(s.Text, "gears") {
			if s.Href != "#page-84" {
				t.Errorf("title span %q href = %q, want #page-84", s.Text, s.Href)
			}
		}
	}
	if strings.Contains(e.Spans[0].Text, "Building") && e.Spans[0].Href != "" {
		t.Errorf("prefix span should not gain a link: %+v", e.Spans[0])
	}
}

func TestMarkJoinsHyphenatedWrapKeepingHyphen(t *testing.T) {
	doc := tocDoc(1,
		[]idm.OutlineEntry{{Title: "Contents", Page: 1, Level: 1, Y: 780}},
		tocTitle(1, "Contents", 72, 760, 20),
		tocLine(1, "2.2 Charting the copper-", 72, 700, 10),
		tocLine(1, "plated pipes 58", 100, 684, 10),
	)
	got := Mark(doc)
	entries := tocEntries(got.Blocks)
	if len(entries) != 1 {
		t.Fatalf("got %d entries, want 1", len(entries))
	}
	if entries[0].Text != "2.2 Charting the copper-plated pipes 58" {
		t.Errorf("text = %q", entries[0].Text)
	}
}

func TestMarkSplitsTwoEntriesOnOneLine(t *testing.T) {
	doc := tocDoc(1,
		[]idm.OutlineEntry{{Title: "Contents", Page: 1, Level: 1, Y: 780}},
		tocTitle(1, "Contents", 72, 760, 20),
		tocLine(1, "Tuning the brass valves 31 ■ Polishing the copper pipes 44", 96, 700, 10,
			idm.Span{Text: "Tuning the brass valves 31 ", Href: "#page-71"},
			idm.Span{Text: "■ "},
			idm.Span{Text: "Polishing the copper pipes 44", Href: "#page-79"},
		),
		tocLine(1, "Linked entry 51 ■ Unlinked entry 52", 96, 680, 10,
			idm.Span{Text: "Linked entry 51 ", Href: "#page-15"},
			idm.Span{Text: "■ "},
			idm.Span{Text: "Unlinked entry 52"},
		),
	)
	got := Mark(doc)
	tocValidate(t, got)

	entries := tocEntries(got.Blocks)
	if len(entries) != 4 {
		t.Fatalf("got %d entries, want 4: %+v", len(entries), entries)
	}
	if entries[0].Text != "Tuning the brass valves 31" || entries[0].TOC.Label != "31" || firstHref(entries[0].Spans) != "#page-71" {
		t.Errorf("first entry = %+v spans %+v", entries[0], entries[0].Spans)
	}
	if entries[1].Text != "Polishing the copper pipes 44" || entries[1].TOC.Label != "44" || firstHref(entries[1].Spans) != "#page-79" {
		t.Errorf("second entry = %+v spans %+v", entries[1], entries[1].Spans)
	}
	if firstHref(entries[2].Spans) != "#page-15" {
		t.Errorf("linked entry on mixed line lost href: %+v", entries[2].Spans)
	}
	if entries[3].Text != "Unlinked entry 52" || firstHref(entries[3].Spans) != "" || entries[3].TOC.Href != "" {
		t.Errorf("unlinked entry borrowed another entry's link: %+v spans %+v", entries[3], entries[3].Spans)
	}
}

func TestMarkDoesNotEndEntryAtNonLabelWord(t *testing.T) {
	doc := tocDoc(1,
		[]idm.OutlineEntry{{Title: "Contents", Page: 1, Level: 1, Y: 780}},
		tocTitle(1, "Contents", 72, 760, 20),
		tocLine(1, "Tightening the main spring 25 ■ Fastening additional", 96, 700, 10),
		tocLine(1, "brackets around the housing 28 ■ Mounting a small", 96, 684, 10),
		tocLine(1, "ratchet wheel 33", 96, 668, 10,
			idm.Span{Text: "ratchet wheel 33", Href: "#page-59"},
		),
	)
	got := Mark(doc)
	tocValidate(t, got)

	entries := tocEntries(got.Blocks)
	if len(entries) != 3 {
		t.Fatalf("got %d entries, want 3: %+v", len(entries), entries)
	}
	want := []string{
		"Tightening the main spring 25",
		"Fastening additional brackets around the housing 28",
		"Mounting a small ratchet wheel 33",
	}
	for i, w := range want {
		if entries[i].Text != w {
			t.Errorf("entry %d = %q, want %q", i, entries[i].Text, w)
		}
	}
	if firstHref(entries[1].Spans) != "" {
		t.Errorf("entry 1 has unexpected href %q", firstHref(entries[1].Spans))
	}
	if firstHref(entries[2].Spans) != "#page-59" {
		t.Errorf("entry 2 href = %q, want #page-59", firstHref(entries[2].Spans))
	}
}

func TestMarkAcceptsCanonicalRomanLabelsAndRejectsRomanLetterWords(t *testing.T) {
	doc := tocDoc(1,
		[]idm.OutlineEntry{{Title: "Contents", Page: 1, Level: 1, Y: 780}},
		tocTitle(1, "Contents", 72, 760, 20),
		tocLine(1, "Opening remarks xiv", 72, 700, 10),
		tocLine(1, "Closing notes xx", 72, 684, 10),
		tocLine(1, "Closing remarks xix", 72, 668, 10),
		tocLine(1, "Reference tables mix", 72, 652, 10),
		tocLine(1, "Addendum 11", 72, 636, 10),
		tocLine(1, "Reference tables iiii", 72, 620, 10),
		tocLine(1, "Addendum 12", 72, 604, 10),
		tocLine(1, "Reference tables dim", 72, 588, 10),
		tocLine(1, "Addendum 13", 72, 572, 10),
	)
	got := Mark(doc)
	tocValidate(t, got)

	entries := tocEntries(got.Blocks)
	// "mix", "iiii" and "dim" use only Roman letters but are not canonical
	// Roman numerals, so each is pending and joins the following line.
	if len(entries) != 6 {
		t.Fatalf("got %d entries, want 6: %+v", len(entries), entries)
	}
	if entries[0].TOC.Title != "Opening remarks" || entries[0].TOC.Label != "xiv" {
		t.Errorf("entry 0 = %+v", entries[0].TOC)
	}
	if entries[1].TOC.Title != "Closing notes" || entries[1].TOC.Label != "xx" {
		t.Errorf("entry 1 = %+v", entries[1].TOC)
	}
	if entries[2].TOC.Title != "Closing remarks" || entries[2].TOC.Label != "xix" {
		t.Errorf("entry 2 = %+v", entries[2].TOC)
	}
	wantJoined := []string{
		"Reference tables mix Addendum 11",
		"Reference tables iiii Addendum 12",
		"Reference tables dim Addendum 13",
	}
	for i, want := range wantJoined {
		if entries[3+i].Text != want {
			t.Errorf("joined entry %d = %q, want %q", i, entries[3+i].Text, want)
		}
	}
}

func TestMarkContinuationPageWithContentsHeaderAndStopsAfter(t *testing.T) {
	doc := tocDoc(3,
		[]idm.OutlineEntry{{Title: "Contents", Page: 1, Level: 1, Y: 780}},
		tocTitle(1, "Contents", 72, 760, 20),
		tocLine(1, "First sample 11", 72, 700, 10),
		tocLine(1, "Second sample 12", 72, 684, 10),
		tocLine(1, "Third sample 13", 72, 668, 10),
		// Page 2: only a furniture header marks it as a continuation; the row
		// left edges are deliberately not clustered.
		idm.Block{Kind: idm.KindHeader, Text: "CONTENTS", Page: 2, BBox: idm.Rect{X0: 250, Y0: 810, X1: 330, Y1: 818}},
		tocLine(2, "Fourth sample 14", 60, 700, 10),
		tocLine(2, "Fifth sample 15", 120, 684, 10),
		tocLine(2, "Sixth sample 16", 180, 668, 10),
		// Page 3: scattered rows ending in numbers, no header or pattern.
		tocLine(3, "Prose line 17", 60, 700, 10),
		tocLine(3, "Another line 18", 130, 684, 10),
		tocLine(3, "Final line 19", 200, 668, 10),
	)
	got := Mark(doc)
	tocValidate(t, got)

	entries := tocEntries(got.Blocks)
	if len(entries) != 6 {
		t.Fatalf("got %d entries, want 6: %+v", len(entries), entries)
	}
	for i, want := range []string{
		"First sample 11", "Second sample 12", "Third sample 13",
		"Fourth sample 14", "Fifth sample 15", "Sixth sample 16",
	} {
		if entries[i].Text != want {
			t.Errorf("entry %d = %q, want %q", i, entries[i].Text, want)
		}
	}
	for _, b := range got.Blocks {
		if b.Page == 3 && b.Kind != idm.KindParagraph {
			t.Errorf("page 3 block became %q, want paragraph: %q", b.Kind, b.Text)
		}
	}
	// The furniture header stays as furniture.
	sawHeader := false
	for _, b := range got.Blocks {
		if b.Page == 2 && b.Kind == idm.KindHeader && b.Text == "CONTENTS" {
			sawHeader = true
		}
	}
	if !sawHeader {
		t.Error("CONTENTS header was removed")
	}
}

func TestMarkDepthRanksPageColumns(t *testing.T) {
	doc := tocDoc(1,
		[]idm.OutlineEntry{{Title: "Contents", Page: 1, Level: 1, Y: 780}},
		tocTitle(1, "Contents", 72, 760, 20),
		tocLine(1, "Top entry 10", 72, 700, 10),
		tocLine(1, "Middle entry 20", 92, 684, 10),
		tocLine(1, "Deep entry 30", 112, 668, 10),
	)
	got := Mark(doc)
	entries := tocEntries(got.Blocks)
	if len(entries) != 3 {
		t.Fatalf("got %d entries, want 3", len(entries))
	}
	for i, want := range []int{0, 1, 2} {
		if entries[i].TOC.Depth != want {
			t.Errorf("entry %d depth = %d, want %d", i, entries[i].TOC.Depth, want)
		}
	}
}

func TestMarkConvertsStrayKindListEverywhere(t *testing.T) {
	doc := tocDoc(2,
		[]idm.OutlineEntry{
			{Title: "Contents", Page: 1, Level: 1, Y: 780},
			{Title: "Sample chapter", Page: 2, Level: 1, Y: 780},
		},
		tocTitle(1, "Contents", 72, 760, 20),
		idm.Block{
			Kind: idm.KindList, Text: "Row on contents page 21", Page: 1,
			BBox: idm.Rect{X0: 72, Y0: 700, X1: 300, Y1: 712}, Confidence: 0.9, FontSize: 10,
			Spans: []idm.Span{{Text: "Row on contents page 21", Href: "#page-60"}},
		},
		tocLine(2, "Ordinary prose on page two.", 72, 700, 10),
		idm.Block{
			Kind: idm.KindList, Text: "stray dot run 42", Page: 2,
			BBox: idm.Rect{X0: 72, Y0: 680, X1: 300, Y1: 692}, Confidence: 0.9, FontSize: 10,
			Spans: []idm.Span{{Text: "stray dot run 42"}},
		},
	)
	got := Mark(doc)
	tocValidate(t, got)

	entries := tocEntries(got.Blocks)
	if len(entries) != 1 || entries[0].Text != "Row on contents page 21" {
		t.Fatalf("contents-page KindList was not parsed: %+v", entries)
	}
	var stray *idm.Block
	for i := range got.Blocks {
		if got.Blocks[i].Text == "stray dot run 42" {
			stray = &got.Blocks[i]
		}
	}
	if stray == nil {
		t.Fatal("stray list block disappeared")
	}
	if stray.Kind != idm.KindParagraph {
		t.Errorf("stray KindList kind = %q, want paragraph", stray.Kind)
	}
	if len(stray.Spans) != 1 || stray.Spans[0].Text != "stray dot run 42" {
		t.Errorf("stray KindList lost spans: %+v", stray.Spans)
	}
}

func TestMarkFallsBackToLargeTopTitleAnchor(t *testing.T) {
	doc := tocDoc(1, nil,
		tocTitle(1, "Table of Contents", 72, 760, 20),
		tocLine(1, "Sample chapter one 11", 72, 700, 10),
		tocLine(1, "Sample chapter two 12", 72, 684, 10),
		tocLine(1, "Body paragraph at normal size with ordinary words.", 72, 600, 10),
	)
	got := Mark(doc)
	tocValidate(t, got)

	entries := tocEntries(got.Blocks)
	if len(entries) != 2 {
		t.Fatalf("got %d entries, want 2", len(entries))
	}
	for i, want := range []string{"Sample chapter one 11", "Sample chapter two 12"} {
		if entries[i].Text != want {
			t.Errorf("entry %d = %q, want %q", i, entries[i].Text, want)
		}
	}
}

func TestMarkIgnoresBodySizeContentsTitleAtTop(t *testing.T) {
	doc := tocDoc(1, nil,
		tocTitle(1, "Contents", 72, 760, 10),
		tocLine(1, "Sample entry one 11", 72, 720, 10),
		tocLine(1, "Sample entry two 12", 72, 704, 10),
		tocLine(1, "Sample entry three 13", 72, 688, 10),
		tocLine(1, "Ordinary body sentence with enough words to set body size.", 72, 600, 10),
	)
	got := Mark(doc)
	tocValidate(t, got)
	if entries := tocEntries(got.Blocks); len(entries) != 0 {
		t.Fatalf("body-size Contents title anchored the page: %+v", entries)
	}
	if len(got.Blocks) != len(doc.Blocks) {
		t.Errorf("block count changed from %d to %d", len(doc.Blocks), len(got.Blocks))
	}
}

func TestMarkIgnoresContentsTitleBelowTopQuarter(t *testing.T) {
	doc := tocDoc(1, nil,
		tocTitle(1, "Contents", 72, 300, 20),
		tocLine(1, "Sample entry one 11", 72, 260, 10),
		tocLine(1, "Sample entry two 12", 72, 244, 10),
		tocLine(1, "Sample entry three 13", 72, 228, 10),
	)
	got := Mark(doc)
	tocValidate(t, got)
	if entries := tocEntries(got.Blocks); len(entries) != 0 {
		t.Fatalf("low Contents title anchored the page: %+v", entries)
	}
	if len(got.Blocks) != len(doc.Blocks) {
		t.Errorf("block count changed from %d to %d", len(doc.Blocks), len(got.Blocks))
	}
}

func TestMarkLeavesProseEndingInNumbersAndNumberedListAlone(t *testing.T) {
	doc := tocDoc(1,
		[]idm.OutlineEntry{{Title: "Overview", Page: 1, Level: 1, Y: 780}},
		tocLine(1, "The year was 1999", 72, 700, 10),
		tocLine(1, "The count was 42", 72, 684, 10),
		tocLine(1, "The page was 7", 72, 668, 10),
		tocLine(1, "1. First numbered item 10", 72, 640, 10),
		tocLine(1, "2. Second numbered item 20", 72, 624, 10),
		tocLine(1, "3. Third numbered item 30", 72, 608, 10),
	)
	got := Mark(doc)
	tocValidate(t, got)
	if entries := tocEntries(got.Blocks); len(entries) != 0 {
		t.Fatalf("prose/numbered list produced %d TOC entries: %+v", len(entries), entries)
	}
	if len(got.Blocks) != len(doc.Blocks) {
		t.Errorf("block count changed from %d to %d", len(doc.Blocks), len(got.Blocks))
	}
}

func TestMarkFallsBackWhenSpansCannotBeReconstructed(t *testing.T) {
	block := tocLine(1, "Broken 5", 72, 700, 10,
		idm.Span{Text: "Broken", Href: "#page-5"},
		idm.Span{Text: "not the text"},
	)
	doc := tocDoc(1,
		[]idm.OutlineEntry{{Title: "Contents", Page: 1, Level: 1, Y: 780}},
		tocTitle(1, "Contents", 72, 760, 20),
		block,
	)
	got := Mark(doc)
	tocValidate(t, got)
	entries := tocEntries(got.Blocks)
	if len(entries) != 1 {
		t.Fatalf("got %d entries, want 1", len(entries))
	}
	e := entries[0]
	if e.Spans != nil {
		t.Errorf("spans = %+v, want nil when source spans are invalid", e.Spans)
	}
	if e.Text != "Broken 5" {
		t.Errorf("text = %q", e.Text)
	}
	if e.TOC.Href != "#page-5" {
		t.Errorf("fallback TOC.Href = %q, want #page-5", e.TOC.Href)
	}
}

func TestMarkPreservesEmSize(t *testing.T) {
	title := tocTitle(1, "Table of Contents", 72, 760, 20)
	title.EmSize = 24
	row := tocLine(1, "1 ■ Gadgets and widgets 11", 72, 700, 10)
	row.EmSize = 12
	doc := tocDoc(1,
		[]idm.OutlineEntry{{Title: "Table of Contents", Page: 1, Level: 1, Y: 780}},
		title, row,
	)
	got := Mark(doc)
	tocValidate(t, got)
	entries := tocEntries(got.Blocks)
	if len(entries) != 1 {
		t.Fatalf("got %d TOC entries, want 1: %+v", len(entries), entries)
	}
	if entries[0].EmSize != 12 {
		t.Errorf("TOC entry EmSize = %v, want 12 preserved from its source block", entries[0].EmSize)
	}
}
