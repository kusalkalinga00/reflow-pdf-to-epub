package convert

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/testpdf"
)

func TestConvertJoinsSplitCodeRow(t *testing.T) {
	pdf := testpdf.Build(1, testpdf.WithLines(
		testpdf.Line{Text: "first row", Size: 10, X: 72, Y: 760, Font: "mono"},
		testpdf.Line{Text: "alpha", Size: 10, X: 72, Y: 740, Font: "mono"},
		testpdf.Line{Text: "# note", Size: 10, X: 220, Y: 740, Font: "mono"},
	))

	converter, err := New(Options{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer converter.Close()

	result, err := converter.Run(context.Background(), bytes.NewReader(pdf), int64(len(pdf)),
		DocOptions{Name: "code-rows.pdf"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	body := chapterBody(t, result.EPUB)
	if strings.Count(body, "<pre><code>") != 1 {
		t.Fatalf("pre count = %d, want 1:\n%s", strings.Count(body, "<pre><code>"), body)
	}
	const wantCode = "<pre><code>first row\nalpha                    # note</code></pre>"
	if !strings.Contains(body, wantCode) {
		t.Errorf("chapter is missing joined code block:\nwant: %q\ngot:\n%s", wantCode, body)
	}
}
