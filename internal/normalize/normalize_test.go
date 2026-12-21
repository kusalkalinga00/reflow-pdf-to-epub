package normalize

import (
	"reflect"
	"strings"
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
		{"\x02", "-"},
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
		{"A B C D\x02", "ABCD-"},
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
		"\x02",
		"A B C D\x02",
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
		{"unicode hyphen", "exam\u2010", "ple", "example"},
		{"caseless continuation", "\u0938\u094d\u0935-", "\u0924\u0902\u0924\u094d\u0930", "\u0938\u094d\u0935\u0924\u0902\u0924\u094d\u0930"},
		{"mark before hyphen", "\u0915\u0902-", "\u092a\u094d\u092f\u0942\u091f\u0930", "\u0915\u0902\u092a\u094d\u092f\u0942\u091f\u0930"},
		{"hyphen before marker", "instruction-", "### Response", "instruction- ### Response"},
		{"hyphen before closing paren", "exam-", ")", "exam-)"},
		{"hyphen before opening quote", "instruction-", "\u201cquoted\u201d", "instruction- \u201cquoted\u201d"},
		{"line-broken double dash", "Yes-", "-quite", "Yes--quite"},
		{"digits keep hyphen", "2020-", "2021", "2020-2021"},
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

func TestHyphenEvidenceJoinLines(t *testing.T) {
	tests := []struct {
		name     string
		evidence []string
		a, b     string
		want     string
	}{
		{
			name:     "self-attention kept by mid-line evidence",
			evidence: []string{"The self-attention mechanism works."},
			a:        "self-",
			b:        "attention is useful.",
			want:     "self-attention is useful.",
		},
		{
			name:     "pretrained more common than pre-trained",
			evidence: []string{"A pretrained model.", "Another pretrained model.", "A pre-trained model."},
			a:        "pre-",
			b:        "trained model.",
			want:     "pretrained model.",
		},
		{
			name:     "pre-trained more common than pretrained",
			evidence: []string{"A pre-trained model.", "Another pre-trained model.", "A pretrained model."},
			a:        "pre-",
			b:        "trained model.",
			want:     "pre-trained model.",
		},
		{
			name:     "in-progress joined without evidence",
			evidence: []string{"We stay in the progress of work."},
			a:        "in-",
			b:        "progress today.",
			want:     "inprogress today.",
		},
		{
			name:     "short-story joined without evidence",
			evidence: []string{"The short story is here."},
			a:        "short-",
			b:        "story today.",
			want:     "shortstory today.",
		},
		{
			name:     "booger-flavored joined without evidence",
			evidence: []string{"A booger flavored thing."},
			a:        "booger-",
			b:        "flavored thing.",
			want:     "boogerflavored thing.",
		},
		{
			name: "exam-ple joined without evidence",
			a:    "exam-",
			b:    "ple follows.",
			want: "example follows.",
		},
		{
			name:     "con-veniently joined despite con standalone word",
			evidence: []string{"The con is far from veniently."},
			a:        "con-",
			b:        "veniently done.",
			want:     "conveniently done.",
		},
		{
			name:     "124-million-parameter grounded by evidence",
			evidence: []string{"the 124-million-parameter model"},
			a:        "124-million-",
			b:        "parameter county.",
			want:     "124-million-parameter county.",
		},
		{
			name:     "04_preference-tuning-with-dpo grounded by evidence",
			evidence: []string{"the 04_preference-tuning-with-dpo adapter"},
			a:        "04_preference-tuning-",
			b:        "with-dpo settings.",
			want:     "04_preference-tuning-with-dpo settings.",
		},
		{
			name:     "Devanagari caseless continuation",
			evidence: []string{"यह स्वतंत्र है।"},
			a:        "स्व-",
			b:        "तंत्र है।",
			want:     "स्वतंत्र है।",
		},
		{
			name:     "Devanagari compound evidence needs marks",
			evidence: []string{"यह सं-प्रेषक है।"},
			a:        "सं-",
			b:        "प्रेषक है।",
			want:     "सं-प्रेषक है।",
		},
		{
			name:     "GPT-3-based keeps digit token",
			evidence: []string{"the GPT-3-based model"},
			a:        "GPT-3-",
			b:        "based system.",
			want:     "GPT-3-based system.",
		},
		{
			name:     "uppercase fragment matches lowercase evidence",
			evidence: []string{"The self-attention mechanism works."},
			a:        "SELF-",
			b:        "attention is useful.",
			want:     "SELF-attention is useful.",
		},
		{
			name:     "unicode hyphen evidence U+2010",
			evidence: []string{"A self\u2010attention model."},
			a:        "self-",
			b:        "attention now.",
			want:     "self-attention now.",
		},
		{
			name:     "unicode hyphen evidence U+2011",
			evidence: []string{"A self\u2011attention model."},
			a:        "self-",
			b:        "attention now.",
			want:     "self-attention now.",
		},
		{
			name:     "unicode hyphens in fragment and evidence",
			evidence: []string{"The state-of-the-art system."},
			a:        "state\u2011of\u2011the-",
			b:        "art system.",
			want:     "state\u2011of\u2011the-art system.",
		},
		{
			name:     "equal non-zero counts join",
			evidence: []string{"A pre-trained model.", "A pretrained model."},
			a:        "pre-",
			b:        "trained model.",
			want:     "pretrained model.",
		},
		{
			name:     "uppercase continuation unchanged",
			evidence: []string{"The self-attention mechanism works."},
			a:        "Anglo-",
			b:        "Saxon",
			want:     "Anglo-Saxon",
		},
		{
			name: "digits continuation keeps hyphen",
			a:    "2020-",
			b:    "2021",
			want: "2020-2021",
		},
		{
			name:     "line-final evidence is ignored",
			evidence: []string{"a self-attention"},
			a:        "self-",
			b:        "attention now.",
			want:     "selfattention now.",
		},
		{
			name:     "evidence is lowercased",
			evidence: []string{"The Self-Attention Mechanism works."},
			a:        "self-",
			b:        "attention now.",
			want:     "self-attention now.",
		},
		{
			name:     "trailing spaces after hyphen",
			evidence: []string{"The self-attention mechanism works."},
			a:        "self-   ",
			b:        "attention now.",
			want:     "self-attention now.",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			blocks := proseBlocks(tt.evidence...)
			ev := CollectHyphenEvidence(blocks)
			if got := ev.JoinLines(tt.a, tt.b); got != tt.want {
				t.Errorf("JoinLines(%q, %q) = %q, want %q", tt.a, tt.b, got, tt.want)
			}
		})
	}
}

func TestCollectHyphenEvidenceSkipsContinuationFirstToken(t *testing.T) {
	tests := []struct {
		name   string
		blocks []string
		line   string
		next   string
		want   string
	}{
		{
			name:   "excel-lent",
			blocks: []string{"excel\x02", "lent exercise to understand"},
			line:   "excel-",
			next:   "lent exercise to understand",
			want:   "excellent exercise to understand",
		},
		{
			name:   "booger-flavored",
			blocks: []string{"booger\x02", "flavored one once."},
			line:   "booger-",
			next:   "flavored one once.",
			want:   "boogerflavored one once.",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc := idm.Document{
				Meta: idm.Metadata{Title: "Test", Language: "en"},
				Pages: []idm.Page{{
					Number: 1, Width: 595, Height: 842,
					Provenance: idm.ProvenanceDigital, TextCoverage: 0.4,
				}},
				Blocks: proseBlocks(tt.blocks...),
			}
			out := Apply(doc)
			if got, want := out.Blocks[0].Text, tt.line; got != want {
				t.Fatalf("line text = %q, want %q", got, want)
			}
			ev := CollectHyphenEvidence(out.Blocks)
			if got := ev.JoinLines(out.Blocks[0].Text, out.Blocks[1].Text); got != tt.want {
				t.Errorf("joined = %q, want %q", got, tt.want)
			}
			first := strings.ToLower(strings.Fields(tt.next)[0])
			if count := ev.plain[first] + ev.hyphenated[first]; count != 0 {
				t.Errorf("continuation fragment %q was counted as evidence %d time(s)", first, count)
			}
		})
	}
}

func TestCollectHyphenEvidenceIgnoresMonoAndCode(t *testing.T) {
	blocks := []idm.Block{
		proseBlock("The self-attention mechanism works.", idm.KindParagraph, true),
		proseBlock("The self-attention mechanism works.", idm.KindCode, true),
	}
	ev := CollectHyphenEvidence(blocks)
	if got, want := ev.JoinLines("self-", "attention now."), "selfattention now."; got != want {
		t.Errorf("JoinLines() = %q, want %q (mono/code evidence must be ignored)", got, want)
	}
}

func TestCollectHyphenEvidenceContinuationSkipStopsAtCodeAndFirstLine(t *testing.T) {
	tests := []struct {
		name   string
		blocks []idm.Block
		word   string
	}{
		{
			name: "code block between",
			blocks: []idm.Block{
				proseBlock("foo-", idm.KindParagraph, false),
				proseBlock("code line", idm.KindCode, true),
				proseBlock("attention now", idm.KindParagraph, false),
			},
			word: "attention",
		},
		{
			name: "mono block between",
			blocks: []idm.Block{
				proseBlock("foo-", idm.KindParagraph, false),
				proseBlock("x = 1", idm.KindParagraph, true),
				proseBlock("attention now", idm.KindParagraph, false),
			},
			word: "attention",
		},
		{
			name: "first line has no mid-line token",
			blocks: []idm.Block{
				proseBlock("foo-", idm.KindParagraph, false),
				proseBlock("bar\nalpha beta gamma", idm.KindParagraph, false),
			},
			word: "alpha",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ev := CollectHyphenEvidence(tt.blocks)
			if got := ev.plain[tt.word]; got != 1 {
				t.Errorf("plain[%q] = %d, want 1", tt.word, got)
			}
		})
	}
}

func TestCollectHyphenEvidenceDropsTheLastTokenOfEveryLine(t *testing.T) {
	ev := CollectHyphenEvidence(proseBlocks("mid hyphen-word end\nother second"))
	for word, want := range map[string]int{"mid": 1, "other": 1, "end": 0, "second": 0} {
		if got := ev.plain[word]; got != want {
			t.Errorf("plain[%q] = %d, want %d", word, got, want)
		}
	}
	if got := ev.hyphenated["hyphen-word"]; got != 1 {
		t.Errorf("hyphenated[hyphen-word] = %d, want 1", got)
	}
}

func TestApplyLineEndMarkerForEvidenceJoin(t *testing.T) {
	// The marker survives Apply with trailing spaces intact, and the evidence
	// method then decides the join from the real continuation line.
	doc := idm.Document{
		Meta: idm.Metadata{Title: "Test", Language: "en"},
		Pages: []idm.Page{{
			Number: 1, Width: 595, Height: 842,
			Provenance: idm.ProvenanceDigital, TextCoverage: 0.4,
		}},
		Blocks: proseBlocks(
			"The self-attention mechanism works.",
			"self\x02   ",
			"attention is useful.",
		),
	}
	out := Apply(doc)
	if got, want := out.Blocks[1].Text, "self-"; got != want {
		t.Fatalf("line text = %q, want %q", got, want)
	}
	ev := CollectHyphenEvidence(out.Blocks)
	if got, want := ev.JoinLines(out.Blocks[1].Text, out.Blocks[2].Text), "self-attention is useful."; got != want {
		t.Errorf("joined = %q, want %q", got, want)
	}
	if err := out.Validate(); err != nil {
		t.Errorf("normalized document is invalid: %v", err)
	}
}

func TestApplyHandlesMarkerOnlyLine(t *testing.T) {
	doc := idm.Document{
		Meta: idm.Metadata{Title: "Test", Language: "en"},
		Pages: []idm.Page{{
			Number: 1, Width: 595, Height: 842,
			Provenance: idm.ProvenanceDigital, TextCoverage: 0.4,
		}},
		Blocks: proseBlocks("\x02"),
	}
	out := Apply(doc)
	if got, want := out.Blocks[0].Text, "-"; got != want {
		t.Errorf("marker-only line = %q, want %q", got, want)
	}
	if err := out.Validate(); err != nil {
		t.Errorf("normalized document is invalid: %v", err)
	}
}

func TestNilHyphenEvidenceMatchesJoinLines(t *testing.T) {
	tests := []struct{ a, b string }{
		{"the road", "bent north"},
		{"exam-", "ple"},
		{"Anglo-", "Saxon"},
		{"exam\u2010", "ple"},
		{"instruction-", "### Response"},
		{"2020-", "2021"},
		{"Jun 2026 -", "Present"},
		{"the end\u2014", "for now"},
	}
	var ev *HyphenEvidence
	for _, tt := range tests {
		if got, want := ev.JoinLines(tt.a, tt.b), JoinLines(tt.a, tt.b); got != want {
			t.Errorf("nil.JoinLines(%q, %q) = %q, want %q", tt.a, tt.b, got, want)
		}
	}
}

func TestApplyTrimsTrailingCodeNewline(t *testing.T) {
	doc := idm.Document{
		Meta: idm.Metadata{Title: "Test", Language: "en"},
		Pages: []idm.Page{{
			Number: 1, Width: 595, Height: 842,
			Provenance: idm.ProvenanceDigital, TextCoverage: 0.4,
		}},
		Blocks: []idm.Block{{
			Kind: idm.KindCode, Mono: true, Text: "func main() {\n}\n",
			Page: 1, BBox: idm.Rect{X0: 72, Y0: 600, X1: 500, Y1: 612},
			Confidence: 1, FontSize: 12,
		}},
	}

	out := Apply(doc)
	if got, want := out.Blocks[0].Text, "func main() {\n}"; got != want {
		t.Errorf("code text = %q, want %q", got, want)
	}
	if err := out.Validate(); err != nil {
		t.Errorf("normalized code block is invalid: %v", err)
	}

	blank := doc
	blank.Blocks = []idm.Block{{
		Kind: idm.KindCode, Mono: true, Text: "\n  \n",
		Page: 1, BBox: idm.Rect{X0: 72, Y0: 600, X1: 500, Y1: 612},
		Confidence: 1, FontSize: 12,
	}}
	out = Apply(blank)
	if len(out.Blocks) != 0 {
		t.Errorf("whitespace-only code blocks = %d, want dropped", len(out.Blocks))
	}
	if err := out.Validate(); err != nil {
		t.Errorf("document with dropped blank code block is invalid: %v", err)
	}
}

func proseBlock(text string, kind idm.Kind, mono bool) idm.Block {
	return idm.Block{
		Kind: kind, Mono: mono, Text: text,
		Page: 1, BBox: idm.Rect{X0: 72, Y0: 600, X1: 500, Y1: 612},
		Confidence: 1, FontSize: 12,
	}
}

func proseBlocks(texts ...string) []idm.Block {
	blocks := make([]idm.Block, len(texts))
	for i, text := range texts {
		blocks[i] = proseBlock(text, idm.KindParagraph, false)
	}
	return blocks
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

func TestTextMapsAdobeSymbolPUA(t *testing.T) {
	tests := []struct{ pua, want string }{
		// Uppercase Greek (Symbol 0x41..0x5A).
		{"\uf041", "Α"}, {"\uf042", "Β"}, {"\uf043", "Χ"}, {"\uf044", "Δ"},
		{"\uf045", "Ε"}, {"\uf046", "Φ"}, {"\uf047", "Γ"}, {"\uf048", "Η"},
		{"\uf049", "Ι"}, {"\uf04a", "ϑ"}, {"\uf04b", "Κ"}, {"\uf04c", "Λ"},
		{"\uf04d", "Μ"}, {"\uf04e", "Ν"}, {"\uf04f", "Ο"}, {"\uf050", "Π"},
		{"\uf051", "Θ"}, {"\uf052", "Ρ"}, {"\uf053", "Σ"}, {"\uf054", "Τ"},
		{"\uf055", "Υ"}, {"\uf056", "ς"}, {"\uf057", "Ω"}, {"\uf058", "Ξ"},
		{"\uf059", "Ψ"}, {"\uf05a", "Ζ"},
		// Lowercase Greek (Symbol 0x61..0x7A).
		{"\uf061", "α"}, {"\uf062", "β"}, {"\uf063", "χ"}, {"\uf064", "δ"},
		{"\uf065", "ε"}, {"\uf066", "φ"}, {"\uf067", "γ"}, {"\uf068", "η"},
		{"\uf069", "ι"}, {"\uf06a", "ϕ"}, {"\uf06b", "κ"}, {"\uf06c", "λ"},
		{"\uf06d", "μ"}, {"\uf06e", "ν"}, {"\uf06f", "ο"}, {"\uf070", "π"},
		{"\uf071", "θ"}, {"\uf072", "ρ"}, {"\uf073", "σ"}, {"\uf074", "τ"},
		{"\uf075", "υ"}, {"\uf076", "ϖ"}, {"\uf077", "ω"}, {"\uf078", "ξ"},
		{"\uf079", "ψ"}, {"\uf07a", "ζ"},
		// Symbols and operators.
		{"\uf0a1", "•"}, {"\uf0a3", "≤"}, {"\uf0a5", "∞"}, {"\uf0b1", "±"},
		{"\uf0b3", "≥"}, {"\uf0b4", "×"}, {"\uf0b9", "≠"}, {"\uf0d6", "√"},
		{"\uf0e5", "∑"},
	}

	for _, tt := range tests {
		if got := Text(tt.pua); got != tt.want {
			t.Errorf("Text(%q) = %q, want %q", tt.pua, got, tt.want)
		}
		if got := Text(tt.want); got != tt.want {
			t.Errorf("Text(%q) = %q, want idempotent", tt.want, got)
		}
	}
}

func TestTextLeavesOtherPUAAndTextAlone(t *testing.T) {
	tests := []struct{ in, want string }{
		{"\uf000\uf040\uf05b\uf060\uf07b\uf0ff", "\uf000\uf040\uf05b\uf060\uf07b\uf0ff"},
		{"\ue000\ue123", "\ue000\ue123"},
		{"plain ASCII 123", "plain ASCII 123"},
		{"\uf07721 to \uf0772T; \uf06121 to \uf0612T", "ω21 to ω2T; α21 to α2T"},
	}
	for _, tt := range tests {
		if got := Text(tt.in); got != tt.want {
			t.Errorf("Text(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestApplyMapsSymbolPUAInTextAndSpans(t *testing.T) {
	doc := idm.Document{
		Meta: idm.Metadata{Title: "Test", Language: "en"},
		Pages: []idm.Page{{
			Number: 1, Width: 595, Height: 842,
			Provenance: idm.ProvenanceDigital, TextCoverage: 0.4,
		}},
		Blocks: []idm.Block{{
			Kind: idm.KindParagraph,
			Text: "\uf06121 to \uf0772T and \uf0a1 bullets",
			Page: 1, BBox: idm.Rect{X0: 72, Y0: 600, X1: 500, Y1: 612},
			Confidence: 1, FontSize: 12,
			Spans: []idm.Span{
				{Text: "\uf06121"},
				{Text: " to "},
				{Text: "\uf0772T", Italic: true},
				{Text: " and "},
				{Text: "\uf0a1", Bold: true},
				{Text: " bullets"},
			},
		}},
	}

	out := Apply(doc)
	if got, want := out.Blocks[0].Text, "α21 to ω2T and • bullets"; got != want {
		t.Fatalf("text = %q, want %q", got, want)
	}
	if err := out.Validate(); err != nil {
		t.Fatalf("normalized document is invalid: %v", err)
	}
	wantSpans := []idm.Span{
		{Text: "α21"},
		{Text: " to "},
		{Text: "ω2T", Italic: true},
		{Text: " and "},
		{Text: "•", Bold: true},
		{Text: " bullets"},
	}
	if !reflect.DeepEqual(out.Blocks[0].Spans, wantSpans) {
		t.Errorf("spans = %+v, want %+v", out.Blocks[0].Spans, wantSpans)
	}
	if doc.Blocks[0].Text != "\uf06121 to \uf0772T and \uf0a1 bullets" {
		t.Error("Apply modified the caller's document")
	}
}

func TestApplyLeavesSymbolPUAInMonoTextAlone(t *testing.T) {
	doc := idm.Document{
		Meta: idm.Metadata{Title: "Test", Language: "en"},
		Pages: []idm.Page{{
			Number: 1, Width: 595, Height: 842,
			Provenance: idm.ProvenanceDigital, TextCoverage: 0.4,
		}},
		Blocks: []idm.Block{
			{
				Kind: idm.KindParagraph, Mono: true, Text: "\uf06121",
				Page: 1, BBox: idm.Rect{X0: 72, Y0: 600, X1: 500, Y1: 612},
				Confidence: 1, FontSize: 12,
			},
			{
				Kind: idm.KindCode, Mono: true, Text: "\uf077 == 1",
				Page: 1, BBox: idm.Rect{X0: 72, Y0: 580, X1: 500, Y1: 592},
				Confidence: 1, FontSize: 12,
			},
		},
	}

	out := Apply(doc)
	if got, want := out.Blocks[0].Text, "\uf06121"; got != want {
		t.Errorf("mono paragraph text = %q, want %q", got, want)
	}
	if got, want := out.Blocks[1].Text, "\uf077 == 1"; got != want {
		t.Errorf("code text = %q, want %q", got, want)
	}
}
