package render

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/epub"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/validate"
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

func TestParagraphTextIncludesFigureCaptionsAndAlt(t *testing.T) {
	tests := []struct {
		name string
		fig  idm.Block
		want string
	}{
		{
			name: "caption then alt",
			fig:  figureBlock("Figure 1. Caption text", "ALT LABEL", 1, []byte("img"), "image/jpeg"),
			want: "Body text. Figure 1. Caption text ALT LABEL",
		},
		{
			name: "alt only without caption",
			fig:  figureBlock("", "ALT LABEL", 1, []byte("img"), "image/jpeg"),
			want: "Body text. ALT LABEL",
		},
		{
			name: "empty caption and alt contribute nothing",
			fig:  figureBlock("", "", 1, []byte("img"), "image/jpeg"),
			want: "Body text.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc := document([]idm.Block{
				line("Body text.", 1, 700, 710, 10),
				tt.fig,
			}, 1)
			if got := ParagraphText(BuildParagraphs(doc)); got != tt.want {
				t.Errorf("ParagraphText = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRenderTakesFlaggedCoverInASingleChapterBook(t *testing.T) {
	cover := figureBlock("", "", 1, []byte("cover-art"), "image/jpeg")
	cover.Cover = true
	cover.BBox = idm.Rect{X0: 0, Y0: 0, X1: 595, Y1: 842}
	doc := document([]idm.Block{
		cover,
		line("Chapter body starts here.", 2, 700, 710, 10),
	}, 2)

	book, err := Render(doc, Options{})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if book.Cover == nil || string(book.Cover.Data) != "cover-art" {
		t.Fatalf("cover = %+v, want the flagged cover", book.Cover)
	}
	if len(book.Chapters) != 1 {
		t.Fatalf("got %d chapters, want 1 with no empty chapter: %v", len(book.Chapters), chapterTitlesOf(book))
	}
	body := book.Chapters[0].Body
	if strings.Contains(body, "<figure") {
		t.Errorf("the flagged cover is still in the chapter:\n%s", body)
	}
	if strings.Contains(body, `id="page-1"`) {
		t.Errorf("the cover page still has an anchor:\n%s", body)
	}
	if !strings.HasPrefix(body, `<span id="page-2"`) {
		t.Errorf("chapter content does not start after the cover:\n%s", body)
	}
	if len(book.Images) != 0 {
		t.Errorf("cover was also embedded as a figure: %+v", book.Images)
	}
	if len(book.PageList) != 1 || book.PageList[0].Label != "2" ||
		book.PageList[0].Href != "text/chapter-001.xhtml#page-2" {
		t.Errorf("page list = %+v, want only page 2 in chapter 1", book.PageList)
	}
	if _, err := epub.WriteBytes(book); err != nil {
		t.Fatalf("book with cover and one chapter is invalid: %v", err)
	}
}

func TestRenderRemovesCoverPageContentWithFlaggedCover(t *testing.T) {
	cover := figureBlock("", "", 1, []byte("cover-art"), "image/jpeg")
	cover.Cover = true
	cover.BBox = idm.Rect{X0: 0, Y0: 0, X1: 595, Y1: 842}
	doc := document([]idm.Block{
		cover,
		line("Title page line on the cover page.", 1, 100, 110, 10),
		line("Page two body.", 2, 700, 710, 10),
	}, 2)

	book, err := Render(doc, Options{})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if book.Cover == nil || string(book.Cover.Data) != "cover-art" {
		t.Fatalf("cover = %+v, want the flagged cover", book.Cover)
	}
	if len(book.Chapters) != 1 {
		t.Fatalf("got %d chapters, want 1: %v", len(book.Chapters), chapterTitlesOf(book))
	}
	body := book.Chapters[0].Body
	if strings.Contains(body, "Title page line on the cover page.") {
		t.Errorf("cover page text stayed in the chapter:\n%s", body)
	}
	if strings.Contains(body, `id="page-1"`) {
		t.Errorf("cover page still has an anchor:\n%s", body)
	}
	if !strings.Contains(body, "Page two body.") {
		t.Errorf("page two text is missing:\n%s", body)
	}
	if len(book.PageList) != 1 || book.PageList[0].Label != "2" ||
		book.PageList[0].Href != "text/chapter-001.xhtml#page-2" {
		t.Errorf("page list = %+v, want it to start at page 2", book.PageList)
	}
	if _, err := epub.WriteBytes(book); err != nil {
		t.Fatalf("book after cover page removal is invalid: %v", err)
	}
}

func TestRenderTakesFlaggedCoverFromALaterChapter(t *testing.T) {
	cover := figureBlock("", "", 3, []byte("cover-art"), "image/png")
	cover.Cover = true
	cover.BBox = idm.Rect{X0: 0, Y0: 0, X1: 595, Y1: 842}
	doc := document([]idm.Block{
		line("Chapter one body.", 1, 700, 710, 10),
		line("Chapter two body.", 2, 700, 710, 10),
		cover,
	}, 3)
	doc.Outline = []idm.OutlineEntry{
		{Title: "Chapter One", Page: 1, Level: 1, Y: 720},
		{Title: "Chapter Two", Page: 2, Level: 1, Y: 720},
	}

	book, err := Render(doc, Options{})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if book.Cover == nil || string(book.Cover.Data) != "cover-art" {
		t.Fatalf("cover = %+v, want the flagged cover from chapter two", book.Cover)
	}
	if got := chapterTitlesOf(book); len(got) != 2 || got[0] != "Chapter One" || got[1] != "Chapter Two" {
		t.Fatalf("chapters = %v, want Chapter One and Chapter Two", got)
	}
	second := book.Chapters[1].Body
	if strings.Contains(second, "<figure") {
		t.Errorf("cover figure stayed in chapter two:\n%s", second)
	}
	if !strings.Contains(second, "Chapter two body.") {
		t.Errorf("chapter two body text is missing:\n%s", second)
	}
	if len(book.PageList) != 2 ||
		book.PageList[0].Href != "text/chapter-001.xhtml#page-1" ||
		book.PageList[1].Href != "text/chapter-002.xhtml#page-2" {
		t.Errorf("page list = %+v, want pages 1 and 2 in their chapters", book.PageList)
	}
	if _, err := epub.WriteBytes(book); err != nil {
		t.Fatalf("book with cover from chapter two is invalid: %v", err)
	}
}

func TestRenderTakesSharedPageFlaggedCoverWithAnotherPage(t *testing.T) {
	cover := figureBlock("", "", 1, []byte("cover-art"), "image/png")
	cover.Cover = true
	cover.BBox = idm.Rect{X0: 0, Y0: 0, X1: 595, Y1: 842}
	doc := document([]idm.Block{
		cover,
		line("Chapter one page one text.", 1, 700, 710, 10),
		line("Chapter two page one text.", 1, 300, 310, 10),
		line("Chapter two page two text.", 2, 700, 710, 10),
	}, 2)
	doc.Outline = []idm.OutlineEntry{
		{Title: "Chapter One", Page: 1, Level: 1, Y: 842},
		{Title: "Chapter Two", Page: 1, Level: 1, Y: 500},
	}

	book, err := Render(doc, Options{})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if book.Cover == nil || string(book.Cover.Data) != "cover-art" {
		t.Fatalf("cover = %+v, want the flagged cover", book.Cover)
	}
	if got := chapterTitlesOf(book); len(got) != 1 || got[0] != "Chapter Two" {
		t.Fatalf("chapters = %v, want just Chapter Two", got)
	}
	body := book.Chapters[0].Body
	if strings.Contains(body, "Chapter one page one text.") {
		t.Errorf("chapter one's page-1 text stayed in the chapter:\n%s", body)
	}
	if strings.Contains(body, "Chapter two page one text.") {
		t.Errorf("chapter two's page-1 text stayed in the chapter:\n%s", body)
	}
	if strings.Contains(body, `id="page-1"`) {
		t.Errorf("shared cover page still has an anchor:\n%s", body)
	}
	if !strings.Contains(body, "Chapter two page two text.") {
		t.Errorf("page two text is missing:\n%s", body)
	}
	if len(book.PageList) != 1 || book.PageList[0].Label != "2" ||
		book.PageList[0].Href != "text/chapter-001.xhtml#page-2" {
		t.Errorf("page list = %+v, want it to start at page 2", book.PageList)
	}
	if _, err := epub.WriteBytes(book); err != nil {
		t.Fatalf("book after shared cover page removal is invalid: %v", err)
	}
}

func TestRenderDeclinesFlaggedCoverWhenSharedPageIsTheOnlyPage(t *testing.T) {
	cover := figureBlock("Caption", "cover art", 1, []byte("cover-art"), "image/png")
	cover.Cover = true
	cover.BBox = idm.Rect{X0: 0, Y0: 0, X1: 595, Y1: 842}
	doc := document([]idm.Block{
		cover,
		line("Chapter one page one text.", 1, 700, 710, 10),
		line("Chapter two page one text.", 1, 300, 310, 10),
	}, 1)
	doc.Outline = []idm.OutlineEntry{
		{Title: "Chapter One", Page: 1, Level: 1, Y: 842},
		{Title: "Chapter Two", Page: 1, Level: 1, Y: 500},
	}

	book, err := Render(doc, Options{})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if book.Cover != nil {
		t.Fatalf("a shared one-page book was taken as a cover: %+v", book.Cover)
	}
	if len(book.Images) != 1 || book.Images[0].Name != "fig-001.png" {
		t.Fatalf("images = %+v, want the cover figure kept as a figure", book.Images)
	}
	first := book.Chapters[0].Body
	if !strings.Contains(first, `<figure><img src="../images/fig-001.png" alt="cover art"/><figcaption>Caption</figcaption></figure>`) {
		t.Errorf("chapter one does not keep the figure:\n%s", first)
	}
	if !strings.Contains(first, "Chapter one page one text.") {
		t.Errorf("chapter one text is missing:\n%s", first)
	}
	if len(book.Chapters) < 2 || !strings.Contains(book.Chapters[1].Body, "Chapter two page one text.") {
		t.Errorf("chapter two text is missing: %+v", book.Chapters)
	}
	if _, err := epub.WriteBytes(book); err != nil {
		t.Fatalf("book retaining the shared page is invalid: %v", err)
	}
}

func TestRenderDeclinesFlaggedCoverWhenTheOnlyPageAlsoHasText(t *testing.T) {
	cover := figureBlock("Cover caption", "cover art", 1, []byte("cover-art"), "image/png")
	cover.Cover = true
	cover.BBox = idm.Rect{X0: 0, Y0: 0, X1: 595, Y1: 842}
	doc := document([]idm.Block{
		cover,
		line("Page one text.", 1, 700, 710, 10),
	}, 1)

	book, err := Render(doc, Options{})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if book.Cover != nil {
		t.Fatalf("a one-page book with text was taken as a cover: %+v", book.Cover)
	}
	if len(book.Chapters) != 1 {
		t.Fatalf("got %d chapters, want 1: %v", len(book.Chapters), chapterTitlesOf(book))
	}
	body := book.Chapters[0].Body
	want := `<figure><img src="../images/fig-001.png" alt="cover art"/><figcaption>Cover caption</figcaption></figure>`
	if !strings.Contains(body, want) {
		t.Errorf("chapter does not keep the figure:\n%s", body)
	}
	if !strings.Contains(body, "Page one text.") {
		t.Errorf("chapter does not keep the page text:\n%s", body)
	}
	if len(book.Images) != 1 {
		t.Errorf("images = %+v, want the figure embedded", book.Images)
	}
	if _, err := epub.WriteBytes(book); err != nil {
		t.Fatalf("one-chapter book is invalid: %v", err)
	}
}

func TestRenderKeepsACoverOnlyFlaggedFigureAsChapterContent(t *testing.T) {
	cover := figureBlock("", "", 1, []byte("cover-art"), "image/jpeg")
	cover.Cover = true
	cover.BBox = idm.Rect{X0: 0, Y0: 0, X1: 595, Y1: 842}
	doc := document([]idm.Block{cover}, 1)

	book, err := Render(doc, Options{})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if book.Cover != nil {
		t.Errorf("a one-page cover-only figure was taken as the cover: %+v", book.Cover)
	}
	if len(book.Chapters) != 1 {
		t.Fatalf("got %d chapters, want 1: %v", len(book.Chapters), chapterTitlesOf(book))
	}
	if len(book.Images) != 1 || book.Images[0].Name != "fig-001.jpg" {
		t.Fatalf("images = %+v, want the figure embedded once", book.Images)
	}
	want := `<figure><img src="../images/fig-001.jpg" alt=""/></figure>`
	if body := book.Chapters[0].Body; !strings.Contains(body, want) {
		t.Errorf("chapter body does not retain the figure:\n%s", body)
	}
}

func TestRenderIgnoresFlaggedCoverAfterScanPages(t *testing.T) {
	late := figureBlock("", "Page four art", 4, []byte("page-four"), "image/png")
	late.Cover = true
	late.BBox = idm.Rect{X0: 0, Y0: 0, X1: 595, Y1: 842}
	doc := document([]idm.Block{
		line("Page one text.", 1, 700, 710, 10),
		line("Page two text.", 2, 700, 710, 10),
		line("Page three text.", 3, 700, 710, 10),
		late,
	}, 4)

	book, err := Render(doc, Options{})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if book.Cover != nil {
		t.Fatalf("page four figure was taken as the cover: %+v", book.Cover)
	}
	if len(book.Images) != 1 || book.Images[0].Name != "fig-001.png" {
		t.Fatalf("images = %+v, want the page-four figure embedded", book.Images)
	}
	want := `<figure><img src="../images/fig-001.png" alt="Page four art"/></figure>`
	if body := book.Chapters[0].Body; !strings.Contains(body, want) {
		t.Errorf("body does not contain %q:\n%s", want, body)
	}
}

func TestRenderDropsAChapterLeftEmptyByAFlaggedCover(t *testing.T) {
	cover := figureBlock("", "", 1, []byte("cover-art"), "image/jpeg")
	cover.Cover = true
	cover.BBox = idm.Rect{X0: 0, Y0: 0, X1: 595, Y1: 842}
	doc := document([]idm.Block{
		cover,
		line("Chapter one body.", 2, 700, 710, 10),
		line("Chapter two body.", 4, 700, 710, 10),
	}, 4)
	doc.Outline = []idm.OutlineEntry{
		{Title: "Chapter One", Page: 2, Level: 1, Y: 720},
		{Title: "Chapter Two", Page: 4, Level: 1, Y: 720},
	}

	book, err := Render(doc, Options{})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if book.Cover == nil || string(book.Cover.Data) != "cover-art" {
		t.Fatalf("cover = %+v, want the flagged cover", book.Cover)
	}
	if got := chapterTitlesOf(book); len(got) != 2 || got[0] != "Chapter One" || got[1] != "Chapter Two" {
		t.Fatalf("chapters = %v, want Chapter One and Chapter Two", got)
	}
	if len(book.PageList) != 2 ||
		book.PageList[0].Href != "text/chapter-001.xhtml#page-2" ||
		book.PageList[1].Href != "text/chapter-002.xhtml#page-4" {
		t.Errorf("page list = %+v, want chapters renumbered after dropping the cover chapter", book.PageList)
	}
	if _, err := epub.WriteBytes(book); err != nil {
		t.Fatalf("renumbered book is invalid: %v", err)
	}
}

func encodedFigureImage(t *testing.T, format string) []byte {
	t.Helper()

	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = 200, 100, 50, 255
	}
	var buf bytes.Buffer
	var err error
	switch format {
	case "jpeg":
		err = jpeg.Encode(&buf, img, nil)
	case "png":
		err = png.Encode(&buf, img)
	default:
		t.Fatalf("unknown image format %q", format)
	}
	if err != nil {
		t.Fatalf("encode %s: %v", format, err)
	}
	return buf.Bytes()
}

func TestRenderCoverAndCaptionedFiguresPassEPUBCheck(t *testing.T) {
	checker, err := validate.NewEpubCheck()
	if err != nil {
		t.Skipf("epubcheck is not installed: %v", err)
	}

	cover := figureBlock("", "", 1, encodedFigureImage(t, "jpeg"), "image/jpeg")
	cover.Cover = true
	cover.BBox = idm.Rect{X0: 0, Y0: 0, X1: 595, Y1: 842}
	figure := figureBlock("Figure 1. A & B", "A < B", 2, encodedFigureImage(t, "png"), "image/png")
	figure.Spans = []idm.Span{
		{Text: "Figure 1. "},
		{Text: "A & B", Bold: true},
	}
	doc := document([]idm.Block{
		cover,
		line("Body text before the figure.", 2, 760, 770, 10),
		figure,
	}, 2)

	book, err := Render(doc, Options{})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	data, err := epub.WriteBytes(book)
	if err != nil {
		t.Fatalf("WriteBytes: %v", err)
	}
	path := filepath.Join(t.TempDir(), "figures.epub")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write EPUB: %v", err)
	}

	report, err := checker.Check(context.Background(), path)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if !report.OK() {
		t.Fatalf("EPUBCheck rejected cover and figure book: %s", report.Summary())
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
