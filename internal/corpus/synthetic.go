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
		listingAnnotations(),
		asideNote(),
		inlineMath(),
		tocPage(),
		indexPage(),
		displayEquation(),
	}
	// The original text-only cases must stay figure-free. An unset expectation
	// means zero in the built-in corpus; a loaded real book leaves it nil.
	// The milestone 3 expectations follow the same rule: a story that has no
	// listing annotations, asides, equations, printed contents, index or
	// subscripts must prove that those stages stayed off.
	for i := range cases {
		if cases[i].WantFigures == nil {
			cases[i].WantFigures = figureCount(0)
		}
		if cases[i].WantListingAnnotations == nil {
			cases[i].WantListingAnnotations = count(0)
		}
		if cases[i].WantAsides == nil {
			cases[i].WantAsides = count(0)
		}
		if cases[i].WantEquations == nil {
			cases[i].WantEquations = count(0)
		}
		if cases[i].WantTOCEntries == nil {
			cases[i].WantTOCEntries = count(0)
		}
		if cases[i].WantIndexEntries == nil {
			cases[i].WantIndexEntries = count(0)
		}
		if cases[i].WantSubscripts == nil {
			cases[i].WantSubscripts = count(0)
		}
	}
	return cases
}

func figureCount(n int) *int { return &n }

func count(n int) *int { return &n }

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

// listingAnnotations places a Courier listing with one note between the
// caption and the code and a two-line note in the right margin. The notes must
// be attached to the listing as annotations instead of splitting it or
// appearing in prose order.
func listingAnnotations() Case {
	pdf := testpdf.Build(1, testpdf.WithPages([]testpdf.Line{
		line("The example below walks through a small inventory ledger.", 12, 72, 790),
		line("A second prose line keeps the body size at twelve points.", 12, 72, 776),
		line("More prose sits above the listing and holds the same size.", 12, 72, 762),
		line("Listing 1.1 Inventory ledger update", 11, 105, 640),
		line("Runs once per ledger", 10, 80, 615),
		monoLine("stock = 4", 10, 72, 590),
		monoLine("add = 3", 10, 72, 576),
		monoLine("total = stock + add", 10, 72, 562),
		line("Rounds totals to the", 10, 330, 560),
		line("nearest whole unit", 10, 330, 548),
		monoLine("log = total", 10, 72, 548),
		monoLine("print(log)", 10, 72, 534),
		line("After the listing ordinary body prose resumes in reading order.", 12, 72, 470),
		line("A final body line confirms the note stayed out of the prose flow.", 12, 72, 456),
	}))

	return Case{
		Name: "listing-annotations",
		PDF:  pdf,
		WantText: "The example below walks through a small inventory ledger. " +
			"A second prose line keeps the body size at twelve points. " +
			"More prose sits above the listing and holds the same size. " +
			"Listing 1.1 Inventory ledger update " +
			"stock = 4 add = 3 total = stock + add log = total print(log) " +
			"Runs once per ledger Rounds totals to the nearest whole unit " +
			"After the listing ordinary body prose resumes in reading order. " +
			"A final body line confirms the note stayed out of the prose flow.",
		WantOrder: []string{
			"The example below",
			"Listing 1.1 Inventory ledger update",
			"stock = 4",
			"Runs once per ledger",
			"Rounds totals to the nearest whole unit",
			"After the listing",
		},
		WantListingAnnotations: count(1),
	}
}

// asideNote is an unfilled, inset NOTE run. The label becomes an aside title
// and the note body stays inside the note aside instead of being glued to it.
func asideNote() Case {
	pdf := testpdf.Build(1, testpdf.WithPages([]testpdf.Line{
		line("A synthetic prose line runs across the top of the page column.", 12, 72, 740),
		line("Another synthetic prose line keeps the body size stable at twelve points.", 12, 72, 726),
		line("More ordinary prose sits above the note and sets the page column.", 12, 72, 712),
		line("NOTE Keep the spare key with the building supervisor.", 12, 96, 330),
		line("The office closes at six on weekdays.", 12, 96, 316),
		line("A closing prose line below the note returns to the main body column.", 12, 72, 285),
	}))

	return Case{
		Name: "aside-note",
		PDF:  pdf,
		WantText: "A synthetic prose line runs across the top of the page column. " +
			"Another synthetic prose line keeps the body size stable at twelve points. " +
			"More ordinary prose sits above the note and sets the page column. " +
			"NOTE Keep the spare key with the building supervisor. " +
			"The office closes at six on weekdays. " +
			"A closing prose line below the note returns to the main body column.",
		WantOrder: []string{
			"A synthetic prose line",
			"NOTE",
			"Keep the spare key",
			"The office closes at six",
			"A closing prose line below",
		},
		WantAsides: count(1),
	}
}

// inlineMath has a Symbol-font word and a lowered digit attached to the end of
// a prose line. Symbol glyphs must arrive as Unicode and the lowered run as a
// <sub>, never as private-use code points or plain body digits.
func inlineMath() Case {
	pdf := testpdf.Build(1, testpdf.WithPages([]testpdf.Line{
		line("The quiet harbor glows beneath a pale autumn moon.", 12, 72, 790),
		line("A second prose line keeps the body size steady at twelve points.", 12, 72, 776),
		{Text: "aw", Size: 12, X: 72, Y: 740, Font: "symbol"},
		line("A quiet harbor holds x", 12, 72, 700),
		line("4", 7, 188, 698),
		line("A closing prose line finishes the page here.", 12, 72, 660),
	}))

	return Case{
		Name: "inline-math",
		PDF:  pdf,
		WantText: "The quiet harbor glows beneath a pale autumn moon. " +
			"A second prose line keeps the body size steady at twelve points. " +
			"αω A quiet harbor holds x4 " +
			"A closing prose line finishes the page here.",
		WantOrder: []string{
			"pale autumn moon",
			"αω",
			"A quiet harbor holds x4",
			"A closing prose line",
		},
		WantSubscripts: count(1),
	}
}

// tocPage is a printed "Contents" page whose rows carry trailing page labels;
// one row wraps and its link annotation sits only on the continuation line.
// The rows must become linked TOC entries, not merged prose.
func tocPage() Case {
	pdf := testpdf.Build(3,
		testpdf.WithPages(
			[]testpdf.Line{
				line("Contents", 20, 72, 752),
				line("1 First chapter 1", 10, 72, 700),
				line("Second chapter with a long title that", 10, 72, 680),
				line("wraps onto this line 12", 10, 100, 666),
				line("Third entry 20", 10, 72, 646),
				line("Welcome note xvii", 10, 72, 626),
			},
			[]testpdf.Line{
				line("Body of the first chapter.", 10, 72, 700),
			},
			[]testpdf.Line{
				line("Body of the second chapter.", 10, 72, 700),
			},
		),
		testpdf.WithOutline(
			testpdf.Bookmark{Title: "Contents", Page: 1, Y: 752},
			testpdf.Bookmark{Title: "First chapter", Page: 2, Y: 700},
		),
		testpdf.WithLinks(
			testpdf.Link{Page: 1, X0: 60, Y0: 694, X1: 320, Y1: 720, TargetPage: 2, TargetY: 700},
			// Only the continuation line of the wrapped row is linked.
			testpdf.Link{Page: 1, X0: 90, Y0: 661, X1: 320, Y1: 680, TargetPage: 3, TargetY: 700},
			testpdf.Link{Page: 1, X0: 60, Y0: 640, X1: 320, Y1: 664, TargetPage: 2, TargetY: 700},
			testpdf.Link{Page: 1, X0: 60, Y0: 618, X1: 320, Y1: 644, TargetPage: 2, TargetY: 700},
		),
	)

	return Case{
		Name: "toc-page",
		PDF:  pdf,
		WantText: "Contents 1 First chapter 1 " +
			"Second chapter with a long title that wraps onto this line 12 " +
			"Third entry 20 Welcome note xvii " +
			"Body of the first chapter. Body of the second chapter.",
		WantOrder: []string{
			"Contents",
			"Second chapter with a long title that wraps onto this line 12",
			"Welcome note xvii",
			"Body of the second chapter.",
		},
		WantTOCEntries: count(4),
	}
}

// indexPage has an "Index" page with hanging-indented entries, one wrapped
// continuation and a sub-entry. The index lines must become index entries at
// their indentation depth rather than one merged prose paragraph.
func indexPage() Case {
	const size = 8
	pdf := testpdf.Build(2,
		testpdf.WithPages(
			[]testpdf.Line{
				line("Chapter one body text for the synthetic index book.", 12, 72, 760),
				line("A second line of ordinary prose keeps the page body sized.", 12, 72, 744),
			},
			[]testpdf.Line{
				line("Index", 14, 72, 780),
				line("A", 10, 72, 750),
				line("alpha entry 2", size, 72, 730),
				line("sprocket group", size, 72, 716),
				line("widget child 2", size, 81, 702),
				line("frobnitz wrapped topic", size, 81, 688),
				line("continuation part 2", size, 99, 674),
				line("delta group", size, 72, 660),
				line("and details 2", size, 81, 646),
				line("beta entry 2", size, 72, 632),
				line("gamma entry 2", size, 72, 618),
				line("epsilon entry 2", size, 72, 604),
				line("zeta entry 2", size, 72, 590),
				line("subentry 2", size, 81, 576),
			},
		),
		testpdf.WithOutline(
			testpdf.Bookmark{Title: "Chapter One", Page: 1},
			testpdf.Bookmark{Title: "Index", Page: 2},
			testpdf.Bookmark{Title: "A", Page: 2},
		),
	)

	return Case{
		Name: "index-page",
		PDF:  pdf,
		WantText: "Chapter one body text for the synthetic index book. " +
			"A second line of ordinary prose keeps the page body sized. " +
			"Index A alpha entry 2 sprocket group widget child 2 " +
			"frobnitz wrapped topic continuation part 2 delta group and details 2 " +
			"beta entry 2 gamma entry 2 epsilon entry 2 zeta entry 2 subentry 2",
		WantOrder: []string{
			"Chapter one body text",
			"Index A alpha entry",
			"frobnitz wrapped topic continuation part 2",
			"delta group and details 2",
			"subentry 2",
		},
		WantIndexEntries: count(10),
	}
}

func equationGlyphPath(x, y float64) testpdf.Path {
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

func equationFormulaPaths(x, y float64) []testpdf.Path {
	paths := make([]testpdf.Path, 0, 5)
	for i := 0; i < 5; i++ {
		paths = append(paths, equationGlyphPath(x+float64(i)*16, y))
	}
	return paths
}

// displayEquation draws a small curved formula between a lead-in ending in a
// colon and the following prose. The dark vector cluster must become an
// equation figure with alt text, not disappear or become body prose.
func displayEquation() Case {
	pdf := testpdf.Build(1,
		testpdf.WithLines(
			testpdf.Line{Text: "The update is computed as follows:", Size: 12, X: 72, Y: 710},
			testpdf.Line{Text: "where the matrices are small and easy to compute.", Size: 12, X: 72, Y: 610},
		),
		testpdf.WithPaths(1, equationFormulaPaths(285, 650)...),
	)

	return Case{
		Name: "display-equation",
		PDF:  pdf,
		WantText: "The update is computed as follows: " +
			"where the matrices are small and easy to compute.",
		WantOrder: []string{
			"The update is computed as follows:",
			"where the matrices are small and easy to compute.",
		},
		WantFigures:   figureCount(1),
		WantEquations: count(1),
	}
}

func bodyForPage(n int) string {
	return "Body of page " + strconv.Itoa(n) + "."
}

func footerForPage(n int) string {
	return strconv.Itoa(n)
}
