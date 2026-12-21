package figures

import "github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"

// Detect finds figure regions in a document.
//
// The input is the document after normalize.Apply and before layout.Apply: one
// block per extracted line, unordered beyond extraction order. Region indexes
// are into doc.Blocks, and the returned regions are disjoint in block indexes.
// Detect is pure and reads only Blocks, Pages and Graphics.
func Detect(doc idm.Document) []Region {
	return nil
}
