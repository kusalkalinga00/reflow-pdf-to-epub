package extract

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"sort"

	"github.com/klippa-app/go-pdfium/enums"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"golang.org/x/image/draw"
	"golang.org/x/image/math/f64"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

const (
	// regionDPI is 2x PDF points: enough for legible figure labels while
	// keeping the archive small.
	regionDPI = 144
	// regionMaxSide caps the long side of a rendered region. Whole-slide
	// clusters and full-page covers can be far larger than a figure needs.
	regionMaxSide = 1600
	// regionOversizedFactor marks a page as oversized when a top-level page
	// object extends beyond the page box by more than this many page widths
	// or heights on either side. PDFium allocates render work in proportion to
	// object extent and can silently drop clipped shapes: page 311 of a
	// technical book with matplotlib paths about 39 times the page height used
	// about 735 MB at 144 DPI and omitted shaded bands, while 120 DPI used
	// about 325 MB and drew them.
	regionOversizedFactor = 4
	// regionOversizedDPI caps the render resolution of an oversized page. The
	// crop is upscaled to the requested DPI's pixel size afterwards.
	regionOversizedDPI = 120
)

// RegionRequest asks RenderRegions to render one page region as an image.
type RegionRequest struct {
	Page int      // 1-based
	BBox idm.Rect // user space, unrotated (same space as Block.BBox / Graphic.BBox)
	JPEG bool     // true: JPEG q85 (composited on white); false: PNG DefaultCompression
	DPI  int      // render resolution; 0 means regionDPI (144)
}

// RenderRegions reopens the document (like RenderPages; password "" uses
// e.opts.Password) and returns len(reqs) images aligned with reqs.
//
// Pages are rendered sequentially, once per page and distinct requested DPI,
// cropped in Go and every bitmap is cleaned up. Mapping uses pageBox =
// Page.Box (left, bottom, W, H), scale = DPI/72, xl = x−left and yl = y−bottom:
// for rotation r0 the pre-scale displayed corner is (xl, H−yl), r90 is
// (yl, xl), r180 is (W−xl, yl), and r270 is (H−yl, W−xl). The pixel rect is
// the floor/ceil of the scaled corners clamped to the bitmap, downscaled so
// the long side is at most 1600 at 144 DPI (scaled proportionally for higher
// DPIs) after cropping. Straight-alpha RGBA is composited on white before JPEG
// (and PNG) encoding; images carry MediaType image/png or image/jpeg,
// PixelWidth/PixelHeight set and Upright false.
//
// Oversized pages, where a top-level page object extends more than 4 page
// widths or heights beyond the page box, are rendered at no more than 120 DPI
// (once per page even for higher requested DPIs) and the requested rectangle
// is resampled directly from that bitmap to the requested DPI's exact pixel
// size. This bounds PDFium's memory and avoids its dropped clipped shapes on
// such pages; pixel dimensions are unchanged.
//
// A bad page, degenerate bounding box or render failure produces a nil entry
// at that position; the error is non-nil only when the document cannot be
// opened or ctx is cancelled.
func (e *PDFium) RenderRegions(ctx context.Context, src io.ReaderAt, size int64, password string, reqs []RegionRequest) ([]*idm.Image, error) {
	out := make([]*idm.Image, len(reqs))
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(reqs) == 0 {
		return out, nil
	}
	if size <= 0 {
		return nil, fmt.Errorf("extract: empty document")
	}

	if password == "" {
		password = e.opts.Password
	}
	open, err := openRequest(src, size, password)
	if err != nil {
		return nil, fmt.Errorf("open pdf: %w", err)
	}

	doc, err := e.instance.OpenDocument(open)
	if err != nil {
		return nil, fmt.Errorf("open pdf: %w", err)
	}
	defer e.instance.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: doc.Document})

	count, err := e.instance.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: doc.Document})
	if err != nil {
		return nil, fmt.Errorf("page count: %w", err)
	}

	// Group by page so each page is rendered once no matter how many regions
	// it holds. Out-of-range pages keep their nil entries.
	byPage := make(map[int][]int)
	for i, req := range reqs {
		if req.Page < 1 || req.Page > count.PageCount {
			continue
		}
		byPage[req.Page] = append(byPage[req.Page], i)
	}
	pages := make([]int, 0, len(byPage))
	for page := range byPage {
		pages = append(pages, page)
	}
	sort.Ints(pages)

	for _, page := range pages {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		e.renderRegionPage(doc.Document, page, byPage[page], reqs, out)
	}
	if err := engineHealthy(); err != nil {
		return nil, err
	}
	return out, nil
}

// renderRegionPage renders one page once per distinct requested DPI and fills
// out at the given request indexes. Any failure leaves those entries nil: a
// broken region must not abort the rest of the book.
func (e *PDFium) renderRegionPage(doc references.FPDF_DOCUMENT, pageNum int, indexes []int, reqs []RegionRequest, out []*idm.Image) {
	page := requests.Page{ByIndex: &requests.PageByIndex{Document: doc, Index: pageNum - 1}}

	rotation, err := e.instance.FPDFPage_GetRotation(&requests.FPDFPage_GetRotation{Page: page})
	if err != nil {
		return
	}
	box := e.pageBox(page)
	if !box.Valid() || box.Area() <= 0 {
		return
	}

	oversized := e.pageOversized(page, box)

	byDPI := make(map[int][]int)
	for _, idx := range indexes {
		dpi := normalizeDPI(reqs[idx].DPI)
		if oversized && dpi > regionOversizedDPI {
			dpi = regionOversizedDPI
		}
		byDPI[dpi] = append(byDPI[dpi], idx)
	}
	dpis := make([]int, 0, len(byDPI))
	for dpi := range byDPI {
		dpis = append(dpis, dpi)
	}
	sort.Ints(dpis)

	for _, dpi := range dpis {
		rendered, err := e.instance.RenderPageInDPI(&requests.RenderPageInDPI{Page: page, DPI: dpi})
		if err != nil {
			continue
		}

		// PDFium renders straight-alpha RGBA; crop and composite it ourselves so
		// transparent page areas become white instead of black.
		img, ok := rendered.Result.RenderedImage.(*image.RGBA)
		if !ok || img == nil {
			rendered.Cleanup()
			continue
		}

		maxSide := maxSideForDPI(dpi)
		for _, idx := range byDPI[dpi] {
			requestedDPI := normalizeDPI(reqs[idx].DPI)
			var crop *image.RGBA
			if requestedDPI == dpi {
				crop = cropRegionAtDPI(img, box, rotation.PageRotation, reqs[idx].BBox, dpi)
				if crop == nil {
					continue
				}
				crop = downscaleToMax(crop, maxSide)
			} else {
				crop = e.resampleRegion(img, page, box, rotation.PageRotation, reqs[idx].BBox, requestedDPI)
				if crop == nil {
					continue
				}
			}
			if encoded, ok := encodeRegion(crop, reqs[idx].JPEG); ok {
				out[idx] = encoded
			}
		}
		rendered.Cleanup()
	}
}

// pageOversized reports whether a top-level page object extends beyond box by
// more than regionOversizedFactor page widths or heights on either side.
// Objects whose bounds cannot be read or are not finite are skipped.
func (e *PDFium) pageOversized(page requests.Page, box idm.Rect) bool {
	counted, err := e.instance.FPDFPage_CountObjects(&requests.FPDFPage_CountObjects{Page: page})
	if err != nil {
		return false
	}
	limitX := box.Width() * regionOversizedFactor
	limitY := box.Height() * regionOversizedFactor
	for i := 0; i < counted.Count; i++ {
		obj, err := e.instance.FPDFPage_GetObject(&requests.FPDFPage_GetObject{Page: page, Index: i})
		if err != nil {
			continue
		}
		bounds, err := e.instance.FPDFPageObj_GetBounds(&requests.FPDFPageObj_GetBounds{PageObject: obj.PageObject})
		if err != nil {
			continue
		}
		left, bottom := float64(bounds.Left), float64(bounds.Bottom)
		right, top := float64(bounds.Right), float64(bounds.Top)
		if !finite(left) || !finite(bottom) || !finite(right) || !finite(top) {
			continue
		}
		if left < box.X0-limitX || right > box.X1+limitX ||
			bottom < box.Y0-limitY || top > box.Y1+limitY {
			return true
		}
	}
	return false
}

func finite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// resampleRegion produces the requested region from a page bitmap rendered at
// a lower DPI, mapping every output pixel straight back to the source bitmap
// with one affine transform. The output rectangle and size come from the
// requested DPI, so it is nil only when that rectangle is empty. Only the
// needed source area, padded for the interpolation kernel and clamped to the
// bitmap, is composited on white.
func (e *PDFium) resampleRegion(img *image.RGBA, page requests.Page, box idm.Rect, rotation enums.FPDF_PAGE_ROTATION, bbox idm.Rect, requestedDPI int) *image.RGBA {
	size, err := e.instance.GetPageSizeInPixels(&requests.GetPageSizeInPixels{Page: page, DPI: requestedDPI})
	if err != nil {
		return nil
	}
	r, ok := regionPixelRect(image.Rect(0, 0, size.Width, size.Height), box, rotation, bbox, requestedDPI)
	if !ok {
		return nil
	}
	outW, outH := fitMaxSide(r.Dx(), r.Dy(), maxSideForDPI(requestedDPI))
	srcW, srcH := float64(img.Bounds().Dx()), float64(img.Bounds().Dy())
	reqW, reqH := float64(size.Width), float64(size.Height)
	// Source (bitmap) pixels per output pixel and the bitmap coordinate of
	// output pixel edge zero, for the same axis.
	ax := float64(r.Dx()) * srcW / (float64(outW) * reqW)
	ay := float64(r.Dy()) * srcH / (float64(outH) * reqH)
	bx := float64(r.Min.X) * srcW / reqW
	by := float64(r.Min.Y) * srcH / reqH
	padX, padY := 3, 3
	if ax > 1 {
		padX = int(math.Ceil(2*ax)) + 2
	}
	if ay > 1 {
		padY = int(math.Ceil(2*ay)) + 2
	}
	srcRect := image.Rect(
		max(0, int(math.Floor(bx))-padX),
		max(0, int(math.Floor(by))-padY),
		min(int(srcW), int(math.Ceil(bx+ax*float64(outW)))+padX),
		min(int(srcH), int(math.Ceil(by+ay*float64(outH)))+padY),
	)
	comp := compositeOnWhite(img, srcRect)
	// draw.Transform maps source to destination in pixel-edge coordinates,
	// so the padded subimage needs the bitmap rectangle's offset folded in.
	// Pad three pixels (at least) so every destination pixel samples only
	// inside the composited area except where it is clamped to the bitmap.
	m := f64.Aff3{
		reqW * float64(outW) / (srcW * float64(r.Dx())), 0, (float64(srcRect.Min.X) - bx) / ax,
		0, reqH * float64(outH) / (srcH * float64(r.Dy())), (float64(srcRect.Min.Y) - by) / ay,
	}
	dst := image.NewRGBA(image.Rect(0, 0, outW, outH))
	for i := range dst.Pix {
		dst.Pix[i] = 0xff
	}
	draw.CatmullRom.Transform(dst, m, comp, comp.Bounds(), draw.Src, nil)
	return dst
}

// normalizeDPI maps an unset request DPI to regionDPI.
func normalizeDPI(dpi int) int {
	if dpi <= 0 {
		return regionDPI
	}
	return dpi
}

// maxSideForDPI scales the region long-side cap proportionally for DPIs
// above the base 144 DPI; the base cap applies at or below it.
func maxSideForDPI(dpi int) int {
	dpi = normalizeDPI(dpi)
	if dpi <= regionDPI {
		return regionMaxSide
	}
	return regionMaxSide * dpi / regionDPI
}

// cropRegion maps a user-space bbox through the page's box and rotation into
// the rendered bitmap, composites the crop on white and returns it. It returns
// nil for degenerate, off-page or empty pixel rects. It is the 144 DPI form
// kept for callers that render at the base resolution.
func cropRegion(img *image.RGBA, box idm.Rect, rotation enums.FPDF_PAGE_ROTATION, bbox idm.Rect) *image.RGBA {
	return cropRegionAtDPI(img, box, rotation, bbox, regionDPI)
}

// cropRegionAtDPI is cropRegion for a bitmap rendered at dpi.
func cropRegionAtDPI(img *image.RGBA, box idm.Rect, rotation enums.FPDF_PAGE_ROTATION, bbox idm.Rect, dpi int) *image.RGBA {
	r, ok := regionPixelRect(img.Bounds(), box, rotation, bbox, dpi)
	if !ok {
		return nil
	}
	return compositeOnWhite(img, r)
}

// regionPixelRect maps a user-space bbox to the pixel rectangle it occupies in
// a bitmap rendered at dpi with the given bounds.
func regionPixelRect(bounds image.Rectangle, box idm.Rect, rotation enums.FPDF_PAGE_ROTATION, bbox idm.Rect, dpi int) (image.Rectangle, bool) {
	if !bbox.Valid() || bbox.Width() <= 0 || bbox.Height() <= 0 {
		return image.Rectangle{}, false
	}

	// Transform all four corners: the rotation mapping is axis-aligned, but
	// computing the bounding box of the corners keeps it correct either way.
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	for _, corner := range [4][2]float64{
		{bbox.X0, bbox.Y0}, {bbox.X0, bbox.Y1},
		{bbox.X1, bbox.Y0}, {bbox.X1, bbox.Y1},
	} {
		dx, dy := displayedPoint(box, rotation, corner[0], corner[1])
		minX = math.Min(minX, dx)
		maxX = math.Max(maxX, dx)
		minY = math.Min(minY, dy)
		maxY = math.Max(maxY, dy)
	}

	scale := float64(normalizeDPI(dpi)) / 72
	px0 := clampInt(int(math.Floor(minX*scale)), bounds.Min.X, bounds.Max.X)
	py0 := clampInt(int(math.Floor(minY*scale)), bounds.Min.Y, bounds.Max.Y)
	px1 := clampInt(int(math.Ceil(maxX*scale)), bounds.Min.X, bounds.Max.X)
	py1 := clampInt(int(math.Ceil(maxY*scale)), bounds.Min.Y, bounds.Max.Y)
	if px1 <= px0 || py1 <= py0 {
		return image.Rectangle{}, false
	}

	return image.Rect(px0, py0, px1, py1), true
}

// displayedPoint maps a user-space point to pre-scale displayed coordinates
// (origin top-left, y down) for the page rotation.
func displayedPoint(box idm.Rect, rotation enums.FPDF_PAGE_ROTATION, x, y float64) (float64, float64) {
	xl := x - box.X0
	yl := y - box.Y0
	w, h := box.Width(), box.Height()
	switch rotation {
	case enums.FPDF_PAGE_ROTATION_90_CW:
		return yl, xl
	case enums.FPDF_PAGE_ROTATION_180_CW:
		return w - xl, yl
	case enums.FPDF_PAGE_ROTATION_270_CW:
		return h - yl, w - xl
	default:
		return xl, h - yl
	}
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// compositeOnWhite copies r out of src and blends each straight-alpha pixel
// over white. PDFium leaves the alpha channel straight, so image/draw would
// treat it as premultiplied and darken edges.
func compositeOnWhite(src *image.RGBA, r image.Rectangle) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	for y := 0; y < r.Dy(); y++ {
		srcOff := src.PixOffset(r.Min.X, r.Min.Y+y)
		dstOff := y * dst.Stride
		for x := 0; x < r.Dx(); x++ {
			o := srcOff + x*4
			a := src.Pix[o+3]
			dst.Pix[dstOff+x*4] = overWhite(src.Pix[o], a)
			dst.Pix[dstOff+x*4+1] = overWhite(src.Pix[o+1], a)
			dst.Pix[dstOff+x*4+2] = overWhite(src.Pix[o+2], a)
			dst.Pix[dstOff+x*4+3] = 0xff
		}
	}
	return dst
}

// overWhite blends one straight-alpha channel over an opaque white backdrop.
func overWhite(c, a uint8) uint8 {
	return uint8((int(c)*int(a) + 255*(255-int(a)) + 127) / 255)
}

// downscaleToMax shrinks img with an area-average filter so its long side is at
// most maxSide. Smaller images are returned unchanged.
func downscaleToMax(img *image.RGBA, maxSide int) *image.RGBA {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	nw, nh := fitMaxSide(w, h, maxSide)
	if nw == w && nh == h {
		return img
	}
	return resizeArea(img, nw, nh)
}

// fitMaxSide returns the dimensions downscaleToMax produces for w x h.
func fitMaxSide(w, h, maxSide int) (int, int) {
	if w <= maxSide && h <= maxSide {
		return w, h
	}
	if w >= h {
		nh := int(math.Round(float64(h) * float64(maxSide) / float64(w)))
		return maxSide, max(1, nh)
	}
	nw := int(math.Round(float64(w) * float64(maxSide) / float64(h)))
	return max(1, nw), maxSide
}

// resizeArea averages the source area each destination pixel covers. It is
// stdlib-only and good enough for halving or reducing whole-page renders.
func resizeArea(src *image.RGBA, dw, dh int) *image.RGBA {
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	xScale := float64(sw) / float64(dw)
	yScale := float64(sh) / float64(dh)

	for dy := 0; dy < dh; dy++ {
		sy0 := float64(dy) * yScale
		sy1 := float64(dy+1) * yScale
		syStart := int(math.Floor(sy0))
		syEnd := min(sh, int(math.Ceil(sy1)))
		for dx := 0; dx < dw; dx++ {
			sx0 := float64(dx) * xScale
			sx1 := float64(dx+1) * xScale
			sxStart := int(math.Floor(sx0))
			sxEnd := min(sw, int(math.Ceil(sx1)))

			var sr, sg, sb, weight float64
			for sy := syStart; sy < syEnd; sy++ {
				wy := math.Min(sy1, float64(sy+1)) - math.Max(sy0, float64(sy))
				if wy <= 0 {
					continue
				}
				for sx := sxStart; sx < sxEnd; sx++ {
					wx := math.Min(sx1, float64(sx+1)) - math.Max(sx0, float64(sx))
					if wx <= 0 {
						continue
					}
					w := wx * wy
					o := src.PixOffset(sx, sy)
					sr += float64(src.Pix[o]) * w
					sg += float64(src.Pix[o+1]) * w
					sb += float64(src.Pix[o+2]) * w
					weight += w
				}
			}

			o := dst.PixOffset(dx, dy)
			if weight > 0 {
				dst.Pix[o] = uint8(math.Round(sr / weight))
				dst.Pix[o+1] = uint8(math.Round(sg / weight))
				dst.Pix[o+2] = uint8(math.Round(sb / weight))
			}
			dst.Pix[o+3] = 0xff
		}
	}
	return dst
}

// encodeRegion encodes the opaque crop as JPEG q85 or PNG and wraps it as an
// idm.Image. It reports false when encoding fails.
func encodeRegion(img *image.RGBA, asJPEG bool) (*idm.Image, bool) {
	var buf bytes.Buffer
	mediaType := "image/png"
	if asJPEG {
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
			return nil, false
		}
		mediaType = "image/jpeg"
	} else {
		enc := png.Encoder{CompressionLevel: png.DefaultCompression}
		if err := enc.Encode(&buf, img); err != nil {
			return nil, false
		}
	}
	b := img.Bounds()
	return &idm.Image{
		Data:        buf.Bytes(),
		MediaType:   mediaType,
		PixelWidth:  b.Dx(),
		PixelHeight: b.Dy(),
		Upright:     false,
	}, true
}
