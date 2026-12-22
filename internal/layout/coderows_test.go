package layout

import (
	"reflect"
	"strings"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

// codeRowLine builds an invented monospaced line with a trusted em size.
func codeRowLine(text string, x0, y0, advance, em float64) idm.Block {
	b := monoLine(text, 1, x0, y0, advance)
	b.EmSize = em
	b.FontSize = em
	return b
}

func codeRowTexts(doc idm.Document) []string {
	var out []string
	for _, b := range doc.Blocks {
		if b.Kind == idm.KindCode {
			out = append(out, b.Text)
		}
	}
	return out
}

func codeRowBox(pageNo int, r idm.Rect, filled bool) idm.Graphic {
	return idm.Graphic{
		Page:     pageNo,
		Kind:     idm.GraphicPath,
		BBox:     r,
		Segments: 5,
		Filled:   filled,
		Stroked:  !filled,
	}
}

func TestCodeRowsJoinPositiveCases(t *testing.T) {
	// Every case has one single-fragment row above the split row, so the
	// run's other rows are all single-fragment.
	cases := []struct {
		name   string
		blocks []idm.Block
		want   string
	}{
		{
			name: "trailing comment after wide gap",
			blocks: []idm.Block{
				codeRowLine("start", 72, 100, 6, 8),
				codeRowLine("alpha = 1", 72, 82, 6, 8),
				codeRowLine("# note", 174, 82, 6, 8),
			},
			want: "start\nalpha = 1        # note",
		},
		{
			name: "aligned assignment",
			blocks: []idm.Block{
				codeRowLine("block {", 72, 100, 6, 8),
				codeRowLine("ami", 84, 82, 6, 8),
				codeRowLine(`= "id-1"`, 150, 82, 6, 8),
			},
			want: "block {\n  ami        = \"id-1\"",
		},
		{
			name: "three fragments in one row",
			blocks: []idm.Block{
				codeRowLine("row one", 72, 100, 6, 8),
				codeRowLine("foo", 72, 82, 6, 8),
				codeRowLine("bar", 138, 82, 6, 8),
				codeRowLine("qux", 204, 82, 6, 8),
			},
			want: "row one\nfoo        bar        qux",
		},
		{
			name: "joined row with leading indent",
			blocks: []idm.Block{
				codeRowLine("root", 72, 100, 6, 8),
				codeRowLine("child", 84, 82, 6, 8),
				codeRowLine("value", 162, 82, 6, 8),
			},
			want: "root\n  child        value",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := GroupCode(document(1, tc.blocks...))
			if err := out.Validate(); err != nil {
				t.Fatalf("Validate() = %v", err)
			}
			got := codeRowTexts(out)
			if len(got) != 1 || got[0] != tc.want {
				t.Fatalf("code = %q, want [%q]", got, tc.want)
			}
		})
	}
}

func TestCodeRowsRejectTwoCodeColumns(t *testing.T) {
	// Two side-by-side code columns: every row has two fragments, so the
	// other rows are not mostly single-fragment.
	blocks := []idm.Block{
		codeRowLine("left1", 72, 100, 6, 8),
		codeRowLine("right1", 250, 100, 6, 8),
		codeRowLine("left2", 72, 82, 6, 8),
		codeRowLine("right2", 250, 82, 6, 8),
		codeRowLine("left3", 72, 64, 6, 8),
		codeRowLine("right3", 250, 64, 6, 8),
	}
	out := GroupCode(document(1, blocks...))
	got := codeRowTexts(out)
	want := []string{"left1\n                              right1\nleft2\n                              right2\nleft3\n                              right3"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("code = %q, want %q", got, want)
	}
}

func TestCodeRowsRejectTokenTable(t *testing.T) {
	// A token table: several short fragments per row, so no row is single.
	blocks := []idm.Block{
		codeRowLine("tok1", 72, 100, 6, 8),
		codeRowLine("tok2", 150, 100, 6, 8),
		codeRowLine("tok3", 230, 100, 6, 8),
		codeRowLine("tok4", 72, 82, 6, 8),
		codeRowLine("tok5", 150, 82, 6, 8),
		codeRowLine("tok6", 230, 82, 6, 8),
	}
	out := GroupCode(document(1, blocks...))
	got := codeRowTexts(out)
	want := []string{"tok1\n             tok2\n                          tok3\ntok4\n             tok5\n                          tok6"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("code = %q, want %q", got, want)
	}
}

func TestCodeRowsRejectRuleBetweenFragments(t *testing.T) {
	blocks := []idm.Block{
		codeRowLine("start", 72, 100, 6, 8),
		codeRowLine("alpha", 72, 82, 6, 8),
		codeRowLine("beta", 150, 82, 6, 8),
	}
	doc := document(1, blocks...)
	doc.Graphics = []idm.Graphic{{
		Page: 1, Kind: idm.GraphicPath,
		BBox: idm.Rect{X0: 120, Y0: 75, X1: 121, Y1: 95},
	}}
	out := GroupCode(doc)
	got := codeRowTexts(out)
	want := []string{"start\nalpha\n             beta"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("code = %q, want %q", got, want)
	}
}

func TestCodeRowsRejectDifferentPanels(t *testing.T) {
	left := codeRowLine("alpha", 72, 82, 6, 8)
	right := codeRowLine("beta", 150, 82, 6, 8)
	blocks := []idm.Block{
		codeRowLine("start", 72, 100, 6, 8),
		left,
		right,
	}
	doc := document(1, blocks...)
	// Tight boxes keep their edges out of the open gap, so only the
	// different-panel guard rejects the join.
	doc.Graphics = []idm.Graphic{
		codeRowBox(1, left.BBox, true),
		codeRowBox(1, right.BBox, true),
	}
	out := GroupCode(doc)
	got := codeRowTexts(out)
	want := []string{"start\nalpha\n             beta"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("code = %q, want %q", got, want)
	}
}

func TestCodeRowsRejectSlightlyDifferentBaselines(t *testing.T) {
	left := codeRowLine("alpha", 72, 82, 6, 8)
	right := codeRowLine("beta", 150, 80, 6, 8) // 2 pt lower baseline
	blocks := []idm.Block{
		codeRowLine("start", 72, 100, 6, 8),
		left,
		right,
	}
	out := GroupCode(document(1, blocks...))
	got := codeRowTexts(out)
	want := []string{"start\n\nalpha\n             beta"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("code = %q, want %q", got, want)
	}
}

func TestCodeRowsRejectProseBesideCode(t *testing.T) {
	blocks := []idm.Block{
		codeRowLine("start", 72, 100, 6, 8),
		codeRowLine("alpha", 72, 82, 6, 8),
		codeRowLine("beta", 150, 82, 6, 8),
	}
	// Long same-size prose beside the listing marks a book page, not a
	// slide listing.
	prose := strings.Repeat("prose ", 14) // 84 runes
	for i := 0; i < 4; i++ {
		p := block(prose, 1, 300, 100-float64(i*12), 560, 110-float64(i*12))
		p.EmSize = 10
		blocks = append(blocks, p)
	}
	out := GroupCode(document(1, blocks...))
	got := codeRowTexts(out)
	want := []string{"start\nalpha\n             beta"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("code = %q, want %q", got, want)
	}
}

func TestCodeRowsRejectBoxedDiagramLabels(t *testing.T) {
	alpha := codeRowLine("Alpha", 72, 100, 6, 8)
	beta := codeRowLine("Beta", 200, 100, 6, 8)
	blocks := []idm.Block{
		alpha,
		beta,
		codeRowLine("Gamma", 72, 82, 6, 8),
	}
	doc := document(1, blocks...)
	doc.Graphics = []idm.Graphic{
		codeRowBox(1, alpha.BBox, true),
		codeRowBox(1, beta.BBox, true),
	}
	out := GroupCode(doc)
	got := codeRowTexts(out)
	want := []string{"Alpha\n                     Beta\nGamma"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("code = %q, want %q", got, want)
	}
}

func TestCodeRowsRejectNarrowGap(t *testing.T) {
	// Separate runs closer than extract's 2x Em split threshold (the
	// scattered dots in the corpus books) are not wide-gap split rows.
	blocks := []idm.Block{
		codeRowLine("start", 72, 100, 4.8, 8),
		codeRowLine(".", 72, 82, 4.8, 8),
		codeRowLine(".", 80.5, 82, 4.8, 8),
	}
	out := GroupCode(document(1, blocks...))
	got := codeRowTexts(out)
	want := []string{"start\n.\n  ."}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("code = %q, want %q", got, want)
	}
}

func TestJoinCodeRowBlockPreservesSpansLinksWordsAndFields(t *testing.T) {
	first := codeRowLine("alpha", 72, 82, 6, 8)
	first.Confidence = 0.9
	first.FontSize = 7
	first.EmSize = 8
	first.Advance = 6
	first.Column = 1
	first.Spans = []idm.Span{
		{Text: "alp", Href: "https://example.test/a"},
		{Text: "ha"},
	}
	first.Words = []idm.Word{{Text: "alpha", Box: first.BBox}}

	second := codeRowLine("beta", 150, 82, 7, 8)
	second.Confidence = 0.5
	second.FontSize = 9
	second.EmSize = 8
	second.Advance = 7
	second.Column = 1
	second.Spans = []idm.Span{
		{Text: "be", Italic: true},
		{Text: "ta", Href: "https://example.test/b"},
	}
	second.Words = []idm.Word{{Text: "beta", Box: second.BBox}}

	joined := joinCodeRowBlock([]idm.Block{first, second}, []int{3})
	if joined.Text != "alpha   beta" {
		t.Fatalf("Text = %q, want %q", joined.Text, "alpha   beta")
	}
	if len(joined.Spans) == 0 {
		t.Fatal("Spans were dropped")
	}
	var spanText strings.Builder
	hrefs := map[string]bool{}
	for _, s := range joined.Spans {
		spanText.WriteString(s.Text)
		if s.Href != "" {
			hrefs[s.Href] = true
		}
	}
	if spanText.String() != joined.Text {
		t.Errorf("spans concatenate to %q, want %q", spanText.String(), joined.Text)
	}
	if !hrefs["https://example.test/a"] || !hrefs["https://example.test/b"] {
		t.Errorf("links lost: spans = %+v", joined.Spans)
	}
	if len(joined.Words) != 2 {
		t.Errorf("Words = %+v, want 2 words", joined.Words)
	}
	wantBox := idm.Rect{X0: 72, Y0: 82, X1: 178, Y1: 90}
	if joined.BBox != wantBox {
		t.Errorf("BBox = %v, want %v", joined.BBox, wantBox)
	}
	if joined.Confidence != 0.5 {
		t.Errorf("Confidence = %v, want 0.5", joined.Confidence)
	}
	if joined.FontSize != 8 {
		t.Errorf("FontSize = %v, want median 8", joined.FontSize)
	}
	if joined.EmSize != 8 || joined.Advance != 6.5 {
		t.Errorf("EmSize/Advance = %v/%v, want 8/6.5", joined.EmSize, joined.Advance)
	}
	if joined.Page != 1 || joined.Column != 1 || !joined.Mono {
		t.Errorf("Page/Column/Mono = %d/%d/%v, want 1/1/true", joined.Page, joined.Column, joined.Mono)
	}
}

func TestJoinedCodeRowKeepsAnnotationsFromBothFragments(t *testing.T) {
	blocks := []idm.Block{
		codeRowLine("start", 72, 100, 6, 8),
		codeRowLine("alpha", 72, 82, 6, 8),
		codeRowLine("beta", 150, 82, 6, 8),
	}
	doc := document(1, blocks...)
	plan := codeAnnotationPlan{
		skip: map[int]bool{},
		byAnchor: map[int][]plannedAnnotation{
			1: {{text: "left note", anchorBlock: 1, topY: 90, topX: 200}},
			2: {{text: "right note", anchorBlock: 2, topY: 92, topX: 200}},
		},
	}
	out := annotateCodeRuns(doc.Blocks, []int{0, 1, 2}, plan, newDiagramScan(doc))
	if len(out) != 1 {
		t.Fatalf("got %d blocks, want 1: %+v", len(out), out)
	}
	if out[0].Text != "start\nalpha        beta" {
		t.Fatalf("Text = %q", out[0].Text)
	}
	if len(out[0].Annotations) != 2 {
		t.Fatalf("Annotations = %+v, want 2", out[0].Annotations)
	}
	for _, ann := range out[0].Annotations {
		if ann.Line != 2 {
			t.Errorf("annotation %q line = %d, want 2", ann.Text, ann.Line)
		}
	}
}

func TestCodeRowsDeterministic(t *testing.T) {
	blocks := []idm.Block{
		codeRowLine("start", 72, 100, 6, 8),
		codeRowLine("alpha = 1", 72, 82, 6, 8),
		codeRowLine("# note", 174, 82, 6, 8),
	}
	doc := document(1, blocks...)
	first := GroupCode(doc)
	second := GroupCode(doc)
	if !reflect.DeepEqual(first.Blocks, second.Blocks) {
		t.Fatalf("output differs between runs:\n%+v\n%+v", first.Blocks, second.Blocks)
	}
}
