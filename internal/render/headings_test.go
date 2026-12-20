package render

import (
	"strings"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

func headingCandidate(text string, page int, y, size float64) Paragraph {
	return Paragraph{
		Kind:     idm.KindHeading,
		Level:    3,
		Text:     text,
		Page:     page,
		Box:      idm.Rect{X0: 72, Y0: y - size, X1: 300, Y1: y},
		FontSize: size,
	}
}

func bodyPara(text string, page int, y, size float64) Paragraph {
	return Paragraph{
		Kind:     idm.KindParagraph,
		Text:     text,
		Page:     page,
		Box:      idm.Rect{X0: 72, Y0: y - size, X1: 400, Y1: y},
		FontSize: size,
	}
}

func TestApplyOutlineHeadingsMatches(t *testing.T) {
	tests := []struct {
		name      string
		paras     []Paragraph
		outline   []idm.OutlineEntry
		wantKind  idm.Kind
		wantLevel int
		wantText  string
	}{
		{
			name:      "page title and window match",
			paras:     []Paragraph{bodyPara("Understanding word embeddings", 1, 700, 10)},
			outline:   []idm.OutlineEntry{{Title: "Understanding word embeddings", Page: 1, Level: 2, Y: 700}},
			wantKind:  idm.KindHeading,
			wantLevel: 2,
			wantText:  "Understanding word embeddings",
		},
		{
			name:      "wrong page is left untouched",
			paras:     []Paragraph{bodyPara("Understanding word embeddings", 2, 700, 10)},
			outline:   []idm.OutlineEntry{{Title: "Understanding word embeddings", Page: 1, Level: 2, Y: 700}},
			wantKind:  idm.KindParagraph,
			wantLevel: 0,
			wantText:  "Understanding word embeddings",
		},
		{
			name:      "outside the heading window is left untouched",
			paras:     []Paragraph{bodyPara("Understanding word embeddings", 1, 500, 10)},
			outline:   []idm.OutlineEntry{{Title: "Understanding word embeddings", Page: 1, Level: 2, Y: 700}},
			wantKind:  idm.KindParagraph,
			wantLevel: 0,
			wantText:  "Understanding word embeddings",
		},
		{
			name:      "no title match is left untouched",
			paras:     []Paragraph{bodyPara("A different paragraph", 1, 700, 10)},
			outline:   []idm.OutlineEntry{{Title: "Understanding word embeddings", Page: 1, Level: 2, Y: 700}},
			wantKind:  idm.KindParagraph,
			wantLevel: 0,
			wantText:  "A different paragraph",
		},
		{
			name:      "section number only on the outline title",
			paras:     []Paragraph{bodyPara("Tokenizing text", 1, 700, 10)},
			outline:   []idm.OutlineEntry{{Title: "2.2 Tokenizing text", Page: 1, Level: 2, Y: 700}},
			wantKind:  idm.KindHeading,
			wantLevel: 2,
			wantText:  "Tokenizing text",
		},
		{
			name:      "section number only on the paragraph",
			paras:     []Paragraph{bodyPara("2.2 Tokenizing text", 1, 700, 10)},
			outline:   []idm.OutlineEntry{{Title: "Tokenizing text", Page: 1, Level: 2, Y: 700}},
			wantKind:  idm.KindHeading,
			wantLevel: 2,
			wantText:  "2.2 Tokenizing text",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ApplyOutlineHeadings(tt.paras, tt.outline)
			if len(got) != 1 {
				t.Fatalf("got %d paragraphs, want 1", len(got))
			}
			if got[0].Kind != tt.wantKind || got[0].Level != tt.wantLevel {
				t.Errorf("kind/level = %q/%d, want %q/%d", got[0].Kind, got[0].Level, tt.wantKind, tt.wantLevel)
			}
			if got[0].Text != tt.wantText {
				t.Errorf("text = %q, want %q", got[0].Text, tt.wantText)
			}
		})
	}
}

func TestApplyOutlineHeadingsUnpositionedTakesFirstMatch(t *testing.T) {
	paras := []Paragraph{
		bodyPara("Introduction", 1, 700, 10),
		bodyPara("Introduction", 1, 400, 10),
	}
	outline := []idm.OutlineEntry{{Title: "Introduction", Page: 1, Level: 1}}

	got := ApplyOutlineHeadings(paras, outline)
	if got[0].Kind != idm.KindHeading {
		t.Errorf("first paragraph kind = %q, want heading", got[0].Kind)
	}
	if got[1].Kind != idm.KindParagraph {
		t.Errorf("second paragraph kind = %q, want paragraph", got[1].Kind)
	}
}

func TestApplyOutlineHeadingsOneToOne(t *testing.T) {
	paras := []Paragraph{
		bodyPara("Overview", 1, 700, 10),
		bodyPara("Overview", 1, 680, 10),
	}
	outline := []idm.OutlineEntry{
		{Title: "Overview", Page: 1, Level: 1},
		{Title: "Overview", Page: 1, Level: 2},
	}

	got := ApplyOutlineHeadings(paras, outline)
	if got[0].Kind != idm.KindHeading || got[0].Level != 1 {
		t.Errorf("first = %q/%d, want heading/1", got[0].Kind, got[0].Level)
	}
	if got[1].Kind != idm.KindHeading || got[1].Level != 2 {
		t.Errorf("second = %q/%d, want heading/2", got[1].Kind, got[1].Level)
	}

	// A second entry must not reuse a paragraph its predecessor claimed.
	one := ApplyOutlineHeadings([]Paragraph{bodyPara("Overview", 1, 700, 10)}, outline[:2])
	if one[0].Level != 1 {
		t.Errorf("single paragraph level = %d, want 1", one[0].Level)
	}
}

func TestApplyOutlineHeadingsClampsLevel(t *testing.T) {
	tests := []struct {
		level int
		want  int
	}{
		{-2, 1},
		{0, 1},
		{1, 1},
		{4, 4},
		{6, 6},
		{9, 6},
	}
	for _, tt := range tests {
		paras := []Paragraph{bodyPara("Heading", 1, 700, 10)}
		outline := []idm.OutlineEntry{{Title: "Heading", Page: 1, Level: tt.level, Y: 700}}
		got := ApplyOutlineHeadings(paras, outline)
		if got[0].Level != tt.want {
			t.Errorf("level %d -> %d, want %d", tt.level, got[0].Level, tt.want)
		}
	}
}

func TestApplyOutlineHeadingsLeavesNonTextKindsUntouched(t *testing.T) {
	kinds := []idm.Kind{idm.KindCode, idm.KindFigure, idm.KindTable, idm.KindFootnote}
	for _, kind := range kinds {
		paras := []Paragraph{{
			Kind: kind, Level: 0, Text: "Introduction", Page: 1,
			Box:      idm.Rect{X0: 72, Y0: 690, X1: 300, Y1: 700},
			FontSize: 10,
		}}
		outline := []idm.OutlineEntry{{Title: "Introduction", Page: 1, Level: 1, Y: 700}}

		got := ApplyOutlineHeadings(paras, outline)
		if got[0].Kind != kind || got[0].Level != 0 {
			t.Errorf("%s paragraph became %q/%d", kind, got[0].Kind, got[0].Level)
		}
	}
}

func TestApplyOutlineHeadingsJoinsSplitHeading(t *testing.T) {
	number := Paragraph{
		Kind: idm.KindParagraph, Text: "2.2", Page: 1,
		Box:      idm.Rect{X0: 72, Y0: 700, X1: 94, Y1: 712},
		FontSize: 10,
		Spans:    []idm.Span{{Text: "2.2", Bold: true}},
	}
	title := Paragraph{
		Kind: idm.KindParagraph, Text: "Tokenizing text", Page: 1,
		Box:      idm.Rect{X0: 100, Y0: 699, X1: 260, Y1: 713},
		FontSize: 10,
		Spans:    []idm.Span{{Text: "Tokenizing text", Bold: true}},
	}
	outline := []idm.OutlineEntry{{Title: "2.2 Tokenizing text", Page: 1, Level: 2, Y: 712}}

	got := ApplyOutlineHeadings([]Paragraph{number, title}, outline)
	if len(got) != 1 {
		t.Fatalf("got %d paragraphs, want 1: %+v", len(got), got)
	}
	p := got[0]
	if p.Kind != idm.KindHeading || p.Level != 2 {
		t.Errorf("kind/level = %q/%d, want heading/2", p.Kind, p.Level)
	}
	if p.Text != "2.2 Tokenizing text" {
		t.Errorf("text = %q, want %q", p.Text, "2.2 Tokenizing text")
	}
	wantBox := idm.Rect{X0: 72, Y0: 699, X1: 260, Y1: 713}
	if p.Box != wantBox {
		t.Errorf("box = %+v, want %+v", p.Box, wantBox)
	}
	if spanText(p.Spans) != p.Text {
		t.Errorf("spans concatenate to %q, want %q", spanText(p.Spans), p.Text)
	}
}

func TestApplyOutlineHeadingsJoinsSplitHeadingWithoutSpans(t *testing.T) {
	number := Paragraph{
		Kind: idm.KindParagraph, Text: "2.2", Page: 1,
		Box: idm.Rect{X0: 72, Y0: 700, X1: 94, Y1: 712}, FontSize: 10,
	}
	title := Paragraph{
		Kind: idm.KindParagraph, Text: "Tokenizing text", Page: 1,
		Box: idm.Rect{X0: 100, Y0: 699, X1: 260, Y1: 713}, FontSize: 10,
	}
	outline := []idm.OutlineEntry{{Title: "2.2 Tokenizing text", Page: 1, Level: 2, Y: 712}}

	got := ApplyOutlineHeadings([]Paragraph{number, title}, outline)
	if len(got) != 1 || got[0].Text != "2.2 Tokenizing text" {
		t.Fatalf("got %+v, want one joined heading", got)
	}
	if got[0].Spans != nil {
		t.Errorf("spans = %+v, want nil", got[0].Spans)
	}
}

func TestApplyOutlineHeadingsDoesNotJoinDifferentBaselines(t *testing.T) {
	number := Paragraph{
		Kind: idm.KindParagraph, Text: "2.2", Page: 1,
		Box: idm.Rect{X0: 72, Y0: 700, X1: 94, Y1: 712}, FontSize: 10,
	}
	title := Paragraph{
		Kind: idm.KindParagraph, Text: "Tokenizing text", Page: 1,
		Box: idm.Rect{X0: 72, Y0: 660, X1: 260, Y1: 674}, FontSize: 10,
	}
	outline := []idm.OutlineEntry{{Title: "Tokenizing text", Page: 1, Level: 2, Y: 674}}

	got := ApplyOutlineHeadings([]Paragraph{number, title}, outline)
	if len(got) != 2 || strings.TrimSpace(got[0].Text) != "2.2" {
		t.Fatalf("paragraphs = %+v, want the number left separate", got)
	}
	if got[1].Kind != idm.KindHeading {
		t.Errorf("title kind = %q, want heading", got[1].Kind)
	}
}
