package convert

import (
	"strings"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/testpdf"
)

func TestSyntheticSummaryBoxBulletsBecomeLists(t *testing.T) {
	// 0x95 is the WinAnsi bullet glyph; the Helvetica encoding maps it to •.
	pdf := testpdf.Build(1,
		testpdf.WithLines(
			testpdf.Line{Text: "A synthetic prose line runs across the top of the page column for this fixture.", Size: 12, X: 72, Y: 740},
			testpdf.Line{Text: "Another synthetic prose line keeps the character-weighted body size stable at twelve points.", Size: 12, X: 72, Y: 726},
			testpdf.Line{Text: "More ordinary prose sits above the summary box and establishes the column.", Size: 12, X: 72, Y: 712},
			testpdf.Line{Text: "This chapter covers", Size: 14, X: 105, Y: 535},
			testpdf.Line{Text: "\x95 First invented item that", Size: 12, X: 105, Y: 510},
			testpdf.Line{Text: "wraps onto a second line.", Size: 12, X: 117, Y: 496},
			testpdf.Line{Text: "\x95 Second invented item.", Size: 12, X: 105, Y: 482},
			testpdf.Line{Text: "A closing prose line below the box returns to the main body column.", Size: 12, X: 72, Y: 440},
		),
		testpdf.WithPaths(1,
			coloredRect(90, 465, 540, 560, 0.97, 0.96, 0.91),
		),
	)

	result := runConvert(t, pdf)
	body := chapterBody(t, result.EPUB)

	want := "<aside class=\"summary\">\n" +
		"<p class=\"aside-title\">This chapter covers</p>\n" +
		"<ul class=\"bullets\">\n" +
		"<li>First invented item that wraps onto a second line.</li>\n" +
		"<li>Second invented item.</li>\n" +
		"</ul>\n" +
		"</aside>\n"
	if !strings.Contains(body, want) {
		t.Fatalf("summary box bullets not rendered as a list; want:\n%s\nbody:\n%s", want, body)
	}
	if strings.Contains(body, "•") {
		t.Errorf("bullet glyph leaked into list markup:\n%s", body)
	}
	if result.Quality.Signals.ListItems != 2 {
		t.Errorf("listItems signal = %d, want 2", result.Quality.Signals.ListItems)
	}
}
