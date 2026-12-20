package corpus

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

	if c.NoExpectation {
		res.NoExpectation = true
		res.Pass = len(text) > 0
		if !res.Pass {
			res.Failure = "no text was recovered"
		}
		return res
	}

	res.Reference = c.Reference
	res.CharRecall = CharRecall(c.WantText, text)
	res.WordErrorRate = WordErrorRate(c.WantText, text)
	res.OrderOK = InOrder(text, c.WantOrder)

	// Another extractor's output is a measurement, not a specification: it
	// keeps the page furniture we remove, so the thresholds do not apply.
	if c.Reference {
		res.Pass = true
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

	if len(problems) > 0 {
		problems = append(problems, fmt.Sprintf("text = %q", excerpt(text, 200)))
	}
	res.Pass = len(problems) == 0
	res.Failure = strings.Join(problems, "; ")
	return res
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
