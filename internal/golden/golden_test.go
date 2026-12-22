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
	"unicode"
	"unicode/utf8"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/convert"
)

// Metrics is the JSON report the golden test writes.
type Metrics struct {
	Score             int    `json:"score"`
	Tier              string `json:"tier"`
	Pages             int    `json:"pages"`
	Chapters          int    `json:"chapters"`
	Pre               int    `json:"pre"`
	Figures           int    `json:"figures"`
	FigCaptions       int    `json:"figcaptions"`
	FigCaptionsFig    int    `json:"figcaptionsFigure"`
	Cover             bool   `json:"cover"`
	EPUBBytes         int    `json:"epubBytes"`
	MaxImageBytes     int64  `json:"maxImageBytes"`
	Images            int    `json:"images"`
	H1                int    `json:"h1"`
	H2                int    `json:"h2"`
	H3                int    `json:"h3"`
	H4Plus            int    `json:"h4plus"`
	NotePara          int    `json:"notePara"`
	SplitExamples     int    `json:"splitExamples"`
	SpaceBeforePunct  int    `json:"spaceBeforePunct"`
	X02               int    `json:"x02"`
	AnnotationAsides  int    `json:"annotationAsides"`
	AnnotationEntries int    `json:"annotationEntries"`
	Asides            int    `json:"asides"`
	AsidesNote        int    `json:"asidesNote"`
	AsidesExercise    int    `json:"asidesExercise"`
	AsidesSidebar     int    `json:"asidesSidebar"`
	AsidesSummary     int    `json:"asidesSummary"`
	Equations         int    `json:"equations"`
	TOCEntries        int    `json:"tocEntries"`
	IndexEntries      int    `json:"indexEntries"`
	IndexLinks        int    `json:"indexLinks"`
	Subs              int    `json:"subs"`
	PUA               int    `json:"pua"`
	BoxLists          int    `json:"boxLists"`
	BoxListItems      int    `json:"boxListItems"`
	ListItems         int    `json:"listItems"`
	NestedListItems   int    `json:"nestedListItems"`
	MultiBulletParas  int    `json:"multiBulletParas"`
	DurationMs        int64  `json:"durationMs"`

	// leakedBodyLabels holds figure text that reached a body paragraph. It is
	// an assertion target, not part of the measured JSON report.
	leakedBodyLabels []string
}

// Baseline for llm.pdf (Manning, "Build a Large Language Model", 370 pages),
// measured at e1ff790:
//
//	{"score":94,"tier":"T1","pages":370,"chapters":21,"pre":661,
//	 "figures":169,"figcaptions":148,"figcaptionsFigure":148,"cover":true,
//	 "epubBytes":12466920,"maxImageBytes":310811,"images":170,"h1":21,
//	 "h2":120,"h3":52,"h4plus":0,"notePara":0,"splitExamples":0,
//	 "spaceBeforePunct":0,"x02":0,"annotationAsides":118,
//	 "annotationEntries":279,"asides":93,"asidesNote":29,
//	 "asidesExercise":25,"asidesSidebar":32,"asidesSummary":7,
//	 "equations":10,"tocEntries":98,"indexEntries":536,"indexLinks":846,
//	 "subs":47,"pua":0,"boxLists":7,"boxListItems":34,"listItems":226,
//	 "nestedListItems":5,"multiBulletParas":0}
//
// Thresholds lock in the structural counts and the milestone's gains (no
// split examples, no leftover control hyphens, no figure labels as prose).
const (
	goldenChapters = 21
	goldenPages    = 370
	// 661 rather than the 989 of c92f93e: listings that margin notes once
	// split into several <pre> blocks are now one block each, with the notes
	// attached as an annotation list.
	goldenPre              = 661
	goldenH1               = 21
	goldenH2               = 120
	goldenH3               = 52
	goldenScore            = 94
	goldenTier             = "T1"
	goldenSpaceBeforePunct = 16
	goldenMinFigures       = 150
	goldenMinFigCaptions   = 145
	goldenMaxEPUBBytes     = 15_000_000
	goldenMaxImageBytes    = 500_000
	goldenAsidesNote       = 29
	goldenAsidesExercise   = 25
	goldenAsidesSidebar    = 32
	goldenAsidesSummary    = 7
	goldenAsidesTotal      = 93
	goldenEquations        = 10
	goldenTOCEntries       = 98
	// Heuristic counts get a 90% floor so a slightly different detector
	// could move them without failing the gate.
	goldenAnnotationAsides  = 118
	goldenAnnotationEntries = 279
	goldenIndexEntries      = 536
	goldenIndexLinks        = 846
	goldenSubs              = 47
	// Bulleted list counts are exact: the fixed book must not move in either
	// direction. Fewer items mean bullets stayed as prose or were lost; more
	// mean prose or a mid-line glyph became a spurious item. The seven boxed
	// lists are expected to stay byte-identical, and no paragraph may still
	// carry more than one bullet at a line start.
	goldenBoxLists         = 7
	goldenBoxListItems     = 34
	goldenListItems        = 226
	goldenNestedListItems  = 5
	goldenMultiBulletParas = 0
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
var annotationAsidePattern = regexp.MustCompile(`(?s)<aside class="listing-annotations">(.*?)</aside>`)
var indexEntryPattern = regexp.MustCompile(`(?s)<li class="index-depth-\d+">(.*?)</li>`)
var asidePattern = regexp.MustCompile(`(?s)<aside(?:\s[^>]*)?>(.*?)</aside>`)
var bulletListTokenPattern = regexp.MustCompile(`<(/?)([a-z0-9]+)\b([^>]*)>`)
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
	if m.PUA != 0 {
		t.Errorf("pua = %d, want 0 private-use code points in XHTML", m.PUA)
	}
	if m.H1 != goldenH1 {
		t.Errorf("h1 = %d, want %d (outline headings only, no leaked running heads)", m.H1, goldenH1)
	}
	if float64(m.Pre) < 0.9*float64(goldenPre) {
		t.Errorf("pre = %d, want >= %.1f (90%% of %d)", m.Pre, 0.9*float64(goldenPre), goldenPre)
	}
	if m.H2 < goldenH2 {
		t.Errorf("h2 = %d, want >= %d", m.H2, goldenH2)
	}
	if m.H3 < goldenH3 {
		t.Errorf("h3 = %d, want >= %d", m.H3, goldenH3)
	}
	if m.AsidesNote != goldenAsidesNote {
		t.Errorf("asidesNote = %d, want %d", m.AsidesNote, goldenAsidesNote)
	}
	if m.AsidesExercise != goldenAsidesExercise {
		t.Errorf("asidesExercise = %d, want %d", m.AsidesExercise, goldenAsidesExercise)
	}
	if m.AsidesSidebar != goldenAsidesSidebar {
		t.Errorf("asidesSidebar = %d, want %d", m.AsidesSidebar, goldenAsidesSidebar)
	}
	if m.AsidesSummary != goldenAsidesSummary {
		t.Errorf("asidesSummary = %d, want %d", m.AsidesSummary, goldenAsidesSummary)
	}
	if m.Asides != goldenAsidesTotal {
		t.Errorf("asides = %d, want %d", m.Asides, goldenAsidesTotal)
	}
	if m.Equations != goldenEquations {
		t.Errorf("equations = %d, want %d", m.Equations, goldenEquations)
	}
	if m.TOCEntries != goldenTOCEntries {
		t.Errorf("tocEntries = %d, want %d", m.TOCEntries, goldenTOCEntries)
	}
	if m.BoxLists != goldenBoxLists {
		t.Errorf("boxLists = %d, want %d", m.BoxLists, goldenBoxLists)
	}
	if m.BoxListItems != goldenBoxListItems {
		t.Errorf("boxListItems = %d, want %d", m.BoxListItems, goldenBoxListItems)
	}
	if m.ListItems != goldenListItems {
		t.Errorf("listItems = %d, want %d", m.ListItems, goldenListItems)
	}
	if m.NestedListItems != goldenNestedListItems {
		t.Errorf("nestedListItems = %d, want %d", m.NestedListItems, goldenNestedListItems)
	}
	if m.MultiBulletParas != goldenMultiBulletParas {
		t.Errorf("multiBulletParas = %d, want %d", m.MultiBulletParas, goldenMultiBulletParas)
	}
	checkFloor(t, "annotationAsides", m.AnnotationAsides, goldenAnnotationAsides)
	checkFloor(t, "annotationEntries", m.AnnotationEntries, goldenAnnotationEntries)
	checkFloor(t, "indexEntries", m.IndexEntries, goldenIndexEntries)
	checkFloor(t, "indexLinks", m.IndexLinks, goldenIndexLinks)
	checkFloor(t, "subs", m.Subs, goldenSubs)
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

// checkFloor enforces a 90% floor for structural counts that follow heuristic
// detectors and may move slightly between releases.
func checkFloor(t *testing.T, name string, got, baseline int) {
	t.Helper()
	min := 0.9 * float64(baseline)
	if float64(got) < min {
		t.Errorf("%s = %d, want >= %.1f (90%% of %d)", name, got, min, baseline)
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
		if strings.HasSuffix(name, ".xhtml") {
			for _, r := range text {
				if r >= 0xE000 && r <= 0xF8FF {
					m.PUA++
				}
			}
		}

		if strings.HasSuffix(name, ".opf") && strings.Contains(text, `properties="cover-image"`) {
			m.Cover = true
		}
		if !isChapterFile(name) {
			continue
		}

		m.Pre += strings.Count(text, "<pre")
		m.Figures += strings.Count(text, "<figure")
		m.Equations += strings.Count(text, `<figure class="equation">`)
		m.AnnotationAsides += strings.Count(text, `<aside class="listing-annotations">`)
		for _, match := range annotationAsidePattern.FindAllStringSubmatch(text, -1) {
			m.AnnotationEntries += strings.Count(match[1], "<li>")
		}
		m.AsidesNote += strings.Count(text, `<aside class="note">`)
		m.AsidesExercise += strings.Count(text, `<aside class="exercise">`)
		m.AsidesSidebar += strings.Count(text, `<aside class="sidebar">`)
		m.AsidesSummary += strings.Count(text, `<aside class="summary">`)
		m.TOCEntries += strings.Count(text, `<li class="toc-depth-`)
		m.IndexEntries += strings.Count(text, `<li class="index-depth-`)
		for _, match := range indexEntryPattern.FindAllStringSubmatch(text, -1) {
			m.IndexLinks += strings.Count(match[1], "<a ")
		}
		m.Subs += strings.Count(text, "<sub>")
		items, nested := countBulletListItems(text)
		m.ListItems += items
		m.NestedListItems += nested
		for _, match := range asidePattern.FindAllStringSubmatch(text, -1) {
			if !strings.Contains(match[1], `<ul class="bullets">`) {
				continue
			}
			m.BoxLists++
			boxItems, boxNested := countBulletListItems(match[1])
			m.BoxListItems += boxItems + boxNested
		}
		for _, match := range figcaptionPattern.FindAllStringSubmatch(text, -1) {
			caption := plainText(match[1])
			m.FigCaptions++
			if strings.HasPrefix(caption, "Figure") {
				m.FigCaptionsFig++
			}
		}
		for _, match := range paragraphPattern.FindAllStringSubmatch(text, -1) {
			label := plainText(match[1])
			if figureLabelParagraphs[label] {
				m.leakedBodyLabels = append(m.leakedBodyLabels, label)
			}
			if countLineStartBullets(label) >= 2 {
				m.MultiBulletParas++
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

	m.Asides = m.AsidesNote + m.AsidesExercise + m.AsidesSidebar + m.AsidesSummary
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

// itemBullets are the glyphs a producer sets as bulleted list markers, the
// same set the renderer turns into list items.
const itemBullets = "•●▪■◦"

// countBulletListItems counts top-level and nested <li> elements inside
// <ul class="bullets"> blocks. Printed contents and index lists are ignored.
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

// countLineStartBullets counts bullet glyphs that open the text or follow
// whitespace. Paragraph text has merged visual lines with spaces, so a bullet
// that started a line in the PDF sits after a space in a flattened paragraph.
func countLineStartBullets(text string) int {
	count := 0
	for i, r := range text {
		if !strings.ContainsRune(itemBullets, r) {
			continue
		}
		if i == 0 {
			count++
			continue
		}
		prev, _ := utf8.DecodeLastRuneInString(text[:i])
		if unicode.IsSpace(prev) {
			count++
		}
	}
	return count
}
