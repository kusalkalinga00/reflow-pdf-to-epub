package kindle

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"math"
	"net/url"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/beevik/etree"
)

type epubSide struct {
	text       string
	images     int
	spineCount int
	outline    []outlineEntry
	modified   time.Time
	hasMod     bool
}

type manifestItem struct {
	id         string
	href       string
	properties string
}

type navPoint struct {
	file     string
	fragment string
	label    string
	depth    int
}

type spineDoc struct {
	path    string
	content []byte
}

func parseEPUB(data []byte) (*epubSide, error) {
	files, err := readEPUBZip(data)
	if err != nil {
		return nil, err
	}
	opfPath, err := containerRootfile(files)
	if err != nil {
		return nil, err
	}
	opfData, err := readEPUBFile(files, opfPath)
	if err != nil {
		return nil, err
	}
	doc := etree.NewDocument()
	if err := doc.ReadFromBytes(opfData); err != nil {
		return nil, fmt.Errorf("package document is not well-formed XML")
	}
	root := doc.Root()
	if root == nil {
		return nil, fmt.Errorf("package document is empty")
	}
	side := &epubSide{}
	if t, ok := parseModified(root); ok {
		side.modified = t
		side.hasMod = true
	}

	manifest := make(map[string]manifestItem)
	var navHref string
	manifestEl := findFirst(root, "manifest")
	if manifestEl == nil {
		return nil, fmt.Errorf("package document has no manifest")
	}
	for _, item := range directChildren(manifestEl, "item") {
		m := manifestItem{
			id:         attrByLocal(item, "id"),
			href:       attrByLocal(item, "href"),
			properties: attrByLocal(item, "properties"),
		}
		if m.id == "" || m.href == "" {
			return nil, fmt.Errorf("manifest item is missing an id or href")
		}
		manifest[m.id] = m
		if hasToken(m.properties, "nav") {
			navHref = m.href
		}
	}

	spineEl := findFirst(root, "spine")
	if spineEl == nil {
		return nil, fmt.Errorf("package document has no spine")
	}
	baseDir := path.Dir(opfPath)
	var text strings.Builder
	images := 0
	var docs []spineDoc
	for _, ref := range directChildren(spineEl, "itemref") {
		idref := attrByLocal(ref, "idref")
		item, ok := manifest[idref]
		if !ok {
			return nil, fmt.Errorf("spine references an unknown manifest item")
		}
		if item.id == "cover" && path.Clean(unescapePath(item.href)) == "text/cover.xhtml" {
			continue
		}
		docPath := resolveHref(baseDir, item.href)
		docData, err := readEPUBFile(files, docPath)
		if err != nil {
			return nil, err
		}
		docText, docImages := scanText(docData)
		text.WriteString(docText)
		images += docImages
		docs = append(docs, spineDoc{path: docPath, content: docData})
		side.spineCount++
	}
	side.text = text.String()
	side.images = images

	if navHref == "" {
		return nil, fmt.Errorf("package document has no navigation item")
	}
	navPath := resolveHref(baseDir, navHref)
	navData, err := readEPUBFile(files, navPath)
	if err != nil {
		return nil, err
	}
	points, err := parseNav(navData, path.Dir(navPath))
	if err != nil {
		return nil, err
	}
	side.outline = expectedOutline(docs, points)
	return side, nil
}

func readEPUBZip(data []byte) (map[string]*zip.File, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("EPUB is not a valid archive")
	}
	files := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		files[path.Clean(f.Name)] = f
	}
	return files, nil
}

func readEPUBFile(files map[string]*zip.File, name string) ([]byte, error) {
	f := files[path.Clean(name)]
	if f == nil {
		return nil, fmt.Errorf("EPUB is missing %s", path.Base(name))
	}
	rc, err := f.Open()
	if err != nil {
		return nil, fmt.Errorf("EPUB member cannot be read")
	}
	defer rc.Close()
	data, err := io.ReadAll(rc)
	if err != nil {
		return nil, fmt.Errorf("EPUB member is truncated")
	}
	return data, nil
}

func containerRootfile(files map[string]*zip.File) (string, error) {
	data, err := readEPUBFile(files, "META-INF/container.xml")
	if err != nil {
		return "", err
	}
	doc := etree.NewDocument()
	if err := doc.ReadFromBytes(data); err != nil {
		return "", fmt.Errorf("container document is not well-formed XML")
	}
	root := doc.Root()
	if root == nil {
		return "", fmt.Errorf("container document is empty")
	}
	rootfile := findFirst(root, "rootfile")
	if rootfile == nil {
		return "", fmt.Errorf("container document names no rootfile")
	}
	full := attrByLocal(rootfile, "full-path")
	if full == "" {
		return "", fmt.Errorf("rootfile has no path")
	}
	return path.Clean(unescapePath(full)), nil
}

func parseModified(root *etree.Element) (time.Time, bool) {
	metadata := findFirst(root, "metadata")
	if metadata == nil {
		return time.Time{}, false
	}
	for _, el := range descendants(metadata, "meta") {
		if attrByLocal(el, "property") != "dcterms:modified" {
			continue
		}
		raw := strings.TrimSpace(collectText(el))
		t, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return time.Time{}, false
		}
		return t, true
	}
	return time.Time{}, false
}

// palmStamp returns the EPUB's dcterms:modified as PalmDB seconds, or 0
// when it is missing, invalid, or outside the uint32 Palm range.
func palmStamp(side *epubSide) uint32 {
	if side == nil || !side.hasMod {
		return 0
	}
	const palmEpochOffset = 2082844800 // seconds from 1904-01-01 to 1970-01-01
	unix := side.modified.UTC().Unix()
	if unix < -palmEpochOffset || unix > int64(math.MaxUint32)-palmEpochOffset {
		return 0
	}
	return uint32(unix + palmEpochOffset)
}

func resolveHref(baseDir, href string) string {
	raw := href
	if i := strings.IndexByte(raw, '#'); i >= 0 {
		raw = raw[:i]
	}
	return path.Clean(path.Join(baseDir, unescapePath(raw)))
}

func unescapePath(p string) string {
	if dec, err := url.PathUnescape(p); err == nil {
		return dec
	}
	return p
}

func parseNav(data []byte, baseDir string) ([]navPoint, error) {
	doc := etree.NewDocument()
	if err := doc.ReadFromBytes(data); err != nil {
		return nil, fmt.Errorf("navigation document is not well-formed XML")
	}
	root := doc.Root()
	if root == nil {
		return nil, fmt.Errorf("navigation document is empty")
	}
	var toc *etree.Element
	for _, nav := range descendants(root, "nav") {
		if hasToken(attrByLocal(nav, "type"), "toc") {
			toc = nav
			break
		}
	}
	if toc == nil {
		return nil, fmt.Errorf("navigation document has no toc")
	}
	ol := findFirst(toc, "ol")
	if ol == nil {
		return []navPoint{}, nil
	}
	return parseNavList(ol, 0, baseDir)
}

func parseNavList(ol *etree.Element, depth int, baseDir string) ([]navPoint, error) {
	var out []navPoint
	for _, li := range directChildren(ol, "li") {
		var link *etree.Element
		for _, child := range directChildren(li, "a") {
			link = child
			break
		}
		if link == nil {
			return nil, fmt.Errorf("navigation entry has no link")
		}
		href := attrByLocal(link, "href")
		file, fragment := splitNavHref(baseDir, href)
		label := normalizeLabel(collectText(link))
		if file != "" && label != "" {
			out = append(out, navPoint{
				file:     file,
				fragment: fragment,
				label:    label,
				depth:    depth,
			})
		}
		for _, nested := range directChildren(li, "ol") {
			sub, err := parseNavList(nested, depth+1, baseDir)
			if err != nil {
				return nil, err
			}
			out = append(out, sub...)
		}
	}
	return out, nil
}

func splitNavHref(baseDir, href string) (string, string) {
	href = strings.TrimSpace(href)
	if href == "" {
		return "", ""
	}
	file, fragment, hasFrag := strings.Cut(href, "#")
	if !hasFrag {
		fragment = ""
	}
	file = strings.TrimSpace(file)
	if file == "" {
		return "", fragment
	}
	return path.Clean(path.Join(baseDir, unescapePath(file))), fragment
}

// expectedOutline reproduces how kindling turns EPUB nav entries into NCX
// nodes for one chapter. The first entry for a document becomes the base node
// at its start; later entries are ordered by the byte position of their
// anchor tag, keeping the first of equal positions. Entries whose anchors are
// missing are dropped. Depths are then clamped so a node can only deepen by
// one level at a time, exactly as kindling's resolve_ncx_hierarchy does.
func expectedOutline(docs []spineDoc, points []navPoint) []outlineEntry {
	grouped := make([][]navPoint, len(docs))
	index := make(map[string]int, len(docs))
	for i, doc := range docs {
		index[doc.path] = i
	}
	for _, p := range points {
		if i, ok := index[p.file]; ok {
			grouped[i] = append(grouped[i], p)
		}
	}

	type node struct {
		depth int
		label string
	}
	var nodes []node
	for i, doc := range docs {
		pts := grouped[i]
		if len(pts) == 0 {
			continue
		}
		first := pts[0]
		nodes = append(nodes, node{depth: first.depth, label: first.label})

		type extra struct {
			pos   int
			depth int
			label string
		}
		var extras []extra
		for _, p := range pts[1:] {
			if p.label == "" || p.fragment == "" {
				continue
			}
			pos, ok := findAnchorOffset(doc.content, p.fragment)
			if !ok {
				continue
			}
			extras = append(extras, extra{pos: pos, depth: p.depth, label: p.label})
		}
		sort.SliceStable(extras, func(a, b int) bool {
			return extras[a].pos < extras[b].pos
		})
		lastPos := -1
		for _, e := range extras {
			if e.pos <= lastPos {
				continue
			}
			lastPos = e.pos
			nodes = append(nodes, node{depth: e.depth, label: e.label})
		}
	}

	outline := make([]outlineEntry, 0, len(nodes))
	prev := 0
	for i, n := range nodes {
		depth := n.depth
		if i == 0 {
			depth = 0
		} else if depth > prev+1 {
			depth = prev + 1
		}
		outline = append(outline, outlineEntry{Depth: depth, Label: n.label})
		prev = depth
	}
	return outline
}

// bodyInner returns the bytes kindling calls the fragment payload: between
// the first <body> open tag and the last </body> close tag.
func bodyInner(doc []byte) []byte {
	s := string(doc)
	search := 0
	for {
		i := strings.Index(s[search:], "<body")
		if i < 0 {
			return nil
		}
		i += search
		after := i + len("<body")
		if after < len(s) {
			if c := s[after]; c == '>' || c == '/' || isBodyDelimiter(c) {
				end := tagEnd(s, after)
				if end < 0 {
					return nil
				}
				closeAt := strings.LastIndex(s, "</body>")
				if closeAt <= end {
					return nil
				}
				return []byte(s[end+1 : closeAt])
			}
		}
		search = i + 1
		if search >= len(s) {
			return nil
		}
	}
}

func isBodyDelimiter(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

// findAnchorOffset mirrors kindling's anchor lookup on a fragment payload:
// an id/name reference preceded by ASCII whitespace, reported at its tag's
// opening '<'.
func findAnchorOffset(doc []byte, anchor string) (int, bool) {
	payload := bodyInner(doc)
	if len(payload) == 0 || anchor == "" {
		return 0, false
	}
	s := string(payload)
	best := -1
	patterns := []string{
		`id="` + anchor + `"`,
		`id='` + anchor + `'`,
		`name="` + anchor + `"`,
		`name='` + anchor + `'`,
	}
	for _, pattern := range patterns {
		start := 0
		for start < len(s) {
			rel := strings.Index(s[start:], pattern)
			if rel < 0 {
				break
			}
			pos := start + rel
			if pos > 0 && isRustASCIIWhitespace(s[pos-1]) {
				tagStart := strings.LastIndexByte(s[:pos], '<')
				if tagStart < 0 {
					tagStart = pos
				}
				if best < 0 || tagStart < best {
					best = tagStart
				}
				break
			}
			start = pos + 1
		}
	}
	if best < 0 {
		return 0, false
	}
	return best, true
}

func isRustASCIIWhitespace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f'
}

func hasToken(field, token string) bool {
	for _, f := range strings.Fields(field) {
		if f == token {
			return true
		}
	}
	return false
}

func localName(name string) string {
	if i := strings.LastIndexByte(name, ':'); i >= 0 {
		return name[i+1:]
	}
	return name
}

func findFirst(root *etree.Element, name string) *etree.Element {
	if root == nil {
		return nil
	}
	if localName(root.Tag) == name {
		return root
	}
	for _, child := range root.ChildElements() {
		if found := findFirst(child, name); found != nil {
			return found
		}
	}
	return nil
}

func descendants(root *etree.Element, name string) []*etree.Element {
	var out []*etree.Element
	var walk func(*etree.Element)
	walk = func(el *etree.Element) {
		for _, child := range el.ChildElements() {
			if localName(child.Tag) == name {
				out = append(out, child)
			}
			walk(child)
		}
	}
	if root != nil {
		walk(root)
	}
	return out
}

func directChildren(el *etree.Element, name string) []*etree.Element {
	var out []*etree.Element
	for _, child := range el.ChildElements() {
		if localName(child.Tag) == name {
			out = append(out, child)
		}
	}
	return out
}

func attrByLocal(el *etree.Element, name string) string {
	for _, attr := range el.Attr {
		if localName(attr.Key) == name {
			return attr.Value
		}
	}
	return ""
}

func collectText(el *etree.Element) string {
	var b strings.Builder
	var walk func(*etree.Element)
	walk = func(e *etree.Element) {
		for _, tok := range e.Child {
			switch t := tok.(type) {
			case *etree.CharData:
				b.WriteString(t.Data)
			case *etree.Element:
				walk(t)
			}
		}
	}
	walk(el)
	return b.String()
}
