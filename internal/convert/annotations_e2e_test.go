package convert

import (
	"strings"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/testpdf"
)

func TestSyntheticListingMarginAnnotations(t *testing.T) {
	pdf := testpdf.Build(1, testpdf.WithLines(
		testpdf.Line{Text: "The quick brown fox jumps over the lazy dog while the printer hums quietly in the background.", Size: 12, X: 72, Y: 790},
		testpdf.Line{Text: "This second prose line keeps the character-weighted body font size stable at twelve points.", Size: 12, X: 72, Y: 776},
		testpdf.Line{Text: "More ordinary prose sits above the listing so the document body size stays at twelve points.", Size: 12, X: 72, Y: 762},
		testpdf.Line{Text: "Listing 1.1 A synthetic listing with margin notes", Size: 11, X: 105, Y: 640},
		testpdf.Line{Text: "Caption band note", Size: 10, X: 80, Y: 615},
		testpdf.Line{Text: "a = 1", Size: 10, X: 72, Y: 590, Font: "mono"},
		testpdf.Line{Text: "b = 2", Size: 10, X: 72, Y: 576, Font: "mono"},
		testpdf.Line{Text: "c = a + b", Size: 10, X: 72, Y: 562, Font: "mono"},
		testpdf.Line{Text: "Right margin note", Size: 10, X: 330, Y: 560},
		testpdf.Line{Text: "d = c * 2", Size: 10, X: 72, Y: 548, Font: "mono"},
		testpdf.Line{Text: "e = d + 1", Size: 10, X: 72, Y: 534, Font: "mono"},
		testpdf.Line{Text: "print(e)", Size: 10, X: 72, Y: 520, Font: "mono"},
		testpdf.Line{Text: "After the listing, ordinary body prose continues in the reading flow for the page.", Size: 12, X: 72, Y: 470},
		testpdf.Line{Text: "Another prose line after the listing confirms the note text was not prose.", Size: 12, X: 72, Y: 456},
	))

	result := runConvert(t, pdf)
	body := chapterBody(t, result.EPUB)

	if got := strings.Count(body, "<pre><code>"); got != 1 {
		t.Fatalf("pre count = %d, want 1:\n%s", got, body)
	}
	wantCode := "a = 1\nb = 2\nc = a + b\nd = c * 2\ne = d + 1\nprint(e)"
	if !strings.Contains(body, "<pre><code>"+wantCode+"</code></pre>") {
		t.Errorf("chapter is missing exact six-line code block:\n%s", body)
	}
	if got := strings.Count(body, `<aside class="listing-annotations">`); got != 1 {
		t.Fatalf("listing-annotations asides = %d, want 1:\n%s", got, body)
	}

	preEnd := strings.Index(body, "</code></pre>")
	if preEnd < 0 {
		t.Fatalf("no code block close in:\n%s", body)
	}
	preEnd += len("</code></pre>")
	asideStart := strings.Index(body[preEnd:], `<aside class="listing-annotations">`)
	if asideStart != 0 {
		t.Errorf("aside does not immediately follow the pre (offset %d):\n%s", asideStart, body)
	}
	asideStart += preEnd
	asideEndRel := strings.Index(body[asideStart:], "</aside>")
	if asideEndRel < 0 {
		t.Fatalf("aside is not closed:\n%s", body)
	}
	asideEnd := asideStart + asideEndRel + len("</aside>")
	aside := body[asideStart:asideEnd]
	if got := strings.Count(aside, "<li>"); got != 2 {
		t.Errorf("annotation entries = %d, want 2: %s", got, aside)
	}
	if !strings.Contains(aside, "<li>Caption band note</li>") {
		t.Errorf("caption-band note missing from annotations: %s", aside)
	}
	if !strings.Contains(aside, "<li>Right margin note</li>") {
		t.Errorf("right margin note missing from annotations: %s", aside)
	}
	if strings.Index(aside, "Caption band note") > strings.Index(aside, "Right margin note") {
		t.Errorf("annotations are not top-down: %s", aside)
	}
	if strings.Contains(body[preEnd:asideStart], "<p>") {
		t.Errorf("a paragraph sits between the pre and the annotations:\n%s", body)
	}
	if rest := strings.TrimLeft(body[asideEnd:], "\n"); !strings.HasPrefix(rest, "<p>After the listing") {
		t.Errorf("prose after the listing is missing or displaced:\n%s", body)
	}
	for _, text := range []string{"Caption band note", "Right margin note"} {
		if got := strings.Count(body, text); got != 1 {
			t.Errorf("annotation %q appears %d times in the chapter, want once", text, got)
		}
	}
	for _, want := range []string{"Listing 1.1 A synthetic listing with margin notes", "After the listing, ordinary body prose continues in the reading flow for the page."} {
		if !strings.Contains(body, want) {
			t.Errorf("chapter is missing %q:\n%s", want, body)
		}
	}
}
