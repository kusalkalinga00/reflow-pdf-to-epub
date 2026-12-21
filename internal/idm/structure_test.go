package idm

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func structureBase() Document {
	return validDocument()
}

func validEquationBlock() Block {
	return Block{
		Kind: KindEquation, Page: 2,
		BBox:       Rect{X0: 100, Y0: 400, X1: 400, Y1: 500},
		Confidence: 0.85, Column: 0,
		Alt:   "Equation",
		Image: &Image{Data: []byte("png"), MediaType: "image/png"},
	}
}

func TestNewKindsAreValid(t *testing.T) {
	for _, k := range []Kind{KindEquation, KindTOCEntry, KindIndexEntry} {
		if !k.Valid() {
			t.Errorf("%q.Valid() = false, want true", k)
		}
		if k.IsFurniture() {
			t.Errorf("%q.IsFurniture() = true, want false", k)
		}
	}
}

func TestValidateStructureFieldsPass(t *testing.T) {
	doc := structureBase()
	doc.Blocks = append(doc.Blocks,
		validEquationBlock(),
		Block{
			Kind: KindTOCEntry, Text: "1 Introduction 17", Page: 2,
			BBox: Rect{X0: 72, Y0: 600, X1: 400, Y1: 612}, Confidence: 1,
			TOC: &TOCEntry{Depth: 3, Prefix: "1", Title: "Introduction", Label: "17"},
		},
		Block{
			Kind: KindIndexEntry, Text: "attention mechanisms, 41", Page: 2,
			BBox: Rect{X0: 72, Y0: 580, X1: 400, Y1: 592}, Confidence: 1,
			Index: &IndexEntry{Depth: 2},
		},
		Block{
			Kind: KindCode, Text: "a\nb\nc", Mono: true, Page: 2,
			BBox: Rect{X0: 72, Y0: 300, X1: 300, Y1: 340}, Confidence: 1,
			Annotations: []CodeAnnotation{
				{Line: 0, Text: "whole listing"},
				{Line: 1, Text: "first"},
				{Line: 3, Text: "last"},
			},
		},
		Block{
			Kind: KindParagraph, Text: "NOTE", Page: 2,
			BBox: Rect{X0: 90, Y0: 260, X1: 200, Y1: 270}, Confidence: 1,
			Aside: &Aside{ID: "aside-1", Kind: "note", Title: "NOTE", Role: "title"},
		},
		Block{
			Kind: KindParagraph, Text: "Body of the note.", Page: 2,
			BBox: Rect{X0: 90, Y0: 240, X1: 400, Y1: 250}, Confidence: 1,
			Aside: &Aside{ID: "aside-1", Kind: "note", Title: "NOTE", Role: "body"},
			Spans: []Span{
				{Text: "Body of the "},
				{Text: "note", Sub: true},
				{Text: "."},
			},
		},
	)
	if err := doc.Validate(); err != nil {
		t.Fatalf("Validate() = %v, want nil", err)
	}
}

func TestValidateStructureMutations(t *testing.T) {
	tests := []struct {
		name string
		doc  func() Document
		path string
	}{
		{
			name: "equation without image",
			doc: func() Document {
				d := structureBase()
				b := validEquationBlock()
				b.Image = nil
				d.Blocks = append(d.Blocks, b)
				return d
			},
			path: "blocks[3].image",
		},
		{
			name: "equation image without data",
			doc: func() Document {
				d := structureBase()
				b := validEquationBlock()
				b.Image.Data = nil
				d.Blocks = append(d.Blocks, b)
				return d
			},
			path: "blocks[3].image",
		},
		{
			name: "alt on a paragraph",
			doc: func() Document {
				d := structureBase()
				d.Blocks[1].Alt = "text"
				return d
			},
			path: "blocks[1].alt",
		},
		{
			name: "toc entry without toc",
			doc: func() Document {
				d := structureBase()
				d.Blocks = append(d.Blocks, Block{
					Kind: KindTOCEntry, Text: "Entry 1", Page: 2,
					BBox: Rect{X0: 72, Y0: 600, X1: 300, Y1: 612}, Confidence: 1,
				})
				return d
			},
			path: "blocks[3].toc",
		},
		{
			name: "toc on a paragraph",
			doc: func() Document {
				d := structureBase()
				d.Blocks[1].TOC = &TOCEntry{Depth: 0, Title: "x"}
				return d
			},
			path: "blocks[1].toc",
		},
		{
			name: "toc depth too deep",
			doc: func() Document {
				d := structureBase()
				d.Blocks = append(d.Blocks, Block{
					Kind: KindTOCEntry, Text: "Entry 1", Page: 2,
					BBox: Rect{X0: 72, Y0: 600, X1: 300, Y1: 612}, Confidence: 1,
					TOC: &TOCEntry{Depth: 4, Title: "Entry"},
				})
				return d
			},
			path: "blocks[3].toc.depth",
		},
		{
			name: "toc depth negative",
			doc: func() Document {
				d := structureBase()
				d.Blocks = append(d.Blocks, Block{
					Kind: KindTOCEntry, Text: "Entry 1", Page: 2,
					BBox: Rect{X0: 72, Y0: 600, X1: 300, Y1: 612}, Confidence: 1,
					TOC: &TOCEntry{Depth: -1, Title: "Entry"},
				})
				return d
			},
			path: "blocks[3].toc.depth",
		},
		{
			name: "index entry without index",
			doc: func() Document {
				d := structureBase()
				d.Blocks = append(d.Blocks, Block{
					Kind: KindIndexEntry, Text: "Entry, 1", Page: 2,
					BBox: Rect{X0: 72, Y0: 600, X1: 300, Y1: 612}, Confidence: 1,
				})
				return d
			},
			path: "blocks[3].index",
		},
		{
			name: "index on a paragraph",
			doc: func() Document {
				d := structureBase()
				d.Blocks[1].Index = &IndexEntry{Depth: 1}
				return d
			},
			path: "blocks[1].index",
		},
		{
			name: "index depth out of range",
			doc: func() Document {
				d := structureBase()
				d.Blocks = append(d.Blocks, Block{
					Kind: KindIndexEntry, Text: "Entry, 1", Page: 2,
					BBox: Rect{X0: 72, Y0: 600, X1: 300, Y1: 612}, Confidence: 1,
					Index: &IndexEntry{Depth: 4},
				})
				return d
			},
			path: "blocks[3].index.depth",
		},
		{
			name: "annotations on a paragraph",
			doc: func() Document {
				d := structureBase()
				d.Blocks[1].Annotations = []CodeAnnotation{{Line: 0, Text: "note"}}
				return d
			},
			path: "blocks[1].annotations",
		},
		{
			name: "annotation line past code end",
			doc: func() Document {
				d := structureBase()
				d.Blocks = append(d.Blocks, Block{
					Kind: KindCode, Text: "a\nb", Mono: true, Page: 2,
					BBox: Rect{X0: 72, Y0: 300, X1: 300, Y1: 320}, Confidence: 1,
					Annotations: []CodeAnnotation{{Line: 3, Text: "past"}},
				})
				return d
			},
			path: "blocks[3].annotations[0].line",
		},
		{
			name: "annotation line negative",
			doc: func() Document {
				d := structureBase()
				d.Blocks = append(d.Blocks, Block{
					Kind: KindCode, Text: "a\nb", Mono: true, Page: 2,
					BBox: Rect{X0: 72, Y0: 300, X1: 300, Y1: 320}, Confidence: 1,
					Annotations: []CodeAnnotation{{Line: -1, Text: "before"}},
				})
				return d
			},
			path: "blocks[3].annotations[0].line",
		},
		{
			name: "annotation empty text",
			doc: func() Document {
				d := structureBase()
				d.Blocks = append(d.Blocks, Block{
					Kind: KindCode, Text: "a", Mono: true, Page: 2,
					BBox: Rect{X0: 72, Y0: 300, X1: 300, Y1: 320}, Confidence: 1,
					Annotations: []CodeAnnotation{{Line: 1, Text: "  "}},
				})
				return d
			},
			path: "blocks[3].annotations[0].text",
		},
		{
			name: "aside empty id",
			doc: func() Document {
				d := structureBase()
				d.Blocks = append(d.Blocks, Block{
					Kind: KindParagraph, Text: "body", Page: 2,
					BBox: Rect{X0: 72, Y0: 300, X1: 300, Y1: 320}, Confidence: 1,
					Aside: &Aside{ID: "", Kind: "note", Role: "body"},
				})
				return d
			},
			path: "blocks[3].aside.id",
		},
		{
			name: "aside unknown kind",
			doc: func() Document {
				d := structureBase()
				d.Blocks = append(d.Blocks, Block{
					Kind: KindParagraph, Text: "body", Page: 2,
					BBox: Rect{X0: 72, Y0: 300, X1: 300, Y1: 320}, Confidence: 1,
					Aside: &Aside{ID: "aside-1", Kind: "callout", Role: "body"},
				})
				return d
			},
			path: "blocks[3].aside.kind",
		},
		{
			name: "aside unknown role",
			doc: func() Document {
				d := structureBase()
				d.Blocks = append(d.Blocks, Block{
					Kind: KindParagraph, Text: "body", Page: 2,
					BBox: Rect{X0: 72, Y0: 300, X1: 300, Y1: 320}, Confidence: 1,
					Aside: &Aside{ID: "aside-1", Kind: "note", Role: "caption"},
				})
				return d
			},
			path: "blocks[3].aside.role",
		},
		{
			name: "aside on furniture",
			doc: func() Document {
				d := structureBase()
				d.Blocks = append(d.Blocks, Block{
					Kind: KindHeader, Text: "Header", Page: 2,
					BBox: Rect{X0: 72, Y0: 800, X1: 300, Y1: 815}, Confidence: 1,
					Aside: &Aside{ID: "aside-1", Kind: "note", Role: "body"},
				})
				return d
			},
			path: "blocks[3].aside",
		},
		{
			name: "aside mixes kind on shared id",
			doc: func() Document {
				d := structureBase()
				d.Blocks = append(d.Blocks,
					Block{
						Kind: KindParagraph, Text: "title", Page: 2,
						BBox: Rect{X0: 72, Y0: 320, X1: 300, Y1: 340}, Confidence: 1,
						Aside: &Aside{ID: "aside-1", Kind: "note", Title: "NOTE", Role: "title"},
					},
					Block{
						Kind: KindParagraph, Text: "body", Page: 2,
						BBox: Rect{X0: 72, Y0: 300, X1: 300, Y1: 320}, Confidence: 1,
						Aside: &Aside{ID: "aside-1", Kind: "exercise", Title: "NOTE", Role: "body"},
					},
				)
				return d
			},
			path: "blocks[4].aside.kind",
		},
		{
			name: "aside mixes title on shared id",
			doc: func() Document {
				d := structureBase()
				d.Blocks = append(d.Blocks,
					Block{
						Kind: KindParagraph, Text: "title", Page: 2,
						BBox: Rect{X0: 72, Y0: 320, X1: 300, Y1: 340}, Confidence: 1,
						Aside: &Aside{ID: "aside-1", Kind: "note", Title: "NOTE", Role: "title"},
					},
					Block{
						Kind: KindParagraph, Text: "body", Page: 2,
						BBox: Rect{X0: 72, Y0: 300, X1: 300, Y1: 320}, Confidence: 1,
						Aside: &Aside{ID: "aside-1", Kind: "note", Title: "OTHER", Role: "body"},
					},
				)
				return d
			},
			path: "blocks[4].aside.title",
		},
		{
			name: "aside mixes continued on shared id",
			doc: func() Document {
				d := structureBase()
				d.Blocks = append(d.Blocks,
					Block{
						Kind: KindParagraph, Text: "one", Page: 2,
						BBox: Rect{X0: 72, Y0: 320, X1: 300, Y1: 340}, Confidence: 1,
						Aside: &Aside{ID: "aside-1", Kind: "note", Role: "body"},
					},
					Block{
						Kind: KindParagraph, Text: "two", Page: 2,
						BBox: Rect{X0: 72, Y0: 300, X1: 300, Y1: 320}, Confidence: 1,
						Aside: &Aside{ID: "aside-1", Kind: "note", Role: "body", Continued: true},
					},
				)
				return d
			},
			path: "blocks[4].aside.continued",
		},
		{
			name: "span both sub and super",
			doc: func() Document {
				d := structureBase()
				d.Blocks[1].Spans = []Span{
					{Text: "The road bent north and the "},
					{Text: "engine", Sub: true, Super: true},
					{Text: " never stalled."},
				}
				return d
			},
			path: "blocks[1].spans[1]",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.doc().Validate()
			if err == nil {
				t.Fatal("Validate() = nil, want an error")
			}
			if !errors.Is(err, ErrInvalid) {
				t.Errorf("Validate() error does not wrap ErrInvalid: %v", err)
			}
			if !strings.Contains(err.Error(), tt.path) {
				t.Errorf("Validate() = %q, want it to name %q", err, tt.path)
			}
		})
	}
}

func TestStructureJSONRoundTrip(t *testing.T) {
	doc := structureBase()
	doc.Blocks = append(doc.Blocks,
		validEquationBlock(),
		Block{
			Kind: KindTOCEntry, Text: "1 Intro 17", Page: 2,
			BBox: Rect{X0: 72, Y0: 600, X1: 400, Y1: 612}, Confidence: 1,
			TOC: &TOCEntry{Depth: 1, Prefix: "1", Title: "Intro", Label: "17", Href: "#page-17"},
		},
		Block{
			Kind: KindIndexEntry, Text: "alpha, 3", Page: 2,
			BBox: Rect{X0: 72, Y0: 580, X1: 400, Y1: 592}, Confidence: 1,
			Index: &IndexEntry{Depth: 1},
		},
		Block{
			Kind: KindCode, Text: "x = 1", Mono: true, Page: 2,
			BBox: Rect{X0: 72, Y0: 300, X1: 300, Y1: 320}, Confidence: 1,
			Annotations: []CodeAnnotation{{Line: 1, Text: "sets x"}},
			Aside:       &Aside{ID: "aside-2", Kind: "sidebar", Title: "Box", Role: "body"},
		},
		Block{
			Kind: KindParagraph, Text: "H2O", Page: 2,
			BBox: Rect{X0: 72, Y0: 260, X1: 300, Y1: 280}, Confidence: 1,
			Spans: []Span{{Text: "H"}, {Text: "2", Sub: true}, {Text: "O"}},
		},
	)

	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	text := string(data)
	for _, want := range []string{
		`"aside":{"id":"aside-2"`, `"toc":{"depth":1`, `"index":{"depth":1}`,
		`"annotations":[{"line":1,"text":"sets x"}]`, `"sub":true`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("JSON is missing %s:\n%s", want, text)
		}
	}

	var got Document
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	// Image data is deliberately excluded from JSON.
	got.Blocks[3].Image.Data = doc.Blocks[3].Image.Data
	if !reflect.DeepEqual(doc, got) {
		t.Errorf("round trip changed the document:\n got %+v\nwant %+v", got, doc)
	}
	if err := got.Validate(); err != nil {
		t.Errorf("round-tripped document failed validation: %v", err)
	}
}
