package render

import (
	"fmt"
	"strings"
)

// tocXHTML renders one same-page run of table-of-contents entries.
func tocXHTML(run []Paragraph, a *assets) string {
	var b strings.Builder
	b.WriteString("<ol class=\"toc\">\n")
	for _, p := range run {
		depth := 0
		if p.TOC != nil {
			depth = p.TOC.Depth
		}
		if depth < 0 {
			depth = 0
		}
		if depth > 3 {
			depth = 3
		}
		fmt.Fprintf(&b, "<li class=\"toc-depth-%d\">%s</li>\n", depth,
			inlineXHTML(p.Text, p.Spans, nil, func(href string) (string, bool) { return href, true }))
	}
	b.WriteString("</ol>\n")
	return b.String()
}
