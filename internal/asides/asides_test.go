package asides

import (
	"strings"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

const (
	testPageWidth  = 612.0
	testPageHeight = 792.0
)

func testDoc(pages int, blocks []idm.Block, graphics ...idm.Graphic) idm.Document {
	ps := make([]idm.Page, pages)
	for i := range ps {
		ps[i] = idm.Page{
			Number:     i + 1,
			Width:      testPageWidth,
			Height:     testPageHeight,
			Box:        idm.Rect{X0: 0, Y0: 0, X1: testPageWidth, Y1: testPageHeight},
			Provenance: idm.ProvenanceDigital,
		}
	}
	return idm.Document{
		Meta:     idm.Metadata{Title: "T", Language: "en"},
		Pages:    ps,
		Blocks:   blocks,
		Graphics: graphics,
	}
}

func para(page int, text string, size, x0, y0, x1, y1 float64) idm.Block {
	return idm.Block{
		Kind:     idm.KindParagraph,
		Text:     text,
		Page:     page,
		BBox:     idm.Rect{X0: x0, Y0: y0, X1: x1, Y1: y1},
		FontSize: size,
	}
}

func paleBox(page int, x0, y0, x1, y1 float64) idm.Graphic {
	return idm.Graphic{
		Page:     page,
		Kind:     idm.GraphicPath,
		BBox:     idm.Rect{X0: x0, Y0: y0, X1: x1, Y1: y1},
		Segments: 4,
		Filled:   true,
		Fill:     [3]uint8{247, 245, 232},
	}
}

func bodyLines(page int, y0 float64, n int) []idm.Block {
	var out []idm.Block
	for i := 0; i < n; i++ {
		out = append(out, para(page,
			"This is ordinary body prose that fills the measure of the page column.",
			10, 72, y0-float64(i)*14, 540, y0-float64(i)*14+10))
	}
	return out
}

func TestMarkTitledBox(t *testing.T) {
	blocks := []idm.Block{
		para(1, "Boxed idea heading", 12, 100, 500, 300, 512),
		para(1, "Fixture box body prose line one.", 10, 100, 485, 400, 495),
		para(1, "Fixture box body prose line two.", 10, 100, 470, 390, 480),
	}
	doc := testDoc(1, blocks, paleBox(1, 90, 460, 420, 525))
	got := Mark(doc)
	if len(got.Blocks) != 3 {
		t.Fatalf("blocks = %d, want 3", len(got.Blocks))
	}
	title := got.Blocks[0].Aside
	if title == nil {
		t.Fatal("title block has no aside metadata")
	}
	if title.ID != "aside-1" || title.Kind != "sidebar" || title.Title != "Boxed idea heading" {
		t.Errorf("title aside = %+v", title)
	}
	if title.Role != "title" {
		t.Errorf("first role = %q, want title", title.Role)
	}
	for i, b := range got.Blocks[1:] {
		a := b.Aside
		if a == nil || a.ID != "aside-1" || a.Kind != "sidebar" || a.Title != "Boxed idea heading" || a.Role != "body" {
			t.Errorf("body[%d] aside = %+v", i, a)
		}
	}
}

func TestMarkExerciseBox(t *testing.T) {
	blocks := []idm.Block{
		para(1, "Exercise 9.9 Invented exercise title", 12, 100, 500, 300, 512),
		para(1, "Fixture exercise body line one.", 10, 100, 485, 400, 495),
		para(1, "Fixture exercise body line two.", 10, 100, 470, 390, 480),
	}
	got := Mark(testDoc(1, blocks, paleBox(1, 90, 460, 420, 525)))
	a := got.Blocks[0].Aside
	if a == nil || a.Kind != "exercise" || a.Title != "Exercise 9.9 Invented exercise title" {
		t.Fatalf("aside = %+v", a)
	}
	if got.Blocks[1].Aside == nil || got.Blocks[1].Aside.ID != a.ID {
		t.Errorf("body not attached: %+v", got.Blocks[1].Aside)
	}
}

func TestMarkSummaryBoxIsExemptFromColumnWidth(t *testing.T) {
	blocks := bodyLines(1, 740, 4)
	blocks = append(blocks,
		para(1, "This chapter covers", 12, 100, 500, 300, 512),
		para(1, "• High-level explanations of the concepts", 10, 100, 485, 380, 495),
		para(1, "• Insights into the architecture used by models", 10, 100, 470, 380, 480),
	)
	// The box is far narrower than 0.85 of the 468 pt prose column.
	got := Mark(testDoc(1, blocks, paleBox(1, 90, 460, 370, 525)))
	var summary []*idm.Aside
	for _, b := range got.Blocks {
		if b.Aside != nil && b.Aside.Kind == "summary" {
			summary = append(summary, b.Aside)
		}
	}
	if len(summary) != 3 {
		t.Fatalf("summary members = %d, want 3", len(summary))
	}
	if summary[0].Title != "This chapter covers" || summary[0].Role != "title" || summary[0].ID != "aside-1" {
		t.Errorf("summary title aside = %+v", summary[0])
	}
}

func TestMarkNoteSplitsSpansAndLinks(t *testing.T) {
	note := para(1, "NOTE See the linked guide for details.", 10, 90, 620, 440, 630)
	note.Spans = []idm.Span{
		{Text: "NOTE ", Bold: true},
		{Text: "See the ", Italic: true},
		{Text: "linked guide", Href: "https://example.com/guide"},
		{Text: " for details."},
	}
	follow := para(1, "This second line continues the note.", 10, 90, 605, 400, 615)
	blocks := append(bodyLines(1, 740, 4), note, follow)
	blocks = append(blocks, para(1, "Ordinary prose after the note.", 10, 72, 580, 300, 590))

	got := Mark(testDoc(1, blocks))
	var title, body *idm.Block
	var followBlock *idm.Block
	for i := range got.Blocks {
		b := &got.Blocks[i]
		if b.Aside == nil || b.Aside.Kind != "note" {
			continue
		}
		switch b.Aside.Role {
		case "title":
			title = b
		case "body":
			if strings.HasPrefix(b.Text, "See the linked") {
				body = b
			}
			if b.Text == "This second line continues the note." {
				followBlock = b
			}
		}
	}
	if title == nil {
		t.Fatal("no note title block")
	}
	if title.Kind != idm.KindParagraph || title.Text != "NOTE" {
		t.Errorf("title = kind %q text %q", title.Kind, title.Text)
	}
	if title.Aside.Title != "NOTE" || title.Aside.ID != "aside-1" {
		t.Errorf("title aside = %+v", title.Aside)
	}
	if body == nil {
		t.Fatal("no note body block")
	}
	if body.Kind != idm.KindParagraph || body.Text != "See the linked guide for details." {
		t.Errorf("body = kind %q text %q", body.Kind, body.Text)
	}
	if spansText(body.Spans) != body.Text {
		t.Errorf("body spans = %q, want %q", spansText(body.Spans), body.Text)
	}
	foundLink := false
	for _, s := range body.Spans {
		if s.Href == "https://example.com/guide" {
			foundLink = true
		}
	}
	if !foundLink {
		t.Errorf("link lost in body spans: %+v", body.Spans)
	}
	if title.Aside.ID != body.Aside.ID {
		t.Errorf("title/body IDs differ: %q %q", title.Aside.ID, body.Aside.ID)
	}
	if followBlock == nil || followBlock.Aside.Role != "body" || followBlock.Aside.ID != title.Aside.ID {
		t.Errorf("follow line aside = %+v", followBlock)
	}
}

func TestMarkNoteSplitsWordsAndBoxes(t *testing.T) {
	note := para(1, "NOTE This is body.", 10, 90, 620, 300, 630)
	note.Words = []idm.Word{
		{Text: "NOTE", Box: idm.Rect{X0: 90, Y0: 620, X1: 112, Y1: 630}},
		{Text: "This", Box: idm.Rect{X0: 118, Y0: 620, X1: 140, Y1: 630}},
		{Text: "is", Box: idm.Rect{X0: 146, Y0: 620, X1: 155, Y1: 630}},
		{Text: "body.", Box: idm.Rect{X0: 160, Y0: 620, X1: 190, Y1: 630}},
	}
	blocks := append(bodyLines(1, 740, 4), note)
	got := Mark(testDoc(1, blocks))
	var title, body idm.Block
	for _, b := range got.Blocks {
		if b.Aside == nil || b.Aside.Kind != "note" {
			continue
		}
		if b.Aside.Role == "title" {
			title = b
		} else {
			body = b
		}
	}
	if title.Text != "NOTE" || len(title.Words) != 1 || title.Words[0].Text != "NOTE" {
		t.Errorf("title words = %+v", title.Words)
	}
	if title.BBox != note.Words[0].Box {
		t.Errorf("title box = %+v, want word box %+v", title.BBox, note.Words[0].Box)
	}
	if body.Text != "This is body." || len(body.Words) != 3 {
		t.Errorf("body text %q words %+v", body.Text, body.Words)
	}
	wantBodyBox := idm.Rect{X0: 118, Y0: 620, X1: 190, Y1: 630}
	if body.BBox != wantBodyBox {
		t.Errorf("body box = %+v, want %+v", body.BBox, wantBodyBox)
	}
}

func TestMarkNoteProportionalBoxWithoutWords(t *testing.T) {
	note := para(1, "NOTE That is all.", 10, 90, 620, 240, 630)
	blocks := append(bodyLines(1, 740, 4), note)
	got := Mark(testDoc(1, blocks))
	for _, b := range got.Blocks {
		if b.Aside == nil || b.Aside.Role != "title" {
			continue
		}
		if b.BBox.X0 != note.BBox.X0 || b.BBox.X1 <= b.BBox.X0 || b.BBox.X1 >= note.BBox.X1 {
			t.Errorf("proportional title box = %+v", b.BBox)
		}
		return
	}
	t.Fatal("no note title")
}

func TestMarkContinuationFragmentConsecutiveKeepsParentID(t *testing.T) {
	p1 := []idm.Block{
		para(1, "Boxed idea heading", 12, 100, 200, 300, 212),
		para(1, "Fixture box body prose line one.", 10, 100, 185, 410, 195),
		para(1, "Fixture box body prose line two.", 10, 100, 170, 410, 180),
	}
	p2 := []idm.Block{
		para(2, "Continuation fixture body line one.", 10, 100, 700, 410, 710),
		para(2, "Continuation fixture body line two.", 10, 100, 685, 410, 695),
	}
	doc := testDoc(2, append(p1, p2...),
		paleBox(1, 90, 60, 420, 225),
		paleBox(2, 90, 675, 420, 725),
	)
	got := Mark(doc)
	parent := got.Blocks[0].Aside
	if parent == nil || parent.ID != "aside-1" || parent.Title != "Boxed idea heading" {
		t.Fatalf("parent aside = %+v", parent)
	}
	for i := 3; i < len(got.Blocks); i++ {
		a := got.Blocks[i].Aside
		if a == nil {
			t.Fatalf("continuation block %d has no aside", i)
		}
		if a.ID != parent.ID || a.Kind != parent.Kind || a.Title != parent.Title || a.Continued || a.Role != "body" {
			t.Errorf("continuation block %d aside = %+v, want parent %+v", i, a, parent)
		}
	}
}

func TestMarkContinuationFragmentNonConsecutiveGetsNewID(t *testing.T) {
	p1 := []idm.Block{
		para(1, "Boxed idea heading", 12, 100, 200, 300, 212),
		para(1, "Fixture box body prose line one.", 10, 100, 185, 410, 195),
		para(1, "Fixture box body prose line two.", 10, 100, 170, 410, 180),
	}
	interrupter := para(1, "A separate paragraph comes before the fragment.", 10, 72, 140, 500, 150)
	p2 := []idm.Block{
		para(2, "Continuation fixture body line one.", 10, 100, 700, 410, 710),
		para(2, "Continuation fixture body line two.", 10, 100, 685, 410, 695),
	}
	blocks := append(append(p1, interrupter), p2...)
	doc := testDoc(2, blocks,
		paleBox(1, 90, 60, 420, 225),
		paleBox(2, 90, 675, 420, 725),
	)
	got := Mark(doc)
	parent := got.Blocks[0].Aside
	if parent == nil || parent.ID != "aside-1" {
		t.Fatalf("parent aside = %+v", parent)
	}
	if got.Blocks[3].Aside != nil {
		t.Errorf("interrupter unexpectedly got aside %+v", got.Blocks[3].Aside)
	}
	for i := 4; i < len(got.Blocks); i++ {
		a := got.Blocks[i].Aside
		if a == nil {
			t.Fatalf("fragment block %d has no aside", i)
		}
		if a.ID == parent.ID || a.ID != "aside-2" || a.Kind != "sidebar" ||
			a.Title != "" || !a.Continued || a.Role != "body" {
			t.Errorf("fragment block %d aside = %+v", i, a)
		}
	}
}

func TestMarkExcludesBoxWithTableAndNoTitle(t *testing.T) {
	table := idm.Block{
		Kind: idm.KindTable, Page: 1,
		BBox:  idm.Rect{X0: 100, Y0: 480, X1: 400, Y1: 500},
		Table: &idm.TableGrid{Cells: [][]string{{"a", "b"}}},
	}
	body := para(1, "A plain paragraph sits inside the box under the table.", 10, 100, 465, 400, 475)
	doc := testDoc(1, []idm.Block{table, body}, paleBox(1, 90, 455, 420, 510))
	got := Mark(doc)
	for _, b := range got.Blocks {
		if b.Aside != nil {
			t.Errorf("table box got aside %+v", b.Aside)
		}
	}
}

func TestMarkExcludesBoxWithFigure(t *testing.T) {
	fig := idm.Block{
		Kind: idm.KindFigure, Page: 1,
		BBox: idm.Rect{X0: 120, Y0: 475, X1: 260, Y1: 510},
	}
	title := para(1, "Box with a figure", 12, 100, 515, 300, 526)
	body := para(1, "A plain paragraph sits inside the box under the title.", 10, 100, 465, 400, 475)
	doc := testDoc(1, []idm.Block{title, fig, body}, paleBox(1, 90, 455, 420, 535))
	got := Mark(doc)
	for _, b := range got.Blocks {
		if b.Aside != nil {
			t.Errorf("figure box got aside %+v", b.Aside)
		}
	}
}

func TestMarkExcludesMonoOnlyPanel(t *testing.T) {
	blocks := []idm.Block{
		{Kind: idm.KindParagraph, Text: "x = 1", Page: 1, Mono: true, FontSize: 8, BBox: idm.Rect{X0: 100, Y0: 500, X1: 200, Y1: 508}},
		{Kind: idm.KindParagraph, Text: "y = 2", Page: 1, Mono: true, FontSize: 8, BBox: idm.Rect{X0: 100, Y0: 486, X1: 200, Y1: 494}},
	}
	got := Mark(testDoc(1, blocks, paleBox(1, 90, 475, 400, 515)))
	for _, b := range got.Blocks {
		if b.Aside != nil {
			t.Errorf("mono panel got aside %+v", b.Aside)
		}
	}
}

func TestMarkExcludesNearWhiteFullSlideBackground(t *testing.T) {
	blocks := []idm.Block{
		para(1, "A title on a near-white slide background.", 14, 100, 500, 400, 514),
		para(1, "A second body line on the same slide.", 12, 100, 480, 400, 492),
	}
	bg := idm.Graphic{
		Page: 1, Kind: idm.GraphicPath,
		BBox:     idm.Rect{X0: 20, Y0: 40, X1: 590, Y1: 750},
		Segments: 4, Filled: true,
		Fill: [3]uint8{252, 252, 252},
	}
	got := Mark(testDoc(1, blocks, bg))
	for _, b := range got.Blocks {
		if b.Aside != nil {
			t.Errorf("near-white background got aside %+v", b.Aside)
		}
	}
}

func TestMarkIgnoresIndentedNoteLessBlock(t *testing.T) {
	blocks := append(bodyLines(1, 740, 4),
		para(1, "Readers should remember this indented aside without a label.", 10, 90, 620, 440, 630),
	)
	got := Mark(testDoc(1, blocks))
	for _, b := range got.Blocks {
		if b.Aside != nil {
			t.Errorf("unlabeled indented block got aside %+v", b.Aside)
		}
	}
}

func TestMarkBoxMemberMustBeMostlyInside(t *testing.T) {
	blocks := []idm.Block{
		para(1, "Fixture box title", 12, 100, 500, 300, 512),
		para(1, "Fixture box body line one.", 10, 100, 485, 400, 495),
		para(1, "Fixture box body line two.", 10, 100, 470, 400, 480),
		// Only the top half of this block lies inside the box.
		para(1, "Partly overlapping outside paragraph.", 10, 100, 440, 400, 480),
	}
	got := Mark(testDoc(1, blocks, paleBox(1, 90, 460, 420, 525)))
	for i := 0; i < 3; i++ {
		if got.Blocks[i].Aside == nil {
			t.Errorf("inside block %d has no aside", i)
		}
	}
	if got.Blocks[3].Aside != nil {
		t.Errorf("partly outside block was pulled into the aside: %+v", got.Blocks[3].Aside)
	}
}

func TestMarkNarrowNonSummaryBoxRejected(t *testing.T) {
	blocks := bodyLines(1, 740, 4)
	blocks = append(blocks,
		para(1, "Narrow fixture title", 12, 100, 380, 300, 392),
		para(1, "Narrow fixture body line one.", 10, 100, 360, 400, 370),
		para(1, "Narrow fixture body line two.", 10, 100, 345, 400, 355),
	)
	// 320 pt is narrower than 0.85 of the 468 pt prose column, but wide
	// enough for layout.PaleBoxes to report it.
	got := Mark(testDoc(1, blocks, paleBox(1, 90, 330, 410, 400)))
	for i, b := range got.Blocks {
		if b.Aside != nil {
			t.Errorf("narrow box block %d got aside %+v", i, b.Aside)
		}
	}
}

func TestMarkNoteRunStopsAtLargeGap(t *testing.T) {
	after := para(1, "A paragraph sits well below the note.", 10, 90, 590, 430, 600)
	blocks := append(bodyLines(1, 740, 4), para(1, "NOTE A short fixture note.", 10, 90, 620, 350, 630), after)
	got := Mark(testDoc(1, blocks))
	noteMembers := 0
	for _, b := range got.Blocks {
		if b.Text == after.Text {
			if b.Aside != nil {
				t.Errorf("large-gap paragraph joined the note: %+v", b.Aside)
			}
			continue
		}
		if b.Aside != nil && b.Aside.Kind == "note" {
			noteMembers++
		}
	}
	if noteMembers != 2 {
		t.Errorf("note members = %d, want title+body only", noteMembers)
	}
}

func TestMarkNoteRunStopsAtCaptionLine(t *testing.T) {
	for _, prefix := range []string{"Listing 7.7", "Figure 2.1", "Table 2.1"} {
		t.Run(prefix, func(t *testing.T) {
			caption := para(1, prefix+" Synthetic fixture caption", 10, 90, 605, 430, 615)
			blocks := append(bodyLines(1, 740, 4), para(1, "NOTE A short fixture note.", 10, 90, 620, 350, 630), caption)
			got := Mark(testDoc(1, blocks))
			for _, b := range got.Blocks {
				if b.Text == caption.Text && b.Aside != nil {
					t.Errorf("caption line joined the note: %+v", b.Aside)
				}
			}
		})
	}
}

func TestMarkExcludesBulletOnlyBox(t *testing.T) {
	blocks := []idm.Block{
		para(1, "• Fixture bullet heading", 12, 100, 500, 300, 512),
		para(1, "• Fixture bullet line with enough text to keep body size at ten.", 10, 100, 485, 400, 495),
	}
	got := Mark(testDoc(1, blocks, paleBox(1, 90, 470, 420, 525)))
	for i, b := range got.Blocks {
		if b.Aside != nil {
			t.Errorf("bullet-only box block %d got aside %+v", i, b.Aside)
		}
	}
}

func TestMarkTableMemberExcludesContinuationCandidate(t *testing.T) {
	blocks := []idm.Block{
		para(1, "Earlier boxed heading", 12, 100, 95, 300, 107),
		para(1, "Earlier box body line one.", 10, 100, 80, 410, 90),
		para(1, "Earlier box body line two.", 10, 100, 65, 410, 75),
		para(2, "Continuation fixture body line one.", 10, 100, 735, 410, 745),
		para(2, "Continuation fixture body line two.", 10, 100, 720, 410, 730),
		{
			Kind: idm.KindTable, Page: 2,
			BBox:  idm.Rect{X0: 100, Y0: 690, X1: 400, Y1: 710},
			Table: &idm.TableGrid{Cells: [][]string{{"a", "b"}}},
		},
	}
	doc := testDoc(2, blocks,
		paleBox(1, 90, 40, 420, 110),
		paleBox(2, 90, 680, 420, 750),
	)
	got := Mark(doc)
	if got.Blocks[0].Aside == nil || got.Blocks[0].Aside.ID != "aside-1" {
		t.Fatalf("parent box was not accepted: %+v", got.Blocks[0].Aside)
	}
	for i := 3; i < 6; i++ {
		if got.Blocks[i].Aside != nil {
			t.Errorf("table-containing continuation block %d got aside %+v", i, got.Blocks[i].Aside)
		}
	}
}

func TestMarkRejectsUnrelatedUntitledBoxAfterProse(t *testing.T) {
	blocks := []idm.Block{
		para(1, "Earlier boxed heading", 12, 100, 95, 300, 107),
		para(1, "Earlier box body line one.", 10, 100, 80, 520, 90),
		para(1, "Earlier box body line two.", 10, 100, 65, 520, 75),
	}
	blocks = append(blocks, bodyLines(2, 740, 4)...)
	blocks = append(blocks, para(3, "Unrelated box line one.", 10, 100, 735, 520, 745))
	blocks = append(blocks, para(3, "Unrelated box line two.", 10, 100, 720, 520, 730))
	doc := testDoc(3, blocks,
		paleBox(1, 90, 40, 540, 110),
		paleBox(3, 90, 680, 540, 750),
	)
	got := Mark(doc)
	if got.Blocks[0].Aside == nil || got.Blocks[0].Aside.Title != "Earlier boxed heading" {
		t.Fatalf("parent box was not accepted: %+v", got.Blocks[0].Aside)
	}
	for i := 7; i < len(got.Blocks); i++ {
		if got.Blocks[i].Aside != nil {
			t.Errorf("unrelated untitled box block %d got aside %+v", i, got.Blocks[i].Aside)
		}
	}
}

func TestMarkRejectsContinuationAfterRejectedPaleBox(t *testing.T) {
	blocks := []idm.Block{
		// An untitled box on page 1 with nothing before it is rejected.
		para(1, "Untitled box body line one.", 10, 100, 80, 410, 90),
		para(1, "Untitled box body line two.", 10, 100, 65, 410, 75),
		// A matching fragment on page 2 must not find a parent.
		para(2, "Later untitled body line one.", 10, 100, 735, 410, 745),
		para(2, "Later untitled body line two.", 10, 100, 720, 410, 730),
	}
	doc := testDoc(2, blocks,
		paleBox(1, 90, 40, 420, 110),
		paleBox(2, 90, 680, 420, 750),
	)
	got := Mark(doc)
	for i, b := range got.Blocks {
		if b.Aside != nil {
			t.Errorf("block %d got aside %+v", i, b.Aside)
		}
	}
}

func TestMarkSeparateTitledBoxFollowingTitledBoxKeepsOwnID(t *testing.T) {
	blocks := []idm.Block{
		para(1, "First boxed heading", 12, 100, 95, 300, 107),
		para(1, "First box body line one.", 10, 100, 80, 410, 90),
		para(1, "First box body line two.", 10, 100, 65, 410, 75),
		para(2, "Second boxed heading", 12, 100, 735, 300, 747),
		para(2, "Second box body line one.", 10, 100, 720, 410, 730),
		para(2, "Second box body line two.", 10, 100, 705, 410, 715),
	}
	doc := testDoc(2, blocks,
		paleBox(1, 90, 40, 420, 110),
		paleBox(2, 90, 680, 420, 750),
	)
	got := Mark(doc)
	first := got.Blocks[0].Aside
	second := got.Blocks[3].Aside
	if first == nil || second == nil {
		t.Fatalf("missing asides: first %+v second %+v", first, second)
	}
	if first.ID != "aside-1" || first.Title != "First boxed heading" {
		t.Errorf("first aside = %+v", first)
	}
	if second.ID != "aside-2" || second.Title != "Second boxed heading" || second.Kind != "sidebar" || second.Continued {
		t.Errorf("second aside = %+v", second)
	}
	if second.Role != "title" {
		t.Errorf("second title role = %q", second.Role)
	}
}

func TestMarkRejectsUntitledFragmentWhenParentNotAtPageBottom(t *testing.T) {
	blocks := []idm.Block{
		// The page-1 box ends mid-page, so it cannot be split by a page break.
		para(1, "Mid-page heading", 12, 100, 440, 300, 452),
		para(1, "Mid-page body line one.", 10, 100, 425, 410, 435),
		para(1, "Mid-page body line two.", 10, 100, 410, 410, 420),
		para(2, "Untitled continuation-like line one.", 10, 100, 735, 410, 745),
		para(2, "Untitled continuation-like line two.", 10, 100, 720, 410, 730),
	}
	doc := testDoc(2, blocks,
		paleBox(1, 90, 400, 420, 470),
		paleBox(2, 90, 680, 420, 750),
	)
	got := Mark(doc)
	if got.Blocks[0].Aside == nil {
		t.Fatal("page-1 titled box should still be accepted")
	}
	for i := 3; i < len(got.Blocks); i++ {
		if got.Blocks[i].Aside != nil {
			t.Errorf("block %d got aside %+v", i, got.Blocks[i].Aside)
		}
	}
}

func TestMarkFragmentAfterPageTopFigureGetsNewID(t *testing.T) {
	blocks := []idm.Block{
		para(1, "Earlier boxed heading", 12, 100, 95, 300, 107),
		para(1, "Earlier box body line one.", 10, 100, 80, 410, 90),
		para(1, "Earlier box body line two.", 10, 100, 65, 410, 75),
		// A non-furniture figure sits above the fragment on page 2.
		{Kind: idm.KindFigure, Page: 2, BBox: idm.Rect{X0: 100, Y0: 710, X1: 400, Y1: 770}},
		para(2, "Fragment body line one.", 10, 100, 680, 410, 690),
		para(2, "Fragment body line two.", 10, 100, 665, 410, 675),
	}
	doc := testDoc(2, blocks,
		paleBox(1, 90, 40, 420, 110),
		paleBox(2, 90, 640, 420, 700),
	)
	got := Mark(doc)
	parent := got.Blocks[0].Aside
	if parent == nil || parent.ID != "aside-1" || parent.Title != "Earlier boxed heading" {
		t.Fatalf("parent aside = %+v", parent)
	}
	if got.Blocks[3].Aside != nil {
		t.Errorf("figure unexpectedly got aside %+v", got.Blocks[3].Aside)
	}
	for i := 4; i < 6; i++ {
		a := got.Blocks[i].Aside
		if a == nil {
			t.Fatalf("fragment block %d was dropped", i)
		}
		if a.ID == parent.ID || a.ID != "aside-2" || a.Kind != "sidebar" ||
			a.Title != "" || !a.Continued || a.Role != "body" {
			t.Errorf("fragment block %d aside = %+v", i, a)
		}
	}
}

func TestMarkFragmentAfterRunningHeadKeepsParentID(t *testing.T) {
	blocks := []idm.Block{
		para(1, "Earlier boxed heading", 12, 100, 95, 300, 107),
		para(1, "Earlier box body line one.", 10, 100, 80, 410, 90),
		para(1, "Earlier box body line two.", 10, 100, 65, 410, 75),
		// Only a running head (furniture) sits above the fragment on page 2.
		{Kind: idm.KindHeader, Page: 2, Text: "Running head", BBox: idm.Rect{X0: 200, Y0: 740, X1: 320, Y1: 750}, FontSize: 8},
		para(2, "Fragment body line one.", 10, 100, 680, 410, 690),
		para(2, "Fragment body line two.", 10, 100, 665, 410, 675),
	}
	doc := testDoc(2, blocks,
		paleBox(1, 90, 40, 420, 110),
		paleBox(2, 90, 640, 420, 700),
	)
	got := Mark(doc)
	parent := got.Blocks[0].Aside
	if parent == nil || parent.ID != "aside-1" {
		t.Fatalf("parent aside = %+v", parent)
	}
	if got.Blocks[3].Aside != nil {
		t.Errorf("running head unexpectedly got aside %+v", got.Blocks[3].Aside)
	}
	for i := 4; i < 6; i++ {
		a := got.Blocks[i].Aside
		if a == nil {
			t.Fatalf("fragment block %d has no aside", i)
		}
		if a.ID != parent.ID || a.Kind != parent.Kind || a.Title != parent.Title ||
			a.Continued || a.Role != "body" {
			t.Errorf("fragment block %d aside = %+v, want parent %+v", i, a, parent)
		}
	}
}

func TestMarkNearestPrecedingPaleBoxMustBeParent(t *testing.T) {
	blocks := []idm.Block{
		para(1, "Earlier boxed heading", 12, 100, 160, 300, 172),
		para(1, "Earlier box body line one.", 10, 100, 145, 410, 155),
		para(1, "Earlier box body line two.", 10, 100, 130, 410, 140),
		// A rejected mono-only pale panel sits after the accepted box on page 1.
		{Kind: idm.KindParagraph, Text: "m = 1", Page: 1, Mono: true, FontSize: 8, BBox: idm.Rect{X0: 100, Y0: 70, X1: 200, Y1: 78}},
		{Kind: idm.KindParagraph, Text: "m = 2", Page: 1, Mono: true, FontSize: 8, BBox: idm.Rect{X0: 100, Y0: 55, X1: 200, Y1: 63}},
		para(2, "Fragment body line one.", 10, 100, 735, 410, 745),
		para(2, "Fragment body line two.", 10, 100, 720, 410, 730),
	}
	doc := testDoc(2, blocks,
		paleBox(1, 90, 110, 420, 180),
		paleBox(1, 90, 45, 420, 90),
		paleBox(2, 90, 680, 420, 750),
	)
	got := Mark(doc)
	if got.Blocks[0].Aside == nil {
		t.Fatal("first box should be accepted")
	}
	for i := 5; i < len(got.Blocks); i++ {
		if got.Blocks[i].Aside != nil {
			t.Errorf("block %d got aside %+v", i, got.Blocks[i].Aside)
		}
	}
}

func TestMarkOversizedBoxTitleRejected(t *testing.T) {
	blocks := []idm.Block{
		para(1, "Oversized display heading", 20, 100, 500, 400, 520),
		para(1, "Fixture box body line one with enough words to keep the document body size at ten points.", 10, 100, 475, 400, 485),
		para(1, "Fixture box body line two with enough words to keep the document body size at ten points.", 10, 100, 460, 400, 470),
	}
	got := Mark(testDoc(1, blocks, paleBox(1, 90, 450, 420, 530)))
	for i, b := range got.Blocks {
		if b.Aside != nil {
			t.Errorf("oversized-title box block %d got aside %+v", i, b.Aside)
		}
	}
}

func TestMarkSummaryLabelCapExemptionIsExact(t *testing.T) {
	body := func(y float64) idm.Block {
		return para(1, "Fixture box body line with enough words to keep the document body size at ten points.", 10, 100, y, 400, y+10)
	}
	exact := []idm.Block{
		para(1, "This chapter covers", 12.5, 100, 500, 400, 512.5),
		body(475), body(460),
	}
	got := Mark(testDoc(1, exact, paleBox(1, 90, 450, 420, 530)))
	if a := got.Blocks[0].Aside; a == nil || a.Kind != "summary" || a.Role != "title" {
		t.Fatalf("exact summary label over the cap: aside = %+v, want summary title", a)
	}

	longer := []idm.Block{
		para(1, "This chapter covers and much more", 20, 100, 500, 400, 520),
		body(475), body(460),
	}
	got = Mark(testDoc(1, longer, paleBox(1, 90, 450, 420, 530)))
	for i, b := range got.Blocks {
		if b.Aside != nil {
			t.Errorf("oversized heading starting with the label: block %d got aside %+v", i, b.Aside)
		}
	}
}
