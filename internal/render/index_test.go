package render

import (
	"strings"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
	indexpkg "github.com/kusalkalinga00/reflow-pdf-to-epub/internal/index"
)

func TestIndexXHTMLRendersDepthsEscapingAndLinks(t *testing.T) {
	run := []Paragraph{
		{
			Kind:  idm.KindIndexEntry,
			Text:  "alpha, 10",
			Index: &idm.IndexEntry{Depth: 0},
		},
		{
			Kind:  idm.KindIndexEntry,
			Text:  "beta 11",
			Index: &idm.IndexEntry{Depth: 1},
			Spans: []idm.Span{
				{Text: "beta "},
				{Text: "11", Href: "#page-2"},
			},
		},
		{
			Kind:  idm.KindIndexEntry,
			Text:  "gamma <x> 12",
			Index: &idm.IndexEntry{Depth: 2},
		},
		{
			Kind:  idm.KindIndexEntry,
			Text:  "deep 13",
			Index: &idm.IndexEntry{Depth: 9},
		},
	}

	got := indexXHTML(run, &assets{})
	for _, want := range []string{
		`<ul class="index">`,
		`<li class="index-depth-0">alpha, 10</li>`,
		`<li class="index-depth-1">beta <a href="#page-2">11</a></li>`,
		`<li class="index-depth-2">gamma &lt;x&gt; 12</li>`,
		`<li class="index-depth-3">deep 13</li>`,
		`</ul>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("index XHTML missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "<p>") {
		t.Errorf("index entries rendered as paragraphs:\n%s", got)
	}
	if strings.Count(got, `<li `) != len(run) {
		t.Errorf("li count = %d, want %d:\n%s", strings.Count(got, `<li `), len(run), got)
	}
}

func TestIndexXHTMLClampsNegativeDepthAndFallsBackOnBadSpans(t *testing.T) {
	run := []Paragraph{{
		Kind:  idm.KindIndexEntry,
		Text:  "broken 7",
		Index: &idm.IndexEntry{Depth: -1},
		Spans: []idm.Span{{Text: "wrong"}},
	}}
	got := indexXHTML(run, &assets{})
	want := `<li class="index-depth-0">broken 7</li>`
	if !strings.Contains(got, want) {
		t.Errorf("index XHTML = %q, want %q", got, want)
	}
	if strings.Contains(got, "wrong") || strings.Contains(got, "<a ") {
		t.Errorf("invalid spans leaked into output:\n%s", got)
	}
}

func TestIndexXHTMLResolvesPageLinksThroughAssets(t *testing.T) {
	assets := &assets{}
	ch := chapter{paras: []Paragraph{{
		Kind:  idm.KindIndexEntry,
		Text:  "term 2",
		Page:  3,
		Index: &idm.IndexEntry{Depth: 0},
		Spans: []idm.Span{
			{Text: "term "},
			{Text: "2", Href: "#page-2"},
		},
	}}}
	body, _ := chapterXHTML(ch, assets, "text/chapter-002.xhtml", map[int]string{
		2: "text/chapter-001.xhtml",
		3: "text/chapter-002.xhtml",
	})
	want := `<li class="index-depth-0">term <a href="chapter-001.xhtml#page-2">2</a></li>`
	if !strings.Contains(body, want) {
		t.Errorf("resolved index link missing %q:\n%s", want, body)
	}
}

func TestIndexMarkKeepsOutlineLetterHeading(t *testing.T) {
	blocks := []idm.Block{
		{Kind: idm.KindParagraph, Text: "index", Page: 1, BBox: idm.Rect{X0: 60, Y0: 760, X1: 100, Y1: 774}, Confidence: 1, FontSize: 14},
		{Kind: idm.KindParagraph, Text: "A", Page: 1, BBox: idm.Rect{X0: 60, Y0: 740, X1: 72, Y1: 750}, Confidence: 1, FontSize: 10},
	}
	for i := 0; i < 10; i++ {
		y := float64(720 - i*14)
		blocks = append(blocks, idm.Block{
			Kind: idm.KindParagraph, Text: "term" + strings.Repeat("x", i+1) + " 12",
			Page: 1, Column: 0, BBox: idm.Rect{X0: 60, Y0: y, X1: 200, Y1: y + 9},
			Confidence: 1, FontSize: 7,
		})
	}
	doc := idm.Document{
		Meta:  idm.Metadata{Title: "T", Language: "en"},
		Pages: []idm.Page{{Number: 1, Width: 600, Height: 800, Provenance: idm.ProvenanceDigital}},
		Outline: []idm.OutlineEntry{
			{Title: "index", Page: 1, Level: 1},
			{Title: "A", Page: 1, Level: 2},
		},
		Blocks: blocks,
	}
	book, err := Render(indexpkg.Mark(doc), Options{})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if len(book.Chapters) == 0 {
		t.Fatal("no chapters rendered")
	}
	body := book.Chapters[0].Body
	if !strings.Contains(body, "<h1>index</h1>") {
		t.Errorf("index title missing h1:\n%s", body)
	}
	if !strings.Contains(body, "<h2>A</h2>") {
		t.Errorf("letter heading missing h2:\n%s", body)
	}
	if !strings.Contains(body, `<ul class="index">`) {
		t.Errorf("index entries were not a list:\n%s", body)
	}
}
