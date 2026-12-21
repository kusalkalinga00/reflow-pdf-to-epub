package render

import (
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/normalize"
)

// BuildParagraphs is the single place a document's paragraphs are built, so the quality score
// and the rendered book always describe the same paragraphs. Line-end hyphens are judged
// against how the whole document spells each word mid-line.
func BuildParagraphs(doc idm.Document) []Paragraph {
	body := doc.Body()
	paras := groupParagraphs(body, normalize.CollectHyphenEvidence(body))
	paras = ApplyOutlineHeadings(paras, doc.Outline)
	markFootnotes(paras, doc.Pages)
	return paras
}
