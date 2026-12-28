package kindle

import (
	"fmt"
	"unicode/utf8"
)

// verify compares the decoded Kindle book with the EPUB it was built from.
// Errors describe counts and positions only: labels and body text never leave
// this function, so callers can log a mismatch without quoting the book.
func verify(side *epubSide, azw3 []byte) error {
	book, err := decodeKF8(azw3)
	if err != nil {
		return fmt.Errorf("%w: kindle file cannot be decoded: %v", ErrMismatch, err)
	}

	kindleText, kindleImages := scanDocument([]byte(book.html))
	if side.text != kindleText {
		pos := firstDiff(side.text, kindleText)
		return fmt.Errorf("%w: body text differs at byte %d (epub %d bytes, kindle %d bytes)",
			ErrMismatch, pos, len(side.text), len(kindleText))
	}

	if kindleImages.unrewritten != 0 {
		return fmt.Errorf("%w: %d of %d image tags have unrewritten sources (embedded %d)",
			ErrMismatch, kindleImages.unrewritten, kindleImages.total, kindleImages.embedded)
	}
	if side.images != kindleImages.embedded {
		return fmt.Errorf("%w: image count differs (epub %d, kindle %d)",
			ErrMismatch, side.images, kindleImages.embedded)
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
		if comparableLabel(e.Label) != comparableLabel(k.Label) {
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

// maxLabelBytes matches kindling's CNCX label limit. kindling truncates after
// collapsing whitespace, on a UTF-8 character boundary, so both sides of the
// comparison are cut the same way rather than refusing a long heading.
const maxLabelBytes = 500

func comparableLabel(label string) string {
	normalized := normalizeLabel(label)
	if len(normalized) > maxLabelBytes {
		cut := maxLabelBytes
		for cut > 0 && !utf8.RuneStart(normalized[cut]) {
			cut--
		}
		normalized = normalized[:cut]
	}
	return normalizeLabel(normalized)
}
