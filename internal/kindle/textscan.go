package kindle

import (
	"html"
	"strings"
	"unicode"
)

var skipElements = map[string]bool{
	"head":   true,
	"title":  true,
	"style":  true,
	"script": true,
}

// rawSkipElements hold character data rather than markup, so their contents
// are skipped up to the matching closing tag instead of being parsed.
var rawSkipElements = map[string]bool{
	"title":  true,
	"style":  true,
	"script": true,
}

// imageStats records image tags seen outside skipped elements. total is the
// number of <img> tags, embedded those whose src starts with "kindle:embed:",
// and unrewritten the rest.
type imageStats struct {
	total       int
	embedded    int
	unrewritten int
}

// scanText returns all text outside tags with skipped elements and comments
// ignored, entities decoded, and all Unicode whitespace removed. It also
// returns the total number of <img> tags encountered outside skipped elements.
func scanText(data []byte) (string, int) {
	text, images := scanDocument(data)
	return text, images.total
}

// scanDocument is the shared pass over EPUB XHTML and kindling's KF8 HTML
// flow, with image sources classified for the Kindle side's rewrite check.
func scanDocument(data []byte) (string, imageStats) {
	s := string(data)
	var out strings.Builder
	var images imageStats
	var skipped []string
	i := 0
	for i < len(s) {
		if s[i] != '<' {
			j := strings.IndexByte(s[i:], '<')
			if j < 0 {
				j = len(s)
			} else {
				j += i
			}
			if len(skipped) == 0 {
				appendNoSpace(&out, html.UnescapeString(s[i:j]))
			}
			i = j
			continue
		}

		if strings.HasPrefix(s[i:], "<!--") {
			end := strings.Index(s[i+4:], "-->")
			if end < 0 {
				break
			}
			i += 4 + end + 3
			continue
		}
		if strings.HasPrefix(s[i:], "<![CDATA[") {
			end := strings.Index(s[i+9:], "]]>")
			if end < 0 {
				if len(skipped) == 0 {
					appendNoSpace(&out, s[i+9:])
				}
				break
			}
			if len(skipped) == 0 {
				appendNoSpace(&out, s[i+9:i+9+end])
			}
			i += 9 + end + 3
			continue
		}
		if strings.HasPrefix(s[i:], "<!") || strings.HasPrefix(s[i:], "<?") {
			end := tagEnd(s, i+2)
			if end < 0 {
				break
			}
			i = end + 1
			continue
		}

		j := i + 1
		closing := false
		if j < len(s) && s[j] == '/' {
			closing = true
			j++
		}
		nameStart := j
		for j < len(s) && isTagNameChar(s[j]) {
			j++
		}
		name := strings.ToLower(s[nameStart:j])
		if name == "" {
			// A lone '<' is text, not a tag.
			if len(skipped) == 0 {
				appendNoSpace(&out, "<")
			}
			i++
			continue
		}
		end := tagEnd(s, j)
		if end < 0 {
			break
		}
		t := end - 1
		for t >= j && isASCIIWhitespace(s[t]) {
			t--
		}
		selfClosing := t >= j && s[t] == '/'

		if closing {
			if len(skipped) > 0 && skipped[len(skipped)-1] == name {
				skipped = skipped[:len(skipped)-1]
			}
			i = end + 1
			continue
		}

		if name == "img" && len(skipped) == 0 {
			images.total++
			src := tagAttr(s[i:end+1], "src")
			if strings.HasPrefix(src, "kindle:embed:") {
				images.embedded++
			} else {
				images.unrewritten++
			}
		}
		if skipElements[name] && !selfClosing {
			skipped = append(skipped, name)
			if rawSkipElements[name] {
				closeAt := indexClosingTag(s, end+1, name)
				if closeAt < 0 {
					break
				}
				i = closeAt
				continue
			}
		}
		i = end + 1
	}
	return out.String(), images
}

// tagAttr returns the value of the first named attribute in a raw tag.
func tagAttr(tag, name string) string {
	i := 1
	if i < len(tag) && tag[i] == '/' {
		i++
	}
	for i < len(tag) && isTagNameChar(tag[i]) {
		i++
	}
	for i < len(tag) {
		for i < len(tag) && isASCIIWhitespace(tag[i]) {
			i++
		}
		if i >= len(tag) || tag[i] == '>' || tag[i] == '/' {
			return ""
		}
		keyStart := i
		for i < len(tag) && !isASCIIWhitespace(tag[i]) && tag[i] != '=' && tag[i] != '>' && tag[i] != '/' {
			i++
		}
		key := tag[keyStart:i]
		for i < len(tag) && isASCIIWhitespace(tag[i]) {
			i++
		}
		value := ""
		if i < len(tag) && tag[i] == '=' {
			i++
			for i < len(tag) && isASCIIWhitespace(tag[i]) {
				i++
			}
			if i < len(tag) && (tag[i] == '"' || tag[i] == '\'') {
				quote := tag[i]
				i++
				valueStart := i
				for i < len(tag) && tag[i] != quote {
					i++
				}
				value = tag[valueStart:i]
				if i < len(tag) {
					i++
				}
			} else {
				valueStart := i
				for i < len(tag) && !isASCIIWhitespace(tag[i]) && tag[i] != '>' {
					i++
				}
				value = tag[valueStart:i]
			}
		}
		if strings.EqualFold(key, name) {
			return value
		}
		if i < len(tag) && tag[i] != '>' && tag[i] != '/' {
			// An attribute without a value always advanced past its name.
			continue
		}
	}
	return ""
}

func isTagNameChar(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' ||
		b >= '0' && b <= '9' || b == ':' || b == '-' || b == '_' || b == '.'
}

func isASCIIWhitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r'
}

// tagEnd finds the '>' closing a tag, ignoring one inside a quoted attribute.
func tagEnd(s string, from int) int {
	var quote byte
	for k := from; k < len(s); k++ {
		c := s[k]
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
		case '>':
			return k
		}
	}
	return -1
}

func indexClosingTag(s string, from int, name string) int {
	needleLen := len(name) + 2
	for i := from; i+needleLen <= len(s); i++ {
		if s[i] != '<' || s[i+1] != '/' {
			continue
		}
		match := true
		for k := 0; k < len(name); k++ {
			c := s[i+2+k]
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
			}
			if c != name[k] {
				match = false
				break
			}
		}
		if !match {
			continue
		}
		after := i + needleLen
		if after >= len(s) {
			return i
		}
		if c := s[after]; c == '>' || c == '/' || isASCIIWhitespace(c) {
			return i
		}
	}
	return -1
}

func appendNoSpace(b *strings.Builder, s string) {
	for _, r := range s {
		if !unicode.IsSpace(r) {
			b.WriteRune(r)
		}
	}
}

// normalizeLabel collapses all Unicode whitespace and trims, matching the
// comparison contract for contents labels.
func normalizeLabel(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
