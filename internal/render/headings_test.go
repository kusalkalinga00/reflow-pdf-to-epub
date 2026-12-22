package render

import (
	"reflect"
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
			name:      "above the upper heading window is left untouched",
			paras:     []Paragraph{bodyPara("Understanding word embeddings", 1, 704, 10)},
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

func TestIsSectionNumber(t *testing.T) {
	tests := []struct {
		text string
		want bool
	}{
		{"A.1", true},
		{"a.1", true},
		{"A.7", true},
		{"D.2", true},
		{"E.4", true},
		{"2", true},
		{"2.2", true},
		{"3.6.1.", true},
		{" A.1 ", true},
		{"A.1.2", true},
		{"A Tale", false},
		{"A.", false},
		{"AA.1", false},
		{"", false},
	}
	for _, tt := range tests {
		if got := isSectionNumber(tt.text); got != tt.want {
			t.Errorf("isSectionNumber(%q) = %v, want %v", tt.text, got, tt.want)
		}
	}
}

func TestSplitHeadingAppendixNumber(t *testing.T) {
	tests := []struct {
		name       string
		outline    string
		number     string
		title      string
		numberKind idm.Kind
	}{
		{"A.1 number as heading", "A.1 What is PyTorch?", "A.1", "What is PyTorch?", idm.KindHeading},
		{"A.1 number as paragraph", "A.1 What is PyTorch?", "A.1", "What is PyTorch?", idm.KindParagraph},
		{"A.7 number as heading", "A.7 A typical training loop", "A.7", "A typical training loop", idm.KindHeading},
		{"A.7 number as paragraph", "A.7 A typical training loop", "A.7", "A typical training loop", idm.KindParagraph},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			number := Paragraph{
				Kind: tt.numberKind, Text: tt.number, Page: 1,
				Box: idm.Rect{X0: 72, Y0: 700, X1: 94, Y1: 712}, FontSize: 10,
			}
			title := Paragraph{
				Kind: idm.KindParagraph, Text: tt.title, Page: 1,
				Box: idm.Rect{X0: 100, Y0: 699, X1: 300, Y1: 713}, FontSize: 10,
			}
			entry := idm.OutlineEntry{Title: tt.outline, Page: 1, Level: 2, Y: 712}

			// The joined text matches the numbered outline title exactly.
			if !splitPieces(title, number, entry) {
				t.Fatalf("splitPieces refused %q + %q for %q", number.Text, title.Text, entry.Title)
			}
			items := []workItem{{p: number}, {p: title}}
			items[1].matched = true
			items[1].p.Kind = idm.KindHeading
			items[1].p.Level = 2
			sibling := findSplitSibling(items, 1, entry)
			if sibling != 0 {
				t.Fatalf("findSplitSibling() = %d, want 0", sibling)
			}
			items = joinSplitHeading(items, 1, sibling)
			if items[0].p.Text != tt.outline {
				t.Errorf("joined text = %q, want %q", items[0].p.Text, tt.outline)
			}
			if items[0].p.Kind != idm.KindHeading || items[0].p.Level != 2 {
				t.Errorf("joined kind/level = %q/%d, want heading/2", items[0].p.Kind, items[0].p.Level)
			}
			if !items[1].removed {
				t.Error("consumed number piece was not removed")
			}
		})
	}
}

func TestApplyOutlineHeadingsJoinsAnAppendixHeadingFromItsTitlePiece(t *testing.T) {
	// The outline title "A.1 What is PyTorch?" matches the title piece alone
	// once idm strips appendix numbers; the number piece, a heading of a
	// smaller size, is then joined in front of it.
	number := Paragraph{
		Kind: idm.KindHeading, Level: 3, Text: "A.1", Page: 1,
		Box: idm.Rect{X0: 72, Y0: 700, X1: 90, Y1: 711}, FontSize: 9,
	}
	title := Paragraph{
		Kind: idm.KindParagraph, Text: "What is PyTorch?", Page: 1,
		Box: idm.Rect{X0: 96, Y0: 699, X1: 220, Y1: 713}, FontSize: 11,
	}
	outline := []idm.OutlineEntry{{Title: "A.1 What is PyTorch?", Page: 1, Level: 2, Y: 712}}

	got := ApplyOutlineHeadings([]Paragraph{number, title}, outline)
	if len(got) != 1 {
		t.Fatalf("got %d paragraphs, want 1: %+v", len(got), got)
	}
	if p := got[0]; p.Text != "A.1 What is PyTorch?" || p.Kind != idm.KindHeading || p.Level != 2 {
		t.Errorf("got %q %q/%d, want \"A.1 What is PyTorch?\" heading/2", p.Text, p.Kind, p.Level)
	}
	if got[0].FontSize != 11 {
		t.Errorf("font size = %v, want the larger piece's 11", got[0].FontSize)
	}
}

func TestApplyOutlineHeadingsJoinsSplitHeading(t *testing.T) {
	number := Paragraph{
		Kind: idm.KindParagraph, Text: "2.2", Page: 1,
		Box:      idm.Rect{X0: 72, Y0: 700, X1: 94, Y1: 712},
		FontSize: 10, EmSize: 20,
		Spans: []idm.Span{{Text: "2.2", Bold: true}},
	}
	title := Paragraph{
		Kind: idm.KindParagraph, Text: "Tokenizing text", Page: 1,
		Box:      idm.Rect{X0: 100, Y0: 699, X1: 260, Y1: 713},
		FontSize: 10, EmSize: 16,
		Spans: []idm.Span{{Text: "Tokenizing text", Bold: true}},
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
	if p.EmSize != 16 {
		t.Errorf("EmSize = %v, want 16 from the longer title side, not max 20", p.EmSize)
	}
	wantBox := idm.Rect{X0: 72, Y0: 699, X1: 260, Y1: 713}
	if p.Box != wantBox {
		t.Errorf("box = %+v, want %+v", p.Box, wantBox)
	}
	if spanText(p.Spans) != p.Text {
		t.Errorf("spans concatenate to %q, want %q", spanText(p.Spans), p.Text)
	}
}

func TestApplyOutlineHeadingsJoinsSplitHeadingInNumberFirstOrder(t *testing.T) {
	tests := []struct {
		name  string
		paras []Paragraph
	}{
		{
			name: "number then title",
			paras: []Paragraph{
				{Kind: idm.KindParagraph, Text: "2.2", Page: 1,
					Box: idm.Rect{X0: 72, Y0: 700, X1: 94, Y1: 712}, FontSize: 10},
				{Kind: idm.KindParagraph, Text: "Tokenizing text", Page: 1,
					Box: idm.Rect{X0: 100, Y0: 699, X1: 260, Y1: 713}, FontSize: 10},
			},
		},
		{
			name: "title then number",
			paras: []Paragraph{
				{Kind: idm.KindParagraph, Text: "Tokenizing text", Page: 1,
					Box: idm.Rect{X0: 100, Y0: 699, X1: 260, Y1: 713}, FontSize: 10},
				{Kind: idm.KindParagraph, Text: "2.2", Page: 1,
					Box: idm.Rect{X0: 72, Y0: 700, X1: 94, Y1: 712}, FontSize: 10},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			outline := []idm.OutlineEntry{{Title: "2.2 Tokenizing text", Page: 1, Level: 2, Y: 712}}
			got := ApplyOutlineHeadings(tt.paras, outline)
			if len(got) != 1 {
				t.Fatalf("got %d paragraphs, want 1: %+v", len(got), got)
			}
			if got[0].Text != "2.2 Tokenizing text" {
				t.Errorf("text = %q, want %q", got[0].Text, "2.2 Tokenizing text")
			}
			wantBox := idm.Rect{X0: 72, Y0: 699, X1: 260, Y1: 713}
			if got[0].Box != wantBox {
				t.Errorf("box = %+v, want %+v", got[0].Box, wantBox)
			}
		})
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

func TestApplyOutlineHeadingsDemotion(t *testing.T) {
	tests := []struct {
		name       string
		matched    int
		wantDemote bool
	}{
		{name: "at sixty percent", matched: 3, wantDemote: true},
		{name: "below sixty percent", matched: 2, wantDemote: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			paras := []Paragraph{
				bodyPara("One", 1, 700, 10),
				bodyPara("Two", 1, 680, 10),
				bodyPara("Three", 1, 660, 10),
				bodyPara("Body text that sets the body size for the page.", 1, 600, 10),
				headingCandidate("Small callout", 1, 500, 14),
				headingCandidate("Large part", 1, 450, 20),
			}
			outline := make([]idm.OutlineEntry, 5)
			for i := range outline {
				outline[i] = idm.OutlineEntry{
					Title: []string{"One", "Two", "Three", "Missing four", "Missing five"}[i],
					Page:  1,
					Level: 2,
					Y:     []float64{700, 680, 660, 400, 350}[i],
				}
			}
			if tt.matched == 2 {
				// Make the third entry miss so only two of five match.
				outline[2].Page = 2
			}

			got := ApplyOutlineHeadings(paras, outline)
			small := got[4]
			large := got[5]
			if tt.wantDemote {
				if small.Kind != idm.KindParagraph || small.Level != 0 {
					t.Errorf("small unmatched heading = %q/%d, want paragraph/0", small.Kind, small.Level)
				}
				if large.Kind != idm.KindParagraph || large.Level != 0 {
					t.Errorf("large unmatched heading = %q/%d, want paragraph/0", large.Kind, large.Level)
				}
			} else {
				if small.Kind != idm.KindHeading {
					t.Errorf("small unmatched heading was demoted below threshold: %q", small.Kind)
				}
				if large.Kind != idm.KindHeading {
					t.Errorf("large unmatched heading was demoted below threshold: %q", large.Kind)
				}
			}
		})
	}
}

func TestApplyOutlineHeadingsDemotionRatioIgnoresUnpositionedEntries(t *testing.T) {
	paras := []Paragraph{
		bodyPara("One", 1, 700, 10),
		bodyPara("Two", 1, 680, 10),
		bodyPara("Body text that sets the body size for the page.", 1, 600, 10),
		headingCandidate("Small callout", 1, 500, 14),
	}
	outline := []idm.OutlineEntry{
		{Title: "One", Page: 1, Level: 2, Y: 700},
		{Title: "Two", Page: 1, Level: 2, Y: 680},
		{Title: "Missing positioned", Page: 1, Level: 2, Y: 400},
		{Title: "No page", Page: 0, Level: 2, Y: 300},
		{Title: "Negative page", Page: -1, Level: 2, Y: 300},
	}

	got := ApplyOutlineHeadings(paras, outline)
	if got[3].Kind != idm.KindParagraph {
		t.Errorf("2 of 3 positioned entries matched (66%%), want demotion; kind = %q", got[3].Kind)
	}
}

func TestApplyOutlineHeadingsMatchesWrappedHeadingAtLineWindow(t *testing.T) {
	// A wrapped title is one heading paragraph whose box spans several lines;
	// its outline destination points inside that box, outside the single-line
	// window of the top edge. Trusted entries make an unmatched heading get
	// demoted, so this only passes when the wrapped match path runs.
	p := Paragraph{
		Kind:     idm.KindHeading,
		Level:    3,
		Text:     "part A Synthetic wrapped title",
		Page:     12,
		Box:      idm.Rect{X0: 100, Y0: 400, X1: 420, Y1: 470},
		FontSize: 20,
	}
	paras := []Paragraph{
		p,
		bodyPara("First section", 12, 700, 10),
		bodyPara("Second section", 12, 660, 10),
		bodyPara("Body text that keeps the body size at ten points across the page.", 12, 600, 10),
	}
	outline := []idm.OutlineEntry{
		{Title: "part A\u2014Synthetic wrapped title", Page: 12, Level: 1, Y: 430},
		{Title: "First section", Page: 12, Level: 2, Y: 700},
		{Title: "Second section", Page: 12, Level: 2, Y: 660},
	}

	got := ApplyOutlineHeadings(paras, outline)
	if got[0].Kind != idm.KindHeading || got[0].Level != 1 {
		t.Errorf("wrapped heading = %q/%d, want heading/1", got[0].Kind, got[0].Level)
	}
	if got[1].Kind != idm.KindHeading || got[1].Level != 2 {
		t.Errorf("first matched heading = %q/%d, want heading/2", got[1].Kind, got[1].Level)
	}
	if got[2].Kind != idm.KindHeading || got[2].Level != 2 {
		t.Errorf("second matched heading = %q/%d, want heading/2", got[2].Kind, got[2].Level)
	}
}

func TestApplyOutlineHeadingsDoesNotPromoteBodyParagraphMatchingWrappedTitle(t *testing.T) {
	body := Paragraph{
		Kind:     idm.KindParagraph,
		Text:     "Synthetic body block that matches an outline title.",
		Page:     8,
		Box:      idm.Rect{X0: 72, Y0: 400, X1: 400, Y1: 440},
		FontSize: 10,
	}
	paras := []Paragraph{
		body,
		bodyPara("One", 8, 700, 10),
		bodyPara("Two", 8, 680, 10),
		bodyPara("Body text that keeps the body size at ten points across the page.", 8, 620, 10),
	}
	outline := []idm.OutlineEntry{
		{Title: "Synthetic body block that matches an outline title.", Page: 8, Level: 1, Y: 420},
		{Title: "One", Page: 8, Level: 2, Y: 700},
		{Title: "Two", Page: 8, Level: 2, Y: 680},
	}

	got := ApplyOutlineHeadings(paras, outline)
	if got[0].Kind != idm.KindParagraph || got[0].Level != 0 {
		t.Errorf("body paragraph matching a wrapped outline title = %q/%d, want paragraph/0", got[0].Kind, got[0].Level)
	}
}

func TestApplyOutlineHeadingsDoesNotWidenSingleLineHeadingWindow(t *testing.T) {
	p := Paragraph{
		Kind:     idm.KindHeading,
		Level:    1,
		Text:     "Heading",
		Page:     1,
		Box:      idm.Rect{X0: 72, Y0: 694, X1: 300, Y1: 704},
		FontSize: 10,
	}
	paras := []Paragraph{
		bodyPara("One", 1, 650, 10),
		bodyPara("Two", 1, 620, 10),
		bodyPara("Body text that sets the body size for the page at ten points.", 1, 580, 10),
		p,
	}
	outline := []idm.OutlineEntry{
		{Title: "One", Page: 1, Level: 2, Y: 650},
		{Title: "Two", Page: 1, Level: 2, Y: 620},
		{Title: "Heading", Page: 1, Level: 1, Y: 700},
	}

	got := ApplyOutlineHeadings(paras, outline)
	if got[3].Kind != idm.KindParagraph || got[3].Level != 0 {
		t.Errorf("single-line paragraph above the window = %q/%d, want demoted paragraph/0", got[3].Kind, got[3].Level)
	}
}

func TestApplyOutlineHeadingsDemotesLargeUnmatchedHeadings(t *testing.T) {
	paras := []Paragraph{
		bodyPara("One", 1, 700, 10),
		bodyPara("Two", 1, 680, 10),
		bodyPara("Body text that sets the body size for the page and keeps it at ten points.", 1, 600, 10),
		headingCandidate("Below factor", 1, 500, 17.9),
		headingCandidate("At factor", 1, 460, 18.0),
		headingCandidate("Above factor", 1, 420, 18.1),
		headingCandidate("Display text", 1, 380, 40),
	}
	outline := []idm.OutlineEntry{
		{Title: "One", Page: 1, Level: 2, Y: 700},
		{Title: "Two", Page: 1, Level: 2, Y: 680},
	}

	got := ApplyOutlineHeadings(paras, outline)
	for i := 3; i < len(got); i++ {
		if got[i].Kind != idm.KindParagraph || got[i].Level != 0 {
			t.Errorf("unmatched %q at %vpt = %q/%d, want paragraph/0", got[i].Text, got[i].FontSize, got[i].Kind, got[i].Level)
		}
	}
	if got[0].Kind != idm.KindHeading || got[0].Level != 2 || got[1].Kind != idm.KindHeading || got[1].Level != 2 {
		t.Errorf("matched headings = %q/%d and %q/%d, want heading/2", got[0].Kind, got[0].Level, got[1].Kind, got[1].Level)
	}
}

func TestApplyOutlineHeadingsDemotesBackCoverTextWhenTrusted(t *testing.T) {
	paras := []Paragraph{
		bodyPara("One", 6, 700, 10),
		bodyPara("Two", 6, 680, 10),
		bodyPara("Body text keeps the body size at ten points across the page.", 6, 600, 10),
		headingCandidate("DISPLAY HEADLINE FROM BACK COVER", 10, 600, 24),
		headingCandidate("X", 10, 560, 36),
	}
	outline := []idm.OutlineEntry{
		{Title: "One", Page: 6, Level: 2, Y: 700},
		{Title: "Two", Page: 6, Level: 2, Y: 680},
	}

	got := ApplyOutlineHeadings(paras, outline)
	for _, i := range []int{3, 4} {
		if got[i].Kind != idm.KindParagraph || got[i].Level != 0 {
			t.Errorf("back-cover display text %q = %q/%d, want paragraph/0", got[i].Text, got[i].Kind, got[i].Level)
		}
	}
}

func TestApplyOutlineHeadingsKeepsTitlePageHeading(t *testing.T) {
	title := headingCandidate("The Book Title", 5, 700, 30)
	title.Level = 1
	blurb := headingCandidate("Large back cover blurb", 10, 600, 30)
	paras := []Paragraph{
		title,
		bodyPara("One", 10, 700, 10),
		bodyPara("Two", 10, 680, 10),
		bodyPara("Body text keeps the body size at ten points across the page.", 10, 620, 10),
		blurb,
	}
	outline := []idm.OutlineEntry{
		{Title: "The Book Title", Page: 1, Level: 1, Y: 666},
		{Title: "One", Page: 10, Level: 2, Y: 700},
		{Title: "Two", Page: 10, Level: 2, Y: 680},
	}

	got := ApplyOutlineHeadings(paras, outline)
	if len(got) != len(paras) {
		t.Fatalf("got %d paragraphs, want %d: %+v", len(got), len(paras), got)
	}
	if got[0].Kind != idm.KindHeading || got[0].Level != 1 {
		t.Errorf("title page heading = %q/%d, want heading/1", got[0].Kind, got[0].Level)
	}
	if got[4].Kind != idm.KindParagraph || got[4].Level != 0 {
		t.Errorf("large unmatched back cover text = %q/%d, want paragraph/0", got[4].Kind, got[4].Level)
	}
}

func TestApplyOutlineHeadingsKeepsOnlyLargestTitlePageHeading(t *testing.T) {
	halfTitle := headingCandidate("The Book Title", 3, 680, 14)
	halfTitle.Level = 2
	title := headingCandidate("The Book Title", 5, 700, 30)
	title.Level = 2
	paras := []Paragraph{
		halfTitle,
		title,
		bodyPara("One", 10, 700, 10),
		bodyPara("Two", 10, 680, 10),
		bodyPara("Body text keeps the body size at ten points across the page.", 10, 620, 10),
	}
	outline := []idm.OutlineEntry{
		{Title: "The Book Title", Page: 1, Level: 1, Y: 666},
		{Title: "One", Page: 10, Level: 2, Y: 700},
		{Title: "Two", Page: 10, Level: 2, Y: 680},
	}

	got := ApplyOutlineHeadings(paras, outline)
	if got[0].Kind != idm.KindParagraph || got[0].Level != 0 {
		t.Errorf("small half-title = %q/%d, want paragraph/0", got[0].Kind, got[0].Level)
	}
	if got[1].Kind != idm.KindHeading || got[1].Level != 1 {
		t.Errorf("large title page heading = %q/%d, want heading/1", got[1].Kind, got[1].Level)
	}
}

func TestApplyOutlineHeadingsTitlePageTieKeepsLaterPage(t *testing.T) {
	first := headingCandidate("The Book Title", 4, 700, 24)
	first.Level = 2
	later := headingCandidate("The Book Title", 5, 700, 24)
	later.Level = 2
	paras := []Paragraph{
		first,
		later,
		bodyPara("One", 10, 700, 10),
		bodyPara("Two", 10, 680, 10),
		bodyPara("Body text keeps the body size at ten points across the page.", 10, 620, 10),
	}
	outline := []idm.OutlineEntry{
		{Title: "The Book Title", Page: 1, Level: 1, Y: 666},
		{Title: "One", Page: 10, Level: 2, Y: 700},
		{Title: "Two", Page: 10, Level: 2, Y: 680},
	}

	got := ApplyOutlineHeadings(paras, outline)
	if got[0].Kind != idm.KindParagraph || got[0].Level != 0 {
		t.Errorf("earlier tied title heading = %q/%d, want paragraph/0", got[0].Kind, got[0].Level)
	}
	if got[1].Kind != idm.KindHeading || got[1].Level != 1 {
		t.Errorf("later tied title heading = %q/%d, want heading/1", got[1].Kind, got[1].Level)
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

func TestApplyOutlineHeadingsIsIdempotent(t *testing.T) {
	number := Paragraph{Kind: idm.KindParagraph, Text: "2.2", Page: 1,
		Box: idm.Rect{X0: 72, Y0: 400, X1: 94, Y1: 412}, FontSize: 10}
	title := Paragraph{Kind: idm.KindParagraph, Text: "Tokenizing text", Page: 1,
		Box: idm.Rect{X0: 100, Y0: 399, X1: 260, Y1: 413}, FontSize: 10}

	tests := []struct {
		name   string
		pieces []Paragraph
	}{
		{name: "number then title", pieces: []Paragraph{number, title}},
		{name: "title then number", pieces: []Paragraph{title, number}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			paras := []Paragraph{
				bodyPara("One", 1, 700, 10),
				bodyPara("Two", 1, 680, 10),
				bodyPara("Three", 1, 660, 10),
				bodyPara("Body text that sets the body size for the page.", 1, 600, 10),
				headingCandidate("Small callout", 1, 500, 14),
			}
			paras = append(paras, tt.pieces...)
			outline := []idm.OutlineEntry{
				{Title: "One", Page: 1, Level: 1, Y: 700},
				{Title: "Two", Page: 1, Level: 2, Y: 680},
				{Title: "Three", Page: 1, Level: 2, Y: 660},
				{Title: "2.2 Tokenizing text", Page: 1, Level: 2, Y: 412},
				{Title: "Missing", Page: 1, Level: 2, Y: 300},
			}

			first := ApplyOutlineHeadings(paras, outline)
			second := ApplyOutlineHeadings(first, outline)
			if !reflect.DeepEqual(second, first) {
				t.Errorf("second call changed paragraphs:\nfirst  %+v\nsecond %+v", first, second)
			}
			if first[len(first)-1].Text != "2.2 Tokenizing text" {
				t.Errorf("split heading = %q, want %q", first[len(first)-1].Text, "2.2 Tokenizing text")
			}
			if first[4].Kind != idm.KindParagraph {
				t.Errorf("unmatched small heading was not demoted on first call: %q", first[4].Kind)
			}
			for _, p := range first {
				if p.Kind == idm.KindHeading && p.Level < 1 || p.Kind == idm.KindHeading && p.Level > 6 {
					t.Errorf("heading %q has out-of-range level %d", p.Text, p.Level)
				}
			}
		})
	}
}

func TestApplyOutlineHeadingsDropsMismatchedSpansOnJoin(t *testing.T) {
	number := Paragraph{
		Kind: idm.KindParagraph, Text: "2.2", Page: 1,
		Box:      idm.Rect{X0: 72, Y0: 700, X1: 94, Y1: 712},
		FontSize: 10,
		Spans:    []idm.Span{{Text: "wrong"}},
	}
	title := Paragraph{
		Kind: idm.KindParagraph, Text: "Tokenizing text", Page: 1,
		Box:      idm.Rect{X0: 100, Y0: 699, X1: 260, Y1: 713},
		FontSize: 10,
	}
	outline := []idm.OutlineEntry{{Title: "2.2 Tokenizing text", Page: 1, Level: 2, Y: 712}}

	got := ApplyOutlineHeadings([]Paragraph{number, title}, outline)
	if len(got) != 1 || got[0].Text != "2.2 Tokenizing text" {
		t.Fatalf("got %+v, want one joined heading", got)
	}
	if got[0].Spans != nil {
		t.Errorf("mismatched spans = %+v, want nil", got[0].Spans)
	}
}

func TestApplyOutlineHeadingsJoinPreservesSpanStyle(t *testing.T) {
	newPieces := func(numberFirst bool) []Paragraph {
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
			Spans:    []idm.Span{{Text: "Tokenizing text", Bold: true, Italic: true, Href: "https://example.com"}},
		}
		if numberFirst {
			return []Paragraph{number, title}
		}
		return []Paragraph{title, number}
	}

	tests := []struct {
		name        string
		numberFirst bool
	}{
		{name: "number then title", numberFirst: true},
		{name: "title then number", numberFirst: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			outline := []idm.OutlineEntry{{Title: "2.2 Tokenizing text", Page: 1, Level: 2, Y: 712}}
			got := ApplyOutlineHeadings(newPieces(tt.numberFirst), outline)
			if len(got) != 1 {
				t.Fatalf("got %d paragraphs, want 1", len(got))
			}
			spans := got[0].Spans
			if len(spans) != 2 {
				t.Fatalf("spans = %+v, want 2 runs", spans)
			}
			if spans[0].Text != "2.2 " || !spans[0].Bold {
				t.Errorf("number span = %+v, want bold %q", spans[0], "2.2 ")
			}
			if spans[1].Text != "Tokenizing text" || !spans[1].Bold || !spans[1].Italic || spans[1].Href != "https://example.com" {
				t.Errorf("title span = %+v, want preserved bold/italic/href", spans[1])
			}
		})
	}
}

func TestApplyOutlineHeadingsDoesNotJoinNonTextNumberSibling(t *testing.T) {
	kinds := []idm.Kind{idm.KindCode, idm.KindFigure, idm.KindTable, idm.KindFootnote}
	for _, kind := range kinds {
		t.Run(string(kind), func(t *testing.T) {
			number := Paragraph{
				Kind: kind, Text: "2.2", Page: 1,
				Box: idm.Rect{X0: 72, Y0: 700, X1: 94, Y1: 712}, FontSize: 10,
			}
			title := Paragraph{
				Kind: idm.KindParagraph, Text: "Tokenizing text", Page: 1,
				Box: idm.Rect{X0: 100, Y0: 699, X1: 300, Y1: 713}, FontSize: 10,
			}
			outline := []idm.OutlineEntry{{Title: "2.2 Tokenizing text", Page: 1, Level: 2, Y: 712}}

			got := ApplyOutlineHeadings([]Paragraph{number, title}, outline)
			if len(got) != 2 {
				t.Fatalf("got %d paragraphs, want the %s sibling left separate: %+v", len(got), kind, got)
			}
			if got[0].Kind != kind || got[0].Text != "2.2" {
				t.Errorf("number sibling = %q/%q, want %q/%q", got[0].Kind, got[0].Text, kind, "2.2")
			}
			if got[1].Kind != idm.KindHeading || got[1].Text != "Tokenizing text" {
				t.Errorf("title = %q/%q, want heading/Tokenizing text", got[1].Kind, got[1].Text)
			}
		})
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

func TestApplyOutlineHeadingsSplitsMergedHeadingFromBody(t *testing.T) {
	const fs = 7.162
	p := Paragraph{
		Kind:     idm.KindParagraph,
		Text:     "A.1.3 Installing PyTorch PyTorch can be installed just like any other Python library.",
		Page:     276,
		Box:      idm.Rect{X0: 56.8, Y0: 150, X1: 464.7, Y1: 223.662},
		FontSize: fs,
	}
	outline := []idm.OutlineEntry{{Title: "A.1.3 Installing PyTorch", Page: 276, Level: 3, Y: 223.662}}

	got := ApplyOutlineHeadings([]Paragraph{p}, outline)
	if len(got) != 2 {
		t.Fatalf("got %d paragraphs, want heading + body: %+v", len(got), got)
	}

	heading := got[0]
	if heading.Kind != idm.KindHeading || heading.Level != 3 {
		t.Errorf("heading kind/level = %q/%d, want heading/3", heading.Kind, heading.Level)
	}
	if heading.Text != "A.1.3 Installing PyTorch" {
		t.Errorf("heading text = %q", heading.Text)
	}
	wantHeadingBox := idm.Rect{X0: 56.8, Y0: 223.662 - fs*1.2, X1: 464.7, Y1: 223.662}
	if heading.Box != wantHeadingBox {
		t.Errorf("heading box = %+v, want %+v", heading.Box, wantHeadingBox)
	}

	body := got[1]
	if body.Kind != idm.KindParagraph || body.Level != 0 {
		t.Errorf("remainder kind/level = %q/%d, want paragraph/0", body.Kind, body.Level)
	}
	if body.Text != "PyTorch can be installed just like any other Python library." {
		t.Errorf("remainder text = %q", body.Text)
	}
	wantBodyBox := idm.Rect{X0: 56.8, Y0: 150, X1: 464.7, Y1: wantHeadingBox.Y0}
	if body.Box != wantBodyBox {
		t.Errorf("remainder box = %+v, want %+v", body.Box, wantBodyBox)
	}
	if body.FontSize != fs {
		t.Errorf("remainder font size = %v, want %v", body.FontSize, fs)
	}
}

func TestApplyOutlineHeadingsDoesNotSplitTitleMentionMidText(t *testing.T) {
	p := Paragraph{
		Kind: idm.KindParagraph,
		Text: "This paragraph discusses A.1.3 Installing PyTorch in the middle of a sentence.",
		Page: 276, Box: idm.Rect{X0: 56.8, Y0: 150, X1: 464.7, Y1: 223}, FontSize: 7.2,
	}
	outline := []idm.OutlineEntry{{Title: "A.1.3 Installing PyTorch", Page: 276, Level: 3, Y: 223}}

	got := ApplyOutlineHeadings([]Paragraph{p}, outline)
	if len(got) != 1 || got[0].Kind != idm.KindParagraph || got[0].Text != p.Text {
		t.Errorf("paragraph was split or reclassified: %+v", got)
	}
}

func TestApplyOutlineHeadingsDoesNotSplitOutsideHeadingWindow(t *testing.T) {
	tests := []struct {
		name string
		y1   float64
	}{
		{name: "below window", y1: 200},
		{name: "above window", y1: 230},
	}
	outline := []idm.OutlineEntry{{Title: "A.1.3 Installing PyTorch", Page: 276, Level: 3, Y: 223}}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := Paragraph{
				Kind: idm.KindParagraph,
				Text: "A.1.3 Installing PyTorch PyTorch can be installed just like any other Python library.",
				Page: 276, Box: idm.Rect{X0: 56.8, Y0: tt.y1 - 70, X1: 464.7, Y1: tt.y1}, FontSize: 7.2,
			}
			got := ApplyOutlineHeadings([]Paragraph{p}, outline)
			if len(got) != 1 || got[0].Kind != idm.KindParagraph || got[0].Text != p.Text {
				t.Errorf("paragraph was split or reclassified outside the window: %+v", got)
			}
		})
	}
}

func TestApplyOutlineHeadingsSplitPreservesSpans(t *testing.T) {
	const text = "A.1.3 Installing PyTorch PyTorch can be installed."
	spans := []idm.Span{
		{Text: "A.1.3 Installing ", Bold: true},
		{Text: "PyTorch", Bold: true, Italic: true},
		{Text: " PyTorch can be ", Href: "https://example.com"},
		{Text: "installed.", Href: "https://example.com"},
	}
	p := Paragraph{
		Kind: idm.KindParagraph, Text: text, Spans: spans,
		Page: 276, Box: idm.Rect{X0: 56.8, Y0: 150, X1: 464.7, Y1: 223}, FontSize: 7.2,
	}
	outline := []idm.OutlineEntry{{Title: "A.1.3 Installing PyTorch", Page: 276, Level: 3, Y: 223}}

	got := ApplyOutlineHeadings([]Paragraph{p}, outline)
	if len(got) != 2 {
		t.Fatalf("got %d paragraphs, want heading + body: %+v", len(got), got)
	}
	if spanText(got[0].Spans) != got[0].Text {
		t.Errorf("heading spans concatenate to %q, want %q", spanText(got[0].Spans), got[0].Text)
	}
	if len(got[0].Spans) != 2 || got[0].Spans[0] != spans[0] || got[0].Spans[1] != spans[1] {
		t.Errorf("heading spans = %+v, want the two title runs preserved", got[0].Spans)
	}
	if spanText(got[1].Spans) != got[1].Text {
		t.Errorf("body spans concatenate to %q, want %q", spanText(got[1].Spans), got[1].Text)
	}
	if len(got[1].Spans) != 2 || got[1].Spans[0].Href != "https://example.com" || got[1].Spans[1].Href != "https://example.com" {
		t.Errorf("body spans = %+v, want the link runs preserved", got[1].Spans)
	}
	if got[1].Spans[0].Text != "PyTorch can be " {
		t.Errorf("body first span = %q, want the title's leading space removed", got[1].Spans[0].Text)
	}
}

func TestApplyOutlineHeadingsSplitDropsMismatchedSpans(t *testing.T) {
	p := Paragraph{
		Kind: idm.KindParagraph, Text: "A.1.3 Installing PyTorch PyTorch can be installed.",
		Spans: []idm.Span{{Text: "wrong"}},
		Page:  276, Box: idm.Rect{X0: 56.8, Y0: 150, X1: 464.7, Y1: 223}, FontSize: 7.2,
	}
	outline := []idm.OutlineEntry{{Title: "A.1.3 Installing PyTorch", Page: 276, Level: 3, Y: 223}}

	got := ApplyOutlineHeadings([]Paragraph{p}, outline)
	if len(got) != 2 {
		t.Fatalf("got %d paragraphs, want heading + body: %+v", len(got), got)
	}
	if got[0].Spans != nil || got[1].Spans != nil {
		t.Errorf("spans = %+v / %+v, want both dropped", got[0].Spans, got[1].Spans)
	}
}

func TestTitlePrefixWords(t *testing.T) {
	tests := []struct {
		name  string
		text  string
		title string
		want  int
	}{
		{name: "numbered title", text: "A.1.3 Installing PyTorch PyTorch can be installed.", title: "A.1.3 Installing PyTorch", want: 3},
		{name: "text has leading number", text: "2.2 Tokenizing text is described here.", title: "Tokenizing text", want: 3},
		{name: "title has number", text: "Tokenizing text is described here.", title: "2.2 Tokenizing text", want: 2},
		{name: "mid-text mention", text: "This mentions A.1.3 Installing PyTorch later.", title: "A.1.3 Installing PyTorch", want: 0},
		{name: "different title", text: "A.1.3 Installing Torch PyTorch can be installed.", title: "A.1.3 Installing PyTorch", want: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := titlePrefixWords(tt.text, tt.title); got != tt.want {
				t.Errorf("titlePrefixWords(%q, %q) = %d, want %d", tt.text, tt.title, got, tt.want)
			}
		})
	}
}

func TestApplyOutlineHeadingsSplitResetsARemainderThatWasAHeading(t *testing.T) {
	body := bodyPara("This ordinary body paragraph is long enough to establish the document's ten-point body size for the page.", 1, 400, 10)
	merged := Paragraph{
		Kind: idm.KindHeading, Level: 2,
		Text:     "A.1.3 Installing PyTorch PyTorch can be installed just like any other Python library.",
		Page:     1,
		Box:      idm.Rect{X0: 56.8, Y0: 150, X1: 464.7, Y1: 223},
		FontSize: 20,
	}
	outline := []idm.OutlineEntry{{Title: "A.1.3 Installing PyTorch", Page: 1, Level: 3, Y: 223}}

	got := ApplyOutlineHeadings([]Paragraph{merged, body}, outline)
	if len(got) != 3 {
		t.Fatalf("got %d paragraphs, want heading + body + existing body: %+v", len(got), got)
	}
	if got[0].Kind != idm.KindHeading || got[0].Level != 3 || got[0].Text != "A.1.3 Installing PyTorch" {
		t.Errorf("heading = %q/%d/%q, want heading/3/title", got[0].Kind, got[0].Level, got[0].Text)
	}
	rest := got[1]
	if rest.Kind != idm.KindParagraph || rest.Level != 0 {
		t.Errorf("remainder = %q/level %d, want paragraph/0 even at 20pt (escapes demotion)", rest.Kind, rest.Level)
	}
	if rest.Text != "PyTorch can be installed just like any other Python library." {
		t.Errorf("remainder text = %q", rest.Text)
	}
}

func TestApplyOutlineHeadingsRequiresTwoWordRemainder(t *testing.T) {
	outline := []idm.OutlineEntry{{Title: "A.1.3 Installing PyTorch", Page: 276, Level: 3, Y: 223}}
	tests := []struct {
		name      string
		text      string
		wantSplit bool
	}{
		{name: "one trailing word", text: "A.1.3 Installing PyTorch Works.", wantSplit: false},
		{name: "two trailing words", text: "A.1.3 Installing PyTorch Builds wheels.", wantSplit: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := Paragraph{
				Kind: idm.KindParagraph, Text: tt.text,
				Page: 276, Box: idm.Rect{X0: 56.8, Y0: 150, X1: 464.7, Y1: 223}, FontSize: 7.2,
			}
			got := ApplyOutlineHeadings([]Paragraph{p}, outline)
			if !tt.wantSplit {
				if len(got) != 1 || got[0].Kind != idm.KindParagraph || got[0].Text != tt.text {
					t.Errorf("paragraph was split: %+v", got)
				}
				return
			}
			if len(got) != 2 || got[0].Kind != idm.KindHeading || got[0].Text != "A.1.3 Installing PyTorch" {
				t.Fatalf("got %+v, want heading + body", got)
			}
			if got[1].Text != "Builds wheels." {
				t.Errorf("remainder = %q, want %q", got[1].Text, "Builds wheels.")
			}
		})
	}
}

func TestApplyOutlineHeadingsDoesNotSplitLowercaseContinuation(t *testing.T) {
	p := Paragraph{
		Kind: idm.KindParagraph,
		Text: "A.1.3 Installing PyTorch is a popular deep learning library.",
		Page: 276, Box: idm.Rect{X0: 56.8, Y0: 150, X1: 464.7, Y1: 223}, FontSize: 7.2,
	}
	outline := []idm.OutlineEntry{{Title: "A.1.3 Installing PyTorch", Page: 276, Level: 3, Y: 223}}

	got := ApplyOutlineHeadings([]Paragraph{p}, outline)
	if len(got) != 1 || got[0].Kind != idm.KindParagraph || got[0].Text != p.Text {
		t.Errorf("lowercase continuation was split or reclassified: %+v", got)
	}
}

func TestStartsNewBlock(t *testing.T) {
	tests := []struct {
		text string
		want bool
	}{
		{"PyTorch", true},
		{"2.2", true},
		{`"Quoted"`, true},
		{"'Quoted'", true},
		{"“Quoted”", true},
		{"(Parenthetical)", true},
		{"[Bracketed]", true},
		{"{Braced}", true},
		{"is a library", false},
		{"and then", false},
		{"", false},
	}
	for _, tt := range tests {
		if got := startsNewBlock(tt.text); got != tt.want {
			t.Errorf("startsNewBlock(%q) = %v, want %v", tt.text, got, tt.want)
		}
	}
}
