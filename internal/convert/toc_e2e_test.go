package convert

import (
	"fmt"
	"html"
	"regexp"
	"strings"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/testpdf"
)

var (
	tocLiRE     = regexp.MustCompile(`(?s)<li class="toc-depth-\d+">(.*?)</li>`)
	tocTagRE    = regexp.MustCompile(`<[^>]+>`)
	tocAnchorRE = regexp.MustCompile(`<a href="[^"]+">`)
)

func tocContentsChapter(t *testing.T, epub []byte) string {
	t.Helper()
	files := zipFiles(t, epub)
	for name, data := range files {
		if !strings.HasPrefix(name, "OEBPS/text/chapter-") || !strings.HasSuffix(name, ".xhtml") {
			continue
		}
		if strings.Contains(string(data), `<ol class="toc">`) {
			return string(data)
		}
	}
	t.Fatalf("no chapter with <ol class=\"toc\"> found")
	return ""
}

// tocWithSquare maps byte 0x80 in the Helvetica font to U+25A0 so a synthetic
// test PDF can carry the printed ■ separator. The base14 WinAnsi encoding has
// no square glyph.
func tocWithSquare(t *testing.T, pdf []byte) []byte {
	t.Helper()
	oldBody := "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>"
	newBody := "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding << /Type /Encoding /Differences [128 /blacksquare] >> >>"
	if !strings.Contains(string(pdf), oldBody) {
		t.Fatal("testpdf Helvetica font dictionary not found")
	}
	delta := len(newBody) - len(oldBody)
	if delta <= 0 {
		return []byte(strings.Replace(string(pdf), oldBody, newBody, 1))
	}
	s := strings.Replace(string(pdf), oldBody, newBody, 1)

	xrefAt := strings.LastIndex(s, "xref\n")
	if xrefAt < 0 {
		t.Fatal("testpdf xref table not found")
	}
	head := s[:xrefAt]
	lines := strings.Split(s[xrefAt:], "\n")
	for i, line := range lines {
		fields := strings.Fields(line)
		if len(fields) != 3 || fields[2] != "n" {
			continue
		}
		var n int
		if _, err := fmt.Sscanf(fields[0], "%d", &n); err != nil || n < 4 {
			continue
		}
		var off int
		if _, err := fmt.Sscanf(fields[0], "%d", &off); err != nil {
			continue
		}
		lines[i] = fmt.Sprintf("%010d 00000 n ", off+delta)
	}
	for i, line := range lines {
		if strings.HasPrefix(line, "startxref") {
			var off int
			if _, err := fmt.Sscanf(lines[i+1], "%d", &off); err == nil {
				lines[i+1] = fmt.Sprintf("%d", off+delta)
			}
			break
		}
	}
	return []byte(head + strings.Join(lines, "\n"))
}

func TestTOCPrintedContentsBecomesList(t *testing.T) {
	pdf := testpdf.Build(3,
		testpdf.WithPages(
			[]testpdf.Line{
				{Text: "Contents", Size: 20, X: 72, Y: 752},
				{Text: "1 \x80 First chapter 1", Size: 10, X: 72, Y: 700},
				{Text: "Second chapter with a long title that", Size: 10, X: 72, Y: 680},
				{Text: "wraps onto this line 12", Size: 10, X: 100, Y: 666},
				{Text: "Third entry 20 \x80 Fourth entry 21", Size: 10, X: 72, Y: 646},
				{Text: "Welcome note xvii", Size: 10, X: 72, Y: 626},
			},
			[]testpdf.Line{
				{Text: "Body of the first chapter.", Size: 10, X: 72, Y: 700},
			},
			[]testpdf.Line{
				{Text: "Body of the second chapter.", Size: 10, X: 72, Y: 700},
			},
		),
		testpdf.WithOutline(
			testpdf.Bookmark{Title: "Contents", Page: 1, Y: 752},
			testpdf.Bookmark{Title: "First chapter", Page: 2, Y: 700},
		),
		testpdf.WithLinks(
			testpdf.Link{Page: 1, X0: 60, Y0: 694, X1: 320, Y1: 720, TargetPage: 2, TargetY: 700},
			// Only the continuation line of the wrapped row is linked.
			testpdf.Link{Page: 1, X0: 90, Y0: 661, X1: 320, Y1: 680, TargetPage: 3, TargetY: 700},
			testpdf.Link{Page: 1, X0: 60, Y0: 640, X1: 420, Y1: 664, TargetPage: 2, TargetY: 700},
			testpdf.Link{Page: 1, X0: 60, Y0: 618, X1: 320, Y1: 644, TargetPage: 2, TargetY: 700},
		),
	)

	pdf = tocWithSquare(t, pdf)
	result := runConvert(t, pdf)
	body := chapterBody(t, result.EPUB)
	contents := tocContentsChapter(t, result.EPUB)

	if got := strings.Count(body, `<ol class="toc">`); got != 1 {
		t.Fatalf("got %d <ol class=\"toc\"> in the book, want 1:\n%s", got, contents)
	}
	if strings.Contains(contents, "■") {
		t.Errorf("separator ■ leaked into contents chapter:\n%s", contents)
	}
	if strings.Contains(contents, "<h2") || strings.Contains(contents, "<h3") {
		t.Errorf("contents page produced false h2/h3 headings:\n%s", contents)
	}
	for _, page := range []string{"1", "2", "3"} {
		if !strings.Contains(body, `id="page-`+page+`"`) {
			t.Errorf("page anchor page-%s missing", page)
		}
	}

	lis := tocLiRE.FindAllStringSubmatch(contents, -1)
	if len(lis) != 5 {
		t.Fatalf("got %d TOC <li>, want 5:\n%s", len(lis), contents)
	}
	want := []string{
		"1 First chapter 1",
		"Second chapter with a long title that wraps onto this line 12",
		"Third entry 20",
		"Fourth entry 21",
		"Welcome note xvii",
	}
	for i, li := range lis {
		text := strings.TrimSpace(html.UnescapeString(tocTagRE.ReplaceAllString(li[1], "")))
		if text != want[i] {
			t.Errorf("li[%d] text = %q, want %q", i, text, want[i])
		}
		if !tocAnchorRE.MatchString(li[1]) {
			t.Errorf("linked entry li[%d] has no <a href>: %s", i, li[0])
		}
		if !strings.Contains(li[1], `<span class="toc-page-number">`) {
			t.Errorf("li[%d] page label is not wrapped: %s", i, li[0])
		}
	}
}
