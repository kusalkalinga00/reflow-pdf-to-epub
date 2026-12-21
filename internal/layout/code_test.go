package layout

import (
	"reflect"
	"strings"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

// monoLine builds a one-line monospaced block for code grouping tests.
func monoLine(text string, pageNo int, x0, y0, advance float64) idm.Block {
	width := 100.0
	if advance > 0 {
		width = float64(len(text)) * advance
	}
	return idm.Block{
		Kind:       idm.KindParagraph,
		Text:       text,
		Page:       pageNo,
		BBox:       idm.Rect{X0: x0, Y0: y0, X1: x0 + width, Y1: y0 + 8},
		Confidence: 1,
		FontSize:   8,
		Mono:       true,
		EmSize:     8,
		Advance:    advance,
	}
}

type codeWant struct {
	kind idm.Kind
	text string
}

func TestGroupCode(t *testing.T) {
	columnBreakA := monoLine("left", 1, 72, 100, 6)
	columnBreakA.Column = 0
	columnBreakB := monoLine("right", 1, 320, 100, 6)
	columnBreakB.Column = 1

	header := monoLine("Running head", 1, 72, 90, 0)
	header.Kind = idm.KindHeader

	cases := []struct {
		name   string
		pages  int
		blocks []idm.Block
		want   []codeWant
	}{
		{
			name:   "single line",
			pages:  1,
			blocks: []idm.Block{monoLine("x = 1", 1, 72, 100, 6)},
			want:   []codeWant{{idm.KindCode, "x = 1"}},
		},
		{
			name:  "run forms one code block",
			pages: 1,
			blocks: []idm.Block{
				monoLine("def f():", 1, 72, 100, 6),
				monoLine("return 1", 1, 72, 90, 6),
			},
			want: []codeWant{{idm.KindCode, "def f():\nreturn 1"}},
		},
		{
			name:  "page break",
			pages: 2,
			blocks: []idm.Block{
				monoLine("page one", 1, 72, 100, 6),
				monoLine("page two", 2, 72, 700, 6),
			},
			want: []codeWant{
				{idm.KindCode, "page one"},
				{idm.KindCode, "page two"},
			},
		},
		{
			name:   "column break",
			pages:  1,
			blocks: []idm.Block{columnBreakA, columnBreakB},
			want: []codeWant{
				{idm.KindCode, "left"},
				{idm.KindCode, "right"},
			},
		},
		{
			name:  "furniture breaks run and is not consumed",
			pages: 1,
			blocks: []idm.Block{
				monoLine("before", 1, 72, 100, 6),
				header,
				monoLine("after", 1, 72, 80, 6),
			},
			want: []codeWant{
				{idm.KindCode, "before"},
				{idm.KindHeader, "Running head"},
				{idm.KindCode, "after"},
			},
		},
		{
			name:  "non-mono breaks run",
			pages: 1,
			blocks: []idm.Block{
				monoLine("first", 1, 72, 100, 6),
				block("Prose line.", 1, 72, 90, 200, 98),
				monoLine("second", 1, 72, 80, 6),
			},
			want: []codeWant{
				{idm.KindCode, "first"},
				{idm.KindParagraph, "Prose line."},
				{idm.KindCode, "second"},
			},
		},
		{
			name:  "pitch break splits run",
			pages: 1,
			blocks: []idm.Block{
				monoLine("a", 1, 72, 100, 6),
				monoLine("b", 1, 72, 90, 6),
				monoLine("c", 1, 72, 80, 6),
				monoLine("d", 1, 72, 30, 6),
			},
			want: []codeWant{
				{idm.KindCode, "a\nb\nc"},
				{idm.KindCode, "d"},
			},
		},
		{
			name:  "pitch at break limit stays in run",
			pages: 1,
			blocks: []idm.Block{
				monoLine("a", 1, 72, 100, 6),
				monoLine("b", 1, 72, 90, 6),
				monoLine("c", 1, 72, 80, 6),
				monoLine("d", 1, 72, 55, 6),
			},
			want: []codeWant{{idm.KindCode, "a\nb\nc\n\nd"}},
		},
		{
			name:  "wide gap inserts blank line",
			pages: 1,
			blocks: []idm.Block{
				monoLine("a", 1, 72, 100, 6),
				monoLine("b", 1, 72, 90, 6),
				monoLine("c", 1, 72, 80, 6),
				monoLine("d", 1, 72, 60, 6),
			},
			want: []codeWant{{idm.KindCode, "a\nb\nc\n\nd"}},
		},
		{
			name:  "indentation from x with advance",
			pages: 1,
			blocks: []idm.Block{
				monoLine("def f():", 1, 72, 100, 6),
				monoLine("return 1", 1, 84, 90, 6),
			},
			want: []codeWant{{idm.KindCode, "def f():\n  return 1"}},
		},
		{
			name:  "indentation rounds to nearest space",
			pages: 1,
			blocks: []idm.Block{
				monoLine("a", 1, 72, 100, 6),
				monoLine("b", 1, 81, 90, 6),
			},
			want: []codeWant{{idm.KindCode, "a\n  b"}},
		},
		{
			name:  "indentation uses leftmost line of run",
			pages: 1,
			blocks: []idm.Block{
				monoLine("return 1", 1, 84, 100, 6),
				monoLine("def f():", 1, 72, 90, 6),
			},
			want: []codeWant{{idm.KindCode, "  return 1\ndef f():"}},
		},
		{
			name:  "advance zero means no indentation",
			pages: 1,
			blocks: []idm.Block{
				monoLine("def f():", 1, 72, 100, 0),
				monoLine("return 1", 1, 90, 90, 0),
			},
			want: []codeWant{{idm.KindCode, "def f():\nreturn 1"}},
		},
		{
			name:  "non-positive pitches do not split or insert blank lines",
			pages: 1,
			blocks: []idm.Block{
				monoLine("first", 1, 72, 100, 0),
				monoLine("second", 1, 72, 100, 0),
				monoLine("third", 1, 72, 110, 0),
			},
			want: []codeWant{{idm.KindCode, "third\nfirst\nsecond"}},
		},
		{
			name:  "two lines with one large gap stay one block",
			pages: 1,
			blocks: []idm.Block{
				monoLine("a", 1, 72, 100, 6),
				monoLine("b", 1, 72, 30, 6),
			},
			want: []codeWant{{idm.KindCode, "a\nb"}},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := GroupCode(document(tc.pages, tc.blocks...))
			if err := out.Validate(); err != nil {
				t.Fatalf("Validate() = %v", err)
			}
			if len(out.Blocks) != len(tc.want) {
				t.Fatalf("got %d blocks, want %d: %+v", len(out.Blocks), len(tc.want), out.Blocks)
			}
			for i, w := range tc.want {
				got := out.Blocks[i]
				if got.Kind != w.kind || got.Text != w.text {
					t.Errorf("block %d = (%q, %q), want (%q, %q)", i, got.Kind, got.Text, w.kind, w.text)
				}
			}
		})
	}
}

func TestGroupCodeIndentationPlausibility(t *testing.T) {
	rotatedA := monoLine("rotated", 1, 72, 100, 0.00018)
	rotatedA.EmSize = 0
	rotatedA.FontSize = 30
	rotatedB := monoLine("label", 1, 140, 90, 0.00018)
	rotatedB.EmSize = 0
	rotatedB.FontSize = 30

	fallbackA := monoLine("def f():", 1, 72, 100, 6)
	fallbackA.EmSize = 0
	fallbackA.FontSize = 8
	fallbackB := monoLine("return 1", 1, 84, 90, 6)
	fallbackB.EmSize = 0
	fallbackB.FontSize = 8

	capA := monoLine("a", 1, 72, 100, 6)
	capB := monoLine("b", 1, 72+6*300, 90, 6)

	cases := []struct {
		name   string
		blocks []idm.Block
		want   string
	}{
		{
			name:   "tiny advance on rotated label gets no indentation",
			blocks: []idm.Block{rotatedA, rotatedB},
			want:   "rotated\nlabel",
		},
		{
			name:   "em size zero falls back to font size",
			blocks: []idm.Block{fallbackA, fallbackB},
			want:   "def f():\n  return 1",
		},
		{
			name:   "single indent is capped at 200 spaces",
			blocks: []idm.Block{capA, capB},
			want:   "a\n" + strings.Repeat(" ", 200) + "b",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := GroupCode(document(1, tc.blocks...))
			if err := out.Validate(); err != nil {
				t.Fatalf("Validate() = %v", err)
			}
			if len(out.Blocks) != 1 || out.Blocks[0].Kind != idm.KindCode {
				t.Fatalf("got %+v, want one code block", out.Blocks)
			}
			if out.Blocks[0].Text != tc.want {
				t.Errorf("Text = %q, want %q", out.Blocks[0].Text, tc.want)
			}
		})
	}
}

func TestGroupCodeBlockFields(t *testing.T) {
	a := monoLine("a", 1, 72, 100, 4)
	a.Confidence = 0.9
	a.FontSize = 8
	a.EmSize = 7
	a.Column = 1
	a.Words = []idm.Word{{Text: "a", Box: a.BBox}}
	a.Spans = []idm.Span{{Text: "a"}}

	b := monoLine("b", 1, 84, 90, 5)
	b.Confidence = 0.5
	b.FontSize = 10
	b.EmSize = 8
	b.Column = 1

	c := monoLine("c", 1, 72, 80, 6)
	c.Confidence = 0.7
	c.FontSize = 9
	c.EmSize = 9
	c.Column = 1

	out := GroupCode(document(1, a, b, c))
	if err := out.Validate(); err != nil {
		t.Fatalf("Validate() = %v", err)
	}
	if len(out.Blocks) != 1 {
		t.Fatalf("got %d blocks, want 1", len(out.Blocks))
	}

	got := out.Blocks[0]
	if got.Kind != idm.KindCode {
		t.Errorf("Kind = %q, want code", got.Kind)
	}
	if got.Text != "a\n  b\nc" {
		t.Errorf("Text = %q, want %q", got.Text, "a\n  b\nc")
	}
	if got.Words != nil {
		t.Errorf("Words = %+v, want nil", got.Words)
	}
	if got.Spans != nil {
		t.Errorf("Spans = %+v, want nil", got.Spans)
	}
	if got.Page != 1 || got.Column != 1 {
		t.Errorf("page/column = %d/%d, want 1/1", got.Page, got.Column)
	}
	if got.Confidence != 0.5 {
		t.Errorf("Confidence = %v, want 0.5", got.Confidence)
	}
	if got.FontSize != 9 {
		t.Errorf("FontSize = %v, want 9", got.FontSize)
	}
	if got.EmSize != 8 {
		t.Errorf("EmSize = %v, want 8", got.EmSize)
	}
	if got.Advance != 5 {
		t.Errorf("Advance = %v, want 5", got.Advance)
	}
	if !got.Mono {
		t.Error("Mono = false, want true")
	}
	wantBox := idm.Rect{X0: 72, Y0: 80, X1: 89, Y1: 108}
	if got.BBox != wantBox {
		t.Errorf("BBox = %v, want %v", got.BBox, wantBox)
	}
}

func TestGroupCodeLeavesNonMonoUntouched(t *testing.T) {
	prose := block("Prose line.", 1, 72, 90, 200, 98)
	before := prose

	out := GroupCode(document(1,
		monoLine("first", 1, 72, 100, 6),
		prose,
		monoLine("second", 1, 72, 80, 6),
	))

	if len(out.Blocks) != 3 {
		t.Fatalf("got %d blocks, want 3", len(out.Blocks))
	}
	if !reflect.DeepEqual(out.Blocks[1], before) {
		t.Errorf("non-mono block changed: got %+v, want %+v", out.Blocks[1], before)
	}
}

func TestGroupCodeKeepsSourceOrderForStaggeredDiagramLabels(t *testing.T) {
	// A two-column flow diagram set in a monospaced font: the right column's
	// labels sit between the left column's rows, overlapping them vertically.
	// A top-down sort would interleave the columns; source order keeps each
	// column together.
	blocks := []idm.Block{
		monoLine("Draft one", 1, 72, 116, 6),
		monoLine("Review", 1, 72, 104, 6),
		monoLine("File", 1, 72, 92, 6),
		monoLine("Hub", 1, 225, 109, 6),
		monoLine("keeps it", 1, 225, 97, 6),
	}
	out := GroupCode(document(1, blocks...))
	var code []idm.Block
	for _, b := range out.Blocks {
		if b.Kind == idm.KindCode {
			code = append(code, b)
		}
	}
	if len(code) != 1 {
		t.Fatalf("got %d code blocks, want 1", len(code))
	}
	var got []string
	for _, l := range strings.Split(code[0].Text, "\n") {
		got = append(got, strings.TrimSpace(l))
	}
	if want := "Draft one|Review|File|Hub|keeps it"; strings.Join(got, "|") != want {
		t.Errorf("line order = %q, want %q", strings.Join(got, "|"), want)
	}
}
