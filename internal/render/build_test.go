package render

import (
	"strings"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

func TestBuildParagraphsAgreesWithRenderedBook(t *testing.T) {
	doc := footnoteDoc("1 Ollivander's shop, Diagon Alley, is described later on.", 8, "1")
	doc.Outline = []idm.OutlineEntry{
		{Title: "Chapter One", Page: 1, Level: 1, Y: 800},
	}

	paras := BuildParagraphs(doc)
	notes := 0
	for _, p := range paras {
		if p.Kind == idm.KindFootnote {
			notes++
		}
	}
	if notes != 1 {
		t.Fatalf("BuildParagraphs marked %d footnotes, want 1", notes)
	}

	book, err := Render(doc, Options{})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if len(book.Chapters) == 0 {
		t.Fatal("Render produced no chapters")
	}
	body := book.Chapters[0].Body
	if !strings.Contains(body, `<aside class="footnote" epub:type="footnote" role="doc-footnote" id="fn-1">`) {
		t.Errorf("chapter XHTML has no footnote aside:\n%s", body)
	}
	if !strings.Contains(body, "Ollivander") {
		t.Errorf("chapter XHTML omitted the note text:\n%s", body)
	}
}
