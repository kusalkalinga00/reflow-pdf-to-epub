package render

import (
	"strings"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

// annotationsXHTML renders the margin notes attached to one code listing.
func annotationsXHTML(anns []idm.CodeAnnotation) string {
	if len(anns) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("<aside class=\"listing-annotations\"><ol>")
	for _, a := range anns {
		b.WriteString("<li>")
		b.WriteString(escape(a.Text))
		b.WriteString("</li>")
	}
	b.WriteString("</ol></aside>")
	return b.String()
}
