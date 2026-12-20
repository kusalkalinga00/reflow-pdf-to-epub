// Package testpdf builds small, deterministic PDF files for tests.
//
// It exists so the test suite does not need committed binary fixtures: a test
// can ask for a three-page document and get a valid file that pdfcpu accepts.
package testpdf

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"strconv"
	"strings"
)

type config struct {
	mediaBox      func(page int) string
	pages         [][]Line
	hasPages      bool
	rules         []LineRule
	paths         map[int][]Path
	outline       []Bookmark
	image         *ImageSpec
	imageDisplayW float64
	imageDisplayH float64
}

// LineRule is one stroked line drawn on the first page, for table fixtures.
type LineRule struct {
	X0, Y0, X1, Y1 float64
}

// WithRules draws stroked lines on the first page.
func WithRules(rules ...LineRule) Option {
	return func(c *config) { c.rules = rules }
}

// PathOp is one path-construction operator: "m" (moveto, 2 args), "l" (lineto,
// 2 args), "c" (curveto, 6 args), "h" (closepath, no args) or "re" (rectangle,
// 4 args: x y width height).
type PathOp struct {
	Op   string
	Args []float64
}

// Path is a vector path drawn on a page. FillRGB and StrokeRGB are components
// in the range 0..1. A zero LineWidth keeps the PDF default. When neither Fill
// nor Stroke is set the path ends without being painted.
type Path struct {
	Ops       []PathOp
	Fill      bool
	Stroke    bool
	FillRGB   [3]float64
	StrokeRGB [3]float64
	LineWidth float64
}

// WithPaths draws paths on the given 1-based page. Repeated calls for the same
// page append in order.
func WithPaths(page int, paths ...Path) Option {
	return func(c *config) {
		if c.paths == nil {
			c.paths = make(map[int][]Path)
		}
		c.paths[page] = append(c.paths[page], paths...)
	}
}

// Bookmark is one entry in the PDF outline, pointing at a 1-based page.
type Bookmark struct {
	Title string
	Page  int
	// Y positions the destination vertically on the page. Zero means the top.
	Y float64
}

// Line is one line of text. Font selects the base-14 face: "" draws Helvetica
// (/F1) and "mono" draws Courier (/F2). Any other value falls back to Helvetica.
type Line struct {
	Text string
	Size float64
	X, Y float64
	Font string
}

// Option customises Build.
type Option func(*config)

// WithMediaBox overrides the media box of each page. The page argument is
// 1-based.
func WithMediaBox(fn func(page int) string) Option {
	return func(c *config) { c.mediaBox = fn }
}

// WithLines replaces the first page's content with the given lines, each drawn
// at its own size. It is what makes heading detection testable end to end.
func WithLines(lines ...Line) Option {
	return func(c *config) {
		c.pages = [][]Line{lines}
		c.hasPages = true
	}
}

// ImageSpec is one image XObject's encoded samples and pixel dimensions.
type ImageSpec struct {
	Data             []byte
	PixelWidth       int
	PixelHeight      int
	Filter           string
	ColorSpace       string
	BitsPerComponent int
}

// JPEGImage wraps JPEG bytes as a DCTDecode RGB image.
func JPEGImage(jpeg []byte, pixelWidth, pixelHeight int) ImageSpec {
	return ImageSpec{
		Data:             jpeg,
		PixelWidth:       pixelWidth,
		PixelHeight:      pixelHeight,
		Filter:           "DCTDecode",
		ColorSpace:       "/DeviceRGB",
		BitsPerComponent: 8,
	}
}

// FlateImage compresses RGB samples with /FlateDecode, which is what a PNG
// embedded in a PDF looks like once its samples are compressed.
func FlateImage(rgb []byte, pixelWidth, pixelHeight int) ImageSpec {
	return ImageSpec{
		Data:             flateBytes(rgb),
		PixelWidth:       pixelWidth,
		PixelHeight:      pixelHeight,
		Filter:           "FlateDecode",
		ColorSpace:       "/DeviceRGB",
		BitsPerComponent: 8,
	}
}

// FlateGrayImage compresses one-byte-per-pixel grayscale samples with
// /FlateDecode.
func FlateGrayImage(gray []byte, pixelWidth, pixelHeight int) ImageSpec {
	return ImageSpec{
		Data:             flateBytes(gray),
		PixelWidth:       pixelWidth,
		PixelHeight:      pixelHeight,
		Filter:           "FlateDecode",
		ColorSpace:       "/DeviceGray",
		BitsPerComponent: 8,
	}
}

// IndexedImage stores one byte per pixel selecting an entry in palette, with
// /FlateDecode. It is the shape a producer uses for line art, and the one whose
// samples cannot be read without the palette.
func IndexedImage(indices []byte, palette [][3]byte, pixelWidth, pixelHeight int) ImageSpec {
	hex := make([]byte, 0, len(palette)*6)
	for _, entry := range palette {
		hex = append(hex, fmt.Sprintf("%02x%02x%02x", entry[0], entry[1], entry[2])...)
	}
	return ImageSpec{
		Data:             flateBytes(indices),
		PixelWidth:       pixelWidth,
		PixelHeight:      pixelHeight,
		Filter:           "FlateDecode",
		ColorSpace:       fmt.Sprintf("[/Indexed /DeviceRGB %d <%s>]", len(palette)-1, hex),
		BitsPerComponent: 8,
	}
}

func flateBytes(data []byte) []byte {
	var compressed bytes.Buffer
	zw := zlib.NewWriter(&compressed)
	zw.Write(data)
	zw.Close()
	return compressed.Bytes()
}

// WithImage draws a JPEG on the first page. The bytes must already be a JPEG;
// displayWidth and displayHeight are in points.
func WithImage(jpeg []byte, pixelWidth, pixelHeight int, displayWidth, displayHeight float64) Option {
	return func(c *config) {
		spec := JPEGImage(jpeg, pixelWidth, pixelHeight)
		c.image = &spec
		c.imageDisplayW = displayWidth
		c.imageDisplayH = displayHeight
	}
}

// WithFlateImage draws an RGB image stored with /FlateDecode, which is what a
// PNG embedded in a PDF looks like once its samples are compressed.
func WithFlateImage(rgb []byte, pixelWidth, pixelHeight int, displayWidth, displayHeight float64) Option {
	return func(c *config) {
		spec := FlateImage(rgb, pixelWidth, pixelHeight)
		c.image = &spec
		c.imageDisplayW = displayWidth
		c.imageDisplayH = displayHeight
	}
}

// WithIndexedImage draws a palette image on the first page.
func WithIndexedImage(indices []byte, palette [][3]byte, pixelWidth, pixelHeight int, displayWidth, displayHeight float64) Option {
	return func(c *config) {
		spec := IndexedImage(indices, palette, pixelWidth, pixelHeight)
		c.image = &spec
		c.imageDisplayW = displayWidth
		c.imageDisplayH = displayHeight
	}
}

// WithOutline writes a PDF outline (bookmarks) pointing at pages.
func WithOutline(marks ...Bookmark) Option {
	return func(c *config) { c.outline = marks }
}

// WithPages sets the content of every page. Pages beyond the supplied slices
// are left blank.
func WithPages(pages ...[]Line) Option {
	return func(c *config) {
		c.pages = pages
		c.hasPages = true
	}
}

// Build returns a PDF with the given number of pages, each carrying a single
// line of text.
func Build(pages int, opts ...Option) []byte {
	if pages < 1 {
		pages = 1
	}

	cfg := config{
		mediaBox: func(int) string { return "[0 0 595 842]" },
	}
	for _, opt := range opts {
		opt(&cfg)
	}

	const (
		catalog   = 1
		pagesObj  = 2
		font      = 3
		info      = 4
		firstPage = 5
	)

	hasLegacyImage := cfg.image != nil && len(cfg.image.Data) > 0

	monoPages := make([]bool, pages)
	hasMono := false
	if cfg.hasPages {
		for i := 0; i < pages && i < len(cfg.pages); i++ {
			monoPages[i] = linesUseMono(cfg.pages[i])
			hasMono = hasMono || monoPages[i]
		}
	}

	// The Courier face is appended after every object that existed before
	// monospace support, so documents without mono lines keep the same bytes.
	lastFixedObj := firstPage + 2*pages - 1
	newObjects := 0
	if hasLegacyImage {
		newObjects++
	}
	if len(cfg.outline) > 0 {
		newObjects += 1 + len(cfg.outline)
	}
	courierFont := 0
	if hasMono {
		courierFont = lastFixedObj + newObjects + 1
	}

	objects := make(map[int]string, 4+2*pages)

	kids := make([]string, 0, pages)
	for i := 0; i < pages; i++ {
		pageNum := firstPage + 2*i
		contentNum := pageNum + 1
		kids = append(kids, fmt.Sprintf("%d 0 R", pageNum))

		stream := fmt.Sprintf("BT /F1 24 Tf 72 720 Td (Page %d) Tj ET", i+1)
		if cfg.hasPages {
			stream = ""
			if i < len(cfg.pages) {
				stream = contentStream(cfg.pages[i])
			}
		}
		if i == 0 {
			for _, r := range cfg.rules {
				stream += fmt.Sprintf("%.2f %.2f m %.2f %.2f l S\n", r.X0, r.Y0, r.X1, r.Y1)
			}
		}
		if paths := cfg.paths[i+1]; len(paths) > 0 {
			stream += pathsContent(paths)
		}
		if i == 0 && hasLegacyImage {
			stream += fmt.Sprintf("\nq %.2f 0 0 %.2f 150 300 cm /Im1 Do Q\n",
				cfg.imageDisplayW, cfg.imageDisplayH)
		}
		resources := fmt.Sprintf("/Font << /F1 %d 0 R", font)
		if monoPages[i] {
			resources += fmt.Sprintf(" /F2 %d 0 R", courierFont)
		}
		resources += " >>"
		if hasLegacyImage {
			resources += fmt.Sprintf(" /XObject << /Im1 %d 0 R >>", firstPage+2*pages)
		}
		objects[pageNum] = fmt.Sprintf(
			"<< /Type /Page /Parent %d 0 R /MediaBox %s /Resources << %s >> /Contents %d 0 R >>",
			pagesObj, cfg.mediaBox(i+1), resources, contentNum,
		)
		objects[contentNum] = fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream)
	}

	catalogBody := fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", pagesObj)
	objects[pagesObj] = fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), pages)
	// WinAnsiEncoding is declared explicitly: without it, text extraction has to
	// guess at the character mapping and gets some punctuation wrong.
	objects[font] = "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>"
	objects[info] = "<< /Title (Test Document) /Author (Test Author) /Producer (testpdf) >>"

	// The last page object is firstPage+2*(pages-1), and its content stream is
	// the object after it; everything else starts at the next free number.
	maxObj := firstPage + 2*pages - 1

	if hasLegacyImage {
		objects[maxObj+1] = fmt.Sprintf(
			"<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace %s /BitsPerComponent %d /Filter /%s /Length %d >>\nstream\n%s\nendstream",
			cfg.image.PixelWidth, cfg.image.PixelHeight, cfg.image.ColorSpace, cfg.image.BitsPerComponent,
			cfg.image.Filter, len(cfg.image.Data), string(cfg.image.Data),
		)
		maxObj++
	}

	if len(cfg.outline) > 0 {
		outlinesNum := maxObj + 1
		kids := make([]int, 0, len(cfg.outline))

		for i, mark := range cfg.outline {
			num := outlinesNum + 1 + i
			pageRef := firstPage + 2*(mark.Page-1)
			dest := fmt.Sprintf("[%d 0 R /Fit]", pageRef)
			if mark.Y > 0 {
				dest = fmt.Sprintf("[%d 0 R /XYZ 0 %.2f 0]", pageRef, mark.Y)
			}
			body := fmt.Sprintf("<< /Title (%s) /Parent %d 0 R /Dest %s",
				escapeText(mark.Title), outlinesNum, dest)
			if i > 0 {
				body += fmt.Sprintf(" /Prev %d 0 R", num-1)
			}
			if i < len(cfg.outline)-1 {
				body += fmt.Sprintf(" /Next %d 0 R", num+1)
			}
			body += " >>"
			objects[num] = body
			kids = append(kids, num)
		}

		objects[outlinesNum] = fmt.Sprintf("<< /Type /Outlines /First %d 0 R /Last %d 0 R /Count %d >>",
			kids[0], kids[len(kids)-1], len(kids))
		catalogBody = fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R /Outlines %d 0 R >>", pagesObj, outlinesNum)
		maxObj = outlinesNum + len(cfg.outline)
	}

	if hasMono {
		objects[courierFont] = "<< /Type /Font /Subtype /Type1 /BaseFont /Courier /Encoding /WinAnsiEncoding >>"
		maxObj = courierFont
	}

	objects[catalog] = catalogBody

	var buf bytes.Buffer
	buf.WriteString("%PDF-1.7\n")

	offsets := make([]int, maxObj+1)
	for n := 1; n <= maxObj; n++ {
		offsets[n] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", n, objects[n])
	}

	xrefAt := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n", maxObj+1)
	buf.WriteString("0000000000 65535 f \n")
	for n := 1; n <= maxObj; n++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offsets[n])
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root %d 0 R /Info %d 0 R >>\nstartxref\n%d\n%%%%EOF\n",
		maxObj+1, catalog, info, xrefAt)

	return buf.Bytes()
}

func contentStream(lines []Line) string {
	var b strings.Builder
	for _, l := range lines {
		size := l.Size
		if size <= 0 {
			size = 12
		}
		fmt.Fprintf(&b, "BT %s %.2f Tf %.2f %.2f Td (%s) Tj ET\n",
			fontResource(l.Font), size, l.X, l.Y, escapeText(l.Text))
	}
	return b.String()
}

func fontResource(font string) string {
	if font == "mono" {
		return "/F2"
	}
	return "/F1"
}

func pathsContent(paths []Path) string {
	var b strings.Builder
	for _, p := range paths {
		b.WriteString(pathContent(p))
	}
	return b.String()
}

func pathContent(p Path) string {
	if len(p.Ops) == 0 {
		return ""
	}

	var b strings.Builder
	b.WriteString("q\n")
	if p.LineWidth > 0 {
		fmt.Fprintf(&b, "%s w\n", fmtNum(p.LineWidth))
	}
	if p.Fill {
		fmt.Fprintf(&b, "%s %s %s rg\n",
			fmtNum(p.FillRGB[0]), fmtNum(p.FillRGB[1]), fmtNum(p.FillRGB[2]))
	}
	if p.Stroke {
		fmt.Fprintf(&b, "%s %s %s RG\n",
			fmtNum(p.StrokeRGB[0]), fmtNum(p.StrokeRGB[1]), fmtNum(p.StrokeRGB[2]))
	}
	for _, op := range p.Ops {
		writePathOp(&b, op)
	}
	switch {
	case p.Fill && p.Stroke:
		b.WriteString("B\n")
	case p.Fill:
		b.WriteString("f\n")
	case p.Stroke:
		b.WriteString("S\n")
	default:
		b.WriteString("n\n")
	}
	b.WriteString("Q\n")
	return b.String()
}

func writePathOp(b *strings.Builder, op PathOp) {
	switch op.Op {
	case "m", "l":
		if len(op.Args) < 2 {
			return
		}
		fmt.Fprintf(b, "%s %s %s\n", fmtNum(op.Args[0]), fmtNum(op.Args[1]), op.Op)
	case "c":
		if len(op.Args) < 6 {
			return
		}
		fmt.Fprintf(b, "%s %s %s %s %s %s c\n",
			fmtNum(op.Args[0]), fmtNum(op.Args[1]), fmtNum(op.Args[2]),
			fmtNum(op.Args[3]), fmtNum(op.Args[4]), fmtNum(op.Args[5]))
	case "h":
		b.WriteString("h\n")
	case "re":
		if len(op.Args) < 4 {
			return
		}
		fmt.Fprintf(b, "%s %s %s %s re\n",
			fmtNum(op.Args[0]), fmtNum(op.Args[1]), fmtNum(op.Args[2]), fmtNum(op.Args[3]))
	}
}

func fmtNum(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func linesUseMono(lines []Line) bool {
	for _, l := range lines {
		if l.Font == "mono" {
			return true
		}
	}
	return false
}

// escapeText escapes the three characters that are special inside a PDF string.
func escapeText(s string) string {
	return strings.NewReplacer(`\`, `\\`, `(`, `\(`, `)`, `\)`).Replace(s)
}
