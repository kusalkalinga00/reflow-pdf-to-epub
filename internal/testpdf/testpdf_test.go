package testpdf_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/responses"
	"github.com/klippa-app/go-pdfium/single_threaded"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/testpdf"
)

// openPDF starts a single-threaded PDFium instance and opens data in it. Both
// are closed when the test finishes.
func openPDF(t *testing.T, data []byte) (pdfium.Pdfium, references.FPDF_DOCUMENT) {
	t.Helper()

	pool := single_threaded.Init(single_threaded.Config{})
	t.Cleanup(func() { _ = pool.Close() })

	instance, err := pool.GetInstance(10 * time.Second)
	if err != nil {
		t.Fatalf("start pdfium: %v", err)
	}
	doc, err := instance.OpenDocument(&requests.OpenDocument{
		FileReader:     io.NewSectionReader(bytes.NewReader(data), 0, int64(len(data))),
		FileReaderSize: int64(len(data)),
	})
	if err != nil {
		t.Fatalf("open document: %v", err)
	}
	t.Cleanup(func() {
		instance.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: doc.Document})
	})
	return instance, doc.Document
}

func pageAt(doc references.FPDF_DOCUMENT, index int) requests.Page {
	return requests.Page{ByIndex: &requests.PageByIndex{Document: doc, Index: index}}
}

func structuredChars(t *testing.T, instance pdfium.Pdfium, doc references.FPDF_DOCUMENT, index int) []*responses.GetPageTextStructuredChar {
	t.Helper()

	text, err := instance.GetPageTextStructured(&requests.GetPageTextStructured{
		Page:                   pageAt(doc, index),
		Mode:                   requests.GetPageTextStructuredModeChars,
		CollectFontInformation: true,
	})
	if err != nil {
		t.Fatalf("structured text on page %d: %v", index+1, err)
	}
	return text.Chars
}

func fontNames(chars []*responses.GetPageTextStructuredChar) []string {
	seen := make(map[string]bool)
	var names []string
	for _, c := range chars {
		if c == nil || c.FontInformation == nil {
			continue
		}
		name := c.FontInformation.Name
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		names = append(names, name)
	}
	return names
}

func hasFont(namePart string, names []string) bool {
	for _, name := range names {
		if strings.Contains(name, namePart) {
			return true
		}
	}
	return false
}

func TestMonoLineUsesCourier(t *testing.T) {
	t.Run("mono", func(t *testing.T) {
		pdf := testpdf.Build(1, testpdf.WithPages([]testpdf.Line{
			{Text: "if x := 1 {}", Size: 12, X: 72, Y: 700, Font: "mono"},
		}))
		instance, doc := openPDF(t, pdf)
		names := fontNames(structuredChars(t, instance, doc, 0))
		if !hasFont("Courier", names) {
			t.Errorf("fonts = %v, want one containing Courier", names)
		}
		if hasFont("Helvetica", names) {
			t.Errorf("fonts = %v, do not want Helvetica on a mono-only page", names)
		}
	})

	t.Run("default", func(t *testing.T) {
		pdf := testpdf.Build(1, testpdf.WithPages([]testpdf.Line{
			{Text: "Helvetica line", Size: 12, X: 72, Y: 700},
		}))
		instance, doc := openPDF(t, pdf)
		names := fontNames(structuredChars(t, instance, doc, 0))
		if !hasFont("Helvetica", names) {
			t.Errorf("fonts = %v, want one containing Helvetica", names)
		}
		if hasFont("Courier", names) {
			t.Errorf("fonts = %v, do not want Courier on a Helvetica-only page", names)
		}
	})
}

// TestHelveticaLineEndHyphenDocumentsPDFiumQuirk pins how PDFium reports a
// line-end hyphen in the non-embedded base-14 Helvetica face: when a line
// ending in "-" is followed by another line, PDFium replaces the hyphen and
// line break with a single U+0002 (STX). A lone final line still extracts the
// literal "-". Later regression tests rely on this exact behaviour when they
// build hyphenated line-end fixtures.
func TestHelveticaLineEndHyphenDocumentsPDFiumQuirk(t *testing.T) {
	pdf := testpdf.Build(1, testpdf.WithPages([]testpdf.Line{
		{Text: "broken-", Size: 12, X: 72, Y: 700},
		{Text: "next", Size: 12, X: 72, Y: 660},
	}))
	instance, doc := openPDF(t, pdf)
	chars := structuredChars(t, instance, doc, 0)

	var got strings.Builder
	for _, c := range chars {
		got.WriteString(c.Text)
	}
	const want = "broken\u0002next"
	if got.String() != want {
		t.Errorf("extracted text = %q, want %q", got.String(), want)
	}
}

// TestExistingOptionOutputBytesUnchanged pins the exact bytes produced by the
// options that predate monospace lines, paths and placed images. Later tasks
// rely on testpdf being deterministic, and the claims in the package docs are
// about the file as a whole, not just its rendered text.
func TestExistingOptionOutputBytesUnchanged(t *testing.T) {
	cases := []struct {
		name string
		pdf  []byte
		want string
	}{
		{
			name: "default1",
			pdf:  testpdf.Build(1),
			want: "289f8b7795df917dcdb2100c092416c47a2ebdf66adc34994e00903de5f02edc",
		},
		{
			name: "default3",
			pdf:  testpdf.Build(3),
			want: "525a3c11db12cdfba8297acea9937bfe3d384e5a8e437b6c187c269631458d07",
		},
		{
			name: "mediabox2",
			pdf: testpdf.Build(2, testpdf.WithMediaBox(func(page int) string {
				return "[0 0 612 792]"
			})),
			want: "25848f76ebb839d2ba7bca6315670e941fc9ce843704ff82ae59a429399826c8",
		},
		{
			name: "lines1",
			pdf: testpdf.Build(1, testpdf.WithLines(
				testpdf.Line{Text: "Chapter One", Size: 24, X: 72, Y: 700},
				testpdf.Line{Text: "Body (text).", Size: 10, X: 72, Y: 660},
			)),
			want: "2638cbccf871737cd87626f5fef8b66cafce37ddbe8c16fd5392edef0d4f3a4c",
		},
		{
			name: "pages2",
			pdf: testpdf.Build(2, testpdf.WithPages(
				[]testpdf.Line{{Text: "First", Size: 12, X: 72, Y: 700}},
				[]testpdf.Line{{Text: "Second", Size: 12, X: 72, Y: 700}},
			)),
			want: "57212363f953107922d206f54260dda7541b356a6323edd5c570ac9d3bb91567",
		},
		{
			name: "rules1",
			pdf: testpdf.Build(1,
				testpdf.WithPages([]testpdf.Line{{Text: "Table", Size: 12, X: 72, Y: 700}}),
				testpdf.WithRules(
					testpdf.LineRule{X0: 45, Y0: 680, X1: 549, Y1: 680},
					testpdf.LineRule{X0: 45, Y0: 600, X1: 549, Y1: 600},
				),
			),
			want: "9ac98a0fad9ddee870ccb0f90bdfebfe747d817da68da7b9c12f824e4a2134e1",
		},
		{
			name: "outline2",
			pdf: testpdf.Build(2, testpdf.WithOutline(
				testpdf.Bookmark{Title: "Chapter One", Page: 1},
				testpdf.Bookmark{Title: "Chapter Two", Page: 2, Y: 400},
			)),
			want: "cd32cdc3ab79cb285b73d9470c9d641f0c58ec42bfb110fdb669675509da0d5f",
		},
		{
			name: "image1",
			pdf:  testpdf.Build(1, testpdf.WithImage([]byte("jpegdata"), 2, 3, 10, 20)),
			want: "d828e88fc337326521a18e3fe3bdbc340522d33d35a4515bca3a9fb17b6ea3c1",
		},
		{
			name: "flate1",
			pdf:  testpdf.Build(1, testpdf.WithFlateImage([]byte{1, 2, 3, 4, 5, 6}, 2, 1, 10, 20)),
			want: "d65f7df44353eaca154711dc6047ee944d22ce28281b8d8e75ae71e67183ad08",
		},
		{
			name: "indexed1",
			pdf: testpdf.Build(1, testpdf.WithIndexedImage(
				[]byte{0, 1, 1, 0},
				[][3]byte{{10, 20, 30}, {40, 50, 60}},
				2, 2, 30, 40,
			)),
			want: "1d74c0deb126e31f48f3cee2bf871c3992f01a65e07ac3ca09528002142305e3",
		},
		{
			name: "combined2",
			pdf: testpdf.Build(2,
				testpdf.WithLines(testpdf.Line{Text: "One", Size: 12, X: 72, Y: 700}),
				testpdf.WithRules(testpdf.LineRule{X0: 0, Y0: 0, X1: 100, Y1: 100}),
				testpdf.WithImage([]byte("jpegdata"), 2, 2, 10, 20),
				testpdf.WithOutline(testpdf.Bookmark{Title: "One", Page: 1}),
			),
			want: "45c753dfeb9b9ee0947ce38356d478a561f7eaa201de0ee565537f13f712795e",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sum := sha256.Sum256(tc.pdf)
			if got := hex.EncodeToString(sum[:]); got != tc.want {
				t.Errorf("sha256 = %s, want %s", got, tc.want)
			}
		})
	}
}
