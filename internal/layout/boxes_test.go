package layout

import (
	"reflect"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

func boxPage() idm.Page {
	return idm.Page{
		Number: 1, Width: 600, Height: 842,
		Provenance: idm.ProvenanceDigital, TextCoverage: 0.4,
	}
}

func paleBoxGraphic(r idm.Rect) idm.Graphic {
	return idm.Graphic{
		Page: 1, Kind: idm.GraphicPath, BBox: r,
		Segments: 4, Filled: true, Fill: [3]uint8{247, 245, 232},
	}
}

func TestPaleBoxesAcceptsPaleCreamBox(t *testing.T) {
	r := idm.Rect{X0: 90, Y0: 400, X1: 490, Y1: 520}
	doc := idm.Document{Pages: []idm.Page{boxPage()}, Graphics: []idm.Graphic{paleBoxGraphic(r)}}
	got := PaleBoxes(doc)
	want := map[int][]idm.Rect{1: {r}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("PaleBoxes = %+v, want %+v", got, want)
	}
}

func TestPaleBoxesRejectsNonBoxes(t *testing.T) {
	base := idm.Rect{X0: 90, Y0: 400, X1: 490, Y1: 520}
	tests := []struct {
		name string
		mut  func(*idm.Graphic)
	}{
		{
			name: "near-white full-slide background",
			mut: func(g *idm.Graphic) {
				g.Fill = [3]uint8{255, 255, 255}
				g.BBox = idm.Rect{X0: 0, Y0: 0, X1: 600, Y1: 842}
			},
		},
		{
			name: "too wide pale background",
			mut: func(g *idm.Graphic) {
				g.Fill = [3]uint8{247, 247, 248}
				g.BBox = idm.Rect{X0: 10, Y0: 100, X1: 590, Y1: 700}
			},
		},
		{name: "curved path", mut: func(g *idm.Graphic) { g.Curved = true }},
		{name: "narrow", mut: func(g *idm.Graphic) { g.BBox.X1 = 90 + 0.44*600 }},
		{name: "too wide", mut: func(g *idm.Graphic) { g.BBox.X0 = 0; g.BBox.X1 = 0.96 * 600 }},
		{name: "short", mut: func(g *idm.Graphic) { g.BBox.Y1 = g.BBox.Y0 + 24 }},
		{name: "dark fill", mut: func(g *idm.Graphic) { g.Fill = [3]uint8{199, 245, 232} }},
		{name: "not filled", mut: func(g *idm.Graphic) { g.Filled = false }},
		{name: "not a path", mut: func(g *idm.Graphic) { g.Kind = idm.GraphicImage }},
		{name: "too many segments", mut: func(g *idm.Graphic) { g.Segments = 6 }},
		{name: "bad page", mut: func(g *idm.Graphic) { g.Page = 2 }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := paleBoxGraphic(base)
			tt.mut(&g)
			doc := idm.Document{Pages: []idm.Page{boxPage()}, Graphics: []idm.Graphic{g}}
			if got := PaleBoxes(doc); len(got) != 0 {
				t.Errorf("PaleBoxes = %+v, want none", got)
			}
		})
	}
}

func TestPaleBoxesRejectsNearWhiteBelowAll250(t *testing.T) {
	// Isolates the "not all channels >= 250" rule: 400 wide on a 600-wide
	// page and 120 high passes every other criterion.
	r := idm.Rect{X0: 100, Y0: 400, X1: 500, Y1: 520}
	g := paleBoxGraphic(r)
	g.Fill = [3]uint8{251, 251, 251}
	doc := idm.Document{Pages: []idm.Page{boxPage()}, Graphics: []idm.Graphic{g}}
	if got := PaleBoxes(doc); len(got) != 0 {
		t.Errorf("PaleBoxes = %+v, want rejected for fill %v", got, g.Fill)
	}
}

func TestPaleBoxesDedupesAndSortsTopDown(t *testing.T) {
	low := idm.Rect{X0: 100, Y0: 200, X1: 500, Y1: 300}
	high := idm.Rect{X0: 100, Y0: 600, X1: 500, Y1: 700}
	dupHigh := idm.Rect{X0: 100.7, Y0: 599.5, X1: 500.4, Y1: 700.6}
	otherSameTop := idm.Rect{X0: 80, Y0: 610, X1: 480, Y1: 710}
	doc := idm.Document{
		Pages: []idm.Page{boxPage()},
		Graphics: []idm.Graphic{
			paleBoxGraphic(low),
			paleBoxGraphic(high),
			paleBoxGraphic(dupHigh),
			paleBoxGraphic(otherSameTop),
		},
	}
	got := PaleBoxes(doc)
	want := []idm.Rect{otherSameTop, high, low}
	if !reflect.DeepEqual(got[1], want) {
		t.Errorf("page 1 boxes = %+v, want %+v", got[1], want)
	}
}

func TestMarkFurnitureSkipsStructureKinds(t *testing.T) {
	var blocks []idm.Block
	for p := 1; p <= 4; p++ {
		blocks = append(blocks,
			idm.Block{
				Kind: idm.KindEquation, Page: p,
				BBox:       idm.Rect{X0: 100, Y0: 780, X1: 400, Y1: 815},
				Confidence: 0.85,
			},
			idm.Block{
				Kind: idm.KindTOCEntry, Text: "Repeated entry", Page: p,
				BBox:       idm.Rect{X0: 72, Y0: 770, X1: 400, Y1: 782},
				Confidence: 1,
				TOC:        &idm.TOCEntry{Depth: 0, Title: "Repeated entry"},
			},
			idm.Block{
				Kind: idm.KindIndexEntry, Text: "Repeated term, 1", Page: p,
				BBox:       idm.Rect{X0: 72, Y0: 750, X1: 400, Y1: 762},
				Confidence: 1,
				Index:      &idm.IndexEntry{Depth: 0},
			},
			block("Body text.", p, 72, 400, 520, 412),
		)
	}
	out := Apply(document(4, blocks...))
	for _, b := range out.Blocks {
		if b.Kind.IsFurniture() {
			t.Errorf("structure block %q was marked furniture", b.Kind)
		}
	}
}

func TestPaleBoxesSeparatesPages(t *testing.T) {
	r := idm.Rect{X0: 100, Y0: 200, X1: 500, Y1: 300}
	g1 := paleBoxGraphic(r)
	g2 := paleBoxGraphic(r)
	g2.Page = 2
	doc := idm.Document{
		Pages:    []idm.Page{boxPage(), {Number: 2, Width: 600, Height: 842, Provenance: idm.ProvenanceDigital}},
		Graphics: []idm.Graphic{g1, g2},
	}
	got := PaleBoxes(doc)
	if len(got[1]) != 1 || len(got[2]) != 1 {
		t.Errorf("PaleBoxes = %+v, want one rect per page", got)
	}
}
