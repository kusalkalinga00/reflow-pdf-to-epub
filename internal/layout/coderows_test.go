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
				codeRowLine("# mid", 120, 82, 6, 8),
				codeRowLine("# end", 168, 82, 6, 8),
			},
			want: "row one\nfoo     # mid   # end",
		},
		{
			name: "joined row with leading indent",
			blocks: []idm.Block{
				codeRowLine("root", 72, 100, 6, 8),
				codeRowLine("child", 84, 82, 6, 8),
				codeRowLine("= value", 162, 82, 6, 8),
			},
			want: "root\n  child        = value",
		},
		{
			name: "operator before final fragment",
			blocks: []idm.Block{
				codeRowLine("row one", 72, 100, 6, 8),
				codeRowLine("ami", 72, 82, 6, 8),
				codeRowLine("=", 120, 82, 6, 8),
				codeRowLine(`"x"`, 168, 82, 6, 8),
			},
			want: "row one\nami     =       \"x\"",
		},
		{
			name: "two-row listing",
			blocks: []idm.Block{
				codeRowLine("alpha", 72, 100, 6, 8),
				codeRowLine("# one", 150, 100, 6, 8),
				codeRowLine("beta", 72, 82, 6, 8),
				codeRowLine("# two", 150, 82, 6, 8),
			},
			want: "alpha        # one\nbeta         # two",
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

func TestCodeRowsJoinCommentMarkers(t *testing.T) {
	for _, marker := range []string{"# note", "// note", "/* note", "-- note", "; note"} {
		t.Run(marker, func(t *testing.T) {
			blocks := []idm.Block{
				codeRowLine("start", 72, 100, 6, 8),
				codeRowLine("alpha", 72, 82, 6, 8),
				codeRowLine(marker, 150, 82, 6, 8),
			}
			got := codeRowTexts(GroupCode(document(1, blocks...)))
			want := "start\nalpha        " + marker
			if len(got) != 1 || got[0] != want {
				t.Fatalf("code = %q, want [%q]", got, want)
			}
		})
	}
}

func TestCodeRowsJoinAssignmentAndArrowMarkers(t *testing.T) {
	for _, marker := range []string{"= value", ":= value", "-> target", "=> target"} {
		t.Run(marker, func(t *testing.T) {
			blocks := []idm.Block{
				codeRowLine("start", 72, 100, 6, 8),
				codeRowLine("alpha", 72, 82, 6, 8),
				codeRowLine(marker, 150, 82, 6, 8),
			}
			got := codeRowTexts(GroupCode(document(1, blocks...)))
			want := "start\nalpha        " + marker
			if len(got) != 1 || got[0] != want {
				t.Fatalf("code = %q, want [%q]", got, want)
			}
		})
	}
}

func TestCodeRowsJoinTreeRowOnCellGrid(t *testing.T) {
	// The left fragment is a narrow glyph: its ink X1 is 81.766 while its
	// cell ends at 92.59. Grid columns put the branch at column 6, lining up
	// with the unjoined row below.
	left := codeRowLine("│", 80.29, 82, 12.3, 20.5)
	left.BBox.X1 = 81.766
	blocks := []idm.Block{
		left,
		codeRowLine("├── Step 1", 154.088, 82, 12.3, 20.5),
		codeRowLine("└── Step 3", 154.088, 64, 12.3, 20.5),
	}
	out := GroupCode(document(1, blocks...))
	if err := out.Validate(); err != nil {
		t.Fatalf("Validate() = %v", err)
	}
	got := codeRowTexts(out)
	want := "│     ├── Step 1\n      └── Step 3"
	if len(got) != 1 || got[0] != want {
		t.Fatalf("code = %q, want [%q]", got, want)
	}
}

func TestCodeRowsJoinOnPageWithLongProse(t *testing.T) {
	blocks := []idm.Block{
		codeRowLine("start", 72, 100, 6, 8),
		codeRowLine("alpha", 72, 82, 6, 8),
		codeRowLine("# note", 150, 82, 6, 8),
	}
	prose := strings.Repeat("prose ", 14) // 84 runes
	for i := 0; i < 4; i++ {
		p := block(prose, 1, 300, 100-float64(i*12), 560, 110-float64(i*12))
		p.EmSize = 10
		blocks = append(blocks, p)
	}
	out := GroupCode(document(1, blocks...))
	got := codeRowTexts(out)
	want := []string{"start\nalpha        # note"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("code = %q, want %q", got, want)
	}
}

func TestCodeRowsRejectSecondColumnBesideEightRows(t *testing.T) {
	var blocks []idm.Block
	for i := 0; i < 8; i++ {
		blocks = append(blocks, codeRowLine("left"+string(rune('1'+i)), 72, 700-float64(i*18), 6, 8))
	}
	blocks = append(blocks,
		codeRowLine("right1", 250, 700, 6, 8),
		codeRowLine("right2", 250, 682, 6, 8),
	)
	out := GroupCode(document(1, blocks...))
	got := codeRowTexts(out)
	want := []string{"left1\n                              right1\nleft2\n                              right2\nleft3\nleft4\nleft5\nleft6\nleft7\nleft8"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("code = %q, want %q", got, want)
	}
}

func TestCodeRowsRejectTerminalOutput(t *testing.T) {
	blocks := []idm.Block{
		codeRowLine("error:", 72, 100, 6, 8),
		codeRowLine("exit code 2", 150, 100, 6, 8),
		codeRowLine("warning:", 72, 82, 6, 8),
		codeRowLine("retry in 5s", 150, 82, 6, 8),
	}
	out := GroupCode(document(1, blocks...))
	got := codeRowTexts(out)
	want := []string{"error:\n             exit code 2\nwarning:\n             retry in 5s"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("code = %q, want %q", got, want)
	}
}

func TestCodeRowsRejectLegend(t *testing.T) {
	blocks := []idm.Block{
		codeRowLine("solid", 72, 100, 6, 8),
		codeRowLine("line", 150, 100, 6, 8),
		codeRowLine("dashed", 72, 82, 6, 8),
		codeRowLine("line", 150, 82, 6, 8),
		codeRowLine("dotted", 72, 64, 6, 8),
		codeRowLine("dot", 150, 64, 6, 8),
	}
	out := GroupCode(document(1, blocks...))
	got := codeRowTexts(out)
	want := []string{"solid\n             line\ndashed\n             line\ndotted\n             dot"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("code = %q, want %q", got, want)
	}
}

func TestCodeRowsRejectKeyValueTable(t *testing.T) {
	blocks := []idm.Block{
		codeRowLine("name", 72, 100, 6, 8),
		codeRowLine(": value", 150, 100, 6, 8),
		codeRowLine("count", 72, 82, 6, 8),
		codeRowLine(": 42", 150, 82, 6, 8),
	}
	out := GroupCode(document(1, blocks...))
	got := codeRowTexts(out)
	want := []string{"name\n             : value\ncount\n             : 42"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("code = %q, want %q", got, want)
	}
}

func TestCodeRowsRejectUnboxedLabels(t *testing.T) {
	blocks := []idm.Block{
		codeRowLine("Alpha", 72, 100, 6, 8),
		codeRowLine("Beta", 200, 100, 6, 8),
		codeRowLine("Gamma", 72, 82, 6, 8),
	}
	out := GroupCode(document(1, blocks...))
	got := codeRowTexts(out)
	want := []string{"Alpha\n                     Beta\nGamma"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("code = %q, want %q", got, want)
	}
}

func TestCodeRowsRejectTreeAfterNonTree(t *testing.T) {
	blocks := []idm.Block{
		codeRowLine("start", 72, 100, 6, 8),
		codeRowLine("alpha", 72, 82, 6, 8),
		codeRowLine("├── beta", 150, 82, 6, 8),
	}
	out := GroupCode(document(1, blocks...))
	got := codeRowTexts(out)
	want := []string{"start\nalpha\n             ├── beta"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("code = %q, want %q", got, want)
	}
}

func TestCodeRowsRejectOneCommentAndOneSecondColumn(t *testing.T) {
	blocks := []idm.Block{
		codeRowLine("alpha", 72, 100, 6, 8),
		codeRowLine("# note", 150, 100, 6, 8),
		codeRowLine("left", 72, 82, 6, 8),
		codeRowLine("right", 150, 82, 6, 8),
	}
	out := GroupCode(document(1, blocks...))
	got := codeRowTexts(out)
	want := []string{"alpha\n             # note\nleft\n             right"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("code = %q, want %q", got, want)
	}
}

func TestCodeRowsRejectRuleBetweenFragments(t *testing.T) {
	blocks := []idm.Block{
		codeRowLine("start", 72, 100, 6, 8),
		codeRowLine("alpha", 72, 82, 6, 8),
		codeRowLine("# beta", 150, 82, 6, 8),
	}
	doc := document(1, blocks...)
	doc.Graphics = []idm.Graphic{{
		Page: 1, Kind: idm.GraphicPath,
		BBox: idm.Rect{X0: 120, Y0: 75, X1: 121, Y1: 95},
	}}
	out := GroupCode(doc)
	got := codeRowTexts(out)
	want := []string{"start\nalpha\n             # beta"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("code = %q, want %q", got, want)
	}
}

func TestCodeRowsRejectDifferentPanels(t *testing.T) {
	left := codeRowLine("alpha", 72, 82, 6, 8)
	right := codeRowLine("# beta", 150, 82, 6, 8)
	blocks := []idm.Block{
		codeRowLine("start", 72, 100, 6, 8),
		left,
		right,
	}
	doc := document(1, blocks...)
	doc.Graphics = []idm.Graphic{
		codeRowBox(1, left.BBox, true),
		codeRowBox(1, right.BBox, true),
	}
	out := GroupCode(doc)
	got := codeRowTexts(out)
	want := []string{"start\nalpha\n             # beta"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("code = %q, want %q", got, want)
	}
}

func TestCodeRowsRejectOneBoxedAndOneUnboxedFragment(t *testing.T) {
	left := codeRowLine("alpha", 72, 82, 6, 8)
	right := codeRowLine("# note", 150, 82, 6, 8)
	doc := document(1,
		codeRowLine("start", 72, 100, 6, 8),
		left,
		right,
	)
	doc.Graphics = []idm.Graphic{codeRowBox(1, left.BBox, true)}
	out := GroupCode(doc)
	got := codeRowTexts(out)
	want := []string{"start\nalpha\n             # note"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("code = %q, want %q", got, want)
	}
}

func TestCodeRowsRejectBoxedDiagramLabels(t *testing.T) {
	alpha := codeRowLine("Alpha", 72, 100, 6, 8)
	beta := codeRowLine("# Beta", 200, 100, 6, 8)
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
	want := []string{"Alpha\n                     # Beta\nGamma"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("code = %q, want %q", got, want)
	}
}

func TestCodeRowsRejectSlightlyDifferentBaselines(t *testing.T) {
	left := codeRowLine("alpha", 72, 82, 6, 8)
	right := codeRowLine("# note", 150, 80, 6, 8) // 2 pt lower baseline
	blocks := []idm.Block{
		codeRowLine("start", 72, 100, 6, 8),
		left,
		right,
	}
	out := GroupCode(document(1, blocks...))
	got := codeRowTexts(out)
	want := []string{"start\n\nalpha\n             # note"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("code = %q, want %q", got, want)
	}
}

func TestCodeRowsRejectNarrowGap(t *testing.T) {
	blocks := []idm.Block{
		codeRowLine("start", 72, 100, 6, 8),
		codeRowLine("alpha", 72, 82, 6, 8),
		codeRowLine("# note", 108, 82, 6, 8), // 6 pt ink gap, under 2 em
	}
	out := GroupCode(document(1, blocks...))
	got := codeRowTexts(out)
	want := []string{"start\nalpha\n      # note"}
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
		codeRowLine("# beta", 150, 82, 6, 8),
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
	if out[0].Text != "start\nalpha        # beta" {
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

func TestCodeRowsRejectMarkerPrefixNonComments(t *testing.T) {
	for _, right := range []string{"--verbose", "--output FILE", "## Setup", "#include <x>", ";;"} {
		got := codeRowTexts(GroupCode(document(1,
			codeRowLine("start", 72, 100, 6, 8),
			codeRowLine("tool run", 72, 82, 6, 8),
			codeRowLine(right, 150, 82, 6, 8),
		)))
		want := []string{"start\ntool run\n             " + right}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("code = %q, want %q", got, want)
		}
	}
}

func TestCodeRowsRestoreGapForDoubleWidthText(t *testing.T) {
	left := codeRowLine("你好", 72, 82, 12, 8) // two 6 pt cells per rune
	left.BBox.X1 = 96
	out := GroupCode(document(1,
		codeRowLine("start", 72, 100, 6, 8), left, codeRowLine("# note", 132, 82, 6, 8)))
	want := []string{"start\n你好      # note"}
	if got := codeRowTexts(out); !reflect.DeepEqual(got, want) {
		t.Errorf("code = %q, want %q", got, want)
	}
}
