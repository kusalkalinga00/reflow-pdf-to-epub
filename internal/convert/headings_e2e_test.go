package convert

import (
	"strings"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/testpdf"
)

func headBodyOnly(t *testing.T, html string) string {
	t.Helper()
	var out strings.Builder
	for {
		start := strings.Index(html, "<head>")
		if start < 0 {
			out.WriteString(html)
			break
		}
		out.WriteString(html[:start])
		html = html[start:]
		end := strings.Index(html, "</head>")
		if end < 0 {
			break
		}
		html = html[end+len("</head>"):]
	}
	return out.String()
}

func TestSyntheticRunningHeadAndBackCoverDisplayText(t *testing.T) {
	pages := [][]testpdf.Line{
		{
			{Text: "Deep Learning Basics", Size: 20, X: 72, Y: 760},
			{Text: "This is the first body paragraph on page one with ordinary prose.", Size: 12, X: 72, Y: 700},
			{Text: "More ordinary prose continues here to establish the body size.", Size: 12, X: 72, Y: 684},
			{Text: "And a third line of prose on page one keeps it stable.", Size: 12, X: 72, Y: 668},
		},
		{
			{Text: "Second Chapter", Size: 20, X: 72, Y: 760},
			{Text: "Body text on page two is also set at twelve points for reading.", Size: 12, X: 72, Y: 700},
			{Text: "Another line of body text on page two.", Size: 12, X: 72, Y: 684},
		},
		{
			// One-off section running head at the top edge of page three.
			{Text: "Deep Learning Basics", Size: 9, X: 220, Y: 812},
			{Text: "Body text on page three continues the discussion with prose.", Size: 12, X: 72, Y: 600},
			{Text: "More body prose on page three.", Size: 12, X: 72, Y: 584},
		},
		{
			// Back-cover style display text that matches no outline entry.
			{Text: "BUILD SOMETHING BIG", Size: 24, X: 72, Y: 600},
			{Text: "Back cover blurb text remains as ordinary content.", Size: 12, X: 72, Y: 540},
		},
	}

	pdf := testpdf.Build(4,
		testpdf.WithPages(pages...),
		testpdf.WithOutline(
			testpdf.Bookmark{Title: "Deep Learning Basics", Page: 1, Y: 772},
			testpdf.Bookmark{Title: "Second Chapter", Page: 2, Y: 772},
		),
	)

	result := runConvert(t, pdf)
	body := chapterBody(t, result.EPUB)
	visible := headBodyOnly(t, body)

	// The real printed headings are kept at their outline levels.
	for _, want := range []string{"<h1>Deep Learning Basics</h1>", "<h1>Second Chapter</h1>"} {
		if !strings.Contains(visible, want) {
			t.Errorf("missing heading %s:\n%s", want, body)
		}
	}

	// The one-off top-edge running head was marked furniture and is not
	// rendered; only the real printed heading carries the title.
	if got := strings.Count(visible, "Deep Learning Basics"); got != 1 {
		t.Errorf("Deep Learning Basics appears %d times in the body, want 1 (running head removed):\n%s", got, body)
	}

	// Unmatched display text on the back-cover page is content, not a heading.
	if strings.Contains(body, "<h1>BUILD SOMETHING BIG</h1>") {
		t.Errorf("back-cover display text stayed a heading:\n%s", body)
	}
	if !strings.Contains(visible, "<p>BUILD SOMETHING BIG</p>") {
		t.Errorf("back-cover display text was not kept as a paragraph:\n%s", body)
	}
	if !strings.Contains(visible, "Back cover blurb text remains as ordinary content.") {
		t.Errorf("back-cover blurb was dropped:\n%s", body)
	}
}
