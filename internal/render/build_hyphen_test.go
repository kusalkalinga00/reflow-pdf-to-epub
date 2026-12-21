package render

import (
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/normalize"
)

func TestHyphenEvidenceIncludesCodeAnnotations(t *testing.T) {
	body := []idm.Block{
		{Kind: idm.KindParagraph, Text: "a plain line", Page: 1},
		{Kind: idm.KindCode, Text: "x = 1", Page: 1, Mono: true,
			Annotations: []idm.CodeAnnotation{{Line: 1, Text: "keeps the gizmo-widget pairing"}}},
	}
	got := hyphenEvidenceBlocks(body)
	if len(got) != 3 || got[2].Text != "keeps the gizmo-widget pairing" {
		t.Fatalf("evidence blocks = %+v, want body plus the annotation text", got)
	}
	if len(body) != 2 {
		t.Fatalf("body was modified: %+v", body)
	}

	// The joined word keeps its hyphen only because the annotation spells it.
	paras := groupParagraphs([]idm.Block{
		{Kind: idm.KindParagraph, Text: "the gizmo-", Page: 1, FontSize: 10,
			BBox: idm.Rect{X0: 72, Y0: 700, X1: 300, Y1: 710}},
		{Kind: idm.KindParagraph, Text: "widget pairing holds", Page: 1, FontSize: 10,
			BBox: idm.Rect{X0: 72, Y0: 686, X1: 300, Y1: 696}},
	}, normalize.CollectHyphenEvidence(got))
	if len(paras) != 1 || paras[0].Text != "the gizmo-widget pairing holds" {
		t.Fatalf("paragraph = %+v, want the hyphen kept from annotation evidence", paras)
	}
}
