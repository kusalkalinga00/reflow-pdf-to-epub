package extract

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/responses"
)

func recoveryChar(text, font string, left, bottom, right, top float64) *responses.GetPageTextStructuredChar {
	c := char(text, left, bottom, right, top)
	c.FontInformation = &responses.FontInformation{
		Name:         font,
		Size:         10,
		RenderedSize: 10,
	}
	return c
}

func validSurrogatePair(font string) []*responses.GetPageTextStructuredChar {
	return []*responses.GetPageTextStructuredChar{
		recoveryChar("\uFFFD", font, 10, 100, 20, 110),
		recoveryChar("\uFFFD", font, 10, 100, 20, 110),
	}
}

func TestIsMathExtensionFont(t *testing.T) {
	tests := []struct {
		font string
		want bool
	}{
		{font: "CMEX10", want: true},
		{font: "CMEX8", want: true},
		{font: "BZIVMZ+CMEX10", want: true},
		{font: "txexs", want: true},
		{font: "TXEXS", want: true},
		{font: "LMEX10", want: true},
		{font: "pxexa", want: true},
		{font: "CMR10", want: false},
		{font: "CMSY10", want: false},
		{font: "NotoColorEmoji", want: false},
		{font: "WP-IconicSymbolsA", want: false},
		{font: "", want: false},
	}
	for _, tc := range tests {
		t.Run(tc.font, func(t *testing.T) {
			if got := isMathExtensionFont(tc.font); got != tc.want {
				t.Errorf("isMathExtensionFont(%q) = %v, want %v", tc.font, got, tc.want)
			}
		})
	}
}

func TestRecoverSurrogatePairJoinsAndKeepsFirstHalf(t *testing.T) {
	chars := validSurrogatePair("MUFUZY+NotoColorEmoji")
	metrics := []charMetrics{
		{originX: 7, renderedSize: 12},
		{originX: 7, renderedSize: 12},
	}
	api := &fakeTextPage{count: 2, unicodes: []uint{0xD83D, 0xDE00}}

	got, gotMetrics := recoverPageChars(api, requests.Page{}, chars, metrics)

	want := "\U0001F600"
	if len(got) != 1 {
		t.Fatalf("got %d chars, want 1", len(got))
	}
	if got[0].Text != want {
		t.Errorf("text = %q, want %q", got[0].Text, want)
	}
	if got[0].PointPosition != chars[0].PointPosition {
		t.Errorf("box = %+v, want first half's %+v", got[0].PointPosition, chars[0].PointPosition)
	}
	if got[0].FontInformation == nil || got[0].FontInformation.Name != "MUFUZY+NotoColorEmoji" {
		t.Errorf("font = %+v, want first half's NotoColorEmoji", got[0].FontInformation)
	}
	if len(gotMetrics) != 1 || gotMetrics[0].originX != 7 {
		t.Errorf("metrics = %+v, want only the first half's", gotMetrics)
	}
	if api.unicodeCalls != 2 {
		t.Errorf("GetUnicode calls = %d, want 2", api.unicodeCalls)
	}
	if api.closed != 1 {
		t.Errorf("text page closed %d times, want 1", api.closed)
	}
}

func TestRecoverSurrogateLeavesUnpairedAndGenuineAlone(t *testing.T) {
	tests := []struct {
		name     string
		chars    []*responses.GetPageTextStructuredChar
		unicodes []uint
	}{
		{
			name:     "lone high",
			chars:    validSurrogatePair("Emoji")[:1],
			unicodes: []uint{0xD83D},
		},
		{
			name:     "lone low",
			chars:    validSurrogatePair("Emoji")[:1],
			unicodes: []uint{0xDE00},
		},
		{
			name: "two genuine replacement characters",
			chars: []*responses.GetPageTextStructuredChar{
				recoveryChar("\uFFFD", "Emoji", 10, 100, 20, 110),
				recoveryChar("\uFFFD", "Emoji", 10, 100, 20, 110),
			},
			unicodes: []uint{0xFFFD, 0xFFFD},
		},
		{
			name: "pair split by a line break",
			chars: []*responses.GetPageTextStructuredChar{
				recoveryChar("\uFFFD", "Emoji", 10, 100, 20, 110),
				recoveryChar("\n", "Emoji", 10, 100, 20, 110),
				recoveryChar("\uFFFD", "Emoji", 10, 90, 20, 100),
			},
			unicodes: []uint{0xD83D, '\n', 0xDE00},
		},
		{
			name: "pair with different boxes",
			chars: []*responses.GetPageTextStructuredChar{
				recoveryChar("\uFFFD", "Emoji", 10, 100, 20, 110),
				recoveryChar("\uFFFD", "Emoji", 10, 90, 20, 100),
			},
			unicodes: []uint{0xD83D, 0xDE00},
		},
		{
			name: "pair with different fonts",
			chars: []*responses.GetPageTextStructuredChar{
				recoveryChar("\uFFFD", "EmojiA", 10, 100, 20, 110),
				recoveryChar("\uFFFD", "EmojiB", 10, 100, 20, 110),
			},
			unicodes: []uint{0xD83D, 0xDE00},
		},
		{
			name:     "non-surrogate raw value",
			chars:    validSurrogatePair("Emoji")[:1],
			unicodes: []uint{0x0041},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			api := &fakeTextPage{count: len(tc.chars), unicodes: tc.unicodes}
			metrics := make([]charMetrics, len(tc.chars))
			got, gotMetrics := recoverPageChars(api, requests.Page{}, tc.chars, metrics)
			if len(got) != len(tc.chars) {
				t.Fatalf("got %d chars, want %d unchanged", len(got), len(tc.chars))
			}
			if len(gotMetrics) != len(metrics) {
				t.Fatalf("got %d metrics, want %d unchanged", len(gotMetrics), len(metrics))
			}
			for i := range tc.chars {
				if got[i].Text != tc.chars[i].Text {
					t.Errorf("char %d text = %q, want %q", i, got[i].Text, tc.chars[i].Text)
				}
			}
		})
	}
}

func TestRecoverAcceptsDirectValueAboveBMP(t *testing.T) {
	chars := []*responses.GetPageTextStructuredChar{
		recoveryChar("\uFFFD", "Emoji", 10, 100, 20, 110),
	}
	metrics := []charMetrics{{originX: 3}}
	api := &fakeTextPage{count: 1, unicodes: []uint{0x1F680}}

	got, gotMetrics := recoverPageChars(api, requests.Page{}, chars, metrics)
	if len(got) != 1 || got[0].Text != "\U0001F680" {
		t.Fatalf("got %+v, want rocket from direct code point", got)
	}
	if len(gotMetrics) != 1 || gotMetrics[0].originX != 3 {
		t.Errorf("metrics = %+v, want first char's metrics", gotMetrics)
	}
	if api.unicodeCalls != 1 {
		t.Errorf("GetUnicode calls = %d, want 1", api.unicodeCalls)
	}
}

func TestRecoverSurrogatePairWorksWithoutMetrics(t *testing.T) {
	chars := validSurrogatePair("NewTXMI")
	api := &fakeTextPage{
		count:    2,
		unicodes: []uint{0xD835, 0xDF16},
		looseErr: errors.New("experimental unsupported"),
	}
	metrics := loadPageMetrics(api, requests.Page{}, chars)
	if metrics != nil {
		t.Fatalf("metrics = %+v, want nil", metrics)
	}

	got, gotMetrics := recoverPageChars(api, requests.Page{}, chars, metrics)
	if len(got) != 1 || got[0].Text != "\U0001D716" {
		t.Fatalf("got %+v, want one mathematical italic epsilon", got)
	}
	if gotMetrics != nil {
		t.Errorf("metrics = %+v, want nil", gotMetrics)
	}
	if api.unicodeCalls != 2 {
		t.Errorf("GetUnicode calls = %d, want 2", api.unicodeCalls)
	}
}

func TestRecoverNoUnicodeCallsWithoutReplacementChar(t *testing.T) {
	chars := []*responses.GetPageTextStructuredChar{
		recoveryChar("a", "CMR10", 10, 100, 15, 110),
		recoveryChar("b", "CMR10", 15, 100, 20, 110),
	}
	api := &fakeTextPage{count: 2}

	got, gotMetrics := recoverPageChars(api, requests.Page{}, chars, nil)
	if len(got) != 2 || got[0] != chars[0] || got[1] != chars[1] {
		t.Fatalf("chars changed: %+v", got)
	}
	if gotMetrics != nil {
		t.Errorf("metrics = %+v, want nil", gotMetrics)
	}
	if api.unicodeCalls != 0 {
		t.Errorf("GetUnicode calls = %d, want 0", api.unicodeCalls)
	}
	if api.closed != 0 {
		t.Errorf("text page opened for a page without replacement characters (closed=%d)", api.closed)
	}
}

func TestRecoverDropsMathExtensionVariationSelectorsWithMetrics(t *testing.T) {
	chars := []*responses.GetPageTextStructuredChar{
		recoveryChar("\u222B", "CMEX10", 10, 100, 20, 130),
		recoveryChar("\uFE02", "CMEX10", 10, 130, 20, 140),
		recoveryChar("x", "CMR10", 20, 100, 25, 108),
	}
	metrics := []charMetrics{{originX: 1}, {originX: 2}, {originX: 3}}
	api := &fakeTextPage{count: 3}

	got, gotMetrics := recoverPageChars(api, requests.Page{}, chars, metrics)
	if len(got) != 2 || got[0].Text != "\u222B" || got[1].Text != "x" {
		t.Fatalf("chars = %+v, want integral and x", got)
	}
	if len(gotMetrics) != 2 || gotMetrics[0].originX != 1 || gotMetrics[1].originX != 3 {
		t.Errorf("metrics = %+v, want origins 1 and 3", gotMetrics)
	}
	if api.unicodeCalls != 0 {
		t.Errorf("GetUnicode calls = %d, want 0", api.unicodeCalls)
	}
}

func TestRecoverDropsVariationSelectorsOnlyFromMathsExtensionFonts(t *testing.T) {
	for _, font := range []string{"CMEX10", "CMEX8", "BZIVMZ+CMEX10", "txexs"} {
		t.Run("drop "+font, func(t *testing.T) {
			chars := []*responses.GetPageTextStructuredChar{
				recoveryChar("A", font, 10, 100, 15, 110),
				recoveryChar("\uFE01", font, 10, 100, 15, 110),
				recoveryChar("\uFE02", font, 10, 100, 15, 110),
				recoveryChar("\uFE03", font, 10, 100, 15, 110),
				recoveryChar("B", font, 15, 100, 20, 110),
			}
			api := &fakeTextPage{count: len(chars)}
			got, _ := recoverPageChars(api, requests.Page{}, chars, nil)
			if len(got) != 2 || got[0].Text != "A" || got[1].Text != "B" {
				t.Fatalf("chars = %+v, want only A and B", got)
			}
		})
	}

	for _, font := range []string{"CMR10", "Symbol", "NotoColorEmoji", "FontAwesome"} {
		t.Run("keep from "+font, func(t *testing.T) {
			chars := []*responses.GetPageTextStructuredChar{
				recoveryChar("\uFE01", font, 10, 100, 15, 110),
				recoveryChar("\uFE02", font, 10, 100, 15, 110),
				recoveryChar("\uFE03", font, 10, 100, 15, 110),
			}
			api := &fakeTextPage{count: len(chars)}
			got, _ := recoverPageChars(api, requests.Page{}, chars, nil)
			if len(got) != 3 {
				t.Fatalf("got %d chars, want all 3 kept", len(got))
			}
			for i, c := range got {
				if c.Text != chars[i].Text {
					t.Errorf("char %d = %q, want %q", i, c.Text, chars[i].Text)
				}
			}
		})
	}
}

func TestRecoverKeepsEmojiPresentationAndOtherSelectors(t *testing.T) {
	for _, font := range []string{"NotoColorEmoji", "CMEX10", "txexs"} {
		t.Run(font, func(t *testing.T) {
			chars := []*responses.GetPageTextStructuredChar{
				recoveryChar("\u2764", font, 10, 100, 20, 110),
				recoveryChar("\uFE0F", font, 10, 100, 20, 110),
				recoveryChar("\uFE00", font, 10, 100, 20, 110),
				recoveryChar("\uFE0E", font, 10, 100, 20, 110),
				recoveryChar("\U000E0100", font, 10, 100, 20, 110),
			}
			api := &fakeTextPage{count: len(chars)}
			got, _ := recoverPageChars(api, requests.Page{}, chars, nil)
			if len(got) != len(chars) {
				t.Fatalf("got %d chars, want all %d kept", len(got), len(chars))
			}
			for i := range chars {
				if got[i].Text != chars[i].Text {
					t.Errorf("char %d = %q, want %q", i, got[i].Text, chars[i].Text)
				}
			}
		})
	}
}

func TestRecoverMapsMathExtensionSymbolsToUnicode(t *testing.T) {
	want := map[rune]rune{
		0xF8EB: 0x239B, 0xF8EC: 0x239C, 0xF8ED: 0x239D,
		0xF8EE: 0x23A1, 0xF8EF: 0x23A2, 0xF8F0: 0x23A3,
		0xF8F1: 0x23A7, 0xF8F2: 0x23A8, 0xF8F3: 0x23A9,
		0xF8F4: 0x23AA,
		0xF8F5: 0x23AE,
		0xF8F6: 0x239E, 0xF8F7: 0x239F, 0xF8F8: 0x23A0,
		0xF8F9: 0x23A4, 0xF8FA: 0x23A5, 0xF8FB: 0x23A6,
		0xF8FC: 0x23AB, 0xF8FD: 0x23AC, 0xF8FE: 0x23AD,
	}
	var chars []*responses.GetPageTextStructuredChar
	for src := rune(0xF8EB); src <= 0xF8FE; src++ {
		chars = append(chars, recoveryChar(string(src), "BZIVMZ+CMEX10", 10, 100, 20, 110))
	}
	// U+FE02 from txexs is dropped alongside the mapping.
	chars = append(chars, recoveryChar("X", "txexs", 20, 100, 25, 110), recoveryChar("\uFE02", "txexs", 25, 100, 30, 110))
	metrics := make([]charMetrics, len(chars))
	for i := range metrics {
		metrics[i] = charMetrics{originX: float64(i)}
	}
	api := &fakeTextPage{count: len(chars)}

	got, gotMetrics := recoverPageChars(api, requests.Page{}, chars, metrics)
	if len(got) != len(want)+1 {
		t.Fatalf("got %d chars, want %d mapped plus X", len(got), len(want))
	}
	for i := rune(0xF8EB); i <= 0xF8FE; i++ {
		idx := int(i - 0xF8EB)
		if got[idx].Text != string(want[i]) {
			t.Errorf("U+%04X mapped to %q, want U+%04X", i, got[idx].Text, want[i])
		}
		if got[idx].FontInformation == nil || got[idx].FontInformation.Name != "BZIVMZ+CMEX10" {
			t.Errorf("U+%04X lost its font: %+v", i, got[idx].FontInformation)
		}
		if gotMetrics[idx].originX != float64(idx) {
			t.Errorf("U+%04X metrics origin = %v, want %d", i, gotMetrics[idx].originX, idx)
		}
	}
	if got[len(want)].Text != "X" || gotMetrics[len(want)].originX != float64(len(want)) {
		t.Errorf("trailing X/metrics misaligned: %q %+v", got[len(want)].Text, gotMetrics[len(want)])
	}
	if api.unicodeCalls != 0 {
		t.Errorf("GetUnicode calls = %d, want 0", api.unicodeCalls)
	}
}

func TestRecoverKeepsPrivateUseIconsFromOtherFonts(t *testing.T) {
	chars := []*responses.GetPageTextStructuredChar{
		recoveryChar("\uF8EB", "WP-IconicSymbolsA", 10, 100, 20, 110),
		recoveryChar("\uF8F0", "FontAwesome", 10, 100, 20, 110),
		recoveryChar("\uF8FE", "Arial", 10, 100, 20, 110),
	}
	api := &fakeTextPage{count: len(chars)}
	got, _ := recoverPageChars(api, requests.Page{}, chars, nil)
	if len(got) != len(chars) {
		t.Fatalf("got %d chars, want all kept", len(got))
	}
	for i := range chars {
		if got[i].Text != chars[i].Text {
			t.Errorf("char %d = %q, want icon %q kept", i, got[i].Text, chars[i].Text)
		}
	}
}

func TestRecoverUnicodeErrorLeavesReplacementChars(t *testing.T) {
	chars := validSurrogatePair("Emoji")
	api := &fakeTextPage{count: 2, unicodeErr: errors.New("unicode failed")}
	got, gotMetrics := recoverPageChars(api, requests.Page{}, chars, []charMetrics{{}, {}})
	if len(got) != 2 || len(gotMetrics) != 2 {
		t.Fatalf("got %d chars and %d metrics, want both unchanged", len(got), len(gotMetrics))
	}
	if api.closed != 1 {
		t.Errorf("text page closed %d times, want 1", api.closed)
	}
	for i := range got {
		if got[i].Text != "\uFFFD" {
			t.Errorf("char %d = %q, want U+FFFD", i, got[i].Text)
		}
	}
}

// TestExtractRecoversLetterAboveBMP drives a real page whose font maps "A" to
// U+1D44E, which PDFium's structured text reports as two replacement
// characters.
func TestExtractRecoversLetterAboveBMP(t *testing.T) {
	content := "BT /F1 12 Tf 72 700 Td (A) Tj ET\n"
	cmap := "/CIDInit /ProcSet findresource begin\n12 dict begin\nbegincmap\n" +
		"/CMapName /T def\n/CMapType 2 def\n" +
		"1 begincodespacerange\n<00> <FF>\nendcodespacerange\n" +
		"1 beginbfchar\n<41> <D835DC4E>\nendbfchar\nendcmap\nend\nend\n"
	pdf := assemblePDF([]string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 5 0 R >> >> /Contents 4 0 R >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(content), content),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /ToUnicode 6 0 R >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(cmap), cmap),
	})

	e := newRegionExtractor(t)
	doc, err := e.ExtractDoc(context.Background(), bytes.NewReader(pdf), int64(len(pdf)), ExtractOptions{})
	if err != nil {
		t.Fatalf("ExtractDoc: %v", err)
	}
	if len(doc.Blocks) != 1 || doc.Blocks[0].Text != "\U0001D44E" {
		t.Fatalf("blocks = %+v, want one block holding U+1D44E", doc.Blocks)
	}
}
