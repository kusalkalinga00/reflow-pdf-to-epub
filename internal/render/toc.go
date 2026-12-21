package render

import (
	"fmt"
	"strings"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

// tocXHTML renders one same-page run of table-of-contents entries.
func tocXHTML(run []Paragraph, a *assets) string {
	resolve := func(href string) (string, bool) { return href, true }
	if a != nil && a.resolve != nil {
		resolve = a.resolve
	}
	var b strings.Builder
	b.WriteString("<ol class=\"toc\">\n")
	for _, p := range run {
		depth := 0
		if p.TOC != nil {
			depth = p.TOC.Depth
		}
		if depth < 0 {
			depth = 0
		}
		if depth > 3 {
			depth = 3
		}
		fmt.Fprintf(&b, "<li class=\"toc-depth-%d\">", depth)
		if p.TOC != nil && tocLabelStart(p.Text, p.TOC.Label) >= 0 {
			start := tocLabelStart(p.Text, p.TOC.Label)
			head := p.Text[:start]
			label := p.Text[start:]
			headSpans, labelSpans := tocSplitSpans(p.Text, p.Spans, start)
			b.WriteString(inlineXHTML(head, headSpans, nil, resolve))
			b.WriteString("<span class=\"toc-page-number\">")
			b.WriteString(inlineXHTML(label, labelSpans, nil, resolve))
			b.WriteString("</span>")
		} else {
			b.WriteString(inlineXHTML(p.Text, p.Spans, nil, resolve))
		}
		b.WriteString("</li>\n")
	}
	b.WriteString("</ol>\n")
	return b.String()
}

// tocLabelStart returns the byte offset where label begins when label is a
// suffix of text, or -1 when it is not a suffix.
func tocLabelStart(text, label string) int {
	if label == "" || !strings.HasSuffix(text, label) {
		return -1
	}
	return len(text) - len(label)
}

// tocSplitSpans cuts spans at a byte offset, preserving styling and hrefs on
// both sides. When the spans do not exactly describe text, it returns nil
// spans so the renderer falls back to plain text.
func tocSplitSpans(text string, spans []idm.Span, at int) ([]idm.Span, []idm.Span) {
	if len(spans) == 0 || spanText(spans) != text {
		return nil, nil
	}
	var head, label []idm.Span
	pos := 0
	for _, s := range spans {
		next := pos + len(s.Text)
		switch {
		case next <= at:
			head = append(head, s)
		case pos >= at:
			label = append(label, s)
		default:
			cut := at - pos
			h := s
			h.Text = s.Text[:cut]
			l := s
			l.Text = s.Text[cut:]
			if h.Text != "" {
				head = append(head, h)
			}
			if l.Text != "" {
				label = append(label, l)
			}
		}
		pos = next
	}
	return head, label
}
