# Third-party software

Reflow itself is Apache-2.0. It is built on other people's work, and the
container image and the browser site redistribute some of it as binaries or
WebAssembly. This file lists what travels where, and under which licence.

## Linked into the binary

| Component | Version | Licence | Notes |
|---|---|---|---|
| [PDFium](https://pdfium.googlesource.com/pdfium/) | pinned by `scripts/pdfium.sh` | BSD-3-Clause | The rendering engine. Distributed as `libpdfium.so` / `libpdfium.dylib` beside the binary; the image copies the full licence set from the PDFium SDK to `/usr/share/doc/reflow/pdfium/`. The browser site ships it as `dist/site/pdfium.wasm` with the same licence set under `dist/site/licenses/pdfium/`. |
| [pdfium-binaries](https://github.com/bblanchon/pdfium-binaries) | pinned by `scripts/pdfium.sh` | MIT | The prebuilt PDFium builds. |
| [go-pdfium](https://github.com/klippa-app/go-pdfium) | v1.21.4 | MIT | CGO bindings, and the browser bindings and PDFium WebAssembly module; `scripts/site.sh` patches a temporary copy from `browser/pdfium/`. The site copies its licence to `dist/site/licenses/go-pdfium/LICENSE`. |
| [pdfcpu](https://github.com/pdfcpu/pdfcpu) | v0.16.4 | Apache-2.0 | Encryption detection and document information; also linked into `dist/site/app.wasm`. |
| [etree](https://github.com/beevik/etree), [golang.org/x/text](https://pkg.go.dev/golang.org/x/text), [golang.org/x/image](https://pkg.go.dev/golang.org/x/image) | see `go.mod` | BSD-3-Clause | XML, Unicode and image handling; also linked into `dist/site/app.wasm`. |

## Shipped in the browser site

`make site` writes the static site to `dist/site`, including `app.wasm`, `pdfium.wasm` and
`wasm_exec.js`. Besides the PDFium WebAssembly module, go-pdfium and the Go modules already listed
above, it redistributes:

| Component | Version | Licence | Notes |
|---|---|---|---|
| Go runtime and `wasm_exec.js` | Go 1.27 | BSD-3-Clause | The Go runtime inside `dist/site/app.wasm` and the loader `dist/site/wasm_exec.js`; licence at `dist/site/licenses/go/LICENSE`. |

`dist/site/licenses/` also holds Reflow's `LICENSE`, `NOTICE` and `THIRD_PARTY.md`, go-pdfium's
`LICENSE`, PDFium's `LICENSE` with its `licenses/` directory, and the licence of every Go module
linked into `app.wasm` under `go-modules/`.

## Used at runtime, installed separately

| Component | Licence | Notes |
|---|---|---|
| [Tesseract OCR](https://github.com/tesseract-ocr/tesseract) | Apache-2.0 | Reads pages with no text layer. The image installs `tesseract-ocr` and `tesseract-ocr-eng` from Debian, whose licence files are in `/usr/share/doc/tesseract-ocr/`. |
| [EPUBCheck](https://github.com/w3c/epubcheck) | BSD-3-Clause | Validates every book before it is written. The image carries the jar and its licence in `/opt/epubcheck/`. |
| Java runtime | GPL-2.0 with the Classpath Exception | `default-jre-headless` from Debian, needed only to run EPUBCheck. |
| [kindling-cli](https://crates.io/crates/kindling-mobi/0.46.4) | MIT | Turns a finished EPUB into AZW3. Version 0.46.4, built from source in the image; the crate index and licence files are in `/usr/share/doc/reflow/kindling/`. |

Reflow runs kindling-cli as a separate process and links none of its code.
Its source comments say parts of its KF8 writer follow Calibre's (GPL-3.0).
It links these MPL-2.0 crates, whose source is on crates.io: lightningcss
1.0.0-alpha.71, lightningcss-derive 1.0.0-alpha.43, parcel_selectors 0.28.2,
selectors 0.36.1, cssparser 0.33.0 and 0.36.0, cssparser-macros 0.6.1,
cssparser-color 0.1.0, and dtoa-short 0.3.5. The image's
`/usr/share/doc/reflow/kindling/CRATES.tsv` indexes each crate, and the
Apache-2.0 and MPL-2.0 texts are copied beside it from Debian's shared
licences.

## Development and build tools

Go modules not linked into the binary or `app.wasm` are listed by `go.sum` with
their own licences; none of them are redistributed.

## Reporting a licensing problem

If you believe something is missing or wrong here, open an issue and it will
be fixed. Attribution matters more than convenience.
