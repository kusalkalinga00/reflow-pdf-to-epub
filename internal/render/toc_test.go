package render

import (
	"strings"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

func tocParagraph(text string, depth int, label string, spans ...idm.Span) Paragraph {
	return Paragraph{
		Kind:  idm.KindTOCEntry,
		Text:  text,
		Spans: spans,
		TOC:   &idm.TOCEntry{Depth: depth, Label: label},
	}
}

func TestTOCXHTMLRendersListWithWrappedPageNumberAndLinks(t *testing.T) {
	paras := []Paragraph{
		tocParagraph("One 1", 1, "1",
			idm.Span{Text: "One", Href: "#page-1"},
			idm.Span{Text: " "},
			idm.Span{Text: "1", Href: "#page-1"},
		),
	}
	got := tocXHTML(paras, &assets{})
	want := "<ol class=\"toc\">\n" +
		"<li class=\"toc-depth-1\"><a href=\"#page-1\">One</a> <span class=\"toc-page-number\"><a href=\"#page-1\">1</a></span></li>\n" +
		"</ol>\n"
	if got != want {
		t.Errorf("tocXHTML = %q, want %q", got, want)
	}
}

func TestTOCXHTMLWrapsOnlyLabelSuffixAndDoesNotDuplicate(t *testing.T) {
	paras := []Paragraph{
		tocParagraph("Two 22", 0, "22", idm.Span{Text: "Two 22"}),
		tocParagraph("No label suffix", 2, "9", idm.Span{Text: "No label suffix"}),
		tocParagraph("A & B 7", 3, "7"),
		tocParagraph("Clamped", -1, ""),
		tocParagraph("Clamped high", 9, ""),
	}
	got := tocXHTML(paras, &assets{})

	if strings.Count(got, "22") != 1 {
		t.Errorf("page label 22 duplicated or dropped:\n%s", got)
	}
	if !strings.Contains(got, `Two <span class="toc-page-number">22</span>`) {
		t.Errorf("label suffix was not wrapped:\n%s", got)
	}
	if strings.Contains(got, `No label suffix<span class="toc-page-number">`) || strings.Contains(got, `>9<`) {
		t.Errorf("non-suffix label was wrapped:\n%s", got)
	}
	if !strings.Contains(got, `A &amp; B <span class="toc-page-number">7</span>`) {
		t.Errorf("label suffix with markup was not escaped/wrapped:\n%s", got)
	}
	// Depths are clamped into 0..3.
	for _, class := range []string{
		"toc-depth-0", "toc-depth-2", "toc-depth-3",
	} {
		if !strings.Contains(got, `<li class="`+class+`">`) {
			t.Errorf("missing class %s:\n%s", class, got)
		}
	}
	if strings.Contains(got, "toc-depth-4") || strings.Contains(got, "toc-depth--1") {
		t.Errorf("depth was not clamped:\n%s", got)
	}
}

func TestTOCXHTMLFallsBackToPlainTextOnMismatchedSpans(t *testing.T) {
	paras := []Paragraph{
		tocParagraph("Broken 5", 0, "5",
			idm.Span{Text: "does not match"},
		),
	}
	got := tocXHTML(paras, &assets{})
	if !strings.Contains(got, `Broken <span class="toc-page-number">5</span>`) {
		t.Errorf("mismatched spans did not fall back cleanly:\n%s", got)
	}
	if strings.Contains(got, "does not match") {
		t.Errorf("unrelated span text leaked into output:\n%s", got)
	}
}

func TestTOCInternalLinkResolvesAcrossChapters(t *testing.T) {
	paras := []Paragraph{
		tocParagraph("Chapter Two 2", 0, "2",
			idm.Span{Text: "Chapter Two", Href: "#page-2"},
			idm.Span{Text: " "},
			idm.Span{Text: "2", Href: "#page-2"},
		),
	}
	pageFile := map[int]string{
		1: "text/chapter-001.xhtml",
		2: "text/chapter-002.xhtml",
	}
	body, _ := chapterXHTML(chapter{paras: paras}, &assets{}, "text/chapter-001.xhtml", pageFile)
	if !strings.Contains(body, `href="chapter-002.xhtml#page-2"`) {
		t.Errorf("cross-chapter TOC link was not resolved:\n%s", body)
	}
	if strings.Contains(body, `href="#page-2"`) {
		t.Errorf("cross-chapter TOC link stayed unresolved:\n%s", body)
	}
}
