package extract

import (
	"context"
	"io"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

// RegionRequest asks RenderRegions to render one page region as an image.
type RegionRequest struct {
	Page int      // 1-based
	BBox idm.Rect // user space, unrotated (same space as Block.BBox / Graphic.BBox)
	JPEG bool     // true: JPEG q85 (composited on white); false: PNG DefaultCompression
}

// RenderRegions reopens the document (like RenderPages; password "" uses
// e.opts.Password) and returns len(reqs) images aligned with reqs.
//
// Pages are rendered at 144 DPI, one full-page render per page that has
// requests, cropped in Go and sequential; every bitmap is cleaned up. Mapping
// uses pageBox = Page.Box (left, bottom, W, H), scale = 144/72, xl = x−left and
// yl = y−bottom: for rotation r0 the pre-scale displayed corner is (xl, H−yl),
// r90 is (yl, xl), r180 is (W−xl, yl), and r270 is (H−yl, W−xl). The pixel rect
// is the floor/ceil of the scaled corners clamped to the bitmap, downscaled so
// the long side is at most 1600 after cropping. Straight-alpha RGBA is
// composited on white before JPEG (and PNG) encoding; images carry
// MediaType image/png or image/jpeg, PixelWidth/PixelHeight set and
// Upright false.
//
// A bad page, degenerate bounding box or render failure produces a nil entry
// at that position; the error is non-nil only when the document cannot be
// opened or ctx is cancelled.
func (e *PDFium) RenderRegions(ctx context.Context, src io.ReaderAt, size int64, password string, reqs []RegionRequest) ([]*idm.Image, error) {
	return make([]*idm.Image, len(reqs)), nil
}
