package convert_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"strings"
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
				t.Fatalf("built-in validator rejected output: %s", validate.Builtin{}.Summary(*result.Validation))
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
		t.Fatalf("built-in validator rejected facsimile output: %s", validate.Builtin{}.Summary(*result.Validation))
	}
}

type rejectingChecker struct{}

func (rejectingChecker) CheckBook(context.Context, []byte) (validate.Report, error) {
	return validate.Report{
		Errors: 1,
		Messages: []validate.Message{{
			Severity: "ERROR",
			ID:       "RFL-001",
			Message:  "the book is broken",
		}},
	}, nil
}

func (rejectingChecker) Summary(report validate.Report) string {
	return validate.Builtin{}.Summary(report)
}

func TestBuiltinValidationFailureMessageDoesNotSayEpubcheck(t *testing.T) {
	pdf := simplePDF()
	converter, err := convert.New(convert.Options{Validator: rejectingChecker{}})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer converter.Close()

	_, err = converter.Run(context.Background(), bytes.NewReader(pdf), int64(len(pdf)),
		convert.DocOptions{Name: "book.pdf"})
	if !errors.Is(err, convert.ErrInvalidOutput) {
		t.Fatalf("err = %v, want ErrInvalidOutput", err)
	}
	if strings.Contains(strings.ToLower(err.Error()), "epubcheck") {
		t.Errorf("error names epubcheck: %v", err)
	}
	if !strings.Contains(err.Error(), "builtin") {
		t.Errorf("error does not name the built-in checker: %v", err)
	}
	if explain := convert.Explain(err); strings.Contains(strings.ToLower(explain), "epubcheck") {
		t.Errorf("explained error names epubcheck: %s", explain)
	}
}
