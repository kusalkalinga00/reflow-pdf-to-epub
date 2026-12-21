package equations

import (
	"reflect"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/extract"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

func TestRequestsMapRegionsToPNGAt288DPI(t *testing.T) {
	bbox := idm.Rect{X0: 100, Y0: 400, X1: 300, Y1: 460}
	regions := []Region{
		{Page: 2, BBox: bbox},
		{Page: 4, BBox: idm.Rect{X0: 80, Y0: 200, X1: 320, Y1: 250}},
	}
	got := Requests(regions)
	want := []extract.RegionRequest{
		{Page: 2, BBox: bbox, JPEG: false, DPI: 288},
		{Page: 4, BBox: idm.Rect{X0: 80, Y0: 200, X1: 320, Y1: 250}, JPEG: false, DPI: 288},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Requests = %+v, want %+v", got, want)
	}
	if len(Requests(nil)) != 0 {
		t.Errorf("Requests(nil) returned %d requests, want 0", len(Requests(nil)))
	}
}

func TestStubsAreNoOps(t *testing.T) {
	doc := idm.Document{
		Meta:   idm.Metadata{Title: "T", Language: "en"},
		Blocks: []idm.Block{{Kind: idm.KindParagraph, Text: "Body."}},
	}
	if got := Detect(doc, nil); got != nil {
		t.Errorf("Detect = %+v, want nil", got)
	}
	if got := Apply(doc, []Region{{Page: 1}}, nil); !reflect.DeepEqual(got, doc) {
		t.Errorf("Apply changed the document: %+v", got)
	}
}
