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
	return []Case{
		singleColumn(),
		twoColumns(),
		headingChapters(),
		runningHeads(),
		spacedHeading(),
		codeListing(),
		hyphenatedBreak(),
		scanned(),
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
