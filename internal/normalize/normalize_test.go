package normalize

import (
	"reflect"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

func TestTextExpandsLigatures(t *testing.T) {
	tests := []struct{ in, want string }{
		{"ef\ufb01cient", "efficient"},
		{"\ufb02ow", "flow"},
		{"\ufb00ort", "ffort"},
		{"o\ufb03ce", "office"},
		{"ba\ufb04e", "baffle"},
		{"\ufb01ne", "fine"},
	}

	for _, tt := range tests {
		if got := Text(tt.in); got != tt.want {
			t.Errorf("Text(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestTextRemovesInvisibleCharacters(t *testing.T) {
	tests := []struct{ in, want string }{
		{"hyphen\u00adation", "hyphenation"},
		{"zero\u200bwidth", "zerowidth"},
		{"\ufeffstart", "start"},
	}

	for _, tt := range tests {
		if got := Text(tt.in); got != tt.want {
			t.Errorf("Text(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestTextRemovesControlCharacters(t *testing.T) {
	tests := []struct{ in, want string }{
		{"The effi\x02cient", "The efficient"},
		{"bell\x07", "bell"},
		{"del\x7f", "del"},
		{"tab\tkept", "tab kept"},
	}

	for _, tt := range tests {
		if got := Text(tt.in); got != tt.want {
			t.Errorf("Text(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestTextKeepsLineEndHyphens(t *testing.T) {
	tests := []struct{ in, want string }{
		{"exam\x02", "exam-"},
		{"exam\x02   ", "exam-"},
		{"exam\u00ad", "exam-"},
		{"exam\u00ad\t", "exam-"},
		{"The effi\x02cient", "The efficient"},
		{"hyphen\u00adation", "hyphenation"},
	}

	for _, tt := range tests {
		if got := Text(tt.in); got != tt.want {
			t.Errorf("Text(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestJoinLinesAfterTextDehyphenates(t *testing.T) {
	first := Text("this is spe\x02")
	if got, want := first, "this is spe-"; got != want {
		t.Fatalf("Text() = %q, want %q", got, want)
	}
	if got, want := JoinLines(first, "cial text"), "this is special text"; got != want {
		t.Errorf("JoinLines() = %q, want %q", got, want)
	}

	first = Text("the fol\u00ad")
	if got, want := JoinLines(first, "lowing line"), "the following line"; got != want {
		t.Errorf("JoinLines() = %q, want %q", got, want)
	}
}

func TestTextNormalizesSpaces(t *testing.T) {
	tests := []struct{ in, want string }{
		{"a\u00a0b", "a b"},
		{"a\u202fb", "a b"},
		{"a\u2003b", "a b"},
		{"a\u3000b", "a b"},
		{"  leading and trailing  ", "leading and trailing"},
		{"many    spaces", "many spaces"},
		{"line\nbreak", "line break"},
		{"tab\tseparated", "tab separated"},
	}

	for _, tt := range tests {
		if got := Text(tt.in); got != tt.want {
			t.Errorf("Text(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestTextNormalizesUnicodeForm(t *testing.T) {
	// "é" as e + combining acute becomes a single code point.
	if got, want := Text("e\u0301"), "\u00e9"; got != want {
		t.Errorf("Text() = %q, want %q", got, want)
	}
}

func TestTextCollapsesSpacedCaps(t *testing.T) {
	tests := []struct{ in, want string }{
		{"C O N T E N T S", "CONTENTS"},
		{"A B C D", "ABCD"},
		{"I am a cat", "I am a cat"},
		{"THE ROAD", "THE ROAD"},
		{"A B C", "A B C"}, // too short to be a spaced heading
	}

	for _, tt := range tests {
		if got := Text(tt.in); got != tt.want {
			t.Errorf("Text(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestTextIsIdempotent(t *testing.T) {
	inputs := []string{
		"ef\ufb01cient  engine",
		"C O N T E N T S",
		"a\u00a0b\u200bc",
		"  padded  ",
		"exam\x02",
		"exam\x02   ",
		"exam\u00ad",
		"exam\u00ad  ",
		"The effi\x02cient",
		"self\u2010",
		"state\u2010of\u2010the\u2010art",
	}

	for _, in := range inputs {
		once := Text(in)
		if twice := Text(once); twice != once {
			t.Errorf("Text is not idempotent for %q: %q then %q", in, once, twice)
		}
	}
}

func TestJoinLines(t *testing.T) {
	tests := []struct {
		name string
		a, b string
		want string
	}{
		{"plain join", "the road", "bent north", "the road bent north"},
		{"dehyphenate lowercase", "exam-", "ple", "example"},
		{"keep hyphen before a capital", "Anglo-", "Saxon", "Anglo-Saxon"},
		{"em dash", "the end\u2014", "for now", "the end\u2014for now"},
		{"en dash", "pages 1\u2013", "10", "pages 1\u201310"},
		{"closing punctuation", "stalled", ", and stopped", "stalled, and stopped"},
		{"period", "the end", ".", "the end."},
		{"empty left", "", "text", "text"},
		{"empty right", "text", "", "text"},
		{"trims", "word ", " next", "word next"},
		{"unicode hyphen keeps hyphen", "exam\u2010", "ple", "exam-ple"},
		{"compound unicode hyphen", "self\u2010", "attention", "self-attention"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := JoinLines(tt.a, tt.b); got != tt.want {
				t.Errorf("JoinLines(%q, %q) = %q, want %q", tt.a, tt.b, got, tt.want)
			}
		})
	}
}

func TestApplyNormalizesEveryBlock(t *testing.T) {
	doc := idm.Document{
		Meta: idm.Metadata{Title: "Test", Language: "en"},
		Pages: []idm.Page{{
			Number: 1, Width: 595, Height: 842,
			Provenance: idm.ProvenanceDigital, TextCoverage: 0.4,
		}},
		Blocks: []idm.Block{
			{
				Kind: idm.KindParagraph, Text: "ef\ufb01cient  engine",
				Page: 1, BBox: idm.Rect{X0: 72, Y0: 600, X1: 500, Y1: 612},
				Confidence: 1, FontSize: 12,
			},
			{
				Kind: idm.KindHeader, Text: "C O N T E N T S",
				Page: 1, BBox: idm.Rect{X0: 72, Y0: 800, X1: 500, Y1: 812},
				Confidence: 1, FontSize: 12,
			},
		},
	}

	out := Apply(doc)

	if got, want := out.Blocks[0].Text, "efficient engine"; got != want {
		t.Errorf("block 0 text = %q, want %q", got, want)
	}
	if got, want := out.Blocks[1].Text, "CONTENTS"; got != want {
		t.Errorf("block 1 text = %q, want %q", got, want)
	}
	if err := out.Validate(); err != nil {
		t.Errorf("normalized document is invalid: %v", err)
	}

	if doc.Blocks[0].Text != "ef\ufb01cient  engine" {
		t.Error("Apply modified the caller's document")
	}
}

func TestApplyPreservesEveryFieldExceptBlocks(t *testing.T) {
	doc := idm.Document{
		Meta: idm.Metadata{
			Title: "The Long Road", Authors: []string{"A. Author"}, Language: "en",
			Publisher: "Tool Factory", Subject: "Subject", SourceHash: "abc",
			SourceName: "book.pdf",
		},
		Pages:   []idm.Page{{Number: 1, Width: 595, Height: 842, Provenance: idm.ProvenanceDigital, TextCoverage: 0.4}},
		Blocks:  []idm.Block{{Kind: idm.KindParagraph, Text: "Body.", Page: 1, BBox: idm.Rect{X0: 72, Y0: 600, X1: 500, Y1: 612}, Confidence: 1, FontSize: 12}},
		Outline: []idm.OutlineEntry{{Title: "One", Page: 1, Level: 1}},
	}

	out := Apply(doc)

	before := reflect.ValueOf(doc)
	after := reflect.ValueOf(out)
	for i := 0; i < before.NumField(); i++ {
		name := before.Type().Field(i).Name
		if name == "Blocks" {
			continue
		}
		if !reflect.DeepEqual(before.Field(i).Interface(), after.Field(i).Interface()) {
			t.Errorf("Apply changed or dropped %q", name)
		}
	}
}

func TestApplyKeepsSpansConsistentWithText(t *testing.T) {
	doc := idm.Document{
		Meta: idm.Metadata{Title: "Test", Language: "en"},
		Pages: []idm.Page{{
			Number: 1, Width: 595, Height: 842,
			Provenance: idm.ProvenanceDigital, TextCoverage: 0.4,
		}},
		Blocks: []idm.Block{{
			Kind: idm.KindParagraph, Text: "an ef\ufb01cient engine",
			Page: 1, BBox: idm.Rect{X0: 72, Y0: 600, X1: 500, Y1: 612},
			Confidence: 1, FontSize: 12,
			Spans: []idm.Span{
				{Text: "an "},
				{Text: "ef\ufb01cient", Italic: true},
				{Text: " engine"},
			},
		}},
	}

	out := Apply(doc)

	if got, want := out.Blocks[0].Text, "an efficient engine"; got != want {
		t.Errorf("text = %q, want %q", got, want)
	}
	if err := out.Validate(); err != nil {
		t.Errorf("spans no longer reconstruct the text: %v", err)
	}

	spans := out.Blocks[0].Spans
	if len(spans) != 3 {
		t.Fatalf("spans = %+v, want the three runs kept", spans)
	}
	if !spans[1].Italic || spans[1].Text != "efficient" {
		t.Errorf("italic run = %+v, want the ligature repaired inside it", spans[1])
	}
}

func TestApplyKeepsLineEndHyphenForParagraphJoin(t *testing.T) {
	doc := idm.Document{
		Meta: idm.Metadata{Title: "Test", Language: "en"},
		Pages: []idm.Page{{
			Number: 1, Width: 595, Height: 842,
			Provenance: idm.ProvenanceDigital, TextCoverage: 0.4,
		}},
		Blocks: []idm.Block{
			{
				Kind: idm.KindParagraph, Text: "a spe\x02",
				Page: 1, BBox: idm.Rect{X0: 72, Y0: 600, X1: 500, Y1: 612},
				Confidence: 1, FontSize: 12,
			},
			{
				Kind: idm.KindParagraph, Text: "cial engine",
				Page: 1, BBox: idm.Rect{X0: 72, Y0: 586, X1: 500, Y1: 598},
				Confidence: 1, FontSize: 12,
			},
		},
	}

	out := Apply(doc)
	if got, want := out.Blocks[0].Text, "a spe-"; got != want {
		t.Fatalf("first block text = %q, want %q", got, want)
	}
	if got, want := JoinLines(out.Blocks[0].Text, out.Blocks[1].Text), "a special engine"; got != want {
		t.Errorf("joined text = %q, want %q", got, want)
	}
	if err := out.Validate(); err != nil {
		t.Errorf("normalized document is invalid: %v", err)
	}
}

func TestApplyPreservesVerbatimWhitespace(t *testing.T) {
	tests := []struct {
		name string
		kind idm.Kind
		mono bool
		in   string
		want string
	}{
		{"mono keeps interior spaces", idm.KindParagraph, true, "x  =  1", "x  =  1"},
		{"mono keeps leading spaces", idm.KindParagraph, true, "  x  =  1", "  x  =  1"},
		{"code keeps indentation and newlines", idm.KindCode, true, "def f():\n    return 1", "def f():\n    return 1"},
		{"code keeps spaced caps", idm.KindCode, true, "C O N T E N T S", "C O N T E N T S"},
		{"mono keeps spaced caps", idm.KindParagraph, true, "C O N T E N T S", "C O N T E N T S"},
		{"code trailing control hyphen", idm.KindCode, true, "x = 1\x02", "x = 1-"},
		{"mono trailing control hyphen", idm.KindParagraph, true, "x = 1\x02", "x = 1-"},
		{"code cleans ligatures and controls", idm.KindCode, true, "ef\ufb01cient\x07  x\u00ad", "efficient  x-"},
		{"code composes unicode", idm.KindCode, true, "e\u0301", "\u00e9"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc := idm.Document{
				Meta: idm.Metadata{Title: "Test", Language: "en"},
				Pages: []idm.Page{{
					Number: 1, Width: 595, Height: 842,
					Provenance: idm.ProvenanceDigital, TextCoverage: 0.4,
				}},
				Blocks: []idm.Block{{
					Kind: tt.kind, Mono: tt.mono, Text: tt.in,
					Page: 1, BBox: idm.Rect{X0: 72, Y0: 600, X1: 500, Y1: 612},
					Confidence: 1, FontSize: 12,
				}},
			}

			out := Apply(doc)
			if got := out.Blocks[0].Text; got != tt.want {
				t.Errorf("text = %q, want %q", got, tt.want)
			}
			if err := out.Validate(); err != nil {
				t.Errorf("normalized document is invalid: %v", err)
			}
		})
	}
}

func TestApplyKeepsVerbatimSpansValid(t *testing.T) {
	doc := idm.Document{
		Meta: idm.Metadata{Title: "Test", Language: "en"},
		Pages: []idm.Page{{
			Number: 1, Width: 595, Height: 842,
			Provenance: idm.ProvenanceDigital, TextCoverage: 0.4,
		}},
		Blocks: []idm.Block{{
			Kind: idm.KindParagraph, Mono: true, Text: "x  =  1",
			Page: 1, BBox: idm.Rect{X0: 72, Y0: 600, X1: 500, Y1: 612},
			Confidence: 1, FontSize: 12,
			Spans: []idm.Span{
				{Text: "x  "},
				{Text: "=  1", Bold: true},
			},
		}},
	}

	out := Apply(doc)
	if got, want := out.Blocks[0].Text, "x  =  1"; got != want {
		t.Errorf("text = %q, want %q", got, want)
	}
	if err := out.Validate(); err != nil {
		t.Errorf("spans no longer reconstruct the text: %v", err)
	}
	if len(out.Blocks[0].Spans) != 2 {
		t.Fatalf("spans = %+v, want both runs kept", out.Blocks[0].Spans)
	}
}

func TestApplyDropsSpansOnCodeBlocks(t *testing.T) {
	doc := idm.Document{
		Meta: idm.Metadata{Title: "Test", Language: "en"},
		Pages: []idm.Page{{
			Number: 1, Width: 595, Height: 842,
			Provenance: idm.ProvenanceDigital, TextCoverage: 0.4,
		}},
		Blocks: []idm.Block{{
			Kind: idm.KindCode, Mono: true, Text: "x  =  1",
			Page: 1, BBox: idm.Rect{X0: 72, Y0: 600, X1: 500, Y1: 612},
			Confidence: 1, FontSize: 12,
			Spans: []idm.Span{{Text: "x  "}, {Text: "=  1"}},
		}},
	}

	out := Apply(doc)
	if out.Blocks[0].Spans != nil {
		t.Errorf("code spans = %+v, want nil", out.Blocks[0].Spans)
	}
	if err := out.Validate(); err != nil {
		t.Errorf("normalized code block is invalid: %v", err)
	}
}

func TestApplyUsesMidLineEvidenceForCompoundHyphens(t *testing.T) {
	tests := []struct {
		name       string
		evidence   []string
		line, next string
		wantLine   string
		wantJoined string
	}{
		{
			name:       "compound seen mid-line keeps hyphen",
			evidence:   []string{"The self-attention mechanism works."},
			line:       "self\x02",
			next:       "attention is useful.",
			wantLine:   "self\u2010",
			wantJoined: "self-attention is useful.",
		},
		{
			name:       "no evidence dehyphenates",
			line:       "exam\x02",
			next:       "ple follows.",
			wantLine:   "exam-",
			wantJoined: "example follows.",
		},
		{
			name:       "plain form more common dehyphenates",
			evidence:   []string{"A pretrained model works.", "Another pretrained model works.", "A pre-trained model works."},
			line:       "pre\x02",
			next:       "trained model works.",
			wantLine:   "pre-",
			wantJoined: "pretrained model works.",
		},
		{
			name:       "soft hyphen compound keeps hyphen",
			evidence:   []string{"The fine-tuned model works."},
			line:       "fine\u00ad",
			next:       "tuned model works.",
			wantLine:   "fine\u2010",
			wantJoined: "fine-tuned model works.",
		},
		{
			name:       "break inside a hyphenated word still dehyphenates",
			evidence:   []string{"The self-attention mechanism works."},
			line:       "self-atten\u00ad",
			next:       "tion mechanism works.",
			wantLine:   "self-atten-",
			wantJoined: "self-attention mechanism works.",
		},
		{
			name:       "plain word broken after an existing hyphen",
			evidence:   []string{"The fine-tuning process works."},
			line:       "fine-tun\x02",
			next:       "ing process works.",
			wantLine:   "fine-tun-",
			wantJoined: "fine-tuning process works.",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			blocks := make([]idm.Block, 0, len(tt.evidence)+2)
			add := func(text string) {
				blocks = append(blocks, idm.Block{
					Kind: idm.KindParagraph, Text: text,
					Page: 1, BBox: idm.Rect{X0: 72, Y0: 600, X1: 500, Y1: 612},
					Confidence: 1, FontSize: 12,
				})
			}
			for _, text := range tt.evidence {
				add(text)
			}
			lineIdx := len(blocks)
			add(tt.line)
			add(tt.next)

			doc := idm.Document{
				Meta: idm.Metadata{Title: "Test", Language: "en"},
				Pages: []idm.Page{{
					Number: 1, Width: 595, Height: 842,
					Provenance: idm.ProvenanceDigital, TextCoverage: 0.4,
				}},
				Blocks: blocks,
			}

			out := Apply(doc)
			if got := out.Blocks[lineIdx].Text; got != tt.wantLine {
				t.Errorf("line text = %q, want %q", got, tt.wantLine)
			}
			if got := JoinLines(out.Blocks[lineIdx].Text, out.Blocks[lineIdx+1].Text); got != tt.wantJoined {
				t.Errorf("joined = %q, want %q", got, tt.wantJoined)
			}
			if err := out.Validate(); err != nil {
				t.Errorf("normalized document is invalid: %v", err)
			}
			twice := Apply(out)
			if got := twice.Blocks[lineIdx].Text; got != out.Blocks[lineIdx].Text {
				t.Errorf("Apply is not idempotent: %q then %q", out.Blocks[lineIdx].Text, got)
			}
		})
	}
}

func TestApplyKeepsSpansOnCompoundHyphenBlock(t *testing.T) {
	block := func(text string) idm.Block {
		return idm.Block{
			Kind: idm.KindParagraph, Text: text,
			Page: 1, BBox: idm.Rect{X0: 72, Y0: 600, X1: 500, Y1: 612},
			Confidence: 1, FontSize: 12,
		}
	}
	evidence := block("The self-attention mechanism works.")
	line := block("self\x02")
	line.Spans = []idm.Span{{Text: "self\x02", Italic: true}}
	doc := idm.Document{
		Meta: idm.Metadata{Title: "Test", Language: "en"},
		Pages: []idm.Page{{
			Number: 1, Width: 595, Height: 842,
			Provenance: idm.ProvenanceDigital, TextCoverage: 0.4,
		}},
		Blocks: []idm.Block{evidence, line, block("attention is useful.")},
	}

	out := Apply(doc)
	if got, want := out.Blocks[1].Text, "self\u2010"; got != want {
		t.Fatalf("text = %q, want %q", got, want)
	}
	if err := out.Validate(); err != nil {
		t.Errorf("spans no longer reconstruct the text: %v", err)
	}
	if len(out.Blocks[1].Spans) != 1 || out.Blocks[1].Spans[0].Text != "self\u2010" {
		t.Errorf("spans = %+v, want one run with the compound hyphen", out.Blocks[1].Spans)
	}
}

func TestJoinLinesKeepsASeparatorDash(t *testing.T) {
	// A dash with a space before it separates words; gluing it to the next
	// word ("2026 -Present") changes the text a reader sees.
	if got := JoinLines("Jun 2026 -", "Present"); got != "Jun 2026 - Present" {
		t.Errorf("separator dash = %q", got)
	}
	if got := JoinLines("-", "Present"); got != "- Present" {
		t.Errorf("standalone dash = %q", got)
	}
}
