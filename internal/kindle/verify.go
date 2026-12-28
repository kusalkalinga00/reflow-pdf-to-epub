package kindle

import (
	"fmt"
)

// verify compares the decoded Kindle book with the EPUB it was built from.
// Errors describe counts and positions only: labels and body text never leave
// this function, so callers can log a mismatch without quoting the book.
func verify(epub, azw3 []byte) error {
	book, err := decodeKF8(azw3)
	if err != nil {
		return fmt.Errorf("%w: kindle file cannot be decoded: %v", ErrMismatch, err)
	}
	side, err := parseEPUB(epub)
	if err != nil {
		return fmt.Errorf("%w: epub cannot be read: %v", ErrMismatch, err)
	}

	kindleText, kindleImages := scanText([]byte(book.html))
	if side.text != kindleText {
		pos := firstDiff(side.text, kindleText)
		return fmt.Errorf("%w: body text differs at byte %d (epub %d bytes, kindle %d bytes)",
			ErrMismatch, pos, len(side.text), len(kindleText))
	}

	if side.images != kindleImages {
		return fmt.Errorf("%w: image count differs (epub %d, kindle %d)",
			ErrMismatch, side.images, kindleImages)
	}

	if side.spineCount != book.skeletonCount {
		return fmt.Errorf("%w: skeleton count differs (epub %d documents, kindle %d skeletons)",
			ErrMismatch, side.spineCount, book.skeletonCount)
	}

	if len(side.outline) != len(book.outline) {
		return fmt.Errorf("%w: contents entry count differs (epub %d, kindle %d)",
			ErrMismatch, len(side.outline), len(book.outline))
	}
	for i := range side.outline {
		e := side.outline[i]
		k := book.outline[i]
		if e.Depth != k.Depth {
			return fmt.Errorf("%w: contents entry %d depth differs (epub %d, kindle %d)",
				ErrMismatch, i, e.Depth, k.Depth)
		}
		if normalizeLabel(e.Label) != normalizeLabel(k.Label) {
			return fmt.Errorf("%w: contents entry %d label differs", ErrMismatch, i)
		}
	}

	return nil
}

func firstDiff(a, b string) int {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	for i := 0; i < n; i++ {
		if a[i] != b[i] {
			return i
		}
	}
	return n
}
