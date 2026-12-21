package render

import (
	"fmt"
	"strings"
)

// indexXHTML renders one same-page run of index entries.
func indexXHTML(run []Paragraph, a *assets) string {
	resolve := func(href string) (string, bool) { return href, true }
	if a != nil && a.resolve != nil {
		resolve = a.resolve
	}
	var b strings.Builder
	b.WriteString("<ul class=\"index\">\n")
	for _, p := range run {
		depth := 0
		if p.Index != nil {
			depth = p.Index.Depth
		}
		if depth < 0 {
			depth = 0
		}
		if depth > 3 {
			depth = 3
		}
		fmt.Fprintf(&b, "<li class=\"index-depth-%d\">%s</li>\n", depth,
			inlineXHTML(p.Text, p.Spans, nil, resolve))
	}
	b.WriteString("</ul>\n")
	return b.String()
}
