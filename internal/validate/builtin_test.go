package validate_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"hash/crc32"
	"io"
	"strings"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/epub"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/validate"
)

const (
	ruleArchive             = "RFL-001"
	ruleMimetype            = "RFL-002"
	ruleMimetypeEncoding    = "RFL-003"
	ruleMimetypeContent     = "RFL-004"
	ruleContainer           = "RFL-005"
	ruleOPF                 = "RFL-006"
	ruleManifestItem        = "RFL-007"
	ruleManifestHref        = "RFL-008"
	ruleUnlistedMember      = "RFL-009"
	ruleDuplicateManifestID = "RFL-010"
	ruleDuplicateHref       = "RFL-011"
	ruleMediaType           = "RFL-012"
	ruleSpine               = "RFL-013"
	ruleNav                 = "RFL-014"
	ruleNCX                 = "RFL-015"
	ruleIdentifier          = "RFL-016"
	ruleTitle               = "RFL-017"
	ruleLanguage            = "RFL-018"
	ruleModified            = "RFL-019"
	ruleWellFormed          = "RFL-020"
	ruleDuplicateID         = "RFL-021"
	ruleReference           = "RFL-022"
	ruleFragment            = "RFL-023"
	ruleImageAlt            = "RFL-024"
	ruleSizeLimit           = "RFL-025"
	rulePackage             = "RFL-026"
	ruleDuplicateMember     = "RFL-027"
)

func goodBook(t *testing.T) []byte {
	t.Helper()
	data, err := epub.WriteBytes(sampleBook())
	if err != nil {
		t.Fatalf("write sample book: %v", err)
	}
	return data
}

func TestBuiltinAcceptsOurOutput(t *testing.T) {
	checker := validate.Builtin{}
	report, err := checker.CheckBook(context.Background(), goodBook(t))
	if err != nil {
		t.Fatalf("CheckBook: %v", err)
	}
	if !report.OK() {
		t.Fatalf("our own output fails built-in validation: %s", checker.Summary(report))
	}
	if strings.Contains(strings.ToLower(checker.Summary(report)), "epubcheck") {
		t.Errorf("built-in summary mentions epubcheck: %q", checker.Summary(report))
	}
}

type zipEntry struct {
	name   string
	data   []byte
	method uint16
	extra  []byte
}

func readEntries(t *testing.T, data []byte) []zipEntry {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("read zip: %v", err)
	}
	entries := make([]zipEntry, 0, len(zr.File))
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open %s: %v", f.Name, err)
		}
		body, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatalf("read %s: %v", f.Name, err)
		}
		entries = append(entries, zipEntry{
			name:   f.Name,
			data:   body,
			method: f.Method,
			extra:  append([]byte(nil), f.Extra...),
		})
	}
	return entries
}

func createEntry(t *testing.T, zw *zip.Writer, e zipEntry) io.Writer {
	t.Helper()
	if e.name == "mimetype" && e.method == zip.Store && len(e.extra) == 0 {
		raw := &zip.FileHeader{
			Name:               e.name,
			Method:             zip.Store,
			CRC32:              crc32.ChecksumIEEE(e.data),
			CompressedSize64:   uint64(len(e.data)),
			UncompressedSize64: uint64(len(e.data)),
		}
		w, err := zw.CreateRaw(raw)
		if err != nil {
			t.Fatalf("create raw %s: %v", e.name, err)
		}
		return w
	}
	header := &zip.FileHeader{Name: e.name, Method: e.method}
	if len(e.extra) > 0 {
		header.Extra = e.extra
	}
	w, err := zw.CreateHeader(header)
	if err != nil {
		t.Fatalf("create %s: %v", e.name, err)
	}
	return w
}

func writeEntries(t *testing.T, entries []zipEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		w := createEntry(t, zw, e)
		if _, err := w.Write(e.data); err != nil {
			t.Fatalf("write %s: %v", e.name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	return buf.Bytes()
}

// writeWithLargeStylesheet rebuilds a good book with a CSS member that
// decompresses to size bytes, feeding the compressor in small chunks so the
// test never holds the full payload in memory.
func writeWithLargeStylesheet(t *testing.T, good []byte, size int64) []byte {
	t.Helper()
	entries := readEntries(t, good)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		if e.name == "OEBPS/css/book.css" {
			w, err := zw.CreateHeader(&zip.FileHeader{Name: e.name, Method: zip.Deflate})
			if err != nil {
				t.Fatalf("create %s: %v", e.name, err)
			}
			chunk := make([]byte, 32<<10)
			for written := int64(0); written < size; {
				n := int64(len(chunk))
				if rem := size - written; rem < n {
					n = rem
				}
				if _, err := w.Write(chunk[:int(n)]); err != nil {
					t.Fatalf("write %s: %v", e.name, err)
				}
				written += n
			}
			continue
		}
		w := createEntry(t, zw, e)
		if _, err := w.Write(e.data); err != nil {
			t.Fatalf("write %s: %v", e.name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	return buf.Bytes()
}

func editEntry(t *testing.T, data []byte, name string, edit func(string) string) []byte {
	t.Helper()
	entries := readEntries(t, data)
	found := false
	for i := range entries {
		if entries[i].name != name {
			continue
		}
		before := string(entries[i].data)
		after := edit(before)
		if after == before {
			t.Fatalf("edit of %s changed nothing", name)
		}
		entries[i].data = []byte(after)
		found = true
		break
	}
	if !found {
		t.Fatalf("archive has no %s", name)
	}
	return writeEntries(t, entries)
}

func removeEntry(data []byte, remove string) func(*testing.T) []byte {
	return func(t *testing.T) []byte {
		t.Helper()
		entries := readEntries(t, data)
		kept := make([]zipEntry, 0, len(entries))
		for _, e := range entries {
			if e.name != remove {
				kept = append(kept, e)
			}
		}
		if len(kept) == len(entries) {
			t.Fatalf("archive has no %s", remove)
		}
		return writeEntries(t, kept)
	}
}

func addEntry(t *testing.T, data []byte, entry zipEntry) []byte {
	t.Helper()
	entries := readEntries(t, data)
	entries = append(entries, entry)
	return writeEntries(t, entries)
}

func editOPF(t *testing.T, data []byte, edit func(string) string) []byte {
	t.Helper()
	return editEntry(t, data, "OEBPS/package.opf", edit)
}

func editChapterOne(t *testing.T, data []byte, edit func(string) string) []byte {
	t.Helper()
	return editEntry(t, data, "OEBPS/text/chapter-001.xhtml", edit)
}

func editChapterTwo(t *testing.T, data []byte, edit func(string) string) []byte {
	t.Helper()
	return editEntry(t, data, "OEBPS/text/chapter-002.xhtml", edit)
}

func editNCX(t *testing.T, data []byte, edit func(string) string) []byte {
	t.Helper()
	return editEntry(t, data, "OEBPS/toc.ncx", edit)
}

func replace(t *testing.T, old, new string) func(string) string {
	return func(s string) string {
		t.Helper()
		if !strings.Contains(s, old) {
			t.Fatalf("document has no %q", old)
		}
		return strings.Replace(s, old, new, 1)
	}
}

func replaceAll(t *testing.T, old, new string) func(string) string {
	return func(s string) string {
		t.Helper()
		if !strings.Contains(s, old) {
			t.Fatalf("document has no %q", old)
		}
		return strings.ReplaceAll(s, old, new)
	}
}

type mutation struct {
	name      string
	id        string
	epubcheck bool
	apply     func(t *testing.T, good []byte) []byte
}

func mutations() []mutation {
	return []mutation{
		{
			name:      "zip-not-readable",
			id:        ruleArchive,
			epubcheck: true,
			apply: func(t *testing.T, good []byte) []byte {
				return append([]byte(nil), good[:len(good)/2]...)
			},
		},
		{
			name:      "mimetype-missing",
			id:        ruleMimetype,
			epubcheck: true,
			apply: func(t *testing.T, good []byte) []byte {
				input := readEntries(t, good)
				kept := make([]zipEntry, 0, len(input))
				for _, e := range input {
					if e.name != "mimetype" {
						kept = append(kept, e)
					}
				}
				return writeEntries(t, kept)
			},
		},
		{
			name:      "mimetype-not-first",
			id:        ruleMimetype,
			epubcheck: true,
			apply: func(t *testing.T, good []byte) []byte {
				entries := readEntries(t, good)
				entries[0], entries[1] = entries[1], entries[0]
				return writeEntries(t, entries)
			},
		},
		{
			name:      "mimetype-compressed",
			id:        ruleMimetypeEncoding,
			epubcheck: false,
			apply: func(t *testing.T, good []byte) []byte {
				entries := readEntries(t, good)
				entries[0].method = zip.Deflate
				return writeEntries(t, entries)
			},
		},
		{
			name:      "mimetype-extra-field",
			id:        ruleMimetypeEncoding,
			epubcheck: true,
			apply: func(t *testing.T, good []byte) []byte {
				entries := readEntries(t, good)
				entries[0].extra = []byte{0xfe, 0xca, 0x01, 0x00, 0x42}
				return writeEntries(t, entries)
			},
		},
		{
			name:      "mimetype-content",
			id:        ruleMimetypeContent,
			epubcheck: true,
			apply: func(t *testing.T, good []byte) []byte {
				return editEntry(t, good, "mimetype", func(s string) string { return s + " " })
			},
		},
		{
			name:      "container-missing",
			id:        ruleContainer,
			epubcheck: true,
			apply: func(t *testing.T, good []byte) []byte {
				return removeEntry(good, "META-INF/container.xml")(t)
			},
		},
		{
			name:      "container-names-missing-opf",
			id:        ruleOPF,
			epubcheck: true,
			apply: func(t *testing.T, good []byte) []byte {
				return editEntry(t, good, "META-INF/container.xml", replace(t, "OEBPS/package.opf", "OEBPS/missing.opf"))
			},
		},
		{
			name:      "container-root-name",
			id:        ruleContainer,
			epubcheck: true,
			apply: func(t *testing.T, good []byte) []byte {
				return editEntry(t, good, "META-INF/container.xml", func(s string) string {
					s = replace(t, `<container `, `<wrapper `)(s)
					return strings.Replace(s, `</container>`, `</wrapper>`, 1)
				})
			},
		},
		{
			name:      "container-root-namespace",
			id:        ruleContainer,
			epubcheck: true,
			apply: func(t *testing.T, good []byte) []byte {
				return editEntry(t, good, "META-INF/container.xml", replace(t,
					`urn:oasis:names:tc:opendocument:xmlns:container`, `urn:example:wrong-container`))
			},
		},
		{
			name:      "package-root-namespace",
			id:        rulePackage,
			epubcheck: true,
			apply: func(t *testing.T, good []byte) []byte {
				return editOPF(t, good, replace(t, `xmlns="http://www.idpf.org/2007/opf"`, `xmlns="http://example.com/wrong-opf"`))
			},
		},
		{
			name:      "dc-identifier-namespace",
			id:        ruleIdentifier,
			epubcheck: true,
			apply: func(t *testing.T, good []byte) []byte {
				return editOPF(t, good, replace(t, `<dc:identifier id="pub-id">`,
					`<dc:identifier id="pub-id" xmlns:dc="urn:not-dc">`))
			},
		},
		{
			name:      "dc-title-namespace",
			id:        ruleTitle,
			epubcheck: true,
			apply: func(t *testing.T, good []byte) []byte {
				return editOPF(t, good, replace(t, `<dc:title>The Long Road</dc:title>`,
					`<dc:title xmlns:dc="urn:not-dc">The Long Road</dc:title>`))
			},
		},
		{
			name:      "dc-language-namespace",
			id:        ruleLanguage,
			epubcheck: true,
			apply: func(t *testing.T, good []byte) []byte {
				return editOPF(t, good, replace(t, `<dc:language>en</dc:language>`,
					`<dc:language xmlns:dc="urn:not-dc">en</dc:language>`))
			},
		},
		{
			name:      "manifest-item-missing-media-type",
			id:        ruleManifestItem,
			epubcheck: true,
			apply: func(t *testing.T, good []byte) []byte {
				return editOPF(t, good, replace(t, ` media-type="text/css"`, ``))
			},
		},
		{
			name:      "manifest-href-missing",
			id:        ruleManifestHref,
			epubcheck: true,
			apply: func(t *testing.T, good []byte) []byte {
				return removeEntry(good, "OEBPS/text/chapter-002.xhtml")(t)
			},
		},
		{
			name:      "unlisted-archive-member",
			id:        ruleUnlistedMember,
			epubcheck: false,
			apply: func(t *testing.T, good []byte) []byte {
				return addEntry(t, good, zipEntry{name: "OEBPS/extra.txt", data: []byte("extra"), method: zip.Deflate})
			},
		},
		{
			name:      "duplicate-manifest-id",
			id:        ruleDuplicateManifestID,
			epubcheck: true,
			apply: func(t *testing.T, good []byte) []byte {
				return editOPF(t, good, replace(t, `id="css"`, `id="nav"`))
			},
		},
		{
			name:      "duplicate-manifest-href",
			id:        ruleDuplicateHref,
			epubcheck: true,
			apply: func(t *testing.T, good []byte) []byte {
				return editOPF(t, good, replace(t, `href="text/chapter-002.xhtml"`, `href="text/chapter-001.xhtml"`))
			},
		},
		{
			name:      "media-type-mismatch",
			id:        ruleMediaType,
			epubcheck: false,
			apply: func(t *testing.T, good []byte) []byte {
				return editOPF(t, good, replace(t, `media-type="text/css"`, `media-type="text/plain"`))
			},
		},
		{
			name:      "spine-unknown-idref",
			id:        ruleSpine,
			epubcheck: true,
			apply: func(t *testing.T, good []byte) []byte {
				return editOPF(t, good, replace(t, `idref="ch002"`, `idref="ch999"`))
			},
		},
		{
			name:      "spine-not-xhtml",
			id:        ruleSpine,
			epubcheck: true,
			apply: func(t *testing.T, good []byte) []byte {
				return editOPF(t, good, func(s string) string {
					old := `<item id="ch002" href="text/chapter-002.xhtml" media-type="application/xhtml+xml"/>`
					if !strings.Contains(s, old) {
						t.Fatalf("opf has no %q", old)
					}
					return strings.Replace(s, old,
						`<item id="ch002" href="text/chapter-002.xhtml" media-type="text/plain"/>`, 1)
				})
			},
		},
		{
			name:      "nav-item-missing",
			id:        ruleNav,
			epubcheck: true,
			apply: func(t *testing.T, good []byte) []byte {
				return editOPF(t, good, replace(t, ` properties="nav"`, ``))
			},
		},
		{
			name:      "nav-item-duplicated",
			id:        ruleNav,
			epubcheck: true,
			apply: func(t *testing.T, good []byte) []byte {
				old := `<item id="ch002" href="text/chapter-002.xhtml" media-type="application/xhtml+xml"/>`
				return editOPF(t, good, replace(t, old,
					`<item id="ch002" href="text/chapter-002.xhtml" media-type="application/xhtml+xml" properties="nav"/>`))
			},
		},
		{
			name:      "ncx-toc-unknown",
			id:        ruleNCX,
			epubcheck: true,
			apply: func(t *testing.T, good []byte) []byte {
				return editOPF(t, good, replace(t, `toc="ncx"`, `toc="missing"`))
			},
		},
		{
			name:      "identifier-mismatch",
			id:        ruleIdentifier,
			epubcheck: true,
			apply: func(t *testing.T, good []byte) []byte {
				return editOPF(t, good, replace(t, `unique-identifier="pub-id"`, `unique-identifier="other-id"`))
			},
		},
		{
			name:      "title-missing",
			id:        ruleTitle,
			epubcheck: true,
			apply: func(t *testing.T, good []byte) []byte {
				return editOPF(t, good, replace(t, `<dc:title>The Long Road</dc:title>`, ``))
			},
		},
		{
			name:      "language-missing",
			id:        ruleLanguage,
			epubcheck: true,
			apply: func(t *testing.T, good []byte) []byte {
				return editOPF(t, good, replace(t, `<dc:language>en</dc:language>`, ``))
			},
		},
		{
			name:      "modified-missing",
			id:        ruleModified,
			epubcheck: true,
			apply: func(t *testing.T, good []byte) []byte {
				return editOPF(t, good, replace(t, `<meta property="dcterms:modified">2026-11-16T10:00:00Z</meta>`, ``))
			},
		},
		{
			name:      "modified-invalid",
			id:        ruleModified,
			epubcheck: true,
			apply: func(t *testing.T, good []byte) []byte {
				return editOPF(t, good, replace(t, `2026-11-16T10:00:00Z`, `not-a-date`))
			},
		},
		{
			name:      "modified-offset",
			id:        ruleModified,
			epubcheck: true,
			apply: func(t *testing.T, good []byte) []byte {
				return editOPF(t, good, replace(t, `2026-11-16T10:00:00Z`, `2026-11-16T10:00:00+00:00`))
			},
		},
		{
			name:      "modified-fractional-seconds",
			id:        ruleModified,
			epubcheck: true,
			apply: func(t *testing.T, good []byte) []byte {
				return editOPF(t, good, replace(t, `2026-11-16T10:00:00Z`, `2026-11-16T10:00:00.000Z`))
			},
		},
		{
			name:      "modified-duplicate",
			id:        ruleModified,
			epubcheck: true,
			apply: func(t *testing.T, good []byte) []byte {
				meta := `<meta property="dcterms:modified">2026-11-16T10:00:00Z</meta>`
				return editOPF(t, good, replace(t, meta, meta+"\n    "+meta))
			},
		},
		{
			name:      "xhtml-malformed",
			id:        ruleWellFormed,
			epubcheck: true,
			apply: func(t *testing.T, good []byte) []byte {
				return editChapterTwo(t, good, replace(t, `</section>`, ``))
			},
		},
		{
			name:      "ncx-malformed",
			id:        ruleWellFormed,
			epubcheck: true,
			apply: func(t *testing.T, good []byte) []byte {
				return editNCX(t, good, replace(t, `</ncx>`, ``))
			},
		},
		{
			name:      "opf-malformed",
			id:        ruleWellFormed,
			epubcheck: true,
			apply: func(t *testing.T, good []byte) []byte {
				return editOPF(t, good, replace(t, `</package>`, ``))
			},
		},
		{
			name:      "nav-toc-missing",
			id:        ruleNav,
			epubcheck: true,
			apply: func(t *testing.T, good []byte) []byte {
				return editEntry(t, good, "OEBPS/nav.xhtml", replace(t, `epub:type="toc"`, `epub:type="landmarks"`))
			},
		},
		{
			name:      "nav-toc-duplicated",
			id:        ruleNav,
			epubcheck: true,
			apply: func(t *testing.T, good []byte) []byte {
				return editEntry(t, good, "OEBPS/nav.xhtml", replace(t, `epub:type="page-list"`, `epub:type="toc"`))
			},
		},
		{
			name:      "ncx-not-named-by-spine-toc",
			id:        ruleNCX,
			epubcheck: true,
			apply: func(t *testing.T, good []byte) []byte {
				return editOPF(t, good, replace(t, `<spine toc="ncx">`, `<spine>`))
			},
		},
		{
			name:      "duplicate-document-id",
			id:        ruleDuplicateID,
			epubcheck: true,
			apply: func(t *testing.T, good []byte) []byte {
				return editChapterOne(t, good, replace(t, `<h1>One</h1>`, `<h1 id="page-1">One</h1>`))
			},
		},
		{
			name:      "internal-reference-missing-file",
			id:        ruleReference,
			epubcheck: true,
			apply: func(t *testing.T, good []byte) []byte {
				return editChapterOne(t, good, replace(t, `<p>The road bent north.</p>`,
					`<p>The road bent north. <a href="missing.xhtml">see</a></p>`))
			},
		},
		{
			name:      "internal-fragment-missing",
			id:        ruleFragment,
			epubcheck: true,
			apply: func(t *testing.T, good []byte) []byte {
				return editChapterOne(t, good, replace(t, `</p>`, ` <a href="#nowhere">see</a></p>`))
			},
		},
		{
			name:      "img-missing-alt",
			id:        ruleImageAlt,
			epubcheck: false,
			apply: func(t *testing.T, good []byte) []byte {
				return editChapterOne(t, good, replace(t, `<p>The road bent north.</p>`,
					`<p><img src="../css/book.css"/></p>`))
			},
		},
		{
			name:      "package-root-invalid",
			id:        rulePackage,
			epubcheck: true,
			apply: func(t *testing.T, good []byte) []byte {
				return editOPF(t, good, func(s string) string {
					s = replace(t, `<package `, `<publication `)(s)
					return strings.Replace(s, `</package>`, `</publication>`, 1)
				})
			},
		},
		{
			name:      "duplicate-archive-member",
			id:        ruleDuplicateMember,
			epubcheck: true,
			apply: func(t *testing.T, good []byte) []byte {
				entries := readEntries(t, good)
				var css zipEntry
				for _, e := range entries {
					if e.name == "OEBPS/css/book.css" {
						css = e
						break
					}
				}
				entries = append(entries, css)
				return writeEntries(t, entries)
			},
		},
	}
}

func hasMessage(report validate.Report, id string) bool {
	for _, m := range report.Messages {
		if m.ID == id {
			return true
		}
	}
	return false
}

func TestBuiltinRejectsBrokenBooks(t *testing.T) {
	t.Parallel()
	epubChecker, err := validate.NewEpubCheck()
	haveEpubCheck := err == nil
	if !haveEpubCheck {
		t.Logf("epubcheck is not installed; skipping cross-checks: %v", err)
	}

	good := goodBook(t)
	checker := validate.Builtin{}
	for _, tc := range mutations() {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			broken := tc.apply(t, good)
			report, err := checker.CheckBook(context.Background(), broken)
			if err != nil {
				t.Fatalf("CheckBook: %v", err)
			}
			if report.OK() {
				t.Fatal("broken book was accepted")
			}
			if !hasMessage(report, tc.id) {
				t.Fatalf("report has no %s: %+v", tc.id, report.Messages)
			}
			for _, m := range report.Messages {
				if m.Severity != "ERROR" {
					t.Errorf("message severity = %q, want ERROR", m.Severity)
				}
			}
			if summary := checker.Summary(report); summary == "" || strings.Contains(strings.ToLower(summary), "epubcheck") {
				t.Errorf("summary = %q, want a non-empty built-in summary", summary)
			}

			if tc.epubcheck && haveEpubCheck {
				release := acquireEpubCheck()
				external, err := epubChecker.Check(context.Background(), writeTemp(t, broken))
				release()
				if err != nil {
					t.Fatalf("EPUBCheck: %v", err)
				}
				if external.OK() {
					t.Errorf("EPUBCheck accepted the book that tripped %s", tc.id)
				}
			}
		})
	}
}

func TestBuiltinSkipsExternalReferences(t *testing.T) {
	good := goodBook(t)
	book := editChapterOne(t, good, replace(t, `<p>The road bent north.</p>`,
		`<p>The road bent north. `+
			`<a href="https://example.com/source">site</a> `+
			`<a href="mailto:author@example.com">mail</a> `+
			`<img src="data:image/png;base64,AAAA" alt="dot"/></p>`))

	checker := validate.Builtin{}
	report, err := checker.CheckBook(context.Background(), book)
	if err != nil {
		t.Fatalf("CheckBook: %v", err)
	}
	if !report.OK() {
		t.Fatalf("external references are not internal links: %s", checker.Summary(report))
	}
}

func TestBuiltinRejectsCorruptArchiveMember(t *testing.T) {
	good := goodBook(t)
	entries := readEntries(t, good)
	for i := range entries {
		if entries[i].name == "OEBPS/css/book.css" {
			entries[i].method = zip.Store
		}
	}
	stored := writeEntries(t, entries)
	at := bytes.Index(stored, []byte("body {"))
	if at < 0 {
		t.Fatal("stored stylesheet is not visible in the archive")
	}
	stored[at+5] = 'X'

	report, err := validate.Builtin{}.CheckBook(context.Background(), stored)
	if err != nil {
		t.Fatalf("CheckBook: %v", err)
	}
	if report.OK() || !hasMessage(report, ruleArchive) {
		t.Fatalf("corrupt member report = %+v, want %s", report.Messages, ruleArchive)
	}
}

func TestBuiltinRejectsOversizedMemberWithoutDecompressing(t *testing.T) {
	// The central directory claims a container larger than the per-member
	// bound while the stored payload is tiny, so the checker must refuse it
	// before reading.
	payload := []byte("<container/>")
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	mimetype := []byte("application/epub+zip")
	w, err := zw.CreateRaw(&zip.FileHeader{
		Name:               "mimetype",
		Method:             zip.Store,
		CRC32:              crc32.ChecksumIEEE(mimetype),
		CompressedSize64:   uint64(len(mimetype)),
		UncompressedSize64: uint64(len(mimetype)),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(mimetype); err != nil {
		t.Fatal(err)
	}

	w, err = zw.CreateRaw(&zip.FileHeader{
		Name:               "META-INF/container.xml",
		Method:             zip.Store,
		CRC32:              crc32.ChecksumIEEE(payload),
		CompressedSize64:   uint64(len(payload)),
		UncompressedSize64: 64<<20 + 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(payload); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}

	report, err := validate.Builtin{}.CheckBook(context.Background(), buf.Bytes())
	if err != nil {
		t.Fatalf("CheckBook: %v", err)
	}
	if report.OK() || !hasMessage(report, ruleSizeLimit) {
		t.Fatalf("oversized member report = %+v, want %s", report.Messages, ruleSizeLimit)
	}
	if got := report.Messages[len(report.Messages)-1].Message; !strings.Contains(got, "64 MiB") || !strings.Contains(got, "document") {
		t.Fatalf("document limit wording = %q, want 64 MiB per-document wording", got)
	}
}

func TestBuiltinReportsTotalLimitWording(t *testing.T) {
	// A streamed member whose central-directory size exceeds the 2 GiB total
	// is refused before decompression with wording naming the total limit.
	entries := readEntries(t, goodBook(t))
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		if e.name == "OEBPS/css/book.css" {
			payload := []byte("x")
			w, err := zw.CreateRaw(&zip.FileHeader{
				Name:               e.name,
				Method:             zip.Store,
				CRC32:              crc32.ChecksumIEEE(payload),
				CompressedSize64:   uint64(len(payload)),
				UncompressedSize64: (2 << 30) + 1,
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := w.Write(payload); err != nil {
				t.Fatal(err)
			}
			continue
		}
		w := createEntry(t, zw, e)
		if _, err := w.Write(e.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}

	report, err := validate.Builtin{}.CheckBook(context.Background(), buf.Bytes())
	if err != nil {
		t.Fatalf("CheckBook: %v", err)
	}
	if report.OK() || !hasMessage(report, ruleSizeLimit) {
		t.Fatalf("total limit report = %+v, want %s", report.Messages, ruleSizeLimit)
	}
	if got := report.Messages[len(report.Messages)-1].Message; !strings.Contains(got, "2 GiB") || !strings.Contains(got, "total") {
		t.Fatalf("total limit wording = %q, want 2 GiB total wording", got)
	}
}

func TestBuiltinAcceptsLargeStreamedMember(t *testing.T) {
	// 257 MiB used to trip the old 256 MiB total cap; a 1,000-page scan is
	// about this size and must pass. The member is compressed zeros streamed in
	// small chunks, so the test itself allocates almost nothing.
	const size = 257 << 20
	good := goodBook(t)
	book := writeWithLargeStylesheet(t, good, size)

	checker := validate.Builtin{}
	report, err := checker.CheckBook(context.Background(), book)
	if err != nil {
		t.Fatalf("CheckBook: %v", err)
	}
	if !report.OK() {
		t.Fatalf("large streamed member was refused: %s", checker.Summary(report))
	}
}

func TestBuiltinReturnsContextErrorWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	report, err := validate.Builtin{}.CheckBook(ctx, goodBook(t))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if report.OK() {
		t.Fatal("a cancelled check reported OK")
	}
}

type cancelAfterContext struct {
	context.Context
	remaining int
}

func (c *cancelAfterContext) Err() error {
	if c.remaining <= 0 {
		return context.Canceled
	}
	c.remaining--
	return nil
}

func TestBuiltinChecksContextInsideLoops(t *testing.T) {
	// Cancellation starts after the first few checks, so only a checker that
	// calls ctx.Err() throughout its loops can notice it.
	ctx := &cancelAfterContext{Context: context.Background(), remaining: 6}
	report, err := validate.Builtin{}.CheckBook(ctx, goodBook(t))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if report.OK() {
		t.Fatal("a cancelled check reported OK")
	}
}

func TestBuiltinCapsRecordedMessages(t *testing.T) {
	const brokenLinks = 600
	good := goodBook(t)
	book := editChapterOne(t, good, replace(t, `<p>The road bent north.</p>`,
		`<p>`+strings.Repeat(`<a href="#nowhere">x</a>`, brokenLinks)+`</p>`))

	checker := validate.Builtin{}
	report, err := checker.CheckBook(context.Background(), book)
	if err != nil {
		t.Fatalf("CheckBook: %v", err)
	}
	if report.OK() {
		t.Fatal("broken book was accepted")
	}
	if report.Errors != brokenLinks {
		t.Fatalf("Errors = %d, want %d", report.Errors, brokenLinks)
	}
	if len(report.Messages) != 501 {
		t.Fatalf("recorded %d messages, want 500 findings plus one omitted line", len(report.Messages))
	}
	last := report.Messages[len(report.Messages)-1]
	if !strings.Contains(last.Message, "left out") {
		t.Errorf("last message = %q, want it to say findings were left out", last.Message)
	}
}

func TestBuiltinAcceptsPercentEncodedUnicodeAndOddIdentifiers(t *testing.T) {
	const (
		oldName = "text/chapter-002.xhtml"
		newName = "text/chápter (002).xhtml"
		encoded = "text/ch%C3%A1pter%20%28002%29.xhtml"
	)

	entries := readEntries(t, goodBook(t))
	for i := range entries {
		switch entries[i].name {
		case "OEBPS/text/chapter-001.xhtml":
			body := string(entries[i].data)
			body = replace(t, `<p>The road bent north.</p>`,
				`<p>The road bent north.`+
					`<span id="página-1"></span>`+
					`<span id="页面-①"></span>`+
					`<span id="sec.1+odd&amp;2"></span>`+
					`<span id="100%"></span>`+
					`<a href="#p%C3%A1gina-1">a</a>`+
					`<a href="#页面-①">b</a>`+
					`<a href="#sec.1+odd&amp;2">c</a>`+
					`<a href="#100%25">d</a></p>`)(body)
			entries[i].data = []byte(body)
		case "OEBPS/text/chapter-002.xhtml":
			entries[i].name = "OEBPS/" + newName
		case "OEBPS/package.opf":
			entries[i].data = []byte(replace(t, `href="`+oldName+`"`, `href="`+encoded+`"`)(string(entries[i].data)))
		case "OEBPS/nav.xhtml":
			entries[i].data = []byte(replaceAll(t, oldName, encoded)(string(entries[i].data)))
		case "OEBPS/toc.ncx":
			entries[i].data = []byte(replaceAll(t, oldName, encoded)(string(entries[i].data)))
		}
	}

	checker := validate.Builtin{}
	report, err := checker.CheckBook(context.Background(), writeEntries(t, entries))
	if err != nil {
		t.Fatalf("CheckBook: %v", err)
	}
	if !report.OK() {
		t.Fatalf("encoded, unicode or odd identifiers were rejected: %s", checker.Summary(report))
	}
}
