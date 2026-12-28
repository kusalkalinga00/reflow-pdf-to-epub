package convert_test

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/convert"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/corpus"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/score"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/testpdf"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/validate"
)

func TestBuiltinValidatorAcceptsSyntheticCorpus(t *testing.T) {
	converter, err := convert.New(convert.Options{Validator: validate.Builtin{}})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer converter.Close()

	for _, c := range corpus.Synthetic() {
		if c.WantError != nil {
			continue
		}
		t.Run(c.Name, func(t *testing.T) {
			result, err := converter.Run(context.Background(), bytes.NewReader(c.PDF), int64(len(c.PDF)),
				convert.DocOptions{Name: c.Name + ".pdf"})
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if result.Validation == nil {
				t.Fatal("built-in validator produced no report")
			}
			if !result.Validation.OK() {
				t.Fatalf("built-in validator rejected output: %s", result.Validation.Summary())
			}
		})
	}
}

func TestBuiltinValidatorAcceptsFacsimileBook(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = 200, 200, 200, 255
	}
	var jpegBytes bytes.Buffer
	if err := jpeg.Encode(&jpegBytes, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatalf("encode fixture: %v", err)
	}
	pdf := testpdf.Build(1, testpdf.WithPages(nil), testpdf.WithImage(jpegBytes.Bytes(), 64, 64, 400, 400))

	converter, err := convert.New(convert.Options{Validator: validate.Builtin{}})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer converter.Close()

	result, err := converter.Run(context.Background(), bytes.NewReader(pdf), int64(len(pdf)),
		convert.DocOptions{Name: "scan.pdf"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if result.Quality.Tier != score.TierFacsimile {
		t.Fatalf("tier = %q, want %q", result.Quality.Tier, score.TierFacsimile)
	}
	if result.Validation == nil {
		t.Fatal("built-in validator produced no report")
	}
	if !result.Validation.OK() {
		t.Fatalf("built-in validator rejected facsimile output: %s", result.Validation.Summary())
	}
}
