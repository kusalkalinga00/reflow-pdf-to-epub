// Package worker runs one conversion per child process.
//
// go-pdfium v1.21.4 calls two link functions without its process-wide lock, so
// two live PDFium instances in one process corrupt each other and every later
// conversion fails. A worker process owns exactly one converter, answers one
// request, and exits; the parent sees only the frames described here.
package worker

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/convert"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/ingest"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/render"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/score"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/validate"
)

const (
	protocolVersion  = 1
	maxHeaderBytes   = 64 * 1024
	maxProgressBytes = 1 << 20
	maxResultBytes   = 64 << 20
	maxErrorBytes    = 1 << 20
	maxEPUBBytes     = 1 << 30
	// stderrTailBytes bounds how much child diagnostics the parent keeps.
	stderrTailBytes = 64 * 1024
	// stdinGrace is how long a child conversion may outlive its closed stdin.
	stdinGrace = 5 * time.Second
)

// Frame types on the child's stdout.
const (
	frameProgress byte = 1
	frameResult   byte = 2
	frameEPUB     byte = 3
	frameError    byte = 4
)

// Error kinds carried in an error frame. They map to the sentinels callers
// already test with errors.Is.
const (
	kindEncrypted     = "encrypted"
	kindTooLarge      = "too-large"
	kindTooManyPages  = "too-many-pages"
	kindInvalid       = "invalid"
	kindNoText        = "no-text"
	kindInvalidOutput = "invalid-output"
	kindCanceled      = "canceled"
	kindDeadline      = "deadline"
	kindOther         = "other"
)

// request is the JSON header the parent writes before the PDF bytes.
type request struct {
	Version  int    `json:"version"`
	Name     string `json:"name"`
	Password string `json:"password"`
	Size     int64  `json:"size"`
	OCR      bool   `json:"ocr"`
	Validate bool   `json:"validate"`
}

// progressWire is the JSON payload of a progress frame.
type progressWire struct {
	Stage string `json:"stage"`
	Done  int    `json:"done"`
	Total int    `json:"total"`
}

// resultWire is the JSON payload of a result frame: every Result field except
// the EPUB, which travels in its own frame to avoid a second copy.
type resultWire struct {
	Pages      int              `json:"pages"`
	Blocks     int              `json:"blocks"`
	Chapters   []string         `json:"chapters"`
	Text       string           `json:"text"`
	Quality    score.Report     `json:"quality"`
	Validation *validate.Report `json:"validation"`
	Duration   int64            `json:"duration"`
}

// errorWire is the JSON payload of an error frame.
type errorWire struct {
	Kind    string `json:"kind"`
	Message string `json:"message"`
}

func toWire(result convert.Result) resultWire {
	return resultWire{
		Pages:      result.Pages,
		Blocks:     result.Blocks,
		Chapters:   result.Chapters,
		Text:       result.Text,
		Quality:    result.Quality,
		Validation: result.Validation,
		Duration:   int64(result.Duration),
	}
}

func fromWire(w resultWire) convert.Result {
	return convert.Result{
		Pages:      w.Pages,
		Blocks:     w.Blocks,
		Chapters:   w.Chapters,
		Text:       w.Text,
		Quality:    w.Quality,
		Validation: w.Validation,
		Duration:   time.Duration(w.Duration),
	}
}

func capFor(typ byte) uint64 {
	switch typ {
	case frameProgress:
		return maxProgressBytes
	case frameResult:
		return maxResultBytes
	case frameError:
		return maxErrorBytes
	case frameEPUB:
		return maxEPUBBytes
	default:
		return 0
	}
}

// encodeRequest builds the length-prefixed JSON header.
func encodeRequest(req request) ([]byte, error) {
	payload, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	if len(payload) < 1 || len(payload) > maxHeaderBytes {
		return nil, fmt.Errorf("request header is %d bytes, limit is %d", len(payload), maxHeaderBytes)
	}
	out := make([]byte, 4+len(payload))
	binary.BigEndian.PutUint32(out[:4], uint32(len(payload)))
	copy(out[4:], payload)
	return out, nil
}

// readRequest reads and validates the length-prefixed JSON header.
func readRequest(in io.Reader) (request, error) {
	var lenBuf [4]byte
	if _, err := io.ReadFull(in, lenBuf[:]); err != nil {
		return request{}, fmt.Errorf("request header length: %w", err)
	}
	n := binary.BigEndian.Uint32(lenBuf[:])
	if n < 1 || n > maxHeaderBytes {
		return request{}, fmt.Errorf("request header length %d is outside 1..%d", n, maxHeaderBytes)
	}

	buf := make([]byte, n)
	if _, err := io.ReadFull(in, buf); err != nil {
		return request{}, fmt.Errorf("request header: %w", err)
	}

	dec := json.NewDecoder(bytes.NewReader(buf))
	dec.DisallowUnknownFields()
	var req request
	if err := dec.Decode(&req); err != nil {
		return request{}, fmt.Errorf("request header: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return request{}, errors.New("request header has trailing JSON")
		}
		return request{}, fmt.Errorf("request header: %w", err)
	}
	if req.Version != protocolVersion {
		return request{}, fmt.Errorf("unsupported worker protocol version %d", req.Version)
	}
	if req.Size < 0 {
		return request{}, fmt.Errorf("request PDF size %d is negative", req.Size)
	}
	return req, nil
}

// readFrame reads one frame header and its payload. It rejects unknown types
// and lengths over the type's cap before allocating anything.
func readFrame(r io.Reader) (byte, []byte, error) {
	var head [9]byte
	n, err := io.ReadFull(r, head[:])
	if err != nil {
		if err == io.EOF && n == 0 {
			return 0, nil, io.EOF
		}
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return 0, nil, errors.New("truncated frame header")
		}
		return 0, nil, err
	}

	typ := head[0]
	length := binary.BigEndian.Uint64(head[1:])
	if typ < frameProgress || typ > frameError {
		return 0, nil, fmt.Errorf("unknown frame type %d", typ)
	}
	limit := capFor(typ)
	if length > limit {
		return 0, nil, fmt.Errorf("frame type %d length %d exceeds cap %d", typ, length, limit)
	}

	payload := make([]byte, int(length))
	if _, err := io.ReadFull(r, payload); err != nil {
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return 0, nil, errors.New("truncated frame payload")
		}
		return 0, nil, err
	}
	return typ, payload, nil
}

// frameWriter writes framed payloads and flushes each one so the parent sees
// progress while the conversion runs.
type frameWriter struct {
	w *bufio.Writer
}

func newFrameWriter(out io.Writer) *frameWriter {
	return &frameWriter{w: bufio.NewWriterSize(out, 64*1024)}
}

func (fw *frameWriter) write(typ byte, payload []byte) error {
	limit := capFor(typ)
	if limit == 0 {
		return fmt.Errorf("unknown frame type %d", typ)
	}
	if uint64(len(payload)) > limit {
		return fmt.Errorf("frame type %d payload %d exceeds cap %d", typ, len(payload), limit)
	}

	var head [9]byte
	head[0] = typ
	binary.BigEndian.PutUint64(head[1:], uint64(len(payload)))
	if _, err := fw.w.Write(head[:]); err != nil {
		return err
	}
	if _, err := fw.w.Write(payload); err != nil {
		return err
	}
	return fw.w.Flush()
}

// errorPayload marshals an error frame, shrinking the message if the encoded
// frame would itself exceed the error cap.
func errorPayload(kind, message string) []byte {
	encode := func(msg string) []byte {
		payload, _ := json.Marshal(errorWire{Kind: kind, Message: msg})
		return payload
	}
	payload := encode(message)
	if len(payload) <= maxErrorBytes {
		return payload
	}

	runes := []rune(message)
	lo, hi := 0, len(runes)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if len(encode(string(runes[:mid])+"...")) <= maxErrorBytes {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return encode(string(runes[:lo]) + "...")
}

func writeErrorFrame(fw *frameWriter, err error) error {
	return fw.write(frameError, errorPayload(kindFor(err), err.Error()))
}

// kindFor maps an error to the wire kind using errors.Is.
func kindFor(err error) string {
	switch {
	case err == nil:
		return kindOther
	case errors.Is(err, context.Canceled):
		return kindCanceled
	case errors.Is(err, context.DeadlineExceeded):
		return kindDeadline
	case errors.Is(err, ingest.ErrEncrypted):
		return kindEncrypted
	case errors.Is(err, ingest.ErrTooLarge):
		return kindTooLarge
	case errors.Is(err, ingest.ErrTooManyPages):
		return kindTooManyPages
	case errors.Is(err, ingest.ErrInvalid):
		return kindInvalid
	case errors.Is(err, render.ErrNoText):
		return kindNoText
	case errors.Is(err, convert.ErrInvalidOutput):
		return kindInvalidOutput
	default:
		return kindOther
	}
}

// remoteError carries the child's message verbatim while matching the
// sentinel the caller knows.
type remoteError struct {
	message  string
	sentinel error
}

func (e *remoteError) Error() string { return e.message }
func (e *remoteError) Unwrap() error { return e.sentinel }

func errorFromWire(w errorWire) error {
	sentinel, ok := sentinelFor(w.Kind)
	if !ok {
		return &remoteError{message: w.Message}
	}
	return &remoteError{message: w.Message, sentinel: sentinel}
}

func sentinelFor(kind string) (error, bool) {
	switch kind {
	case kindEncrypted:
		return ingest.ErrEncrypted, true
	case kindTooLarge:
		return ingest.ErrTooLarge, true
	case kindTooManyPages:
		return ingest.ErrTooManyPages, true
	case kindInvalid:
		return ingest.ErrInvalid, true
	case kindNoText:
		return render.ErrNoText, true
	case kindInvalidOutput:
		return convert.ErrInvalidOutput, true
	case kindCanceled:
		return context.Canceled, true
	case kindDeadline:
		return context.DeadlineExceeded, true
	case kindOther:
		return nil, true
	default:
		return nil, false
	}
}
