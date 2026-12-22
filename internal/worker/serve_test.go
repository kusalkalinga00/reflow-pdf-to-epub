package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/ingest"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/testpdf"
)

func requestInput(t *testing.T, req request, pdf []byte) []byte {
	t.Helper()
	header, err := encodeRequest(req)
	if err != nil {
		t.Fatalf("encodeRequest: %v", err)
	}
	return append(header, pdf...)
}

func readAllFrames(t *testing.T, r io.Reader) []struct {
	typ     byte
	payload []byte
} {
	t.Helper()
	var frames []struct {
		typ     byte
		payload []byte
	}
	for {
		typ, payload, err := readFrame(r)
		if err == io.EOF {
			return frames
		}
		if err != nil {
			t.Fatalf("readFrame: %v", err)
		}
		frames = append(frames, struct {
			typ     byte
			payload []byte
		}{typ, payload})
	}
}

func rawHeader(body string) []byte {
	b := make([]byte, 4+len(body))
	b[0] = byte(len(body) >> 24)
	b[1] = byte(len(body) >> 16)
	b[2] = byte(len(body) >> 8)
	b[3] = byte(len(body))
	copy(b[4:], body)
	return b
}

func TestServeRejectsBadHeaders(t *testing.T) {
	tests := []struct {
		name string
		in   []byte
	}{
		{"truncated length", []byte{0, 0}},
		{"zero length", []byte{0, 0, 0, 0}},
		{"too long", []byte{0, 1, 0, 1}},
		{"truncated JSON", rawHeader("{")},
		{"truncated header", []byte{0, 0, 0, 10, '{'}},
		{"invalid JSON", rawHeader("bad")},
		{"unknown field", rawHeader(`{"version":1,"x":1}`)},
		{"wrong version", rawHeader(`{"version":2}`)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			if err := Serve(context.Background(), bytes.NewReader(tc.in), &out, nil); err == nil {
				t.Fatal("Serve succeeded on a bad header")
			}
			frames := readAllFrames(t, &out)
			if len(frames) != 1 || frames[0].typ != frameError {
				t.Fatalf("frames = %+v, want one error frame", frames)
			}
			var ew errorWire
			if err := json.Unmarshal(frames[0].payload, &ew); err != nil {
				t.Fatalf("error frame is not JSON: %v", err)
			}
			if ew.Message == "" {
				t.Error("error frame message is empty")
			}
		})
	}
}

func TestServeFailsWhenRequestedToolCannotBeBuilt(t *testing.T) {
	pdf := testpdf.Build(1)
	tests := []struct {
		name string
		req  request
		env  func(t *testing.T)
		want string
	}{
		{
			name: "ocr",
			req:  request{Version: 1, Name: "x.pdf", Size: int64(len(pdf)), OCR: true},
			env: func(t *testing.T) {
				t.Setenv("PATH", t.TempDir())
			},
			want: "OCR",
		},
		{
			name: "validator",
			req:  request{Version: 1, Name: "x.pdf", Size: int64(len(pdf)), Validate: true},
			env: func(t *testing.T) {
				t.Setenv("EPUBCHECK_JAR", filepath.Join(t.TempDir(), "missing.jar"))
			},
			want: "epubcheck",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.env(t)
			var out bytes.Buffer
			err := Serve(context.Background(), bytes.NewReader(requestInput(t, tc.req, pdf)), &out, nil)
			if err == nil {
				t.Fatal("Serve succeeded without the requested tool")
			}
			if !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(tc.want)) {
				t.Errorf("error = %v, want it to mention %q", err, tc.want)
			}
			frames := readAllFrames(t, &out)
			if len(frames) != 1 || frames[0].typ != frameError {
				t.Fatalf("frames = %+v, want one error frame", frames)
			}
			var ew errorWire
			if err := json.Unmarshal(frames[0].payload, &ew); err != nil {
				t.Fatalf("error frame is not JSON: %v", err)
			}
			if ew.Kind != kindOther {
				t.Errorf("error kind = %q, want other", ew.Kind)
			}
			if !strings.Contains(strings.ToLower(ew.Message), strings.ToLower(tc.want)) {
				t.Errorf("error frame = %q, want it to mention %q", ew.Message, tc.want)
			}
		})
	}
}

func TestServeClassifiesAConversionError(t *testing.T) {
	pdf := []byte("this is not a pdf")
	req := request{Version: 1, Name: "bad.pdf", Size: int64(len(pdf))}

	inR, inW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer inR.Close()
	outR, outW, err := os.Pipe()
	if err != nil {
		inW.Close()
		t.Fatal(err)
	}
	defer outR.Close()

	if _, err := inW.Write(requestInput(t, req, pdf)); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() {
		err := Serve(context.Background(), inR, outW, io.Discard)
		outW.Close()
		done <- err
	}()

	var frames int
	for {
		typ, payload, err := readFrame(outR)
		if err != nil {
			t.Fatalf("readFrame: %v", err)
		}
		frames++
		if typ == frameError {
			var ew errorWire
			if err := json.Unmarshal(payload, &ew); err != nil {
				t.Fatalf("error frame is not JSON: %v", err)
			}
			if ew.Kind != kindInvalid {
				t.Errorf("kind = %q, want invalid", ew.Kind)
			}
			if ew.Message == "" {
				t.Error("message is empty")
			}
			break
		}
		if frames > 100 {
			t.Fatal("too many frames before error")
		}
	}
	inW.Close()
	select {
	case err := <-done:
		if !errors.Is(err, ingest.ErrInvalid) {
			t.Errorf("Serve error = %v, want ingest.ErrInvalid", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Serve did not return after writing the error frame")
	}
}

func TestServeStreamsProgressResultAndEPUB(t *testing.T) {
	pdf := testpdf.Build(1)
	req := request{Version: 1, Name: "book.pdf", Size: int64(len(pdf))}

	inR, inW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer inR.Close()
	outR, outW, err := os.Pipe()
	if err != nil {
		inW.Close()
		t.Fatal(err)
	}
	defer outR.Close()

	if _, err := inW.Write(requestInput(t, req, pdf)); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() {
		err := Serve(context.Background(), inR, outW, io.Discard)
		outW.Close()
		done <- err
	}()

	var progress []progressWire
	var result resultWire
	var epub []byte
	sawResult, sawEPUB := false, false
	for {
		typ, payload, err := readFrame(outR)
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("readFrame: %v", err)
		}
		switch typ {
		case frameProgress:
			if sawResult {
				t.Fatal("progress after result")
			}
			var p progressWire
			if err := json.Unmarshal(payload, &p); err != nil {
				t.Fatalf("progress JSON: %v", err)
			}
			progress = append(progress, p)
		case frameResult:
			if sawResult {
				t.Fatal("duplicate result frame")
			}
			if err := json.Unmarshal(payload, &result); err != nil {
				t.Fatalf("result JSON: %v", err)
			}
			sawResult = true
		case frameEPUB:
			if !sawResult || sawEPUB {
				t.Fatal("EPUB frame out of order")
			}
			epub = payload
			sawEPUB = true
		default:
			t.Fatalf("unexpected frame type %d", typ)
		}
	}
	inW.Close()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Serve: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not return")
	}

	if len(progress) == 0 {
		t.Error("no progress frames")
	}
	if !sawResult || !sawEPUB {
		t.Fatalf("sawResult=%v sawEPUB=%v", sawResult, sawEPUB)
	}
	if result.Pages != 1 {
		t.Errorf("pages = %d, want 1", result.Pages)
	}
	if !bytes.HasPrefix(epub, []byte("PK")) {
		t.Errorf("EPUB does not start with PK: %q", epub[:min(4, len(epub))])
	}
}

func TestServeChecksFrameCapsBeforeWritingResult(t *testing.T) {
	tests := []struct {
		name string
		set  func()
		undo func()
		want string
	}{
		{
			name: "result cap",
			set:  func() { serveResultLimit = 1 },
			undo: func() { serveResultLimit = maxResultBytes },
			want: "result frame",
		},
		{
			name: "EPUB cap",
			set:  func() { serveEPUBLimit = 16 },
			undo: func() { serveEPUBLimit = maxEPUBBytes },
			want: "EPUB frame",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.set()
			defer tc.undo()

			pdf := testpdf.Build(1)
			req := request{Version: 1, Name: "book.pdf", Size: int64(len(pdf))}

			inR, inW, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer inR.Close()
			outR, outW, err := os.Pipe()
			if err != nil {
				inW.Close()
				t.Fatal(err)
			}
			defer outR.Close()
			if _, err := inW.Write(requestInput(t, req, pdf)); err != nil {
				t.Fatal(err)
			}

			done := make(chan error, 1)
			go func() {
				err := Serve(context.Background(), inR, outW, io.Discard)
				outW.Close()
				done <- err
			}()

			sawResult, sawError := false, false
			for {
				typ, payload, err := readFrame(outR)
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Fatalf("readFrame: %v", err)
				}
				switch typ {
				case frameProgress:
				case frameResult:
					sawResult = true
				case frameEPUB:
					t.Fatal("EPUB frame was written despite an over-cap payload")
				case frameError:
					sawError = true
					if sawResult {
						t.Error("error frame arrived after the result frame")
					}
					var ew errorWire
					if err := json.Unmarshal(payload, &ew); err != nil {
						t.Fatalf("error frame is not JSON: %v", err)
					}
					if ew.Kind != kindOther {
						t.Errorf("kind = %q, want other", ew.Kind)
					}
					if !strings.Contains(ew.Message, tc.want) {
						t.Errorf("message = %q, want it to mention %q", ew.Message, tc.want)
					}
				}
			}
			inW.Close()
			if !sawError {
				t.Fatal("no error frame")
			}
			if sawResult {
				t.Error("result frame was written before checking the EPUB cap")
			}
			select {
			case err := <-done:
				if err == nil {
					t.Fatal("Serve succeeded with an over-cap payload")
				}
			case <-time.After(3 * time.Second):
				t.Fatal("Serve did not return")
			}
		})
	}
}
