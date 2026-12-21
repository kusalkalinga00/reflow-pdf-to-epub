package convert

import (
	"strings"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/testpdf"
)

func TestInlineMathSymbolFontAndSubscript(t *testing.T) {
	pdf := testpdf.Build(1,
		testpdf.WithPages([]testpdf.Line{
			{Text: "The quick harbor glows under a pale moon while boats drift.", Size: 12, X: 72, Y: 790},
			{Text: "A second line keeps the body size steady at twelve points.", Size: 12, X: 72, Y: 776},
			{Text: "aw", Size: 12, X: 72, Y: 740, Font: "symbol"},
			{Text: "A quiet harbor holds x", Size: 12, X: 72, Y: 700},
			{Text: "4", Size: 7, X: 188, Y: 698},
			{Text: "A closing prose line finishes the page here.", Size: 12, X: 72, Y: 660},
		}),
	)

	result := runConvert(t, pdf)
	body := chapterBody(t, result.EPUB)

	if !strings.Contains(body, "<p>αω</p>") {
		t.Errorf("Symbol font text was not extracted as αω:\n%s", body)
	}
	if !strings.Contains(result.Text, "αω") {
		t.Errorf("ParagraphText = %q, want αω present as Unicode", result.Text)
	}
	if !strings.Contains(body, "<p>A quiet harbor holds x<sub>4</sub></p>") {
		t.Errorf("lowered subscript digit did not render as <sub>:\n%s", body)
	}
	if strings.Contains(result.Text, "\uf077") || strings.Contains(result.Text, "\uf061") {
		t.Errorf("private-use code points leaked into reading text: %q", result.Text)
	}
	for _, r := range body {
		if r >= 0xE000 && r <= 0xF8FF {
			t.Errorf("private-use code point U+%04X leaked into chapter XHTML:\n%s", r, body)
			break
		}
	}
}
