package render

import (
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

func TestAnnotationsXHTML(t *testing.T) {
	cases := []struct {
		name string
		anns []idm.CodeAnnotation
		want string
	}{
		{
			name: "empty",
			anns: nil,
			want: "",
		},
		{
			name: "one annotation",
			anns: []idm.CodeAnnotation{{Line: 1, Text: "Margin note alpha."}},
			want: `<aside class="listing-annotations"><ol><li>Margin note alpha.</li></ol></aside>`,
		},
		{
			name: "multiple annotations are ordered and escaped",
			anns: []idm.CodeAnnotation{
				{Line: 1, Text: "first <note> & more"},
				{Line: 3, Text: "second"},
			},
			want: `<aside class="listing-annotations"><ol><li>first &lt;note&gt; &amp; more</li><li>second</li></ol></aside>`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := annotationsXHTML(tc.anns); got != tc.want {
				t.Errorf("annotationsXHTML = %q, want %q", got, tc.want)
			}
		})
	}
}
