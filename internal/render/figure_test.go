package render

import (
	"strings"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

func figureBlock(text, alt string, page int, data []byte, mediaType string) idm.Block {
	return idm.Block{
		Kind:       idm.KindFigure,
		Text:       text,
		Alt:        alt,
		Page:       page,
		BBox:       idm.Rect{X0: 72, Y0: 300, X1: 400, Y1: 600},
		Confidence: 1,
		Image:      &idm.Image{Data: data, MediaType: mediaType},
	}
}

func TestGroupParagraphsCarriesFigureFields(t *testing.T) {
	spans := []idm.Span{
		{Text: "Figure 1. "},
		{Text: "Caption", Bold: true},
	}
	block := figureBlock("Figure 1. Caption", "labels inside the figure", 1, []byte("img"), "image/png")
	block.Cover = true
	block.Spans = spans

	paras := GroupParagraphs([]idm.Block{block})
	if len(paras) != 1 {
		t.Fatalf("got %d paragraphs, want 1: %v", len(paras), texts(paras))
	}
	p := paras[0]
	if p.Kind != idm.KindFigure {
		t.Errorf("kind = %q, want figure", p.Kind)
	}
	if p.Text != block.Text {
		t.Errorf("text = %q, want %q", p.Text, block.Text)
	}
	if p.Alt != block.Alt {
		t.Errorf("alt = %q, want %q", p.Alt, block.Alt)
	}
	if !p.Cover {
		t.Error("cover flag was lost")
	}
	if len(p.Spans) != len(spans) || spanText(p.Spans) != spanText(spans) {
		t.Errorf("spans = %+v, want %+v", p.Spans, spans)
	}
	if p.Image != block.Image {
		t.Error("image pointer was not carried over")
	}
}

func TestFigureWithoutImageKeepsExistingHandling(t *testing.T) {
	block := idm.Block{
		Kind:     idm.KindFigure,
		Text:     "Figure placeholder",
		Page:     1,
		BBox:     idm.Rect{X0: 72, Y0: 300, X1: 400, Y1: 600},
		FontSize: 10,
	}

	paras := GroupParagraphs([]idm.Block{block})
	if len(paras) != 1 || paras[0].Kind != idm.KindParagraph {
		t.Fatalf("paragraphs = %+v, want one plain paragraph", paras)
	}
	if paras[0].Text != "Figure placeholder" {
		t.Errorf("text = %q, want Figure placeholder", paras[0].Text)
	}
}

func TestFigureWithLargeFontSizeNeverBecomesAHeading(t *testing.T) {
	block := figureBlock("Big figure", "labels", 1, []byte("img"), "image/jpeg")
	block.FontSize = 48
	doc := document([]idm.Block{
		block,
		line("Body text in a normal size and long enough to describe the page.", 1, 200, 210, 10),
	}, 1)

	paras := BuildParagraphs(doc)
	for _, p := range paras {
		if p.Kind == idm.KindHeading {
			t.Fatalf("figure became a heading: %+v", p)
		}
		if p.Kind == idm.KindFigure && p.Text != "Big figure" {
			t.Errorf("figure caption = %q, want Big figure", p.Text)
		}
	}
}

func TestClassifyHeadingsNeverPromotesFigures(t *testing.T) {
	paras := []Paragraph{
		{
			Kind: idm.KindFigure, Text: "Big figure", FontSize: 48, Page: 1,
			Box: idm.Rect{X0: 72, Y0: 300, X1: 400, Y1: 600},
		},
		{
			Kind: idm.KindParagraph, Text: "Body text that sets the body size for this document.", FontSize: 10, Page: 1,
			Box: idm.Rect{X0: 72, Y0: 200, X1: 400, Y1: 210},
		},
	}

	classifyHeadings(paras)
	if paras[0].Kind != idm.KindFigure || paras[0].Level != 0 {
		t.Errorf("figure was promoted to kind %q level %d", paras[0].Kind, paras[0].Level)
	}
}

func TestRenderFigureXHTML(t *testing.T) {
	tests := []struct {
		name    string
		block   idm.Block
		want    string
		notWant string
	}{
		{
			name:  "caption and alt",
			block: figureBlock("Figure 1. The process", "A diagram of the process", 1, []byte("jpg"), "image/jpeg"),
			want:  `<figure><img src="../images/fig-001.jpg" alt="A diagram of the process"/><figcaption>Figure 1. The process</figcaption></figure>`,
		},
		{
			name:    "empty caption",
			block:   figureBlock("", "Logo", 1, []byte("jpg"), "image/jpeg"),
			want:    `<figure><img src="../images/fig-001.jpg" alt="Logo"/></figure>`,
			notWant: "<figcaption>",
		},
		{
			name:  "escaped alt and caption",
			block: figureBlock(`Caption <1> & "all"`, `A < B & "quoted"`, 1, []byte("jpg"), "image/jpeg"),
			want:  `<figure><img src="../images/fig-001.jpg" alt="A &lt; B &amp; &#34;quoted&#34;"/><figcaption>Caption &lt;1&gt; &amp; &#34;all&#34;</figcaption></figure>`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc := document([]idm.Block{
				line("Before the figure.", 1, 700, 710, 10),
				tt.block,
			}, 1)

			book, err := Render(doc, Options{})
			if err != nil {
				t.Fatalf("Render: %v", err)
			}
			body := book.Chapters[0].Body
			if !strings.Contains(body, tt.want) {
				t.Errorf("body does not contain %q:\n%s", tt.want, body)
			}
			if tt.notWant != "" && strings.Contains(body, tt.notWant) {
				t.Errorf("body contains %q:\n%s", tt.notWant, body)
			}
		})
	}
}

func TestRenderFigureCaptionSpans(t *testing.T) {
	tests := []struct {
		name  string
		text  string
		spans []idm.Span
		want  string
	}{
		{
			name: "link",
			text: "See the source.",
			spans: []idm.Span{
				{Text: "See the "},
				{Text: "source", Href: "https://example.com/source"},
				{Text: "."},
			},
			want: `<figcaption>See the <a href="https://example.com/source">source</a>.</figcaption>`,
		},
		{
			name: "bold and italic",
			text: "The engine diagram",
			spans: []idm.Span{
				{Text: "The "},
				{Text: "engine", Bold: true},
				{Text: " "},
				{Text: "diagram", Italic: true},
			},
			want: `<figcaption>The <strong>engine</strong> <em>diagram</em></figcaption>`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			block := figureBlock(tt.text, "Diagram", 1, []byte("jpg"), "image/jpeg")
			block.Spans = tt.spans
			doc := document([]idm.Block{
				line("Before the figure.", 1, 700, 710, 10),
				block,
			}, 1)

			book, err := Render(doc, Options{})
			if err != nil {
				t.Fatalf("Render: %v", err)
			}
			if body := book.Chapters[0].Body; !strings.Contains(body, tt.want) {
				t.Errorf("body does not contain %q:\n%s", tt.want, body)
			}
		})
	}
}

func TestParagraphTextIncludesFigureCaptionsNotAlt(t *testing.T) {
	doc := document([]idm.Block{
		line("Body text.", 1, 700, 710, 10),
		figureBlock("Figure 1. Caption text", "ALT LABEL", 1, []byte("img"), "image/jpeg"),
	}, 1)

	got := ParagraphText(BuildParagraphs(doc))
	want := "Body text. Figure 1. Caption text"
	if got != want {
		t.Errorf("ParagraphText = %q, want %q", got, want)
	}
	if strings.Contains(got, "ALT LABEL") {
		t.Errorf("ParagraphText includes alt text: %q", got)
	}
}

func TestFigureAssetsKeepDedupeAndMediaTypeExtensions(t *testing.T) {
	doc := document([]idm.Block{
		figureBlock("", "", 1, []byte("same-bytes"), "image/jpeg"),
		figureBlock("", "", 1, []byte("same-bytes"), "image/jpeg"),
		figureBlock("", "", 1, []byte("png-bytes"), "image/png"),
	}, 1)

	book, err := Render(doc, Options{})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if len(book.Images) != 2 {
		t.Fatalf("images = %d, want 2 after deduplication: %+v", len(book.Images), book.Images)
	}
	if book.Images[0].Name != "fig-001.jpg" {
		t.Errorf("first image name = %q, want fig-001.jpg", book.Images[0].Name)
	}
	if book.Images[1].Name != "fig-002.png" {
		t.Errorf("second image name = %q, want fig-002.png", book.Images[1].Name)
	}
	body := book.Chapters[0].Body
	if strings.Count(body, `src="../images/fig-001.jpg"`) != 2 {
		t.Errorf("first image not referenced twice:\n%s", body)
	}
	if strings.Count(body, `src="../images/fig-002.png"`) != 1 {
		t.Errorf("png image not referenced once:\n%s", body)
	}
}
