package extract_test

import (
	"bytes"
	"context"
	"math"
	"strings"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/extract"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/testpdf"
)

func extractDocBytes(t *testing.T, e *extract.PDFium, data []byte) idm.Document {
	t.Helper()
	doc, err := e.ExtractDoc(context.Background(), bytes.NewReader(data), int64(len(data)), extract.ExtractOptions{})
	if err != nil {
		t.Fatalf("ExtractDoc: %v", err)
	}
	return doc
}

func findBlock(t *testing.T, doc idm.Document, text string) idm.Block {
	t.Helper()
	for _, b := range doc.Blocks {
		if b.Text == text {
			return b
		}
	}
	var texts []string
	for _, b := range doc.Blocks {
		texts = append(texts, b.Text)
	}
	t.Fatalf("no block with exact text %q; blocks:\n%q", text, texts)
	return idm.Block{}
}

func TestExtractMonoCodeBlocks(t *testing.T) {
	pdf := testpdf.Build(1, testpdf.WithLines(
		testpdf.Line{Text: "Some prose before the code.", Size: 12, X: 72, Y: 760},
		testpdf.Line{Text: "import urllib.request", Size: 10, X: 72, Y: 730, Font: "mono"},
		testpdf.Line{Text: "with urllib.request.urlopen(url) as f:", Size: 10, X: 72, Y: 716, Font: "mono"},
		testpdf.Line{Text: "data = f.read()", Size: 10, X: 90, Y: 702, Font: "mono"},
		testpdf.Line{Text: `parts = re.split(r'([,.]|\s)', text)`, Size: 10, X: 90, Y: 688, Font: "mono"},
		testpdf.Line{Text: "x  =  1", Size: 10, X: 90, Y: 674, Font: "mono"},
		testpdf.Line{Text: "The end of the example.", Size: 12, X: 72, Y: 640},
	))

	doc := extractDocBytes(t, newExtractor(t, extract.Options{}), pdf)

	// A plain PDFium build has no glyph metrics: extraction falls back to ink
	// geometry and must leave the metrics fields zero.
	hasMono := false
	for _, b := range doc.Blocks {
		hasMono = hasMono || b.Mono
	}
	if !hasMono {
		for _, b := range doc.Blocks {
			if b.Mono || b.EmSize != 0 || b.Advance != 0 {
				t.Errorf("fallback block %q carries metrics: mono=%v em=%v advance=%v",
					b.Text, b.Mono, b.EmSize, b.Advance)
			}
		}
		return
	}

	for _, text := range []string{
		"import urllib.request",
		"with urllib.request.urlopen(url) as f:",
		"data = f.read()",
		`parts = re.split(r'([,.]|\s)', text)`,
		"x  =  1",
	} {
		b := findBlock(t, doc, text)
		if !b.Mono {
			t.Errorf("block %q: Mono = false, want true", text)
		}
		if math.Abs(b.EmSize-10) > 0.1 {
			t.Errorf("block %q: EmSize = %v, want about 10", text, b.EmSize)
		}
		if math.Abs(b.Advance-6) > 0.1 {
			t.Errorf("block %q: Advance = %v, want about 6", text, b.Advance)
		}
		if strings.Contains(b.Text, " . ") || strings.Contains(b.Text, " , ") {
			t.Errorf("block %q has bogus punctuation spacing", b.Text)
		}
	}

	indented := findBlock(t, doc, "data = f.read()")
	if indented.BBox.X0 < 88 {
		t.Errorf("indented line X0 = %v, want about 90", indented.BBox.X0)
	}

	for _, text := range []string{"Some prose before the code.", "The end of the example."} {
		b := findBlock(t, doc, text)
		if b.Mono {
			t.Errorf("prose block %q: Mono = true, want false", text)
		}
		if b.Advance != 0 {
			t.Errorf("prose block %q: Advance = %v, want 0", text, b.Advance)
		}
	}
}

func TestExtractHelveticaHyphenLineEndStillSplits(t *testing.T) {
	pdf := testpdf.Build(1, testpdf.WithLines(
		testpdf.Line{Text: "hyphenated-", Size: 12, X: 72, Y: 700},
		testpdf.Line{Text: "word", Size: 12, X: 72, Y: 686},
	))

	doc := extractDocBytes(t, newExtractor(t, extract.Options{}), pdf)
	if len(doc.Blocks) != 2 {
		t.Fatalf("blocks = %d, want 2: %+v", len(doc.Blocks), doc.Blocks)
	}
	if !strings.HasPrefix(doc.Blocks[0].Text, "hyphenated") {
		t.Errorf("first block = %q, want text starting with hyphenated", doc.Blocks[0].Text)
	}
	if strings.TrimSpace(doc.Blocks[1].Text) != "word" {
		t.Errorf("second block = %q, want word", doc.Blocks[1].Text)
	}
}
