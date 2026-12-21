package convert

import (
	"strings"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/testpdf"
)

// indexHelveticaWidth returns Helvetica's glyph advance in 1/1000 em for the
// letters used by the synthetic fixture.
func indexHelveticaWidth(r rune) float64 {
	switch r {
	case ' ':
		return 278
	case 'a', 'b', 'd', 'e', 'g', 'h', 'n', 'o', 'p', 'q', 'u':
		return 556
	case 'c', 'k', 's', 'v', 'x', 'y', 'z':
		return 500
	case 'f', 't':
		return 278
	case 'i', 'l':
		return 222
	case 'm':
		return 833
	case 'r':
		return 333
	case 'w':
		return 722
	default:
		return 556
	}
}

func indexTextWidth(text string, size float64) float64 {
	width := 0.0
	for _, r := range text {
		width += indexHelveticaWidth(r)
	}
	return width * size / 1000
}

func indexSyntheticPDF(t *testing.T) []byte {
	t.Helper()
	const size = 8
	lines := []testpdf.Line{
		{Text: "Index", Size: 14, X: 72, Y: 780},
		{Text: "A", Size: 10, X: 72, Y: 750},
		{Text: "alpha entry 2", Size: size, X: 72, Y: 730},
		{Text: "sprocket group", Size: size, X: 72, Y: 716},
		{Text: "widget child 2", Size: size, X: 81, Y: 702},
		{Text: "frobnitz wrapped topic", Size: size, X: 81, Y: 688},
		{Text: "continuation part 2", Size: size, X: 99, Y: 674},
		{Text: "delta group", Size: size, X: 72, Y: 660},
		{Text: "and details 2", Size: size, X: 81, Y: 646},
		{Text: "beta entry 2", Size: size, X: 72, Y: 632},
		{Text: "gamma entry 2", Size: size, X: 72, Y: 618},
		{Text: "epsilon entry 2", Size: size, X: 72, Y: 604},
		{Text: "zeta entry 2", Size: size, X: 72, Y: 590},
		{Text: "subentry 2", Size: size, X: 81, Y: 576},
	}
	var links []testpdf.Link
	for _, l := range lines {
		if !strings.HasSuffix(l.Text, " 2") {
			continue
		}
		prefix := strings.TrimSuffix(l.Text, "2")
		x0 := l.X + indexTextWidth(prefix, size) + 0.5
		x1 := l.X + indexTextWidth(l.Text, size) + 2
		links = append(links, testpdf.Link{
			Page: 2, X0: x0, Y0: l.Y - 3, X1: x1, Y1: l.Y + size + 2,
			TargetPage: 2, TargetY: 700,
		})
	}

	return testpdf.Build(2,
		testpdf.WithPages(
			[]testpdf.Line{
				{Text: "Chapter one body text for the synthetic index book.", Size: 12, X: 72, Y: 760},
				{Text: "A second line of ordinary prose keeps the page body sized.", Size: 12, X: 72, Y: 744},
			},
			lines,
		),
		testpdf.WithOutline(
			testpdf.Bookmark{Title: "Chapter One", Page: 1},
			testpdf.Bookmark{Title: "Index", Page: 2},
			testpdf.Bookmark{Title: "A", Page: 2},
		),
		testpdf.WithLinks(links...),
	)
}

func TestSyntheticIndexEntriesDepthContinuationAndLinks(t *testing.T) {
	result := runConvert(t, indexSyntheticPDF(t))
	body := chapterBody(t, result.EPUB)

	if got := strings.Count(body, `<ul class="index">`); got != 1 {
		t.Fatalf("index lists = %d, want 1:\n%s", got, body)
	}
	if got := strings.Count(body, `<li class="index-depth-`); got != 10 {
		t.Fatalf("index entries = %d, want 10:\n%s", got, body)
	}
	if got := strings.Count(body, `<li class="index-depth-0">`); got != 7 {
		t.Errorf("depth-0 entries = %d, want 7:\n%s", got, body)
	}
	if got := strings.Count(body, `<li class="index-depth-1">`); got != 3 {
		t.Errorf("depth-1 entries = %d, want 3:\n%s", got, body)
	}
	for _, want := range []string{
		`<li class="index-depth-0">alpha entry `,
		`<li class="index-depth-0">sprocket group</li>`,
		`<li class="index-depth-1">widget child `,
		`<li class="index-depth-0">beta entry `,
		`<li class="index-depth-1">subentry `,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("index XHTML missing %q:\n%s", want, body)
		}
	}

	// Wrapped continuations are one entry each, including the headword whose
	// continuation sits exactly one level deeper and begins with "and".
	joined := []struct {
		start string
		text  string
	}{
		{`<li class="index-depth-1">frobnitz wrapped topic `, "frobnitz wrapped topic continuation part "},
		{`<li class="index-depth-0">delta group `, "delta group and details "},
	}
	for _, j := range joined {
		i := strings.Index(body, j.start)
		if i < 0 {
			t.Errorf("joined continuation entry missing %q:\n%s", j.start, body)
			continue
		}
		end := i + strings.Index(body[i:], "</li>")
		li := body[i:end]
		if !strings.Contains(li, j.text) {
			t.Errorf("joined entry = %q, want text %q", li, j.text)
		}
		if !strings.Contains(li, `<a href="chapter-`) || !strings.Contains(li, `#page-2">2</a>`) {
			t.Errorf("joined entry lost its page-number link: %q", li)
		}
	}
	for _, notWant := range []string{
		`<li class="index-depth-1">continuation part`,
		`<li class="index-depth-1">and details`,
		`<li class="index-depth-0">frobnitz`,
	} {
		if strings.Contains(body, notWant) {
			t.Errorf("continuation became its own entry (%q):\n%s", notWant, body)
		}
	}
	if got := strings.Count(body, "<a "); got != 9 {
		t.Errorf("index page-number links = %d, want 9:\n%s", got, body)
	}
	for _, href := range []string{`href="chapter-`, `#page-2">2</a>`} {
		if !strings.Contains(body, href) {
			t.Errorf("index page-number links were dropped, missing %q:\n%s", href, body)
		}
	}

	// The outline-matched letter heading stays a heading, not an entry.
	if !strings.Contains(body, "<h1>A</h1>") {
		t.Errorf("letter heading was not kept as a heading:\n%s", body)
	}
	if !strings.Contains(body, "<h1>Index</h1>") {
		t.Errorf("index title was not kept as a heading:\n%s", body)
	}
}
