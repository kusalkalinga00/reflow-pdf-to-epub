package kindle

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"path"
	"strings"
)

// prepareKindlingEPUB returns the EPUB bytes kindling should see.
//
// kindling rewrites text that looks like markup because its regular
// expressions run over the whole XHTML source, not just tags. Quoting every
// literal quote in text nodes as a character reference, and turning CDATA
// sections into escaped text, makes markup-shaped code inert to those
// expressions. Tags, comments, declarations and every other archive member
// stay byte-identical. When nothing needs changing the original bytes are
// returned as-is.
func prepareKindlingEPUB(data []byte) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("EPUB is not a valid archive")
	}
	prepared := make(map[*zip.File][]byte)
	for _, f := range zr.File {
		if !isXHTMLName(f.Name) {
			continue
		}
		content, err := readMember(f)
		if err != nil {
			return nil, err
		}
		if clean := sanitizeXHTML(content); !bytes.Equal(clean, content) {
			prepared[f] = clean
		}
	}
	if len(prepared) == 0 {
		return data, nil
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range zr.File {
		clean, ok := prepared[f]
		if !ok {
			// Copy keeps the compressed bytes, so images are never unpacked.
			if err := zw.Copy(f); err != nil {
				return nil, fmt.Errorf("cannot rewrite EPUB")
			}
			continue
		}
		w, err := zw.CreateHeader(&zip.FileHeader{Name: f.Name, Method: f.Method})
		if err != nil {
			return nil, fmt.Errorf("cannot rewrite EPUB")
		}
		if _, err := w.Write(clean); err != nil {
			return nil, fmt.Errorf("cannot rewrite EPUB")
		}
	}
	if err := zw.Close(); err != nil {
		return nil, fmt.Errorf("cannot rewrite EPUB")
	}
	return buf.Bytes(), nil
}

func readMember(f *zip.File) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, fmt.Errorf("EPUB member cannot be read")
	}
	defer rc.Close()
	content, err := io.ReadAll(rc)
	if err != nil {
		return nil, fmt.Errorf("EPUB member is truncated")
	}
	return content, nil
}

func isXHTMLName(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".xhtml", ".html", ".htm":
		return true
	}
	return false
}

// sanitizeXHTML quotes literal quotes in text nodes and replaces CDATA
// sections with escaped text. Everywhere else the bytes are copied verbatim.
func sanitizeXHTML(data []byte) []byte {
	s := string(data)
	var b bytes.Buffer
	b.Grow(len(s) + 16)
	i := 0
	for i < len(s) {
		if s[i] != '<' {
			j := strings.IndexByte(s[i:], '<')
			if j < 0 {
				j = len(s) - i
			}
			writeQuotedText(&b, s[i:i+j])
			i += j
			continue
		}
		if strings.HasPrefix(s[i:], "<!--") {
			end := strings.Index(s[i+4:], "-->")
			if end < 0 {
				b.WriteString(s[i:])
				break
			}
			end += i + 4 + 3
			b.WriteString(s[i:end])
			i = end
			continue
		}
		if strings.HasPrefix(s[i:], "<![CDATA[") {
			end := strings.Index(s[i+9:], "]]>")
			if end < 0 {
				writeEscapedCDATA(&b, s[i+9:])
				break
			}
			writeEscapedCDATA(&b, s[i+9:i+9+end])
			i += 9 + end + 3
			continue
		}
		if strings.HasPrefix(s[i:], "<!") || strings.HasPrefix(s[i:], "<?") {
			end := tagEnd(s, i+2)
			if end < 0 {
				b.WriteString(s[i:])
				break
			}
			b.WriteString(s[i : end+1])
			i = end + 1
			continue
		}
		end := tagEnd(s, i+1)
		if end < 0 {
			b.WriteString(s[i:])
			break
		}
		b.WriteString(s[i : end+1])
		i = end + 1
	}
	return b.Bytes()
}

func writeQuotedText(b *bytes.Buffer, text string) {
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '"':
			b.WriteString("&#34;")
		case '\'':
			b.WriteString("&#39;")
		default:
			b.WriteByte(text[i])
		}
	}
}

func writeEscapedCDATA(b *bytes.Buffer, text string) {
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&#34;")
		case '\'':
			b.WriteString("&#39;")
		default:
			b.WriteByte(text[i])
		}
	}
}
