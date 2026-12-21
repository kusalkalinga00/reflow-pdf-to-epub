package corpus

import (
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/render"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/testpdf"
	"strconv"
)

func line(text string, size, x, y float64) testpdf.Line {
	return testpdf.Line{Text: text, Size: size, X: x, Y: y}
}

func monoLine(text string, size, x, y float64) testpdf.Line {
	return testpdf.Line{Text: text, Size: size, X: x, Y: y, Font: "mono"}
}

// Synthetic returns the built-in corpus.
//
// The PDFs are generated rather than committed: it keeps the repository free of
// binary fixtures, and it means a case can state its expected text next to the
// layout that produces it. Each case targets one failure mode the pipeline has
// a stage for.
func Synthetic() []Case {
	cases := []Case{
		singleColumn(),
		twoColumns(),
		headingChapters(),
		runningHeads(),
		spacedHeading(),
		codeListing(),
		hyphenatedBreak(),
		scanned(),
		vectorFigure(),
		flippedTiles(),
		vectorCover(),
	}
	// The original text-only cases must stay figure-free. An unset expectation
	// means zero in the built-in corpus; a loaded real book leaves it nil.
	for i := range cases {
		if cases[i].WantFigures == nil {
			cases[i].WantFigures = figureCount(0)
		}
	}
	return cases
}

func figureCount(n int) *int { return &n }

func coloredRect(x0, y0, x1, y1, r, g, b float64) testpdf.Path {
	return testpdf.Path{
		Ops:     []testpdf.PathOp{{Op: "re", Args: []float64{x0, y0, x1 - x0, y1 - y0}}},
		Fill:    true,
		FillRGB: [3]float64{r, g, b},
	}
}

// vectorFigure places a diagram drawn with filled boxes and a curved stroke
// above a "Figure N" caption. Its labels must leave the body and reach the
// reader through the figure's alt text.
func vectorFigure() Case {
	pdf := testpdf.Build(1,
		testpdf.WithPaths(1,
			coloredRect(100, 480, 190, 570, 0.85, 0.25, 0.25),
			coloredRect(196, 480, 286, 570, 0.25, 0.5, 0.85),
			testpdf.Path{
				Ops:       []testpdf.PathOp{{Op: "m", Args: []float64{200, 525}}, {Op: "c", Args: []float64{205, 540, 210, 510, 215, 525}}},
				Stroke:    true,
				LineWidth: 2,
				StrokeRGB: [3]float64{0.1, 0.1, 0.1},
			},
		),
		testpdf.WithPages([]testpdf.Line{
			line("The quick brown fox jumps over the lazy dog while the printer hums quietly.", 12, 72, 790),
			line("This second prose line keeps the character-weighted body size at twelve points.", 12, 72, 776),
			line("More ordinary prose sits above the diagram without any caption here.", 12, 72, 762),
			line("Input", 8, 115, 525),
			line("Encoder", 8, 208, 525),
			line("Output", 8, 252, 525),
			line("Figure 1.1 Synthetic vector flow with labels", 9, 100, 448),
			line("The paragraph below the figure continues with ordinary body sized reading text.", 12, 72, 390),
			line("A final line of prose appears under the caption and above the bottom margin.", 12, 72, 376),
		}),
	)

	return Case{
		Name: "vector-figure",
		PDF:  pdf,
		WantText: "The quick brown fox jumps over the lazy dog while the printer hums quietly. " +
			"This second prose line keeps the character-weighted body size at twelve points. " +
			"More ordinary prose sits above the diagram without any caption here. " +
			"Figure 1.1 Synthetic vector flow with labels Input Encoder Output " +
			"The paragraph below the figure continues with ordinary body sized reading text. " +
			"A final line of prose appears under the caption and above the bottom margin.",
		WantOrder:   []string{"More ordinary prose", "Figure 1.1 Synthetic vector flow", "The paragraph below the figure"},
		WantFigures: figureCount(1),
	}
}

// flippedTiles draws two image tiles with a negative-d matrix (raw samples
// are stored upside down) below a caption. Neither tile can pass through, so
// the region is rasterised into one upright figure.
func flippedTiles() Case {
	const w, h = 20, 20
	rgb := make([]byte, w*h*3)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			o := (y*w + x) * 3
			if y < h/2 {
				rgb[o] = 255
			} else {
				rgb[o+2] = 255
			}
		}
	}
	spec := testpdf.FlateImage(rgb, w, h)

	pdf := testpdf.Build(1,
		testpdf.WithLines(
			line("The quick brown fox jumps over the lazy dog while the printer hums quietly.", 12, 72, 790),
			line("This second prose line keeps the character-weighted body size at twelve points.", 12, 72, 776),
			line("Figure 2. Tiled screenshot with flipped image matrices", 9, 100, 440),
			line("More ordinary prose sits below the figure and keeps the body text size dominant.", 12, 72, 360),
		),
		testpdf.WithImageAt(1, spec, [6]float64{100, 0, 0, -100, 100, 560}),
		testpdf.WithImageAt(1, spec, [6]float64{100, 0, 0, -100, 200, 560}),
	)

	return Case{
		Name: "flipped-tiles",
		PDF:  pdf,
		WantText: "The quick brown fox jumps over the lazy dog while the printer hums quietly. " +
			"This second prose line keeps the character-weighted body size at twelve points. " +
			"Figure 2. Tiled screenshot with flipped image matrices " +
			"More ordinary prose sits below the figure and keeps the body text size dominant.",
		WantOrder:   []string{"This second prose line", "Figure 2. Tiled screenshot", "More ordinary prose"},
		WantFigures: figureCount(1),
	}
}

// vectorCover is a page-1 vector cover whose big title is dropped and whose
// artwork becomes the EPUB cover image; page 2 starts the reading text.
func vectorCover() Case {
	pdf := testpdf.Build(2,
		testpdf.WithPaths(1,
			coloredRect(20, 20, 300, 822, 0.35, 0.1, 0.1),
			coloredRect(310, 120, 575, 720, 0.95, 0.75, 0.2),
		),
		testpdf.WithPages(
			[]testpdf.Line{
				line("VECTOR COVER", 24, 60, 760),
				line("by Test Author", 12, 60, 730),
			},
			[]testpdf.Line{
				line("The quick brown fox jumps over the lazy dog while the printer hums quietly.", 12, 72, 790),
				line("This second prose line keeps the character-weighted body size at twelve points.", 12, 72, 776),
				line("A third line of ordinary body prose sits on the chapter page after the cover.", 12, 72, 762),
			},
		),
	)

	return Case{
		Name: "vector-cover",
		PDF:  pdf,
		WantText: "The quick brown fox jumps over the lazy dog while the printer hums quietly. " +
			"This second prose line keeps the character-weighted body size at twelve points. " +
			"A third line of ordinary body prose sits on the chapter page after the cover.",
		WantOrder:   []string{"The quick brown fox", "A third line of ordinary body prose"},
		WantFigures: figureCount(0),
		WantCover:   true,
	}
}

const listingText = "def scale(values):\n    total = 0\n    for value in values:\n        total += value\n\n    return total"

// codeListing has a Courier listing between two prose paragraphs. The lines are
// positioned on a 6pt advance grid so four columns of indentation work out to
// 24 points, and the gap before the final line stands for a blank line.
func codeListing() Case {
	pdf := testpdf.Build(1, testpdf.WithPages([]testpdf.Line{
		line("The listing below sums the values.", 12, 72, 760),
		monoLine("def scale(values):", 10, 72, 730),
		monoLine("total = 0", 10, 96, 716),
		monoLine("for value in values:", 10, 96, 702),
		monoLine("total += value", 10, 120, 688),
		monoLine("return total", 10, 96, 660),
		line("The function returns the total.", 12, 72, 620),
	}))

	return Case{
		Name:      "code-listing",
		PDF:       pdf,
		WantText:  "The listing below sums the values. " + listingText + " The function returns the total.",
		WantOrder: []string{"The listing below", "def scale(values):", "return total", "The function returns"},
	}
}

// hyphenatedBreak covers both sides of the line-end hyphen decision: a plain
// word split across lines loses its hyphen ("effi-" + "cient"), while a
// compound the document writes with a hyphen mid-line keeps it ("self-" +
// "attention"). PDFium maps the base-14 Helvetica hyphen to U+0002 at a line
// end, which normalize turns back into a hyphen before joining.
func hyphenatedBreak() Case {
	pdf := testpdf.Build(1, testpdf.WithPages([]testpdf.Line{
		line("This method is effi-", 12, 72, 760),
		line("cient for large inputs.", 12, 72, 746),
		line("We use self-attention to compare tokens.", 12, 72, 710),
		line("The model uses self-", 12, 72, 696),
		line("attention over the sequence.", 12, 72, 682),
	}))

	return Case{
		Name:     "hyphenated-break",
		PDF:      pdf,
		WantText: "This method is efficient for large inputs. We use self-attention to compare tokens. The model uses self-attention over the sequence.",
		WantOrder: []string{
			"efficient",
			"self-attention to",
			"self-attention over",
		},
	}
}

func singleColumn() Case {
	pdf := testpdf.Build(2, testpdf.WithPages(
		[]testpdf.Line{
			line("First line of the book.", 12, 72, 700),
			line("Second line follows.", 12, 72, 660),
		},
		[]testpdf.Line{
			line("Second page content.", 12, 72, 700),
		},
	))

	return Case{
		Name:      "single-column",
		PDF:       pdf,
		WantText:  "First line of the book. Second line follows. Second page content.",
		WantOrder: []string{"First line", "Second line", "Second page"},
	}
}

func twoColumns() Case {
	pdf := testpdf.Build(1, testpdf.WithPages([]testpdf.Line{
		line("Left column starts here.", 12, 72, 700),
		line("Right column starts here.", 12, 320, 700),
		line("Second left line.", 12, 72, 680),
		line("Second right line.", 12, 320, 680),
	}))

	return Case{
		Name:      "two-columns",
		PDF:       pdf,
		WantText:  "Left column starts here. Second left line. Right column starts here. Second right line.",
		WantOrder: []string{"Second left", "Right column starts"},
	}
}

func headingChapters() Case {
	pdf := testpdf.Build(1, testpdf.WithPages([]testpdf.Line{
		line("Chapter One", 24, 72, 700),
		line("The first body line of the chapter.", 12, 72, 660),
		line("A second body line here.", 12, 72, 640),
		line("Chapter Two", 24, 72, 560),
		line("The second chapter body line.", 12, 72, 520),
		line("A second line for chapter two.", 12, 72, 500),
	}))

	return Case{
		Name:         "headings",
		PDF:          pdf,
		WantText:     "Chapter One The first body line of the chapter. A second body line here. Chapter Two The second chapter body line. A second line for chapter two.",
		WantChapters: []string{"Chapter One", "Chapter Two"},
		WantOrder:    []string{"Chapter One", "Chapter Two"},
	}
}

func runningHeads() Case {
	pages := make([][]testpdf.Line, 0, 3)
	for i := 1; i <= 3; i++ {
		pages = append(pages, []testpdf.Line{
			line("The Long Road", 12, 72, 800),
			line(footerForPage(i), 12, 300, 30),
			line(bodyForPage(i), 12, 72, 600),
		})
	}

	return Case{
		Name:      "running-heads",
		PDF:       testpdf.Build(3, testpdf.WithPages(pages...)),
		WantText:  "Body of page 1. Body of page 2. Body of page 3.",
		WantOrder: []string{"Body of page 1", "Body of page 3"},
	}
}

func spacedHeading() Case {
	pdf := testpdf.Build(1, testpdf.WithPages([]testpdf.Line{
		line("C O N T E N T S", 20, 72, 700),
		line("The body of the document.", 12, 72, 660),
	}))

	return Case{
		Name:         "spaced-heading",
		PDF:          pdf,
		WantText:     "CONTENTS The body of the document.",
		WantChapters: []string{"CONTENTS"},
	}
}

// scanned has a page with no text layer at all, which is what a scan looks like
// to extraction. The pipeline must refuse it rather than emit an empty book.
func scanned() Case {
	return Case{
		Name:      "scanned",
		PDF:       testpdf.Build(1, testpdf.WithPages(nil)),
		WantError: render.ErrNoText,
	}
}

func bodyForPage(n int) string {
	return "Body of page " + strconv.Itoa(n) + "."
}

func footerForPage(n int) string {
	return strconv.Itoa(n)
}
