package convert

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/testpdf"
)

// diagramLabelPath returns a filled, uncurved rectangle that the layout stage
// treats as a diagram label container.
func diagramLabelPath(x0, y0, x1, y1 float64) testpdf.Path {
	return testpdf.Path{
		Ops:     []testpdf.PathOp{{Op: "re", Args: []float64{x0, y0, x1 - x0, y1 - y0}}},
		Fill:    true,
		FillRGB: [3]float64{0.93, 0.95, 0.99},
	}
}

// TestConvertReadsBoxedDiagramLabelsInReadingOrder draws four label boxes in
// a 2x2 grid inset from the page margin, so layout first interleaves the two
// columns line by line. GroupCode must regroup each box's lines and read the
// grid row by row into one code block per label.
func TestConvertReadsBoxedDiagramLabelsInReadingOrder(t *testing.T) {
	pdf := testpdf.Build(1,
		testpdf.WithLines(
			testpdf.Line{Text: "Boxed diagram example.", Size: 12, X: 40, Y: 790},
			testpdf.Line{Text: "Alpha one", Size: 10, X: 132, Y: 690, Font: "mono"},
			testpdf.Line{Text: "Beta one", Size: 10, X: 352, Y: 690, Font: "mono"},
			testpdf.Line{Text: "Alpha two", Size: 10, X: 132, Y: 674, Font: "mono"},
			testpdf.Line{Text: "Beta two", Size: 10, X: 352, Y: 674, Font: "mono"},
			testpdf.Line{Text: "Gamma one", Size: 10, X: 132, Y: 550, Font: "mono"},
			testpdf.Line{Text: "Delta one", Size: 10, X: 352, Y: 550, Font: "mono"},
			testpdf.Line{Text: "Gamma two", Size: 10, X: 132, Y: 534, Font: "mono"},
			testpdf.Line{Text: "Delta two", Size: 10, X: 352, Y: 534, Font: "mono"},
		),
		testpdf.WithPaths(1,
			diagramLabelPath(120, 640, 280, 710),
			diagramLabelPath(340, 640, 500, 710),
			diagramLabelPath(120, 500, 280, 570),
			diagramLabelPath(340, 500, 500, 570),
		),
	)

	converter, err := New(Options{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer converter.Close()

	result, err := converter.Run(context.Background(), bytes.NewReader(pdf), int64(len(pdf)),
		DocOptions{Name: "diagram-labels.pdf"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	body := chapterBody(t, result.EPUB)
	if got := strings.Count(body, "<pre><code>"); got != 4 {
		t.Fatalf("pre count = %d, want 4:\n%s", got, body)
	}
	want := []string{
		"<pre><code>Alpha one\nAlpha two</code></pre>",
		"<pre><code>Beta one\nBeta two</code></pre>",
		"<pre><code>Gamma one\nGamma two</code></pre>",
		"<pre><code>Delta one\nDelta two</code></pre>",
	}
	prev := -1
	for _, block := range want {
		at := strings.Index(body, block)
		if at < 0 {
			t.Fatalf("chapter is missing code block %q:\n%s", block, body)
		}
		if at <= prev {
			t.Errorf("code block %q is out of reading order:\n%s", block, body)
		}
		prev = at
	}
	if !strings.Contains(body, "<p>Boxed diagram example.</p>") {
		t.Errorf("page prose is missing:\n%s", body)
	}
	if got := result.Quality.Signals.CodeBlocks; got != 4 {
		t.Errorf("CodeBlocks signal = %d, want 4", got)
	}
}
