package convert

import (
	"bytes"
	"image/png"
	"strings"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/testpdf"
)

func eqGlyphPath(x, y float64) testpdf.Path {
	return testpdf.Path{
		Ops: []testpdf.PathOp{
			{Op: "m", Args: []float64{x, y}},
			{Op: "c", Args: []float64{x + 2, y + 10, x + 6, y + 10, x + 8, y}},
			{Op: "l", Args: []float64{x + 8, y + 1}},
			{Op: "c", Args: []float64{x + 6, y + 11, x + 2, y + 11, x, y + 1}},
			{Op: "h"},
		},
		Fill:    true,
		FillRGB: [3]float64{18.0 / 255.0, 18.0 / 255.0, 18.0 / 255.0},
	}
}

func eqFormulaPaths(x, y float64) []testpdf.Path {
	paths := make([]testpdf.Path, 0, 5)
	for i := 0; i < 5; i++ {
		paths = append(paths, eqGlyphPath(x+float64(i)*16, y))
	}
	return paths
}

func eqEquationCount(html string) int {
	return strings.Count(html, `<figure class="equation">`)
}

func TestSyntheticDisplayEquationBecomesPNGFigure(t *testing.T) {
	paths := eqFormulaPaths(285, 650)
	pdf := testpdf.Build(1,
		testpdf.WithLines(
			testpdf.Line{Text: "The update is computed as follows:", Size: 12, X: 72, Y: 710},
			testpdf.Line{Text: "where the matrices are small and easy to compute.", Size: 12, X: 72, Y: 610},
		),
		testpdf.WithPaths(1, paths...),
	)

	result := runConvert(t, pdf)
	body := chapterBody(t, result.EPUB)

	if got := eqEquationCount(body); got != 1 {
		t.Fatalf("equation count = %d, want 1:\n%s", got, body)
	}
	if got := strings.Count(body, "<figure"); got != 1 {
		t.Fatalf("figure count = %d, want 1:\n%s", got, body)
	}
	eqAt := strings.Index(body, `<figure class="equation">`)
	leadAt := strings.Index(body, "The update is computed as follows:")
	nextAt := strings.Index(body, "where the matrices are small and easy to compute.")
	if leadAt < 0 || nextAt < 0 || !(leadAt < eqAt && eqAt < nextAt) {
		t.Errorf("reading order wrong: lead=%d equation=%d next=%d\n%s", leadAt, eqAt, nextAt, body)
	}
	if !strings.Contains(body, `alt="Equation"`) {
		t.Errorf("equation alt missing:\n%s", body)
	}
	if strings.Contains(result.Text, "Equation") {
		t.Errorf("ParagraphText included the generic equation alt: %q", result.Text)
	}

	files := zipFiles(t, result.EPUB)
	var imageName string
	for name := range files {
		if strings.HasPrefix(name, "OEBPS/images/") && strings.HasSuffix(name, ".png") && !strings.Contains(name, "cover") {
			imageName = name
			break
		}
	}
	if imageName == "" {
		t.Fatalf("no PNG equation image in EPUB: %v", mapKeys(files))
	}
	if !strings.Contains(body, `<img src="../images/`+strings.TrimPrefix(imageName, "OEBPS/images/")+`"`) {
		t.Errorf("chapter does not reference %s:\n%s", imageName, body)
	}
	img, err := png.Decode(bytes.NewReader(files[imageName]))
	if err != nil {
		t.Fatalf("decode %s: %v", imageName, err)
	}
	// 288 DPI is 4 px/pt; a figure rendered at the base 144 DPI would be
	// about half this wide.
	bounds := img.Bounds()
	if bounds.Dx() < 250 || bounds.Dy() < 30 {
		t.Errorf("equation PNG is %dx%d, want a roughly 288 DPI crop of the formula", bounds.Dx(), bounds.Dy())
	}
	dark := 0
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			r, g, b, _ := img.At(x, y).RGBA()
			if r>>8 < 128 && g>>8 < 128 && b>>8 < 128 {
				dark++
			}
		}
	}
	if dark == 0 {
		t.Errorf("equation PNG %s is blank", imageName)
	}
}

func TestSyntheticEquationNegativeFixtures(t *testing.T) {
	lead := "The update is computed as follows:"
	upperNext := "In code, we compute the update with a simple loop."

	t.Run("figure-style lead-in and uppercase next line", func(t *testing.T) {
		pdf := testpdf.Build(1,
			testpdf.WithLines(
				testpdf.Line{Text: "Figure 3", Size: 12, X: 72, Y: 710},
				testpdf.Line{Text: upperNext, Size: 12, X: 72, Y: 610},
			),
			testpdf.WithPaths(1, eqFormulaPaths(285, 650)...),
		)
		body := chapterBody(t, runConvert(t, pdf).EPUB)
		if got := eqEquationCount(body); got != 0 {
			t.Errorf("equation count = %d, want 0:\n%s", got, body)
		}
	})

	t.Run("light gray icon", func(t *testing.T) {
		paths := eqFormulaPaths(285, 650)
		for i := range paths {
			paths[i].FillRGB = [3]float64{0.75, 0.75, 0.75}
		}
		pdf := testpdf.Build(1,
			testpdf.WithLines(
				testpdf.Line{Text: lead, Size: 12, X: 72, Y: 710},
				testpdf.Line{Text: "where the matrices are small and easy to compute.", Size: 12, X: 72, Y: 610},
			),
			testpdf.WithPaths(1, paths...),
		)
		body := chapterBody(t, runConvert(t, pdf).EPUB)
		if got := eqEquationCount(body); got != 0 {
			t.Errorf("equation count = %d, want 0:\n%s", got, body)
		}
	})

	t.Run("horizontal rule", func(t *testing.T) {
		rule := coloredRect(250, 655, 380, 656, 0, 0, 0)
		pdf := testpdf.Build(1,
			testpdf.WithLines(
				testpdf.Line{Text: lead, Size: 12, X: 72, Y: 710},
				testpdf.Line{Text: "where the matrices are small and easy to compute.", Size: 12, X: 72, Y: 610},
			),
			testpdf.WithPaths(1, rule),
		)
		body := chapterBody(t, runConvert(t, pdf).EPUB)
		if got := eqEquationCount(body); got != 0 {
			t.Errorf("equation count = %d, want 0:\n%s", got, body)
		}
	})
}
