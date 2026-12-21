// Package golden measures one real book's conversion so that changes to the
// pipeline can be compared against a fixed set of structural counts.
//
// The book itself is private and never committed. Set REFLOW_GOLDEN_LLM to an
// absolute PDF path to run the measurement; without it the test skips.
package golden_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"html"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/convert"
)

// Metrics is the JSON report the golden test writes.
type Metrics struct {
	Score            int    `json:"score"`
	Tier             string `json:"tier"`
	Pages            int    `json:"pages"`
	Chapters         int    `json:"chapters"`
	Pre              int    `json:"pre"`
	Figures          int    `json:"figures"`
	FigCaptions      int    `json:"figcaptions"`
	FigCaptionsFig   int    `json:"figcaptionsFigure"`
	Cover            bool   `json:"cover"`
	EPUBBytes        int    `json:"epubBytes"`
	MaxImageBytes    int64  `json:"maxImageBytes"`
	Images           int    `json:"images"`
	H1               int    `json:"h1"`
	H2               int    `json:"h2"`
	H3               int    `json:"h3"`
	H4Plus           int    `json:"h4plus"`
	NotePara         int    `json:"notePara"`
	SplitExamples    int    `json:"splitExamples"`
	SpaceBeforePunct int    `json:"spaceBeforePunct"`
	X02              int    `json:"x02"`
	DurationMs       int64  `json:"durationMs"`

	// leakedBodyLabels holds figure text that reached a body paragraph. It is
	// an assertion target, not part of the measured JSON report.
	leakedBodyLabels []string
}

// Baseline for llm.pdf (Manning, "Build a Large Language Model", 370 pages),
// measured at 358d51c:
//
//	{"score":94,"tier":"T1","pages":370,"chapters":21,"pre":989,
//	 "figures":159,"figcaptions":148,"figcaptionsFigure":148,"cover":true,
//	 "epubBytes":12378651,"maxImageBytes":310811,"images":160,"h1":23,
//	 "h2":120,"h3":47,"h4plus":0,"notePara":0,"splitExamples":0,
//	 "spaceBeforePunct":0,"x02":0}
//
// Thresholds allow a small drop in the structural counts while locking in the
// milestone's gains (no split examples, no leftover control hyphens).
const (
	goldenChapters = 21
	goldenPages    = 370
	// 989 rather than the 1161 of ef2d1f6: diagram labels that were once
	// code blocks now live in figure alt text instead of the reading flow.
	goldenPre              = 989
	goldenH2               = 120
	goldenH3               = 49
	goldenScore            = 94
	goldenTier             = "T1"
	goldenSpaceBeforePunct = 16
	goldenMinFigures       = 150
	goldenMinFigCaptions   = 145
	goldenMaxEPUBBytes     = 15_000_000
	goldenMaxImageBytes    = 500_000
)

// figureLabelParagraphs are labels drawn inside a diagram that must stay in
// the figure's alt text instead of reaching the reader as body prose.
var figureLabelParagraphs = map[string]bool{
	"1) Data":      true,
	"STAGE 1":      true,
	"User input":   true,
	"Model output": true,
}

var splitExamplePhrases = []string{
	"spe cial",
	"fol lowing",
	"com mon",
	"excel lent",
	"architec tures",
	"embed dings",
	"atten tion",
	"under stand",
	"coher ent",
	"genera tions",
}

var paragraphPattern = regexp.MustCompile(`(?s)<p(?:\s[^>]*)?>(.*?)</p>`)
var figcaptionPattern = regexp.MustCompile(`(?s)<figcaption(?:\s[^>]*)?>(.*?)</figcaption>`)
var tagPattern = regexp.MustCompile(`<[^>]*>`)

func TestGoldenLLM(t *testing.T) {
	path := os.Getenv("REFLOW_GOLDEN_LLM")
	if path == "" {
		t.Skip("REFLOW_GOLDEN_LLM is not set")
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}

	start := time.Now()
	result, err := convert.Convert(
		context.Background(),
		bytes.NewReader(data),
		int64(len(data)),
		convert.Options{},
		convert.DocOptions{Name: filepath.Base(path)},
	)
	if err != nil {
		t.Fatalf("convert %s: %v", path, err)
	}
	elapsed := time.Since(start)

	m, err := measure(result.EPUB)
	if err != nil {
		t.Fatalf("measure %s: %v", path, err)
	}
	m.Score = result.Quality.Score
	m.Tier = string(result.Quality.Tier)
	m.Pages = result.Pages
	m.Chapters = len(result.Chapters)
	m.DurationMs = elapsed.Milliseconds()

	out, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("marshal metrics: %v", err)
	}
	t.Logf("%s", out)

	if outPath := os.Getenv("REFLOW_GOLDEN_OUT"); outPath != "" {
		if err := os.WriteFile(outPath, append(out, '\n'), 0o600); err != nil {
			t.Fatalf("write %s: %v", outPath, err)
		}
	}

	// Without the experimental PDFium bindings, extraction falls back to ink
	// geometry and cannot see monospace fonts, so no code blocks are found.
	// Fail loudly rather than reporting a misleading regression.
	if m.Pre == 0 {
		t.Fatalf("no <pre> blocks were emitted: build with GOFLAGS=-tags=pdfium_experimental so PDFium exposes font metrics")
	}

	if m.Pages != goldenPages {
		t.Errorf("pages = %d, want %d", m.Pages, goldenPages)
	}
	if m.Chapters != goldenChapters {
		t.Errorf("chapters = %d, want %d", m.Chapters, goldenChapters)
	}
	if m.SplitExamples != 0 {
		t.Errorf("splitExamples = %d, want 0", m.SplitExamples)
	}
	if m.X02 != 0 {
		t.Errorf("x02 = %d, want 0", m.X02)
	}
	if float64(m.Pre) < 0.9*float64(goldenPre) {
		t.Errorf("pre = %d, want >= %.1f (90%% of %d)", m.Pre, 0.9*float64(goldenPre), goldenPre)
	}
	if float64(m.H2) < 0.9*float64(goldenH2) {
		t.Errorf("h2 = %d, want >= %.1f (90%% of %d)", m.H2, 0.9*float64(goldenH2), goldenH2)
	}
	if float64(m.H3) < 0.9*float64(goldenH3) {
		t.Errorf("h3 = %d, want >= %.1f (90%% of %d)", m.H3, 0.9*float64(goldenH3), goldenH3)
	}
	if m.Score < goldenScore-2 {
		t.Errorf("score = %d, want >= %d", m.Score, goldenScore-2)
	}
	if m.Tier != goldenTier {
		t.Errorf("tier = %q, want %q", m.Tier, goldenTier)
	}
	maxSpaceBeforePunct := math.Max(1.1*float64(goldenSpaceBeforePunct), float64(goldenSpaceBeforePunct+5))
	if float64(m.SpaceBeforePunct) > maxSpaceBeforePunct {
		t.Errorf("spaceBeforePunct = %d, want <= %.0f", m.SpaceBeforePunct, maxSpaceBeforePunct)
	}
	if m.Figures < goldenMinFigures {
		t.Errorf("figures = %d, want >= %d", m.Figures, goldenMinFigures)
	}
	if m.FigCaptions < goldenMinFigCaptions {
		t.Errorf("figcaptions = %d, want >= %d", m.FigCaptions, goldenMinFigCaptions)
	}
	if m.FigCaptionsFig != m.FigCaptions {
		t.Errorf("figcaptions starting Figure = %d, want all %d figcaptions", m.FigCaptionsFig, m.FigCaptions)
	}
	if !m.Cover {
		t.Error("cover = false, want a cover-image item in the OPF")
	}
	if m.EPUBBytes > goldenMaxEPUBBytes {
		t.Errorf("epubBytes = %d, want <= %d", m.EPUBBytes, goldenMaxEPUBBytes)
	}
	if m.MaxImageBytes > goldenMaxImageBytes {
		t.Errorf("maxImageBytes = %d, want <= %d", m.MaxImageBytes, goldenMaxImageBytes)
	}
	if len(m.leakedBodyLabels) > 0 {
		t.Errorf("body <p> leaked figure labels as prose: %q", m.leakedBodyLabels)
	}
}

// measure reads the EPUB archive from memory and counts the structural markers
// a reader notices, before any score interpretation is applied.
func measure(epub []byte) (Metrics, error) {
	zr, err := zip.NewReader(bytes.NewReader(epub), int64(len(epub)))
	if err != nil {
		return Metrics{}, err
	}

	var m Metrics
	m.EPUBBytes = len(epub)
	for _, f := range zr.File {
		name := f.Name

		if strings.HasPrefix(name, "OEBPS/images/") || isImageFile(name) {
			if !strings.HasSuffix(name, "/") {
				m.Images++
				if size := int64(f.UncompressedSize64); size > m.MaxImageBytes {
					m.MaxImageBytes = size
				}
			}
			continue
		}
		if !isTextEntry(name) {
			continue
		}

		content, err := readZipFile(f)
		if err != nil {
			return Metrics{}, err
		}
		text := string(content)
		m.X02 += strings.Count(text, "\u0002")

		if strings.HasSuffix(name, ".opf") && strings.Contains(text, `properties="cover-image"`) {
			m.Cover = true
		}
		if !isChapterFile(name) {
			continue
		}

		m.Pre += strings.Count(text, "<pre")
		m.Figures += strings.Count(text, "<figure")
		for _, match := range figcaptionPattern.FindAllStringSubmatch(text, -1) {
			caption := plainText(match[1])
			m.FigCaptions++
			if strings.HasPrefix(caption, "Figure") {
				m.FigCaptionsFig++
			}
		}
		for _, match := range paragraphPattern.FindAllStringSubmatch(text, -1) {
			if label := plainText(match[1]); figureLabelParagraphs[label] {
				m.leakedBodyLabels = append(m.leakedBodyLabels, label)
			}
		}
		m.H1 += strings.Count(text, "<h1")
		m.H2 += strings.Count(text, "<h2")
		m.H3 += strings.Count(text, "<h3")
		m.H4Plus += strings.Count(text, "<h4") + strings.Count(text, "<h5") + strings.Count(text, "<h6")
		m.NotePara += strings.Count(text, "<p>NOTE</p>")

		for _, phrase := range splitExamplePhrases {
			m.SplitExamples += strings.Count(text, phrase)
		}
		m.SpaceBeforePunct += countSpacedPunctuation(text)
	}

	return m, nil
}

// plainText reduces an XHTML fragment to the text a reader sees, so caption
// and paragraph checks do not depend on inline markup or entities.
func plainText(fragment string) string {
	return strings.TrimSpace(html.UnescapeString(tagPattern.ReplaceAllString(fragment, "")))
}

func readZipFile(f *zip.File) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

func isChapterFile(name string) bool {
	return strings.HasPrefix(name, "OEBPS/text/") && strings.HasSuffix(name, ".xhtml")
}

func isTextEntry(name string) bool {
	for _, ext := range []string{".xhtml", ".html", ".xml", ".opf", ".ncx", ".css"} {
		if strings.HasSuffix(name, ext) {
			return true
		}
	}
	return false
}

func isImageFile(name string) bool {
	for _, ext := range []string{".jpg", ".jpeg", ".png", ".gif", ".webp", ".svg"} {
		if strings.HasSuffix(strings.ToLower(name), ext) {
			return true
		}
	}
	return false
}

func countSpacedPunctuation(text string) int {
	total := 0
	for _, match := range paragraphPattern.FindAllStringSubmatch(text, -1) {
		inner := tagPattern.ReplaceAllString(match[1], "")
		for _, punct := range []string{" . ", " , ", " : "} {
			total += strings.Count(inner, punct)
		}
	}
	return total
}
