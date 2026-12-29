package score_test

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/render"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/score"
)

func document(pages int, coverage float64, blocks ...idm.Block) idm.Document {
	doc := idm.Document{
		Meta:   idm.Metadata{Title: "Test", Language: "en"},
		Blocks: blocks,
	}
	for i := 1; i <= pages; i++ {
		doc.Pages = append(doc.Pages, idm.Page{
			Number: i, Width: 595, Height: 842,
			Provenance: idm.ProvenanceDigital, TextCoverage: coverage,
		})
	}
	return doc
}

func block(kind idm.Kind, confidence float64) idm.Block {
	return idm.Block{
		Kind: kind, Text: "text", Page: 1, Confidence: confidence,
		BBox: idm.Rect{X0: 72, Y0: 600, X1: 500, Y1: 612}, FontSize: 12,
	}
}

func paragraphs() []render.Paragraph {
	return []render.Paragraph{
		{Kind: idm.KindHeading, Level: 1, Text: "Chapter One"},
		{Kind: idm.KindParagraph, Text: "Body text."},
	}
}

func TestStructuredBookScoresFullMarks(t *testing.T) {
	report := score.Evaluate(
		document(3, 0.3, block(idm.KindParagraph, 1)),
		paragraphs(),
		[]string{"Chapter One", "Chapter Two"},
	)

	if report.Score != 100 {
		t.Errorf("score = %d, want 100: %v", report.Score, report.Issues)
	}
	if report.Tier != score.TierStructured {
		t.Errorf("tier = %q, want T1", report.Tier)
	}
	for _, issue := range report.Issues {
		if issue.Severity == score.SeverityWarn {
			t.Errorf("unexpected warning: %s", issue.Message)
		}
	}
}

func TestNoHeadingsIsReflowedWithAWarning(t *testing.T) {
	report := score.Evaluate(
		document(3, 0.3, block(idm.KindParagraph, 1)),
		[]render.Paragraph{{Kind: idm.KindParagraph, Text: "Body."}},
		[]string{"Content"},
	)

	if report.Tier != score.TierReflowed {
		t.Errorf("tier = %q, want T2", report.Tier)
	}
	if report.Score >= 85 {
		t.Errorf("score = %d, want below 85 without headings", report.Score)
	}
	if !hasIssue(report, "NO_HEADINGS") {
		t.Errorf("issues = %v, want NO_HEADINGS", report.Issues)
	}
}

func TestBlankPagesCostPoints(t *testing.T) {
	doc := document(3, 0.3, block(idm.KindParagraph, 1))
	doc.Pages[1].TextCoverage = 0
	doc.Pages[2].TextCoverage = 0

	report := score.Evaluate(doc, paragraphs(), []string{"Chapter One"})

	if report.Signals.BlankPages != 2 {
		t.Fatalf("blank pages = %d, want 2", report.Signals.BlankPages)
	}
	if report.Score != 96 {
		t.Errorf("score = %d, want 96", report.Score)
	}
	if !hasIssue(report, "BLANK_PAGES") {
		t.Errorf("issues = %v, want BLANK_PAGES", report.Issues)
	}
}

func TestGenericChapterTitlesCostPoints(t *testing.T) {
	report := score.Evaluate(
		document(2, 0.3, block(idm.KindParagraph, 1)),
		paragraphs(),
		[]string{"Content", "Chapter One"},
	)

	if report.Signals.GenericChapters != 1 {
		t.Errorf("generic chapters = %d, want 1", report.Signals.GenericChapters)
	}
	if report.Score != 95 {
		t.Errorf("score = %d, want 95", report.Score)
	}
	if report.Tier == score.TierStructured {
		t.Error("a placeholder chapter title should not be T1")
	}
}

func TestLowConfidenceBlocksCostPoints(t *testing.T) {
	var blocks []idm.Block
	for i := 0; i < 5; i++ {
		confidence := 1.0
		if i < 2 {
			confidence = 0.3
		}
		blocks = append(blocks, block(idm.KindParagraph, confidence))
	}

	report := score.Evaluate(document(2, 0.3, blocks...), paragraphs(), []string{"Chapter One"})

	if report.Signals.LowConfidence != 2 {
		t.Errorf("low confidence = %d, want 2", report.Signals.LowConfidence)
	}
	if report.Score != 90 {
		t.Errorf("score = %d, want 90", report.Score)
	}
}

func TestScoreNeverGoesNegative(t *testing.T) {
	var blocks []idm.Block
	for i := 0; i < 50; i++ {
		blocks = append(blocks, block(idm.KindParagraph, 0.1))
	}

	doc := document(50, 0, blocks...)
	report := score.Evaluate(doc, []render.Paragraph{{Kind: idm.KindParagraph, Text: "x"}}, []string{"Content"})

	if report.Score < 0 {
		t.Errorf("score = %d, want >= 0", report.Score)
	}
	// T3 is reserved for the page-facsimile path, which does not exist yet: a
	// reflow with poor structure is still a reflow, so it stays at T2.
	if report.Tier != score.TierReflowed {
		t.Errorf("tier = %q, want T2", report.Tier)
	}
}

func TestReportIsDeterministic(t *testing.T) {
	build := func() score.Report {
		return score.Evaluate(
			document(3, 0.3, block(idm.KindParagraph, 1)),
			paragraphs(),
			[]string{"Chapter One"},
		)
	}

	if !reflect.DeepEqual(build(), build()) {
		t.Error("two evaluations of the same input differ")
	}
}

func TestFurnitureIsReportedAsInfo(t *testing.T) {
	report := score.Evaluate(
		document(4, 0.3, block(idm.KindParagraph, 1), block(idm.KindHeader, 1)),
		paragraphs(),
		[]string{"Chapter One"},
	)

	if report.Signals.Furniture != 1 {
		t.Fatalf("furniture = %d, want 1", report.Signals.Furniture)
	}
	if report.Score != 100 {
		t.Errorf("score = %d, want 100: removing furniture is good", report.Score)
	}

	var found bool
	for _, issue := range report.Issues {
		if issue.Code == "FURNITURE_REMOVED" {
			found = true
			if issue.Severity != score.SeverityInfo {
				t.Errorf("severity = %q, want info", issue.Severity)
			}
		}
	}
	if !found {
		t.Errorf("issues = %v, want FURNITURE_REMOVED", report.Issues)
	}
}

func TestOCRedPagesAreReported(t *testing.T) {
	doc := document(2, 0.3, block(idm.KindParagraph, 1))
	doc.Pages[1].Provenance = idm.ProvenanceOCR

	report := score.Evaluate(doc, paragraphs(), []string{"Chapter One"})

	if report.Signals.OCRedPages != 1 {
		t.Fatalf("ocr pages = %d, want 1", report.Signals.OCRedPages)
	}
	if report.Score != 100 {
		t.Errorf("score = %d, want 100: OCR is better than a blank page", report.Score)
	}
	if !hasIssue(report, "OCR_USED") {
		t.Errorf("issues = %v, want OCR_USED", report.Issues)
	}
}

func TestOutlineGivesStructureWithoutHeadings(t *testing.T) {
	doc := document(4, 0.3, block(idm.KindParagraph, 1))
	doc.Outline = []idm.OutlineEntry{
		{Title: "One", Page: 1, Level: 1},
		{Title: "Two", Page: 3, Level: 1},
	}

	report := score.Evaluate(doc, []render.Paragraph{{Kind: idm.KindParagraph, Text: "Body."}}, []string{"One", "Two"})

	if report.Signals.OutlineEntries != 2 {
		t.Errorf("outline entries = %d, want 2", report.Signals.OutlineEntries)
	}
	if report.Tier != score.TierStructured {
		t.Errorf("tier = %q, want T1: an outline is structure", report.Tier)
	}
	if !hasIssue(report, "OUTLINE_USED") {
		t.Errorf("issues = %v, want OUTLINE_USED", report.Issues)
	}
}

func TestFlattenedTablesCostPoints(t *testing.T) {
	doc := document(2, 0.3, block(idm.KindParagraph, 1))
	doc.Features.Tables = 1

	report := score.Evaluate(doc, paragraphs(), []string{"Chapter One"})

	if report.Signals.Tables != 1 {
		t.Fatalf("tables = %d, want 1", report.Signals.Tables)
	}
	if report.Score != 95 {
		t.Errorf("score = %d, want 95", report.Score)
	}
	if !hasIssue(report, "TABLES_FLATTENED") {
		t.Errorf("issues = %v, want TABLES_FLATTENED", report.Issues)
	}
}

func TestDroppedFiguresCostPoints(t *testing.T) {
	doc := document(2, 0.3, block(idm.KindParagraph, 1))
	doc.Features.Figures = 3

	report := score.Evaluate(doc, paragraphs(), []string{"Chapter One"})

	if report.Score != 94 {
		t.Errorf("score = %d, want 94", report.Score)
	}
	if !hasIssue(report, "FIGURES_DROPPED") {
		t.Errorf("issues = %v, want FIGURES_DROPPED", report.Issues)
	}
}

func TestUnsupportedStructureIsCapped(t *testing.T) {
	doc := document(2, 0.3, block(idm.KindParagraph, 1))
	doc.Features.Tables = 40
	doc.Features.Figures = 40

	report := score.Evaluate(doc, paragraphs(), []string{"Chapter One"})

	// Deductions are capped so one bad page cannot zero an otherwise good book.
	if report.Score != 80 {
		t.Errorf("score = %d, want 80 (10 for tables, 10 for figures)", report.Score)
	}
}

func figureBlock() idm.Block {
	return idm.Block{
		Kind: idm.KindFigure, Page: 1, Confidence: 1,
		BBox:  idm.Rect{X0: 72, Y0: 400, X1: 300, Y1: 600},
		Image: &idm.Image{Data: []byte("jpeg"), MediaType: "image/jpeg"},
	}
}

func TestEmbeddedFiguresOffsetDeclaredOnes(t *testing.T) {
	doc := document(2, 0.3, block(idm.KindParagraph, 1), figureBlock())
	doc.Features.Figures = 1

	report := score.Evaluate(doc, paragraphs(), []string{"Chapter One"})

	if report.Signals.FiguresEmbedded != 1 {
		t.Fatalf("embedded = %d, want 1", report.Signals.FiguresEmbedded)
	}
	if report.Score != 100 {
		t.Errorf("score = %d, want 100: the figure was recovered", report.Score)
	}
	if hasIssue(report, "FIGURES_DROPPED") {
		t.Errorf("issues = %v, want no FIGURES_DROPPED", report.Issues)
	}
}

func TestSkippedImagesCostPoints(t *testing.T) {
	doc := document(2, 0.3, block(idm.KindParagraph, 1))
	doc.Features.ImagesSkipped = 2

	report := score.Evaluate(doc, paragraphs(), []string{"Chapter One"})

	if report.Score != 96 {
		t.Errorf("score = %d, want 96", report.Score)
	}
	if !hasIssue(report, "IMAGES_SKIPPED") {
		t.Errorf("issues = %v, want IMAGES_SKIPPED", report.Issues)
	}
}

func TestRecoveredTablesAreReported(t *testing.T) {
	doc := document(2, 0.3, block(idm.KindParagraph, 1))
	doc.Blocks = append(doc.Blocks, idm.Block{
		Kind: idm.KindTable, Page: 1, Confidence: 1,
		BBox:  idm.Rect{X0: 45, Y0: 300, X1: 549, Y1: 680},
		Table: &idm.TableGrid{Cells: [][]string{{"A", "B"}, {"C", "D"}}},
	})

	report := score.Evaluate(doc, paragraphs(), []string{"Chapter One"})

	if report.Signals.RecoveredTables != 1 {
		t.Fatalf("recovered = %d, want 1", report.Signals.RecoveredTables)
	}
	if report.Score != 100 {
		t.Errorf("score = %d, want 100: recovering a table is good", report.Score)
	}
	if !hasIssue(report, "TABLES_RECOVERED") {
		t.Errorf("issues = %v, want TABLES_RECOVERED", report.Issues)
	}
}

func TestFigureRegionsSignalAndIssue(t *testing.T) {
	raw := figureBlock()
	captioned := figureBlock()
	captioned.Text = "Figure 1. Pipeline"
	labelled := figureBlock()
	labelled.Alt = "Input Output"
	cover := figureBlock()
	cover.Cover = true
	blankCaption := figureBlock()
	blankCaption.Text = "   "

	tests := []struct {
		name          string
		blocks        []idm.Block
		wantRegions   int
		wantCaptioned int
		wantIssue     bool
	}{
		{name: "raw extracted image", blocks: []idm.Block{raw}},
		{name: "blank caption is not detection", blocks: []idm.Block{blankCaption}},
		{name: "captioned figure", blocks: []idm.Block{captioned}, wantRegions: 1, wantCaptioned: 1, wantIssue: true},
		{name: "labels only", blocks: []idm.Block{labelled}, wantRegions: 1, wantIssue: true},
		{name: "cover figure", blocks: []idm.Block{cover}, wantRegions: 1, wantIssue: true},
		{
			name:          "mixed raw and detected",
			blocks:        []idm.Block{raw, captioned, blankCaption, labelled, cover},
			wantRegions:   3,
			wantCaptioned: 1,
			wantIssue:     true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			blocks := append([]idm.Block{block(idm.KindParagraph, 1)}, tt.blocks...)
			report := score.Evaluate(document(2, 0.3, blocks...), paragraphs(), []string{"Chapter One"})

			if report.Signals.FigureRegions != tt.wantRegions {
				t.Errorf("figure regions = %d, want %d", report.Signals.FigureRegions, tt.wantRegions)
			}
			if report.Signals.CaptionedFigures != tt.wantCaptioned {
				t.Errorf("captioned figures = %d, want %d", report.Signals.CaptionedFigures, tt.wantCaptioned)
			}
			if got := hasIssue(report, "FIGURES_RECOVERED"); got != tt.wantIssue {
				t.Errorf("FIGURES_RECOVERED = %v, want %v (issues: %v)", got, tt.wantIssue, report.Issues)
			}
			if report.Score != 100 {
				t.Errorf("score = %d, want 100: reporting recovered figures must not change the score: %v", report.Score, report.Issues)
			}
		})
	}

	mixed := score.Evaluate(
		document(2, 0.3, block(idm.KindParagraph, 1), captioned, labelled, cover),
		paragraphs(),
		[]string{"Chapter One"},
	)
	var message string
	for _, issue := range mixed.Issues {
		if issue.Code == "FIGURES_RECOVERED" {
			message = issue.Message
			if issue.Severity != score.SeverityInfo {
				t.Errorf("severity = %q, want info", issue.Severity)
			}
		}
	}
	if want := "Recovered 3 detected figures, 1 with captions."; message != want {
		t.Errorf("message = %q, want %q", message, want)
	}
}

func TestStructureSignalsAreInfoOnly(t *testing.T) {
	aside := func(id, role string) *idm.Aside {
		return &idm.Aside{ID: id, Kind: "note", Title: "NOTE", Role: role}
	}
	titleBlock := block(idm.KindParagraph, 1)
	titleBlock.Aside = aside("aside-1", "title")
	bodyBlock := block(idm.KindParagraph, 1)
	bodyBlock.Aside = aside("aside-1", "body")
	otherAside := block(idm.KindParagraph, 1)
	otherAside.Aside = aside("aside-2", "body")

	code := block(idm.KindCode, 1)
	code.Mono = true
	code.Text = "x = 1\ny = 2"
	code.Annotations = []idm.CodeAnnotation{
		{Line: 1, Text: "sets x"},
		{Line: 2, Text: "sets y"},
	}
	equation := block(idm.KindEquation, 1)
	equation.Text = ""
	equation.Image = &idm.Image{Data: []byte("png"), MediaType: "image/png"}
	toc := block(idm.KindTOCEntry, 1)
	toc.TOC = &idm.TOCEntry{Depth: 0, Title: "One"}
	index := block(idm.KindIndexEntry, 1)
	index.Index = &idm.IndexEntry{Depth: 0}

	doc := document(2, 0.3,
		block(idm.KindParagraph, 1),
		titleBlock, bodyBlock, otherAside, code, equation, toc, index,
	)
	paras := append(paragraphs(),
		render.Paragraph{Kind: idm.KindParagraph, Text: "• Invented item.", ListItem: &render.ListItem{BulletX: 72}},
		render.Paragraph{Kind: idm.KindParagraph, Text: "• Another invented item.", ListItem: &render.ListItem{BulletX: 72}},
		render.Paragraph{Kind: idm.KindParagraph, Text: "– Invented nested item.", ListItem: &render.ListItem{Depth: 1, BulletX: 84}},
	)
	report := score.Evaluate(doc, paras, []string{"Chapter One"})

	if report.Signals.Asides != 2 {
		t.Errorf("asides = %d, want 2 distinct IDs", report.Signals.Asides)
	}
	if report.Signals.ListItems != 3 {
		t.Errorf("list items = %d, want 3 (nested items count too)", report.Signals.ListItems)
	}
	data, err := json.Marshal(report.Signals)
	if err != nil {
		t.Fatalf("marshal signals: %v", err)
	}
	if !strings.Contains(string(data), `"listItems":3`) {
		t.Errorf("signals JSON missing listItems: %s", data)
	}
	if report.Signals.Equations != 1 {
		t.Errorf("equations = %d, want 1", report.Signals.Equations)
	}
	if report.Signals.TOCEntries != 1 {
		t.Errorf("toc entries = %d, want 1", report.Signals.TOCEntries)
	}
	if report.Signals.IndexEntries != 1 {
		t.Errorf("index entries = %d, want 1", report.Signals.IndexEntries)
	}
	if report.Signals.CodeAnnotations != 2 {
		t.Errorf("code annotations = %d, want 2 entries", report.Signals.CodeAnnotations)
	}
	if report.Score != 100 {
		t.Errorf("score = %d, want 100: structure signals are info only: %v", report.Score, report.Issues)
	}
}

func TestSummaryMatchesTier(t *testing.T) {
	structured := score.Evaluate(document(1, 0.3, block(idm.KindParagraph, 1)), paragraphs(), []string{"Chapter One"})
	if !strings.Contains(structured.Summary, "Structured") {
		t.Errorf("summary = %q", structured.Summary)
	}
}

func TestCodeAsTextSignalAndIssue(t *testing.T) {
	tests := []struct {
		name      string
		blocks    int
		wantScore int
		wantIssue bool
	}{
		{name: "below threshold", blocks: 4, wantScore: 100},
		{name: "at threshold", blocks: 5, wantScore: 99, wantIssue: true},
		{name: "forty lines", blocks: 40, wantScore: 97, wantIssue: true},
		{name: "capped", blocks: 1000, wantScore: 90, wantIssue: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			blocks := []idm.Block{block(idm.KindParagraph, 1)}
			for i := 0; i < tt.blocks; i++ {
				b := block(idm.KindParagraph, 1)
				b.Mono = true
				blocks = append(blocks, b)
			}
			// A monospaced running footer is furniture, not a lost listing.
			footer := block(idm.KindFooter, 1)
			footer.Mono = true
			blocks = append(blocks, footer)

			report := score.Evaluate(document(2, 0.3, blocks...), paragraphs(), []string{"Chapter One"})

			if report.Signals.CodeAsText != tt.blocks {
				t.Errorf("code as text = %d, want %d", report.Signals.CodeAsText, tt.blocks)
			}
			if report.Score != tt.wantScore {
				t.Errorf("score = %d, want %d: %v", report.Score, tt.wantScore, report.Issues)
			}
			if got := hasIssue(report, "CODE_AS_TEXT"); got != tt.wantIssue {
				t.Errorf("CODE_AS_TEXT = %v, want %v", got, tt.wantIssue)
			}
		})
	}
}

func TestCodeBlocksAreClean(t *testing.T) {
	codeBlock := block(idm.KindCode, 1)
	codeBlock.Mono = true
	codeBlock.Text = "func main() {\n\tprintln(\"hi\")\n}"

	paras := append(paragraphs(), render.Paragraph{Kind: idm.KindCode, Text: codeBlock.Text, Page: 1})
	report := score.Evaluate(document(2, 0.3, codeBlock), paras, []string{"Chapter One"})

	if report.Signals.CodeBlocks != 1 {
		t.Errorf("code blocks = %d, want 1", report.Signals.CodeBlocks)
	}
	if report.Signals.CodeAsText != 0 {
		t.Errorf("code as text = %d, want 0", report.Signals.CodeAsText)
	}
	if report.Score != 100 {
		t.Errorf("score = %d, want 100: %v", report.Score, report.Issues)
	}
	if hasIssue(report, "CODE_AS_TEXT") {
		t.Errorf("issues = %v, want no CODE_AS_TEXT", report.Issues)
	}
}

func TestSplitWordsSignalAndIssue(t *testing.T) {
	tests := []struct {
		name      string
		text      string
		wantCount int
		wantScore int
		wantIssue bool
	}{
		{name: "clean", text: "Body text.", wantScore: 100},
		{name: "one control marker", text: "spe\u0002cial", wantCount: 1, wantScore: 99, wantIssue: true},
		{name: "soft hyphens", text: "fol\u00adlow\u00ading", wantCount: 2, wantScore: 99, wantIssue: true},
		{name: "both markers", text: "a\u0002b\u00adc\u0002", wantCount: 3, wantScore: 99, wantIssue: true},
		{name: "three points", text: strings.Repeat("\u00ad", 100), wantCount: 100, wantScore: 97, wantIssue: true},
		{name: "capped", text: strings.Repeat("\u0002", 500), wantCount: 500, wantScore: 95, wantIssue: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			paras := []render.Paragraph{
				{Kind: idm.KindHeading, Level: 1, Text: "Chapter One"},
				{Kind: idm.KindParagraph, Text: tt.text, Page: 1},
			}
			report := score.Evaluate(document(2, 0.3, block(idm.KindParagraph, 1)), paras, []string{"Chapter One"})

			if report.Signals.SplitWords != tt.wantCount {
				t.Errorf("split words = %d, want %d", report.Signals.SplitWords, tt.wantCount)
			}
			if report.Score != tt.wantScore {
				t.Errorf("score = %d, want %d: %v", report.Score, tt.wantScore, report.Issues)
			}
			if got := hasIssue(report, "WORDS_SPLIT"); got != tt.wantIssue {
				t.Errorf("WORDS_SPLIT = %v, want %v", got, tt.wantIssue)
			}
		})
	}
}

func TestHeadingsAsTextSignalAndIssue(t *testing.T) {
	outlineEntry := func(n int) idm.OutlineEntry {
		return idm.OutlineEntry{Title: fmt.Sprintf("Section %03d", n), Page: 1, Level: 2, Y: 700}
	}
	parasFor := func(n int) []render.Paragraph {
		paras := paragraphs()
		for i := 0; i < n; i++ {
			paras = append(paras, render.Paragraph{
				Kind: idm.KindParagraph,
				Text: fmt.Sprintf("Section %03d", i),
				Page: 1,
				Box:  idm.Rect{X0: 72, Y0: 650, X1: 300, Y1: 692},
			})
		}
		return paras
	}

	tests := []struct {
		name      string
		count     int
		wantScore int
		wantIssue bool
	}{
		{name: "below threshold", count: 2, wantScore: 100},
		{name: "at threshold", count: 3, wantScore: 99, wantIssue: true},
		{name: "fifteen", count: 15, wantScore: 98, wantIssue: true},
		{name: "capped", count: 100, wantScore: 92, wantIssue: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc := document(2, 0.3, block(idm.KindParagraph, 1))
			for i := 0; i < tt.count; i++ {
				doc.Outline = append(doc.Outline, outlineEntry(i))
			}
			report := score.Evaluate(doc, parasFor(tt.count), []string{"Chapter One"})

			if report.Signals.HeadingsAsText != tt.count {
				t.Errorf("headings as text = %d, want %d", report.Signals.HeadingsAsText, tt.count)
			}
			if report.Score != tt.wantScore {
				t.Errorf("score = %d, want %d: %v", report.Score, tt.wantScore, report.Issues)
			}
			if got := hasIssue(report, "HEADINGS_AS_TEXT"); got != tt.wantIssue {
				t.Errorf("HEADINGS_AS_TEXT = %v, want %v", got, tt.wantIssue)
			}
		})
	}
}

func TestHeadingsAsTextIgnoresOtherPagesPositionsAndRealHeadings(t *testing.T) {
	doc := document(2, 0.3, block(idm.KindParagraph, 1))
	doc.Outline = []idm.OutlineEntry{
		{Title: "Positioned", Page: 1, Level: 2, Y: 700},
		{Title: "Positionless", Page: 2, Level: 2},
		{Title: "Numbered Section", Page: 1, Level: 2, Y: 700},
		{Title: "Real Heading", Page: 1, Level: 1, Y: 800},
	}

	paras := append(paragraphs(),
		render.Paragraph{Kind: idm.KindParagraph, Text: "Positioned", Page: 1, Box: idm.Rect{Y0: 650, Y1: 692}},   // in window
		render.Paragraph{Kind: idm.KindParagraph, Text: "Positioned", Page: 1, Box: idm.Rect{Y0: 200, Y1: 240}},   // wrong Y
		render.Paragraph{Kind: idm.KindParagraph, Text: "Positioned", Page: 2, Box: idm.Rect{Y0: 650, Y1: 692}},   // wrong page
		render.Paragraph{Kind: idm.KindParagraph, Text: "Positionless", Page: 2, Box: idm.Rect{Y0: 200, Y1: 240}}, // no position, any Y
		render.Paragraph{Kind: idm.KindParagraph, Text: "2.3 Numbered Section", Page: 1, Box: idm.Rect{Y0: 650, Y1: 692}},
		render.Paragraph{Kind: idm.KindHeading, Level: 2, Text: "Real Heading", Page: 1, Box: idm.Rect{Y0: 780, Y1: 800}},
	)

	report := score.Evaluate(doc, paras, []string{"Chapter One"})

	if report.Signals.HeadingsAsText != 3 {
		t.Errorf("headings as text = %d, want 3: %v", report.Signals.HeadingsAsText, report.Issues)
	}
	if !hasIssue(report, "HEADINGS_AS_TEXT") {
		t.Errorf("issues = %v, want HEADINGS_AS_TEXT", report.Issues)
	}
}

func hasIssue(r score.Report, code string) bool {
	for _, issue := range r.Issues {
		if issue.Code == code {
			return true
		}
	}
	return false
}

func TestAPageWithARecoveredFigureIsNotBlank(t *testing.T) {
	// A cover or an illustration page has no text by design. Its figure is in
	// the book, so counting the page as a loss would report something that is
	// not missing.
	doc := document(2, 0.3, block(idm.KindParagraph, 1))
	doc.Pages[1].TextCoverage = 0

	paras := append(paragraphs(), render.Paragraph{Kind: idm.KindFigure, Page: 2})

	report := score.Evaluate(doc, paras, []string{"Chapter One"})

	if report.Signals.BlankPages != 0 {
		t.Errorf("blank pages = %d, want 0: the figure was recovered", report.Signals.BlankPages)
	}
	if report.Score != 100 {
		t.Errorf("score = %d, want 100", report.Score)
	}
}

func TestFacsimileBookScoresT3(t *testing.T) {
	report := score.Facsimile(10, 10, 3)

	if report.Tier != score.TierFacsimile {
		t.Errorf("tier = %q, want T3", report.Tier)
	}
	if report.Score != 65 {
		t.Errorf("score = %d, want 65 (the page-image loss)", report.Score)
	}
	if !hasIssue(report, "PAGE_IMAGES") {
		t.Errorf("issues = %v, want PAGE_IMAGES", report.Issues)
	}
}

func TestFacsimileBookCountsPagesInPlainEnglish(t *testing.T) {
	for _, tc := range []struct {
		rendered       int
		issue, summary string
	}{
		{1, "1 page is an image.", "1 page rendered."},
		{2, "2 pages are images.", "2 pages rendered."},
	} {
		report := score.Facsimile(tc.rendered, tc.rendered, 1)
		if got := report.Issues[0].Message; !strings.Contains(got, tc.issue) {
			t.Errorf("message = %q, want it to contain %q", got, tc.issue)
		}
		if !strings.Contains(report.Summary, tc.summary) {
			t.Errorf("summary = %q, want it to contain %q", report.Summary, tc.summary)
		}
	}
}

func TestFacsimileBookReportsPagesItCouldNotRender(t *testing.T) {
	report := score.Facsimile(10, 8, 2)

	if report.Score != 55 {
		t.Errorf("score = %d, want 55", report.Score)
	}
	if !hasIssue(report, "PAGES_MISSING") {
		t.Errorf("issues = %v, want PAGES_MISSING", report.Issues)
	}
}
