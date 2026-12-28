package main

import (
	"archive/zip"
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/kindle"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/testpdf"
)

func TestConvertWritesEPUB(t *testing.T) {
	in := writePDF(t, 3)
	out := filepath.Join(t.TempDir(), "book.epub")

	var stdout, stderr bytes.Buffer
	if code := run([]string{"convert", "-o", out, in}, &stdout, &stderr); code != exitOK {
		t.Fatalf("exit code = %d, stderr = %q", code, stderr.String())
	}

	zr, err := zip.OpenReader(out)
	if err != nil {
		t.Fatalf("output is not a ZIP archive: %v", err)
	}
	defer zr.Close()

	if len(zr.File) == 0 || zr.File[0].Name != "mimetype" {
		t.Fatalf("first archive entry is not mimetype: %v", zr.File[0].Name)
	}

	names := map[string]bool{}
	for _, f := range zr.File {
		names[f.Name] = true
	}
	for _, want := range []string{"mimetype", "META-INF/container.xml", "OEBPS/package.opf", "OEBPS/nav.xhtml"} {
		if !names[want] {
			t.Errorf("archive is missing %q", want)
		}
	}

	if !strings.Contains(stdout.String(), out) {
		t.Errorf("stdout = %q, want it to name the output file", stdout.String())
	}
	if !strings.Contains(stdout.String(), "3 pages") {
		t.Errorf("stdout = %q, want the page count", stdout.String())
	}
	if !strings.Contains(stdout.String(), "/100") {
		t.Errorf("stdout = %q, want a quality score", stdout.String())
	}
}

func TestConvertProgressIsOptional(t *testing.T) {
	in := writePDF(t, 1)

	t.Run("progress by default", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if code := run([]string{"convert", "-o", filepath.Join(t.TempDir(), "a.epub"), in}, &stdout, &stderr); code != exitOK {
			t.Fatalf("exit code = %d, stderr = %q", code, stderr.String())
		}
		if stderr.Len() == 0 {
			t.Error("stderr is empty, want progress messages")
		}
	})

	t.Run("quiet", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if code := run([]string{"convert", "-q", "-o", filepath.Join(t.TempDir(), "b.epub"), in}, &stdout, &stderr); code != exitOK {
			t.Fatalf("exit code = %d, stderr = %q", code, stderr.String())
		}
		if stderr.Len() != 0 {
			t.Errorf("stderr = %q, want silence", stderr.String())
		}
	})
}

func TestConvertDefaultsToInputName(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "book.pdf")
	if err := os.WriteFile(in, testpdf.Build(1), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	if code := run([]string{"convert", "-q", in}, &stdout, &stderr); code != exitOK {
		t.Fatalf("exit code = %d, stderr = %q", code, stderr.String())
	}

	out := filepath.Join(dir, "book.epub")
	if _, err := os.Stat(out); err != nil {
		t.Fatalf("expected output at %s: %v", out, err)
	}
}

func TestConvertEmbedsFigures(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 120, 120))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: color.RGBA{R: 10, G: 120, B: 200, A: 255}}, image.Point{}, draw.Src)
	var jpegData bytes.Buffer
	if err := jpeg.Encode(&jpegData, img, nil); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	in := filepath.Join(dir, "picture.pdf")
	if err := os.WriteFile(in, testpdf.Build(1, testpdf.WithImage(jpegData.Bytes(), 120, 120, 200, 200)), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "picture.epub")

	var stdout, stderr bytes.Buffer
	if code := run([]string{"convert", "-q", "-o", out, in}, &stdout, &stderr); code != exitOK {
		t.Fatalf("exit code = %d, stderr = %q", code, stderr.String())
	}

	zr, err := zip.OpenReader(out)
	if err != nil {
		t.Fatalf("open output: %v", err)
	}
	defer zr.Close()

	names := map[string]bool{}
	for _, f := range zr.File {
		names[f.Name] = true
	}
	if !names["OEBPS/images/fig-001.jpg"] {
		t.Fatalf("archive has no figure; entries: %v", names)
	}
}

func TestConvertRequiresOneArgument(t *testing.T) {
	var stdout, stderr bytes.Buffer

	if code := run([]string{"convert"}, &stdout, &stderr); code != exitUsage {
		t.Fatalf("exit code = %d, want %d", code, exitUsage)
	}
	if !strings.Contains(stderr.String(), "usage: reflow convert") {
		t.Errorf("stderr = %q, want convert usage", stderr.String())
	}
}

func TestConvertPutsColumnsInReadingOrder(t *testing.T) {
	// The source interleaves the columns, which is what a PDF content stream
	// looks like. The output must read the left column first.
	pdf := testpdf.Build(1, testpdf.WithLines(
		testpdf.Line{Text: "Left one.", Size: 12, X: 72, Y: 700},
		testpdf.Line{Text: "Right one.", Size: 12, X: 320, Y: 700},
		testpdf.Line{Text: "Left two.", Size: 12, X: 72, Y: 680},
		testpdf.Line{Text: "Right two.", Size: 12, X: 320, Y: 680},
		testpdf.Line{Text: "Left three.", Size: 12, X: 72, Y: 660},
		testpdf.Line{Text: "Right three.", Size: 12, X: 320, Y: 660},
	))

	dir := t.TempDir()
	in := filepath.Join(dir, "columns.pdf")
	if err := os.WriteFile(in, pdf, 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "columns.epub")

	var stdout, stderr bytes.Buffer
	if code := run([]string{"convert", "-q", "-o", out, in}, &stdout, &stderr); code != exitOK {
		t.Fatalf("exit code = %d, stderr = %q", code, stderr.String())
	}

	zr, err := zip.OpenReader(out)
	if err != nil {
		t.Fatalf("open output: %v", err)
	}
	defer zr.Close()

	var chapter string
	for _, f := range zr.File {
		if f.Name == "OEBPS/text/chapter-001.xhtml" {
			rc, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			body, _ := io.ReadAll(rc)
			rc.Close()
			chapter = string(body)
		}
	}
	if chapter == "" {
		t.Fatal("chapter document not found")
	}

	left := strings.Index(chapter, "Left three.")
	right := strings.Index(chapter, "Right one.")
	if left < 0 || right < 0 {
		t.Fatalf("chapter is missing text:\n%s", chapter)
	}
	if left > right {
		t.Errorf("right column text appears before the end of the left column:\n%s", chapter)
	}
}

func TestConvertRecoversRuledTables(t *testing.T) {
	// A frame-ruled table: rules above and below, the words carrying the
	// grid. What the real invoice taught, committed as a fixture.
	pdf := testpdf.Build(1,
		testpdf.WithPages([]testpdf.Line{
			{Text: "Date", Size: 12, X: 72, Y: 660},
			{Text: "Task", Size: 12, X: 200, Y: 660},
			{Text: "Hours", Size: 12, X: 320, Y: 660},
			{Text: "Total", Size: 12, X: 450, Y: 660},
			{Text: "8 Oct", Size: 12, X: 72, Y: 620},
			{Text: "Meeting", Size: 12, X: 200, Y: 620},
			{Text: "1", Size: 12, X: 320, Y: 620},
			{Text: "1,500.00", Size: 12, X: 450, Y: 620},
		}),
		testpdf.WithRules(
			testpdf.LineRule{X0: 45, Y0: 680, X1: 549, Y1: 680},
			testpdf.LineRule{X0: 45, Y0: 600, X1: 549, Y1: 600},
		),
	)

	dir := t.TempDir()
	in := filepath.Join(dir, "table.pdf")
	if err := os.WriteFile(in, pdf, 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "table.epub")

	var stdout, stderr bytes.Buffer
	if code := run([]string{"convert", "-q", "-o", out, in}, &stdout, &stderr); code != exitOK {
		t.Fatalf("exit code = %d, stderr = %q", code, stderr.String())
	}

	zr, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()

	var chapter string
	for _, f := range zr.File {
		if f.Name == "OEBPS/text/chapter-001.xhtml" {
			rc, _ := f.Open()
			body, _ := io.ReadAll(rc)
			rc.Close()
			chapter = string(body)
		}
	}
	if chapter == "" {
		t.Fatal("chapter not found")
	}

	if !strings.Contains(chapter, "<table>") {
		t.Fatalf("no table in the output:\n%s", chapter)
	}
	for _, want := range []string{"<td>Date</td>", "<td>Meeting</td>", "<td>1,500.00</td>"} {
		if !strings.Contains(chapter, want) {
			t.Errorf("table is missing %q:\n%s", want, chapter)
		}
	}
	// The words were absorbed into the grid, not duplicated as paragraphs.
	if strings.Contains(chapter, "<p>Meeting</p>") {
		t.Errorf("table text also emitted as a paragraph:\n%s", chapter)
	}
}

func requireKindlingCLI(t *testing.T) {
	t.Helper()
	_, err := kindle.New()
	if err == nil {
		return
	}
	if os.Getenv("REFLOW_REQUIRE_KINDLING") == "1" {
		t.Fatalf("kindling is required but unavailable: %v", err)
	}
	t.Skipf("kindling is not available: %v", err)
}

func TestConvertAZW3NeedsKindlingBeforeConverting(t *testing.T) {
	t.Setenv("KINDLING_BIN", filepath.Join(t.TempDir(), "missing-kindling-cli"))

	for _, name := range []string{"book.azw3", "BOOK.AZW3"} {
		t.Run(name, func(t *testing.T) {
			in := writePDF(t, 1)
			dir := t.TempDir()
			out := filepath.Join(dir, name)

			var stdout, stderr bytes.Buffer
			if code := run([]string{"convert", "-o", out, in}, &stdout, &stderr); code != exitFailure {
				t.Fatalf("exit code = %d, want %d; stderr = %q", code, exitFailure, stderr.String())
			}
			if _, err := os.Stat(out); !os.IsNotExist(err) {
				t.Errorf("output file exists after failure: %v", err)
			}
			msg := stderr.String()
			for _, want := range []string{"make kindling", "kindling-cli", "KINDLING_BIN"} {
				if !strings.Contains(msg, want) {
					t.Errorf("stderr = %q, want it to mention %q", msg, want)
				}
			}
			if strings.Contains(msg, " bytes") || strings.Contains(msg, "pages,") {
				t.Errorf("stderr = %q, want the failure before conversion", msg)
			}
		})
	}
}

func TestConvertFailingKindlingLeavesNoOutput(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "kindling-cli")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\necho 'kindling failed' >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KINDLING_BIN", fake)

	in := writePDF(t, 1)
	out := filepath.Join(dir, "book.azw3")

	var stdout, stderr bytes.Buffer
	if code := run([]string{"convert", "-q", "-o", out, in}, &stdout, &stderr); code != exitFailure {
		t.Fatalf("exit code = %d, want %d; stderr = %q", code, exitFailure, stderr.String())
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Errorf("output file exists after failure: %v", err)
	}
	epub := filepath.Join(dir, "book.epub")
	if !strings.Contains(stderr.String(), "-o "+epub+" still works") {
		t.Errorf("stderr = %q, want it to offer -o %s", stderr.String(), epub)
	}
}

func TestConvertBuildsAZW3EndToEnd(t *testing.T) {
	requireKindlingCLI(t)

	in := writePDF(t, 1)
	out := filepath.Join(t.TempDir(), "book.azw3")

	var stdout, stderr bytes.Buffer
	if code := run([]string{"convert", "-q", "-o", out, in}, &stdout, &stderr); code != exitOK {
		t.Fatalf("exit code = %d, stderr = %q", code, stderr.String())
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("read output: %v", err)
	}
	if len(data) < 68 || string(data[60:68]) != "BOOKMOBI" {
		t.Fatalf("output is not a PalmDB book with BOOKMOBI at byte 60 (len %d)", len(data))
	}
	if bytes.HasPrefix(data, []byte("PK")) {
		t.Error("AZW3 output is a ZIP/EPUB, not a Kindle book")
	}
	if !strings.Contains(stdout.String(), "wrote "+out) {
		t.Errorf("stdout = %q, want the wrote line to name %s", stdout.String(), out)
	}
}
