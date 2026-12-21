package convert

import (
	"reflect"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/equations"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/extract"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/figures"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

func TestRequestsForSkipsPassThroughAndAlignsSlots(t *testing.T) {
	box := func(x0 float64) idm.Rect {
		return idm.Rect{X0: x0, Y0: 10, X1: x0 + 100, Y1: 110}
	}
	regions := []figures.Region{
		{Page: 1, BBox: box(0), PassThrough: 4},
		{Page: 2, BBox: box(10), PassThrough: -1},
		{Page: 3, BBox: box(20), PassThrough: -1, Raster: true},
		{Page: 4, BBox: box(30), PassThrough: -1, Cover: true},
		{Page: 5, BBox: box(40), PassThrough: 0, Cover: true},
	}

	reqs, slots := requestsFor(regions)
	want := []extract.RegionRequest{
		{Page: 2, BBox: box(10), JPEG: false},
		{Page: 3, BBox: box(20), JPEG: true},
		{Page: 4, BBox: box(30), JPEG: true},
	}
	if len(reqs) != len(want) {
		t.Fatalf("requests = %+v, want %+v", reqs, want)
	}
	for i := range want {
		if reqs[i] != want[i] {
			t.Errorf("reqs[%d] = %+v, want %+v", i, reqs[i], want[i])
		}
	}
	wantSlots := []int{1, 2, 3}
	if len(slots) != len(wantSlots) {
		t.Fatalf("slots = %v, want %v", slots, wantSlots)
	}
	for i, got := range slots {
		if got != wantSlots[i] {
			t.Errorf("slots[%d] = %d, want %d", i, got, wantSlots[i])
		}
	}
}

func TestRequestsForEmpty(t *testing.T) {
	reqs, slots := requestsFor(nil)
	if len(reqs) != 0 || len(slots) != 0 {
		t.Errorf("requestsFor(nil) = %v, %v; want empty", reqs, slots)
	}
}

func TestBatchRequestsAndSplitImages(t *testing.T) {
	box := func(x0 float64) idm.Rect {
		return idm.Rect{X0: x0, Y0: 10, X1: x0 + 100, Y1: 110}
	}
	figRegions := []figures.Region{
		{Page: 1, BBox: box(0), PassThrough: 4},
		{Page: 2, BBox: box(10), PassThrough: -1},
		{Page: 3, BBox: box(20), PassThrough: -1, Raster: true},
	}
	eqRegions := []equations.Region{
		{Page: 2, BBox: box(30)},
		{Page: 4, BBox: box(40)},
	}

	reqs, slots := batchRequests(figRegions, eqRegions)
	want := []extract.RegionRequest{
		{Page: 2, BBox: box(10), JPEG: false},
		{Page: 3, BBox: box(20), JPEG: true},
		{Page: 2, BBox: box(30), JPEG: false, DPI: 288},
		{Page: 4, BBox: box(40), JPEG: false, DPI: 288},
	}
	if !reflect.DeepEqual(reqs, want) {
		t.Fatalf("batch requests = %+v, want %+v", reqs, want)
	}
	if !reflect.DeepEqual(slots, []int{1, 2}) {
		t.Errorf("slots = %v, want [1 2]", slots)
	}

	figA := &idm.Image{Data: []byte("fig-a"), MediaType: "image/png"}
	eqA := &idm.Image{Data: []byte("eq-a"), MediaType: "image/png"}
	// Second figure render and second equation render failed (nil).
	rendered := []*idm.Image{figA, nil, eqA, nil}
	figImages, eqImages := splitImages(rendered, figRegions, eqRegions, slots)
	wantFig := []*idm.Image{nil, figA, nil}
	wantEq := []*idm.Image{eqA, nil}
	if !reflect.DeepEqual(figImages, wantFig) {
		t.Errorf("figure images = %v, want %v", figImages, wantFig)
	}
	if !reflect.DeepEqual(eqImages, wantEq) {
		t.Errorf("equation images = %v, want %v", eqImages, wantEq)
	}
	_, nilEq := splitImages(nil, figRegions, eqRegions, slots)
	if got := len(nilEq); got != len(eqRegions) {
		t.Errorf("equation image slots = %d, want %d", got, len(eqRegions))
	}
	for i, img := range nilEq {
		if img != nil {
			t.Errorf("nil rendered eqImages[%d] = %v, want nil", i, img)
		}
	}
}

func structureTableBlocks() (equation, toc, index idm.Block) {
	box := idm.Rect{X0: 70, Y0: 665, X1: 390, Y1: 700}
	equation = idm.Block{
		Kind: idm.KindEquation, Page: 1, BBox: box, Confidence: 0.85,
		Image: &idm.Image{Data: []byte("png"), MediaType: "image/png"},
		Alt:   "Equation", Words: tableWords(),
	}
	toc = idm.Block{
		Kind: idm.KindTOCEntry, Text: "Entry 1", Page: 1, BBox: box, Confidence: 1,
		TOC: &idm.TOCEntry{Depth: 0, Title: "Entry"}, Words: tableWords(),
	}
	index = idm.Block{
		Kind: idm.KindIndexEntry, Text: "term, 1", Page: 1, BBox: box, Confidence: 1,
		Index: &idm.IndexEntry{Depth: 0}, Words: tableWords(),
	}
	return equation, toc, index
}

func TestBatchSetupSkipsStructureWordsWhenGatheringTables(t *testing.T) {
	eq, toc, index := structureTableBlocks()
	out := (&Converter{rules: tableRules()}).applyTables(tableTestDoc(eq, toc, index))
	if len(out.Blocks) != 3 {
		t.Fatalf("blocks = %d, want 3 untouched: %+v", len(out.Blocks), out.Blocks)
	}
	for _, b := range out.Blocks {
		if b.Kind == idm.KindTable {
			t.Errorf("structure block words built a table: %+v", b.Table)
		}
	}
}

func TestApplyTablesKeepsStructureBlocksInsideTableRegion(t *testing.T) {
	prose := idm.Block{
		Kind: idm.KindParagraph, Text: "alpha beta gamma delta", Page: 1,
		BBox:       idm.Rect{X0: 72, Y0: 673, X1: 170, Y1: 696},
		Confidence: 1, FontSize: 10, Words: tableWords(),
	}
	eq, toc, index := structureTableBlocks()
	out := (&Converter{rules: tableRules()}).applyTables(tableTestDoc(prose, eq, toc, index))
	counts := map[idm.Kind]int{}
	for _, b := range out.Blocks {
		counts[b.Kind]++
	}
	for _, kind := range []idm.Kind{idm.KindTable, idm.KindEquation, idm.KindTOCEntry, idm.KindIndexEntry} {
		if counts[kind] != 1 {
			t.Errorf("%s blocks = %d, want 1 (all blocks: %+v)", kind, counts[kind], out.Blocks)
		}
	}
}

func TestApplyTablesSkipsFigureBlocks(t *testing.T) {
	figure := idm.Block{
		Kind:       idm.KindFigure,
		Page:       1,
		BBox:       idm.Rect{X0: 75, Y0: 670, X1: 165, Y1: 700},
		Confidence: 1,
	}

	t.Run("figure inside a recovered table survives", func(t *testing.T) {
		prose := idm.Block{
			Kind:       idm.KindParagraph,
			Text:       "alpha beta gamma delta",
			Page:       1,
			BBox:       idm.Rect{X0: 72, Y0: 673, X1: 170, Y1: 696},
			Confidence: 1,
			FontSize:   10,
			Words:      tableWords(),
		}
		fig := figure
		fig.Words = tableWords()

		out := (&Converter{rules: tableRules()}).applyTables(tableTestDoc(fig, prose))
		var sawFigure, sawTable bool
		for _, b := range out.Blocks {
			switch b.Kind {
			case idm.KindFigure:
				sawFigure = true
			case idm.KindTable:
				sawTable = true
			}
		}
		if !sawFigure {
			t.Errorf("KindFigure block was removed by table replacement: %+v", out.Blocks)
		}
		if !sawTable {
			t.Errorf("prose words did not recover a table: %+v", out.Blocks)
		}
	})

	t.Run("figure words never build a table", func(t *testing.T) {
		fig := figure
		fig.Words = tableWords()

		out := (&Converter{rules: tableRules()}).applyTables(tableTestDoc(fig))
		if len(out.Blocks) != 1 || out.Blocks[0].Kind != idm.KindFigure {
			t.Fatalf("blocks = %+v, want the single figure untouched", out.Blocks)
		}
	})
}
