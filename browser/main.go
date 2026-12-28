//go:build js && wasm

// Command browser converts one PDF inside a web worker and reports the result
// to the page through the hooks installed by worker.js.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"syscall/js"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/convert"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/ingest"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/render"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/validate"

	"github.com/klippa-app/go-pdfium/webassembly"
)

const stoppedMessage = "The converter stopped unexpectedly."

func main() {
	hooks := js.Global().Get("__reflow")
	request := hooks.Get("request")
	if request.IsUndefined() || request.IsNull() {
		return
	}

	name := request.Get("name").String()
	password := request.Get("password").String()
	pdf := request.Get("pdf")
	data := make([]byte, pdf.Get("length").Int())
	js.CopyBytesToGo(data, pdf)
	hooks.Set("request", js.Null())

	progress := hooks.Get("progress")
	result, err := convert.Convert(context.Background(), bytes.NewReader(data), int64(len(data)),
		convert.Options{Validator: validate.Builtin{}}, convert.DocOptions{
			Name:     name,
			Password: password,
			Progress: func(p convert.Progress) {
				progress.Invoke(p.Stage, p.Done, p.Total)
			},
		})
	if err != nil || webassembly.Poisoned() {
		code, message := classify(err, password)
		hooks.Get("error").Invoke(code, message)
		return
	}

	u8 := js.Global().Get("Uint8Array").New(len(result.EPUB))
	js.CopyBytesToJS(u8, result.EPUB)
	quality, err := json.Marshal(result.Quality)
	if err != nil {
		hooks.Get("error").Invoke("internal", stoppedMessage)
		return
	}
	hooks.Get("done").Invoke(u8, result.Pages, len(result.Chapters), string(quality))
}

// classify maps a pipeline error to the page's message contract.
func classify(err error, password string) (code, message string) {
	if webassembly.Poisoned() {
		return "internal", stoppedMessage
	}
	switch {
	case errors.Is(err, ingest.ErrEncrypted):
		if password != "" {
			return "password", "That password did not open the PDF."
		}
		return "password", "This PDF is password-protected. Enter its password to continue."
	case errors.Is(err, webassembly.ErrTrapped), errors.Is(err, convert.ErrStopped):
		return "internal", stoppedMessage
	case errors.Is(err, ingest.ErrTooLarge):
		return "too-large", convert.Explain(err)
	case errors.Is(err, ingest.ErrTooManyPages):
		return "too-many-pages", convert.Explain(err)
	case errors.Is(err, render.ErrNoText):
		return "no-text", convert.Explain(err)
	case errors.Is(err, ingest.ErrInvalid):
		return "invalid", convert.Explain(err)
	case errors.Is(err, convert.ErrInvalidOutput):
		return "invalid-output", convert.Explain(err)
	default:
		return "internal", stoppedMessage
	}
}
