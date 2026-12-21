package render

import (
	"encoding/xml"
	"io"
	"strconv"
	"strings"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

// structurePageFile maps every page referenced by the paragraphs to the chapter
// being rendered, so inline page links resolve to same-chapter fragments.
func structurePageFile(paras []Paragraph) map[int]string {
	files := map[int]string{}
	for _, p := range paras {
		for _, s := range p.Spans {
			if !strings.HasPrefix(s.Href, "#page-") {
				continue
			}
			if n, err := strconv.Atoi(strings.TrimPrefix(s.Href, "#page-")); err == nil {
				files[n] = "text/chapter-001.xhtml"
			}
		}
	}
	return files
}

func structureRenderChapter(paras []Paragraph) (string, []int) {
	return chapterXHTML(chapter{paras: paras}, &assets{}, "text/chapter-001.xhtml", structurePageFile(paras))
}

func structureRenderChapterSections(paras []Paragraph, sections []section) (string, []int) {
	return chapterXHTML(chapter{paras: paras, sections: sections}, &assets{}, "text/chapter-001.xhtml", structurePageFile(paras))
}

func TestChapterXHTMLSkipsNilImageFigureAndEquation(t *testing.T) {
	paras := []Paragraph{
		{Kind: idm.KindFigure, Text: "orphan figure", Page: 1},
		{Kind: idm.KindEquation, Text: "", Alt: "Equation", Page: 1},
	}
	body, pages := structureRenderChapter(paras)
	want := "<span id=\"page-1\" role=\"doc-pagebreak\" epub:type=\"pagebreak\" aria-label=\"1\"></span>\n"
	if body != want {
		t.Errorf("body = %q, want only the page anchor %q", body, want)
	}
	if len(pages) != 1 || pages[0] != 1 {
		t.Errorf("pages = %v, want [1]", pages)
	}
	if strings.Contains(body, "<figure") || strings.Contains(body, "<p>") {
		t.Errorf("nil-image figure or equation emitted markup:\n%s", body)
	}
}

func TestGroupParagraphsCopiesAsideInEveryBranch(t *testing.T) {
	aside := func(n string, role string) *idm.Aside {
		return &idm.Aside{ID: n, Kind: "sidebar", Title: "Box " + n, Role: role}
	}
	blocks := []idm.Block{
		{
			Kind: idm.KindCode, Text: "x = 1", Mono: true, Page: 1,
			BBox: idm.Rect{X0: 72, Y0: 700, X1: 300, Y1: 720}, FontSize: 8,
			Aside:       aside("aside-code", "body"),
			Annotations: []idm.CodeAnnotation{{Line: 1, Text: "note"}},
		},
		{
			Kind: idm.KindFigure, Text: "Figure 1. A", Alt: "labels", Page: 1,
			BBox:  idm.Rect{X0: 72, Y0: 600, X1: 300, Y1: 680},
			Image: &idm.Image{Data: []byte("img"), MediaType: "image/png"},
			Aside: aside("aside-fig", "body"),
		},
		{
			Kind: idm.KindTable, Page: 1,
			BBox:  idm.Rect{X0: 72, Y0: 500, X1: 300, Y1: 580},
			Table: &idm.TableGrid{Cells: [][]string{{"A", "B"}}},
			Aside: aside("aside-table", "body"),
		},
		{
			Kind: idm.KindEquation, Page: 1, Alt: "Equation",
			BBox: idm.Rect{X0: 100, Y0: 400, X1: 300, Y1: 480}, FontSize: 10,
			Image: &idm.Image{Data: []byte("eq"), MediaType: "image/png"},
			Aside: aside("aside-eq", "body"),
		},
		{
			Kind: idm.KindTOCEntry, Text: "1 One 5", Page: 1,
			BBox: idm.Rect{X0: 72, Y0: 340, X1: 300, Y1: 352}, FontSize: 30,
			TOC:   &idm.TOCEntry{Depth: 1, Title: "One"},
			Aside: aside("aside-toc", "body"),
		},
		{
			Kind: idm.KindIndexEntry, Text: "term, 9", Page: 1,
			BBox: idm.Rect{X0: 72, Y0: 320, X1: 300, Y1: 332}, FontSize: 30,
			Index: &idm.IndexEntry{Depth: 2},
		},
		{
			Kind: idm.KindParagraph, Text: "A normal paragraph at body size that sets the reference body size.", Page: 1,
			BBox: idm.Rect{X0: 72, Y0: 260, X1: 300, Y1: 272}, FontSize: 10,
			Aside: aside("aside-para", "body"),
		},
	}

	paras := groupParagraphs(blocks, nil)
	if len(paras) != len(blocks) {
		t.Fatalf("got %d paragraphs, want %d: %v", len(paras), len(blocks), texts(paras))
	}
	wantKinds := []idm.Kind{
		idm.KindCode, idm.KindFigure, idm.KindTable, idm.KindEquation,
		idm.KindTOCEntry, idm.KindIndexEntry, idm.KindParagraph,
	}
	for i, want := range wantKinds {
		if paras[i].Kind != want {
			t.Errorf("paras[%d].Kind = %q, want %q", i, paras[i].Kind, want)
		}
	}
	for i, b := range blocks {
		if b.Aside == nil {
			continue
		}
		if paras[i].Aside == nil || paras[i].Aside.ID != b.Aside.ID {
			t.Errorf("paras[%d].Aside = %+v, want ID %q", i, paras[i].Aside, b.Aside.ID)
		}
	}
	if paras[0].Annotations == nil || len(paras[0].Annotations) != 1 || paras[0].Annotations[0].Text != "note" {
		t.Errorf("code annotations = %+v, want copied", paras[0].Annotations)
	}
	if paras[3].Alt != "Equation" || paras[3].Image == nil {
		t.Errorf("equation paragraph lost alt/image: %+v", paras[3])
	}
	if paras[4].TOC == nil || paras[4].TOC.Depth != 1 || paras[4].Level != 0 {
		t.Errorf("toc paragraph = %+v, want TOC depth 1 and no heading level", paras[4])
	}
	if paras[5].Index == nil || paras[5].Index.Depth != 2 || paras[5].Level != 0 {
		t.Errorf("index paragraph = %+v, want Index depth 2 and no heading level", paras[5])
	}
}

func TestGroupParagraphsTOCAndIndexNeverMerge(t *testing.T) {
	blocks := []idm.Block{
		{
			Kind: idm.KindTOCEntry, Text: "First entry 1", Page: 1,
			BBox: idm.Rect{X0: 72, Y0: 700, X1: 300, Y1: 710}, FontSize: 10,
			TOC: &idm.TOCEntry{Depth: 0, Title: "First entry"},
		},
		{
			Kind: idm.KindTOCEntry, Text: "Second entry 2", Page: 1,
			BBox: idm.Rect{X0: 72, Y0: 688, X1: 300, Y1: 698}, FontSize: 10,
			TOC: &idm.TOCEntry{Depth: 1, Title: "Second entry"},
		},
		{
			Kind: idm.KindIndexEntry, Text: "alpha, 3", Page: 1,
			BBox: idm.Rect{X0: 72, Y0: 660, X1: 300, Y1: 670}, FontSize: 10,
			Index: &idm.IndexEntry{Depth: 0},
		},
		{
			Kind: idm.KindIndexEntry, Text: "beta, 4", Page: 1,
			BBox: idm.Rect{X0: 72, Y0: 648, X1: 300, Y1: 658}, FontSize: 10,
			Index: &idm.IndexEntry{Depth: 1},
		},
	}
	paras := groupParagraphs(blocks, nil)
	if len(paras) != 4 {
		t.Fatalf("got %d paragraphs, want 4: %v", len(paras), texts(paras))
	}
	for i, p := range paras {
		if p.Text != blocks[i].Text {
			t.Errorf("paras[%d].Text = %q, want %q", i, p.Text, blocks[i].Text)
		}
	}
}

func TestShouldMergeAsideAndTitleGuards(t *testing.T) {
	prev := Paragraph{
		Kind: idm.KindParagraph, Text: "First line", Page: 1,
		Box: idm.Rect{X0: 72, Y0: 600, X1: 300, Y1: 610}, FontSize: 10,
	}
	next := func(aside *idm.Aside) idm.Block {
		return idm.Block{
			Kind: idm.KindParagraph, Text: "second line", Page: 1,
			BBox: idm.Rect{X0: 72, Y0: 588, X1: 300, Y1: 598}, FontSize: 10,
			Aside: aside,
		}
	}
	note := func(id, role string) *idm.Aside {
		return &idm.Aside{ID: id, Kind: "note", Title: "NOTE", Role: role}
	}

	tests := []struct {
		name string
		prev *idm.Aside
		next *idm.Aside
		want bool
	}{
		{name: "both nil merge", want: true},
		{name: "same aside id merges", prev: note("aside-1", "body"), next: note("aside-1", "body"), want: true},
		{name: "different aside ids do not merge", prev: note("aside-1", "body"), next: note("aside-2", "body")},
		{name: "nil and aside do not merge", next: note("aside-1", "body")},
		{name: "previous title role does not merge", prev: note("aside-1", "title"), next: note("aside-1", "body")},
		{name: "next title role does not merge", prev: note("aside-1", "body"), next: note("aside-1", "title")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := prev
			p.Aside = tt.prev
			if got := shouldMerge(p, next(tt.next), 0); got != tt.want {
				t.Errorf("shouldMerge = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestHeadingExclusionsForStructureKindsAndAsideTitles(t *testing.T) {
	p := bodyPara("2.2 Tokenizing text", 1, 700, 10)
	p.Aside = &idm.Aside{ID: "aside-1", Kind: "note", Title: "NOTE", Role: "title"}
	paras := []Paragraph{
		p,
		{
			Kind: idm.KindTOCEntry, Text: "Tokenizing text", Page: 1,
			Box: idm.Rect{X0: 72, Y0: 700, X1: 300, Y1: 712}, FontSize: 10,
			TOC: &idm.TOCEntry{Depth: 0, Title: "Tokenizing text"},
		},
		{
			Kind: idm.KindIndexEntry, Text: "Tokenizing text", Page: 1,
			Box: idm.Rect{X0: 72, Y0: 680, X1: 300, Y1: 692}, FontSize: 10,
			Index: &idm.IndexEntry{Depth: 0},
		},
		{
			Kind: idm.KindEquation, Text: "", Page: 1,
			Box: idm.Rect{X0: 72, Y0: 660, X1: 300, Y1: 672}, FontSize: 10,
		},
		bodyPara("An ordinary prose paragraph long enough to be the body size.", 1, 640, 10),
	}
	outline := []idm.OutlineEntry{
		{Title: "2.2 Tokenizing text", Page: 1, Level: 2, Y: 700},
	}
	got := ApplyOutlineHeadings(paras, outline)
	for i, p := range got {
		if i == 4 {
			continue
		}
		if p.Kind == idm.KindHeading || p.Level != 0 {
			t.Errorf("paras[%d] = kind %q level %d, want unreclassified", i, p.Kind, p.Level)
		}
	}

	// The title-role aside line must also not be split-joined with a number
	// sibling as a heading.
	number := Paragraph{
		Kind: idm.KindParagraph, Text: "2.2", Page: 1,
		Box: idm.Rect{X0: 72, Y0: 700, X1: 100, Y1: 712}, FontSize: 10,
	}
	title := Paragraph{
		Kind: idm.KindParagraph, Text: "Tokenizing text", Page: 1,
		Box: idm.Rect{X0: 104, Y0: 700, X1: 300, Y1: 712}, FontSize: 10,
		Aside: &idm.Aside{ID: "aside-1", Kind: "note", Title: "NOTE", Role: "title"},
	}
	joined := ApplyOutlineHeadings([]Paragraph{number, title}, []idm.OutlineEntry{
		{Title: "2.2 Tokenizing text", Page: 1, Level: 2, Y: 700},
	})
	for _, p := range joined {
		if p.Kind == idm.KindHeading {
			t.Errorf("title-role sibling was reclassified as heading: %+v", p)
		}
	}
}

func TestMarkFootnotesAndChapterRefsSkipAsides(t *testing.T) {
	doc := footnoteDoc("1 Ollivander's shop, Diagon Alley, is described later on.", 8, "1")

	plainParas := GroupParagraphs(doc.Body())
	if n := markFootnotes(plainParas, doc.Pages); n != 1 {
		t.Fatalf("control markFootnotes = %d, want 1", n)
	}

	doc.Blocks[1].Aside = &idm.Aside{ID: "aside-1", Kind: "note", Title: "NOTE", Role: "body"}
	asideParas := GroupParagraphs(doc.Body())
	if n := markFootnotes(asideParas, doc.Pages); n != 0 {
		t.Errorf("markFootnotes = %d, want 0 for a paragraph inside an aside", n)
	}

	refs := chapterRefs([]Paragraph{
		{
			Kind: idm.KindParagraph, Text: "The wand chooses the wizard.1", Page: 1,
			Spans: []idm.Span{
				{Text: "The wand chooses the wizard."},
				{Text: "1", Super: true},
			},
			Aside: &idm.Aside{ID: "aside-1", Kind: "note", Title: "NOTE", Role: "body"},
		},
		{Kind: idm.KindFootnote, Text: "1 Ollivander's shop is described later.", Page: 1},
	}, map[int]footnote{1: {index: 1, marker: "1", page: 1, id: "fn-1"}})
	if len(refs.inline) != 0 {
		t.Errorf("chapterRefs linked a reference inside an aside: %+v", refs.inline)
	}
}

func TestChapterXHTMLTOCAndIndexFlushPerPage(t *testing.T) {
	paras := []Paragraph{
		{
			Kind: idm.KindTOCEntry, Text: "Chapter One 1", Page: 7,
			TOC: &idm.TOCEntry{Depth: 0, Title: "Chapter One", Label: "1"},
			Spans: []idm.Span{
				{Text: "Chapter One", Href: "#page-1"},
				{Text: " 1"},
			},
		},
		{
			Kind: idm.KindTOCEntry, Text: "Section 2", Page: 7,
			TOC: &idm.TOCEntry{Depth: 1, Title: "Section", Label: "2"},
		},
		{
			Kind: idm.KindTOCEntry, Text: "Chapter Two 20", Page: 8,
			TOC: &idm.TOCEntry{Depth: 0, Title: "Chapter Two", Label: "20"},
		},
	}
	body, pages := structureRenderChapter(paras)
	if len(pages) != 2 || pages[0] != 7 || pages[1] != 8 {
		t.Errorf("pages = %v, want [7 8]", pages)
	}
	if got := strings.Count(body, `<ol class="toc">`); got != 2 {
		t.Fatalf("toc lists = %d, want 2 (one per page):\n%s", got, body)
	}
	if got := strings.Count(body, `</ol>`); got != 2 {
		t.Errorf("toc list closes = %d, want 2:\n%s", got, body)
	}
	for _, want := range []string{
		`id="page-7"`, `id="page-8"`,
		`<li class="toc-depth-0"><a href="#page-1">Chapter One</a> <span class="toc-page-number">1</span></li>`,
		`<li class="toc-depth-1">Section <span class="toc-page-number">2</span></li>`,
		`<li class="toc-depth-0">Chapter Two <span class="toc-page-number">20</span></li>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("body missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "<p>") {
		t.Errorf("TOC entries rendered as paragraphs:\n%s", body)
	}
	anchor7 := strings.Index(body, `id="page-7"`)
	firstList := strings.Index(body, `<ol class="toc">`)
	anchor8 := strings.Index(body, `id="page-8"`)
	secondList := firstList + 1 + strings.Index(body[firstList+1:], `<ol class="toc">`)
	if !(anchor7 < firstList && firstList < anchor8 && anchor8 < secondList) {
		t.Errorf("page anchors/list order wrong (page7 %d list1 %d page8 %d list2 %d):\n%s",
			anchor7, firstList, anchor8, secondList, body)
	}
}

func TestChapterXHTMLIndexRunFlushesPerPage(t *testing.T) {
	paras := []Paragraph{
		{
			Kind: idm.KindIndexEntry, Text: "alpha, 10", Page: 359,
			Index: &idm.IndexEntry{Depth: 0},
		},
		{
			Kind: idm.KindIndexEntry, Text: "sub, 11", Page: 359,
			Index: &idm.IndexEntry{Depth: 1},
		},
		{
			Kind: idm.KindIndexEntry, Text: "deeper, 12", Page: 360,
			Index: &idm.IndexEntry{Depth: 2},
		},
	}
	body, pages := structureRenderChapter(paras)
	if len(pages) != 2 || pages[0] != 359 || pages[1] != 360 {
		t.Errorf("pages = %v, want [359 360]", pages)
	}
	if got := strings.Count(body, `<ul class="index">`); got != 2 {
		t.Fatalf("index lists = %d, want 2:\n%s", got, body)
	}
	for _, want := range []string{
		`id="page-359"`, `id="page-360"`,
		`<li class="index-depth-0">alpha, 10</li>`,
		`<li class="index-depth-1">sub, 11</li>`,
		`<li class="index-depth-2">deeper, 12</li>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("body missing %q:\n%s", want, body)
		}
	}
	anchor := strings.Index(body, `id="page-360"`)
	firstIndexList := strings.Index(body, `<ul class="index">`)
	secondList := firstIndexList + 1 + strings.Index(body[firstIndexList+1:], `<ul class="index">`)
	if !(anchor >= 0 && secondList > anchor) {
		t.Errorf("page 360 anchor not before its list:\n%s", body)
	}
}

func TestChapterXHTMLAsideAcrossPageAndTitleRole(t *testing.T) {
	aside := func(id, kind, title, role string) *idm.Aside {
		return &idm.Aside{ID: id, Kind: kind, Title: title, Role: role}
	}
	paras := []Paragraph{
		{
			Kind: idm.KindParagraph, Text: "NOTE", Page: 1,
			Box:   idm.Rect{X0: 90, Y0: 700, X1: 160, Y1: 710},
			Aside: aside("aside-1", "note", "NOTE", "title"),
		},
		{
			Kind: idm.KindParagraph, Text: "First body.", Page: 1,
			Box:   idm.Rect{X0: 90, Y0: 680, X1: 400, Y1: 690},
			Aside: aside("aside-1", "note", "NOTE", "body"),
		},
		{
			Kind: idm.KindParagraph, Text: "Second body.", Page: 2,
			Box:   idm.Rect{X0: 90, Y0: 700, X1: 400, Y1: 710},
			Aside: aside("aside-1", "note", "NOTE", "body"),
		},
		{
			Kind: idm.KindParagraph, Text: "Outside the box.", Page: 2,
			Box: idm.Rect{X0: 72, Y0: 650, X1: 400, Y1: 660},
		},
		{
			Kind: idm.KindParagraph, Text: "Exercise body.", Page: 2,
			Box:   idm.Rect{X0: 90, Y0: 600, X1: 400, Y1: 610},
			Aside: aside("aside-2", "exercise", "Exercise 1.1", "body"),
		},
	}
	body, _ := structureRenderChapter(paras)
	if got := strings.Count(body, `<aside class="note">`); got != 1 {
		t.Fatalf("note asides = %d, want 1 (one across the page break):\n%s", got, body)
	}
	if got := strings.Count(body, `<aside class="exercise">`); got != 1 {
		t.Errorf("exercise asides = %d, want 1:\n%s", got, body)
	}
	if !strings.Contains(body, `<p class="aside-title">NOTE</p>`) {
		t.Errorf("title role not rendered as aside-title:\n%s", body)
	}
	open := strings.Index(body, `<aside class="note">`)
	page1 := strings.Index(body, `id="page-1"`)
	page2 := strings.Index(body, `id="page-2"`)
	closeNote := strings.Index(body, "</aside>")
	outside := strings.Index(body, "<p>Outside the box.</p>")
	if !(open < page1 && page1 < page2 && page2 < closeNote && closeNote < outside) {
		t.Errorf("aside/anchor order wrong (open %d p1 %d p2 %d close %d outside %d):\n%s",
			open, page1, page2, closeNote, outside, body)
	}
	exerciseOpen := strings.Index(body, `<aside class="exercise">`)
	if exerciseOpen < closeNote {
		t.Errorf("exercise aside opened before the note closed:\n%s", body)
	}
	if !strings.HasSuffix(body, "</aside>\n") {
		t.Errorf("aside not closed at chapter end:\n%s", body)
	}
}

func TestChapterXHTMLSubAndAnnotationsAndEquation(t *testing.T) {
	t.Run("sub mirrors sup", func(t *testing.T) {
		paras := []Paragraph{{
			Kind: idm.KindParagraph, Text: "H2O and x1", Page: 1,
			Spans: []idm.Span{
				{Text: "H"}, {Text: "2", Sub: true}, {Text: "O and x"},
				{Text: "1", Sub: true, Bold: true},
			},
		}}
		// A span cannot be both sub and bold in precedence order; sub wins
		// just as sup does.
		body, _ := structureRenderChapter(paras)
		prefix := "<span id=\"page-1\" role=\"doc-pagebreak\" epub:type=\"pagebreak\" aria-label=\"1\"></span>\n"
		want := prefix + "<p>H<sub>2</sub>O and x<sub>1</sub></p>\n"
		if body != want {
			t.Errorf("body = %q, want %q", body, want)
		}
	})

	t.Run("linked sub", func(t *testing.T) {
		paras := []Paragraph{{
			Kind: idm.KindParagraph, Text: "x1", Page: 1,
			Spans: []idm.Span{
				{Text: "x"},
				{Text: "1", Sub: true, Href: "https://example.com"},
			},
		}}
		body, _ := structureRenderChapter(paras)
		want := "<span id=\"page-1\" role=\"doc-pagebreak\" epub:type=\"pagebreak\" aria-label=\"1\"></span>\n" +
			"<p>x<a href=\"https://example.com\"><sub>1</sub></a></p>\n"
		if body != want {
			t.Errorf("body = %q, want %q", body, want)
		}
	})

	t.Run("annotations follow the pre", func(t *testing.T) {
		paras := []Paragraph{
			{Kind: idm.KindCode, Text: "plain", Page: 1},
			{
				Kind: idm.KindCode, Text: "a < b\nc", Page: 1,
				Annotations: []idm.CodeAnnotation{
					{Line: 1, Text: "first <note>"},
					{Line: 2, Text: "second"},
				},
			},
		}
		body, _ := structureRenderChapter(paras)
		want := "<span id=\"page-1\" role=\"doc-pagebreak\" epub:type=\"pagebreak\" aria-label=\"1\"></span>\n" +
			"<pre><code>plain</code></pre>\n" +
			"<pre><code>a &lt; b\nc</code></pre>" +
			`<aside class="listing-annotations"><ol><li>first &lt;note&gt;</li><li>second</li></ol></aside>` + "\n"
		if body != want {
			t.Errorf("body = %q, want %q", body, want)
		}
	})

	t.Run("equation figure", func(t *testing.T) {
		paras := []Paragraph{
			{
				Kind: idm.KindEquation, Page: 1, Alt: "Equation",
				Image: &idm.Image{Data: []byte("png"), MediaType: "image/png"},
			},
		}
		body, _ := structureRenderChapter(paras)
		want := "<span id=\"page-1\" role=\"doc-pagebreak\" epub:type=\"pagebreak\" aria-label=\"1\"></span>\n" +
			`<figure class="equation"><img src="../images/fig-001.png" alt="Equation"/></figure>` + "\n"
		if body != want {
			t.Errorf("body = %q, want %q", body, want)
		}
	})

	t.Run("equation custom alt", func(t *testing.T) {
		paras := []Paragraph{
			{
				Kind: idm.KindEquation, Page: 1, Alt: "y = mx + b",
				Image: &idm.Image{Data: []byte("png"), MediaType: "image/png"},
			},
		}
		body, _ := structureRenderChapter(paras)
		if !strings.Contains(body, `alt="y = mx + b"`) {
			t.Errorf("body = %q, want custom alt", body)
		}
	})
}

func TestGroupParagraphsTOCAndIndexKeepWhitespaceForSpans(t *testing.T) {
	tests := []struct {
		name      string
		kind      idm.Kind
		text      string
		spans     []idm.Span
		wantEntry string
	}{
		{
			name: "toc entry",
			kind: idm.KindTOCEntry,
			text: "  Chapter One 5 ",
			spans: []idm.Span{
				{Text: "  "},
				{Text: "Chapter One", Href: "#page-5"},
				{Text: " 5 "},
			},
			wantEntry: `<li class="toc-depth-0">  <a href="#page-5">Chapter One</a> 5 </li>`,
		},
		{
			name: "index entry",
			kind: idm.KindIndexEntry,
			text: "  attention 41 ",
			spans: []idm.Span{
				{Text: "  "},
				{Text: "attention", Href: "#page-41"},
				{Text: " 41 "},
			},
			// The chapter has no page-file map here, so the page link has no
			// destination and stays plain text; the entry's whitespace and
			// style boundaries must survive.
			wantEntry: `<li class="index-depth-1">  attention 41 </li>`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			block := idm.Block{
				Kind: tt.kind, Text: tt.text, Page: 1,
				BBox: idm.Rect{X0: 72, Y0: 700, X1: 400, Y1: 712}, FontSize: 10,
				Spans: tt.spans,
			}
			if tt.kind == idm.KindTOCEntry {
				block.TOC = &idm.TOCEntry{Depth: 0, Title: "Chapter One", Label: "5"}
			} else {
				block.Index = &idm.IndexEntry{Depth: 1}
			}
			paras := groupParagraphs([]idm.Block{block}, nil)
			if len(paras) != 1 {
				t.Fatalf("got %d paragraphs, want 1", len(paras))
			}
			if paras[0].Text != tt.text {
				t.Errorf("paragraph Text = %q, want exact %q", paras[0].Text, tt.text)
			}
			if spanText(paras[0].Spans) != paras[0].Text {
				t.Errorf("spans = %q no longer concatenate to Text %q", spanText(paras[0].Spans), paras[0].Text)
			}
			body, _ := structureRenderChapter(paras)
			if !strings.Contains(body, tt.wantEntry) {
				t.Errorf("body missing %q (whitespace or link dropped):\n%s", tt.wantEntry, body)
			}
		})
	}
}

func TestChapterXHTMLSectionAnchorAfterAside(t *testing.T) {
	aside := &idm.Aside{ID: "aside-1", Kind: "note", Title: "NOTE", Role: "body"}
	after := Paragraph{
		Kind: idm.KindParagraph, Text: "After the aside.", Page: 2,
		Box: idm.Rect{X0: 72, Y0: 690, X1: 400, Y1: 700},
	}
	sections := []section{{title: "After", anchor: "sec-01", level: 2, startPage: 2, startY: 700}}

	t.Run("paragraph path", func(t *testing.T) {
		paras := []Paragraph{
			{
				Kind: idm.KindParagraph, Text: "Inside the aside.", Page: 1,
				Box: idm.Rect{X0: 90, Y0: 700, X1: 400, Y1: 710}, Aside: aside,
			},
			after,
		}
		body, _ := structureRenderChapterSections(paras, sections)
		closeAside := strings.Index(body, "</aside>")
		anchor := strings.Index(body, `<span id="sec-01"></span>`)
		page2 := strings.Index(body, `id="page-2"`)
		if closeAside < 0 || anchor < 0 || !(closeAside < anchor && anchor < page2) {
			t.Errorf("section anchor is not after the closing aside (close %d anchor %d page2 %d):\n%s",
				closeAside, anchor, page2, body)
		}
	})

	t.Run("toc path", func(t *testing.T) {
		paras := []Paragraph{
			{
				Kind: idm.KindParagraph, Text: "Inside the aside.", Page: 1,
				Box: idm.Rect{X0: 90, Y0: 700, X1: 400, Y1: 710}, Aside: aside,
			},
			{
				Kind: idm.KindTOCEntry, Text: "Entry 5", Page: 2,
				Box: idm.Rect{X0: 72, Y0: 690, X1: 400, Y1: 700},
				TOC: &idm.TOCEntry{Depth: 0, Title: "Entry", Label: "5"},
			},
		}
		body, _ := structureRenderChapterSections(paras, sections)
		closeAside := strings.Index(body, "</aside>")
		anchor := strings.Index(body, `<span id="sec-01"></span>`)
		list := strings.Index(body, `<ol class="toc">`)
		if closeAside < 0 || anchor < 0 || list < 0 || !(closeAside < anchor && anchor < list) {
			t.Errorf("TOC section anchor is not after the closing aside (close %d anchor %d list %d):\n%s",
				closeAside, anchor, list, body)
		}
	})
}

func TestChapterXHTMLDirectAsideSwitchAndPageAnchor(t *testing.T) {
	aside1 := &idm.Aside{ID: "aside-1", Kind: "note", Title: "NOTE", Role: "body"}
	aside2 := &idm.Aside{ID: "aside-2", Kind: "exercise", Title: "Exercise 1.1", Role: "body"}
	paras := []Paragraph{
		{
			Kind: idm.KindParagraph, Text: "First aside.", Page: 1,
			Box: idm.Rect{X0: 90, Y0: 700, X1: 400, Y1: 710}, Aside: aside1,
		},
		{
			Kind: idm.KindParagraph, Text: "Second aside starts.", Page: 1,
			Box: idm.Rect{X0: 90, Y0: 680, X1: 400, Y1: 690}, Aside: aside2,
		},
		{
			Kind: idm.KindParagraph, Text: "Second aside continues.", Page: 2,
			Box: idm.Rect{X0: 90, Y0: 700, X1: 400, Y1: 710}, Aside: aside2,
		},
	}
	body, _ := structureRenderChapter(paras)
	noteOpen := strings.Index(body, `<aside class="note">`)
	noteClose := strings.Index(body, "</aside>")
	exerciseOpen := strings.Index(body, `<aside class="exercise">`)
	page2 := strings.Index(body, `id="page-2"`)
	exerciseClose := -1
	if exerciseOpen >= 0 {
		if rel := strings.Index(body[exerciseOpen:], "</aside>"); rel >= 0 {
			exerciseClose = exerciseOpen + rel
		}
	}
	if noteOpen < 0 || noteClose < 0 || exerciseOpen < 0 || page2 < 0 || exerciseClose < 0 {
		t.Fatalf("missing aside markup (note %d/%d exercise %d page2 %d/%d):\n%s",
			noteOpen, noteClose, exerciseOpen, page2, exerciseClose, body)
	}
	if !(noteOpen < noteClose && noteClose < exerciseOpen && exerciseOpen < page2 && page2 < exerciseClose) {
		t.Errorf("aside switch/page-anchor order wrong (note %d close %d exercise %d page2 %d close %d):\n%s",
			noteOpen, noteClose, exerciseOpen, page2, exerciseClose, body)
	}
}

func TestChapterXHTMLAsideWithCodeFigureTableEquationIsWellFormed(t *testing.T) {
	aside := func(role string) *idm.Aside {
		return &idm.Aside{ID: "aside-1", Kind: "sidebar", Title: "Box", Role: role}
	}
	paras := []Paragraph{
		{
			Kind: idm.KindParagraph, Text: "Box", Page: 1,
			Box: idm.Rect{X0: 90, Y0: 720, X1: 200, Y1: 732}, Aside: aside("title"),
		},
		{
			Kind: idm.KindCode, Text: "x < y", Page: 1,
			Box: idm.Rect{X0: 72, Y0: 690, X1: 400, Y1: 710}, Aside: aside("body"),
			Annotations: []idm.CodeAnnotation{{Line: 1, Text: "sets x & y"}},
		},
		{
			Kind: idm.KindFigure, Text: "Figure 1. A & B", Alt: `A < B & "q"`, Page: 1,
			Box:   idm.Rect{X0: 72, Y0: 600, X1: 400, Y1: 680},
			Image: &idm.Image{Data: []byte("fig"), MediaType: "image/png"},
			Aside: aside("body"),
		},
		{
			Kind: idm.KindTable, Page: 1,
			Box:   idm.Rect{X0: 72, Y0: 500, X1: 400, Y1: 580},
			Table: &idm.TableGrid{Cells: [][]string{{"A&B", "C<D"}}},
			Aside: aside("body"),
		},
		{
			Kind: idm.KindEquation, Alt: "Equation", Page: 1,
			Box:   idm.Rect{X0: 100, Y0: 400, X1: 400, Y1: 480},
			Image: &idm.Image{Data: []byte("eq"), MediaType: "image/png"},
			Aside: aside("body"),
		},
	}
	body, _ := structureRenderChapter(paras)

	wrapped := `<root xmlns:epub="http://www.idpf.org/2007/ops">` + body + `</root>`
	dec := xml.NewDecoder(strings.NewReader(wrapped))
	for {
		_, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("chapter XHTML is not well-formed XML: %v\n%s", err, body)
		}
	}

	if got := strings.Count(body, `<aside class="sidebar">`); got != 1 {
		t.Errorf("sidebar asides = %d, want 1:\n%s", got, body)
	}
	if got := strings.Count(body, "</aside>"); got != 2 {
		t.Errorf("total aside closes = %d, want 2 (annotations + sidebar):\n%s", got, body)
	}
	outerClose := strings.LastIndex(body, "</aside>")
	for _, marker := range []string{
		"<pre><code>", `<aside class="listing-annotations">`, "<figure>", "<table>",
		`<figure class="equation">`,
	} {
		pos := strings.Index(body, marker)
		if pos < 0 {
			t.Errorf("body missing %q:\n%s", marker, body)
			continue
		}
		if !(pos < outerClose) {
			t.Errorf("%q appears after the sidebar closed (marker %d close %d):\n%s",
				marker, pos, outerClose, body)
		}
	}
}

func TestParagraphTextStructureRules(t *testing.T) {
	paras := []Paragraph{
		{Kind: idm.KindParagraph, Text: "Before."},
		{Kind: idm.KindTOCEntry, Text: "1 One 5", TOC: &idm.TOCEntry{Depth: 0, Title: "One"}},
		{Kind: idm.KindIndexEntry, Text: "term, 9", Index: &idm.IndexEntry{Depth: 0}},
		{
			Kind: idm.KindCode, Text: "line1\nline2",
			Annotations: []idm.CodeAnnotation{
				{Line: 1, Text: "note one"},
				{Line: 2, Text: "note two"},
			},
		},
		{Kind: idm.KindEquation, Alt: "Equation"},
		{Kind: idm.KindEquation, Alt: "x = y"},
		{
			Kind: idm.KindParagraph, Text: "TODO",
			Aside: &idm.Aside{ID: "aside-1", Kind: "note", Title: "NOTE", Role: "title"},
		},
		{
			Kind: idm.KindParagraph, Text: "Body.",
			Aside: &idm.Aside{ID: "aside-1", Kind: "note", Title: "NOTE", Role: "body"},
		},
	}
	want := "Before. 1 One 5 term, 9 line1\nline2\nnote one\nnote two x = y TODO Body."
	if got := ParagraphText(paras); got != want {
		t.Errorf("ParagraphText = %q, want %q", got, want)
	}
}
