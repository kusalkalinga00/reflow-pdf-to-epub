package render

import (
	"fmt"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

// asideOpen returns the opening markup for an aside. Members of the aside
// follow until asideClose, possibly across page breaks.
func asideOpen(a *idm.Aside) string {
	if a == nil {
		return ""
	}
	return fmt.Sprintf("<aside class=\"%s\">\n", escape(a.Kind))
}

// asideClose returns the closing markup for an aside.
func asideClose() string {
	return "</aside>\n"
}
