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
	"io"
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
}

// measure reads the EPUB archive from memory and counts the structural markers
// a reader notices, before any score interpretation is applied.
func measure(epub []byte) (Metrics, error) {
	zr, err := zip.NewReader(bytes.NewReader(epub), int64(len(epub)))
	if err != nil {
		return Metrics{}, err
	}

	var m Metrics
	for _, f := range zr.File {
		name := f.Name

		if strings.HasPrefix(name, "OEBPS/images/") || isImageFile(name) {
			if !strings.HasSuffix(name, "/") {
				m.Images++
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

		if !isChapterFile(name) {
			continue
		}

		m.Pre += strings.Count(text, "<pre")
		m.Figures += strings.Count(text, "<figure")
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
