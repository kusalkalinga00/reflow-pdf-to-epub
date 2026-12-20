package render

import (
	"strings"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

func codeBlock(text string, page int) idm.Block {
	return idm.Block{
		Kind:       idm.KindCode,
		Text:       text,
		Page:       page,
		BBox:       idm.Rect{X0: 72, Y0: 600, X1: 400, Y1: 660},
		Confidence: 1,
		FontSize:   8,
		Mono:       true,
		EmSize:     8,
		Advance:    4.8,
	}
}

func TestRenderCodeBlockEscapesAndPreservesBytes(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{
			name: "escapes markup characters",
			text: `if a < b && c > "d" {`,
			want: `<pre><code>if a &lt; b &amp;&amp; c &gt; "d" {</code></pre>`,
		},
		{
			name: "keeps indentation and blank lines byte-exact",
			text: "def f():\n    if x < 1:\n\n        return \"a & b\"",
			want: "<pre><code>def f():\n    if x &lt; 1:\n\n        return \"a &amp; b\"</code></pre>",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			doc := document([]idm.Block{codeBlock(tc.text, 1)}, 1)
			book, err := Render(doc, Options{})
			if err != nil {
				t.Fatalf("Render: %v", err)
			}
			if len(book.Chapters) != 1 {
				t.Fatalf("got %d chapters, want 1", len(book.Chapters))
			}
			body := book.Chapters[0].Body
			if !strings.Contains(body, tc.want) {
				t.Errorf("body missing exact code block:\nwant substring: %q\ngot body:\n%s", tc.want, body)
			}
			if strings.Count(body, "<pre><code>") != 1 || strings.Count(body, "</code></pre>") != 1 {
				t.Errorf("code block markup count is wrong:\n%s", body)
			}
		})
	}
}

func TestGroupParagraphsPassesCodeThroughVerbatim(t *testing.T) {
	code := "    indented()\n\n  after blank"
	block := codeBlock(code, 1)
	block.BBox = idm.Rect{X0: 72, Y0: 640, X1: 300, Y1: 680}

	paras := GroupParagraphs([]idm.Block{
		line("Before the listing.", 1, 700, 710, 10),
		block,
		line("After the listing.", 1, 600, 610, 10),
	})

	if len(paras) != 3 {
		t.Fatalf("got %d paragraphs, want 3: %+v", len(paras), paras)
	}
	if paras[0].Kind != idm.KindParagraph || paras[0].Text != "Before the listing." {
		t.Errorf("first paragraph = %+v", paras[0])
	}
	if paras[1].Kind != idm.KindCode || paras[1].Text != code {
		t.Errorf("code paragraph = %+v, want text %q", paras[1], code)
	}
	if paras[1].Spans != nil {
		t.Errorf("code paragraph spans = %+v, want nil", paras[1].Spans)
	}
	if paras[2].Kind != idm.KindParagraph || paras[2].Text != "After the listing." {
		t.Errorf("last paragraph = %+v", paras[2])
	}
}

func TestCodeExcludedFromHeadingsAndBodySize(t *testing.T) {
	code := codeBlock("big code", 1)
	code.FontSize = 20
	code.BBox = idm.Rect{X0: 72, Y0: 640, X1: 300, Y1: 680}

	paras := GroupParagraphs([]idm.Block{
		line("A long body paragraph that is set in the normal size.", 1, 700, 710, 10),
		code,
	})
	if len(paras) != 2 {
		t.Fatalf("got %d paragraphs, want 2", len(paras))
	}
	if paras[1].Kind != idm.KindCode {
		t.Errorf("code kind = %q, want code", paras[1].Kind)
	}
	if paras[1].Level != 0 {
		t.Errorf("code level = %d, want 0", paras[1].Level)
	}
	if got := bodySize(paras); got != 10 {
		t.Errorf("bodySize = %v, want 10 (code size must not count)", got)
	}

	// The character weighting is what makes a large code listing dangerous:
	// without excluding code, it would outweigh the prose and become the body.
	weighted := []Paragraph{
		{Kind: idm.KindParagraph, Text: "body text", FontSize: 10},
		{Kind: idm.KindCode, Text: strings.Repeat("x", 200), FontSize: 20},
	}
	if got := bodySize(weighted); got != 10 {
		t.Errorf("bodySize with long code = %v, want 10", got)
	}
}

func TestCodeIsNotMarkedAsFootnote(t *testing.T) {
	paras := []Paragraph{
		{Kind: idm.KindParagraph, Text: "The prose cites [1] in this sentence.", Page: 1, FontSize: 10,
			Box: idm.Rect{X0: 72, Y0: 700, X1: 300, Y1: 710}},
		{Kind: idm.KindCode, Text: "1 a small monospace line at the foot of the page.", Page: 1, FontSize: 8,
			Box: idm.Rect{X0: 72, Y0: 60, X1: 300, Y1: 68}},
	}
	pages := []idm.Page{{Number: 1, Width: 595, Height: 842}}

	if got := markFootnotes(paras, pages); got != 0 {
		t.Errorf("markFootnotes = %d, want 0", got)
	}
	if paras[1].Kind != idm.KindCode {
		t.Errorf("code kind changed to %q", paras[1].Kind)
	}
}

func TestInlineXHTMLRendersMonoSpansAsCode(t *testing.T) {
	resolveAll := func(href string) (string, bool) { return href, true }
	cases := []struct {
		name    string
		text    string
		spans   []idm.Span
		resolve func(string) (string, bool)
		want    string
	}{
		{
			name: "mono run",
			text: "call f() now",
			spans: []idm.Span{
				{Text: "call "},
				{Text: "f()", Mono: true},
				{Text: " now"},
			},
			want: `call <code>f()</code> now`,
		},
		{
			name:  "mono run escapes markup",
			text:  "x < y",
			spans: []idm.Span{{Text: "x < y", Mono: true}},
			want:  `<code>x &lt; y</code>`,
		},
		{
			name: "mono run inside a link",
			text: "see docs",
			spans: []idm.Span{
				{Text: "see "},
				{Text: "docs", Mono: true, Href: "https://example.com"},
			},
			resolve: resolveAll,
			want:    `see <a href="https://example.com"><code>docs</code></a>`,
		},
		{
			name:  "mono superscript",
			text:  "x2",
			spans: []idm.Span{{Text: "x2", Mono: true, Super: true}},
			want:  `<sup><code>x2</code></sup>`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := inlineXHTML(tc.text, tc.spans, nil, tc.resolve); got != tc.want {
				t.Errorf("inlineXHTML = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestParagraphTextKeepsCodeLineBreaks(t *testing.T) {
	cases := []struct {
		name  string
		paras []Paragraph
		want  string
	}{
		{
			name: "code alone",
			paras: []Paragraph{
				{Kind: idm.KindCode, Text: "line one\n  line two"},
			},
			want: "line one\n  line two",
		},
		{
			name: "between prose paragraphs",
			paras: []Paragraph{
				{Kind: idm.KindParagraph, Text: "Before."},
				{Kind: idm.KindCode, Text: "line one\n  line two"},
				{Kind: idm.KindParagraph, Text: "After."},
			},
			want: "Before. line one\n  line two After.",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ParagraphText(tc.paras); got != tc.want {
				t.Errorf("ParagraphText = %q, want %q", got, tc.want)
			}
		})
	}
}
