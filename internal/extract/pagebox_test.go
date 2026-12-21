package extract

import (
	"bytes"
	"context"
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
