package extract

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"os"
	"sort"
	"strconv"
	"testing"
	"time"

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
			full := renderFullPageRegion(t, e, bytes.NewReader(pdf), int64(len(pdf)), 0)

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

// TestRenderRegionsOffsetCropFullPageMatchesFullRender requests the whole
// offset crop box on an asymmetric page for quarter turns and checks the
// result matches the PDFium full-page render pixel for pixel, pinning
// rotation and non-zero origin together.
func TestRenderRegionsOffsetCropFullPageMatchesFullRender(t *testing.T) {
	const (
		mediaBox = "[100 100 400 500]"
		cropBox  = "[120 120 380 480]"
	)
	crop := idm.Rect{X0: 120, Y0: 120, X1: 380, Y1: 480}

	for _, deg := range []int{90, 270} {
		t.Run("rotate "+strconv.Itoa(deg), func(t *testing.T) {
			pdf := testpdf.Build(1,
				testpdf.WithMediaBox(func(int) string { return mediaBox }),
				testpdf.WithCropBox(func(int) string { return cropBox }),
				testpdf.WithRotate(1, deg),
				testpdf.WithPaths(1,
					filledRect(150, 300, 220, 350, regionRed),
					filledRect(250, 140, 340, 220, regionBlue),
				),
			)
			e := newRegionExtractor(t)
			full := renderFullPageRegion(t, e, bytes.NewReader(pdf), int64(len(pdf)), 0)

			images := renderRegionImages(t, e, pdf, RegionRequest{Page: 1, BBox: crop})
			img := images[0]
			if img == nil {
				t.Fatal("full crop region is nil")
			}
			decoded := decodeRegion(t, img)
			if decoded.Bounds() != full.Bounds() {
				t.Fatalf("crop size = %v, full-page render = %v", decoded.Bounds(), full.Bounds())
			}
			for y := full.Bounds().Min.Y; y < full.Bounds().Max.Y; y++ {
				for x := full.Bounds().Min.X; x < full.Bounds().Max.X; x++ {
					if !nearRGB(decoded.At(x, y), rgbOf(full.At(x, y)), 0) {
						t.Fatalf("pixel (%d,%d) = %v, full-page render = %v", x, y, decoded.At(x, y), full.At(x, y))
					}
				}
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
	full := renderFullPageRegion(t, e, bytes.NewReader(pdf), int64(len(pdf)), 0)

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

// TestCompositeOnWhiteStraightAlpha checks the blending arithmetic on
// hand-built straight-alpha RGBA pixels; PDFium renders opaque pages for the
// testpdf fixtures, so this is the only way to exercise the alpha path.
func TestCompositeOnWhiteStraightAlpha(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 3, 1))
	copy(src.Pix, []byte{
		255, 0, 0, 128, // half-transparent red
		0, 255, 0, 0, // fully transparent green (contributes nothing)
		0, 0, 255, 255, // opaque blue
	})
	got := compositeOnWhite(src, src.Bounds())

	tests := []struct {
		x    int
		want [4]uint8
	}{
		{x: 0, want: [4]uint8{255, 127, 127, 255}},
		{x: 1, want: [4]uint8{255, 255, 255, 255}},
		{x: 2, want: [4]uint8{0, 0, 255, 255}},
	}
	for _, tt := range tests {
		c := got.RGBAAt(tt.x, 0)
		if absInt(int(c.R)-int(tt.want[0])) > 1 ||
			absInt(int(c.G)-int(tt.want[1])) > 1 ||
			absInt(int(c.B)-int(tt.want[2])) > 1 {
			t.Errorf("pixel %d = %+v, want RGB %v (±1)", tt.x, c, tt.want[:3])
		}
		if c.A != 255 {
			t.Errorf("pixel %d alpha = %d, want 255", tt.x, c.A)
		}
	}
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

func openLLM(t *testing.T) (*os.File, int64) {
	t.Helper()
	path := os.Getenv("REFLOW_GOLDEN_LLM")
	if path == "" {
		t.Skip("REFLOW_GOLDEN_LLM is not set")
	}
	f, err := os.Open(path)
	if err != nil {
		t.Skipf("llm.pdf not available: %v", err)
	}
	t.Cleanup(func() { _ = f.Close() })
	info, err := f.Stat()
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	return f, info.Size()
}

// bandLuma returns the mean grayscale value of rows [y0, y1) in img.
func bandLuma(img image.Image, y0, y1 int) float64 {
	b := img.Bounds()
	if y1 > b.Max.Y {
		y1 = b.Max.Y
	}
	var sum, n float64
	for y := y0; y < y1; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, _ := img.At(x, y).RGBA()
			sum += 0.299*float64(r>>8) + 0.587*float64(g>>8) + 0.114*float64(bl>>8)
			n++
		}
	}
	if n == 0 {
		return 0
	}
	return sum / n
}

// meanAbsDiff compares img to the region of ref starting at origin, optionally
// vertically flipped, and returns the mean absolute channel difference.
func meanAbsDiff(img, ref image.Image, origin image.Point, flip bool) float64 {
	b := img.Bounds()
	rb := ref.Bounds()
	var sum float64
	var n int
	for y := 0; y < b.Dy(); y++ {
		srcY := origin.Y + y
		if flip {
			srcY = origin.Y + b.Dy() - 1 - y
		}
		if srcY < rb.Min.Y || srcY >= rb.Max.Y {
			continue
		}
		for x := 0; x < b.Dx(); x++ {
			srcX := origin.X + x
			if srcX < rb.Min.X || srcX >= rb.Max.X {
				continue
			}
			ar, ag, ab, _ := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			br, bg, bb, _ := ref.At(srcX, srcY).RGBA()
			sum += math.Abs(float64(ar>>8)-float64(br>>8)) +
				math.Abs(float64(ag>>8)-float64(bg>>8)) +
				math.Abs(float64(ab>>8)-float64(bb>>8))
			n += 3
		}
	}
	if n == 0 {
		return 0
	}
	return sum / float64(n)
}

// TestRenderRegionsLLMPage27 renders the Figure 1.2 screenshot region from the
// private book and checks it is upright and matches a full-page render.
func TestRenderRegionsLLMPage27(t *testing.T) {
	src, size := openLLM(t)
	e := newRegionExtractor(t)
	req := RegionRequest{
		Page: 27,
		BBox: idm.Rect{X0: 102.3, Y0: 360.5, X1: 474, Y1: 612},
	}

	start := time.Now()
	images, err := e.RenderRegions(context.Background(), src, size, "", []RegionRequest{req})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("RenderRegions: %v", err)
	}
	if images[0] == nil {
		t.Fatal("page 27 region is nil")
	}
	img := images[0]
	t.Logf("page 27 region %dx%d %s in %v (%d bytes)", img.PixelWidth, img.PixelHeight, img.MediaType, elapsed, len(img.Data))
	if img.Upright {
		t.Error("Upright = true, want false")
	}
	if img.MediaType != "image/png" {
		t.Errorf("MediaType = %q, want image/png", img.MediaType)
	}
	if absInt(img.PixelWidth-744) > 1 || absInt(img.PixelHeight-503) > 1 {
		t.Errorf("size = %dx%d, want 744x503 (±1)", img.PixelWidth, img.PixelHeight)
	}

	full := renderFullPageRegion(t, e, src, size, 26)
	decoded := decodeRegion(t, img)

	// Rotation 0 on the 531x666pt page: x 102.3..474, y 360.5..612 map to
	// pixels (204,108)-(948,611).
	origin := image.Pt(204, 108)
	direct := meanAbsDiff(decoded, full, origin, false)
	flipped := meanAbsDiff(decoded, full, origin, true)
	h := decoded.Bounds().Dy()
	top, bottom := bandLuma(decoded, 0, h/10), bandLuma(decoded, h-h/10, h)
	fullTop := bandLuma(full, origin.Y, origin.Y+h/10)
	fullBottom := bandLuma(full, origin.Y+h-h/10, origin.Y+h)
	t.Logf("page 27 vs full-page crop: direct diff %.3f, flipped diff %.3f; top/bottom luma %.1f/%.1f (full %.1f/%.1f)",
		direct, flipped, top, bottom, fullTop, fullBottom)
	if direct > 1 {
		t.Errorf("region differs from full-page crop: mean abs diff %.3f", direct)
	}
	if direct >= flipped {
		t.Errorf("region is not upright: direct diff %.3f >= flipped diff %.3f", direct, flipped)
	}
	dark := darkPixelFraction(decoded, 200)
	t.Logf("page 27 dark-pixel fraction (luma < 200): %.3f", dark)
	if dark < 0.01 {
		t.Errorf("region looks blank: dark-pixel fraction %.3f", dark)
	}
}

func darkPixelFraction(img image.Image, threshold float64) float64 {
	b := img.Bounds()
	var dark, total int
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, _ := img.At(x, y).RGBA()
			luma := 0.299*float64(r>>8) + 0.587*float64(g>>8) + 0.114*float64(bl>>8)
			if luma < threshold {
				dark++
			}
			total++
		}
	}
	if total == 0 {
		return 0
	}
	return float64(dark) / float64(total)
}

// TestRenderRegionsLLMTimings logs per-region render and encode timings on the
// private book and the full cover page as JPEG.
func TestRenderRegionsLLMTimings(t *testing.T) {
	src, size := openLLM(t)
	e := newRegionExtractor(t)

	specs := []struct {
		page       int
		l, b, r, t float64
		jpeg       bool
	}{
		{25, 66, 338, 476, 478, false},
		{27, 102, 360, 474, 612, true},
		{28, 70, 275, 474, 466, false},
		{30, 60, 430, 476, 606, false},
		{31, 60, 290, 474, 600, false},
		{32, 60, 410, 474, 585, false},
		{34, 94, 241, 460, 299, false},
		{35, 60, 350, 474, 610, false},
		{36, 60, 350, 474, 610, false},
		{41, 60, 410, 474, 610, false},
		{42, 60, 350, 474, 610, false},
		{43, 60, 350, 474, 610, false},
		{47, 70, 380, 474, 610, false},
		{48, 60, 350, 474, 610, false},
		{50, 70, 470, 474, 610, false},
		{51, 60, 350, 474, 610, false},
		{52, 70, 415, 474, 600, false},
		{57, 60, 350, 474, 610, false},
		{101, 70, 390, 474, 610, false},
		{305, 60, 360, 474, 600, true},
	}
	reqs := make([]RegionRequest, len(specs))
	for i, s := range specs {
		reqs[i] = RegionRequest{
			Page: s.page,
			BBox: idm.Rect{X0: s.l, Y0: s.b, X1: s.r, Y1: s.t},
			JPEG: s.jpeg,
		}
	}

	// End-to-end RenderRegions wall time for all 20 regions in one call.
	start := time.Now()
	images, err := e.RenderRegions(context.Background(), src, size, "", reqs)
	total := time.Since(start)
	if err != nil {
		t.Fatalf("RenderRegions: %v", err)
	}
	valid := 0
	totalBytes := 0
	for _, img := range images {
		if img != nil {
			valid++
			totalBytes += len(img.Data)
		}
	}
	t.Logf("20 regions in one RenderRegions call: %v total, avg %v/region, %d/%d non-nil, %d KB",
		total, total/time.Duration(len(reqs)), valid, len(reqs), totalBytes/1024)

	// Split render and encode costs by rendering each page once and timing
	// crop+downscale+encode per region.
	doc, err := e.instance.OpenDocument(&requests.OpenDocument{
		FileReader:     io.NewSectionReader(src, 0, size),
		FileReaderSize: size,
	})
	if err != nil {
		t.Fatalf("OpenDocument: %v", err)
	}
	defer e.instance.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: doc.Document})

	var renderTimes, encodeTimes, regionTotals []time.Duration
	byPage := map[int][]int{}
	for i, r := range reqs {
		byPage[r.Page] = append(byPage[r.Page], i)
	}
	pageOrder := make([]int, 0, len(byPage))
	for page := range byPage {
		pageOrder = append(pageOrder, page)
	}
	sort.Ints(pageOrder)
	for _, pageNum := range pageOrder {
		page := requests.Page{ByIndex: &requests.PageByIndex{Document: doc.Document, Index: pageNum - 1}}
		rotation, err := e.instance.FPDFPage_GetRotation(&requests.FPDFPage_GetRotation{Page: page})
		if err != nil {
			t.Fatalf("rotation page %d: %v", pageNum, err)
		}
		box := e.pageBox(page)
		renderStart := time.Now()
		rendered, err := e.instance.RenderPageInDPI(&requests.RenderPageInDPI{Page: page, DPI: regionDPI})
		renderDur := time.Since(renderStart)
		renderTimes = append(renderTimes, renderDur)
		if err != nil {
			t.Fatalf("render page %d: %v", pageNum, err)
		}
		img, ok := rendered.Result.RenderedImage.(*image.RGBA)
		if !ok || img == nil {
			rendered.Cleanup()
			t.Fatalf("page %d render is not RGBA", pageNum)
		}
		for _, idx := range byPage[pageNum] {
			encodeStart := time.Now()
			crop := cropRegion(img, box, rotation.PageRotation, reqs[idx].BBox)
			if crop == nil {
				t.Errorf("region %d on page %d cropped to nil", idx, pageNum)
				continue
			}
			crop = downscaleToMax(crop, regionMaxSide)
			if _, ok := encodeRegion(crop, reqs[idx].JPEG); !ok {
				t.Errorf("region %d on page %d failed to encode", idx, pageNum)
			}
			encodeDur := time.Since(encodeStart)
			encodeTimes = append(encodeTimes, encodeDur)
			regionTotals = append(regionTotals, renderDur+encodeDur)
		}
		rendered.Cleanup()
	}
	t.Logf("page render median %v (n=%d); crop+encode median %v (n=%d); per-region render+encode median %v (n=%d)",
		medianDuration(renderTimes), len(renderTimes),
		medianDuration(encodeTimes), len(encodeTimes),
		medianDuration(regionTotals), len(regionTotals))

	// Full cover page 1 as JPEG, median of three runs.
	coverReq := RegionRequest{Page: 1, BBox: idm.Rect{X0: 0, Y0: 0, X1: 531, Y1: 666}, JPEG: true}
	var coverTimes []time.Duration
	var cover *idm.Image
	for i := 0; i < 3; i++ {
		coverStart := time.Now()
		res, err := e.RenderRegions(context.Background(), src, size, "", []RegionRequest{coverReq})
		coverTimes = append(coverTimes, time.Since(coverStart))
		if err != nil {
			t.Fatalf("cover RenderRegions: %v", err)
		}
		cover = res[0]
	}
	if cover == nil {
		t.Fatal("cover image is nil")
	}
	t.Logf("cover page 1 JPEG: %dx%d %d KB, median %v (runs %v)",
		cover.PixelWidth, cover.PixelHeight, len(cover.Data)/1024, medianDuration(coverTimes), coverTimes)
}

func medianDuration(ds []time.Duration) time.Duration {
	if len(ds) == 0 {
		return 0
	}
	sorted := append([]time.Duration(nil), ds...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	return sorted[len(sorted)/2]
}

// TestRenderRegionsHonoursRequestDPI checks that 288 DPI yields about twice
// the pixels of 144 DPI for the same region, that DPI 0 means 144, and that
// mixed DPIs on one page all render correctly in one call.
func TestRenderRegionsHonoursRequestDPI(t *testing.T) {
	pdf := testpdf.Build(1,
		testpdf.WithMediaBox(func(int) string { return "[0 0 200 200]" }),
		testpdf.WithPaths(1, filledRect(40, 40, 140, 140, regionRed)),
	)
	bbox := idm.Rect{X0: 40, Y0: 40, X1: 140, Y1: 140}
	reqs := []RegionRequest{
		{Page: 1, BBox: bbox, DPI: 0},
		{Page: 1, BBox: bbox, DPI: 144},
		{Page: 1, BBox: bbox, DPI: 288},
		{Page: 1, BBox: bbox, DPI: 144, JPEG: true},
		{Page: 1, BBox: bbox, DPI: 288, JPEG: true},
	}
	images := renderRegionImages(t, newRegionExtractor(t), pdf, reqs...)

	for i, img := range images {
		if img == nil {
			t.Fatalf("images[%d] is nil for %+v", i, reqs[i])
		}
		decoded := decodeRegion(t, img)
		b := decoded.Bounds()
		if b.Dx() != img.PixelWidth || b.Dy() != img.PixelHeight {
			t.Errorf("images[%d] decoded %dx%d != reported %dx%d", i, b.Dx(), b.Dy(), img.PixelWidth, img.PixelHeight)
		}
		if !nearRGB(decoded.At(b.Dx()/2, b.Dy()/2), [3]uint8{255, 0, 0}, 20) {
			t.Errorf("images[%d] centre = %v, want red", i, decoded.At(b.Dx()/2, b.Dy()/2))
		}
	}

	base := images[1]
	if absInt(base.PixelWidth-200) > 1 || absInt(base.PixelHeight-200) > 1 {
		t.Fatalf("144 DPI size = %dx%d, want 200x200 (±1)", base.PixelWidth, base.PixelHeight)
	}
	for _, i := range []int{0, 3} {
		if images[i].PixelWidth != base.PixelWidth || images[i].PixelHeight != base.PixelHeight {
			t.Errorf("images[%d] size = %dx%d, want same as 144 DPI (%dx%d)",
				i, images[i].PixelWidth, images[i].PixelHeight, base.PixelWidth, base.PixelHeight)
		}
	}
	for _, i := range []int{2, 4} {
		high := images[i]
		if absInt(high.PixelWidth-2*base.PixelWidth) > 2 || absInt(high.PixelHeight-2*base.PixelHeight) > 2 {
			t.Errorf("images[%d] 288 DPI size = %dx%d, want about 2x 144 DPI (%dx%d)",
				i, high.PixelWidth, high.PixelHeight, 2*base.PixelWidth, 2*base.PixelHeight)
		}
	}
}

// TestRenderRegionsDPICapScales checks that the long-side cap grows
// proportionally at higher DPI instead of staying fixed at 1600.
func TestRenderRegionsDPICapScales(t *testing.T) {
	pdf := testpdf.Build(1,
		testpdf.WithMediaBox(func(int) string { return "[0 0 900 600]" }),
		testpdf.WithPaths(1, filledRect(0, 0, 900, 600, regionRed)),
	)
	full := idm.Rect{X0: 0, Y0: 0, X1: 900, Y1: 600}
	images := renderRegionImages(t, newRegionExtractor(t), pdf,
		RegionRequest{Page: 1, BBox: full, DPI: 288},
	)
	img := images[0]
	if img == nil {
		t.Fatal("288 DPI region image is nil")
	}
	if img.PixelWidth != 3200 {
		t.Errorf("288 DPI capped width = %d, want 3200", img.PixelWidth)
	}
	if absInt(img.PixelHeight-2133) > 1 {
		t.Errorf("288 DPI capped height = %d, want 2133 (±1)", img.PixelHeight)
	}
}

// openRegionPage opens pdf and returns its first page, registering cleanup.
func openRegionPage(t *testing.T, e *PDFium, pdf []byte) requests.Page {
	t.Helper()
	doc, err := e.instance.OpenDocument(&requests.OpenDocument{
		FileReader:     bytes.NewReader(pdf),
		FileReaderSize: int64(len(pdf)),
	})
	if err != nil {
		t.Fatalf("OpenDocument: %v", err)
	}
	t.Cleanup(func() {
		_, _ = e.instance.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: doc.Document})
	})
	return requests.Page{ByIndex: &requests.PageByIndex{Document: doc.Document, Index: 0}}
}

func pageOversizedForPDF(t *testing.T, e *PDFium, pdf []byte) bool {
	t.Helper()
	page := openRegionPage(t, e, pdf)
	return e.pageOversized(page, e.pageBox(page))
}

// renderRegionDirect renders one page region through PDFium without going
// through RenderRegions, for ground truth comparisons.
func renderRegionDirect(t *testing.T, e *PDFium, pdf []byte, dpi int, bbox idm.Rect) *image.RGBA {
	t.Helper()
	page := openRegionPage(t, e, pdf)
	rotation, err := e.instance.FPDFPage_GetRotation(&requests.FPDFPage_GetRotation{Page: page})
	if err != nil {
		t.Fatalf("FPDFPage_GetRotation: %v", err)
	}
	box := e.pageBox(page)
	rendered, err := e.instance.RenderPageInDPI(&requests.RenderPageInDPI{Page: page, DPI: dpi})
	if err != nil {
		t.Fatalf("RenderPageInDPI(%d): %v", dpi, err)
	}
	defer rendered.Cleanup()
	img, ok := rendered.Result.RenderedImage.(*image.RGBA)
	if !ok || img == nil {
		t.Fatal("render is not RGBA")
	}
	crop := cropRegionAtDPI(img, box, rotation.PageRotation, bbox, dpi)
	if crop == nil {
		t.Fatalf("crop at %d DPI is nil", dpi)
	}
	return crop
}

// TestPageOversizedThreshold checks the 4x page-size detection threshold just
// below and above it on all four sides, with a non-zero-origin page box and a
// rotated page, plus an oversized form XObject.
func TestPageOversizedThreshold(t *testing.T) {
	const media = "[0 0 200 200]"
	sides := []struct {
		name string
		path testpdf.Path
		want bool
	}{
		{"left below", filledRect(-790, 50, -780, 150, regionRed), false},
		{"left above", filledRect(-810, 50, -800, 150, regionRed), true},
		{"right below", filledRect(980, 50, 990, 150, regionRed), false},
		{"right above", filledRect(1000, 50, 1010, 150, regionRed), true},
		{"bottom below", filledRect(50, -790, 150, -780, regionRed), false},
		{"bottom above", filledRect(50, -810, 150, -800, regionRed), true},
		{"top below", filledRect(50, 980, 150, 990, regionRed), false},
		{"top above", filledRect(50, 1000, 150, 1010, regionRed), true},
	}
	for _, tt := range sides {
		t.Run(tt.name, func(t *testing.T) {
			pdf := testpdf.Build(1,
				testpdf.WithMediaBox(func(int) string { return media }),
				testpdf.WithPaths(1, tt.path),
			)
			if got := pageOversizedForPDF(t, newRegionExtractor(t), pdf); got != tt.want {
				t.Errorf("pageOversized = %v, want %v", got, tt.want)
			}
		})
	}

	t.Run("non-zero origin below", func(t *testing.T) {
		// Box is 100..300 square; right 1050 is 750 beyond the box, below the
		// 800 threshold, but would exceed it if the origin were assumed 0.
		pdf := testpdf.Build(1,
			testpdf.WithMediaBox(func(int) string { return "[100 100 300 300]" }),
			testpdf.WithPaths(1, filledRect(1040, 150, 1050, 250, regionRed)),
		)
		if pageOversizedForPDF(t, newRegionExtractor(t), pdf) {
			t.Error("pageOversized = true for object 750 beyond box")
		}
	})
	t.Run("non-zero origin above", func(t *testing.T) {
		pdf := testpdf.Build(1,
			testpdf.WithMediaBox(func(int) string { return "[100 100 300 300]" }),
			testpdf.WithPaths(1, filledRect(1100, 150, 1110, 250, regionRed)),
		)
		if !pageOversizedForPDF(t, newRegionExtractor(t), pdf) {
			t.Error("pageOversized = false for object 810 beyond box")
		}
	})

	t.Run("rotated below", func(t *testing.T) {
		// Unrotated 200x300 page rotated 90: height limit is 4*300 = 1200.
		// Top 1200 is 900 beyond the box and must not trip the 800 width limit
		// that the rotated 300x200 dimensions would give.
		pdf := testpdf.Build(1,
			testpdf.WithMediaBox(func(int) string { return "[0 0 200 300]" }),
			testpdf.WithRotate(1, 90),
			testpdf.WithPaths(1, filledRect(50, 1190, 150, 1200, regionRed)),
		)
		if pageOversizedForPDF(t, newRegionExtractor(t), pdf) {
			t.Error("pageOversized = true using rotated dimensions")
		}
	})
	t.Run("rotated above", func(t *testing.T) {
		pdf := testpdf.Build(1,
			testpdf.WithMediaBox(func(int) string { return "[0 0 200 300]" }),
			testpdf.WithRotate(1, 90),
			testpdf.WithPaths(1, filledRect(-810, 50, -800, 150, regionRed)),
		)
		if !pageOversizedForPDF(t, newRegionExtractor(t), pdf) {
			t.Error("pageOversized = false for object 810 beyond rotated page width")
		}
	})

	t.Run("oversized form path", func(t *testing.T) {
		pdf := testpdf.Build(1,
			testpdf.WithMediaBox(func(int) string { return media }),
			oversizedFormPath(),
		)
		if !pageOversizedForPDF(t, newRegionExtractor(t), pdf) {
			t.Error("pageOversized = false for oversized form XObject path")
		}
	})
}

// oversizedFormPath draws an invisible white path inside a form XObject whose
// placement matrix makes it extend 900pt past the page's left and bottom.
func oversizedFormPath() testpdf.Option {
	return testpdf.WithFormPaths(1, [6]float64{500, 0, 0, 500, -900, -900},
		filledRect(0, 0, 1, 1, [3]float64{1, 1, 1}))
}

// TestRenderRegionsOversizedFormPathKeepsPixelSize checks that a page made
// oversized by a form XObject path produces the same pixel dimensions as the
// same page without the form.
func TestRenderRegionsOversizedFormPathKeepsPixelSize(t *testing.T) {
	base := []testpdf.Option{
		testpdf.WithMediaBox(func(int) string { return "[0 0 200 200]" }),
		testpdf.WithPaths(1,
			filledRect(40, 40, 90, 70, regionRed),
			filledRect(140, 140, 190, 190, regionBlue),
		),
	}
	ordinary := testpdf.Build(1, base...)
	oversized := testpdf.Build(1, append(base, oversizedFormPath())...)
	e := newRegionExtractor(t)
	if pageOversizedForPDF(t, e, ordinary) {
		t.Fatal("ordinary fixture unexpectedly oversized")
	}
	if !pageOversizedForPDF(t, e, oversized) {
		t.Fatal("oversized fixture not detected")
	}

	bbox := idm.Rect{X0: 20, Y0: 20, X1: 180, Y1: 180}
	for _, dpi := range []int{144, 288} {
		req := RegionRequest{Page: 1, BBox: bbox, DPI: dpi}
		ord := renderRegionImages(t, e, ordinary, req)[0]
		over := renderRegionImages(t, e, oversized, req)[0]
		if ord == nil || over == nil {
			t.Fatalf("%d DPI: nil image (ordinary %v, oversized %v)", dpi, ord, over)
		}
		if ord.PixelWidth != over.PixelWidth || ord.PixelHeight != over.PixelHeight {
			t.Errorf("%d DPI: oversized size = %dx%d, ordinary = %dx%d",
				dpi, over.PixelWidth, over.PixelHeight, ord.PixelWidth, ord.PixelHeight)
		}
	}
}

// darkExtent measures the left, top, right and bottom of a dark shape on white
// from the centre and spread of its coverage: the edges of the even bar with
// the same centre and spread. Antialiasing does not bias it, a shift moves both
// sides and a stretch moves them apart.
func darkExtent(img image.Image) (left, top, right, bottom float64, ok bool) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	cols := make([]float64, w)
	rows := make([]float64, h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, bl, _ := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			luma := 0.299*float64(r>>8) + 0.587*float64(g>>8) + 0.114*float64(bl>>8)
			d := 255 - luma
			if d < 0 {
				d = 0
			}
			cols[x] += d
			rows[y] += d
		}
	}
	edges := func(profile []float64) (float64, float64, bool) {
		var total, first, second float64
		for i, v := range profile {
			x := float64(i) + 0.5
			total += v
			first += x * v
			second += x * x * v
		}
		if total <= 0 {
			return 0, 0, false
		}
		center := first / total
		half := math.Sqrt(3 * math.Max(0, second/total-center*center))
		return center - half, center + half, true
	}
	l, r, okX := edges(cols)
	t, bt, okY := edges(rows)
	if !okX || !okY {
		return 0, 0, 0, 0, false
	}
	return l, t, r, bt, true
}

// TestRenderRegionsOversizedEdgesMatchDirect288 compares many small boxes on
// a non-zero-origin page at 288 DPI, for every rotation, against the same page
// without the oversized form path (which renders directly at 288 DPI). Edges
// measured by coverage may move by at most half an output pixel; the pixels must
// still differ from the direct render, proving the 120 DPI cap was applied.
func TestRenderRegionsOversizedEdgesMatchDirect288(t *testing.T) {
	const mediaBox = "[100 100 460 460]"
	// One dark shape at a fractional position, with 12 small crop boxes
	// whose fractional margins vary the requested-DPI pixel origins.
	tx := 60.02
	x0, x1 := 100+tx*3/5, 100+(tx+42)*3/5
	// Not square and off the diagonal, so mixed-up axes cannot go unnoticed.
	y0, y1 := x0+90.37, x0+90.37+11.29
	// Slanted sides: PDFium snaps upright rectangles to whole pixels of the
	// bitmap it draws, which would hide or fake a shift.
	paths := []testpdf.Path{{
		Ops: []testpdf.PathOp{
			{Op: "m", Args: []float64{x0, y0 + 3}},
			{Op: "l", Args: []float64{x1 - 5, y0}},
			{Op: "l", Args: []float64{x1, y1 - 2}},
			{Op: "l", Args: []float64{x0 + 4, y1}},
			{Op: "h"},
		},
		Fill: true,
	}}
	boxes := make([]idm.Rect, 0, 12)
	for i := 0; i < 12; i++ {
		fi := float64(i)
		boxes = append(boxes, idm.Rect{
			X0: x0 - (2.1 + fi*0.07),
			Y0: y0 - (2.3 + fi*0.09),
			X1: x1 + (2.6 + fi*0.05),
			Y1: y1 + (2.8 + fi*0.04),
		})
	}
	reqs := make([]RegionRequest, len(boxes))
	for i, bbox := range boxes {
		reqs[i] = RegionRequest{Page: 1, BBox: bbox, DPI: 288}
	}
	oversizedForm := testpdf.WithFormPaths(1, [6]float64{2000, 0, 0, 2000, -5000, -5000},
		filledRect(0, 0, 1, 1, [3]float64{1, 1, 1}))
	e := newRegionExtractor(t)
	var globalMax, globalSum float64
	var globalN int
	for _, deg := range []int{0, 90, 180, 270} {
		t.Run("rotate "+strconv.Itoa(deg), func(t *testing.T) {
			base := []testpdf.Option{
				testpdf.WithMediaBox(func(int) string { return mediaBox }),
				testpdf.WithRotate(1, deg),
				testpdf.WithPaths(1, paths...),
			}
			ordinary := testpdf.Build(1, base...)
			oversized := testpdf.Build(1, append(base, oversizedForm)...)
			refImages := renderRegionImages(t, e, ordinary, reqs...)
			gotImages := renderRegionImages(t, e, oversized, reqs...)
			var maxShift, sumShift float64
			var count int
			differing := 0
			for i := range reqs {
				ref, got := refImages[i], gotImages[i]
				if ref == nil || got == nil {
					t.Fatalf("box %d: nil image (ordinary %v, oversized %v)", i, ref, got)
				}
				if ref.PixelWidth != got.PixelWidth || ref.PixelHeight != got.PixelHeight {
					t.Fatalf("box %d: size ordinary %dx%d, oversized %dx%d (%+v)",
						i, ref.PixelWidth, ref.PixelHeight, got.PixelWidth, got.PixelHeight, reqs[i].BBox)
				}
				if !bytes.Equal(ref.Data, got.Data) {
					differing++
				}
				rl, rt, rr, rb, rok := darkExtent(decodeRegion(t, ref))
				gl, gt, gr, gb, gok := darkExtent(decodeRegion(t, got))
				if !rok || !gok {
					t.Fatalf("box %d: cannot measure the shape", i)
				}
				for _, d := range []float64{gl - rl, gt - rt, gr - rr, gb - rb} {
					if math.Abs(d) > maxShift {
						maxShift = math.Abs(d)
					}
					if math.Abs(d) > 0.5 {
						t.Errorf("box %d %+v: edge moved by %.2f px (ordinary %.2f/%.2f/%.2f/%.2f, oversized %.2f/%.2f/%.2f/%.2f)",
							i, reqs[i].BBox, d, rl, rt, rr, rb, gl, gt, gr, gb)
					}
					sumShift += math.Abs(d)
					count++
				}
			}
			t.Logf("rotate %d: largest edge shift %.3f px, mean %.3f px (%d edges), %d/%d images differ",
				deg, maxShift, sumShift/float64(count), count, differing, len(reqs))
			if differing == 0 {
				t.Error("oversized output is byte-identical to the direct 288 DPI render; cap was not applied")
			}
			if maxShift > globalMax {
				globalMax = maxShift
			}
			globalSum += sumShift
			globalN += count
		})
	}
	t.Logf("all rotations: largest edge shift %.3f px, mean %.3f px (%d edges)",
		globalMax, globalSum/float64(globalN), globalN)
}

// TestRenderRegionsOversizedOffPageSliver checks a box barely past the right
// crop edge still yields the one-pixel-wide image the requested DPI gives,
// instead of failing because the lower-DPI crop would be empty.
func TestRenderRegionsOversizedOffPageSliver(t *testing.T) {
	pdf := testpdf.Build(1,
		testpdf.WithMediaBox(func(int) string { return "[0 0 400 450]" }),
		testpdf.WithCropBox(func(int) string { return "[120 70 330 380]" }),
		testpdf.WithPaths(1, filledRect(120, 70, 330, 380, [3]float64{0, 0, 0})),
		testpdf.WithFormPaths(1, [6]float64{2000, 0, 0, 2000, -5000, -5000},
			filledRect(0, 0, 1, 1, [3]float64{1, 1, 1})),
	)
	req := RegionRequest{
		Page: 1,
		BBox: idm.Rect{X0: 330.001, Y0: 163, X1: 340.001, Y1: 287},
		DPI:  200,
	}
	img := renderRegionImages(t, newRegionExtractor(t), pdf, req)[0]
	if img == nil {
		t.Fatal("off-page sliver image is nil")
	}
	if img.PixelWidth != 1 || img.PixelHeight != 345 {
		t.Errorf("sliver size = %dx%d, want 1x345", img.PixelWidth, img.PixelHeight)
	}
	if c := decodeRegion(t, img).At(0, 170); !nearRGB(c, [3]uint8{0, 0, 0}, 20) {
		t.Errorf("sliver pixel = %v, want the black page edge", c)
	}
}

// TestRenderRegionsOversizedBordersMatchLargerBox cuts the same area with a
// small and a taller box on one pixel grid. The shared pixels must be equal up
// to the border of the small one, so scaling has to read past the box edge, and
// further when the side cap shrinks the image.
func TestRenderRegionsOversizedBordersMatchLargerBox(t *testing.T) {
	for _, tc := range []struct {
		name          string
		width         float64
		wantW, offset int // offset: rows of the taller image above the small one
	}{
		{"enlarged", 480, 960, 120},
		{"shrunk by the cap", 4800, 1600, 20},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stripes []testpdf.Path
			for y := 50.0; y < 350; y += 7.3 {
				stripes = append(stripes, testpdf.Path{
					Ops: []testpdf.PathOp{
						{Op: "m", Args: []float64{0, y}},
						{Op: "l", Args: []float64{tc.width, y + 20}},
						{Op: "l", Args: []float64{tc.width, y + 23}},
						{Op: "l", Args: []float64{0, y + 3}},
						{Op: "h"},
					},
					Fill: true,
				})
			}
			pdf := testpdf.Build(1,
				testpdf.WithMediaBox(func(int) string { return "[0 0 " + strconv.FormatFloat(tc.width, 'f', 0, 64) + " 400]" }),
				testpdf.WithPaths(1, stripes...),
				testpdf.WithFormPaths(1, [6]float64{60000, 0, 0, 60000, -70000, -70000},
					filledRect(0, 0, 1, 1, [3]float64{1, 1, 1})),
			)
			images := renderRegionImages(t, newRegionExtractor(t), pdf,
				RegionRequest{Page: 1, BBox: idm.Rect{X0: 0, Y0: 140, X1: tc.width, Y1: 260}, DPI: 144},
				RegionRequest{Page: 1, BBox: idm.Rect{X0: 0, Y0: 80, X1: tc.width, Y1: 320}, DPI: 144},
			)
			if images[0] == nil || images[1] == nil {
				t.Fatal("region image is nil")
			}
			small, tall := decodeRegion(t, images[0]), decodeRegion(t, images[1])
			w, h := small.Bounds().Dx(), small.Bounds().Dy()
			if w != tc.wantW || tall.Bounds().Dx() != w || tall.Bounds().Dy() != h+2*tc.offset {
				t.Fatalf("sizes = %v and %v", small.Bounds(), tall.Bounds())
			}
			worst, row := 0, 0
			for y := 0; y < h; y++ {
				for x := 0; x < w; x++ {
					a, _, _, _ := small.At(x, y).RGBA()
					b, _, _, _ := tall.At(x, y+tc.offset).RGBA()
					d := int(a>>8) - int(b>>8)
					if d < 0 {
						d = -d
					}
					if d > worst {
						worst, row = d, y
					}
				}
			}
			if worst > 1 {
				t.Errorf("row %d of %d differs by %d levels from the taller box", row, h, worst)
			}
		})
	}
}

// TestRenderRegionsOversizedMixedDPIContent requests 144 and 288 DPI on one
// oversized page and checks both sizes and marker colours land in the right
// corners.
func TestRenderRegionsOversizedMixedDPIContent(t *testing.T) {
	pdf := testpdf.Build(1,
		testpdf.WithMediaBox(func(int) string { return "[0 0 200 200]" }),
		testpdf.WithPaths(1,
			filledRect(20, 20, 60, 60, regionRed),
			filledRect(140, 140, 180, 180, regionBlue),
		),
		oversizedFormPath(),
	)
	bbox := idm.Rect{X0: 0, Y0: 0, X1: 200, Y1: 200}
	reqs := []RegionRequest{
		{Page: 1, BBox: bbox, DPI: 144},
		{Page: 1, BBox: bbox, DPI: 288},
	}
	images := renderRegionImages(t, newRegionExtractor(t), pdf, reqs...)
	for i, want := range []struct {
		w, h int
	}{{400, 400}, {800, 800}} {
		img := images[i]
		if img == nil {
			t.Fatalf("images[%d] is nil", i)
		}
		if img.PixelWidth != want.w || img.PixelHeight != want.h {
			t.Errorf("images[%d] size = %dx%d, want %dx%d", i, img.PixelWidth, img.PixelHeight, want.w, want.h)
		}
		decoded := decodeRegion(t, img)
		// User y 140..180 is displayed y 20..60 (top); user y 20..60 is
		// displayed y 140..180 (bottom). x stays.
		scale := float64(want.w) / 200
		check := func(x, y float64, wantCol [3]uint8) {
			px, py := int(x*scale), int(y*scale)
			if !nearRGB(decoded.At(px, py), wantCol, 25) {
				t.Errorf("images[%d] at (%d,%d) = %v, want %v", i, px, py, decoded.At(px, py), wantCol)
			}
		}
		// Blue at user x 140..180, y 140..180 -> displayed y 20..60.
		check(160, 40, [3]uint8{0, 0, 255})
		// Red at user x 20..60, y 20..60 -> displayed y 140..180.
		check(40, 160, [3]uint8{255, 0, 0})
		// Empty centre stays white.
		check(100, 100, [3]uint8{255, 255, 255})
	}
}

// TestRenderRegionsOrdinaryPageBytesUnchanged checks an ordinary page renders
// and encodes byte-for-byte like a direct PDFium crop at the requested DPI.
func TestRenderRegionsOrdinaryPageBytesUnchanged(t *testing.T) {
	pdf := testpdf.Build(1,
		testpdf.WithMediaBox(func(int) string { return "[0 0 200 200]" }),
		testpdf.WithPaths(1,
			filledRect(40, 40, 90, 70, regionRed),
			filledRect(140, 140, 190, 190, regionBlue),
		),
	)
	bbox := idm.Rect{X0: 20, Y0: 20, X1: 180, Y1: 180}
	e := newRegionExtractor(t)
	for _, dpi := range []int{144, 288} {
		for _, jpeg := range []bool{false, true} {
			req := RegionRequest{Page: 1, BBox: bbox, DPI: dpi, JPEG: jpeg}
			got := renderRegionImages(t, e, pdf, req)[0]
			if got == nil {
				t.Fatalf("%d DPI jpeg=%v: nil image", dpi, jpeg)
			}
			crop := renderRegionDirect(t, e, pdf, dpi, bbox)
			crop = downscaleToMax(crop, maxSideForDPI(dpi))
			want, ok := encodeRegion(crop, jpeg)
			if !ok {
				t.Fatal("encodeRegion failed")
			}
			if !bytes.Equal(got.Data, want.Data) {
				t.Errorf("%d DPI jpeg=%v: image bytes differ from direct render (%d vs %d bytes)",
					dpi, jpeg, len(got.Data), len(want.Data))
			}
		}
	}
}

// TestRenderRegionsOversizedCapMatchesRequestedSize checks the long-side cap
// still yields the exact dimensions a requested high DPI would, even though
// the oversized page is only rendered at 120 DPI.
func TestRenderRegionsOversizedCapMatchesRequestedSize(t *testing.T) {
	pdf := testpdf.Build(1,
		testpdf.WithMediaBox(func(int) string { return "[0 0 900 600]" }),
		testpdf.WithPaths(1,
			filledRect(0, 0, 450, 600, regionRed),
			filledRect(450, 0, 900, 600, regionBlue),
		),
		testpdf.WithFormPaths(1, [6]float64{3000, 0, 0, 3000, -5000, -5000},
			filledRect(0, 0, 1, 1, [3]float64{1, 1, 1})),
	)
	bbox := idm.Rect{X0: 0, Y0: 0, X1: 900, Y1: 600}
	images := renderRegionImages(t, newRegionExtractor(t), pdf,
		RegionRequest{Page: 1, BBox: bbox, DPI: 144},
	)
	img := images[0]
	if img == nil {
		t.Fatal("144 DPI region image is nil")
	}
	if img.PixelWidth != 1600 || img.PixelHeight != 1067 {
		t.Errorf("144 DPI capped size = %dx%d, want 1600x1067", img.PixelWidth, img.PixelHeight)
	}
	decoded := decodeRegion(t, img)
	if b := decoded.Bounds(); b.Dx() != 1600 || b.Dy() != 1067 {
		t.Errorf("decoded capped size = %dx%d, want 1600x1067", b.Dx(), b.Dy())
	}
	if !nearRGB(decoded.At(400, 533), [3]uint8{255, 0, 0}, 20) {
		t.Errorf("capped left half = %v, want red", decoded.At(400, 533))
	}
	if !nearRGB(decoded.At(1200, 533), [3]uint8{0, 0, 255}, 20) {
		t.Errorf("capped right half = %v, want blue", decoded.At(1200, 533))
	}
}

// TestRenderRegionsOversizedLowDPIUnchanged checks that requests at or below
// 120 DPI on an oversized page are rendered directly at that DPI, matching a
// direct PDFium crop byte for byte.
func TestRenderRegionsOversizedLowDPIUnchanged(t *testing.T) {
	pdf := testpdf.Build(1,
		testpdf.WithMediaBox(func(int) string { return "[0 0 200 200]" }),
		testpdf.WithPaths(1,
			filledRect(40, 40, 90, 70, regionRed),
			filledRect(140, 140, 190, 190, regionBlue),
		),
		oversizedFormPath(),
	)
	bbox := idm.Rect{X0: 20, Y0: 20, X1: 180, Y1: 180}
	e := newRegionExtractor(t)
	for _, dpi := range []int{72, 120} {
		got := renderRegionImages(t, e, pdf, RegionRequest{Page: 1, BBox: bbox, DPI: dpi})[0]
		if got == nil {
			t.Fatalf("%d DPI: nil image", dpi)
		}
		crop := renderRegionDirect(t, e, pdf, dpi, bbox)
		crop = downscaleToMax(crop, maxSideForDPI(dpi))
		want, ok := encodeRegion(crop, false)
		if !ok {
			t.Fatal("encodeRegion failed")
		}
		if !bytes.Equal(got.Data, want.Data) {
			t.Errorf("%d DPI: image bytes differ from direct render", dpi)
		}
	}
}

// renderFullPageRegion returns the PDFium full-page render at regionDPI with
// transparency composited on white, so tests can use it as ground truth.
func renderFullPageRegion(t *testing.T, e *PDFium, src io.ReaderAt, size int64, pageIndex int) *image.RGBA {
	t.Helper()
	doc, err := e.instance.OpenDocument(&requests.OpenDocument{
		FileReader:     io.NewSectionReader(src, 0, size),
		FileReaderSize: size,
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
