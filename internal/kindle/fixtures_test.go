package kindle

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/epub"
)

var fixtureModified = time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC)

func requireKindling(t *testing.T) *Builder {
	t.Helper()
	b, err := New()
	if err == nil {
		return b
	}
	if os.Getenv("REFLOW_REQUIRE_KINDLING") == "1" {
		t.Fatalf("kindling is required but unavailable: %v", err)
	}
	t.Skipf("kindling is not available: %v", err)
	return nil
}

func tinyPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			img.Set(x, y, color.RGBA{R: uint8(40 + x*30), G: uint8(90 + y*20), B: 160, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func tinyJPEG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			img.Set(x, y, color.RGBA{R: uint8(200 - x*20), G: uint8(60 + y*30), B: 40, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func bookBytes(t *testing.T, book epub.Book) []byte {
	t.Helper()
	data, err := epub.WriteBytes(book)
	if err != nil {
		t.Fatalf("epub.WriteBytes: %v", err)
	}
	return data
}

func longMultibyteText() string {
	// Mixing 1-, 2-, 3- and 4-byte UTF-8 characters guarantees the 4096-byte
	// record boundaries fall inside multibyte characters as the flow grows.
	return strings.Repeat("Zorvath \u00e9t\u00e9 \u65e5\u672c \U0001f642 \n", 400)
}

func richBook(t *testing.T) epub.Book {
	picture := tinyPNG(t)
	return epub.Book{
		Metadata: epub.Metadata{
			Title:      "Kindle Fixture",
			Authors:    []string{"A. Author"},
			Language:   "en",
			Identifier: "urn:uuid:11111111-2222-4333-8444-555555555555",
			Modified:   fixtureModified,
		},
		Cover: &epub.Cover{Data: picture, MediaType: "image/png"},
		Images: []epub.Image{
			{Name: "fig-001.png", Data: picture, MediaType: "image/png"},
		},
		Chapters: []epub.Chapter{
			{
				ID:    "ch1",
				Title: "Quill Chapter",
				Body: `<span id="sec-a"></span><h1>Quill Chapter</h1>
<p>Quetzalflame opened the river gate quietly.</p>
<p>Alpha &amp; Beta &lt; Gamma</p>
<pre>pre line one
  pre line two</pre>
<table><tr><th>Head A</th><th>Head B</th></tr><tr><td>Cell A</td><td>Cell B</td></tr></table>
<figure><img src="../images/fig-001.png" alt="Diagram"/><figcaption>Figure one</figcaption></figure>
<span id="sec-d1"></span><h3>Detail Okapi</h3>
<span id="sec-d2"></span><h3>Detail Okapi</h3>
<span id="sec-d3"></span><h3>Doubled Spaces</h3>
<span id="sec-b"></span><h3>Part Yak</h3>`,
				Sections: []epub.Section{
					{Title: "Part Zebra", Level: 2, Href: "text/chapter-001.xhtml#sec-a"},
					{Title: "Detail Okapi", Level: 3, Href: "text/chapter-001.xhtml#sec-d1"},
					{Title: "Detail Okapi", Level: 3, Href: "text/chapter-001.xhtml#sec-d2"},
					{Title: "  Doubled  \u00a0 Spaces  ", Level: 3, Href: "text/chapter-001.xhtml#sec-d3"},
					{Title: "Part Yak", Level: 2, Href: "text/chapter-001.xhtml#sec-b"},
				},
			},
			{
				ID:    "ch2",
				Title: "Second Quill",
				Body: `<span id="sec-c"></span><h1>Second Quill</h1>
<p>Closing paragraph at the end.</p>
<p>` + longMultibyteText() + `</p>`,
			},
		},
	}
}

func simpleBook() epub.Book {
	return epub.Book{
		Metadata: epub.Metadata{
			Title:      "Kindle Fixture",
			Authors:    []string{"A. Author"},
			Language:   "en",
			Identifier: "urn:uuid:11111111-2222-4333-8444-555555555555",
			Modified:   fixtureModified,
		},
		Chapters: []epub.Chapter{
			{ID: "ch1", Title: "Opening", Body: `<h1>Opening</h1><p>Alpha &amp; omega.</p>`},
		},
	}
}

func imageOnlyBook(t *testing.T) epub.Book {
	picture := tinyPNG(t)
	return epub.Book{
		Metadata: epub.Metadata{
			Title:      "Picture Only",
			Authors:    []string{"A. Author"},
			Language:   "en",
			Identifier: "urn:uuid:22222222-3333-4444-8555-666666666666",
			Modified:   fixtureModified,
		},
		Images: []epub.Image{
			{Name: "only.png", Data: picture, MediaType: "image/png"},
		},
		Chapters: []epub.Chapter{
			{ID: "pic1", Title: "Picture", Body: `<section><img src="../images/only.png" alt="Only picture"/></section>`},
		},
	}
}

func nastyCodeBook(t *testing.T) epub.Book {
	return epub.Book{
		Metadata: epub.Metadata{
			Title:      "Nasty Code Fixture",
			Authors:    []string{"A. Author"},
			Language:   "en",
			Identifier: "urn:uuid:33333333-4444-4555-8666-777777777777",
			Modified:   fixtureModified,
		},
		Stylesheet: epub.DefaultStylesheet + "\n@font-face { font-family: Test; src: url(../fonts/test.ttf); }\nbody { font-family: Test; }\n",
		Images: []epub.Image{
			{Name: "fig-001.jpg", Data: tinyJPEG(t), MediaType: "image/jpeg"},
		},
		Chapters: []epub.Chapter{
			{
				ID:    "ch1",
				Title: "Code Chapter",
				Body: `<span id="sec-01"></span><h1>Code Chapter</h1>
<p>Before code paragraph.</p>
<pre>&lt;img src="../images/fig-001.jpg"&gt;
&lt;p style="font-family: Arial; color: red"&gt;
&lt;html xmlns:epub="http://www.idpf.org/2007/ops"&gt;
id="sec-01" href='x' class="a"
&lt;style&gt;@font-face { font-family: Test; src: url(x.ttf); }&lt;/style&gt;
&lt;script&gt;var s = "quoted";&lt;/script&gt;
kindle:embed:AAAA?mime=image/jpg
&amp;lt; is shown as code</pre>
<style>@font-face { font-family: Real; src: url(../fonts/real.ttf); } p { font-family: Real; }</style>
<script>var ok = 1;</script>
<p><![CDATA[raw <p style="font-family: Monospace; color: green"> in CDATA &amp; "quoted"]]></p>
<figure><img src="../images/fig-001.jpg" alt="Real image"/><figcaption>After code.</figcaption></figure>`,
				Sections: []epub.Section{
					{Title: "Code Details", Level: 2, Href: "text/chapter-001.xhtml#sec-01"},
				},
			},
		},
	}
}

func unorderedOutlineBook() epub.Book {
	return epub.Book{
		Metadata: epub.Metadata{
			Title:      "Unordered Outline Fixture",
			Authors:    []string{"A. Author"},
			Language:   "en",
			Identifier: "urn:uuid:44444444-5555-4666-8777-888888888888",
			Modified:   fixtureModified,
		},
		Chapters: []epub.Chapter{
			{
				ID:    "ch1",
				Title: "Chapter One",
				Body: `<span id="sec-early"></span><h1>Chapter One</h1><p>Early anchor text.</p>
<span id="sec-mid"></span><h2>Mid</h2><p>Middle anchor text.</p>
<span id="sec-late"></span><h2>Late</h2><p>Late anchor text.</p>`,
				Sections: []epub.Section{
					{Title: "Top Late", Level: 2, Href: "text/chapter-001.xhtml#sec-late"},
					{Title: "Deep Early", Level: 3, Href: "text/chapter-001.xhtml#sec-early"},
					{Title: "Deeper Mid", Level: 4, Href: "text/chapter-001.xhtml#sec-mid"},
				},
			},
		},
	}
}

func droppedEntriesBook() epub.Book {
	return epub.Book{
		Metadata: epub.Metadata{
			Title:      "Dropped Entries Fixture",
			Authors:    []string{"A. Author"},
			Language:   "en",
			Identifier: "urn:uuid:55555555-6666-4777-8888-999999999999",
			Modified:   fixtureModified,
		},
		Chapters: []epub.Chapter{
			{
				ID:    "ch1",
				Title: "Chapter Kept",
				Body: `<span id="sec-keep"></span><h1>Chapter Kept</h1><p>Kept section text.</p>
<span id="sec-gone"></span><p>Gone anchor text.</p>`,
				Sections: []epub.Section{
					{Title: "Kept Section", Level: 2, Href: "text/chapter-001.xhtml#sec-keep"},
					{Title: "Missing Section", Level: 2, Href: "text/chapter-001.xhtml#sec-gone"},
					{Title: "Repeated Section", Level: 2, Href: "text/chapter-001.xhtml#sec-keep"},
				},
			},
		},
	}
}

func missingImageBook() epub.Book {
	return epub.Book{
		Metadata: epub.Metadata{
			Title:      "Missing Image Fixture",
			Authors:    []string{"A. Author"},
			Language:   "en",
			Identifier: "urn:uuid:66666666-7777-4888-8999-aaaaaaaaaaaa",
			Modified:   fixtureModified,
		},
		Chapters: []epub.Chapter{
			{
				ID:    "ch1",
				Title: "Missing Image",
				Body:  `<h1>Missing Image</h1><p>Referenced image is missing.</p><figure><img src="../images/absent.png" alt="Absent"/><figcaption>Absent figure.</figcaption></figure>`,
			},
		},
	}
}
