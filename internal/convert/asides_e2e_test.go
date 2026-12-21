package convert

import (
	"strings"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/testpdf"
)

func TestSyntheticAsidesTitleCodeAndNote(t *testing.T) {
	pdf := testpdf.Build(1,
		testpdf.WithLines(
			testpdf.Line{Text: "A synthetic prose line runs across the top of the page column for this fixture.", Size: 12, X: 72, Y: 740},
			testpdf.Line{Text: "Another synthetic prose line keeps the character-weighted body size stable at twelve points.", Size: 12, X: 72, Y: 726},
			testpdf.Line{Text: "More ordinary prose sits above the sidebar box and establishes the page text column.", Size: 12, X: 72, Y: 712},
			testpdf.Line{Text: "Sidebar heading title", Size: 14, X: 105, Y: 535},
			testpdf.Line{Text: "Sidebar body line one stays in the reading flow.", Size: 12, X: 105, Y: 510},
			testpdf.Line{Text: "Sidebar body line two stays in the reading flow.", Size: 12, X: 105, Y: 496},
			testpdf.Line{Text: "x = 1", Size: 8, X: 105, Y: 470, Font: "mono"},
			testpdf.Line{Text: "NOTE This is an inset note with important details.", Size: 12, X: 96, Y: 330},
			testpdf.Line{Text: "It continues on the following line of the note.", Size: 12, X: 96, Y: 316},
			testpdf.Line{Text: "A closing prose line below the note returns to the main body column.", Size: 12, X: 72, Y: 285},
			testpdf.Line{Text: "Exercise 1.1 Synthetic exercise title", Size: 14, X: 105, Y: 195},
			testpdf.Line{Text: "Exercise body text explains the task.", Size: 12, X: 105, Y: 170},
			testpdf.Line{Text: "More exercise body text follows here.", Size: 12, X: 105, Y: 156},
		),
		testpdf.WithPaths(1,
			coloredRect(90, 380, 540, 560, 0.97, 0.96, 0.91),
			coloredRect(90, 60, 540, 220, 0.97, 0.96, 0.91),
		),
	)

	result := runConvert(t, pdf)
	body := chapterBody(t, result.EPUB)

	for _, want := range []string{
		`<aside class="sidebar">`,
		`<p class="aside-title">Sidebar heading title</p>`,
		`<aside class="note">`,
		`<p class="aside-title">NOTE</p>`,
		`<aside class="exercise">`,
		`<p class="aside-title">Exercise 1.1 Synthetic exercise title</p>`,
		"Sidebar body line one stays in the reading flow.",
		"Sidebar body line two stays in the reading flow.",
		`<pre><code>x = 1</code></pre>`,
		"This is an inset note with important details.",
		"It continues on the following line of the note.",
		"Exercise body text explains the task.",
		"More exercise body text follows here.",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("body missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "<p>NOTE ") {
		t.Errorf("NOTE label stayed glued to body text:\n%s", body)
	}

	// The title is separated from its body paragraph by the aside-title markup.
	titleIdx := strings.Index(body, `<p class="aside-title">Sidebar heading title</p>`)
	sidebarBodyIdx := strings.Index(body, "<p>Sidebar body line one stays in the reading flow.")
	if titleIdx < 0 || sidebarBodyIdx < 0 || sidebarBodyIdx <= titleIdx {
		t.Errorf("sidebar title/body order wrong:\n%s", body)
	}
	sidebarOpen := strings.LastIndex(body[:titleIdx], `<aside class="sidebar">`)
	if sidebarOpen < 0 {
		t.Errorf("sidebar aside not opened before its title:\n%s", body)
	}
	// The mono line stays a <pre> inside the sidebar aside, after the body lines.
	preIdx := strings.Index(body, `<pre><code>x = 1</code></pre>`)
	closeIdx := -1
	if sidebarOpen >= 0 && sidebarBodyIdx >= 0 {
		closeIdx = sidebarBodyIdx + strings.Index(body[sidebarBodyIdx:], "</aside>")
	}
	if preIdx < 0 || closeIdx < 0 || preIdx < sidebarBodyIdx || preIdx > closeIdx {
		t.Errorf("mono line not kept as <pre> inside the sidebar aside (pre %d body %d close %d):\n%s",
			preIdx, sidebarBodyIdx, closeIdx, body)
	}
}
