// Package toc recovers printed table-of-contents pages as structure.
package toc

import "github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"

// Mark converts printed contents pages into KindTOCEntry blocks. The stub
// leaves the document unchanged.
func Mark(doc idm.Document) idm.Document {
	return doc
}
