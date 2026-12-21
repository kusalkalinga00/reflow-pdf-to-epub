package extract

import (
	"math"

	"github.com/klippa-app/go-pdfium/requests"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

// pageBox returns the page's unrotated user-space box: CropBox ∩ MediaBox, or
// MediaBox when the page declares no CropBox.
//
// FPDFPage_GetCropBox fails when the entry is absent, which is the common case,
// so the media box is the whole page then. Both boxes can have a non-zero
// origin ([100 100 695 942] is a 595x842 page starting at 100,100), and text
// and graphics stay in those raw user coordinates; the box keeps that space
// rather than normalising it to zero. Rotation is deliberately not applied:
// callers that render a page map the unrotated box themselves.
func (e *PDFium) pageBox(page requests.Page) idm.Rect {
	mediaResp, err := e.instance.FPDFPage_GetMediaBox(&requests.FPDFPage_GetMediaBox{Page: page})
	if err != nil {
		return idm.Rect{}
	}
	media := idm.Rect{
		X0: float64(mediaResp.Left), Y0: float64(mediaResp.Bottom),
		X1: float64(mediaResp.Right), Y1: float64(mediaResp.Top),
	}
	if !media.Valid() || media.Area() <= 0 {
		return media
	}

	cropResp, err := e.instance.FPDFPage_GetCropBox(&requests.FPDFPage_GetCropBox{Page: page})
	if err != nil {
		return media
	}
	crop := idm.Rect{
		X0: float64(cropResp.Left), Y0: float64(cropResp.Bottom),
		X1: float64(cropResp.Right), Y1: float64(cropResp.Top),
	}
	if !crop.Valid() || crop.Area() <= 0 {
		return media
	}
	return intersectBoxes(media, crop)
}

// intersectBoxes returns the shared area of two rects. A degenerate result
// falls back to the media box: a malformed crop box must not erase the page.
func intersectBoxes(media, crop idm.Rect) idm.Rect {
	overlap := idm.Rect{
		X0: math.Max(media.X0, crop.X0),
		Y0: math.Max(media.Y0, crop.Y0),
		X1: math.Min(media.X1, crop.X1),
		Y1: math.Min(media.Y1, crop.Y1),
	}
	if !overlap.Valid() || overlap.Area() <= 0 {
		return media
	}
	return overlap
}
