package corpus_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/jpeg"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/convert"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/corpus"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/score"
)

// TestSyntheticCorpusPasses is the regression gate. Every case in the built-in
// corpus must convert at or above the thresholds; a change that lowers quality
// fails here rather than in someone's reader.
func TestSyntheticCorpusPasses(t *testing.T) {
	cases := corpus.Synthetic()
	results := corpus.Run(cases)
	if len(results) != len(cases) {
		t.Fatalf("got %d results, want %d", len(results), len(cases))
	}

	for _, r := range results {
		if !r.Pass {
			t.Errorf("%s failed: %s", r.Name, r.Failure)
		}
	}
}

func TestSyntheticM3CasesEmitTheirStructure(t *testing.T) {
	tests := []struct {
		name string
		want string
	}{
		{"listing-annotations", `<aside class="listing-annotations">`},
		{"aside-note", `<aside class="note">`},
		{"inline-math", "x<sub>4</sub>"},
		{"toc-page", `<li class="toc-depth-0">`},
		{"index-page", `<li class="index-depth-0">`},
		{"display-equation", `<figure class="equation">`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := syntheticCase(t, tt.name)
			result := convertCase(t, c)
			chapter := chapterXHTML(t, result.EPUB)
			if !strings.Contains(chapter, tt.want) {
				t.Errorf("chapter missing %q:\n%s", tt.want, chapter)
			}
		})
	}
}

func TestM3StructuralExpectationsAreOptionalAndEnforced(t *testing.T) {
	zero := 0
	tests := []struct {
		name        string
		caseName    string
		mutate      func(*corpus.Case)
		reference   bool
		noExpect    bool
		wantFailure string
	}{
		{
			name:        "listing annotations",
			caseName:    "listing-annotations",
			mutate:      func(c *corpus.Case) { c.WantListingAnnotations = &zero },
			wantFailure: "listing annotations = 1, want 0",
		},
		{
			name:        "asides on a reference case",
			caseName:    "aside-note",
			mutate:      func(c *corpus.Case) { c.WantAsides = &zero },
			reference:   true,
			wantFailure: "asides = 1, want 0",
		},
		{
			name:        "subscripts",
			caseName:    "inline-math",
			mutate:      func(c *corpus.Case) { c.WantSubscripts = &zero },
			wantFailure: "subscripts = 1, want 0",
		},
		{
			name:        "toc entries",
			caseName:    "toc-page",
			mutate:      func(c *corpus.Case) { c.WantTOCEntries = &zero },
			wantFailure: "toc entries = 4, want 0",
		},
		{
			name:        "index entries on a no-expectation case",
			caseName:    "index-page",
			mutate:      func(c *corpus.Case) { c.WantIndexEntries = &zero },
			noExpect:    true,
			wantFailure: "index entries = 10, want 0",
		},
		{
			name:        "equations",
			caseName:    "display-equation",
			mutate:      func(c *corpus.Case) { c.WantEquations = &zero },
			wantFailure: "equations = 1, want 0",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := syntheticCase(t, tt.caseName)
			c.Name = "structural"
			c.Reference = tt.reference
			c.NoExpectation = tt.noExpect
			tt.mutate(&c)
			r := corpus.Run([]corpus.Case{c})[0]
			if r.Pass {
				t.Fatalf("case passed despite structural expectation; failure=%q", r.Failure)
			}
			if !strings.Contains(r.Failure, tt.wantFailure) {
				t.Errorf("failure = %q, want it to contain %q", r.Failure, tt.wantFailure)
			}
		})
	}

	// A nil pointer means unchecked, which is the default for loaded books.
	for _, name := range []string{
		"listing-annotations", "aside-note", "inline-math",
		"toc-page", "index-page", "display-equation",
	} {
		t.Run("unchecked/"+name, func(t *testing.T) {
			c := syntheticCase(t, name)
			c.Name = "unchecked"
			c.WantFigures = nil
			c.WantListingAnnotations = nil
			c.WantAsides = nil
			c.WantEquations = nil
			c.WantTOCEntries = nil
			c.WantIndexEntries = nil
			c.WantSubscripts = nil
			if r := corpus.Run([]corpus.Case{c})[0]; !r.Pass {
				t.Errorf("nil expectations rejected the case: %s", r.Failure)
			}
		})
	}
}

func TestSyntheticM4CasesEmitTheirStructure(t *testing.T) {
	tests := []struct {
		name string
		want []string
	}{
		{
			name: "boxed-list-wrapped",
			want: []string{
				"<aside class=\"summary\">\n" +
					"<p class=\"aside-title\">This chapter covers</p>\n" +
					"<ul class=\"bullets\">\n" +
					"<li>First invented item that wraps onto a second invented line.</li>\n" +
					"<li>Second invented item that wraps onto its own continuation line.</li>\n" +
					"</ul>\n" +
					"</aside>",
			},
		},
		{
			name: "body-list-nested",
			want: []string{
				"<ul class=\"bullets\">\n" +
					"<li>First invented item that wraps onto a second invented line.<ul class=\"bullets\"><li>Nested invented note one.</li></ul></li>\n" +
					"<li>Second invented item.<ul class=\"bullets\"><li>Nested invented note two.</li></ul></li>\n" +
					"</ul>",
				"<p>A closing prose line below the list returns to the main body column.</p>",
			},
		},
		{
			name: "boxed-diagram-columns",
			want: []string{
				"<pre><code>Moon one\nMoon two</code></pre>",
				"<pre><code>Star one\nStar two</code></pre>",
				"<pre><code>Cloud one\nCloud two</code></pre>",
				"<pre><code>River one\nRiver two</code></pre>",
				"<pre><code>Stone one\nStone two</code></pre>",
				"<pre><code>Flame one\nFlame two</code></pre>",
			},
		},
		{
			name: "boxed-diagram-chain",
			want: []string{
				"<pre><code>Top one</code></pre>",
				"<pre><code>Top two</code></pre>",
				"<pre><code>Top three</code></pre>",
				"<pre><code>Bottom three</code></pre>",
				"<pre><code>Bottom two</code></pre>",
				"<pre><code>Bottom one</code></pre>",
			},
		},
		{
			name: "panel-listing",
			want: []string{
				"<pre><code>def listing():\n   return 1</code></pre>",
				"<ul class=\"bullets\">\n<li>Keep the panel listing in one block.</li>\n</ul>",
			},
		},
		{
			name: "prose-markers",
			want: []string{
				"<p>- A dash-led sentence in running prose stays ordinary text. It continues as ordinary prose on the following line.</p>",
				"<p>A sentence with a • glyph in the middle stays prose. Another line holds two • glyphs inside the text.</p>",
				"<ul class=\"bullets\">\n<li>A real invented item closes the page.</li>\n</ul>",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := syntheticCase(t, tt.name)
			result := convertCase(t, c)
			chapter := chapterXHTML(t, result.EPUB)
			prev := -1
			for _, want := range tt.want {
				at := strings.Index(chapter, want)
				if at < 0 {
					t.Fatalf("chapter missing %q:\n%s", want, chapter)
				}
				if at <= prev {
					t.Errorf("fragment %q is out of order:\n%s", want, chapter)
				}
				prev = at
			}
			switch tt.name {
			case "boxed-list-wrapped":
				if strings.Contains(chapter, "•") {
					t.Errorf("bullet glyph leaked into summary list markup:\n%s", chapter)
				}
			case "body-list-nested":
				if strings.Contains(chapter, "•") || strings.Contains(chapter, "<li>-") {
					t.Errorf("marker glyph leaked into body list markup:\n%s", chapter)
				}
			case "boxed-diagram-columns", "boxed-diagram-chain":
				if got := strings.Count(chapter, "<pre><code>"); got != len(tt.want) {
					t.Errorf("pre block count = %d, want %d:\n%s", got, len(tt.want), chapter)
				}
			case "panel-listing":
				if got := strings.Count(chapter, "<pre><code>"); got != 1 {
					t.Errorf("pre block count = %d, want 1 (the panel listing must stay one block):\n%s", got, chapter)
				}
			}
		})
	}
}

func TestM4ListExpectationsAreOptionalAndEnforced(t *testing.T) {
	zero := 0
	tests := []struct {
		name        string
		caseName    string
		mutate      func(*corpus.Case)
		reference   bool
		noExpect    bool
		wantFailure string
	}{
		{
			name:        "boxed list items",
			caseName:    "boxed-list-wrapped",
			mutate:      func(c *corpus.Case) { c.WantListItems = &zero },
			wantFailure: "list items = 2, want 0",
		},
		{
			name:        "nested list items on a reference case",
			caseName:    "body-list-nested",
			mutate:      func(c *corpus.Case) { c.WantNestedListItems = &zero },
			reference:   true,
			wantFailure: "nested list items = 2, want 0",
		},
		{
			name:        "body list items on a no-expectation case",
			caseName:    "body-list-nested",
			mutate:      func(c *corpus.Case) { c.WantListItems = &zero },
			noExpect:    true,
			wantFailure: "list items = 2, want 0",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := syntheticCase(t, tt.caseName)
			c.Name = "structural"
			c.Reference = tt.reference
			c.NoExpectation = tt.noExpect
			tt.mutate(&c)
			r := corpus.Run([]corpus.Case{c})[0]
			if r.Pass {
				t.Fatalf("case passed despite structural expectation; failure=%q", r.Failure)
			}
			if !strings.Contains(r.Failure, tt.wantFailure) {
				t.Errorf("failure = %q, want it to contain %q", r.Failure, tt.wantFailure)
			}
		})
	}

	for _, name := range []string{
		"boxed-list-wrapped", "body-list-nested", "panel-listing", "prose-markers",
	} {
		t.Run("unchecked/"+name, func(t *testing.T) {
			c := syntheticCase(t, name)
			c.Name = "unchecked"
			c.WantFigures = nil
			c.WantListingAnnotations = nil
			c.WantAsides = nil
			c.WantEquations = nil
			c.WantTOCEntries = nil
			c.WantIndexEntries = nil
			c.WantSubscripts = nil
			c.WantListItems = nil
			c.WantNestedListItems = nil
			if r := corpus.Run([]corpus.Case{c})[0]; !r.Pass {
				t.Errorf("nil expectations rejected the case: %s", r.Failure)
			}
		})
	}
}

func TestSyntheticCorpusCoversEachFailureMode(t *testing.T) {
	names := make(map[string]bool)
	for _, c := range corpus.Synthetic() {
		names[c.Name] = true
	}

	for _, want := range []string{
		"single-column",
		"two-columns",
		"headings",
		"running-heads",
		"spaced-heading",
		"code-listing",
		"hyphenated-break",
		"scanned",
		"vector-figure",
		"flipped-tiles",
		"vector-cover",
		"listing-annotations",
		"aside-note",
		"inline-math",
		"toc-page",
		"index-page",
		"display-equation",
		"boxed-list-wrapped",
		"body-list-nested",
		"boxed-diagram-columns",
		"boxed-diagram-chain",
		"panel-listing",
		"prose-markers",
	} {
		if !names[want] {
			t.Errorf("corpus has no %q case", want)
		}
	}
}

func TestCodeListingRendersAsOnePreformattedBlock(t *testing.T) {
	var c corpus.Case
	for _, candidate := range corpus.Synthetic() {
		if candidate.Name == "code-listing" {
			c = candidate
		}
	}
	if c.PDF == nil {
		t.Fatal("corpus has no code-listing case")
	}

	converter, err := convert.New(convert.Options{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer converter.Close()

	result, err := converter.Run(context.Background(), bytes.NewReader(c.PDF), int64(len(c.PDF)),
		convert.DocOptions{Name: c.Name + ".pdf"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	chapter := chapterXHTML(t, result.EPUB)
	const wantCode = "<pre><code>def scale(values):\n    total = 0\n    for value in values:\n        total += value\n\n    return total</code></pre>"
	if got := strings.Count(chapter, "<pre><code>"); got != 1 {
		t.Fatalf("pre count = %d, want 1:\n%s", got, chapter)
	}
	if !strings.Contains(chapter, wantCode) {
		t.Errorf("chapter is missing exact code block:\nwant: %q\ngot:\n%s", wantCode, chapter)
	}
	if strings.Count(chapter, "</code></pre>") != 1 {
		t.Errorf("closing code tag count = %d, want 1:\n%s", strings.Count(chapter, "</code></pre>"), chapter)
	}
}

func syntheticCase(t *testing.T, name string) corpus.Case {
	t.Helper()
	for _, c := range corpus.Synthetic() {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("corpus has no %q case", name)
	return corpus.Case{}
}

func convertCase(t *testing.T, c corpus.Case) convert.Result {
	t.Helper()
	converter, err := convert.New(convert.Options{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer converter.Close()
	result, err := converter.Run(context.Background(), bytes.NewReader(c.PDF), int64(len(c.PDF)),
		convert.DocOptions{Name: c.Name + ".pdf"})
	if err != nil {
		t.Fatalf("Run %s: %v", c.Name, err)
	}
	return result
}

func chapterXHTML(t *testing.T, data []byte) string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("epub is not a zip: %v", err)
	}
	var bodies []string
	for _, f := range zr.File {
		if !strings.HasPrefix(f.Name, "OEBPS/text/chapter-") || !strings.HasSuffix(f.Name, ".xhtml") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open chapter: %v", err)
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatalf("read chapter: %v", err)
		}
		bodies = append(bodies, string(b))
	}
	if len(bodies) == 0 {
		t.Fatal("no chapter XHTML found")
	}
	return strings.Join(bodies, "\n")
}

func TestExpectationSidecarIsLoaded(t *testing.T) {
	dir := t.TempDir()
	writeCaseFiles(t, dir, "book", `{"maxWordErrorRate": 0.1, "minCharRecall": 0.5, "wantOrder": ["First", "Second"], "chapters": ["One"]}`)

	cases, err := corpus.LoadDir(dir, corpus.LoadOptions{})
	if err != nil {
		t.Fatalf("LoadDir: %v", err)
	}
	if len(cases) != 1 {
		t.Fatalf("cases = %d, want 1", len(cases))
	}

	c := cases[0]
	if c.MaxWordErrorRate != 0.1 || c.MinCharRecall != 0.5 {
		t.Errorf("thresholds = %v/%v, want 0.1/0.5", c.MaxWordErrorRate, c.MinCharRecall)
	}
	if len(c.WantOrder) != 2 || c.WantOrder[0] != "First" {
		t.Errorf("WantOrder = %v", c.WantOrder)
	}
	if len(c.WantChapters) != 1 || c.WantChapters[0] != "One" {
		t.Errorf("WantChapters = %v", c.WantChapters)
	}
}

func TestSyntheticVectorFigureKeepsLabelsInAlt(t *testing.T) {
	c := syntheticCase(t, "vector-figure")
	result := convertCase(t, c)
	chapter := chapterXHTML(t, result.EPUB)

	if got := strings.Count(chapter, "<figure"); got != 1 {
		t.Fatalf("figure count = %d, want 1:\n%s", got, chapter)
	}
	if !strings.Contains(chapter, "<figcaption>Figure 1.1 Synthetic vector flow with labels</figcaption>") {
		t.Errorf("caption missing from figcaption:\n%s", chapter)
	}
	if !strings.Contains(chapter, `alt="Input Encoder Output"`) {
		t.Errorf("labels missing from figure alt:\n%s", chapter)
	}
	for _, label := range []string{"<p>Input</p>", "<p>Encoder</p>", "<p>Output</p>"} {
		if strings.Contains(chapter, label) {
			t.Errorf("label %q leaked into body prose:\n%s", label, chapter)
		}
	}
	if result.Quality.Signals.FigureRegions != 1 || result.Quality.Signals.CaptionedFigures != 1 {
		t.Errorf("signals = %d regions / %d captioned, want 1/1", result.Quality.Signals.FigureRegions, result.Quality.Signals.CaptionedFigures)
	}
}

func TestSyntheticFlippedTilesBecomeOneUprightRaster(t *testing.T) {
	c := syntheticCase(t, "flipped-tiles")
	result := convertCase(t, c)

	zr, err := zip.NewReader(bytes.NewReader(result.EPUB), int64(len(result.EPUB)))
	if err != nil {
		t.Fatalf("open epub: %v", err)
	}
	var images int
	var img image.Image
	for _, f := range zr.File {
		if !strings.HasPrefix(f.Name, "OEBPS/images/") {
			continue
		}
		images++
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open %s: %v", f.Name, err)
		}
		img, err = jpeg.Decode(rc)
		rc.Close()
		if err != nil {
			t.Fatalf("decode %s: %v", f.Name, err)
		}
	}
	if images != 1 {
		t.Fatalf("image count = %d, want one rasterised figure", images)
	}
	b := img.Bounds()
	topR, topG, topB, _ := img.At(b.Min.X+b.Dx()/2, b.Min.Y+b.Dy()/4).RGBA()
	botR, botG, botB, _ := img.At(b.Min.X+b.Dx()/2, b.Min.Y+3*b.Dy()/4).RGBA()
	if topB>>8 < 180 || topR>>8 > 90 || topG>>8 > 90 {
		t.Errorf("top pixel = (%d,%d,%d), want blue (upright raster)", topR>>8, topG>>8, topB>>8)
	}
	if botR>>8 < 180 || botG>>8 > 90 || botB>>8 > 90 {
		t.Errorf("bottom pixel = (%d,%d,%d), want red (upright raster)", botR>>8, botG>>8, botB>>8)
	}
}

func TestSyntheticVectorCoverBecomesEPUBCover(t *testing.T) {
	c := syntheticCase(t, "vector-cover")
	result := convertCase(t, c)
	chapter := chapterXHTML(t, result.EPUB)

	if strings.Contains(chapter, "VECTOR COVER") || strings.Contains(chapter, "by Test Author") {
		t.Errorf("cover text stayed in the chapter:\n%s", chapter)
	}
	if result.Quality.Signals.FigureRegions != 1 || result.Quality.Signals.CaptionedFigures != 0 {
		t.Errorf("signals = %d regions / %d captioned, want 1/0", result.Quality.Signals.FigureRegions, result.Quality.Signals.CaptionedFigures)
	}
}

func TestMalformedExpectationSidecarFails(t *testing.T) {
	dir := t.TempDir()
	writeCaseFiles(t, dir, "book", "{not json")

	if _, err := corpus.LoadDir(dir, corpus.LoadOptions{}); err == nil {
		t.Fatal("LoadDir accepted a malformed expect.json")
	}
}

func TestCaseThresholdsOverrideTheDefaults(t *testing.T) {
	base := corpus.Synthetic()[0]
	base.WantText += " Words the extractor does not produce."

	strict := base
	strict.Name = "strict"
	if results := corpus.Run([]corpus.Case{strict}); results[0].Pass {
		t.Errorf("default thresholds passed a case with WER %.1f%%", results[0].WordErrorRate*100)
	}

	lenient := base
	lenient.Name = "lenient"
	lenient.MaxWordErrorRate = 0.5
	lenient.MinCharRecall = 0.5
	if results := corpus.Run([]corpus.Case{lenient}); !results[0].Pass {
		t.Errorf("overridden thresholds still failed: %s", results[0].Failure)
	}
}

func TestExpectationMaxFiguresDistinguishesZeroFromAbsent(t *testing.T) {
	dir := t.TempDir()
	writeCaseFiles(t, dir, "capped", `{"maxFigures": 0}`)
	writeCaseFiles(t, dir, "open", `{}`)

	cases, err := corpus.LoadDir(dir, corpus.LoadOptions{})
	if err != nil {
		t.Fatalf("LoadDir: %v", err)
	}

	seen := make(map[string]corpus.Case)
	for _, c := range cases {
		seen[c.Name] = c
	}
	if capped := seen["capped"]; capped.MaxFigures == nil || *capped.MaxFigures != 0 {
		t.Errorf("capped MaxFigures = %v, want an explicit 0", capped.MaxFigures)
	}
	if open := seen["open"]; open.MaxFigures != nil {
		t.Errorf("open MaxFigures = %d, want absent (nil)", *open.MaxFigures)
	}
}

func TestMaxFiguresCapIsEnforced(t *testing.T) {
	base := corpus.Synthetic()[0]
	zero, negative := 0, -1

	atCap := base
	atCap.Name = "at-cap"
	atCap.MaxFigures = &zero
	if r := corpus.Run([]corpus.Case{atCap})[0]; !r.Pass {
		t.Errorf("a cap of 0 rejected a book with %d figures: %s", r.Figures, r.Failure)
	}

	overCap := base
	overCap.Name = "over-cap"
	overCap.MaxFigures = &negative
	r := corpus.Run([]corpus.Case{overCap})[0]
	if r.Pass {
		t.Error("a cap of -1 passed a book with a figure")
	}
	if !strings.Contains(r.Failure, "figures =") {
		t.Errorf("failure = %q, want a figure count problem", r.Failure)
	}

	withFigure := syntheticCase(t, "vector-figure")
	one, zeroFigure := 1, 0
	withFigure.MaxFigures = &zeroFigure
	withFigure.Name = "figure-over-cap"
	r = corpus.Run([]corpus.Case{withFigure})[0]
	if r.Pass || r.Figures != 1 || !strings.Contains(r.Failure, "figures = 1, want <= 0") {
		t.Errorf("cap 0 on a figure case = pass %v figures %d failure %q", r.Pass, r.Figures, r.Failure)
	}

	withFigure.MaxFigures = &one
	withFigure.Name = "figure-at-cap"
	if r = corpus.Run([]corpus.Case{withFigure})[0]; !r.Pass {
		t.Errorf("a cap of 1 rejected one figure: %s", r.Failure)
	}
}

func TestRunFillsQualityFromConversion(t *testing.T) {
	results := corpus.Run([]corpus.Case{corpus.Synthetic()[0]})
	if len(results) != 1 {
		t.Fatalf("results = %d, want 1", len(results))
	}
	r := results[0]
	if r.Quality.Tier == "" || r.Quality.Score <= 0 {
		t.Errorf("quality = %+v, want a measured verdict", r.Quality)
	}
	if r.Quality.Signals.Pages != r.Pages {
		t.Errorf("quality pages = %d, result pages = %d", r.Quality.Signals.Pages, r.Pages)
	}
}

func TestResultDurationSerialisesAsMilliseconds(t *testing.T) {
	r := corpus.Result{
		Name:     "book",
		Pass:     true,
		Quality:  score.Report{Score: 98, Tier: score.TierStructured},
		Duration: 1500 * time.Millisecond,
	}

	data, err := json.Marshal(r)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("Unmarshal raw: %v", err)
	}
	if got := string(raw["durationMs"]); got != "1500" {
		t.Errorf("durationMs = %s, want 1500 (milliseconds)", got)
	}
	if !json.Valid(raw["quality"]) {
		t.Errorf("quality is missing or invalid: %s", raw["quality"])
	}

	var round corpus.Result
	if err := json.Unmarshal(data, &round); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if round.Duration != 1500*time.Millisecond {
		t.Errorf("round-trip duration = %v, want 1.5s", round.Duration)
	}
	if round.Quality.Score != 98 || round.Quality.Tier != score.TierStructured {
		t.Errorf("round-trip quality = %+v", round.Quality)
	}
}

func writeCaseFiles(t *testing.T, dir, name, expect string) {
	t.Helper()
	write := func(file, data string) {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(data), 0o600); err != nil {
			t.Fatalf("write %s: %v", file, err)
		}
	}
	write(name+".pdf", "%PDF-1.4")
	write(name+".txt", "Some expected text.")
	if expect != "" {
		write(name+".expect.json", expect)
	}
}

func TestStructuralExpectationsApplyToReferenceAndNoExpectationCases(t *testing.T) {
	tests := []struct {
		name        string
		reference   bool
		noExpect    bool
		mutate      func(*corpus.Case)
		wantFailure string
	}{
		{
			name:      "reference case exceeds max figures",
			reference: true,
			mutate: func(c *corpus.Case) {
				limit := 0
				c.MaxFigures = &limit
			},
			wantFailure: "figures = 1, want <= 0",
		},
		{
			name:     "no-expectation case misses want figures",
			noExpect: true,
			mutate: func(c *corpus.Case) {
				want := 2
				c.WantFigures = &want
			},
			wantFailure: "figures = 1, want 2",
		},
		{
			name:      "reference case misses cover",
			reference: true,
			mutate: func(c *corpus.Case) {
				c.WantCover = true
			},
			wantFailure: "cover-image missing from package.opf",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := syntheticCase(t, "vector-figure")
			c.Name = "structural"
			c.Reference = tt.reference
			c.NoExpectation = tt.noExpect
			tt.mutate(&c)
			r := corpus.Run([]corpus.Case{c})[0]
			if r.Pass {
				t.Fatalf("case passed despite structural expectation; failure=%q", r.Failure)
			}
			if !strings.Contains(r.Failure, tt.wantFailure) {
				t.Errorf("failure = %q, want it to contain %q", r.Failure, tt.wantFailure)
			}
		})
	}
}
