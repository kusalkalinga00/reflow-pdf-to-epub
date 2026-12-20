package render

import (
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

// A link on a line joined to a hyphen-broken word must survive the join: the
// seam loses its hyphen instead of gaining a space, and the runs still
// describe the paragraph.
func TestMergeSpansKeepsLinksAcrossDehyphenatedJoins(t *testing.T) {
	cases := []struct {
		name  string
		first idm.Block
		want  string
	}{
		{
			name:  "hyphen removed",
			first: line("you can con-", 1, 700, 710, 10),
			want:  "you can conveniently see https://example.com",
		},
		{
			name:  "plain space join",
			first: line("you can", 1, 700, 710, 10),
			want:  "you can veniently see https://example.com",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			second := line("veniently see https://example.com", 1, 688, 698, 10)
			second.Spans = []idm.Span{
				{Text: "veniently see "},
				{Text: "https://example.com", Href: "https://example.com"},
			}

			paras := GroupParagraphs([]idm.Block{tc.first, second})
			if len(paras) != 1 {
				t.Fatalf("got %d paragraphs, want 1", len(paras))
			}
			p := paras[0]
			if p.Text != tc.want {
				t.Fatalf("text = %q, want %q", p.Text, tc.want)
			}
			if spanText(p.Spans) != p.Text {
				t.Fatalf("spans %q do not describe text %q", spanText(p.Spans), p.Text)
			}
			if got := p.Spans[len(p.Spans)-1]; got.Href != "https://example.com" {
				t.Fatalf("link lost: last span = %+v", got)
			}
		})
	}
}
