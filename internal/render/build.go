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
	paras := groupParagraphs(body, normalize.CollectHyphenEvidence(hyphenEvidenceBlocks(body)))
	paras = ApplyOutlineHeadings(paras, doc.Outline)
	markFootnotes(paras, doc.Pages)
	return paras
}

// hyphenEvidenceBlocks is the body plus the text of code margin annotations.
// Annotations leave the text flow when they attach to a listing, but they are
// still prose: how they spell a word mid-line is evidence for line-end hyphens
// elsewhere in the book.
func hyphenEvidenceBlocks(body []idm.Block) []idm.Block {
	out := body
	copied := false
	for _, b := range body {
		if b.Kind != idm.KindCode {
			continue
		}
		for _, a := range b.Annotations {
			if !copied {
				out = append([]idm.Block(nil), body...)
				copied = true
			}
			out = append(out, idm.Block{Kind: idm.KindParagraph, Text: a.Text, Page: b.Page})
		}
	}
	return out
}
