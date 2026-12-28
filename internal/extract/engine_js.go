//go:build js && wasm

package extract

import (
	"errors"
	"io"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/webassembly"
)

func startPool(Options) (pdfium.Pool, error) {
	return webassembly.Init(webassembly.Config{})
}

// openRequest reads the source into one buffer and opens it from memory.
// PDFium's custom-file-access callback expects to write directly into a
// write-through view of its linear memory, which a copying JavaScript bridge
// cannot provide; passing the whole document as memory avoids the callback.
func openRequest(src io.ReaderAt, size int64, password string) (*requests.OpenDocument, error) {
	data := make([]byte, size)
	n, err := src.ReadAt(data, 0)
	if err != nil && !(errors.Is(err, io.EOF) && int64(n) == size) {
		return nil, err
	}
	open := &requests.OpenDocument{File: &data}
	if password != "" {
		open.Password = &password
	}
	return open, nil
}

// engineHealthy reports whether PDFium trapped. A trap can be swallowed by
// extraction loops that skip a failed call, so callers check at the end of a
// pass and fail the whole conversion instead of returning a partial book.
func engineHealthy() error {
	if webassembly.Poisoned() {
		return webassembly.ErrTrapped
	}
	return nil
}
