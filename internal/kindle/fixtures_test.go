package kindle

import (
	"bytes"
	"image"
	"image/color"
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
