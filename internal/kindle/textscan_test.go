package kindle

import "testing"

func TestScanTextMatchesTheComparisonContract(t *testing.T) {
	cases := []struct {
		name   string
		input  string
		text   string
		images int
	}{
		{
			name:  "entities decoded and skipped elements ignored",
			input: `<html><head><title>Title text</title><style>p { color: red; }</style><script>if (a < b) { alert("x"); }</script></head><body><p>A &amp; B &lt; C&nbsp;D</p><!-- hidden --></body></html>`,
			text:  "A&B<CD",
		},
		{
			name:   "image tags counted outside skipped elements",
			input:  `<head><title>t</title></head><body><img src="a.png" alt="A"/><IMG src="b.png" alt="B"></body>`,
			text:   "",
			images: 2,
		},
		{
			name:  "greater than inside an attribute is not a tag end",
			input: `<p title="a > b">Hello</p>`,
			text:  "Hello",
		},
		{
			name: "pre and table text stays in reading order",
			input: `<body><pre>line one
  line two</pre><table><tr><td>Cell A</td><td>Cell B</td></tr></table></body>`,
			text: "lineonelinetwoCellACellB",
		},
		{
			name:  "all unicode whitespace removed including nbsp",
			input: "<p>a\u00a0b\u2003c\u3000d\r\n\te</p>",
			text:  "abcde",
		},
		{
			name:   "cdda document with comment and image",
			input:  `<!DOCTYPE html><html><head><title>T</title></head><body><img src="x.png" alt="X"/><!--comment--><p>One</p><img src="y.png" alt="Y"/></body></html>`,
			text:   "One",
			images: 2,
		},
		{
			name:  "numeric and named entities",
			input: `<p>&#65;&#x42;&nbsp;&quot;&apos;</p>`,
			text:  `AB"'`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			text, images := scanText([]byte(tc.input))
			if text != tc.text {
				t.Errorf("text = %q, want %q", text, tc.text)
			}
			if images != tc.images {
				t.Errorf("images = %d, want %d", images, tc.images)
			}
		})
	}
}

func TestNormalizeLabelCollapsesUnicodeWhitespaceAndTrims(t *testing.T) {
	cases := map[string]string{
		"  Two   Words  ":         "Two Words",
		"Double\u00a0\u00a0Space": "Double Space",
		"Line\nBreak\tHere":       "Line Break Here",
		"Clean":                   "Clean",
	}
	for in, want := range cases {
		if got := normalizeLabel(in); got != want {
			t.Errorf("normalizeLabel(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestScanDocumentClassifiesKindleEmbedImages(t *testing.T) {
	text, stats := scanDocument([]byte(`<body><p>Words</p><img src="kindle:embed:0001?mime=image/jpg" alt="A"/><img src='../images/x.png' alt='B'/><img alt="C"/></body>`))
	if text != "Words" {
		t.Errorf("text = %q, want Words", text)
	}
	if stats.total != 3 || stats.embedded != 1 || stats.unrewritten != 2 {
		t.Errorf("stats = %+v, want total 3 embedded 1 unrewritten 2", stats)
	}
}

func TestIndexClosingTagIsCaseInsensitiveWithoutBoundaryFalseMatches(t *testing.T) {
	s := `<title>One</title><SCRIPT>x</SCRIPT><style>y</STYLE ><scriptx>no</scriptx>`
	cases := []struct {
		from int
		name string
		want int
	}{
		{1, "title", 10},
		{20, "script", 27},
		{40, "style", 44},
		{60, "scriptx", 64},
		{60, "script", -1},
	}
	for _, tc := range cases {
		if got := indexClosingTag(s, tc.from, tc.name); got != tc.want {
			t.Errorf("indexClosingTag(from=%d, name=%q) = %d, want %d", tc.from, tc.name, got, tc.want)
		}
	}
}
