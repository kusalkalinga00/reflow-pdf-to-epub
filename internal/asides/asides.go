// Package asides marks boxed asides and inset notes on the document.
package asides

import "github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"

// Mark attaches aside metadata to the blocks belonging to each boxed or inset
// aside. The stub leaves the document unchanged.
func Mark(doc idm.Document) idm.Document {
	return doc
}
