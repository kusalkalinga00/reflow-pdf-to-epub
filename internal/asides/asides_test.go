package asides

import (
	"reflect"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

func TestMarkStubLeavesDocumentUnchanged(t *testing.T) {
	doc := idm.Document{
		Meta:   idm.Metadata{Title: "T", Language: "en"},
		Blocks: []idm.Block{{Kind: idm.KindParagraph, Text: "Body."}},
	}
	if got := Mark(doc); !reflect.DeepEqual(got, doc) {
		t.Errorf("Mark changed the document: %+v", got)
	}
}
