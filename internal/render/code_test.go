package render

import (
	"encoding/xml"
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
	if got := inkBodySize(paras); got != 10 {
		t.Errorf("bodySize = %v, want 10 (code size must not count)", got)
	}

	// The character weighting is what makes a large code listing dangerous:
	// without excluding code, it would outweigh the prose and become the body.
	weighted := []Paragraph{
		{Kind: idm.KindParagraph, Text: "body text", FontSize: 10},
		{Kind: idm.KindCode, Text: strings.Repeat("x", 200), FontSize: 20},
	}
	if got := inkBodySize(weighted); got != 10 {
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

func TestOutlineHeadingNotMergedOnCodePage(t *testing.T) {
	// Prose gaps on a page with a listing are not line leading. Sampling them
	// raised the merge limit and swallowed the outline heading into the next
	// sentence, so ApplyOutlineHeadings could no longer match it.
	blocks := []idm.Block{
		line("Exercise 2.2", 1, 700, 710, 10),
		line("The code for the data loader:", 1, 675, 685, 10),
		codeBlock("dataloader = create()", 1),
		line("First result:", 1, 650, 660, 10),
		codeBlock("result = run()", 1),
		line("Second result:", 1, 625, 635, 10),
		codeBlock("print(result)", 1),
		line("Third result:", 1, 600, 610, 10),
	}

	doc := document(blocks, 1)
	doc.Outline = []idm.OutlineEntry{{Title: "Exercise 2.2", Page: 1, Level: 3}}

	paras := BuildParagraphs(doc)
	if len(paras) < 2 {
		t.Fatalf("got %d paragraphs, want at least 2", len(paras))
	}
	first := paras[0]
	if first.Kind != idm.KindHeading || first.Text != "Exercise 2.2" || first.Level != 3 {
		t.Fatalf("first paragraph = (kind %q, text %q, level %d), want Exercise 2.2 heading level 3",
			first.Kind, first.Text, first.Level)
	}
	if paras[1].Text != "The code for the data loader:" {
		t.Errorf("second paragraph = %q, want unmerged prose", paras[1].Text)
	}
}

func TestHyphenatedLineJoinsItsContinuationOnCodePage(t *testing.T) {
	// On a page with a listing the merge limit falls back to 2.2x line height.
	// A continuation line with descenders sits a little further down by ink
	// bottom, which must not split a word broken across lines.
	tests := []struct {
		name  string
		first string
		want  int
	}{
		{name: "hyphenated word joins", first: "and the class label corre-", want: 1},
		{name: "plain line at the same gap stays apart", first: "and the class label", want: 2},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			blocks := []idm.Block{
				codeBlock("x = 1", 1),
				line(tt.first, 1, 600, 610, 10),
				line("sponding to a single example.", 1, 577, 587, 10),
			}
			var prose int
			for _, p := range GroupParagraphs(blocks) {
				if p.Kind == idm.KindParagraph {
					prose++
				}
			}
			if prose != tt.want {
				t.Errorf("got %d prose paragraphs, want %d", prose, tt.want)
			}
		})
	}
}

func TestEscapeCode(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{name: "markup", in: `a < b & c > d`, want: `a &lt; b &amp; c &gt; d`},
		{name: "newline stays literal", in: "a\nb", want: "a\nb"},
		{name: "tab stays literal", in: "a\tb", want: "a\tb"},
		{name: "carriage return", in: "a\rb", want: "a&#xD;b"},
		{name: "nul and vertical tab", in: "a\x00b\x0bc", want: "a\uFFFDb\uFFFDc"},
		{name: "other illegal controls", in: "a\x01b\x1fc", want: "a\uFFFDb\uFFFDc"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := escapeCode(tc.in); got != tc.want {
				t.Errorf("escapeCode(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}

	input := "line\twith\ttabs\r\nsecond\x00line\x0b"
	escaped := escapeCode(input)
	var parsed struct {
		XMLName xml.Name
		Text    string `xml:",chardata"`
	}
	if err := xml.Unmarshal([]byte("<root>"+escaped+"</root>"), &parsed); err != nil {
		t.Fatalf("escaped code is not valid XML: %v (escaped %q)", err, escaped)
	}
	want := "line\twith\ttabs\r\nsecond\uFFFDline\uFFFD"
	if parsed.Text != want {
		t.Errorf("parsed text = %q, want %q", parsed.Text, want)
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
