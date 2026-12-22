package worker

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/convert"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/ingest"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/render"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/score"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/validate"
)

func frameBytes(typ byte, payload []byte) []byte {
	out := make([]byte, 9+len(payload))
	out[0] = typ
	binary.BigEndian.PutUint64(out[1:9], uint64(len(payload)))
	copy(out[9:], payload)
	return out
}

func TestReadFrameAcceptsAllTypes(t *testing.T) {
	payloads := map[byte][]byte{
		frameProgress: []byte(`{"stage":"reading","done":1,"total":2}`),
		frameResult:   []byte(`{"pages":1}`),
		frameEPUB:     []byte("PK\x03\x04book"),
		frameError:    []byte(`{"kind":"other","message":"nope"}`),
	}
	var stream []byte
	for typ, payload := range payloads {
		stream = append(stream, frameBytes(typ, payload)...)
	}
	r := bytes.NewReader(stream)
	for i := 0; i < len(payloads); i++ {
		typ, payload, err := readFrame(r)
		if err != nil {
			t.Fatalf("readFrame %d: %v", i, err)
		}
		if want := payloads[typ]; !bytes.Equal(payload, want) {
			t.Errorf("frame type %d payload = %q, want %q", typ, payload, want)
		}
	}
	if _, _, err := readFrame(r); err != io.EOF {
		t.Errorf("after stream: err = %v, want io.EOF", err)
	}
}

func TestReadFrameRejectsMalformedFrames(t *testing.T) {
	tests := []struct {
		name string
		data []byte
		want string
	}{
		{"truncated header", []byte{frameProgress, 0, 0, 0}, "truncated frame header"},
		{"truncated payload", frameBytes(frameProgress, []byte("abcd"))[:11], "truncated frame payload"},
		{"unknown type", frameBytes(99, nil), "unknown frame type"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := readFrame(bytes.NewReader(tc.data))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestReadFrameRejectsOverCapBeforeReadingPayload(t *testing.T) {
	caps := map[byte]uint64{
		frameProgress: maxProgressBytes,
		frameResult:   maxResultBytes,
		frameError:    maxErrorBytes,
		frameEPUB:     maxEPUBBytes,
	}
	for typ, limit := range caps {
		t.Run(fmt.Sprintf("type-%d", typ), func(t *testing.T) {
			var head [9]byte
			head[0] = typ
			binary.BigEndian.PutUint64(head[1:], limit+1)
			r := &failAfterHeaderReader{data: head[:]}
			_, _, err := readFrame(r)
			if err == nil || !strings.Contains(err.Error(), "exceeds cap") {
				t.Fatalf("err = %v, want cap error", err)
			}
			if r.extraRead {
				t.Error("readFrame read payload bytes despite over-cap length")
			}
		})
	}
}

type failAfterHeaderReader struct {
	data      []byte
	off       int
	extraRead bool
}

func (r *failAfterHeaderReader) Read(p []byte) (int, error) {
	if r.off >= len(r.data) {
		r.extraRead = true
		return 0, errors.New("read past header")
	}
	n := copy(p, r.data[r.off:])
	r.off += n
	return n, nil
}

func TestReadRequestRoundTrip(t *testing.T) {
	req := request{Version: 1, Name: "book.pdf", Password: "secret", Size: 42, OCR: true, Validate: false}
	wire, err := encodeRequest(req)
	if err != nil {
		t.Fatalf("encodeRequest: %v", err)
	}
	got, err := readRequest(bytes.NewReader(wire))
	if err != nil {
		t.Fatalf("readRequest: %v", err)
	}
	if got != req {
		t.Errorf("request = %+v, want %+v", got, req)
	}
}

func TestReadRequestRejectsBadHeaders(t *testing.T) {
	good := `{"version":1,"name":"a.pdf","password":"","size":1,"ocr":false,"validate":false}`
	withLength := func(n uint32, body string) []byte {
		b := make([]byte, 4+len(body))
		binary.BigEndian.PutUint32(b[:4], n)
		copy(b[4:], body)
		return b
	}
	tests := []struct {
		name string
		data []byte
		want string
	}{
		{"truncated length", []byte{0, 0}, "header length"},
		{"zero length", withLength(0, ""), "outside"},
		{"too long length", withLength(maxHeaderBytes+1, ""), "outside"},
		{"truncated header", withLength(100, "{}"), "header"},
		{"invalid JSON", withLength(uint32(len("not json")), "not json"), "header"},
		{"unknown field", withLength(uint32(len(`{"version":1,"extra":true}`)), `{"version":1,"extra":true}`), "unknown field"},
		{"wrong version", withLength(uint32(len(`{"version":2,"size":1}`)), `{"version":2,"size":1}`), "version"},
		{"trailing JSON", withLength(uint32(len(strings.Replace(good, "}", "} {}", 1))), strings.Replace(good, "}", "} {}", 1)), "trailing"},
		{"negative size", withLength(uint32(len(`{"version":1,"size":-1}`)), `{"version":1,"size":-1}`), "negative"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := readRequest(bytes.NewReader(tc.data))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestErrorWirePreservesSentinelMessageAndExplain(t *testing.T) {
	cases := []struct {
		err      error
		sentinel error
	}{
		{fmt.Errorf("%w: it is encrypted", ingest.ErrEncrypted), ingest.ErrEncrypted},
		{fmt.Errorf("%w: 200 bytes is over the limit", ingest.ErrTooLarge), ingest.ErrTooLarge},
		{fmt.Errorf("%w: 1001 pages", ingest.ErrTooManyPages), ingest.ErrTooManyPages},
		{fmt.Errorf("%w: missing %%PDF-", ingest.ErrInvalid), ingest.ErrInvalid},
		{render.ErrNoText, render.ErrNoText},
		{fmt.Errorf("%w: epubcheck: 1 fatal", convert.ErrInvalidOutput), convert.ErrInvalidOutput},
		{context.Canceled, context.Canceled},
		{context.DeadlineExceeded, context.DeadlineExceeded},
	}
	allSentinels := []error{
		ingest.ErrEncrypted, ingest.ErrTooLarge, ingest.ErrTooManyPages, ingest.ErrInvalid,
		render.ErrNoText, convert.ErrInvalidOutput, context.Canceled, context.DeadlineExceeded,
	}

	for _, tc := range cases {
		kind := kindFor(tc.err)
		if kind == kindOther {
			t.Errorf("kindFor(%v) = other", tc.err)
		}
		got := errorFromWire(errorWire{Kind: kind, Message: tc.err.Error()})
		if got.Error() != tc.err.Error() {
			t.Errorf("Error() = %q, want %q", got.Error(), tc.err.Error())
		}
		if !errors.Is(got, tc.sentinel) {
			t.Errorf("errors.Is(%v, %v) = false", got, tc.sentinel)
		}
		for _, other := range allSentinels {
			if other != tc.sentinel && errors.Is(got, other) {
				t.Errorf("errors.Is(%v, %v) = true, want only %v", got, other, tc.sentinel)
			}
		}
		if convert.Explain(got) != convert.Explain(tc.err) {
			t.Errorf("Explain(%v) = %q, want %q", got, convert.Explain(got), convert.Explain(tc.err))
		}
	}
}

func TestErrorWireUnknownKindIsOther(t *testing.T) {
	got := errorFromWire(errorWire{Kind: "future-kind", Message: "some words"})
	if got.Error() != "some words" {
		t.Errorf("Error() = %q", got.Error())
	}
	for _, sentinel := range []error{
		ingest.ErrEncrypted, ingest.ErrTooLarge, ingest.ErrTooManyPages, ingest.ErrInvalid,
		render.ErrNoText, convert.ErrInvalidOutput, context.Canceled, context.DeadlineExceeded,
	} {
		if errors.Is(got, sentinel) {
			t.Errorf("unknown kind matched %v", sentinel)
		}
	}
	if kind := kindFor(errors.New("plain")); kind != kindOther {
		t.Errorf("kindFor(plain) = %q, want other", kind)
	}
}

func TestResultWireCoversEveryResultField(t *testing.T) {
	resultType := reflect.TypeOf(convert.Result{})
	wireType := reflect.TypeOf(resultWire{})

	wireFields := make(map[string]reflect.Type, wireType.NumField())
	for i := 0; i < wireType.NumField(); i++ {
		f := wireType.Field(i)
		wireFields[f.Name] = f.Type
	}
	for i := 0; i < resultType.NumField(); i++ {
		f := resultType.Field(i)
		if f.Name == "EPUB" {
			continue
		}
		wireField, ok := wireFields[f.Name]
		if !ok {
			t.Errorf("convert.Result field %q is missing from resultWire", f.Name)
			continue
		}
		if f.Name == "Duration" {
			if wireField.Kind() != reflect.Int64 {
				t.Errorf("resultWire.Duration kind = %v, want int64 nanoseconds", wireField.Kind())
			}
			continue
		}
		if wireField != f.Type {
			t.Errorf("resultWire.%s type = %v, want %v", f.Name, wireField, f.Type)
		}
	}
	if _, ok := wireFields["EPUB"]; ok {
		t.Error("resultWire must not carry EPUB; it has its own frame")
	}
}

func TestResultWireJSONRoundTrip(t *testing.T) {
	orig := convert.Result{
		Pages:    3,
		Blocks:   7,
		Chapters: []string{"One", "Two"},
		Text:     "reading text",
		Quality: score.Report{
			Score:   88,
			Tier:    score.TierStructured,
			Summary: "good",
			Issues:  []score.Issue{{Severity: score.SeverityWarn, Code: "X", Message: "m"}},
		},
		Validation: &validate.Report{Fatal: 0, Errors: 0, Warnings: 2, Messages: []validate.Message{{Severity: "WARNING", ID: "x", Message: "m"}}},
		Duration:   123456789 * time.Nanosecond,
	}
	payload, err := json.Marshal(toWire(orig))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var raw map[string]any
	if err := json.Unmarshal(payload, &raw); err != nil {
		t.Fatalf("unmarshal map: %v", err)
	}
	for _, key := range []string{"pages", "blocks", "chapters", "text", "quality", "validation", "duration", "epub"} {
		_, present := raw[key]
		if key == "epub" {
			if present {
				t.Error("result JSON has an epub field")
			}
			continue
		}
		if !present {
			t.Errorf("result JSON is missing %q", key)
		}
	}

	var decoded resultWire
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	got := fromWire(decoded)
	got.EPUB = orig.EPUB
	if !reflect.DeepEqual(got, orig) {
		t.Errorf("round trip = %+v, want %+v", got, orig)
	}

	nilValidation := convert.Result{Quality: score.Report{}}
	payload, err = json.Marshal(toWire(nilValidation))
	if err != nil {
		t.Fatalf("marshal nil validation: %v", err)
	}
	raw = nil
	if err := json.Unmarshal(payload, &raw); err != nil {
		t.Fatalf("unmarshal nil validation: %v", err)
	}
	if raw["validation"] != nil {
		t.Errorf("validation = %v, want null", raw["validation"])
	}
}

func TestErrorPayloadFitsCap(t *testing.T) {
	payload := errorPayload(kindOther, strings.Repeat("x", maxErrorBytes+100))
	if len(payload) > maxErrorBytes {
		t.Fatalf("error payload = %d bytes, cap is %d", len(payload), maxErrorBytes)
	}
	var ew errorWire
	if err := json.Unmarshal(payload, &ew); err != nil {
		t.Fatalf("truncated error payload is not JSON: %v", err)
	}
	if !strings.HasSuffix(ew.Message, "...") || ew.Kind != kindOther {
		t.Errorf("error frame = %+v, want kind other with truncated message", ew)
	}
}
