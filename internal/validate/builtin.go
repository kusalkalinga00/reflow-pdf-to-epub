package validate

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/beevik/etree"
)

// Rule identifiers for built-in findings. They are this package's own, not
// EPUBCheck's, so a caller can tell which checker produced a report.
const (
	idArchive           = "RFL-001" // archive is readable
	idMimetype          = "RFL-002" // mimetype is present and first
	idMimetypeEncoding  = "RFL-003" // mimetype is stored with no extra field
	idMimetypeContent   = "RFL-004" // mimetype has the exact EPUB content
	idContainer         = "RFL-005" // container.xml names a rootfile
	idOPF               = "RFL-006" // container points at an existing OPF
	idManifestItem      = "RFL-007" // manifest item has id, href and media type
	idManifestHref      = "RFL-008" // manifest href exists in the archive
	idUnlistedMember    = "RFL-009" // every archive file is in the manifest
	idDuplicateManifest = "RFL-010" // manifest ids are unique
	idDuplicateHref     = "RFL-011" // manifest hrefs are unique
	idMediaType         = "RFL-012" // media type matches the file extension
	idSpine             = "RFL-013" // spine idrefs resolve to XHTML items
	idNav               = "RFL-014" // exactly one nav item
	idNCX               = "RFL-015" // spine toc names an existing NCX
	idIdentifier        = "RFL-016" // identifier matches unique-identifier
	idTitle             = "RFL-017" // title is present
	idLanguage          = "RFL-018" // language is present
	idModified          = "RFL-019" // dcterms:modified is present and valid
	idWellFormed        = "RFL-020" // XHTML, NCX and OPF are well-formed XML
	idDuplicateID       = "RFL-021" // ids are unique within a document
	idReference         = "RFL-022" // internal href/src targets exist
	idFragment          = "RFL-023" // internal fragments resolve to an id
	idImageAlt          = "RFL-024" // every img has alt text
	idSizeLimit         = "RFL-025" // decompressed size stays bounded
	idPackage           = "RFL-026" // package document has its required sections
	idDuplicateMember   = "RFL-027" // archive member names are unique
	idCancelled         = "RFL-028" // validation context was cancelled
	idTruncated         = "RFL-029" // more findings than the message cap
)

const maxRecordedMessages = 500

const (
	mediaTypeEPUB  = "application/epub+zip"
	mediaTypeOPF   = "application/oebps-package+xml"
	mediaTypeXHTML = "application/xhtml+xml"
	mediaTypeNCX   = "application/x-dtbncx+xml"
	mediaTypeCSS   = "text/css"

	containerNS = "urn:oasis:names:tc:opendocument:xmlns:container"
	opfNS       = "http://www.idpf.org/2007/opf"
	dcNS        = "http://purl.org/dc/elements/1.1/"
	epubOpsNS   = "http://www.idpf.org/2007/ops"

	// Untrusted input bounds. XML documents are parsed in memory, so each one
	// has its own cap; image and other non-XML members are streamed through a
	// small buffer and only count against the archive total.
	maxDocumentBytes = 64 << 20
	maxTotalBytes    = 2 << 30
)

// Builtin runs structural EPUB checks in pure Go. It needs no process or
// filesystem, so it works in the browser build. The zero value is ready.
type Builtin struct{}

// CheckBook checks a finished EPUB held in memory.
//
// Every finding has severity ERROR and an RFL- identifier. External URLs are
// skipped; only references inside the archive are resolved.
func (b Builtin) CheckBook(ctx context.Context, book []byte) (report Report, err error) {
	if ctx == nil {
		ctx = context.Background()
	}

	defer func() {
		if r := recover(); r != nil {
			report = Report{}
			report.add(idArchive, "", "the book could not be checked: %v", r)
			err = nil
		}
	}()

	checker := &bookChecker{
		ctx:         ctx,
		data:        book,
		byName:      make(map[string]*zip.File),
		readNames:   make(map[string]bool),
		docs:        make(map[string]*parsedDoc),
		itemsByID:   make(map[string]*manifestItem),
		manifestSet: make(map[string]bool),
	}
	return checker.run()
}

// Summary describes a built-in report with this checker's own name.
func (Builtin) Summary(report Report) string {
	return report.summary("builtin")
}

// report accumulates findings for one book.
//
// Errors always counts every finding, but at most maxRecordedMessages findings
// are recorded, followed by one line saying how many were left out.
func (r *Report) add(id, member, format string, args ...any) {
	r.Errors++
	message := fmt.Sprintf(format, args...)
	if len(r.Messages) < maxRecordedMessages {
		r.Messages = append(r.Messages, Message{
			Severity: "ERROR",
			ID:       id,
			Message:  message,
			Path:     member,
		})
		return
	}
	omitted := fmt.Sprintf("%d additional findings were left out; messages are capped at %d",
		r.Errors-maxRecordedMessages, maxRecordedMessages)
	if len(r.Messages) == maxRecordedMessages {
		r.Messages = append(r.Messages, Message{
			Severity: "ERROR",
			ID:       idTruncated,
			Message:  omitted,
		})
		return
	}
	r.Messages[maxRecordedMessages].Message = omitted
}

type manifestItem struct {
	id        string
	href      string
	mediaType string
	props     string
	resolved  string
}

type parsedDoc struct {
	anchors map[string]bool
	refs    []string
}

// bookChecker holds the state of one CheckBook call.
type bookChecker struct {
	ctx       context.Context
	cancelErr error
	data      []byte
	// files keeps the ZIP directory's raw order.
	files []*zip.File

	byName    map[string]*zip.File
	readNames map[string]bool

	totalRead int64
	limitHit  bool

	opfPath string

	navPath     string
	navParsed   bool
	navTocCount int

	items       []*manifestItem
	itemsByID   map[string]*manifestItem
	manifestSet map[string]bool

	docs     map[string]*parsedDoc
	docOrder []string

	report Report
}

func (s *bookChecker) errorf(id, member, format string, args ...any) {
	s.report.add(id, member, format, args...)
}

// stop records a context cancellation once. Callers check it at the top of
// every loop so a cancelled check returns quickly and never looks successful.
func (s *bookChecker) stop() bool {
	if s.cancelErr != nil {
		return true
	}
	if s.ctx == nil {
		return false
	}
	if err := s.ctx.Err(); err != nil {
		s.cancelErr = err
		s.errorf(idCancelled, "", "validation was cancelled: %v", err)
		return true
	}
	return false
}

func (s *bookChecker) run() (Report, error) {
	if s.stop() {
		return s.report, s.cancelErr
	}

	zr, err := zip.NewReader(bytes.NewReader(s.data), int64(len(s.data)))
	if err != nil {
		s.errorf(idArchive, "", "the file is not a readable ZIP archive: %v", err)
		return s.report, nil
	}
	s.files = zr.File

	duplicates := make(map[string]bool)
	for _, f := range zr.File {
		if s.stop() {
			return s.report, s.cancelErr
		}
		if strings.HasSuffix(f.Name, "/") {
			continue
		}
		name := cleanPath(f.Name)
		if name == "" {
			continue
		}
		if _, exists := s.byName[name]; exists {
			if !duplicates[name] {
				s.errorf(idDuplicateMember, name, "archive contains more than one member named %q", name)
				duplicates[name] = true
			}
			continue
		}
		s.byName[name] = f
	}

	s.checkMimetype(zr)
	if s.stop() {
		return s.report, s.cancelErr
	}

	opfPath, ok := s.checkContainer()
	if s.stop() {
		return s.report, s.cancelErr
	}
	if !ok {
		return s.report, nil
	}
	s.opfPath = opfPath

	opfData, ok := s.readDocument(opfPath)
	if s.stop() {
		return s.report, s.cancelErr
	}
	if !ok {
		return s.report, nil
	}
	opfRoot, err := parseXML(opfData)
	opfData = nil
	if err != nil {
		s.errorf(idWellFormed, opfPath, "package document is not well-formed XML: %v", err)
		return s.report, nil
	}
	s.checkPackage(opfRoot)
	if s.stop() {
		return s.report, s.cancelErr
	}
	s.indexDoc(opfPath, opfRoot)
	opfRoot = nil
	if s.stop() {
		return s.report, s.cancelErr
	}

	s.checkUnlistedMembers()
	if s.stop() {
		return s.report, s.cancelErr
	}
	s.checkDocuments()
	if s.stop() {
		return s.report, s.cancelErr
	}
	s.checkNavDocument()
	if s.stop() {
		return s.report, s.cancelErr
	}
	s.checkReferences()
	if s.stop() {
		return s.report, s.cancelErr
	}
	s.checkStreamedMembers()
	if s.stop() {
		return s.report, s.cancelErr
	}

	return s.report, nil
}

func (s *bookChecker) checkMimetype(zr *zip.Reader) {
	if s.stop() {
		return
	}
	if len(zr.File) == 0 {
		s.errorf(idMimetype, "mimetype", "archive has no mimetype entry")
		return
	}

	var found *zip.File
	for _, f := range zr.File {
		if s.stop() {
			return
		}
		if f.Name != "mimetype" {
			continue
		}
		if found != nil {
			s.errorf(idMimetype, "mimetype", "archive contains more than one mimetype entry")
			return
		}
		found = f
	}
	if found == nil {
		s.errorf(idMimetype, "mimetype", "archive has no mimetype entry")
		return
	}
	if zr.File[0] != found {
		s.errorf(idMimetype, "mimetype", "mimetype is not the first archive entry")
	}
	if found.Method != zip.Store {
		s.errorf(idMimetypeEncoding, "mimetype", "mimetype must be stored without compression")
	}
	if len(found.Extra) != 0 {
		s.errorf(idMimetypeEncoding, "mimetype", "mimetype entry carries an extra field")
	}

	data, ok := s.readDocument("mimetype")
	if !ok {
		return
	}
	if string(data) != mediaTypeEPUB {
		s.errorf(idMimetypeContent, "mimetype", "mimetype is %q, want %q", string(data), mediaTypeEPUB)
	}
}

func (s *bookChecker) checkContainer() (string, bool) {
	if s.stop() {
		return "", false
	}
	const container = "META-INF/container.xml"
	if s.byName[container] == nil {
		s.errorf(idContainer, container, "archive has no %s", container)
		return "", false
	}
	data, ok := s.readDocument(container)
	if !ok {
		return "", false
	}
	root, err := parseXML(data)
	if err != nil {
		s.errorf(idWellFormed, container, "container document is not well-formed XML: %v", err)
		return "", false
	}
	if localName(root.Tag) != "container" || root.NamespaceURI() != containerNS {
		s.errorf(idContainer, container, "container document root is <%s> in namespace %q, want container in namespace %q", root.Tag, root.NamespaceURI(), containerNS)
		return "", false
	}

	rootfile := findFirst(root, "rootfile")
	if rootfile == nil {
		s.errorf(idContainer, container, "container document names no rootfile")
		return "", false
	}
	if rootfile.NamespaceURI() != containerNS {
		s.errorf(idContainer, container, "rootfile is in namespace %q, want %q", rootfile.NamespaceURI(), containerNS)
		return "", false
	}
	full := strings.TrimSpace(attrByLocal(rootfile, "full-path"))
	if full == "" {
		s.errorf(idContainer, container, "rootfile has no full-path")
		return "", false
	}
	if decoded, err := url.PathUnescape(full); err == nil {
		full = decoded
	}
	opfPath := cleanPath(full)
	if opfPath == "" {
		s.errorf(idOPF, full, "rootfile path is empty")
		return "", false
	}
	if s.byName[opfPath] == nil {
		s.errorf(idOPF, opfPath, "rootfile points at missing file %q", opfPath)
		return "", false
	}
	return opfPath, true
}

// checkPackage reads the package metadata, manifest and spine.
func (s *bookChecker) checkPackage(root *etree.Element) {
	if s.stop() {
		return
	}
	if localName(root.Tag) != "package" || root.NamespaceURI() != opfNS {
		s.errorf(idPackage, s.opfPath, "package document root is <%s> in namespace %q, want package in namespace %q", root.Tag, root.NamespaceURI(), opfNS)
		return
	}

	metadata := directChild(root, "metadata")
	manifest := directChild(root, "manifest")
	spine := directChild(root, "spine")
	if manifest == nil {
		s.errorf(idPackage, s.opfPath, "package document has no manifest")
	}
	if spine == nil {
		s.errorf(idPackage, s.opfPath, "package document has no spine")
	}
	if metadata == nil {
		s.errorf(idPackage, s.opfPath, "package document has no metadata")
	}

	if manifest != nil {
		s.checkManifest(manifest)
	}
	if spine != nil {
		s.checkSpine(spine)
	}
	if metadata != nil {
		s.checkMetadata(root, metadata)
	}
}

func (s *bookChecker) checkManifest(manifest *etree.Element) {
	navCount := 0
	navMediaType := ""
	navPath := ""
	for _, el := range directChildren(manifest, "item") {
		if s.stop() {
			return
		}
		item := &manifestItem{
			id:        attrByLocal(el, "id"),
			href:      attrByLocal(el, "href"),
			mediaType: attrByLocal(el, "media-type"),
			props:     attrByLocal(el, "properties"),
		}
		if item.id == "" || item.href == "" || item.mediaType == "" {
			s.errorf(idManifestItem, s.opfPath, "manifest item is missing id, href or media-type (id=%q href=%q media-type=%q)", item.id, item.href, item.mediaType)
		} else {
			s.items = append(s.items, item)
		}

		if item.id != "" {
			if _, exists := s.itemsByID[item.id]; exists {
				s.errorf(idDuplicateManifest, s.opfPath, "manifest id %q is used more than once", item.id)
			} else if item.href != "" && item.mediaType != "" {
				s.itemsByID[item.id] = item
			}
		}

		if item.href != "" {
			resolved, err := resolvePath(s.opfPath, item.href)
			if err != nil {
				s.errorf(idManifestItem, s.opfPath, "manifest item %q has an invalid href: %v", item.id, err)
			} else {
				item.resolved = resolved
				if s.manifestSet[resolved] {
					s.errorf(idDuplicateHref, s.opfPath, "manifest href %q is used more than once", item.href)
				}
				s.manifestSet[resolved] = true
				if s.byName[resolved] == nil {
					s.errorf(idManifestHref, resolved, "manifest item %q points at missing file %q", item.id, resolved)
				}
			}
		}

		if item.mediaType != "" && item.resolved != "" {
			if want := expectedMediaType(item.resolved); want != "" && item.mediaType != want {
				s.errorf(idMediaType, item.resolved, "manifest item %q has media-type %q, want %q", item.id, item.mediaType, want)
			}
		}

		if hasToken(item.props, "nav") {
			navCount++
			navMediaType = item.mediaType
			if navCount == 1 {
				navPath = item.resolved
			}
		}
	}

	if navCount != 1 {
		s.errorf(idNav, s.opfPath, "manifest has %d nav items, want exactly 1", navCount)
	} else {
		s.navPath = navPath
		if navMediaType != "" && navMediaType != mediaTypeXHTML {
			s.errorf(idNav, s.opfPath, "navigation item has media-type %q, want %q", navMediaType, mediaTypeXHTML)
		}
	}
}

func (s *bookChecker) checkSpine(spine *etree.Element) {
	for _, ref := range directChildren(spine, "itemref") {
		if s.stop() {
			return
		}
		idref := attrByLocal(ref, "idref")
		item := s.itemsByID[idref]
		if idref == "" || item == nil {
			s.errorf(idSpine, s.opfPath, "spine references unknown manifest item %q", idref)
			continue
		}
		if item.mediaType != mediaTypeXHTML {
			s.errorf(idSpine, item.resolved, "spine item %q has media-type %q, want %q", idref, item.mediaType, mediaTypeXHTML)
		}
	}

	toc := attrByLocal(spine, "toc")
	if toc != "" {
		item := s.itemsByID[toc]
		switch {
		case item == nil:
			s.errorf(idNCX, s.opfPath, "spine toc names unknown manifest item %q", toc)
		case item.mediaType != mediaTypeNCX:
			s.errorf(idNCX, item.resolved, "spine toc item %q has media-type %q, want %q", toc, item.mediaType, mediaTypeNCX)
		case item.resolved != "" && s.byName[item.resolved] == nil:
			s.errorf(idNCX, item.resolved, "spine toc item %q points at missing NCX file %q", toc, item.resolved)
		}
	}

	for _, item := range s.items {
		if item.mediaType != mediaTypeNCX {
			continue
		}
		switch {
		case toc == "":
			s.errorf(idNCX, item.resolved, "manifest NCX item %q requires spine toc to name it", item.id)
		case toc != item.id:
			s.errorf(idNCX, item.resolved, "manifest NCX item %q is not named by spine toc %q", item.id, toc)
		}
	}
}

func (s *bookChecker) checkMetadata(root, metadata *etree.Element) {
	if s.stop() {
		return
	}
	uniqueID := attrByLocal(root, "unique-identifier")
	if strings.TrimSpace(uniqueID) == "" {
		s.errorf(idIdentifier, s.opfPath, "package has no unique-identifier")
	} else {
		found, nonEmpty := false, false
		for _, el := range directChildren(metadata, "identifier") {
			if s.stop() {
				return
			}
			if el.NamespaceURI() != dcNS || attrByLocal(el, "id") != uniqueID {
				continue
			}
			found = true
			if strings.TrimSpace(collectText(el)) != "" {
				nonEmpty = true
			}
		}
		switch {
		case !found:
			s.errorf(idIdentifier, s.opfPath, "unique-identifier %q does not match any identifier", uniqueID)
		case !nonEmpty:
			s.errorf(idIdentifier, s.opfPath, "identifier %q is empty", uniqueID)
		}
	}

	if !hasNonEmptyNSChild(metadata, "title", dcNS) {
		s.errorf(idTitle, s.opfPath, "metadata has no title in the dc namespace")
	}
	if !hasNonEmptyNSChild(metadata, "language", dcNS) {
		s.errorf(idLanguage, s.opfPath, "metadata has no language in the dc namespace")
	}

	modifiedCount := 0
	modifiedRaw := ""
	for _, meta := range descendants(metadata, "meta") {
		if s.stop() {
			return
		}
		if attrByLocal(meta, "property") != "dcterms:modified" || attrByLocal(meta, "refines") != "" {
			continue
		}
		modifiedCount++
		if modifiedCount == 1 {
			modifiedRaw = strings.TrimSpace(collectText(meta))
		}
	}
	switch {
	case modifiedCount == 0:
		s.errorf(idModified, s.opfPath, "metadata has no unrefined dcterms:modified")
	case modifiedCount > 1:
		s.errorf(idModified, s.opfPath, "metadata has %d unrefined dcterms:modified entries, want exactly 1", modifiedCount)
	case !validModified(modifiedRaw):
		s.errorf(idModified, s.opfPath, "dcterms:modified %q is not in CCYY-MM-DDThh:mm:ssZ form", modifiedRaw)
	}
}

// validModified requires the exact CCYY-MM-DDThh:mm:ssZ form EPUB 3 mandates:
// no timezone offset and no fractional seconds.
func validModified(raw string) bool {
	const layout = "2006-01-02T15:04:05Z"
	if len(raw) != len(layout) || raw[len(raw)-1] != 'Z' {
		return false
	}
	_, err := time.Parse(layout, raw)
	return err == nil
}

func (s *bookChecker) checkUnlistedMembers() {
	for _, f := range s.files {
		if s.stop() {
			return
		}
		if strings.HasSuffix(f.Name, "/") {
			continue
		}
		name := cleanPath(f.Name)
		if name == "" || name == "mimetype" || name == s.opfPath || strings.HasPrefix(name, "META-INF/") {
			continue
		}
		if !s.manifestSet[name] {
			s.errorf(idUnlistedMember, name, "archive member %q is not in the manifest", name)
		}
	}
}

func (s *bookChecker) checkDocuments() {
	wantXML := make(map[string]bool)
	for _, item := range s.items {
		if item.resolved == "" {
			continue
		}
		switch item.mediaType {
		case mediaTypeXHTML, mediaTypeNCX, mediaTypeOPF:
			wantXML[item.resolved] = true
		}
	}

	for _, f := range s.files {
		if s.stop() {
			return
		}
		if strings.HasSuffix(f.Name, "/") {
			continue
		}
		name := cleanPath(f.Name)
		if name == "" || s.docs[name] != nil {
			continue
		}
		switch strings.ToLower(path.Ext(name)) {
		case ".xhtml", ".htm", ".html", ".ncx", ".opf":
		default:
			if !wantXML[name] {
				continue
			}
		}
		data, ok := s.readDocument(name)
		if !ok {
			continue
		}
		root, err := parseXML(data)
		data = nil
		if err != nil {
			s.errorf(idWellFormed, name, "%s is not well-formed XML: %v", name, err)
			continue
		}
		s.indexDoc(name, root)
		root = nil
		if s.stop() {
			return
		}
	}
}

// indexDoc records one XML document's ids, anchors, image alt findings and
// raw references, then drops the parsed tree. Nothing keeps the tree or the
// document bytes after this returns.
func (s *bookChecker) indexDoc(name string, root *etree.Element) {
	if s.docs[name] != nil {
		return
	}
	isNav := s.navPath != "" && name == s.navPath
	if isNav {
		s.navParsed = true
	}
	anchors := make(map[string]bool)
	ids := make(map[string]bool)
	duplicates := make(map[string]bool)
	var refs []string

	var walk func(*etree.Element)
	walk = func(el *etree.Element) {
		if s.stop() {
			return
		}
		for _, attr := range el.Attr {
			switch localName(attr.Key) {
			case "id":
				id := attr.Value
				if id == "" {
					continue
				}
				if ids[id] {
					if !duplicates[id] {
						s.errorf(idDuplicateID, name, "document has duplicate id %q", id)
						duplicates[id] = true
					}
					continue
				}
				ids[id] = true
				anchors[id] = true
			case "href", "src":
				refs = append(refs, attr.Value)
			}
		}
		if localName(el.Tag) == "a" {
			if anchor := attrByLocal(el, "name"); anchor != "" {
				anchors[anchor] = true
			}
		}
		if isNav && localName(el.Tag) == "nav" && hasToken(attrByNamespace(el, epubOpsNS, "type"), "toc") {
			s.navTocCount++
		}
		if localName(el.Tag) == "img" && !hasAttr(el, "alt") {
			s.errorf(idImageAlt, name, "image is missing alt text")
		}
		for _, child := range el.ChildElements() {
			walk(child)
		}
	}
	walk(root)
	if s.stop() {
		return
	}

	s.docs[name] = &parsedDoc{anchors: anchors, refs: refs}
	s.docOrder = append(s.docOrder, name)
}

func (s *bookChecker) checkNavDocument() {
	if s.navPath == "" || s.stop() {
		return
	}
	if !s.navParsed || s.navTocCount != 1 {
		s.errorf(idNav, s.navPath, "navigation document has %d nav elements with epub:type toc, want exactly 1", s.navTocCount)
	}
}

// checkStreamedMembers verifies the CRC of non-XML members by streaming them
// through one small buffer. It never holds a whole image in memory.
func (s *bookChecker) checkStreamedMembers() {
	buf := make([]byte, 32<<10)
	for _, f := range s.files {
		if s.stop() {
			return
		}
		if strings.HasSuffix(f.Name, "/") {
			continue
		}
		name := cleanPath(f.Name)
		if name == "" || s.byName[name] != f || s.readNames[name] {
			continue
		}
		if s.limitHit {
			return
		}
		remaining := maxTotalBytes - s.totalRead
		if remaining <= 0 || f.UncompressedSize64 > uint64(remaining) {
			s.reportTotalLimit(name)
			return
		}
		rc, err := f.Open()
		if err != nil {
			s.errorf(idArchive, name, "archive member %q cannot be opened: %v", name, err)
			continue
		}
		for {
			if s.stop() {
				_ = rc.Close()
				return
			}
			n, rerr := rc.Read(buf)
			if n > 0 {
				s.totalRead += int64(n)
				if s.totalRead > maxTotalBytes {
					_ = rc.Close()
					s.reportTotalLimit(name)
					return
				}
			}
			if rerr != nil {
				if rerr != io.EOF {
					_ = rc.Close()
					s.errorf(idArchive, name, "archive member %q cannot be read: %v", name, rerr)
					break
				}
				if cerr := rc.Close(); cerr != nil {
					s.errorf(idArchive, name, "archive member %q cannot be read: %v", name, cerr)
				}
				break
			}
		}
	}
}

func (s *bookChecker) checkReferences() {
	for _, name := range s.docOrder {
		if s.stop() {
			return
		}
		doc := s.docs[name]
		for _, ref := range doc.refs {
			if s.stop() {
				return
			}
			s.checkReference(name, ref)
		}
	}
}

func (s *bookChecker) checkReference(from, raw string) {
	ref := strings.TrimSpace(raw)
	if ref == "" {
		s.errorf(idReference, from, "empty reference in %s", from)
		return
	}
	if isExternalRef(ref) {
		return
	}

	filePart, fragment, hasFragment := strings.Cut(ref, "#")
	if q := strings.IndexByte(filePart, '?'); q >= 0 {
		filePart = filePart[:q]
	}

	target := from
	if filePart != "" {
		var err error
		target, err = resolvePath(from, filePart)
		if err != nil {
			s.errorf(idReference, from, "reference %q in %s is invalid: %v", ref, from, err)
			return
		}
	}
	if s.byName[target] == nil {
		s.errorf(idReference, from, "reference %q in %s points at missing file %q", ref, from, target)
		return
	}
	if !hasFragment || fragment == "" {
		return
	}

	decoded := fragment
	if v, err := url.PathUnescape(fragment); err == nil {
		decoded = v
	}
	targetDoc := s.docs[target]
	if targetDoc == nil || !targetDoc.anchors[decoded] {
		s.errorf(idFragment, from, "reference %q in %s targets missing fragment %q in %s", ref, from, decoded, target)
	}
}

// readDocument returns one XML member's bytes, bounded by the per-document
// limit and never cached beyond the caller's use. It reports archive read
// failures and limit hits itself; a missing member is reported by the caller.
func (s *bookChecker) readDocument(name string) ([]byte, bool) {
	if s.stop() {
		return nil, false
	}
	name = cleanPath(name)
	f := s.byName[name]
	if f == nil {
		return nil, false
	}
	if s.limitHit {
		return nil, false
	}
	if f.UncompressedSize64 > maxDocumentBytes {
		s.reportDocumentLimit(name)
		return nil, false
	}

	rc, err := f.Open()
	if err != nil {
		s.errorf(idArchive, name, "archive member %q cannot be opened: %v", name, err)
		return nil, false
	}
	limited := &io.LimitedReader{R: rc, N: maxDocumentBytes + 1}
	data, err := io.ReadAll(limited)
	closeErr := rc.Close()
	if err != nil {
		s.errorf(idArchive, name, "archive member %q cannot be read: %v", name, err)
		return nil, false
	}
	if closeErr != nil {
		s.errorf(idArchive, name, "archive member %q cannot be read: %v", name, closeErr)
		return nil, false
	}
	if int64(len(data)) > maxDocumentBytes {
		s.reportDocumentLimit(name)
		return nil, false
	}
	s.totalRead += int64(len(data))
	if s.totalRead > maxTotalBytes {
		s.reportTotalLimit(name)
		return nil, false
	}
	s.readNames[name] = true
	return data, true
}

func (s *bookChecker) reportDocumentLimit(name string) {
	if s.limitHit {
		return
	}
	s.limitHit = true
	s.errorf(idSizeLimit, name, "XML document exceeds the %d MiB per-document limit", maxDocumentBytes>>20)
}

func (s *bookChecker) reportTotalLimit(name string) {
	if s.limitHit {
		return
	}
	s.limitHit = true
	s.errorf(idSizeLimit, name, "decompressed archive exceeds the %d GiB total limit", maxTotalBytes>>30)
}

func parseXML(data []byte) (*etree.Element, error) {
	doc := etree.NewDocument()
	if err := doc.ReadFromBytes(data); err != nil {
		return nil, err
	}
	root := doc.Root()
	if root == nil {
		return nil, fmt.Errorf("document has no root element")
	}
	return root, nil
}

func cleanPath(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	return path.Clean(name)
}

func resolvePath(baseDoc, ref string) (string, error) {
	if i := strings.IndexByte(ref, '#'); i >= 0 {
		ref = ref[:i]
	}
	if i := strings.IndexByte(ref, '?'); i >= 0 {
		ref = ref[:i]
	}
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return cleanPath(baseDoc), nil
	}
	decoded, err := url.PathUnescape(ref)
	if err != nil {
		return "", err
	}
	if strings.HasPrefix(decoded, "/") {
		return cleanPath(strings.TrimLeft(decoded, "/")), nil
	}
	return cleanPath(path.Join(path.Dir(baseDoc), decoded)), nil
}

func expectedMediaType(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".xhtml", ".html", ".htm":
		return mediaTypeXHTML
	case ".ncx":
		return mediaTypeNCX
	case ".opf":
		return mediaTypeOPF
	case ".css":
		return mediaTypeCSS
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".svg":
		return "image/svg+xml"
	case ".ttf":
		return "font/ttf"
	case ".otf":
		return "font/otf"
	case ".woff":
		return "font/woff"
	case ".woff2":
		return "font/woff2"
	case ".mp3":
		return "audio/mpeg"
	case ".mp4":
		return "video/mp4"
	default:
		return ""
	}
}

func isExternalRef(ref string) bool {
	if strings.HasPrefix(ref, "//") {
		return true
	}
	for i := 0; i < len(ref); i++ {
		c := ref[i]
		if c == ':' {
			return i > 0
		}
		if i == 0 {
			if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z') {
				return false
			}
			continue
		}
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '+' || c == '-' || c == '.') {
			return false
		}
	}
	return false
}

func hasToken(field, token string) bool {
	for _, f := range strings.Fields(field) {
		if f == token {
			return true
		}
	}
	return false
}

func hasAttr(el *etree.Element, name string) bool {
	for _, attr := range el.Attr {
		if localName(attr.Key) == name {
			return true
		}
	}
	return false
}

func hasNonEmptyNSChild(parent *etree.Element, name, namespace string) bool {
	for _, child := range directChildren(parent, name) {
		if child.NamespaceURI() == namespace && strings.TrimSpace(collectText(child)) != "" {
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

func directChildren(parent *etree.Element, name string) []*etree.Element {
	var out []*etree.Element
	for _, child := range parent.ChildElements() {
		if localName(child.Tag) == name {
			out = append(out, child)
		}
	}
	return out
}

func directChild(parent *etree.Element, name string) *etree.Element {
	for _, child := range parent.ChildElements() {
		if localName(child.Tag) == name {
			return child
		}
	}
	return nil
}

func attrByLocal(el *etree.Element, name string) string {
	for _, attr := range el.Attr {
		if localName(attr.Key) == name {
			return attr.Value
		}
	}
	return ""
}

func attrByNamespace(el *etree.Element, namespace, name string) string {
	for _, attr := range el.Attr {
		if localName(attr.Key) == name && attr.NamespaceURI() == namespace {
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
