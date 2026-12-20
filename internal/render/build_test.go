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

func TestBuildParagraphsKeepsCompoundHyphensTheDocumentUses(t *testing.T) {
	doc := idm.Document{
		Meta:  idm.Metadata{Title: "Test", Language: "en"},
		Pages: []idm.Page{{Number: 1, Width: 595, Height: 842, Provenance: idm.ProvenanceDigital, TextCoverage: 0.4}},
		Blocks: []idm.Block{
			line("We use self-attention in every layer.", 1, 700, 710, 10),
			line("Then each self-", 1, 600, 610, 10),
			line("attention head and each effi-", 1, 588, 598, 10),
			line("cient kernel run.", 1, 576, 586, 10),
		},
	}

	paras := BuildParagraphs(doc)
	if len(paras) != 2 {
		t.Fatalf("got %d paragraphs, want 2: %q", len(paras), texts(paras))
	}
	if want := "Then each self-attention head and each efficient kernel run."; paras[1].Text != want {
		t.Errorf("text = %q, want %q", paras[1].Text, want)
	}
}
