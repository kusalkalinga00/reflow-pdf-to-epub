//go:build !js || !wasm

// Command testgen writes the fixtures and native EPUBs the browser parity test
// compares against. It uses the synthetic corpus, one password-protected PDF
// and one image-only scan; no private corpus material is involved.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"os"
	"path/filepath"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/convert"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/corpus"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/ingest"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/render"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/testpdf"
)

type fixture struct {
	Name     string `json:"name"`
	PDF      string `json:"pdf"`
	EPUB     string `json:"epub,omitempty"`
	Password string `json:"password,omitempty"`
	Code     string `json:"code,omitempty"`
}

func main() {
	out := flag.String("out", "", "directory to write fixtures into")
	flag.Parse()
	if *out == "" {
		fmt.Fprintln(os.Stderr, "testgen: -out is required")
		os.Exit(2)
	}
	if err := os.RemoveAll(*out); err != nil {
		fatal(err)
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		fatal(err)
	}

	var fixtures []fixture
	for _, c := range corpus.Synthetic() {
		name := c.Name + ".pdf"
		if err := os.WriteFile(filepath.Join(*out, c.Name+".pdf"), c.PDF, 0o644); err != nil {
			fatal(err)
		}
		f := fixture{Name: c.Name, PDF: c.Name + ".pdf"}
		result, err := convert.Convert(context.Background(), bytes.NewReader(c.PDF), int64(len(c.PDF)),
			convert.Options{}, convert.DocOptions{Name: name})
		if c.WantError != nil {
			if err == nil {
				fatal(fmt.Errorf("%s: expected error %v, got a book", c.Name, c.WantError))
			}
			f.Code = errorCode(err)
		} else {
			if err != nil {
				fatal(fmt.Errorf("%s: native conversion: %w", c.Name, err))
			}
			f.EPUB = c.Name + ".epub"
			if err := os.WriteFile(filepath.Join(*out, f.EPUB), result.EPUB, 0o644); err != nil {
				fatal(err)
			}
		}
		fixtures = append(fixtures, f)
	}

	locked := lockedPDF()
	if err := os.WriteFile(filepath.Join(*out, "locked.pdf"), locked, 0o644); err != nil {
		fatal(err)
	}
	result, err := convert.Convert(context.Background(), bytes.NewReader(locked), int64(len(locked)),
		convert.Options{}, convert.DocOptions{Name: "locked.pdf", Password: "open-sesame"})
	if err != nil {
		fatal(fmt.Errorf("locked.pdf: %w", err))
	}
	if err := os.WriteFile(filepath.Join(*out, "locked.epub"), result.EPUB, 0o644); err != nil {
		fatal(err)
	}
	fixtures = append(fixtures, fixture{
		Name:     "locked",
		PDF:      "locked.pdf",
		EPUB:     "locked.epub",
		Password: "open-sesame",
	})

	scan := scanPDF()
	if err := os.WriteFile(filepath.Join(*out, "image-scan.pdf"), scan, 0o644); err != nil {
		fatal(err)
	}
	result, err = convert.Convert(context.Background(), bytes.NewReader(scan), int64(len(scan)),
		convert.Options{}, convert.DocOptions{Name: "image-scan.pdf"})
	if err != nil {
		fatal(fmt.Errorf("image-scan.pdf: %w", err))
	}
	if err := os.WriteFile(filepath.Join(*out, "image-scan.epub"), result.EPUB, 0o644); err != nil {
		fatal(err)
	}
	fixtures = append(fixtures, fixture{
		Name: "image-scan",
		PDF:  "image-scan.pdf",
		EPUB: "image-scan.epub",
	})

	manifest, err := json.MarshalIndent(fixtures, "", "  ")
	if err != nil {
		fatal(err)
	}
	if err := os.WriteFile(filepath.Join(*out, "manifest.json"), append(manifest, '\n'), 0o644); err != nil {
		fatal(err)
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "testgen:", err)
	os.Exit(1)
}

func errorCode(err error) string {
	switch {
	case errors.Is(err, ingest.ErrEncrypted):
		return "password"
	case errors.Is(err, ingest.ErrTooLarge):
		return "too-large"
	case errors.Is(err, ingest.ErrTooManyPages):
		return "too-many-pages"
	case errors.Is(err, ingest.ErrInvalid):
		return "invalid"
	case errors.Is(err, render.ErrNoText):
		return "no-text"
	case errors.Is(err, convert.ErrInvalidOutput):
		return "invalid-output"
	default:
		return "internal"
	}
}

func lockedPDF() []byte {
	plain := testpdf.Build(1, testpdf.WithLines(
		testpdf.Line{Text: "A locked page opens with the right password.", Size: 12, X: 72, Y: 760},
		testpdf.Line{Text: "The second line gives the chapter ordinary prose to lay out.", Size: 12, X: 72, Y: 744},
	))
	conf := model.NewDefaultConfiguration()
	conf.UserPW = "open-sesame"
	conf.OwnerPW = "owner-secret"
	conf.EncryptUsingAES = true
	conf.EncryptKeyLength = 256

	var out bytes.Buffer
	if err := api.Encrypt(context.Background(), bytes.NewReader(plain), &out, conf); err != nil {
		fatal(fmt.Errorf("encrypt fixture: %w", err))
	}
	return out.Bytes()
}

func scanPDF() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 120, 120))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: color.RGBA{R: 40, G: 110, B: 200, A: 255}}, image.Point{}, draw.Src)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		fatal(fmt.Errorf("encode scan image: %w", err))
	}
	return testpdf.Build(1,
		testpdf.WithPages(nil),
		testpdf.WithImage(buf.Bytes(), 120, 120, 400, 400),
	)
}
