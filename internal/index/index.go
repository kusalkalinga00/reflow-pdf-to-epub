// Package index recovers printed back-of-book index pages as structure.
package index

import "github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"

// Mark converts printed index pages into KindIndexEntry blocks. The stub
// leaves the document unchanged.
func Mark(doc idm.Document) idm.Document {
	return doc
}
