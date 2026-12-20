package convert

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/tables"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/testpdf"
)

func TestConvertRendersMonospaceListingAsCodeBlock(t *testing.T) {
	pdf := testpdf.Build(1, testpdf.WithLines(
		testpdf.Line{Text: "Prose before the listing.", Size: 12, X: 72, Y: 760},
		testpdf.Line{Text: "def add(a, b):", Size: 10, X: 72, Y: 730, Font: "mono"},
		testpdf.Line{Text: "total = a + b", Size: 10, X: 96, Y: 716, Font: "mono"},
		testpdf.Line{Text: "if total < 10:", Size: 10, X: 96, Y: 702, Font: "mono"},
		testpdf.Line{Text: `print("small")`, Size: 10, X: 120, Y: 688, Font: "mono"},
		testpdf.Line{Text: "Prose after the listing.", Size: 12, X: 72, Y: 650},
	))

	converter, err := New(Options{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer converter.Close()

	result, err := converter.Run(context.Background(), bytes.NewReader(pdf), int64(len(pdf)),
		DocOptions{Name: "code.pdf"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	body := chapterBody(t, result.EPUB)

	const wantCode = "<pre><code>def add(a, b):\n    total = a + b\n    if total &lt; 10:\n        print(\"small\")</code></pre>"
	if strings.Count(body, "<pre><code>") != 1 {
		t.Fatalf("pre count = %d, want 1:\n%s", strings.Count(body, "<pre><code>"), body)
	}
	if !strings.Contains(body, wantCode) {
		t.Errorf("chapter is missing exact code block:\nwant: %q\ngot:\n%s", wantCode, body)
	}
	if !strings.Contains(body, "<p>Prose before the listing.</p>") {
		t.Errorf("prose before listing is missing:\n%s", body)
	}
	if !strings.Contains(body, "<p>Prose after the listing.</p>") {
		t.Errorf("prose after listing is missing:\n%s", body)
	}

	before := strings.Index(body, "<p>Prose before the listing.</p>")
	code := strings.Index(body, "<pre><code>")
	after := strings.Index(body, "<p>Prose after the listing.</p>")
	if before < 0 || code < 0 || after < 0 || !(before < code && code < after) {
		t.Errorf("content is out of order (before %d, code %d, after %d):\n%s", before, code, after, body)
	}

	if got := result.Quality.Signals.CodeBlocks; got != 1 {
		t.Errorf("CodeBlocks signal = %d, want 1", got)
	}
	if got := result.Quality.Signals.CodeAsText; got != 0 {
		t.Errorf("CodeAsText signal = %d, want 0", got)
	}
}

func TestConvertKeepsCodeInsideRuledRegionAsCodeBlock(t *testing.T) {
	pdf := testpdf.Build(1,
		testpdf.WithLines(
			testpdf.Line{Text: "Listing inside a ruled box:", Size: 12, X: 72, Y: 720},
			testpdf.Line{Text: "alpha   beta", Size: 10, X: 72, Y: 690, Font: "mono"},
			testpdf.Line{Text: "gamma   delta", Size: 10, X: 72, Y: 675, Font: "mono"},
		),
		testpdf.WithRules(
			testpdf.LineRule{X0: 60, Y0: 705, X1: 400, Y1: 705},
			testpdf.LineRule{X0: 60, Y0: 660, X1: 400, Y1: 660},
			testpdf.LineRule{X0: 60, Y0: 660, X1: 60, Y1: 705},
			testpdf.LineRule{X0: 400, Y0: 660, X1: 400, Y1: 705},
		),
	)

	converter, err := New(Options{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer converter.Close()

	result, err := converter.Run(context.Background(), bytes.NewReader(pdf), int64(len(pdf)),
		DocOptions{Name: "ruled-code.pdf"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	body := chapterBody(t, result.EPUB)
	if strings.Contains(body, "<table>") {
		t.Errorf("code inside a ruled box became a table:\n%s", body)
	}
	const wantCode = "<pre><code>alpha   beta\ngamma   delta</code></pre>"
	if !strings.Contains(body, wantCode) {
		t.Errorf("chapter is missing ruled code block:\nwant: %q\ngot:\n%s", wantCode, body)
	}
	if got := result.Quality.Signals.RecoveredTables; got != 0 {
		t.Errorf("RecoveredTables signal = %d, want 0", got)
	}
}

func tableRules() []tables.Rule {
	return []tables.Rule{
		{Horizontal: true, Y: 705, X0: 60, X1: 400, Page: 1},
		{Horizontal: true, Y: 660, X0: 60, X1: 400, Page: 1},
	}
}

func tableWords() []idm.Word {
	return []idm.Word{
		{Text: "alpha", Box: idm.Rect{X0: 72, Y0: 688, X1: 102, Y1: 696}},
		{Text: "beta", Box: idm.Rect{X0: 140, Y0: 688, X1: 170, Y1: 696}},
		{Text: "gamma", Box: idm.Rect{X0: 72, Y0: 673, X1: 102, Y1: 681}},
		{Text: "delta", Box: idm.Rect{X0: 140, Y0: 673, X1: 170, Y1: 681}},
	}
}

func tableTestDoc(blocks ...idm.Block) idm.Document {
	return idm.Document{
		Meta: idm.Metadata{Title: "Ruled", Language: "en"},
		Pages: []idm.Page{{
			Number: 1, Width: 595, Height: 842,
			Provenance: idm.ProvenanceDigital, TextCoverage: 0.4,
		}},
		Blocks: blocks,
	}
}

func TestApplyTablesSkipsCodeWordsWhenGathering(t *testing.T) {
	code := idm.Block{
		Kind:       idm.KindCode,
		Text:       "alpha   beta\ngamma   delta",
		Page:       1,
		BBox:       idm.Rect{X0: 70, Y0: 670, X1: 180, Y1: 700},
		Confidence: 1,
		FontSize:   8,
		Mono:       true,
		EmSize:     8,
		Advance:    6,
		Words:      tableWords(),
	}
	prose := idm.Block{
		Kind:       idm.KindParagraph,
		Text:       "Prose inside the ruled region.",
		Page:       1,
		BBox:       idm.Rect{X0: 80, Y0: 665, X1: 160, Y1: 675},
		Confidence: 1,
		FontSize:   10,
	}

	out := (&Converter{rules: tableRules()}).applyTables(tableTestDoc(code, prose))
	if len(out.Blocks) != 2 {
		t.Fatalf("got %d blocks, want 2: %+v", len(out.Blocks), out.Blocks)
	}
	if out.Blocks[0].Kind != idm.KindCode || out.Blocks[0].Text != code.Text {
		t.Errorf("first block = %+v, want code block preserved", out.Blocks[0])
	}
	if out.Blocks[1].Kind != idm.KindParagraph || out.Blocks[1].Text != prose.Text {
		t.Errorf("second block = %+v, want prose block preserved", out.Blocks[1])
	}
	for _, b := range out.Blocks {
		if b.Kind == idm.KindTable {
			t.Errorf("KindCode words were gathered into a table: %+v", b.Table)
		}
	}
}

func TestApplyTablesKeepsCodeBlockInsideRecoveredTable(t *testing.T) {
	code := idm.Block{
		Kind:       idm.KindCode,
		Text:       "alpha   beta\ngamma   delta",
		Page:       1,
		BBox:       idm.Rect{X0: 75, Y0: 670, X1: 165, Y1: 700},
		Confidence: 1,
		FontSize:   8,
		Mono:       true,
		EmSize:     8,
		Advance:    6,
	}
	prose := idm.Block{
		Kind:       idm.KindParagraph,
		Text:       "alpha beta gamma delta",
		Page:       1,
		BBox:       idm.Rect{X0: 72, Y0: 673, X1: 170, Y1: 696},
		Confidence: 1,
		FontSize:   10,
		Words:      tableWords(),
	}

	out := (&Converter{rules: tableRules()}).applyTables(tableTestDoc(code, prose))
	var sawCode, sawTable bool
	for _, b := range out.Blocks {
		switch b.Kind {
		case idm.KindCode:
			if b.Text == code.Text {
				sawCode = true
			}
		case idm.KindTable:
			sawTable = true
		}
	}
	if !sawCode {
		t.Errorf("KindCode block was removed by table replacement: %+v", out.Blocks)
	}
	if !sawTable {
		t.Errorf("prose words did not recover a table: %+v", out.Blocks)
	}
}

func chapterBody(t *testing.T, data []byte) string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("epub is not a zip: %v", err)
	}
	var bodies []string
	for _, f := range zr.File {
		if !strings.HasPrefix(f.Name, "OEBPS/text/chapter-") || !strings.HasSuffix(f.Name, ".xhtml") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open chapter: %v", err)
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatalf("read chapter: %v", err)
		}
		bodies = append(bodies, string(b))
	}
	if len(bodies) == 0 {
		t.Fatal("no chapter XHTML found")
	}
	return strings.Join(bodies, "\n")
}
