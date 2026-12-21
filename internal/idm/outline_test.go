package idm

import "testing"

func TestNormalizeTitle(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "lowercases and trims", in: "  Tokenizing   Text\t", want: "tokenizing text"},
		{name: "collapses inner whitespace", in: "Tokenizing\n  text", want: "tokenizing text"},
		{name: "applies NFC", in: "Cafe\u0301", want: "caf\u00e9"},
		{name: "folds an em dash to a space", in: "part A\u2014Synthetic wrapped title", want: "part a synthetic wrapped title"},
		{name: "folds an en dash to a space", in: "part B\u2013Synthetic reference list", want: "part b synthetic reference list"},
		{name: "folds a minus sign to a space", in: "A\u2212B", want: "a b"},
		{name: "folds a hyphen to a space", in: "A\u2010B", want: "a b"},
		{name: "folds a non-breaking hyphen to a space", in: "A\u2011B", want: "a b"},
		{name: "keeps an ASCII hyphen", in: "A-B", want: "a-b"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := NormalizeTitle(tt.in); got != tt.want {
				t.Errorf("NormalizeTitle(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestStripSectionNumber(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "dotted number", in: "2.2 Tokenizing text", want: "Tokenizing text"},
		{name: "trailing dot", in: "3.6.1. Foo", want: "Foo"},
		{name: "single number", in: "1 Introduction", want: "Introduction"},
		{name: "year is not a number", in: "1984", want: "1984"},
		{name: "digit followed by a letter", in: "3D Printing", want: "3D Printing"},
		{name: "bare number", in: "2.2", want: "2.2"},
		{name: "extra whitespace", in: "2.2\t  Tokenizing text", want: "Tokenizing text"},
		{name: "appendix number", in: "A.2 Understanding tensors", want: "Understanding tensors"},
		{name: "lowercase appendix number", in: "d.1.3 foo", want: "foo"},
		{name: "article is not a number", in: "A Tale of Two Cities", want: "A Tale of Two Cities"},
		{name: "letter with dot but no number", in: "A. Smith", want: "A. Smith"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := StripSectionNumber(tt.in); got != tt.want {
				t.Errorf("StripSectionNumber(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestIsSectionNumber(t *testing.T) {
	for in, want := range map[string]bool{
		"2.2": true, "3.6.1.": true, " 7 ": true, "A.2": true, "d.1.3": true,
		"A": false, "A.": false, "1984 AD": false, "3D": false, "2.2 Tokenizing text": false, "": false,
	} {
		if got := IsSectionNumber(in); got != want {
			t.Errorf("IsSectionNumber(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestTitleMatches(t *testing.T) {
	tests := []struct {
		name  string
		text  string
		title string
		want  bool
	}{
		{name: "numbered heading", text: "2.2 Tokenizing text", title: "Tokenizing text", want: true},
		{name: "numbered heading and title", text: "2.2 Tokenizing text", title: "2.2  tokenizing TEXT", want: true},
		{name: "numbered text with inner and trailing whitespace", text: "2.2 Tokenizing\ttext  ", title: "   tokenizing text", want: true},
		{name: "numbered title", text: "Tokenizing text", title: "2.2 Tokenizing text", want: true},
		{name: "appendix title", text: "Understanding tensors", title: "A.2 Understanding tensors", want: true},
		{name: "em dash title folded", text: "part A Synthetic wrapped title", title: "part A\u2014Synthetic wrapped title", want: true},
		{name: "em dash title folded on text side", text: "part A\u2014Synthetic wrapped title", title: "part A Synthetic wrapped title", want: true},
		{name: "en dash title folded", text: "part B Synthetic reference list", title: "part B\u2013Synthetic reference list", want: true},
		{name: "minus sign title folded", text: "Section 9 Summary", title: "Section 9\u2212Summary", want: true},
		{name: "dash folding keeps words apart", text: "one.two", title: "one two", want: false},
		{name: "different labels with dashes do not match", text: "part A Synthetic wrapped title", title: "part B\u2014Synthetic wrapped title", want: false},
		{name: "ASCII hyphen is preserved and does not match a space", text: "part A Synthetic title", title: "part A-Synthetic title", want: false},
		{name: "year matches year", text: "1984", title: "1984", want: true},
		{name: "year does not match another year", text: "1984", title: "1985", want: false},
		{name: "digit prefix is preserved", text: "3D Printing", title: "3D printing", want: true},
		{name: "digit prefix does not match the rest", text: "3D Printing", title: "Printing", want: false},
		{name: "bare number matches itself", text: "2.2", title: "2.2", want: true},
		{name: "bare number does not match a different one", text: "2.2", title: "3.3", want: false},
		{name: "inner and trailing whitespace", text: "Tokenizing\t text  ", title: " tokenizing text", want: true},
		{name: "NFC and NFD are equal", text: "Cafe\u0301", title: "caf\u00e9", want: true},
		{name: "leading space before section number", text: " 2.2 Foo", title: "Foo", want: true},
		{name: "leading tab before section number", text: "\t2.2 Foo", title: "Foo", want: true},
		{name: "NBSP after section number", text: "2.2\u00a0Foo", title: "Foo", want: true},
		{name: "differently numbered sections do not match", text: "1 Foo", title: "2 Foo", want: false},
		{name: "empty text does not match", text: "", title: "", want: false},
		{name: "empty text does not match a title", text: "", title: "2.2 Foo", want: false},
		{name: "bare number does not match a numbered title", text: "2.2", title: "2.2 Foo", want: false},
		{name: "unnumbered text matches a numbered title", text: "Foo", title: "2.2 Foo", want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := TitleMatches(tt.text, tt.title); got != tt.want {
				t.Errorf("TitleMatches(%q, %q) = %v, want %v", tt.text, tt.title, got, tt.want)
			}
		})
	}
}

func TestInHeadingWindow(t *testing.T) {
	entry := OutlineEntry{Title: "Heading", Page: 1, Level: 1, Y: 100}

	tests := []struct {
		name  string
		entry OutlineEntry
		y1    float64
		want  bool
	}{
		{name: "exact position", entry: entry, y1: 100, want: true},
		{name: "lower edge inclusive", entry: entry, y1: 82, want: true},
		{name: "upper edge inclusive", entry: entry, y1: 103, want: true},
		{name: "just below window", entry: entry, y1: 81.9, want: false},
		{name: "just above window", entry: entry, y1: 103.1, want: false},
		{name: "entry without position", entry: OutlineEntry{Y: 0}, y1: 0, want: false},
		{name: "negative position", entry: OutlineEntry{Y: -5}, y1: -5, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := InHeadingWindow(tt.entry, tt.y1); got != tt.want {
				t.Errorf("InHeadingWindow(%+v, %v) = %v, want %v", tt.entry, tt.y1, got, tt.want)
			}
		})
	}
}
