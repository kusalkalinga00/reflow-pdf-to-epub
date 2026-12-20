package render

import "github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"

// BuildParagraphs is the single place a document's paragraphs are built, so the quality score
// and the rendered book always describe the same paragraphs.
func BuildParagraphs(doc idm.Document) []Paragraph {
	paras := GroupParagraphs(doc.Body())
	markFootnotes(paras, doc.Pages)
	return paras
}
