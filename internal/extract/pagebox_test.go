package extract

import (
	"bytes"
	"context"
	"fmt"
	"strconv"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/testpdf"
)

func TestExtractPageBoxUsesRawBox(t *testing.T) {
	e, err := NewPDFium(Options{})
	if err != nil {
		t.Fatalf("NewPDFium: %v", err)
	}
	defer e.Close()

	tests := []struct {
		name     string
		mediaBox string
		want     idm.Rect
	}{
		{
			name:     "default media box",
			mediaBox: "[0 0 595 842]",
			want:     idm.Rect{X0: 0, Y0: 0, X1: 595, Y1: 842},
		},
		{
			name:     "non-zero origin stays raw",
			mediaBox: "[100 100 695 942]",
			want:     idm.Rect{X0: 100, Y0: 100, X1: 695, Y1: 942},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pdf := testpdf.Build(1, testpdf.WithMediaBox(func(int) string { return tt.mediaBox }))
			doc, err := e.Extract(context.Background(), bytes.NewReader(pdf), int64(len(pdf)))
			if err != nil {
				t.Fatalf("Extract: %v", err)
			}
			if got := doc.Pages[0].Box; got != tt.want {
				t.Errorf("Page.Box = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestExtractPageBoxUsesCropBox(t *testing.T) {
	e, err := NewPDFium(Options{})
	if err != nil {
		t.Fatalf("NewPDFium: %v", err)
	}
	defer e.Close()

	tests := []struct {
		name     string
		mediaBox string
		cropBox  string
		want     idm.Rect
	}{
		{
			name:     "crop inside a non-zero-origin media box",
			mediaBox: "[100 100 695 942]",
			cropBox:  "[120 130 650 900]",
			want:     idm.Rect{X0: 120, Y0: 130, X1: 650, Y1: 900},
		},
		{
			name:     "crop extending past the media box is intersected",
			mediaBox: "[100 100 695 942]",
			cropBox:  "[80 130 650 980]",
			want:     idm.Rect{X0: 100, Y0: 130, X1: 650, Y1: 942},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pdf := testpdf.Build(1, testpdf.WithMediaBox(func(int) string { return tt.mediaBox }))
			pdf = withCropBox(t, pdf, tt.cropBox)

			doc, err := e.Extract(context.Background(), bytes.NewReader(pdf), int64(len(pdf)))
			if err != nil {
				t.Fatalf("Extract: %v", err)
			}
			if got := doc.Pages[0].Box; got != tt.want {
				t.Errorf("Page.Box = %+v, want %+v", got, tt.want)
			}
		})
	}
}

// withCropBox inserts a CropBox entry into the first page dictionary of a
// testpdf document and patches the xref table for the shifted bytes. testpdf
// has no WithCropBox option on this branch, so the fixture is edited at the
// byte level here.
func withCropBox(t *testing.T, pdf []byte, cropBox string) []byte {
	t.Helper()

	pageAt := bytes.Index(pdf, []byte("/Type /Page "))
	if pageAt < 0 {
		t.Fatal("fixture has no page dictionary")
	}
	mediaAt := bytes.Index(pdf[pageAt:], []byte("/MediaBox "))
	if mediaAt < 0 {
		t.Fatal("fixture has no media box")
	}
	mediaAt += pageAt
	mediaEnd := bytes.IndexByte(pdf[mediaAt:], ']')
	if mediaEnd < 0 {
		t.Fatal("fixture media box is malformed")
	}
	return insertPatchingXref(t, pdf, mediaAt+mediaEnd+1, " /CropBox "+cropBox)
}

// insertPatchingXref inserts text at a byte offset of a testpdf document and
// shifts the xref table and startxref past it.
func insertPatchingXref(t *testing.T, pdf []byte, insertAt int, text string) []byte {
	t.Helper()
	insertion := []byte(text)

	oldXref := bytes.LastIndex(pdf, []byte("\nxref\n"))
	if oldXref < 0 {
		t.Fatal("fixture has no xref table")
	}
	oldXref++

	out := make([]byte, 0, len(pdf)+len(insertion))
	out = append(out, pdf[:insertAt]...)
	out = append(out, insertion...)
	out = append(out, pdf[insertAt:]...)

	newXref := oldXref + len(insertion)
	delta := len(insertion)
	lines := bytes.Split(out[newXref:], []byte("\n"))
	inStartXref := false
	for i, line := range lines {
		if inStartXref {
			offset, err := strconv.Atoi(string(line))
			if err != nil {
				t.Fatalf("malformed startxref line %q", line)
			}
			lines[i] = []byte(strconv.Itoa(offset + delta))
			inStartXref = false
			continue
		}
		if string(line) == "startxref" {
			inStartXref = true
			continue
		}
		if len(line) != 19 || line[10] != ' ' || line[16] != ' ' ||
			(line[17] != 'n' && line[17] != 'f') {
			continue
		}
		offset, err := strconv.Atoi(string(line[:10]))
		if err != nil {
			t.Fatalf("malformed xref offset %q", line[:10])
		}
		if offset > insertAt {
			offset += delta
		}
		copy(line[:10], fmt.Sprintf("%010d", offset))
	}
	return append(out[:newXref], bytes.Join(lines, []byte("\n"))...)
}

// TestExtractPageBoxInheritsMediaBoxFromPageTree pins the common producer
// layout: MediaBox on the page tree, not on each page. The per-page getter
// fails there, and an empty box would hide every graphic on the page.
func TestExtractPageBoxInheritsMediaBoxFromPageTree(t *testing.T) {
	e, err := NewPDFium(Options{})
	if err != nil {
		t.Fatalf("NewPDFium: %v", err)
	}
	defer e.Close()

	pdf := testpdf.Build(1, testpdf.WithMediaBox(func(int) string { return "[100 100 695 942]" }))
	pageAt := bytes.Index(pdf, []byte("/Type /Page "))
	mediaAt := pageAt + bytes.Index(pdf[pageAt:], []byte("/MediaBox ["))
	mediaEnd := mediaAt + bytes.IndexByte(pdf[mediaAt:], ']') + 1
	entry := string(pdf[mediaAt:mediaEnd])
	// Blank the page's own entry in place (offsets unchanged), then give the
	// page tree the box.
	copy(pdf[mediaAt:mediaEnd], bytes.Repeat([]byte(" "), mediaEnd-mediaAt))
	pagesAt := bytes.Index(pdf, []byte("/Type /Pages")) + len("/Type /Pages")
	pdf = insertPatchingXref(t, pdf, pagesAt, " "+entry)

	doc, err := e.Extract(context.Background(), bytes.NewReader(pdf), int64(len(pdf)))
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	want := idm.Rect{X0: 100, Y0: 100, X1: 695, Y1: 942}
	if got := doc.Pages[0].Box; got != want {
		t.Errorf("Page.Box = %+v, want %+v", got, want)
	}
}

func TestIntersectBoxes(t *testing.T) {
	tests := []struct {
		name  string
		media idm.Rect
		crop  idm.Rect
		want  idm.Rect
	}{
		{
			name:  "crop inside media",
			media: idm.Rect{X0: 0, Y0: 0, X1: 595, Y1: 842},
			crop:  idm.Rect{X0: 50, Y0: 60, X1: 545, Y1: 782},
			want:  idm.Rect{X0: 50, Y0: 60, X1: 545, Y1: 782},
		},
		{
			name:  "crop larger than media is clamped",
			media: idm.Rect{X0: 100, Y0: 100, X1: 695, Y1: 942},
			crop:  idm.Rect{X0: 0, Y0: 0, X1: 800, Y1: 1000},
			want:  idm.Rect{X0: 100, Y0: 100, X1: 695, Y1: 942},
		},
		{
			name:  "partial overlap",
			media: idm.Rect{X0: 100, Y0: 100, X1: 695, Y1: 942},
			crop:  idm.Rect{X0: 150, Y0: 200, X1: 900, Y1: 800},
			want:  idm.Rect{X0: 150, Y0: 200, X1: 695, Y1: 800},
		},
		{
			name:  "disjoint crop falls back to media",
			media: idm.Rect{X0: 0, Y0: 0, X1: 595, Y1: 842},
			crop:  idm.Rect{X0: 700, Y0: 900, X1: 800, Y1: 1000},
			want:  idm.Rect{X0: 0, Y0: 0, X1: 595, Y1: 842},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := intersectBoxes(tt.media, tt.crop); got != tt.want {
				t.Errorf("intersectBoxes = %+v, want %+v", got, tt.want)
			}
		})
	}
}
