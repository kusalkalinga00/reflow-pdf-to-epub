package render

import (
	"strings"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

func TestAsideOpenClose(t *testing.T) {
	if got := asideOpen(nil); got != "" {
		t.Errorf("asideOpen(nil) = %q, want empty", got)
	}
	cases := []string{"note", "exercise", "sidebar", "summary"}
	for _, kind := range cases {
		a := &idm.Aside{ID: "aside-1", Kind: kind, Role: "body"}
		want := `<aside class="` + kind + `">` + "\n"
		if got := asideOpen(a); got != want {
			t.Errorf("asideOpen(%s) = %q, want %q", kind, got, want)
		}
	}
	if got := asideClose(); got != "</aside>\n" {
		t.Errorf("asideClose() = %q, want %q", got, "</aside>\n")
	}
}

func TestChapterAsideRendersTitleAndCodeInside(t *testing.T) {
	mk := func(role string) *idm.Aside {
		return &idm.Aside{ID: "aside-1", Kind: "sidebar", Title: "Boxed idea heading", Role: role}
	}
	paras := []Paragraph{
		{Kind: idm.KindParagraph, Text: "Boxed idea heading", Page: 1,
			Box: idm.Rect{X0: 100, Y0: 500, X1: 300, Y1: 512}, Aside: mk("title")},
		{Kind: idm.KindCode, Text: "x = 1", Page: 1,
			Box: idm.Rect{X0: 100, Y0: 470, X1: 300, Y1: 490}, Aside: mk("body")},
		{Kind: idm.KindParagraph, Text: "Prose inside the box.", Page: 1,
			Box: idm.Rect{X0: 100, Y0: 440, X1: 400, Y1: 450}, Aside: mk("body")},
	}
	body, _ := structureRenderChapter(paras)
	order := []string{
		`<aside class="sidebar">`,
		`<p class="aside-title">Boxed idea heading</p>`,
		`<pre><code>x = 1</code></pre>`,
		`<p>Prose inside the box.</p>`,
		`</aside>`,
	}
	pos := 0
	for _, want := range order {
		idx := strings.Index(body[pos:], want)
		if idx < 0 {
			t.Fatalf("body missing %q after offset %d:\n%s", want, pos, body)
		}
		pos += idx + len(want)
	}
	if strings.Count(body, `<aside class="sidebar">`) != 1 {
		t.Errorf("sidebar asides = %d, want 1:\n%s", strings.Count(body, `<aside class="sidebar">`), body)
	}
	if strings.Count(body, "</aside>") != 1 {
		t.Errorf("aside closes = %d, want 1:\n%s", strings.Count(body, "</aside>"), body)
	}
}
