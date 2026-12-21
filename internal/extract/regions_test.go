package extract

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"strconv"
	"testing"

	"github.com/klippa-app/go-pdfium/requests"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/testpdf"
)

var (
	regionRed  = [3]float64{1, 0, 0}
	regionBlue = [3]float64{0, 0, 1}
)

func newRegionExtractor(t *testing.T) *PDFium {
	t.Helper()
	e, err := NewPDFium(Options{})
	if err != nil {
		t.Fatalf("NewPDFium: %v", err)
	}
	t.Cleanup(func() { _ = e.Close() })
	return e
}

func renderRegionImages(t *testing.T, e *PDFium, pdf []byte, reqs ...RegionRequest) []*idm.Image {
	t.Helper()
	images, err := e.RenderRegions(context.Background(), bytes.NewReader(pdf), int64(len(pdf)), "", reqs)
	if err != nil {
		t.Fatalf("RenderRegions: %v", err)
	}
	if len(images) != len(reqs) {
		t.Fatalf("RenderRegions returned %d images, want %d", len(images), len(reqs))
	}
	return images
}

func decodeRegion(t *testing.T, img *idm.Image) image.Image {
	t.Helper()
	if img == nil {
		t.Fatal("image is nil")
	}
	var (
		decoded image.Image
		err     error
	)
	switch img.MediaType {
	case "image/png":
		decoded, err = png.Decode(bytes.NewReader(img.Data))
	case "image/jpeg":
		decoded, err = jpeg.Decode(bytes.NewReader(img.Data))
	default:
		t.Fatalf("MediaType = %q, want image/png or image/jpeg", img.MediaType)
	}
	if err != nil {
		t.Fatalf("decode %s: %v", img.MediaType, err)
	}
	return decoded
}

func filledRect(x0, y0, x1, y1 float64, rgb [3]float64) testpdf.Path {
	return testpdf.Path{
		Ops:     []testpdf.PathOp{{Op: "re", Args: []float64{x0, y0, x1 - x0, y1 - y0}}},
		Fill:    true,
		FillRGB: rgb,
	}
}

func nearRGB(c color.Color, want [3]uint8, tol int) bool {
	r, g, b, _ := c.RGBA()
	return absInt(int(r>>8)-int(want[0])) <= tol &&
		absInt(int(g>>8)-int(want[1])) <= tol &&
		absInt(int(b>>8)-int(want[2])) <= tol
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// TestRenderRegionsMapsRotationsAndBoxes requests a region around one of two
// coloured rectangles on pages with every rotation and with non-zero-origin
// media and crop boxes. The crop must contain only the requested rectangle,
// centred, with the swapped pixel dimensions for quarter turns.
func TestRenderRegionsMapsRotationsAndBoxes(t *testing.T) {
	type geometry struct {
		name     string
		mediaBox string
		cropBox  string
		red      idm.Rect
		blue     idm.Rect
		request  idm.Rect
	}

	geometries := []geometry{
		{
			name:     "default media box",
			mediaBox: "[0 0 300 400]",
			red:      idm.Rect{X0: 40, Y0: 40, X1: 90, Y1: 70},
			blue:     idm.Rect{X0: 200, Y0: 250, X1: 250, Y1: 280},
			request:  idm.Rect{X0: 30, Y0: 30, X1: 100, Y1: 80},
		},
		{
			name:     "non-zero media box origin",
			mediaBox: "[100 100 400 500]",
			red:      idm.Rect{X0: 140, Y0: 140, X1: 190, Y1: 170},
			blue:     idm.Rect{X0: 300, Y0: 350, X1: 350, Y1: 380},
			request:  idm.Rect{X0: 130, Y0: 130, X1: 200, Y1: 180},
		},
		{
			name:     "crop box inside non-zero media box",
			mediaBox: "[100 100 400 500]",
			cropBox:  "[120 120 380 480]",
			red:      idm.Rect{X0: 150, Y0: 160, X1: 200, Y1: 190},
			blue:     idm.Rect{X0: 300, Y0: 300, X1: 350, Y1: 330},
			request:  idm.Rect{X0: 140, Y0: 150, X1: 210, Y1: 200},
		},
	}

	for _, g := range geometries {
		for _, deg := range []int{0, 90, 180, 270} {
			t.Run(g.name+"/rotate "+strconv.Itoa(deg), func(t *testing.T) {
				opts := []testpdf.Option{
					testpdf.WithMediaBox(func(int) string { return g.mediaBox }),
					testpdf.WithRotate(1, deg),
					testpdf.WithPaths(1,
						filledRect(g.red.X0, g.red.Y0, g.red.X1, g.red.Y1, regionRed),
						filledRect(g.blue.X0, g.blue.Y0, g.blue.X1, g.blue.Y1, regionBlue),
					),
				}
				if g.cropBox != "" {
					opts = append(opts, testpdf.WithCropBox(func(int) string { return g.cropBox }))
				}
				pdf := testpdf.Build(1, opts...)

				images := renderRegionImages(t, newRegionExtractor(t), pdf, RegionRequest{
					Page: 1,
					BBox: g.request,
				})
				img := images[0]
				if img == nil {
					t.Fatal("region image is nil")
				}
				if img.MediaType != "image/png" {
					t.Errorf("MediaType = %q, want image/png", img.MediaType)
				}
				if img.Upright {
					t.Error("Upright = true, want false")
				}

				wantW, wantH := 140, 100
				if deg == 90 || deg == 270 {
					wantW, wantH = wantH, wantW
				}
				if absInt(img.PixelWidth-wantW) > 1 || absInt(img.PixelHeight-wantH) > 1 {
					t.Errorf("PixelWidth x PixelHeight = %dx%d, want %dx%d (±1)", img.PixelWidth, img.PixelHeight, wantW, wantH)
				}

				decoded := decodeRegion(t, img)
				b := decoded.Bounds()
				if b.Dx() != img.PixelWidth || b.Dy() != img.PixelHeight {
					t.Errorf("decoded size = %dx%d, want %dx%d", b.Dx(), b.Dy(), img.PixelWidth, img.PixelHeight)
				}
				if !nearRGB(decoded.At(b.Dx()/2, b.Dy()/2), [3]uint8{255, 0, 0}, 12) {
					t.Errorf("centre pixel = %v, want red", decoded.At(b.Dx()/2, b.Dy()/2))
				}
				for _, p := range []image.Point{{2, 2}, {b.Dx() - 3, 2}, {2, b.Dy() - 3}, {b.Dx() - 3, b.Dy() - 3}} {
					if !nearRGB(decoded.At(p.X, p.Y), [3]uint8{255, 255, 255}, 12) {
						t.Errorf("margin pixel %v = %v, want white", p, decoded.At(p.X, p.Y))
					}
				}
				for y := b.Min.Y; y < b.Max.Y; y++ {
					for x := b.Min.X; x < b.Max.X; x++ {
						r, g, bl, _ := decoded.At(x, y).RGBA()
						if bl>>8 > 150 && r>>8 < 100 && g>>8 < 100 {
							t.Fatalf("pixel (%d,%d) = %v contains the other rectangle", x, y, decoded.At(x, y))
						}
					}
				}
			})
		}
	}
}

func colorCentroid(img image.Image, match func(r, g, b uint8) bool) (x, y float64, count int) {
	b := img.Bounds()
	for py := b.Min.Y; py < b.Max.Y; py++ {
		for px := b.Min.X; px < b.Max.X; px++ {
			r, g, bl, _ := img.At(px, py).RGBA()
			if match(uint8(r>>8), uint8(g>>8), uint8(bl>>8)) {
				x += float64(px)
				y += float64(py)
				count++
			}
		}
	}
	if count > 0 {
		x /= float64(count)
		y /= float64(count)
	}
	return x, y, count
}

func isRed(r, g, b uint8) bool  { return r > 150 && g < 100 && b < 100 }
func isBlue(r, g, b uint8) bool { return b > 150 && r < 100 && g < 100 }

// TestRenderRegionsRotatedSpanMatchesFullPage requests one region spanning two
// coloured rectangles on a rotated page. The colour positions must match a
// full-page PDFium render, confirming PDF rotation semantics rather than an
// assumed mapping.
func TestRenderRegionsRotatedSpanMatchesFullPage(t *testing.T) {
	tests := []struct {
		deg          int
		wantRedLeft  bool
		wantRedAbove bool
	}{
		{deg: 0, wantRedAbove: false},
		{deg: 90, wantRedLeft: true},
		{deg: 180, wantRedAbove: true},
		{deg: 270, wantRedLeft: false},
	}

	for _, tt := range tests {
		t.Run("rotate "+strconv.Itoa(tt.deg), func(t *testing.T) {
			pdf := testpdf.Build(1,
				testpdf.WithMediaBox(func(int) string { return "[0 0 300 400]" }),
				testpdf.WithRotate(1, tt.deg),
				testpdf.WithPaths(1,
					filledRect(40, 40, 90, 70, regionRed),
					filledRect(40, 300, 90, 330, regionBlue),
				),
			)
			e := newRegionExtractor(t)
			full := renderFullPageRegion(t, e, pdf, 0)

			fullRedX, fullRedY, fullRedN := colorCentroid(full, isRed)
			fullBlueX, fullBlueY, fullBlueN := colorCentroid(full, isBlue)
			if fullRedN == 0 || fullBlueN == 0 {
				t.Fatalf("full page render missing colours: red=%d blue=%d", fullRedN, fullBlueN)
			}
			if tt.wantRedLeft != (fullRedX < fullBlueX) {
				t.Errorf("full page red x %.1f, blue x %.1f; want red left = %v", fullRedX, fullBlueX, tt.wantRedLeft)
			}
			if tt.wantRedAbove != (fullRedY < fullBlueY) {
				t.Errorf("full page red y %.1f, blue y %.1f; want red above = %v", fullRedY, fullBlueY, tt.wantRedAbove)
			}

			images := renderRegionImages(t, e, pdf, RegionRequest{
				Page: 1,
				BBox: idm.Rect{X0: 30, Y0: 30, X1: 100, Y1: 340},
			})
			decoded := decodeRegion(t, images[0])
			cropRedX, cropRedY, cropRedN := colorCentroid(decoded, isRed)
			cropBlueX, cropBlueY, cropBlueN := colorCentroid(decoded, isBlue)
			if cropRedN == 0 || cropBlueN == 0 {
				t.Fatalf("crop missing colours: red=%d blue=%d", cropRedN, cropBlueN)
			}
			if (fullRedX < fullBlueX) != (cropRedX < cropBlueX) {
				t.Errorf("horizontal order differs: full red %.1f blue %.1f, crop red %.1f blue %.1f",
					fullRedX, fullBlueX, cropRedX, cropBlueX)
			}
			if (fullRedY < fullBlueY) != (cropRedY < cropBlueY) {
				t.Errorf("vertical order differs: full red %.1f blue %.1f, crop red %.1f blue %.1f",
					fullRedY, fullBlueY, cropRedY, cropBlueY)
			}
		})
	}
}

// TestRenderRegionsFlippedImageMatchesFullPage places an image with a
// negative-d matrix (the PDF idiom for a vertically flipped tile) and checks
// the cropped region matches the full-page PDFium render pixel for pixel, so
// the flip is applied exactly as the reader sees it.
func TestRenderRegionsFlippedImageMatchesFullPage(t *testing.T) {
	// 4x4 samples: top two rows red, bottom two rows blue.
	rgb := make([]byte, 4*4*3)
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			o := (y*4 + x) * 3
			if y < 2 {
				rgb[o] = 255
			} else {
				rgb[o+2] = 255
			}
		}
	}
	pdf := testpdf.Build(1,
		testpdf.WithMediaBox(func(int) string { return "[0 0 200 200]" }),
		testpdf.WithImageAt(1, testpdf.FlateImage(rgb, 4, 4), [6]float64{100, 0, 0, -100, 50, 200}),
	)
	e := newRegionExtractor(t)
	full := renderFullPageRegion(t, e, pdf, 0)

	images := renderRegionImages(t, e, pdf, RegionRequest{
		Page: 1,
		BBox: idm.Rect{X0: 50, Y0: 100, X1: 150, Y1: 200},
	})
	img := images[0]
	if img == nil {
		t.Fatal("region image is nil")
	}
	decoded := decodeRegion(t, img)
	if img.PixelWidth != 200 || img.PixelHeight != 200 {
		t.Fatalf("size = %dx%d, want 200x200", img.PixelWidth, img.PixelHeight)
	}

	// Rotation 0 maps user x 50..150 to pixels 100..300 and user y 100..200
	// to the top half of the 400x400 page render.
	for y := 0; y < 200; y++ {
		for x := 0; x < 200; x++ {
			got := decoded.At(x, y)
			want := full.At(100+x, y)
			if !nearRGB(got, rgbOf(want), 0) {
				t.Fatalf("pixel (%d,%d) = %v, full-page render = %v", x, y, got, want)
			}
		}
	}

	top := decoded.At(100, 50)
	bottom := decoded.At(100, 150)
	if nearRGB(top, [3]uint8{255, 255, 255}, 10) || nearRGB(bottom, [3]uint8{255, 255, 255}, 10) {
		t.Fatalf("top %v / bottom %v are white; image did not render", top, bottom)
	}
	if nearRGB(top, rgbOf(bottom), 10) {
		t.Fatalf("top and bottom colours are identical (%v); flip was not rendered", top)
	}
	if !nearRGB(top, rgbOf(full.At(200, 50)), 0) || !nearRGB(bottom, rgbOf(full.At(200, 150)), 0) {
		t.Errorf("top %v / bottom %v do not match full-page render top %v / bottom %v",
			top, bottom, full.At(200, 50), full.At(200, 150))
	}
}

func rgbOf(c color.Color) [3]uint8 {
	r, g, b, _ := c.RGBA()
	return [3]uint8{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8)}
}

// TestRenderRegionsBlankAreaIsWhite checks that unpainted page areas are
// composited on white instead of being encoded as transparent black.
func TestRenderRegionsBlankAreaIsWhite(t *testing.T) {
	pdf := testpdf.Build(1,
		testpdf.WithMediaBox(func(int) string { return "[0 0 100 100]" }),
		testpdf.WithPages(),
	)
	e := newRegionExtractor(t)
	bbox := idm.Rect{X0: 25, Y0: 25, X1: 75, Y1: 75}
	images := renderRegionImages(t, e, pdf,
		RegionRequest{Page: 1, BBox: bbox, JPEG: false},
		RegionRequest{Page: 1, BBox: bbox, JPEG: true},
	)

	for i, mediaType := range []string{"image/png", "image/jpeg"} {
		img := images[i]
		if img == nil {
			t.Fatalf("%s image is nil", mediaType)
		}
		if img.MediaType != mediaType {
			t.Errorf("MediaType = %q, want %q", img.MediaType, mediaType)
		}
		decoded := decodeRegion(t, img)
		b := decoded.Bounds()
		for _, p := range []image.Point{{b.Dx() / 2, b.Dy() / 2}, {4, 4}, {b.Dx() - 5, b.Dy() - 5}} {
			if !nearRGB(decoded.At(p.X, p.Y), [3]uint8{255, 255, 255}, 8) {
				t.Errorf("%s pixel %v = %v, want white", mediaType, p, decoded.At(p.X, p.Y))
			}
		}
	}
}

// TestRenderRegionsDownscaleCapsLongSide requests a crop larger than 1600 px
// at 144 DPI and checks it is downscaled with its aspect ratio and colours
// intact, while a smaller crop is left at full resolution.
func TestRenderRegionsDownscaleCapsLongSide(t *testing.T) {
	pdf := testpdf.Build(1,
		testpdf.WithMediaBox(func(int) string { return "[0 0 1200 900]" }),
		testpdf.WithPaths(1,
			filledRect(0, 0, 600, 900, regionRed),
			filledRect(600, 0, 1200, 900, regionBlue),
		),
	)
	e := newRegionExtractor(t)
	full := idm.Rect{X0: 0, Y0: 0, X1: 1200, Y1: 900}
	images := renderRegionImages(t, e, pdf,
		RegionRequest{Page: 1, BBox: full, JPEG: false},
		RegionRequest{Page: 1, BBox: full, JPEG: true},
		RegionRequest{Page: 1, BBox: idm.Rect{X0: 100, Y0: 100, X1: 600, Y1: 500}, JPEG: false},
	)

	for i, mediaType := range []string{"image/png", "image/jpeg"} {
		img := images[i]
		if img == nil {
			t.Fatalf("%s image is nil", mediaType)
		}
		if img.MediaType != mediaType {
			t.Errorf("MediaType = %q, want %q", img.MediaType, mediaType)
		}
		if img.PixelWidth != 1600 || img.PixelHeight != 1200 {
			t.Errorf("%s size = %dx%d, want 1600x1200", mediaType, img.PixelWidth, img.PixelHeight)
		}
		decoded := decodeRegion(t, img)
		if b := decoded.Bounds(); b.Dx() != 1600 || b.Dy() != 1200 {
			t.Errorf("%s decoded size = %dx%d, want 1600x1200", mediaType, b.Dx(), b.Dy())
		}
		if !nearRGB(decoded.At(400, 600), [3]uint8{255, 0, 0}, 20) {
			t.Errorf("%s left half = %v, want red", mediaType, decoded.At(400, 600))
		}
		if !nearRGB(decoded.At(1200, 600), [3]uint8{0, 0, 255}, 20) {
			t.Errorf("%s right half = %v, want blue", mediaType, decoded.At(1200, 600))
		}
	}

	small := images[2]
	if small == nil {
		t.Fatal("small region image is nil")
	}
	if small.PixelWidth != 1000 || small.PixelHeight != 800 {
		t.Errorf("small region size = %dx%d, want 1000x800 (no downscale)", small.PixelWidth, small.PixelHeight)
	}
}

// TestRenderRegionsAlignmentKeepsInvalidEntriesNil mixes valid and invalid
// requests and checks only the invalid positions are nil, with valid crops
// still carrying the right page's content.
func TestRenderRegionsAlignmentKeepsInvalidEntriesNil(t *testing.T) {
	pdf := testpdf.Build(2,
		testpdf.WithMediaBox(func(int) string { return "[0 0 200 200]" }),
		testpdf.WithPaths(1, filledRect(40, 40, 90, 70, regionRed)),
		testpdf.WithPaths(2, filledRect(40, 40, 90, 70, regionBlue)),
	)
	valid1 := idm.Rect{X0: 30, Y0: 30, X1: 100, Y1: 80}
	reqs := []RegionRequest{
		{Page: 1, BBox: valid1},
		{Page: 0, BBox: valid1},
		{Page: 1, BBox: idm.Rect{X0: 30, Y0: 30, X1: 30, Y1: 80}},
		{Page: 1, BBox: idm.Rect{X0: -100, Y0: 30, X1: -50, Y1: 80}},
		{Page: 2, BBox: valid1},
		{Page: 99, BBox: valid1},
		{Page: 1, BBox: idm.Rect{X0: math.NaN(), Y0: 30, X1: 100, Y1: 80}},
		{Page: 1, BBox: valid1, JPEG: true},
	}

	images := renderRegionImages(t, newRegionExtractor(t), pdf, reqs...)
	for _, i := range []int{1, 2, 3, 5, 6} {
		if images[i] != nil {
			t.Errorf("images[%d] is non-nil for invalid request %+v", i, reqs[i])
		}
	}
	for i, want := range map[int][3]uint8{0: {255, 0, 0}, 4: {0, 0, 255}, 7: {255, 0, 0}} {
		if images[i] == nil {
			t.Fatalf("images[%d] is nil for valid request %+v", i, reqs[i])
		}
		decoded := decodeRegion(t, images[i])
		b := decoded.Bounds()
		if !nearRGB(decoded.At(b.Dx()/2, b.Dy()/2), want, 20) {
			t.Errorf("images[%d] centre = %v, want %v", i, decoded.At(b.Dx()/2, b.Dy()/2), want)
		}
	}
}

func TestRenderRegionsErrors(t *testing.T) {
	e := newRegionExtractor(t)
	pdf := testpdf.Build(1)

	t.Run("cancelled context", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		images, err := e.RenderRegions(ctx, bytes.NewReader(pdf), int64(len(pdf)), "", []RegionRequest{
			{Page: 1, BBox: idm.Rect{X0: 10, Y0: 10, X1: 50, Y1: 50}},
		})
		if err == nil {
			t.Fatalf("RenderRegions with cancelled context returned nil error (images=%v)", images)
		}
	})

	t.Run("unreadable document", func(t *testing.T) {
		bad := []byte("not a pdf")
		_, err := e.RenderRegions(context.Background(), bytes.NewReader(bad), int64(len(bad)), "", []RegionRequest{
			{Page: 1, BBox: idm.Rect{X0: 10, Y0: 10, X1: 50, Y1: 50}},
		})
		if err == nil {
			t.Fatal("RenderRegions with unreadable document returned nil error")
		}
	})
}

// renderFullPageRegion returns the PDFium full-page render at regionDPI with
// transparency composited on white, so tests can use it as ground truth.
func renderFullPageRegion(t *testing.T, e *PDFium, pdf []byte, pageIndex int) *image.RGBA {
	t.Helper()
	doc, err := e.instance.OpenDocument(&requests.OpenDocument{
		FileReader:     bytes.NewReader(pdf),
		FileReaderSize: int64(len(pdf)),
	})
	if err != nil {
		t.Fatalf("OpenDocument: %v", err)
	}
	defer e.instance.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: doc.Document})

	page := requests.Page{ByIndex: &requests.PageByIndex{Document: doc.Document, Index: pageIndex}}
	rendered, err := e.instance.RenderPageInDPI(&requests.RenderPageInDPI{Page: page, DPI: regionDPI})
	if err != nil {
		t.Fatalf("RenderPageInDPI: %v", err)
	}
	defer rendered.Cleanup()
	rgba, ok := rendered.Result.RenderedImage.(*image.RGBA)
	if !ok || rgba == nil {
		t.Fatal("full-page render is not RGBA")
	}
	return compositeOnWhite(rgba, rgba.Bounds())
}
