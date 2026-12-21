package idm

import (
	"errors"
	"fmt"
	"math"
	"strings"
)

// ErrInvalid is wrapped by every error returned from Validate, so callers can
// use errors.Is without matching on message text.
var ErrInvalid = errors.New("invalid document")

// Problem is one failed invariant, with a path that points at the offending
// value: "blocks[12].page", "pages[3].width".
type Problem struct {
	Path    string
	Message string
}

func (p Problem) String() string {
	if p.Path == "" {
		return p.Message
	}
	return p.Path + ": " + p.Message
}

// ValidationError carries every problem found in one pass, rather than
// stopping at the first one. A pipeline stage that emits a broken document
// should produce a diagnosable report, not a shrug.
type ValidationError struct {
	Problems []Problem
}

func (e *ValidationError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "invalid document (%d problem", len(e.Problems))
	if len(e.Problems) != 1 {
		b.WriteByte('s')
	}
	b.WriteByte(')')
	for _, p := range e.Problems {
		b.WriteString("\n  ")
		b.WriteString(p.String())
	}
	return b.String()
}

// Unwrap makes errors.Is(err, ErrInvalid) true.
func (e *ValidationError) Unwrap() error { return ErrInvalid }

// Validate checks every structural invariant the rest of the pipeline relies
// on. A document that passes is safe for EPUB assembly and for the quality
// score to read; it does not mean the conversion was good, only well formed.
func (d Document) Validate() error {
	var problems []Problem
	add := func(path, format string, args ...any) {
		problems = append(problems, Problem{Path: path, Message: fmt.Sprintf(format, args...)})
	}

	if d.Meta.Language == "" {
		add("meta.language", "must be set (BCP 47, e.g. \"en\")")
	}

	if len(d.Pages) == 0 {
		add("pages", "must contain at least one page")
	}

	for i, page := range d.Pages {
		path := fmt.Sprintf("pages[%d]", i)

		if page.Number != i+1 {
			add(path+".number", "must be %d, got %d", i+1, page.Number)
		}
		if !positiveFinite(page.Width) {
			add(path+".width", "must be positive and finite, got %v", page.Width)
		}
		if !positiveFinite(page.Height) {
			add(path+".height", "must be positive and finite, got %v", page.Height)
		}
		// A zero Box is allowed for hand-built documents that predate page
		// boxes; a non-zero box must still have finite, ordered corners.
		if !page.Box.Valid() {
			add(path+".box", "must have finite, ordered coordinates, got %v", page.Box)
		}

		switch page.Rotation {
		case 0, 90, 180, 270:
		default:
			add(path+".rotation", "must be 0, 90, 180, or 270, got %d", page.Rotation)
		}

		if !page.Provenance.Valid() {
			add(path+".provenance", "must be %q or %q, got %q",
				ProvenanceDigital, ProvenanceOCR, page.Provenance)
		}

		if !(page.TextCoverage >= 0 && page.TextCoverage <= 1) {
			add(path+".textCoverage", "must be within [0,1], got %v", page.TextCoverage)
		}
	}

	for i, graphic := range d.Graphics {
		path := fmt.Sprintf("graphics[%d]", i)

		if graphic.Page < 1 || graphic.Page > len(d.Pages) {
			add(path+".page", "must be within [1,%d], got %d", len(d.Pages), graphic.Page)
		}
		switch graphic.Kind {
		case GraphicPath, GraphicImage:
		default:
			add(path+".kind", "unknown graphic kind %q", graphic.Kind)
		}
		if !graphic.BBox.Valid() {
			add(path+".bbox", "must have finite, ordered coordinates, got %v", graphic.BBox)
		}
	}

	for i, entry := range d.Outline {
		path := fmt.Sprintf("outline[%d]", i)

		if strings.TrimSpace(entry.Title) == "" {
			add(path+".title", "must not be empty")
		}
		if entry.Page < 0 || entry.Page > len(d.Pages) {
			add(path+".page", "must be within [0,%d], got %d", len(d.Pages), entry.Page)
		}
		if entry.Level < 1 {
			add(path+".level", "must be at least 1, got %d", entry.Level)
		}
		if entry.Y < 0 || math.IsNaN(entry.Y) || math.IsInf(entry.Y, 0) {
			add(path+".y", "must be zero or a positive finite number, got %v", entry.Y)
		}
	}

	type asideShape struct {
		kind      string
		title     string
		continued bool
	}
	asideShapes := make(map[string]asideShape)

	prevPage := 0
	for i, block := range d.Blocks {
		path := fmt.Sprintf("blocks[%d]", i)

		if !block.Kind.Valid() {
			add(path+".kind", "unknown kind %q", block.Kind)
		}

		switch {
		case block.Page < 1 || block.Page > len(d.Pages):
			add(path+".page", "must be within [1,%d], got %d", len(d.Pages), block.Page)
		case block.Page < prevPage:
			add(path+".page", "blocks must be in reading order: page %d follows page %d",
				block.Page, prevPage)
		default:
			prevPage = block.Page
		}

		if block.Column < 0 {
			add(path+".column", "must not be negative, got %d", block.Column)
		}

		if !(block.Confidence >= 0 && block.Confidence <= 1) {
			add(path+".confidence", "must be within [0,1], got %v", block.Confidence)
		}

		if block.FontSize < 0 || math.IsNaN(block.FontSize) || math.IsInf(block.FontSize, 0) {
			add(path+".fontSize", "must be zero or a positive finite number, got %v", block.FontSize)
		}
		if block.EmSize < 0 || math.IsNaN(block.EmSize) || math.IsInf(block.EmSize, 0) {
			add(path+".emSize", "must be zero or a positive finite number, got %v", block.EmSize)
		}
		if block.Advance < 0 || math.IsNaN(block.Advance) || math.IsInf(block.Advance, 0) {
			add(path+".advance", "must be zero or a positive finite number, got %v", block.Advance)
		} else if block.Advance > 0 && !block.Mono {
			add(path+".advance", "only monospace blocks carry an advance, got %v", block.Advance)
		}

		if !block.BBox.Valid() {
			add(path+".bbox", "must have finite, ordered coordinates, got %v", block.BBox)
		}

		if block.Kind == KindHeading {
			if block.Level < 1 || block.Level > 6 {
				add(path+".level", "heading level must be within [1,6], got %d", block.Level)
			}
		} else if block.Level != 0 && block.Kind != KindCode {
			add(path+".level", "only headings carry a level, got %d for kind %q",
				block.Level, block.Kind)
		}

		if block.Image != nil && block.Image.MediaType == "" {
			add(path+".image.mediaType", "must be set when image data is present")
		}
		if block.Kind == KindEquation {
			if block.Image == nil {
				add(path+".image", "an equation needs a rendered image")
			} else if len(block.Image.Data) == 0 {
				add(path+".image", "an equation image needs data")
			}
		}

		if block.Alt != "" && block.Kind != KindFigure && block.Kind != KindEquation {
			add(path+".alt", "only figures and equations carry alt text, got %q for kind %q",
				block.Alt, block.Kind)
		}
		if block.Cover {
			if block.Kind != KindFigure {
				add(path+".cover", "only figures can be a cover, got %q", block.Kind)
			} else if block.Image == nil {
				add(path+".cover", "a cover figure needs an image")
			}
		}

		if block.Kind == KindTOCEntry {
			if block.TOC == nil {
				add(path+".toc", "a toc-entry block needs a toc entry")
			} else if block.TOC.Depth < 0 || block.TOC.Depth > 3 {
				add(path+".toc.depth", "toc depth must be within [0,3], got %d", block.TOC.Depth)
			}
		} else if block.TOC != nil {
			add(path+".toc", "only toc-entry blocks carry a toc entry, got one for kind %q", block.Kind)
		}

		if block.Kind == KindIndexEntry {
			if block.Index == nil {
				add(path+".index", "an index-entry block needs an index entry")
			} else if block.Index.Depth < 0 || block.Index.Depth > 3 {
				add(path+".index.depth", "index depth must be within [0,3], got %d", block.Index.Depth)
			}
		} else if block.Index != nil {
			add(path+".index", "only index-entry blocks carry an index entry, got one for kind %q", block.Kind)
		}

		if len(block.Annotations) > 0 {
			if block.Kind != KindCode {
				add(path+".annotations", "only code blocks carry annotations, got %d for kind %q",
					len(block.Annotations), block.Kind)
			} else {
				lines := strings.Count(block.Text, "\n") + 1
				for j, ann := range block.Annotations {
					ap := fmt.Sprintf("%s.annotations[%d]", path, j)
					if ann.Line < 0 || ann.Line > lines {
						add(ap+".line", "annotation line must be within [0,%d], got %d", lines, ann.Line)
					}
					if strings.TrimSpace(ann.Text) == "" {
						add(ap+".text", "annotation text must not be empty")
					}
				}
			}
		}

		if block.Aside != nil {
			a := block.Aside
			if a.ID == "" {
				add(path+".aside.id", "must not be empty")
			}
			switch a.Kind {
			case "note", "exercise", "sidebar", "summary":
			default:
				add(path+".aside.kind", "unknown aside kind %q", a.Kind)
			}
			switch a.Role {
			case "title", "body":
			default:
				add(path+".aside.role", "must be %q or %q, got %q", "title", "body", a.Role)
			}
			if block.Kind.IsFurniture() {
				add(path+".aside", "furniture blocks must not belong to an aside")
			}
			shape := asideShape{kind: a.Kind, title: a.Title, continued: a.Continued}
			if prev, ok := asideShapes[a.ID]; ok {
				if prev.kind != shape.kind {
					add(path+".aside.kind", "aside %q mixes kinds %q and %q", a.ID, prev.kind, shape.kind)
				}
				if prev.title != shape.title {
					add(path+".aside.title", "aside %q mixes titles %q and %q", a.ID, prev.title, shape.title)
				}
				if prev.continued != shape.continued {
					add(path+".aside.continued", "aside %q mixes continued flags", a.ID)
				}
			} else {
				asideShapes[a.ID] = shape
			}
		}

		if block.Kind == KindTable {
			if block.Table == nil {
				add(path+".table", "a table block needs a grid")
			} else {
				width := -1
				for r, row := range block.Table.Cells {
					if len(row) == 0 {
						add(fmt.Sprintf("%s.table.cells[%d]", path, r), "must not be empty")
						continue
					}
					if width == -1 {
						width = len(row)
					} else if len(row) != width {
						add(fmt.Sprintf("%s.table.cells[%d]", path, r),
							"rows must have the same number of columns: got %d, want %d", len(row), width)
					}
				}
			}
		}

		if block.Kind == KindCode {
			if !block.Mono {
				add(path+".mono", "code blocks must be monospaced")
			}
			if block.Level != 0 {
				add(path+".level", "code blocks must not carry a heading level, got %d", block.Level)
			}
			if block.Spans != nil {
				add(path+".spans", "code blocks must not carry spans")
			}
			if strings.TrimSpace(block.Text) == "" {
				add(path+".text", "code blocks must not be empty")
			} else if strings.HasSuffix(block.Text, "\n") {
				add(path+".text", "code blocks must not end with a newline")
			}
		}

		// Figures may be image-only; tables carry their text in the grid and
		// equations are pictures. Every other kind must carry text.
		if strings.TrimSpace(block.Text) == "" && block.Kind != KindFigure && block.Kind != KindTable &&
			block.Kind != KindCode && block.Kind != KindEquation {
			add(path+".text", "must not be empty for kind %q", block.Kind)
		}

		if len(block.Spans) > 0 {
			var joined strings.Builder
			for j, span := range block.Spans {
				if span.Text == "" {
					add(fmt.Sprintf("%s.spans[%d].text", path, j), "must not be empty")
				}
				if span.Sub && span.Super {
					add(fmt.Sprintf("%s.spans[%d]", path, j), "must not be both sub and super")
				}
				joined.WriteString(span.Text)
			}
			if joined.String() != block.Text {
				add(path+".spans", "spans must concatenate to text, got %q", joined.String())
			}
		}

		for j, w := range block.Words {
			if w.Text == "" || strings.TrimSpace(w.Text) == "" {
				add(fmt.Sprintf("%s.words[%d].text", path, j), "must not be empty")
			}
			if !w.Box.Valid() {
				add(fmt.Sprintf("%s.words[%d].box", path, j), "must have ordered coordinates")
			}
		}
	}

	if len(problems) > 0 {
		return &ValidationError{Problems: problems}
	}
	return nil
}

func positiveFinite(v float64) bool {
	return v > 0 && !math.IsInf(v, 0) && !math.IsNaN(v)
}
