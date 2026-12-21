// Package testpdf builds small, deterministic PDF files for tests.
//
// It exists so the test suite does not need committed binary fixtures: a test
// can ask for a three-page document and get a valid file that pdfcpu accepts.
//
// # Fixture API
//
// Build composes options. WithPages and WithLines draw text lines; Line.Font
// selects the face, with "" for Helvetica, "mono" for Courier, "bold" for
// Helvetica-Bold and "symbol" for Symbol. WithLinks adds link annotations.
// WithPaths draws vector paths (Path and PathOp: moveto, lineto, curveto,
// closepath and rectangle, with fill/stroke colours and line width) on any
// 1-based page.
//
// WithImage, WithFlateImage and WithIndexedImage keep their original first-page
// behaviour. For more control, ImageSpec describes an image and JPEGImage,
// FlateImage, FlateGrayImage and IndexedImage build the supported encodings;
// WithImageAt places one on any page with an "a b c d e f cm" matrix (a
// negative d flips it vertically), and WithFormImage draws it through a Form
// XObject with its own resources and bounding box. WithFormPaths draws paths
// inside a Form XObject placed with its own matrix. WithRules, WithOutline and
// WithMediaBox work as before; WithCropBox and WithRotate set a page's crop box
// and rotation.
package testpdf

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"math"
	"strconv"
	"strings"
)

type config struct {
	mediaBox      func(page int) string
	cropBox       func(page int) string
	rotations     map[int]int
	pages         [][]Line
	hasPages      bool
	rules         []LineRule
	paths         map[int][]Path
	formPaths     []placedFormPaths
	outline       []Bookmark
	image         *ImageSpec
	imageDisplayW float64
	imageDisplayH float64
	images        []placedImage
	links         []Link
}

type placedImage struct {
	page   int
	spec   ImageSpec
	matrix [6]float64
	form   bool
}

type placedFormPaths struct {
	page   int
	matrix [6]float64
	paths  []Path
}

func formPathsInPageRange(forms []placedFormPaths, pages int) []placedFormPaths {
	kept := make([]placedFormPaths, 0, len(forms))
	for _, f := range forms {
		if f.page >= 1 && f.page <= pages {
			kept = append(kept, f)
		}
	}
	return kept
}

func imagesInPageRange(images []placedImage, pages int) []placedImage {
	kept := make([]placedImage, 0, len(images))
	for _, img := range images {
		if img.page >= 1 && img.page <= pages {
			kept = append(kept, img)
		}
	}
	return kept
}

func linksInPageRange(links []Link, pages int) []Link {
	kept := make([]Link, 0, len(links))
	for _, l := range links {
		if l.Page < 1 || l.Page > pages {
			continue
		}
		if l.TargetPage < 0 || l.TargetPage > pages {
			continue
		}
		kept = append(kept, l)
	}
	return kept
}

// Link is one link annotation on a 1-based page.
type Link struct {
	Page           int
	X0, Y0, X1, Y1 float64
	TargetPage     int
	TargetY        float64
	URI            string
}

// WithLinks adds link annotations to their pages. An internal link has
// TargetPage > 0 and jumps to that page at TargetY. An external link has
// TargetPage == 0 and opens URI. Links outside the document's pages or pointing
// at a missing target page are ignored.
func WithLinks(links ...Link) Option {
	return func(c *config) {
		c.links = append(c.links, links...)
	}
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
// 4 args: x y width height). Unknown operators and operators with too few
// arguments are ignored.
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

// WithPaths draws paths on the given 1-based page. Pages outside 1..Build's
// page count are ignored, and repeated calls for the same page append in order.
func WithPaths(page int, paths ...Path) Option {
	return func(c *config) {
		if c.paths == nil {
			c.paths = make(map[int][]Path)
		}
		c.paths[page] = append(c.paths[page], paths...)
	}
}

// WithFormPaths draws paths on the given 1-based page inside a Form XObject
// placed with the supplied "a b c d e f cm" matrix, including negative scales
// such as [0.24 0 0 -0.24 0 850.08] that producers use for flipped artwork. The
// form's /BBox covers the paths in form space. Repeated calls for the same
// page add one form each; pages outside 1..Build's page count are ignored.
func WithFormPaths(page int, matrix [6]float64, paths ...Path) Option {
	return func(c *config) {
		c.formPaths = append(c.formPaths, placedFormPaths{
			page:   page,
			matrix: matrix,
			paths:  paths,
		})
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
// (/F1), "mono" draws Courier (/F2), "symbol" draws Symbol (/F3) and "bold"
// draws Helvetica-Bold (/F4). Any other value falls back to Helvetica.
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

// WithCropBox overrides the crop box of each page. The page argument is
// 1-based. Returning "" leaves that page without a /CropBox entry so it uses
// the media box.
func WithCropBox(fn func(page int) string) Option {
	return func(c *config) { c.cropBox = fn }
}

// WithRotate sets the /Rotate entry of the given 1-based page. Degrees is
// normalized modulo 360; values that are not a multiple of 90 are ignored
// because PDF only allows quarter turns. A later call for the same page
// replaces the earlier value, and pages outside 1..Build's page count are
// ignored.
func WithRotate(page int, degrees int) Option {
	return func(c *config) {
		d := ((degrees % 360) + 360) % 360
		if d%90 != 0 {
			return
		}
		if c.rotations == nil {
			c.rotations = make(map[int]int)
		}
		c.rotations[page] = d
	}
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

// WithImageAt places an image on the given 1-based page. The matrix is written
// as "a b c d e f cm" before invoking the image XObject, so a negative d flips
// it vertically. It may be called repeatedly for multiple images and pages;
// pages outside 1..Build's page count are ignored.
func WithImageAt(page int, img ImageSpec, matrix [6]float64) Option {
	return func(c *config) {
		c.images = append(c.images, placedImage{page: page, spec: img, matrix: matrix})
	}
}

// WithFormImage places an image on the given 1-based page through a Form
// XObject with its own resources and a unit-square bounding box, invoked with
// the supplied "a b c d e f cm" matrix. Pages outside 1..Build's page count are
// ignored.
func WithFormImage(page int, img ImageSpec, matrix [6]float64) Option {
	return func(c *config) {
		c.images = append(c.images, placedImage{page: page, spec: img, matrix: matrix, form: true})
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

// Build returns a PDF with the given number of pages. By default each page
// carries a single line of text; WithPages or WithLines replace that content,
// and the other options add rules, paths, images and outline entries.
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
	cfg.images = imagesInPageRange(cfg.images, pages)
	cfg.formPaths = formPathsInPageRange(cfg.formPaths, pages)
	cfg.links = linksInPageRange(cfg.links, pages)

	const (
		catalog   = 1
		pagesObj  = 2
		font      = 3
		info      = 4
		firstPage = 5
	)

	hasLegacyImage := cfg.image != nil && len(cfg.image.Data) > 0

	monoPages := make([]bool, pages)
	symbolPages := make([]bool, pages)
	boldPages := make([]bool, pages)
	hasMono, hasSymbol, hasBold := false, false, false
	if cfg.hasPages {
		for i := 0; i < pages && i < len(cfg.pages); i++ {
			monoPages[i], symbolPages[i], boldPages[i] = linesUseFonts(cfg.pages[i])
			hasMono = hasMono || monoPages[i]
			hasSymbol = hasSymbol || symbolPages[i]
			hasBold = hasBold || boldPages[i]
		}
	}

	// Object numbers are assigned before the page loop because page resources
	// point at images and fonts. The layout keeps every object that existed
	// before the newer features in the same place, so old output bytes match.
	nextObj := firstPage + 2*pages
	legacyImageObj := 0
	if hasLegacyImage {
		legacyImageObj = nextObj
		nextObj++
	}

	type placedObject struct {
		placedImage
		imageObj int
		formObj  int
		name     string
	}
	placed := make([]placedObject, len(cfg.images))
	nextIm, nextFm := 1, 0
	if hasLegacyImage {
		nextIm = 2
	}
	for i, img := range cfg.images {
		p := placedObject{placedImage: img}
		if img.form {
			nextFm++
			p.name = fmt.Sprintf("Fm%d", nextFm)
			p.imageObj = nextObj
			nextObj++
			p.formObj = nextObj
			nextObj++
		} else {
			p.name = fmt.Sprintf("Im%d", nextIm)
			nextIm++
			p.imageObj = nextObj
			nextObj++
		}
		placed[i] = p
	}

	type placedForm struct {
		placedFormPaths
		formObj int
		name    string
	}
	forms := make([]placedForm, len(cfg.formPaths))
	for i, fp := range cfg.formPaths {
		forms[i] = placedForm{
			placedFormPaths: fp,
			formObj:         nextObj,
			name:            fmt.Sprintf("Fp%d", i+1),
		}
		nextObj++
	}

	outlinesNum := 0
	if len(cfg.outline) > 0 {
		outlinesNum = nextObj
		nextObj += 1 + len(cfg.outline)
	}
	courierFont := 0
	if hasMono {
		courierFont = nextObj
		nextObj++
	}
	symbolFont := 0
	if hasSymbol {
		symbolFont = nextObj
		nextObj++
	}
	boldFont := 0
	if hasBold {
		boldFont = nextObj
		nextObj++
	}
	linkObjs := make([]int, len(cfg.links))
	pageAnnots := make([][]int, pages)
	for i, l := range cfg.links {
		linkObjs[i] = nextObj
		nextObj++
		pageAnnots[l.Page-1] = append(pageAnnots[l.Page-1], linkObjs[i])
	}
	maxObj := nextObj - 1

	objects := make(map[int]string, maxObj+1)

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
			if len(cfg.rules) > 0 {
				stream = separateLine(stream)
			}
			for _, r := range cfg.rules {
				stream += fmt.Sprintf("%.2f %.2f m %.2f %.2f l S\n", r.X0, r.Y0, r.X1, r.Y1)
			}
		}
		if paths := cfg.paths[i+1]; len(paths) > 0 {
			stream = separateLine(stream)
			stream += pathsContent(paths)
		}
		if i == 0 && hasLegacyImage {
			stream += fmt.Sprintf("\nq %.2f 0 0 %.2f 150 300 cm /Im1 Do Q\n",
				cfg.imageDisplayW, cfg.imageDisplayH)
		}
		for _, p := range placed {
			if p.page != i+1 {
				continue
			}
			stream += fmt.Sprintf("\nq %s /%s Do Q\n", matrixOp(p.matrix), p.name)
		}
		for _, f := range forms {
			if f.page != i+1 {
				continue
			}
			stream += fmt.Sprintf("\nq %s /%s Do Q\n", matrixOp(f.matrix), f.name)
		}
		resources := fmt.Sprintf("/Font << /F1 %d 0 R", font)
		if monoPages[i] {
			resources += fmt.Sprintf(" /F2 %d 0 R", courierFont)
		}
		if symbolPages[i] {
			resources += fmt.Sprintf(" /F3 %d 0 R", symbolFont)
		}
		if boldPages[i] {
			resources += fmt.Sprintf(" /F4 %d 0 R", boldFont)
		}
		resources += " >>"
		var xobjects []string
		if hasLegacyImage {
			xobjects = append(xobjects, fmt.Sprintf("/Im1 %d 0 R", legacyImageObj))
		}
		for _, p := range placed {
			if p.page != i+1 {
				continue
			}
			ref := p.imageObj
			if p.form {
				ref = p.formObj
			}
			xobjects = append(xobjects, fmt.Sprintf("/%s %d 0 R", p.name, ref))
		}
		for _, f := range forms {
			if f.page != i+1 {
				continue
			}
			xobjects = append(xobjects, fmt.Sprintf("/%s %d 0 R", f.name, f.formObj))
		}
		if len(xobjects) > 0 {
			resources += fmt.Sprintf(" /XObject << %s >>", strings.Join(xobjects, " "))
		}
		extra := ""
		if cfg.cropBox != nil {
			if box := cfg.cropBox(i + 1); box != "" {
				extra += " /CropBox " + box
			}
		}
		if deg, ok := cfg.rotations[i+1]; ok {
			extra += fmt.Sprintf(" /Rotate %d", deg)
		}
		annots := ""
		if refs := pageAnnots[i]; len(refs) > 0 {
			parts := make([]string, len(refs))
			for j, obj := range refs {
				parts[j] = fmt.Sprintf("%d 0 R", obj)
			}
			annots = fmt.Sprintf(" /Annots [%s]", strings.Join(parts, " "))
		}
		objects[pageNum] = fmt.Sprintf(
			"<< /Type /Page /Parent %d 0 R /MediaBox %s%s /Resources << %s >>%s /Contents %d 0 R >>",
			pagesObj, cfg.mediaBox(i+1), extra, resources, annots, contentNum,
		)
		objects[contentNum] = fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream)
	}

	catalogBody := fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", pagesObj)
	objects[pagesObj] = fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), pages)
	// WinAnsiEncoding is declared explicitly: without it, text extraction has to
	// guess at the character mapping and gets some punctuation wrong.
	objects[font] = "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>"
	objects[info] = "<< /Title (Test Document) /Author (Test Author) /Producer (testpdf) >>"

	if hasLegacyImage {
		objects[legacyImageObj] = imageObject(*cfg.image)
	}
	for _, p := range placed {
		objects[p.imageObj] = imageObject(p.spec)
		if p.form {
			objects[p.formObj] = formObject(p.imageObj)
		}
	}
	for _, f := range forms {
		objects[f.formObj] = formPathsObject(f.paths)
	}

	if len(cfg.outline) > 0 {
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
	}

	if hasMono {
		objects[courierFont] = "<< /Type /Font /Subtype /Type1 /BaseFont /Courier /Encoding /WinAnsiEncoding >>"
	}
	if hasSymbol {
		objects[symbolFont] = "<< /Type /Font /Subtype /Type1 /BaseFont /Symbol >>"
	}
	if hasBold {
		objects[boldFont] = "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>"
	}
	for i, l := range cfg.links {
		objects[linkObjs[i]] = linkAnnotation(l, firstPage)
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

// separateLine keeps appended content operators from running into the
// previous token. The default page text stream ends in "ET" without a newline,
// so appending directly would produce tokens like "ETq" or "ET45.00".
func separateLine(stream string) string {
	if stream == "" || strings.HasSuffix(stream, "\n") {
		return stream
	}
	return stream + "\n"
}

func imageObject(spec ImageSpec) string {
	return fmt.Sprintf(
		"<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace %s /BitsPerComponent %d /Filter /%s /Length %d >>\nstream\n%s\nendstream",
		spec.PixelWidth, spec.PixelHeight, spec.ColorSpace, spec.BitsPerComponent,
		spec.Filter, len(spec.Data), string(spec.Data),
	)
}

func formObject(imageObj int) string {
	const content = "q\n/Im1 Do\nQ\n"
	return fmt.Sprintf(
		"<< /Type /XObject /Subtype /Form /FormType 1 /BBox [0 0 1 1] /Resources << /XObject << /Im1 %d 0 R >> >> /Length %d >>\nstream\n%s\nendstream",
		imageObj, len(content), content,
	)
}

func formPathsObject(paths []Path) string {
	content := pathsContent(paths)
	return fmt.Sprintf(
		"<< /Type /XObject /Subtype /Form /FormType 1 /BBox %s /Resources << >> /Length %d >>\nstream\n%s\nendstream",
		pathsBBox(paths), len(content), content,
	)
}

func matrixOp(m [6]float64) string {
	return fmt.Sprintf("%s %s %s %s %s %s cm",
		fmtNum(m[0]), fmtNum(m[1]), fmtNum(m[2]),
		fmtNum(m[3]), fmtNum(m[4]), fmtNum(m[5]))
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
	switch font {
	case "mono":
		return "/F2"
	case "symbol":
		return "/F3"
	case "bold":
		return "/F4"
	default:
		return "/F1"
	}
}

func linkAnnotation(l Link, firstPage int) string {
	rect := fmt.Sprintf("[%s %s %s %s]",
		fmtNum(l.X0), fmtNum(l.Y0), fmtNum(l.X1), fmtNum(l.Y1))
	body := fmt.Sprintf("<< /Type /Annot /Subtype /Link /Rect %s /Border [0 0 0]", rect)
	if l.TargetPage > 0 {
		pageRef := firstPage + 2*(l.TargetPage-1)
		body += fmt.Sprintf(" /Dest [%d 0 R /XYZ 0 %s 0]", pageRef, fmtNum(l.TargetY))
	} else {
		body += fmt.Sprintf(" /A << /S /URI /URI (%s) >>", escapeText(l.URI))
	}
	return body + " >>"
}

func pathsContent(paths []Path) string {
	var b strings.Builder
	for _, p := range paths {
		b.WriteString(pathContent(p))
	}
	return b.String()
}

type pathBox struct {
	minX, minY, maxX, maxY float64
	set                    bool
}

func (b *pathBox) addPoint(x, y float64) {
	x, y = cleanNum(x), cleanNum(y)
	if !b.set {
		b.minX, b.maxX = x, x
		b.minY, b.maxY = y, y
		b.set = true
		return
	}
	b.minX = math.Min(b.minX, x)
	b.maxX = math.Max(b.maxX, x)
	b.minY = math.Min(b.minY, y)
	b.maxY = math.Max(b.maxY, y)
}

func (b *pathBox) union(other pathBox) {
	if !other.set {
		return
	}
	if !b.set {
		*b = other
		return
	}
	b.minX = math.Min(b.minX, other.minX)
	b.maxX = math.Max(b.maxX, other.maxX)
	b.minY = math.Min(b.minY, other.minY)
	b.maxY = math.Max(b.maxY, other.maxY)
}

// pathStyleBox returns the bounding box of one path's geometry, expanded by
// its stroke width when stroked. PDFium expands stroked path bounds by the full
// line width, so matching that keeps the form's /BBox and reported bounds
// consistent without clipping joins.
func pathStyleBox(p Path) pathBox {
	var b pathBox
	for _, op := range p.Ops {
		switch op.Op {
		case "m", "l":
			if len(op.Args) >= 2 {
				b.addPoint(op.Args[0], op.Args[1])
			}
		case "c":
			if len(op.Args) >= 6 {
				for i := 0; i+1 < 6; i += 2 {
					b.addPoint(op.Args[i], op.Args[i+1])
				}
			}
		case "re":
			if len(op.Args) >= 4 {
				x, y := cleanNum(op.Args[0]), cleanNum(op.Args[1])
				w, h := cleanNum(op.Args[2]), cleanNum(op.Args[3])
				b.addPoint(x, y)
				b.addPoint(x+w, y+h)
			}
		}
	}
	if b.set && p.Stroke {
		width := cleanNum(p.LineWidth)
		if width <= 0 {
			width = 1
		}
		b.minX -= width
		b.minY -= width
		b.maxX += width
		b.maxY += width
	}
	return b
}

func pathsBounds(paths []Path) pathBox {
	var total pathBox
	for _, p := range paths {
		total.union(pathStyleBox(p))
	}
	return total
}

func pathsBBox(paths []Path) string {
	b := pathsBounds(paths)
	if !b.set {
		return "[0 0 1 1]"
	}
	return fmt.Sprintf("[%s %s %s %s]",
		fmtNum(b.minX), fmtNum(b.minY), fmtNum(b.maxX), fmtNum(b.maxY))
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

// fmtNum formats a finite number for a PDF content stream. Non-finite values
// (NaN and ±Inf) are written as "0" so bad matrix or path values cannot produce
// invalid PDF tokens.
func fmtNum(v float64) string {
	return strconv.FormatFloat(cleanNum(v), 'f', -1, 64)
}

func cleanNum(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

func linesUseFonts(lines []Line) (mono, symbol, bold bool) {
	for _, l := range lines {
		switch l.Font {
		case "mono":
			mono = true
		case "symbol":
			symbol = true
		case "bold":
			bold = true
		}
	}
	return mono, symbol, bold
}

// escapeText escapes the three characters that are special inside a PDF string.
func escapeText(s string) string {
	return strings.NewReplacer(`\`, `\\`, `(`, `\(`, `)`, `\)`).Replace(s)
}
