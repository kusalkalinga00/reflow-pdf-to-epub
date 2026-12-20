package convert_test

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/convert"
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

	converter, err := convert.New(convert.Options{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer converter.Close()

	result, err := converter.Run(context.Background(), bytes.NewReader(pdf), int64(len(pdf)),
		convert.DocOptions{Name: "code.pdf"})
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
