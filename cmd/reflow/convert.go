package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/convert"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/kindle"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/ocr"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/validate"
)

func convertCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("convert", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprint(stderr, `usage: reflow convert [-o file.epub|file.azw3] [-password pass] <file.pdf>

Convert a PDF into a reflowable EPUB 3 ebook, or into a Kindle AZW3 when -o
ends in .azw3 (kindling-cli is needed for AZW3). -password opens an encrypted
document you can already read; it is used for this run only.
`)
	}

	outPath := fs.String("o", "", "output path: .epub, or .azw3 with kindling-cli (default: the input name with .epub)")
	quiet := fs.Bool("q", false, "suppress progress messages")
	useOCR := fs.Bool("ocr", true, "read pages with no text layer using tesseract")
	useValidation := fs.Bool("validate", true, "reject the book if EPUBCheck finds errors")
	password := fs.String("password", "", "password for an encrypted PDF you can already open")

	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return exitUsage
	}

	path := fs.Arg(0)
	dest := *outPath
	if dest == "" {
		dest = strings.TrimSuffix(path, filepath.Ext(path)) + ".epub"
	}

	// Locate kindling before converting so a missing tool fails at once rather
	// than after a long conversion that could not be delivered.
	var kindleBuilder *kindle.Builder
	if isAZW3Path(dest) {
		var err error
		kindleBuilder, err = kindle.New()
		if err != nil {
			fmt.Fprintf(stderr, "reflow: %v; run `make kindling`, install kindling-cli or set KINDLING_BIN\n", err)
			return exitFailure
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	progress := func(format string, args ...any) {
		if !*quiet {
			fmt.Fprintf(stderr, format+"\n", args...)
		}
	}

	// #nosec G304 -- path is the file the user asked to convert.
	f, err := os.Open(path)
	if err != nil {
		fmt.Fprintln(stderr, "reflow:", err)
		return exitFailure
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		fmt.Fprintln(stderr, "reflow:", err)
		return exitFailure
	}

	progress("%s: %d bytes", path, info.Size())

	var recognizer ocr.Recognizer
	if *useOCR {
		recognizer, err = ocr.NewTesseract()
		if err != nil {
			progress("OCR disabled: %v", err)
		}
	}

	var validator validate.Checker
	if *useValidation {
		v, vErr := validate.NewEpubCheck()
		if vErr != nil {
			progress("validation skipped: %v", vErr)
		} else {
			validator = v
		}
	}

	result, err := convert.Convert(ctx, f, info.Size(), convert.Options{
		OCR:       recognizer,
		Validator: validator,
	}, convert.DocOptions{Name: filepath.Base(path), Password: *password})
	if err != nil {
		fmt.Fprintln(stderr, "reflow:", convert.Explain(err))
		return exitFailure
	}

	progress("%d pages, %d blocks, %d chapters", result.Pages, result.Blocks, len(result.Chapters))
	if result.Validation != nil {
		progress("epubcheck: %d errors, %d warnings", result.Validation.Errors, result.Validation.Warnings)
	}
	for _, issue := range result.Quality.Issues {
		progress("  %s: %s", strings.ToUpper(string(issue.Severity)), issue.Message)
	}

	outData := result.EPUB
	if kindleBuilder != nil {
		azw3, err := kindleBuilder.Build(ctx, result.EPUB)
		if err != nil {
			fmt.Fprintln(stderr, "reflow:", err)
			fmt.Fprintf(stderr, "reflow: -o %s still works\n", epubPathFor(dest))
			return exitFailure
		}
		outData = azw3
	}

	if err := writeFileAtomic(dest, outData); err != nil {
		fmt.Fprintln(stderr, "reflow:", err)
		return exitFailure
	}

	fmt.Fprintf(stdout, "wrote %s (%d pages, %d chapter%s, %s %d/100)\n",
		dest, result.Pages, len(result.Chapters), plural(len(result.Chapters)),
		result.Quality.Tier, result.Quality.Score)
	return exitOK
}

func isAZW3Path(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".azw3")
}

func epubPathFor(path string) string {
	return strings.TrimSuffix(path, filepath.Ext(path)) + ".epub"
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// writeFileAtomic writes through a temporary file so a failure never leaves a
// truncated book behind.
func writeFileAtomic(dest string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".reflow-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())

	if _, err := tmp.Write(data); err != nil {
		// The write error is the useful one; a close error on a file that is
		// about to be removed adds nothing.
		_ = tmp.Close() //nolint:errcheck // see above
		return err
	}
	// CreateTemp uses 0600; an ebook should be readable like any other file.
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close() //nolint:errcheck // the chmod error is the one to keep
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}

	return os.Rename(tmp.Name(), dest)
}
