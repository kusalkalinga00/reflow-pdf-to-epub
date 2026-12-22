package corpus

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/convert"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/ocr"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/score"
)

// Thresholds a case must meet to pass. They are deliberately strict: the
// corpus exists to catch regressions, and a loose threshold catches nothing.
const (
	MinCharRecall    = 0.99
	MaxWordErrorRate = 0.02
)

// Case is one PDF and what reading it should produce.
type Case struct {
	Name string
	PDF  []byte

	// WantText is the text a reader should see, with paragraphs separated by a
	// single space.
	WantText string
	// WantOrder are substrings that must appear in this order. It is how
	// reading order is checked without pinning exact wording.
	WantOrder []string
	// WantChapters are the chapter titles the EPUB should have, in order.
	WantChapters []string
	// WantError is the error the pipeline must return, for cases that are
	// expected to fail (a scan with no text layer, for example).
	WantError error
	// NoExpectation marks a diagnostic case with no ground truth: the
	// conversion still runs, but only "did it produce a book" is checked.
	NoExpectation bool
	// Reference marks expected text that came from another extractor rather
	// than from the document's source.
	Reference bool

	// MinCharRecall and MaxWordErrorRate override the defaults. Zero means
	// "use the package threshold", which suits prose. A form or résumé with
	// no canonical word order across its columns states its own tolerance in
	// name.expect.json.
	MinCharRecall    float64
	MaxWordErrorRate float64

	// MaxFigures caps the number of <figure> elements in the EPUB's chapters.
	// Nil disables the cap; a pointer keeps an explicit 0 distinct from absent.
	MaxFigures *int
	// WantFigures requires an exact <figure> count when non-nil. The cover
	// image is not a <figure>, so a cover-only book counts zero.
	WantFigures *int
	// WantCover requires the package document to declare a cover image.
	WantCover bool

	// The remaining structural expectations are optional in the same way as
	// WantFigures: nil means "unchecked", and an explicit zero is a real
	// expectation. Built-in cases default them to zero so a stage cannot
	// switch itself on accidentally in a book without that feature.
	//
	// WantListingAnnotations requires an exact count of
	// <aside class="listing-annotations"> blocks in chapter XHTML.
	WantListingAnnotations *int
	// WantAsides requires an exact count of content asides (note, exercise,
	// sidebar and summary classes, not footnotes or listing annotations).
	WantAsides *int
	// WantEquations requires an exact count of <figure class="equation">
	// blocks.
	WantEquations *int
	// WantTOCEntries requires an exact count of printed contents entries
	// (<li class="toc-depth-N">).
	WantTOCEntries *int
	// WantIndexEntries requires an exact count of printed index entries
	// (<li class="index-depth-N">).
	WantIndexEntries *int
	// WantSubscripts requires an exact count of <sub> elements.
	WantSubscripts *int
	// WantListItems requires an exact count of top-level (depth 0) bulleted
	// list items (<li> directly inside <ul class="bullets">).
	WantListItems *int
	// WantNestedListItems requires an exact count of nested (depth 1 or
	// deeper) bulleted list items.
	WantNestedListItems *int
}

// Result is the outcome of running one case.
type Result struct {
	Name string `json:"name"`

	CharRecall    float64  `json:"charRecall"`
	WordErrorRate float64  `json:"wordErrorRate"`
	OrderOK       bool     `json:"orderOK"`
	ChapterTitles []string `json:"chapters"`

	// Text is the reading text the pipeline produced, kept for diagnosing a
	// failure.
	Text string `json:"text,omitempty"`
	// ExpectedError marks a case that is supposed to fail, such as a scan with
	// no text layer. Metrics are not meaningful for those.
	ExpectedError bool `json:"expectedError,omitempty"`
	// NoExpectation is set for diagnostic cases without expected text.
	NoExpectation bool `json:"noExpectation,omitempty"`
	// Reference is set when the expected text came from another extractor.
	Reference bool `json:"reference,omitempty"`
	Pages     int  `json:"pages,omitempty"`
	// Figures is the number of <figure> elements in the chapter XHTML.
	Figures int `json:"figures"`

	// Quality is the conversion's measured verdict: score, tier and issues.
	Quality score.Report `json:"quality"`

	Pass    bool   `json:"pass"`
	Failure string `json:"failure,omitempty"`
	Err     string `json:"error,omitempty"`

	// Duration is how long the case took. JSON carries it as whole
	// milliseconds under durationMs; MarshalJSON does the conversion.
	Duration time.Duration `json:"-"`
}

// MarshalJSON writes durationMs as integer milliseconds. time.Duration's own
// encoding is nanoseconds, which made a two-second conversion read as
// 2000000000 in every report.
func (r Result) MarshalJSON() ([]byte, error) {
	type alias Result
	return json.Marshal(struct {
		alias
		DurationMs int64 `json:"durationMs"`
	}{
		alias:      alias(r),
		DurationMs: r.Duration.Milliseconds(),
	})
}

// UnmarshalJSON reads durationMs back as a Duration so a report can be loaded
// and compared without knowing the wire unit.
func (r *Result) UnmarshalJSON(data []byte) error {
	type alias Result
	wire := struct {
		*alias
		DurationMs int64 `json:"durationMs"`
	}{alias: (*alias)(r)}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	r.Duration = time.Duration(wire.DurationMs) * time.Millisecond
	return nil
}

// Run converts every case and scores it. One PDFium pool is shared for the
// whole run.
func Run(cases []Case) []Result {
	var recognizer ocr.Recognizer
	if t, err := ocr.NewTesseract(); err == nil {
		recognizer = t
	}

	converter, err := convert.New(convert.Options{OCR: recognizer})
	if err != nil {
		results := make([]Result, len(cases))
		for i, c := range cases {
			results[i] = Result{Name: c.Name, Failure: fmt.Sprintf("start converter: %v", err)}
		}
		return results
	}
	defer converter.Close()

	results := make([]Result, 0, len(cases))
	for _, c := range cases {
		results = append(results, runCase(converter, c))
	}
	return results
}

func runCase(converter *convert.Converter, c Case) (res Result) {
	start := time.Now()
	defer func() { res.Duration = time.Since(start) }()
	res.Name = c.Name

	out, err := converter.Run(context.Background(), bytes.NewReader(c.PDF), int64(len(c.PDF)), convert.DocOptions{Name: c.Name + ".pdf"})
	text, chapters := out.Text, out.Chapters
	res.Text = text
	res.ChapterTitles = chapters
	res.Pages = out.Pages
	res.Quality = out.Quality

	if c.WantError != nil {
		res.ExpectedError = true
		switch {
		case err == nil:
			res.Failure = fmt.Sprintf("expected %v, got no error", c.WantError)
		case !errors.Is(err, c.WantError):
			res.Failure = fmt.Sprintf("expected %v, got %v", c.WantError, err)
		default:
			res.Pass = true
		}
		return res
	}

	if err != nil {
		res.Err = err.Error()
		res.Failure = err.Error()
		return res
	}

	epub, err := inspectEPUB(out.EPUB)
	if err != nil {
		res.Err = err.Error()
		res.Failure = err.Error()
		return res
	}
	res.Figures = epub.Figures

	if c.NoExpectation {
		res.NoExpectation = true
		problems := structuralProblems(c, epub)
		if len(text) == 0 {
			problems = append([]string{"no text was recovered"}, problems...)
		}
		res.Pass = len(problems) == 0
		res.Failure = strings.Join(problems, "; ")
		return res
	}

	res.Reference = c.Reference
	res.CharRecall = CharRecall(c.WantText, text)
	res.WordErrorRate = WordErrorRate(c.WantText, text)
	res.OrderOK = InOrder(text, c.WantOrder)

	// Another extractor's output is a measurement, not a specification: it
	// keeps the page furniture we remove, so the thresholds do not apply.
	// Structural expectations still do.
	if c.Reference {
		problems := structuralProblems(c, epub)
		res.Pass = len(problems) == 0
		res.Failure = strings.Join(problems, "; ")
		return res
	}

	minRecall, maxWER := MinCharRecall, MaxWordErrorRate
	if c.MinCharRecall > 0 {
		minRecall = c.MinCharRecall
	}
	if c.MaxWordErrorRate > 0 {
		maxWER = c.MaxWordErrorRate
	}

	var problems []string
	if res.CharRecall < minRecall {
		problems = append(problems, fmt.Sprintf("character recall %.1f%% is below %.0f%%", res.CharRecall*100, minRecall*100))
	}
	if res.WordErrorRate > maxWER {
		problems = append(problems, fmt.Sprintf("word error rate %.1f%% is above %.0f%%", res.WordErrorRate*100, maxWER*100))
	}
	if !res.OrderOK {
		problems = append(problems, "text is not in reading order")
	}
	if len(c.WantChapters) > 0 && !equalStrings(res.ChapterTitles, c.WantChapters) {
		problems = append(problems, fmt.Sprintf("chapters = %v, want %v", res.ChapterTitles, c.WantChapters))
	}
	problems = append(problems, structuralProblems(c, epub)...)

	if len(problems) > 0 {
		problems = append(problems, fmt.Sprintf("text = %q", excerpt(text, 200)))
	}
	res.Pass = len(problems) == 0
	res.Failure = strings.Join(problems, "; ")
	return res
}

// structuralProblems checks the expectations that depend only on the EPUB's
// structure, not on its text. Every non-error path runs them, including
// diagnostic and reference cases.
func structuralProblems(c Case, epub epubLayout) []string {
	var problems []string
	if c.WantFigures != nil && epub.Figures != *c.WantFigures {
		problems = append(problems, fmt.Sprintf("figures = %d, want %d", epub.Figures, *c.WantFigures))
	}
	if c.MaxFigures != nil && epub.Figures > *c.MaxFigures {
		problems = append(problems, fmt.Sprintf("figures = %d, want <= %d", epub.Figures, *c.MaxFigures))
	}
	if c.WantCover && !epub.Cover {
		problems = append(problems, "cover-image missing from package.opf")
	}
	if c.WantListingAnnotations != nil && epub.ListingAnnotations != *c.WantListingAnnotations {
		problems = append(problems, fmt.Sprintf("listing annotations = %d, want %d", epub.ListingAnnotations, *c.WantListingAnnotations))
	}
	if c.WantAsides != nil && epub.Asides != *c.WantAsides {
		problems = append(problems, fmt.Sprintf("asides = %d, want %d", epub.Asides, *c.WantAsides))
	}
	if c.WantEquations != nil && epub.Equations != *c.WantEquations {
		problems = append(problems, fmt.Sprintf("equations = %d, want %d", epub.Equations, *c.WantEquations))
	}
	if c.WantTOCEntries != nil && epub.TOCEntries != *c.WantTOCEntries {
		problems = append(problems, fmt.Sprintf("toc entries = %d, want %d", epub.TOCEntries, *c.WantTOCEntries))
	}
	if c.WantIndexEntries != nil && epub.IndexEntries != *c.WantIndexEntries {
		problems = append(problems, fmt.Sprintf("index entries = %d, want %d", epub.IndexEntries, *c.WantIndexEntries))
	}
	if c.WantSubscripts != nil && epub.Subscripts != *c.WantSubscripts {
		problems = append(problems, fmt.Sprintf("subscripts = %d, want %d", epub.Subscripts, *c.WantSubscripts))
	}
	if c.WantListItems != nil && epub.ListItems != *c.WantListItems {
		problems = append(problems, fmt.Sprintf("list items = %d, want %d", epub.ListItems, *c.WantListItems))
	}
	if c.WantNestedListItems != nil && epub.NestedListItems != *c.WantNestedListItems {
		problems = append(problems, fmt.Sprintf("nested list items = %d, want %d", epub.NestedListItems, *c.WantNestedListItems))
	}
	return problems
}

// epubLayout is what the corpus checks about the produced archive beyond its
// extracted text.
type epubLayout struct {
	Figures            int
	Cover              bool
	ListingAnnotations int
	Asides             int
	Equations          int
	TOCEntries         int
	IndexEntries       int
	Subscripts         int
	ListItems          int
	NestedListItems    int
}

// inspectEPUB counts the structural markers in the chapter XHTML and reports
// whether the package document declares a cover image. Counting the emitted
// EPUB, not a document signal, ties the expectation to what a reader opens;
// the cover becomes an OPF manifest item, not a <figure>.
func inspectEPUB(epub []byte) (epubLayout, error) {
	zr, err := zip.NewReader(bytes.NewReader(epub), int64(len(epub)))
	if err != nil {
		return epubLayout{}, fmt.Errorf("open epub: %w", err)
	}

	var out epubLayout
	for _, f := range zr.File {
		chapter := strings.HasPrefix(f.Name, "OEBPS/text/") && strings.HasSuffix(f.Name, ".xhtml")
		opf := strings.HasSuffix(f.Name, ".opf")
		if !chapter && !opf {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return epubLayout{}, err
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return epubLayout{}, err
		}
		text := string(data)
		if opf {
			if strings.Contains(text, `properties="cover-image"`) {
				out.Cover = true
			}
			continue
		}
		out.Figures += strings.Count(text, "<figure")
		out.ListingAnnotations += strings.Count(text, `<aside class="listing-annotations">`)
		for _, kind := range []string{"note", "exercise", "sidebar", "summary"} {
			out.Asides += strings.Count(text, `<aside class="`+kind+`">`)
		}
		out.Equations += strings.Count(text, `<figure class="equation">`)
		out.TOCEntries += strings.Count(text, `<li class="toc-depth-`)
		out.IndexEntries += strings.Count(text, `<li class="index-depth-`)
		out.Subscripts += strings.Count(text, "<sub>")
		items, nested := countBulletListItems(text)
		out.ListItems += items
		out.NestedListItems += nested
	}
	return out, nil
}

// bulletListTokenPattern tokenizes the tags that matter for counting bulleted
// list items. Only block tags generated by the renderer appear in chapter
// XHTML, so tracking <ul> depth is enough to tell a top-level item from a
// nested one.
var bulletListTokenPattern = regexp.MustCompile(`<(/?)([a-z0-9]+)\b([^>]*)>`)

// countBulletListItems counts top-level and nested <li> elements inside
// <ul class="bullets"> blocks. Other lists (printed contents and indexes) are
// ignored: their <li> elements carry depth classes and are counted separately.
func countBulletListItems(text string) (items, nested int) {
	bulletDepth := 0
	for _, m := range bulletListTokenPattern.FindAllStringSubmatch(text, -1) {
		closing, tag, attrs := m[1] == "/", m[2], m[3]
		switch tag {
		case "ul":
			if closing {
				if bulletDepth > 0 {
					bulletDepth--
				}
			} else if strings.Contains(attrs, `class="bullets"`) {
				bulletDepth++
			}
		case "li":
			if closing || bulletDepth == 0 {
				continue
			}
			if bulletDepth == 1 {
				items++
			} else {
				nested++
			}
		}
	}
	return items, nested
}

func excerpt(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n]) + "..."
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
