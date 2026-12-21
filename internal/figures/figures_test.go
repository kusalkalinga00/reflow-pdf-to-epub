package figures

import (
	"math"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

func TestBodyFontSize(t *testing.T) {
	para := func(text string, size float64) idm.Block {
		return idm.Block{Kind: idm.KindParagraph, Text: text, FontSize: size}
	}

	tests := []struct {
		name   string
		blocks []idm.Block
		want   float64
	}{
		{
			name: "no blocks",
		},
		{
			name:   "only non-paragraph blocks",
			blocks: []idm.Block{{Kind: idm.KindHeading, Text: "Chapter One", FontSize: 20}},
		},
		{
			name:   "only mono paragraphs",
			blocks: []idm.Block{{Kind: idm.KindParagraph, Text: "func main()", FontSize: 8, Mono: true}},
		},
		{
			name:   "zero font sizes ignored",
			blocks: []idm.Block{para("no metrics", 0), para("body", 10)},
			want:   10,
		},
		{
			name: "NaN and infinite sizes ignored",
			blocks: []idm.Block{
				para("not a number", math.NaN()),
				para("positive infinity", math.Inf(1)),
				para("negative infinity", math.Inf(-1)),
				para("body", 10),
			},
			want: 10,
		},
		{
			// NaN alone: a NaN map key never matches on lookup, so only the
			// guard keeps it from counting toward the total.
			name:   "NaN only returns zero",
			blocks: []idm.Block{para("not a number", math.NaN())},
			want:   0,
		},
		{
			name:   "exact even split averages the two middle sizes",
			blocks: []idm.Block{para("abcd", 10), para("efgh", 12)},
			want:   11,
		},
		{
			name:   "smaller size with more characters wins",
			blocks: []idm.Block{para("abcdefghij", 10), para("123", 12)},
			want:   10,
		},
		{
			name:   "larger size with more characters wins",
			blocks: []idm.Block{para("abc", 10), para("1234567", 12)},
			want:   12,
		},
		{
			name: "headings do not move the body size",
			blocks: []idm.Block{
				{Kind: idm.KindHeading, Text: "A very long chapter title indeed", FontSize: 24},
				para("body text", 10),
			},
			want: 10,
		},
		{
			name: "mono blocks do not move the body size",
			blocks: []idm.Block{
				{Kind: idm.KindParagraph, Text: "a very long code line across the page", FontSize: 8, Mono: true},
				para("body", 10),
			},
			want: 10,
		},
		{
			name:   "unicode characters are counted as runes",
			blocks: []idm.Block{para("éé", 10), para("abc", 12)},
			want:   12,
		},
		{
			name: "even split across three sizes averages the middle pair",
			blocks: []idm.Block{
				para("aaaaaaaaaa", 7),
				para("bbbbbbbbbb", 7),
				para("cccccccccc", 9),
				para("dddddddddd", 11),
			},
			want: 8,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := BodyFontSize(tt.blocks); got != tt.want {
				t.Errorf("BodyFontSize = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestRuleLike(t *testing.T) {
	tests := []struct {
		name string
		g    idm.Graphic
		want bool
	}{
		{
			name: "horizontal rule at the minimum width",
			g:    idm.Graphic{Kind: idm.GraphicPath, BBox: idm.Rect{X0: 0, Y0: 0, X1: 20, Y1: 2}},
			want: true,
		},
		{
			name: "vertical rule at the minimum height",
			g:    idm.Graphic{Kind: idm.GraphicPath, BBox: idm.Rect{X0: 0, Y0: 0, X1: 2, Y1: 20}},
			want: true,
		},
		{
			name: "horizontal rule slightly too thick",
			g:    idm.Graphic{Kind: idm.GraphicPath, BBox: idm.Rect{X0: 0, Y0: 0, X1: 100, Y1: 2.1}},
			want: false,
		},
		{
			name: "horizontal rule slightly too short",
			g:    idm.Graphic{Kind: idm.GraphicPath, BBox: idm.Rect{X0: 0, Y0: 0, X1: 19.9, Y1: 1}},
			want: false,
		},
		{
			name: "vertical rule slightly too narrow",
			g:    idm.Graphic{Kind: idm.GraphicPath, BBox: idm.Rect{X0: 0, Y0: 0, X1: 2.1, Y1: 100}},
			want: false,
		},
		{
			name: "square path is not a rule",
			g:    idm.Graphic{Kind: idm.GraphicPath, BBox: idm.Rect{X0: 0, Y0: 0, X1: 100, Y1: 100}},
			want: false,
		},
		{
			name: "thin image is not a rule",
			g:    idm.Graphic{Kind: idm.GraphicImage, BBox: idm.Rect{X0: 0, Y0: 0, X1: 100, Y1: 1}},
			want: false,
		},
		{
			name: "zero-sized path",
			g:    idm.Graphic{Kind: idm.GraphicPath},
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := RuleLike(tt.g); got != tt.want {
				t.Errorf("RuleLike = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestWhiteFill(t *testing.T) {
	tests := []struct {
		name string
		g    idm.Graphic
		want bool
	}{
		{
			name: "white fill at the threshold",
			g:    idm.Graphic{Filled: true, Fill: [3]uint8{250, 250, 250}},
			want: true,
		},
		{
			name: "pure white fill",
			g:    idm.Graphic{Filled: true, Fill: [3]uint8{255, 255, 255}},
			want: true,
		},
		{
			name: "one channel below the threshold",
			g:    idm.Graphic{Filled: true, Fill: [3]uint8{255, 249, 255}},
			want: false,
		},
		{
			name: "coloured fill",
			g:    idm.Graphic{Filled: true, Fill: [3]uint8{240, 240, 240}},
			want: false,
		},
		{
			name: "white colour but not filled",
			g:    idm.Graphic{Filled: false, Fill: [3]uint8{255, 255, 255}},
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := WhiteFill(tt.g); got != tt.want {
				t.Errorf("WhiteFill = %v, want %v", got, tt.want)
			}
		})
	}
}

// Guard that NaN in a graphic does not slip through the rule check.
func TestRuleLikeRejectsNaN(t *testing.T) {
	g := idm.Graphic{
		Kind: idm.GraphicPath,
		BBox: idm.Rect{X0: 0, Y0: 0, X1: math.NaN(), Y1: 1},
	}
	if RuleLike(g) {
		t.Error("RuleLike accepted a graphic with a NaN extent")
	}
}
