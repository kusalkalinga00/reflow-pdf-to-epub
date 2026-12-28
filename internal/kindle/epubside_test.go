package kindle

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/beevik/etree"
)

func TestPalmStampBoundsAndMissingModified(t *testing.T) {
	const offset = 2082844800
	valid := &epubSide{modified: fixtureModified, hasMod: true}
	want := uint32(fixtureModified.Unix() + offset)
	if got := palmStamp(valid); got != want {
		t.Errorf("palmStamp(valid) = %d, want %d", got, want)
	}
	if got := palmStamp(&epubSide{}); got != 0 {
		t.Errorf("palmStamp(missing) = %d, want 0", got)
	}
	if got := palmStamp(nil); got != 0 {
		t.Errorf("palmStamp(nil) = %d, want 0", got)
	}
	before := &epubSide{modified: time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC), hasMod: true}
	if got := palmStamp(before); got != 0 {
		t.Errorf("palmStamp(before Palm epoch) = %d, want 0", got)
	}
	after := &epubSide{modified: time.Date(2200, 1, 1, 0, 0, 0, 0, time.UTC), hasMod: true}
	if got := palmStamp(after); got != 0 {
		t.Errorf("palmStamp(outside uint32) = %d, want 0", got)
	}
	maxTime := time.Unix(int64(math.MaxUint32)-offset, 0).UTC()
	if got := palmStamp(&epubSide{modified: maxTime, hasMod: true}); got != math.MaxUint32 {
		t.Errorf("palmStamp(max uint32) = %d, want %d", got, math.MaxUint32)
	}
	overMax := time.Unix(int64(math.MaxUint32)-offset+1, 0).UTC()
	if got := palmStamp(&epubSide{modified: overMax, hasMod: true}); got != 0 {
		t.Errorf("palmStamp(above uint32) = %d, want 0", got)
	}
}

func TestParseModified(t *testing.T) {
	cases := []struct {
		name string
		xml  string
		ok   bool
	}{
		{
			name: "valid",
			xml:  `<package><metadata><meta property="dcterms:modified">2024-05-06T07:08:09Z</meta></metadata></package>`,
			ok:   true,
		},
		{
			name: "missing",
			xml:  `<package><metadata><meta property="schema:accessMode">textual</meta></metadata></package>`,
			ok:   false,
		},
		{
			name: "invalid",
			xml:  `<package><metadata><meta property="dcterms:modified">not-a-date</meta></metadata></package>`,
			ok:   false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			doc := etree.NewDocument()
			if err := doc.ReadFromBytes([]byte(tc.xml)); err != nil {
				t.Fatal(err)
			}
			got, ok := parseModified(doc.Root())
			if ok != tc.ok {
				t.Fatalf("parseModified ok = %v, want %v", ok, tc.ok)
			}
			if tc.ok && !got.Equal(fixtureModified) {
				t.Errorf("parseModified time = %v, want %v", got, fixtureModified)
			}
		})
	}
}

func rewriteEPUBEntry(t *testing.T, data []byte, name string, edit func([]byte) []byte) []byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	seen := false
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		if f.Name == name {
			seen = true
			content = edit(content)
		}
		hdr := f.FileHeader
		w, err := zw.CreateHeader(&hdr)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if !seen {
		t.Fatalf("archive has no entry %s", name)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestBuildUsesZeroWhenModifiedIsMissingInvalidOrOutOfRange(t *testing.T) {
	b := requireKindling(t)
	original := bookBytes(t, simpleBook())
	validDate := []byte("2024-05-06T07:08:09Z")
	if !bytes.Contains(original, validDate) {
		t.Skip("fixture OPF does not contain the expected date string")
	}
	opfName := "OEBPS/package.opf"

	cases := []struct {
		name string
		edit func([]byte) []byte
	}{
		{
			name: "missing",
			edit: func(data []byte) []byte {
				old := []byte(`<meta property="dcterms:modified">2024-05-06T07:08:09Z</meta>`)
				if !bytes.Contains(data, old) {
					return data
				}
				return bytes.Replace(data, old, nil, 1)
			},
		},
		{
			name: "invalid",
			edit: func(data []byte) []byte {
				return bytes.Replace(data, validDate, []byte("not-a-date"), 1)
			},
		},
		{
			name: "before Palm epoch",
			edit: func(data []byte) []byte {
				return bytes.Replace(data, validDate, []byte("1900-01-01T00:00:00Z"), 1)
			},
		},
		{
			name: "outside uint32",
			edit: func(data []byte) []byte {
				return bytes.Replace(data, validDate, []byte("2200-01-01T00:00:00Z"), 1)
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := rewriteEPUBEntry(t, original, opfName, tc.edit)
			if bytes.Equal(data, original) {
				t.Fatal("test edit did not change the package document")
			}
			out, err := b.Build(context.Background(), data)
			if err != nil {
				t.Fatalf("Build: %v", err)
			}
			if got := binary.BigEndian.Uint32(out[36:40]); got != 0 {
				t.Errorf("created stamp = %d, want 0", got)
			}
			if got := binary.BigEndian.Uint32(out[40:44]); got != 0 {
				t.Errorf("modified stamp = %d, want 0", got)
			}
		})
	}
}

func TestParseEPUBUsesOnlyTheCoverPageForExclusion(t *testing.T) {
	withCover := bookBytes(t, richBook(t))
	side, err := parseEPUB(withCover)
	if err != nil {
		t.Fatalf("parseEPUB: %v", err)
	}
	// Two chapters plus the cover itemref in the spine; only the cover is
	// excluded.
	if side.spineCount != 2 {
		t.Errorf("spineCount = %d, want 2", side.spineCount)
	}
	if side.images != 1 {
		t.Errorf("images = %d, want 1", side.images)
	}

	withoutCover := bookBytes(t, simpleBook())
	plain, err := parseEPUB(withoutCover)
	if err != nil {
		t.Fatalf("parseEPUB(simple): %v", err)
	}
	if plain.spineCount != 1 {
		t.Errorf("simple spineCount = %d, want 1 (first spine document must not be skipped)", plain.spineCount)
	}
	if strings.Contains(plain.text, "Quill") {
		t.Error("simple parse returned rich fixture text")
	}
}
