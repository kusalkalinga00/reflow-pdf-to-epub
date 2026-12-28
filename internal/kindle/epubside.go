package kindle

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"math"
	"net/url"
	"path"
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
		side.spineCount++
	}
	side.text = text.String()
	side.images = images

	if navHref == "" {
		return nil, fmt.Errorf("package document has no navigation item")
	}
	navData, err := readEPUBFile(files, resolveHref(baseDir, navHref))
	if err != nil {
		return nil, err
	}
	outline, err := parseNav(navData)
	if err != nil {
		return nil, err
	}
	side.outline = outline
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

// modifiedPalm returns the EPUB's dcterms:modified as PalmDB seconds, or 0
// when it is missing, invalid, or outside the uint32 Palm range.
func modifiedPalm(epub []byte) uint32 {
	files, err := readEPUBZip(epub)
	if err != nil {
		return 0
	}
	opfPath, err := containerRootfile(files)
	if err != nil {
		return 0
	}
	opfData, err := readEPUBFile(files, opfPath)
	if err != nil {
		return 0
	}
	doc := etree.NewDocument()
	if err := doc.ReadFromBytes(opfData); err != nil || doc.Root() == nil {
		return 0
	}
	t, ok := parseModified(doc.Root())
	if !ok {
		return 0
	}
	const palmEpochOffset = 2082844800 // seconds from 1904-01-01 to 1970-01-01
	unix := t.UTC().Unix()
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

func parseNav(data []byte) ([]outlineEntry, error) {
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
		return []outlineEntry{}, nil
	}
	return parseNavList(ol, 0)
}

func parseNavList(ol *etree.Element, depth int) ([]outlineEntry, error) {
	var out []outlineEntry
	for _, li := range directChildren(ol, "li") {
		var link *etree.Element
		for _, child := range directChildren(li, "a") {
			link = child
			break
		}
		if link == nil {
			return nil, fmt.Errorf("navigation entry has no link")
		}
		out = append(out, outlineEntry{
			Depth: depth,
			Label: normalizeLabel(collectText(link)),
		})
		for _, nested := range directChildren(li, "ol") {
			sub, err := parseNavList(nested, depth+1)
			if err != nil {
				return nil, err
			}
			out = append(out, sub...)
		}
	}
	return out, nil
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
