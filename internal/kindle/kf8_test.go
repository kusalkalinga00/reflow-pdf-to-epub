package kindle

import (
	"encoding/binary"
	"math"
	"os"
	"testing"
)

func readSmallFixture(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/small.azw3")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	return data
}

func TestDecodeSmallFixture(t *testing.T) {
	data := readSmallFixture(t)
	book, err := decodeKF8(data)
	if err != nil {
		t.Fatalf("decodeKF8: %v", err)
	}
	if book.skeletonCount != 1 {
		t.Errorf("skeletonCount = %d, want 1", book.skeletonCount)
	}
	if len(book.outline) != 1 || normalizeLabel(book.outline[0].Label) != "Opening" {
		t.Errorf("outline = %+v, want one Opening entry", book.outline)
	}
	if book.outline[0].Depth != 0 {
		t.Errorf("outline depth = %d, want 0", book.outline[0].Depth)
	}

	side, err := parseEPUB(bookBytes(t, simpleBook()))
	if err != nil {
		t.Fatalf("parseEPUB: %v", err)
	}
	text, images := scanText([]byte(book.html))
	if text != side.text || images != side.images {
		t.Errorf("flow text/images = %d/%d, want %d/%d", len(text), images, len(side.text), side.images)
	}
	if want := "OpeningAlpha&omega."; text != want {
		t.Errorf("flow text = %q, want %q", text, want)
	}
}

func TestDecodeKF8RejectsMalformedFiles(t *testing.T) {
	valid := readSmallFixture(t)
	rec0 := int(binary.BigEndian.Uint32(valid[78:82]))
	put16 := func(b []byte, off int, v uint16) []byte {
		binary.BigEndian.PutUint16(b[off:off+2], v)
		return b
	}
	put32 := func(b []byte, off int, v uint32) []byte {
		binary.BigEndian.PutUint32(b[off:off+4], v)
		return b
	}
	cases := []struct {
		name   string
		mutate func([]byte) []byte
	}{
		{name: "empty", mutate: func([]byte) []byte { return nil }},
		{name: "short header", mutate: func(b []byte) []byte { return b[:40] }},
		{name: "record table truncated", mutate: func(b []byte) []byte { return b[:80] }},
		{name: "unsupported compression three", mutate: func(b []byte) []byte { return put16(b, rec0+0, 3) }},
		{name: "compression zero", mutate: func(b []byte) []byte { return put16(b, rec0+0, 0) }},
		{name: "text record count exceeds file", mutate: func(b []byte) []byte { return put16(b, rec0+8, 0xffff) }},
		{name: "encoding not utf8", mutate: func(b []byte) []byte { return put32(b, rec0+28, 1234) }},
		{name: "unsupported extra flags", mutate: func(b []byte) []byte { return put32(b, rec0+240, 0x10003) }},
		{name: "text length impossible", mutate: func(b []byte) []byte { return put32(b, rec0+4, math.MaxUint32) }},
		{name: "fdst index outside file", mutate: func(b []byte) []byte { return put32(b, rec0+192, 0xffff) }},
		{name: "fragment index outside file", mutate: func(b []byte) []byte { return put32(b, rec0+248, 0xffff) }},
		{name: "skeleton index outside file", mutate: func(b []byte) []byte { return put32(b, rec0+252, 0xffff) }},
		{name: "contents index outside file", mutate: func(b []byte) []byte { return put32(b, rec0+244, 0xffff) }},
		{name: "palm record count huge", mutate: func(b []byte) []byte { return put16(b, 76, 0xffff) }},
		{name: "record offset outside file", mutate: func(b []byte) []byte { return put32(b, 78, uint32(len(b)+1)) }},
		{name: "record offsets out of order", mutate: func(b []byte) []byte { return put32(b, 78+2*8, 50) }},
		{name: "truncated half", mutate: func(b []byte) []byte { return b[:len(b)/2] }},
		{name: "truncated inside first record", mutate: func(b []byte) []byte { return b[:300] }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mutated := make([]byte, len(valid))
			copy(mutated, valid)
			mutated = tc.mutate(mutated)
			if _, err := decodeKF8(mutated); err == nil {
				t.Fatal("malformed file decoded without error")
			}
		})
	}
}
