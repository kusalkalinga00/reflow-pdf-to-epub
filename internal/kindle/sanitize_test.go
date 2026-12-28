package kindle

import (
	"archive/zip"
	"bytes"
	"io"
	"testing"
)

func TestSanitizeXHTMLQuotesTextAndEscapesCDATA(t *testing.T) {
	input := `<?xml version="1.0" encoding="utf-8"?><!DOCTYPE html><!-- "comment" 'comment' --><html xmlns:epub="x"><body><p title="attr" data-x='attr'>A "double" and 'single' &amp; &lt;img src="y"&gt;</p><p><![CDATA[raw <p style="x"> & "q" 'q']]></p></body></html>`
	want := `<?xml version="1.0" encoding="utf-8"?><!DOCTYPE html><!-- "comment" 'comment' --><html xmlns:epub="x"><body><p title="attr" data-x='attr'>A &#34;double&#34; and &#39;single&#39; &amp; &lt;img src=&#34;y&#34;&gt;</p><p>raw &lt;p style=&#34;x&#34;&gt; &amp; &#34;q&#34; &#39;q&#39;</p></body></html>`
	if got := string(sanitizeXHTML([]byte(input))); got != want {
		t.Errorf("sanitizeXHTML:\n got: %s\nwant: %s", got, want)
	}
}

func TestPrepareKindlingEPUBLeavesOtherEntriesByteIdentical(t *testing.T) {
	var src bytes.Buffer
	zw := zip.NewWriter(&src)
	entries := []struct {
		name string
		data []byte
	}{
		{"mimetype", []byte("application/epub+zip")},
		{"OEBPS/chapter.xhtml", []byte(`<html><body><p title="keep">A "quoted" line</p></body></html>`)},
		{"OEBPS/package.opf", []byte(`<package><metadata><dc:title>"Keep" 'this'</dc:title></metadata></package>`)},
		{"OEBPS/images/x.png", []byte{0x89, 0x50, 0x4e, 0x47, 0x00, 0xff}},
	}
	for _, e := range entries {
		w, err := zw.Create(e.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(e.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}

	got, err := prepareKindlingEPUB(src.Bytes())
	if err != nil {
		t.Fatalf("prepareKindlingEPUB: %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(got), int64(len(got)))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range entries {
		var found *zip.File
		for _, f := range zr.File {
			if f.Name == want.name {
				found = f
			}
		}
		if found == nil {
			t.Fatalf("entry %s missing", want.name)
		}
		rc, err := found.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		expect := want.data
		if want.name == "OEBPS/chapter.xhtml" {
			expect = sanitizeXHTML(expect)
		}
		if !bytes.Equal(content, expect) {
			t.Errorf("entry %s = %q, want %q", want.name, content, expect)
		}
	}
}
