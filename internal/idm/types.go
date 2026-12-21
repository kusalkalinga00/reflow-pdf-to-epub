package idm

import "strings"

// Provenance records where a page's text came from. It is per page rather than
// per document because a single PDF can mix digital and scanned pages.
type Provenance string

const (
	// ProvenanceDigital means the text came from the PDF's own text layer.
	ProvenanceDigital Provenance = "digital"
	// ProvenanceOCR means the text was recovered by optical recognition.
	ProvenanceOCR Provenance = "ocr"
)

// Valid reports whether p is a known provenance.
func (p Provenance) Valid() bool {
	switch p {
	case ProvenanceDigital, ProvenanceOCR:
		return true
	}
	return false
}

// Kind classifies a block of content. The set is closed: a block that does not
// fit one of these is a paragraph, so unknown kinds indicate a bug upstream.
type Kind string

const (
	KindParagraph Kind = "para"
	KindHeading   Kind = "heading"
	KindList      Kind = "list"
	KindTable     Kind = "table"
	KindFigure    Kind = "figure"
	KindCaption   Kind = "caption"
	// KindCode is a block of verbatim code. Text is verbatim code: lines are
	// joined by "\n", leading spaces are indentation, interior space runs are
	// preserved, Words is nil, BBox is the union of its lines, and Page and
	// Column are the first line's.
	KindCode     Kind = "code"
	KindFootnote Kind = "footnote"
	KindHeader   Kind = "header"
	KindFooter   Kind = "footer"
	// KindEquation is one display equation rasterised from the source.
	KindEquation Kind = "equation"
	// KindTOCEntry is one printed table-of-contents entry.
	KindTOCEntry Kind = "toc-entry"
	// KindIndexEntry is one printed back-of-book index entry.
	KindIndexEntry Kind = "index-entry"
)

// Valid reports whether k is a known block kind.
func (k Kind) Valid() bool {
	switch k {
	case KindParagraph, KindHeading, KindList, KindTable, KindFigure,
		KindCaption, KindCode, KindFootnote, KindHeader, KindFooter,
		KindEquation, KindTOCEntry, KindIndexEntry:
		return true
	}
	return false
}

// IsFurniture reports whether the block is page furniture that must not appear
// in the reflowed body: running headers and footers.
func (k Kind) IsFurniture() bool {
	return k == KindHeader || k == KindFooter
}

// Metadata describes the source document.
type Metadata struct {
	Title      string   `json:"title"`
	Authors    []string `json:"authors,omitempty"`
	Language   string   `json:"language"`
	Publisher  string   `json:"publisher,omitempty"`
	Subject    string   `json:"subject,omitempty"`
	SourceHash string   `json:"sourceHash,omitempty"`
	SourceName string   `json:"sourceName,omitempty"`
}

// GraphicKind classifies a drawn object on a page.
type GraphicKind string

const (
	GraphicPath  GraphicKind = "path"
	GraphicImage GraphicKind = "image"
)

// Graphic is one drawn object on a page (path or image, also inside Form XObjects).
// It feeds figure detection; it is not content.
type Graphic struct {
	Page        int         `json:"page"` // 1-based
	Kind        GraphicKind `json:"kind"`
	BBox        Rect        `json:"bbox"`               // page USER space (form matrices applied)
	Segments    int         `json:"segments,omitempty"` // path segment count
	Curved      bool        `json:"curved,omitempty"`   // >=1 FPDF_SEGMENT_BEZIERTO segment
	Filled      bool        `json:"filled,omitempty"`   // draw mode fillmode != NONE
	Stroked     bool        `json:"stroked,omitempty"`  // draw mode stroke == true
	Fill        [3]uint8    `json:"fill"`               // RGB, alpha ignored
	Stroke      [3]uint8    `json:"stroke"`
	StrokeWidth float64     `json:"strokeWidth,omitempty"`
	PixelWidth  int         `json:"pixelWidth,omitempty"` // images (any size, incl. < 48 px)
	PixelHeight int         `json:"pixelHeight,omitempty"`
	InForm      bool        `json:"inForm,omitempty"`
}

// Page is one page of the source document.
type Page struct {
	// Number is 1-based and matches the PDF page index.
	Number int `json:"number"`
	// Width and Height are the displayed page size in PDF points (1/72 inch),
	// after rotation.
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
	// Box is the unrotated CropBox ∩ MediaBox in user space (MediaBox when
	// there is no CropBox).
	Box Rect `json:"box"`
	// Rotation is the page's display rotation in degrees.
	Rotation int `json:"rotation"`
	// Provenance says whether the text on this page is digital or OCR.
	Provenance Provenance `json:"provenance"`
	// TextCoverage is a normalised 0..1 estimate of how much of the page holds
	// machine-readable text. 0 means image only; 1 means dense text.
	TextCoverage float64 `json:"textCoverage"`
	// Label is the page number printed on the page, which often differs from
	// Number (front matter is roman, or numbering restarts per chapter). It
	// feeds the EPUB page list.
	Label string `json:"label,omitempty"`
}

// Block is a contiguous run of content in reading order.
type Block struct {
	Kind Kind `json:"kind"`
	// Text is authoritative for content. When Spans is non-empty their
	// concatenation must equal Text; Validate enforces that.
	Text string `json:"text"`
	// Level is the heading level, 1..6. It is zero for every other kind.
	Level int `json:"level,omitempty"`
	// Page is the 1-based source page the block starts on.
	Page int `json:"page"`
	// BBox is the block's bounding box in PDF user space.
	BBox Rect `json:"bbox"`
	// Confidence is 0..1 and records how sure the stage that produced this
	// block is about its classification. It feeds the quality score.
	Confidence float64 `json:"confidence"`
	// Image is set only for figures that carry picture data. Data is excluded
	// from JSON: a book's images are megabytes and the model is inspected as
	// text.
	Image *Image `json:"image,omitempty"`
	// Alt is set for KindFigure only: the text drawn inside the figure (labels).
	Alt string `json:"alt,omitempty"`
	// Cover is set for KindFigure only, needs Image: the rasterized cover page.
	Cover bool `json:"cover,omitempty"`
	// FontSize is the effective text size in points. Extraction derives it from
	// the glyph bounding box, not from the PDF's nominal font size, because
	// producers routinely draw 10pt text with a 1pt font and a scaling matrix.
	FontSize float64 `json:"fontSize,omitempty"`
	// Mono is true when every non-space character of the block is set in a
	// monospace font.
	Mono bool `json:"mono,omitempty"`
	// EmSize is the trusted rendered em size in points; 0 means unknown.
	// Unlike FontSize (cap height from ink) it does not vary with the glyphs
	// a line contains.
	EmSize float64 `json:"emSize,omitempty"`
	// Advance is the fixed character advance in points for Mono blocks;
	// 0 means unknown.
	Advance float64 `json:"advance,omitempty"`
	// Column is the 0-based column index of the block on its page.
	Column int `json:"column"`
	// Spans carries inline styling. It is optional: a block with no spans has
	// no styling beyond its kind.
	Spans []Span `json:"spans,omitempty"`
	// Words are the block's words with their boxes, when the source carries
	// positions. Blocks without positions leave it empty.
	Words []Word `json:"words,omitempty"`
	// Table carries the recovered grid for KindTable blocks; the words that
	// filled it are removed from the document's other blocks.
	Table *TableGrid `json:"table,omitempty"`
	// Aside marks the block as a member of a note, exercise, sidebar or
	// summary box. Members of one aside share its ID.
	Aside *Aside `json:"aside,omitempty"`
	// TOC carries the structured entry for KindTOCEntry blocks.
	TOC *TOCEntry `json:"toc,omitempty"`
	// Index carries the entry depth for KindIndexEntry blocks.
	Index *IndexEntry `json:"index,omitempty"`
	// Annotations attaches margin notes to a KindCode block in reading order.
	Annotations []CodeAnnotation `json:"annotations,omitempty"`
}

// Aside is metadata shared by the blocks belonging to one boxed aside.
type Aside struct {
	// ID is "aside-N", numbered from 1 in document order. All members of one
	// aside share it.
	ID string `json:"id"`
	// Kind is "note", "exercise", "sidebar" or "summary".
	Kind string `json:"kind"`
	// Title is the title-role block's text ("NOTE", "Exercise 2.1 …",
	// "This chapter covers"); empty for an untitled continuation.
	Title string `json:"title,omitempty"`
	// Role is "title" or "body".
	Role string `json:"role"`
	// Continued is set only on a fragment that was given a new ID.
	Continued bool `json:"continued,omitempty"`
}

// TOCEntry is one printed table-of-contents row. Text on the block holds the
// complete visible row.
type TOCEntry struct {
	// Depth is 0..3.
	Depth int `json:"depth"`
	// Prefix is the chapter label printed before the leader, such as "1" or
	// "A"; empty when none.
	Prefix string `json:"prefix,omitempty"`
	// Title is the entry title without prefix and page label.
	Title string `json:"title"`
	// Label is the trailing printed page label ("17", "xi"); empty when none.
	Label string `json:"label,omitempty"`
	// Href is the fallback link, used only when no span carries an Href.
	Href string `json:"href,omitempty"`
}

// IndexEntry is the structure of one printed back-of-book index entry.
type IndexEntry struct {
	// Depth is 0 for a main entry, 1 for a sub-entry, 2 for sub-sub and 3
	// for anything deeper.
	Depth int `json:"depth"`
}

// CodeAnnotation is one margin-note cluster attached to a KindCode block.
type CodeAnnotation struct {
	// Line is the 1-based line of the KindCode Text split on "\n" (blank
	// lines count); 0 covers the whole listing.
	Line int `json:"line"`
	// Text is one annotation cluster with its lines joined.
	Text string `json:"text"`
}

// Image is a figure recovered from the source.
type Image struct {
	Data        []byte `json:"-"`
	MediaType   string `json:"mediaType"`
	PixelWidth  int    `json:"pixelWidth,omitempty"`
	PixelHeight int    `json:"pixelHeight,omitempty"`
	// Upright is true for a top-level image on an unrotated page whose draw
	// matrix has a>0, d>0 and b=c=0, so the encoded bytes can be reused as-is.
	Upright bool `json:"upright,omitempty"`
}

// Span is a styled run of text inside a block.
type Span struct {
	Text   string `json:"text"`
	Bold   bool   `json:"bold,omitempty"`
	Italic bool   `json:"italic,omitempty"`
	Mono   bool   `json:"mono,omitempty"`
	Super  bool   `json:"super,omitempty"`
	Sub    bool   `json:"sub,omitempty"`
	// Href is set when the span is a link, including footnote references.
	Href string `json:"href,omitempty"`
}

// TableGrid is a recovered table: cells in reading order, one slice per row.
type TableGrid struct {
	// Cells[r][c] is the text of row r, column c; empty cells are empty
	// strings. Every row has the same number of columns.
	Cells [][]string `json:"cells"`
}

// Rows and Columns report the grid shape.
func (g *TableGrid) Rows() int { return len(g.Cells) }

func (g *TableGrid) Columns() int {
	if len(g.Cells) == 0 {
		return 0
	}
	return len(g.Cells[0])
}

// Word is one word with its position on the page. Words are what table
// detection and footnote finding need; spans carry styling, which extraction
// does not produce yet, and the two must not be conflated.
type Word struct {
	Text string `json:"text"`
	Box  Rect   `json:"box"`
}

// OutlineEntry is one bookmark from the PDF's own table of contents. Page is
// 1-based, or 0 when the bookmark does not point at a page.
type OutlineEntry struct {
	Title string `json:"title"`
	Page  int    `json:"page"`
	Level int    `json:"level"`
	// Y is the destination's vertical position on the page, in points from the
	// bottom. It is 0 when the bookmark carries no position, which is treated
	// as "top of the page".
	Y float64 `json:"y,omitempty"`
}

// Features records structure the source declares but the conversion cannot
// represent yet. It exists so the quality report can say "a table was here"
// instead of silently flattening it.
type Features struct {
	// Tagged is true when the PDF carries a structure tree.
	Tagged bool `json:"tagged,omitempty"`
	// Tables, Figures and HeadingElements count structure elements.
	Tables          int `json:"tables,omitempty"`
	Figures         int `json:"figures,omitempty"`
	HeadingElements int `json:"headingElements,omitempty"`
	// ImagesSkipped counts image objects the extraction could not embed, for
	// example JPEG 2000, which EPUB does not support.
	ImagesSkipped int `json:"imagesSkipped,omitempty"`
	// LinksSkipped counts links whose target cannot be carried into an EPUB,
	// such as javascript: URIs or links to another file.
	LinksSkipped int `json:"linksSkipped,omitempty"`
}

// Link is a hyperlink annotation from the source document.
//
// A link is geometry plus a target: the rectangle the producer drew over the
// text, and either an absolute URL or a destination page. Both are needed to
// rebuild the link, because the text inside the rectangle is what the reader
// sees and clicks.
type Link struct {
	// Page is the 1-based page the annotation sits on.
	Page int `json:"page"`
	// Rect is the clickable area in PDF user space.
	Rect Rect `json:"rect"`
	// Href is an absolute URL, for a link that leaves the document.
	Href string `json:"href,omitempty"`
	// TargetPage is the 1-based destination page, for a link inside the
	// document. Zero for an external link.
	TargetPage int `json:"targetPage,omitempty"`
}

// External reports whether the link leaves the document.
func (l Link) External() bool { return l.Href != "" }

// Document is a whole source document.
type Document struct {
	Meta     Metadata       `json:"meta"`
	Pages    []Page         `json:"pages"`
	Blocks   []Block        `json:"blocks"`
	Graphics []Graphic      `json:"graphics,omitempty"`
	Outline  []OutlineEntry `json:"outline,omitempty"`
	Links    []Link         `json:"links,omitempty"`
	Features Features       `json:"features,omitempty"`
}

// WithBlocks returns a copy of d with its blocks replaced and every other field
// carried over.
//
// Pipeline stages that reorder or rewrite blocks must use this rather than
// building a Document field by field: a hand-built document silently drops any
// field added later, which is how the outline was lost once already.
func (d Document) WithBlocks(blocks []Block) Document {
	d.Blocks = blocks
	return d
}

// PageCount returns the number of pages.
func (d Document) PageCount() int { return len(d.Pages) }

// Body returns the blocks that belong in the reflowed body: everything except
// running headers and footers.
func (d Document) Body() []Block {
	body := make([]Block, 0, len(d.Blocks))
	for _, b := range d.Blocks {
		if b.Kind.IsFurniture() {
			continue
		}
		body = append(body, b)
	}
	return body
}

// Text returns the readable text of the body, one block per line. It is the
// input to the corpus metrics, not to EPUB assembly.
func (d Document) Text() string {
	var b strings.Builder
	for _, block := range d.Body() {
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(block.Text)
	}
	return b.String()
}
