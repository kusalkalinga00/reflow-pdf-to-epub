//go:build !js || !wasm

package extract

import (
	"io"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/single_threaded"
)

func startPool(Options) (pdfium.Pool, error) {
	return single_threaded.Init(single_threaded.Config{}), nil
}

func openRequest(src io.ReaderAt, size int64, password string) (*requests.OpenDocument, error) {
	open := &requests.OpenDocument{
		FileReader:     io.NewSectionReader(src, 0, size),
		FileReaderSize: size,
	}
	if password != "" {
		open.Password = &password
	}
	return open, nil
}

// engineHealthy is always true for the native PDFium library: a failed call is
// an ordinary error, never a sign that the engine has stopped.
func engineHealthy() error { return nil }
