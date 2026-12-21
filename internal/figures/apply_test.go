package figures

import (
	"strings"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

func testImage(mediaType string, data string) *idm.Image {
	return &idm.Image{Data: []byte(data), MediaType: mediaType, PixelWidth: 10, PixelHeight: 10}
}

func applyTestDoc(blocks ...idm.Block) idm.Document {
	return idm.Document{
		Meta: idm.Metadata{Language: "en"},
		Pages: []idm.Page{{
			Number: 1, Width: 612, Height: 792,
			Box:        idm.Rect{X0: 0, Y0: 0, X1: 612, Y1: 792},
			Provenance: idm.ProvenanceDigital,
		}},
		Blocks: blocks,
	}
}

func textBlock(text string, column int) idm.Block {
	return idm.Block{
		Kind:       idm.KindParagraph,
		Text:       text,
		Page:       1,
		BBox:       idm.Rect{X0: 10 + float64(column)*100, Y0: 100, X1: 190 + float64(column)*100, Y1: 112},
		Confidence: 0.9,
		FontSize:   10,
		Column:     column,
	}
}

func imageBlock(img *idm.Image, column int, bbox idm.Rect) idm.Block {
	return idm.Block{
		Kind:       idm.KindFigure,
		Page:       1,
		BBox:       bbox,
		Confidence: 0.8,
		Image:      img,
		Column:     column,
	}
}

func assertValid(t *testing.T, doc idm.Document) {
	t.Helper()
	if err := doc.Validate(); err != nil {
		t.Fatalf("Apply output does not validate: %v", err)
	}
}

func TestApplyPreconditionAndNoOps(t *testing.T) {
	doc := applyTestDoc(textBlock("body", 0), textBlock("Figure 1. One", 0))
	region := Region{
		Page: 1, BBox: idm.Rect{X0: 0, Y0: 0, X1: 612, Y1: 792},
		Caption: []int{1}, PassThrough: -1,
	}

	got := Apply(doc, []Region{region}, nil)
	if len(got.Blocks) != len(doc.Blocks) {
		t.Fatalf("mismatched images changed blocks: %+v", got.Blocks)
	}

	got = Apply(doc, nil, nil)
	if len(got.Blocks) != len(doc.Blocks) {
		t.Fatalf("empty regions changed blocks: %+v", got.Blocks)
	}

	got = Apply(doc, []Region{region}, []*idm.Image{nil})
	if len(got.Blocks) != len(doc.Blocks) {
		t.Fatalf("nil rendered image changed blocks: %+v", got.Blocks)
	}

	empty := Apply(doc, []Region{{Page: 1, BBox: region.BBox, PassThrough: -1}}, []*idm.Image{testImage("image/png", "x")})
	if len(empty.Blocks) != len(doc.Blocks) {
		t.Fatalf("memberless region changed blocks: %+v", empty.Blocks)
	}
}

func TestApplyPassThroughKeepsOriginalBlock(t *testing.T) {
	originalImg := testImage("image/png", "original")
	otherImg := testImage("image/png", "other")
	origBBox := idm.Rect{X0: 102, Y0: 360, X1: 400, Y1: 611}
	doc := applyTestDoc(
		textBlock("intro", 0),
		textBlock("User input", 0),
		imageBlock(originalImg, 3, origBBox),
		textBlock("Figure 1.2", 0),
		imageBlock(otherImg, 0, idm.Rect{X0: 10, Y0: 10, X1: 50, Y1: 50}),
		textBlock("Model output", 0),
		textBlock("outro", 0),
	)
	region := Region{
		Page:        1,
		BBox:        idm.Rect{X0: 100, Y0: 350, X1: 405, Y1: 615},
		Caption:     []int{3},
		Labels:      []int{5, 1},
		Images:      []int{2, 4},
		PassThrough: 2,
		Raster:      true,
	}
	rendered := []*idm.Image{nil}
	out := Apply(doc, []Region{region}, rendered)

	if len(out.Blocks) != 3 {
		t.Fatalf("blocks = %d, want 3: %+v", len(out.Blocks), out.Blocks)
	}
	if out.Blocks[0].Text != "intro" || out.Blocks[2].Text != "outro" {
		t.Fatalf("surrounding blocks changed: %+v", out.Blocks)
	}
	kept := out.Blocks[1]
	if kept.Kind != idm.KindFigure || kept.Page != 1 || kept.BBox != origBBox {
		t.Errorf("kept block = %+v, want original kind/page/bbox", kept)
	}
	if kept.Image != originalImg || kept.Confidence != 0.8 || kept.Column != 3 {
		t.Errorf("kept block lost original image/confidence/column: %+v", kept)
	}
	if kept.Text != "Figure 1.2" {
		t.Errorf("Text = %q, want %q", kept.Text, "Figure 1.2")
	}
	if kept.Alt != "User input Model output" {
		t.Errorf("Alt = %q, want labels in block order", kept.Alt)
	}
	if kept.Cover {
		t.Errorf("PassThrough unexpectedly set Cover")
	}
	assertValid(t, out)
}

func TestApplyNilImageLeavesRegionUntouched(t *testing.T) {
	doc := applyTestDoc(
		textBlock("kept one", 0),
		textBlock("Figure 1. Skipped", 0),
		textBlock("kept two", 0),
		textBlock("other label", 0),
		textBlock("Figure 2. Applied", 0),
	)
	regions := []Region{
		{
			Page: 1, BBox: idm.Rect{X0: 10, Y0: 10, X1: 200, Y1: 100},
			Caption: []int{1}, Labels: []int{0}, PassThrough: -1,
		},
		{
			Page: 1, BBox: idm.Rect{X0: 210, Y0: 10, X1: 400, Y1: 100},
			Caption: []int{4}, Labels: []int{3}, PassThrough: -1,
		},
	}
	img := testImage("image/png", "applied")
	out := Apply(doc, regions, []*idm.Image{nil, img})

	if len(out.Blocks) != 4 {
		t.Fatalf("blocks = %d, want 4: %+v", len(out.Blocks), out.Blocks)
	}
	if out.Blocks[0].Text != "kept one" || out.Blocks[1].Text != "Figure 1. Skipped" ||
		out.Blocks[2].Text != "kept two" {
		t.Fatalf("nil-image region was not left untouched: %+v", out.Blocks)
	}
	// The second region still applies despite the earlier untouched region.
	if out.Blocks[3].Kind != idm.KindFigure || out.Blocks[3].Text != "Figure 2. Applied" {
		t.Fatalf("second region did not apply: %+v", out.Blocks)
	}
	if out.Blocks[3].Alt != "other label" || out.Blocks[3].Confidence != 1 {
		t.Errorf("second figure fields wrong: %+v", out.Blocks[3])
	}
	assertValid(t, out)
}

func TestApplyEmitsFigureAtLowestMemberIndex(t *testing.T) {
	oldImg := testImage("image/png", "old")
	doc := applyTestDoc(
		textBlock("We study self-attention models.", 0),
		textBlock("1) Data", 3),
		textBlock("2) Attention mechanism", 1),
		textBlock("Outro text.", 0),
		imageBlock(oldImg, 0, idm.Rect{X0: 50, Y0: 50, X1: 60, Y1: 60}),
		textBlock("Figure 1.4: A self-", 0), // index 5, caption line 1
		textBlock("attention model.", 2),    // index 6, caption line 2
		textBlock("User input", 0),          // index 7, label
	)
	regionBox := idm.Rect{X0: 40, Y0: 300, X1: 420, Y1: 610}
	region := Region{
		Page:        1,
		BBox:        regionBox,
		Caption:     []int{5, 6},
		Labels:      []int{7, 2, 1},
		Images:      []int{4},
		PassThrough: -1,
	}
	img := testImage("image/png", "rendered")
	out := Apply(doc, []Region{region}, []*idm.Image{img})

	if len(out.Blocks) != 3 {
		t.Fatalf("blocks = %d, want 3 (intro, figure, outro): %+v", len(out.Blocks), out.Blocks)
	}
	if out.Blocks[0].Text != "We study self-attention models." || out.Blocks[2].Text != "Outro text." {
		t.Fatalf("surrounding blocks wrong: %+v", out.Blocks)
	}
	fig := out.Blocks[1]
	if fig.Kind != idm.KindFigure || fig.Page != 1 || fig.BBox != regionBox {
		t.Errorf("figure header = %+v, want page 1 and region bbox", fig)
	}
	if fig.Confidence != 1 || fig.Image != img {
		t.Errorf("figure confidence/image = %v / %p, want 1 / %p", fig.Confidence, fig.Image, img)
	}
	if fig.Text != "Figure 1.4: A self-attention model." {
		t.Errorf("Text = %q, want hyphen kept by document evidence", fig.Text)
	}
	if fig.Alt != "1) Data 2) Attention mechanism User input" {
		t.Errorf("Alt = %q, want labels joined in block order", fig.Alt)
	}
	if fig.Cover {
		t.Errorf("normal region set Cover")
	}
	if fig.Column != 3 {
		t.Errorf("Column = %d, want lowest member's column 3", fig.Column)
	}
	if fig.Words != nil || fig.Spans != nil {
		t.Errorf("figure carries Words/Spans: %+v", fig)
	}
	assertValid(t, out)
}

func TestApplyCoverDropsTextAndAlt(t *testing.T) {
	doc := applyTestDoc(
		textBlock("SCRATCH", 0),
		textBlock("FROM", 1),
		textBlock("BUILD A", 0),
		imageBlock(testImage("image/png", "page image"), 0, idm.Rect{X0: 10, Y0: 10, X1: 100, Y1: 100}),
	)
	cover := testImage("image/jpeg", "cover")
	page := doc.Pages[0].Box
	region := Region{
		Page:        1,
		BBox:        page,
		Caption:     []int{0},
		Labels:      []int{1, 2},
		Images:      []int{3},
		PassThrough: -1,
		Raster:      true,
		Cover:       true,
	}
	out := Apply(doc, []Region{region}, []*idm.Image{cover})

	if len(out.Blocks) != 1 {
		t.Fatalf("blocks = %d, want 1: %+v", len(out.Blocks), out.Blocks)
	}
	fig := out.Blocks[0]
	if fig.Kind != idm.KindFigure || !fig.Cover || fig.Image != cover {
		t.Errorf("cover figure = %+v, want KindFigure with Cover and rendered image", fig)
	}
	if fig.Text != "" || fig.Alt != "" {
		t.Errorf("cover Text/Alt = %q/%q, want both empty", fig.Text, fig.Alt)
	}
	if fig.BBox != page || fig.Confidence != 1 || fig.Words != nil || fig.Spans != nil {
		t.Errorf("cover figure fields wrong: %+v", fig)
	}
	assertValid(t, out)
}

func TestApplyOverlappingRegionsFirstWins(t *testing.T) {
	t.Run("later region sharing a caption line is skipped entirely", func(t *testing.T) {
		doc := applyTestDoc(
			textBlock("intro", 0),
			textBlock("first label", 1),
			textBlock("first caption", 0),
			imageBlock(testImage("image/png", "first"), 0, idm.Rect{X0: 10, Y0: 10, X1: 40, Y1: 40}),
			textBlock("second unique label", 0),
			textBlock("second caption", 0),
		)
		firstImg := testImage("image/png", "rendered first")
		secondImg := testImage("image/png", "rendered second")
		regions := []Region{
			{
				Page: 1, BBox: idm.Rect{X0: 1, Y0: 2, X1: 300, Y1: 200},
				Caption: []int{2}, Labels: []int{1}, Images: []int{3}, PassThrough: -1,
			},
			{
				Page: 1, BBox: idm.Rect{X0: 10, Y0: 20, X1: 400, Y1: 300},
				Caption: []int{2, 5}, Labels: []int{4}, PassThrough: -1,
			},
		}
		out := Apply(doc, regions, []*idm.Image{firstImg, secondImg})

		if len(out.Blocks) != 4 {
			t.Fatalf("blocks = %d, want 4: %+v", len(out.Blocks), out.Blocks)
		}
		if out.Blocks[0].Text != "intro" {
			t.Errorf("block 0 = %+v, want intro", out.Blocks[0])
		}
		if out.Blocks[1].Kind != idm.KindFigure || out.Blocks[1].Image != firstImg {
			t.Errorf("first region did not win: %+v", out.Blocks[1])
		}
		if out.Blocks[2].Text != "second unique label" || out.Blocks[3].Text != "second caption" {
			t.Errorf("skipped region dropped its members: %+v", out.Blocks[2:])
		}
		assertValid(t, out)
	})

	t.Run("untouched nil-image region still claims its members", func(t *testing.T) {
		doc := applyTestDoc(
			textBlock("label", 0),
			textBlock("Figure 1.1", 0),
		)
		regions := []Region{
			{
				Page: 1, BBox: idm.Rect{X0: 1, Y0: 2, X1: 300, Y1: 200},
				Caption: []int{1}, Labels: []int{0}, PassThrough: -1,
			},
			{
				Page: 1, BBox: idm.Rect{X0: 5, Y0: 6, X1: 310, Y1: 210},
				Caption: []int{1}, Labels: []int{0}, PassThrough: -1,
			},
		}
		out := Apply(doc, regions, []*idm.Image{nil, testImage("image/png", "second")})
		if len(out.Blocks) != len(doc.Blocks) {
			t.Fatalf("overlapping second region was applied: %+v", out.Blocks)
		}
		for i := range doc.Blocks {
			if out.Blocks[i].Text != doc.Blocks[i].Text || out.Blocks[i].Kind != doc.Blocks[i].Kind {
				t.Errorf("block %d changed: %+v", i, out.Blocks[i])
			}
		}
	})

	t.Run("duplicate indexes within one region are deduplicated", func(t *testing.T) {
		doc := applyTestDoc(
			textBlock("label", 0),
			textBlock("Figure 1.2", 0),
		)
		region := Region{
			Page: 1, BBox: idm.Rect{X0: 1, Y0: 2, X1: 300, Y1: 200},
			Caption: []int{1, 1}, Labels: []int{0, 0}, PassThrough: -1,
		}
		out := Apply(doc, []Region{region}, []*idm.Image{testImage("image/png", "fig")})
		if len(out.Blocks) != 1 {
			t.Fatalf("blocks = %d, want 1 figure: %+v", len(out.Blocks), out.Blocks)
		}
		if out.Blocks[0].Text != "Figure 1.2" {
			t.Errorf("Text = %q, want one copy of the caption", out.Blocks[0].Text)
		}
		if out.Blocks[0].Alt != "label" {
			t.Errorf("Alt = %q, want one copy of the label", out.Blocks[0].Alt)
		}
		assertValid(t, out)
	})
}

func TestApplyAltTruncation(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "short text unchanged",
			in:   "1) Data 2) Attention mechanism",
			want: "1) Data 2) Attention mechanism",
		},
		{
			name: "exactly 250 runes unchanged",
			in:   strings.Repeat("a", 250),
			want: strings.Repeat("a", 250),
		},
		{
			name: "unbroken 251 runes hard cut",
			in:   strings.Repeat("a", 251),
			want: strings.Repeat("a", 250),
		},
		{
			name: "cut at last space within 250",
			in:   strings.Repeat("a", 240) + " bcdefghijklmnop",
			want: strings.Repeat("a", 240),
		},
		{
			name: "space at rune 250 cuts there",
			in:   strings.Repeat("a", 249) + " " + strings.Repeat("b", 10),
			want: strings.Repeat("a", 249),
		},
		{
			name: "multibyte runes counted as runes",
			in:   strings.Repeat("é", 260),
			want: strings.Repeat("é", 250),
		},
		{
			name: "multibyte with spaces cuts at rune boundary",
			in:   strings.Repeat("é", 200) + " " + strings.Repeat("ü", 100),
			want: strings.Repeat("é", 200),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := truncateAlt(tt.in)
			if got != tt.want {
				t.Errorf("truncateAlt len=%d, want len=%d", len([]rune(got)), len([]rune(tt.want)))
			}
			if n := len([]rune(got)); n > altMaxRunes {
				t.Errorf("truncateAlt returned %d runes, max %d", n, altMaxRunes)
			}
		})
	}
}

func TestApplyTruncatesLabelAlt(t *testing.T) {
	longLabel := strings.Repeat("word ", 60) + "tail"
	doc := applyTestDoc(
		textBlock(longLabel, 0),
		textBlock("Figure 3. Long", 0),
	)
	region := Region{
		Page: 1, BBox: idm.Rect{X0: 1, Y0: 2, X1: 300, Y1: 200},
		Caption: []int{1}, Labels: []int{0}, PassThrough: -1,
	}
	out := Apply(doc, []Region{region}, []*idm.Image{testImage("image/png", "fig")})
	if len(out.Blocks) != 1 {
		t.Fatalf("blocks = %d, want 1", len(out.Blocks))
	}
	alt := out.Blocks[0].Alt
	want := strings.Repeat("word ", 49) + "word"
	if alt != want {
		t.Errorf("Alt = %q (%d runes), want exact cut %q (%d runes)",
			alt, len([]rune(alt)), want, len([]rune(want)))
	}
	assertValid(t, out)
}

func captionBlock(text string, spans []idm.Span) idm.Block {
	b := textBlock(text, 0)
	b.Spans = spans
	return b
}

func TestApplyKeepsCaptionSpansWithHyphenJoin(t *testing.T) {
	doc := applyTestDoc(
		textBlock("The lantern-glow festival lit the quiet harbor.", 0), // 0: hyphen evidence
		captionBlock("Figure 1. The lantern-", []idm.Span{
			{Text: "Figure 1. The "},
			{Text: "lantern-", Italic: true},
		}), // 1
		captionBlock("glow model.", []idm.Span{
			{Text: "glow", Bold: true, Sub: true},
			{Text: " model."},
		}), // 2
		textBlock("A label", 0), // 3
	)
	region := Region{
		Page: 1, BBox: idm.Rect{X0: 10, Y0: 10, X1: 400, Y1: 200},
		Caption: []int{1, 2}, Labels: []int{3}, PassThrough: -1,
	}
	out := Apply(doc, []Region{region}, []*idm.Image{testImage("image/png", "fig")})
	assertValid(t, out)

	if len(out.Blocks) != 2 {
		t.Fatalf("blocks = %d, want evidence + figure: %+v", len(out.Blocks), out.Blocks)
	}
	fig := out.Blocks[1]
	if fig.Kind != idm.KindFigure {
		t.Fatalf("block 1 = %+v, want figure", fig)
	}
	if want := "Figure 1. The lantern-glow model."; fig.Text != want {
		t.Errorf("Text = %q, want %q", fig.Text, want)
	}
	wantSpans := []idm.Span{
		{Text: "Figure 1. The "},
		{Text: "lantern-", Italic: true},
		{Text: "glow", Bold: true, Sub: true},
		{Text: " model."},
	}
	if len(fig.Spans) != len(wantSpans) {
		t.Fatalf("Spans = %+v, want %+v", fig.Spans, wantSpans)
	}
	for i := range wantSpans {
		if fig.Spans[i] != wantSpans[i] {
			t.Errorf("Spans[%d] = %+v, want %+v", i, fig.Spans[i], wantSpans[i])
		}
	}
}

func TestApplyKeepsCaptionSpansAppendingJoinSpaceToPreviousSpan(t *testing.T) {
	doc := applyTestDoc(
		captionBlock("Figure 1. A caption", []idm.Span{
			{Text: "Figure 1. "},
			{Text: "A caption", Italic: true},
		}), // 0
		captionBlock("wrapped here.", []idm.Span{
			{Text: "wrapped", Super: true},
			{Text: " here."},
		}), // 1
		textBlock("A label", 0), // 2
	)
	region := Region{
		Page: 1, BBox: idm.Rect{X0: 10, Y0: 10, X1: 400, Y1: 200},
		Caption: []int{0, 1}, Labels: []int{2}, PassThrough: -1,
	}
	out := Apply(doc, []Region{region}, []*idm.Image{testImage("image/png", "fig")})
	assertValid(t, out)
	if len(out.Blocks) != 1 {
		t.Fatalf("blocks = %d, want 1: %+v", len(out.Blocks), out.Blocks)
	}
	fig := out.Blocks[0]
	if want := "Figure 1. A caption wrapped here."; fig.Text != want {
		t.Fatalf("Text = %q, want %q", fig.Text, want)
	}
	if len(fig.Spans) != 4 {
		t.Fatalf("Spans = %+v, want 4 runs", fig.Spans)
	}
	if fig.Spans[1].Text != "A caption " {
		t.Errorf("previous line's last span = %q, want join space appended", fig.Spans[1].Text)
	}
	if !fig.Spans[2].Super {
		t.Errorf("joined span lost Super: %+v", fig.Spans[2])
	}
}

func TestApplyCaptionSpansDehyphenatesAndDropsOnMismatch(t *testing.T) {
	t.Run("removed hyphen is trimmed from previous last span", func(t *testing.T) {
		doc := applyTestDoc(
			captionBlock("Figure 1. The lantern-", []idm.Span{
				{Text: "Figure 1. The "},
				{Text: "lantern-", Italic: true},
			}),
			captionBlock("glow model.", []idm.Span{
				{Text: "glow model."},
			}),
			textBlock("A label", 0),
		)
		region := Region{
			Page: 1, BBox: idm.Rect{X0: 10, Y0: 10, X1: 400, Y1: 200},
			Caption: []int{0, 1}, Labels: []int{2}, PassThrough: -1,
		}
		out := Apply(doc, []Region{region}, []*idm.Image{testImage("image/png", "fig")})
		assertValid(t, out)
		fig := out.Blocks[0]
		if want := "Figure 1. The lanternglow model."; fig.Text != want {
			t.Fatalf("Text = %q, want %q", fig.Text, want)
		}
		if len(fig.Spans) != 3 || fig.Spans[1].Text != "lantern" || !fig.Spans[1].Italic {
			t.Errorf("Spans = %+v, want hyphen trimmed from italic run", fig.Spans)
		}
	})

	t.Run("inconsistent caption spans are dropped", func(t *testing.T) {
		doc := applyTestDoc(
			captionBlock("Figure 1. Broken", []idm.Span{{Text: "Figure 1. "}}),
			textBlock("A label", 0),
		)
		region := Region{
			Page: 1, BBox: idm.Rect{X0: 10, Y0: 10, X1: 400, Y1: 200},
			Caption: []int{0}, Labels: []int{1}, PassThrough: -1,
		}
		out := Apply(doc, []Region{region}, []*idm.Image{testImage("image/png", "fig")})
		if len(out.Blocks) != 1 {
			t.Fatalf("blocks = %d, want 1", len(out.Blocks))
		}
		if out.Blocks[0].Text != "Figure 1. Broken" {
			t.Errorf("Text = %q, want plain caption text", out.Blocks[0].Text)
		}
		if out.Blocks[0].Spans != nil {
			t.Errorf("Spans = %+v, want nil on mismatch", out.Blocks[0].Spans)
		}
		assertValid(t, out)
	})

	t.Run("pass-through keeps caption spans", func(t *testing.T) {
		doc := applyTestDoc(
			textBlock("prose", 0),
			captionBlock("Figure 1. Caption", []idm.Span{{Text: "Figure 1. Caption", Bold: true}}),
			imageBlock(testImage("image/png", "img"), 0, idm.Rect{X0: 10, Y0: 10, X1: 50, Y1: 50}),
			textBlock("A label", 0),
		)
		region := Region{
			Page: 1, BBox: idm.Rect{X0: 10, Y0: 10, X1: 400, Y1: 200},
			Caption: []int{1}, Labels: []int{3}, Images: []int{2}, PassThrough: 2,
		}
		out := Apply(doc, []Region{region}, []*idm.Image{nil})
		assertValid(t, out)
		var fig *idm.Block
		for i := range out.Blocks {
			if out.Blocks[i].Kind == idm.KindFigure {
				fig = &out.Blocks[i]
			}
		}
		if fig == nil {
			t.Fatalf("no figure in %+v", out.Blocks)
		}
		if len(fig.Spans) != 1 || fig.Spans[0].Text != "Figure 1. Caption" || !fig.Spans[0].Bold {
			t.Errorf("pass-through caption spans = %+v, want bold caption", fig.Spans)
		}
	})
}
