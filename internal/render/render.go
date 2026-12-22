// Package render turns the intermediate document model into an EPUB book.
//
// It decides how paragraphs become chapters, writes the XHTML fragments the
// EPUB writer packages, and keeps the page anchors that make a print page list
// work in a reflowed book. It does not know how the text was extracted.
package render

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/epub"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

// ErrNoText means the document has no extractable text: usually a scanned PDF
// that has not been through OCR yet.
var ErrNoText = errors.New("no extractable text")

// Options configures rendering.
type Options struct {
	// DefaultTitle is used when the document has no title of its own.
	DefaultTitle string
	// Now fixes the modification timestamp so output is reproducible. Zero
	// means "use the writer's default".
	Now time.Time
}

// Render produces the book the EPUB writer packages.
func Render(doc idm.Document, opts Options) (epub.Book, error) {
	paras := BuildParagraphs(doc)
	if len(paras) == 0 {
		return epub.Book{}, ErrNoText
	}

	title := titleOf(doc, opts)
	chapters := buildChapters(paras, title, doc.Outline)

	// A cover is a figure the figure detector flagged as the cover, or a
	// page-sized image on one of the first pages. Handing it to the writer as
	// a cover keeps it out of the reading flow and lets a reader show it as
	// the book's cover, rather than as a one-image chapter that some readers
	// render as a blank page followed by the first chapter.
	cover, ok := takeCover(&chapters, doc.Pages)
	if !ok {
		cover = nil
	}
	if len(chapters) == 0 {
		return epub.Book{}, ErrNoText
	}

	book := epub.Book{
		Cover: cover,
		Metadata: epub.Metadata{
			Title:     title,
			Authors:   doc.Meta.Authors,
			Language:  languageOf(doc),
			Publisher: doc.Meta.Publisher,
			Modified:  opts.Now,
		},
	}

	assets := &assets{}

	// A link to a printed page becomes a link to that page's anchor. Those
	// anchors live in whichever chapter holds the page, so the mapping is made
	// before any chapter is written.
	filenames := make([]string, len(chapters))
	pageFile := make(map[int]string, len(doc.Pages))
	for i, ch := range chapters {
		// The writer names chapter files by position, so the page list and
		// the nested section links can compute the same path here.
		filenames[i] = fmt.Sprintf("text/chapter-%03d.xhtml", i+1)
		for _, p := range ch.paras {
			if _, ok := pageFile[p.Page]; !ok {
				pageFile[p.Page] = filenames[i]
			}
		}
	}

	for i, ch := range chapters {
		filename := filenames[i]
		body, pages := chapterXHTML(ch, assets, filename, pageFile)

		book.Chapters = append(book.Chapters, epub.Chapter{
			Title:    ch.title,
			Body:     body,
			Sections: sectionLinks(ch.sections, filename),
		})

		for _, page := range pages {
			book.PageList = append(book.PageList, epub.PageTarget{
				Label: strconv.Itoa(page),
				Href:  filename + "#page-" + strconv.Itoa(page),
			})
		}
	}

	book.Images = assets.images
	return book, nil
}

// Cover detection: a cover is a page-sized image near the front of the
// document. The rules are geometric on purpose — a producer can put the cover
// on page two, add a publisher logo beside it, or print the title on the
// artwork with no text layer at all, and none of that is specific to one book.
const (
	// coverScanPages is how far into the book a cover may sit. A page-sized
	// image deeper in the document is a figure, not a cover.
	coverScanPages = 3
	// coverMinArea is the fraction of the page the cover image must cover.
	coverMinArea = 0.5
	// coverDecorMax is the largest fraction of the page another image on the
	// cover page may cover: a publisher mark, not a second illustration.
	coverDecorMax = 0.1
)

// takeCover removes the cover from the chapters and returns its image.
//
// A figure marked Cover by figure detection is authoritative on the first
// pages, even in a book with only one chapter; removing it drops a chapter
// left with nothing in it. Without that flag, a cover is a page-sized figure
// on one of the first pages. It may carry text — a cover's own title, read
// back by OCR because the artwork has no text layer, or a designed title —
// but only when that text sits on the figure. Text outside the figure means a
// title page beneath an illustration, which is content the reader should
// keep. A one-page image document still needs a chapter, so a cover is kept
// as chapter content when removing it would leave no paragraphs at all.
func takeCover(chapters *[]chapter, pages []idm.Page) (*epub.Cover, bool) {
	if len(*chapters) == 0 || len(pages) == 0 {
		return nil, false
	}
	if cover, found := takeFlaggedCover(chapters, len(pages)); found {
		// A flagged cover that was declined because the page is the book's
		// only content must not be retried by the geometric fallback, which
		// would still strip the page and leave the remaining chapters behind.
		return cover, cover != nil
	}
	if len(*chapters) < 2 || len((*chapters)[0].paras) == 0 {
		return nil, false
	}

	for _, number := range leadingPages((*chapters)[0].paras, len(pages), coverScanPages) {
		if cover, ok := coverOnPage(*chapters, pages[number-1], number); ok {
			(*chapters)[0].paras = withoutPage((*chapters)[0].paras, number)
			dropEmptyChapters(chapters)
			return cover, true
		}
	}
	return nil, false
}

// takeFlaggedCover removes the first Cover-flagged figure on a page in the
// cover scan range from whichever chapter holds it. The boolean reports
// whether such a candidate was found: a declined candidate returns a nil
// cover and true so the geometric fallback does not take it instead.
func takeFlaggedCover(chapters *[]chapter, pageCount int) (*epub.Cover, bool) {
	for _, c := range *chapters {
		for _, p := range c.paras {
			if p.Kind != idm.KindFigure || !p.Cover || p.Image == nil || len(p.Image.Data) == 0 {
				continue
			}
			if p.Page < 1 || p.Page > coverScanPages || p.Page > pageCount {
				continue
			}
			if !hasParagraphsOutsidePage(*chapters, p.Page) {
				return nil, true
			}

			// Chapters can share a page; the cover page leaves every chapter
			// together with its anchors and text.
			for i := range *chapters {
				(*chapters)[i].paras = withoutPage((*chapters)[i].paras, p.Page)
			}
			cover := &epub.Cover{Data: p.Image.Data, MediaType: p.Image.MediaType}
			dropEmptyChapters(chapters)
			return cover, true
		}
	}
	return nil, false
}

// hasParagraphsOutsidePage reports whether the book keeps any paragraph on a
// page other than one given page. A cover is only taken when reading content
// remains; a one-page image document keeps its figure in a chapter.
func hasParagraphsOutsidePage(chapters []chapter, page int) bool {
	for _, c := range chapters {
		for _, p := range c.paras {
			if p.Page != page {
				return true
			}
		}
	}
	return false
}

// dropEmptyChapters removes chapters whose content is now empty. The caller
// numbers chapter files afterwards, so page links and navigation follow the
// remaining chapters.
func dropEmptyChapters(chapters *[]chapter) {
	kept := make([]chapter, 0, len(*chapters))
	for _, c := range *chapters {
		if len(c.paras) > 0 {
			kept = append(kept, c)
		}
	}
	*chapters = kept
}

// leadingPages returns the first n distinct page numbers in reading order.
func leadingPages(paras []Paragraph, pageCount, n int) []int {
	seen := make(map[int]bool, n)
	var out []int
	for _, p := range paras {
		if p.Page < 1 || p.Page > pageCount || seen[p.Page] {
			continue
		}
		seen[p.Page] = true
		out = append(out, p.Page)
		if len(out) == n {
			break
		}
	}
	return out
}

// coverOnPage reports whether one page holds a cover, and returns it.
func coverOnPage(chapters []chapter, page idm.Page, number int) (*epub.Cover, bool) {
	figure := -1
	var text []Paragraph
	for i := range chapters[0].paras {
		p := &chapters[0].paras[i]
		if p.Page != number {
			continue
		}
		if p.Kind == idm.KindFigure && p.Image != nil && len(p.Image.Data) > 0 {
			if figure < 0 || p.Box.Area() > chapters[0].paras[figure].Box.Area() {
				figure = i
			}
			continue
		}
		text = append(text, *p)
	}
	if figure < 0 {
		return nil, false
	}

	cover := &chapters[0].paras[figure]
	pageArea := page.Width * page.Height
	if cover.Box.Area() < pageArea*coverMinArea {
		return nil, false
	}

	// Anything else drawn on the page must be small decoration.
	for i := range chapters[0].paras {
		p := &chapters[0].paras[i]
		if p.Page != number || i == figure || p.Kind != idm.KindFigure || p.Image == nil {
			continue
		}
		if p.Box.Area() > pageArea*coverDecorMax {
			return nil, false
		}
	}

	// Text on the page must sit on the cover itself. OCR boxes drift a little,
	// so allow a margin proportional to the figure.
	margin := math.Max(2, 0.02*math.Max(cover.Box.Width(), cover.Box.Height()))
	for _, t := range text {
		if !insideBox(t.Box, cover.Box, margin) {
			return nil, false
		}
	}

	return &epub.Cover{Data: cover.Image.Data, MediaType: cover.Image.MediaType}, true
}

// withoutPage removes every paragraph belonging to one page.
func withoutPage(paras []Paragraph, page int) []Paragraph {
	kept := make([]Paragraph, 0, len(paras))
	for _, p := range paras {
		if p.Page == page {
			continue
		}
		kept = append(kept, p)
	}
	return kept
}

// insideBox reports whether inner lies within outer, allowing a small margin
// for the box noise extraction produces around glyphs.
func insideBox(inner, outer idm.Rect, margin float64) bool {
	return inner.X0 >= outer.X0-margin && inner.X1 <= outer.X1+margin &&
		inner.Y0 >= outer.Y0-margin && inner.Y1 <= outer.Y1+margin
}

// footnote is one note in a chapter, with the id it is rendered under.
type footnote struct {
	index  int
	marker string
	page   int
	id     string
}

// chapterNotes finds the chapter's footnotes and numbers them.
func chapterNotes(paras []Paragraph) map[int]footnote {
	notes := make(map[int]footnote)
	n := 0
	for i := range paras {
		if paras[i].Kind != idm.KindFootnote {
			continue
		}
		n++
		marker, _ := footnoteMarker(&paras[i])
		notes[i] = footnote{
			index:  i,
			marker: marker,
			page:   paras[i].Page,
			id:     "fn-" + strconv.Itoa(n),
		}
	}
	return notes
}

// noteref is a link from a reference in the text to its note.
type noteref struct {
	marker string
	noteID string
	refID  string
}

// references is the chapter's resolved note links.
type references struct {
	// inline maps a paragraph index to the note its marker points at.
	inline map[int]*noteref
	// backlinks maps a note id to the anchor the backlink returns to.
	backlinks map[string]string
}

// chapterRefs links footnote references to their notes.
//
// A reference is a raised marker in the text on the same page as the note, in a
// paragraph before it. That is a narrow rule on purpose: a link that jumps to
// the wrong note is worse than no link, so anything ambiguous is left as plain
// superscript text.
func chapterRefs(paras []Paragraph, notes map[int]footnote) references {
	refs := references{inline: make(map[int]*noteref), backlinks: make(map[string]string)}

	used := make(map[string]bool, len(notes))
	for i := range paras {
		p := &paras[i]
		if p.Aside != nil {
			continue
		}
		if p.Kind != idm.KindParagraph || len(p.Spans) == 0 || spanText(p.Spans) != p.Text {
			continue
		}

		for _, span := range p.Spans {
			if !span.Super {
				continue
			}
			marker := strings.TrimSpace(span.Text)

			var match *footnote
			for _, note := range notes {
				if note.marker != marker || note.page != p.Page || note.index <= i || used[note.id] {
					continue
				}
				if match != nil {
					// Two candidates: leave it unlinked rather than guess.
					match = nil
					marker = ""
					break
				}
				n := note
				match = &n
			}
			if match == nil || marker == "" {
				continue
			}

			ref := &noteref{marker: marker, noteID: match.id, refID: "ref-" + match.id}
			refs.inline[i] = ref
			refs.backlinks[match.id] = ref.refID
			used[match.id] = true
			break
		}
	}

	return refs
}

// inlineXHTML renders a paragraph's text with its inline styling.
//
// The spans are used only when they reconstruct the text exactly: a mismatch
// means the styling no longer describes the paragraph, and plain text is
// better than markup that moves or loses a word.
func inlineXHTML(text string, spans []idm.Span, ref *noteref, resolve func(string) (string, bool)) string {
	if len(spans) == 0 || spanText(spans) != text {
		return escape(text)
	}

	var b strings.Builder
	for _, s := range spans {
		inner := escape(s.Text)
		if s.Mono {
			inner = "<code>" + inner + "</code>"
		}

		href := ""
		if s.Href != "" {
			if target, ok := resolve(s.Href); ok {
				href = target
			} else {
				// The destination is not in the book: keep the words and any
				// styling, drop only the link. A link to nowhere is worse than
				// plain text.
				if s.Super {
					b.WriteString("<sup>" + inner + "</sup>")
				} else if s.Sub {
					b.WriteString("<sub>" + inner + "</sub>")
				} else {
					b.WriteString(inner)
				}
				continue
			}
		}

		open := ""
		if href != "" {
			open = `<a href="` + escape(href) + `">`
		}

		switch {
		case s.Super && ref != nil && strings.TrimSpace(s.Text) == ref.marker:
			fmt.Fprintf(&b, `<a class="noteref" epub:type="noteref" role="doc-noteref" id="%s" href="#%s"><sup>%s</sup></a>`,
				ref.refID, ref.noteID, inner)
		case href != "" && s.Super:
			b.WriteString(open + "<sup>" + inner + "</sup></a>")
		case href != "" && s.Sub:
			b.WriteString(open + "<sub>" + inner + "</sub></a>")
		case href != "":
			b.WriteString(open + inner + "</a>")
		case s.Super:
			b.WriteString("<sup>")
			b.WriteString(inner)
			b.WriteString("</sup>")
		case s.Sub:
			b.WriteString("<sub>")
			b.WriteString(inner)
			b.WriteString("</sub>")
		case s.Bold:
			b.WriteString("<strong>")
			b.WriteString(inner)
			b.WriteString("</strong>")
		case s.Italic:
			b.WriteString("<em>")
			b.WriteString(inner)
			b.WriteString("</em>")
		default:
			b.WriteString(inner)
		}
	}
	return b.String()
}

// pageLinkResolver turns a page reference into a fragment link that works in
// the finished book.
//
// A reference is "#page-N", which render writes for every page that carries
// content. The anchor lives in the chapter that holds the page, so a link
// inside one chapter points at itself and a link to another chapter carries the
// file name. A page with no anchor — a blank page — has no destination, and the
// link falls back to plain text.
func pageLinkResolver(filename string, pageFile map[int]string) func(string) (string, bool) {
	return func(href string) (string, bool) {
		if !strings.HasPrefix(href, "#page-") {
			return href, true
		}
		n, err := strconv.Atoi(strings.TrimPrefix(href, "#page-"))
		if err != nil {
			return "", false
		}
		file, ok := pageFile[n]
		if !ok {
			return "", false
		}
		if file == filename {
			return href, true
		}
		// Chapter files live together in text/, so a link between them is
		// relative to that directory, not to the package root.
		return strings.TrimPrefix(file, "text/") + href, true
	}
}

// assets names and deduplicates figures. The same logo or background often
// appears on every page; embedding it once keeps the archive small.
type assets struct {
	names  map[string]string
	images []epub.Image
	// resolve maps a page link to its chapter file for the chapter being
	// written. chapterXHTML sets it so list helpers (contents, index) link
	// across chapters the same way paragraphs do. Nil means no resolution.
	resolve func(string) (string, bool)
}

func (a *assets) add(img *idm.Image) string {
	if a.names == nil {
		a.names = map[string]string{}
	}

	hash := sha256.Sum256(img.Data)
	key := hex.EncodeToString(hash[:])
	if name, ok := a.names[key]; ok {
		return name
	}

	name := fmt.Sprintf("fig-%03d%s", len(a.images)+1, imageExtension(img.MediaType))
	a.names[key] = name
	a.images = append(a.images, epub.Image{Name: name, Data: img.Data, MediaType: img.MediaType})
	return name
}

func imageExtension(mediaType string) string {
	switch mediaType {
	case "image/png":
		return ".png"
	case "image/gif":
		return ".gif"
	case "image/webp":
		return ".webp"
	case "image/svg+xml":
		return ".svg"
	default:
		return ".jpg"
	}
}

type chapter struct {
	title     string
	startPage int
	// startY is the top of the chapter within startPage. It is +Inf when the
	// bookmark has no position, meaning the chapter starts at the page top.
	startY float64
	paras  []Paragraph
	// sections are the nested outline entries inside this chapter, in order.
	sections []section
}

// section is a nested outline entry: it points inside the chapter rather than
// owning a file, which is what an EPUB nav allows.
type section struct {
	title     string
	anchor    string
	level     int
	startPage int
	startY    float64
}

// buildChapters splits at the highest heading level present, falling back to a
// single chapter when the document has no detectable heading structure.
//
// The fallback is one chapter rather than one per page on purpose: a table of
// contents listing "Page 1 … Page 300" is worse than no chapters at all, and
// the page list already provides page-level navigation.
func buildChapters(paras []Paragraph, title string, outline []idm.OutlineEntry) []chapter {
	// The document's own table of contents beats anything inferred from font
	// sizes, so it is used whenever it describes more than a single section.
	if fromOutline := chaptersFromOutline(paras, outline); len(fromOutline) > 0 {
		return fromOutline
	}

	if !hasHeadings(paras) {
		return []chapter{{title: title, paras: paras}}
	}

	top := 6
	for _, p := range paras {
		if p.Kind == idm.KindHeading && p.Level < top {
			top = p.Level
		}
	}

	var chapters []chapter
	for _, p := range paras {
		if p.Kind == idm.KindHeading && p.Level == top {
			chapters = append(chapters, chapter{title: p.Text})
		}
		if len(chapters) == 0 {
			chapters = append(chapters, chapter{title: "Front matter"})
		}
		chapters[len(chapters)-1].paras = append(chapters[len(chapters)-1].paras, p)
	}

	return chapters
}

// chaptersFromOutline splits the document at the top level of its bookmarks.
// It returns nil when the outline does not describe a structure worth using,
// so the size-based fallback can take over.
func chaptersFromOutline(paras []Paragraph, outline []idm.OutlineEntry) []chapter {
	starts := outlineStarts(outline)
	if len(starts) < 2 {
		return nil
	}

	chapters := make([]chapter, len(starts))
	for i, s := range starts {
		chapters[i] = chapter{title: s.Title, startPage: s.Page, startY: startY(s)}
	}

	locateUnpositioned(chapters, paras)
	assignSections(chapters, outline, starts, paras)

	// A paragraph belongs to the last chapter that starts at or before it. The
	// comparison is by position, not just page, because sections routinely
	// share a page.
	var frontMatter []Paragraph
	for _, p := range paras {
		index := -1
		for i := len(chapters) - 1; i >= 0; i-- {
			c := chapters[i]
			if p.Page > c.startPage {
				index = i
			} else if p.Page == c.startPage && p.Box.Y1 <= c.startY+2 {
				index = i
			}
			if index >= 0 {
				break
			}
		}
		if index < 0 {
			frontMatter = append(frontMatter, p)
			continue
		}
		chapters[index].paras = append(chapters[index].paras, p)
	}

	// A chapter's opening art is drawn above its title, and a bookmark points
	// at the title: without this, a novel's banner and illustration land at the
	// end of the previous chapter, which for the first chapter means the cover.
	pullOpeningFigures(&frontMatter, chapters)

	var out []chapter
	if len(frontMatter) > 0 {
		out = append(out, chapter{title: "Front matter", paras: frontMatter})
	}
	for _, c := range chapters {
		// A bookmark can point at a page with nothing on it; an empty chapter
		// in the table of contents is worse than a missing one.
		if len(c.paras) > 0 {
			out = append(out, c)
		}
	}

	if len(out) == 0 {
		return nil
	}
	return out
}

// pullOpeningFigures moves figures that sit above a chapter's first heading on
// the chapter's start page into that chapter.
//
// The figures are already in the previous chapter's list because the bookmark
// points at the heading and they are above it. They are only moved when the
// previous chapter has no other content on that page: if it continues onto the
// page, a figure above the heading belongs to its ending, not to the chapter
// that starts below.
func pullOpeningFigures(frontMatter *[]Paragraph, chapters []chapter) {
	if len(chapters) == 0 {
		return
	}

	move := func(prev *[]Paragraph, c *chapter) {
		if len(*prev) == 0 || math.IsInf(c.startY, 1) {
			return
		}

		var figures, text []Paragraph
		for _, p := range *prev {
			if p.Page != c.startPage {
				continue
			}
			if p.Kind == idm.KindFigure {
				figures = append(figures, p)
			} else {
				text = append(text, p)
			}
		}
		if len(figures) == 0 || len(text) > 0 {
			return
		}

		kept := make([]Paragraph, 0, len(*prev)-len(figures))
		for _, p := range *prev {
			if p.Page == c.startPage && p.Kind == idm.KindFigure {
				continue
			}
			kept = append(kept, p)
		}
		*prev = kept

		opening := make([]Paragraph, 0, len(figures)+len(c.paras))
		opening = append(opening, figures...)
		c.paras = append(opening, c.paras...)
	}

	move(frontMatter, &chapters[0])
	for i := 1; i < len(chapters); i++ {
		move(&chapters[i-1].paras, &chapters[i])
	}
}

// assignSections attaches outline entries below the chapter level to the
// chapter they fall inside, as nested sections.
//
// Sections do not own files: they are anchors inside the chapter's XHTML, and
// nesting them in the navigation is how a reader sees the document's real
// depth. The LLM book carries 109 outline entries in 16 chapters; without
// sections, 93 of them were invisible.
func assignSections(chapters []chapter, outline []idm.OutlineEntry, starts []idm.OutlineEntry, paras []Paragraph) {
	chapterLevel := starts[0].Level

	// Chapter positions by title, consumed in outline order. A bookmark with
	// no position — the CV's whole outline is like this — is placed by
	// locating its title in the text, exactly as chapters are. Without that,
	// every positionless section lands at the top of its page and collects
	// under whichever chapter happens to start there.
	available := map[string][]position{}
	for _, c := range chapters {
		available[c.title] = append(available[c.title], position{page: c.startPage, y: c.startY})
	}

	prevPage, prevY := 0, math.Inf(1)

	for _, e := range outline {
		if e.Page <= 0 {
			continue
		}

		located := e
		switch {
		case e.Y > 0:
			// The bookmark carries its own position.
		case e.Level <= chapterLevel:
			if positions := available[e.Title]; len(positions) > 0 {
				located.Page, located.Y = positions[0].page, positions[0].y
				available[e.Title] = positions[1:]
			} else if page, y, ok := findTitle(paras, e.Title, prevPage, prevY); ok {
				located.Page, located.Y = page, y
			} else if prevPage > 0 {
				located.Page, located.Y = prevPage, prevY
			}
		default:
			if page, y, ok := findTitle(paras, e.Title, prevPage, prevY); ok {
				located.Page, located.Y = page, y
			} else if prevPage > 0 {
				// A title that extraction split across lines ("Level 5
				// Pearson BTEC HND in Computing" is wrapped in the CV) cannot
				// be matched as one paragraph. It still belongs with the
				// entry before it, which is where the outline put it.
				located.Page, located.Y = prevPage, prevY
			}
		}

		prevPage, prevY = located.Page, startY(located)

		if e.Level <= chapterLevel {
			continue
		}

		owner := sectionOwner(chapters, located)
		if owner < 0 {
			continue
		}

		chapters[owner].sections = append(chapters[owner].sections, section{
			title:     e.Title,
			anchor:    sectionAnchor(len(chapters[owner].sections) + 1),
			level:     e.Level,
			startPage: located.Page,
			startY:    startY(located),
		})
	}
}

// position is a located place in the text.
type position struct {
	page int
	y    float64
}

// sectionOwner finds the chapter a nested entry belongs to.
//
// An entry with a position belongs to the last chapter that starts at or
// before it. An entry without a position marks its page's top, which is the
// first chapter starting on that page — not the last one, which starts lower
// down. A positionless entry on a page with no chapter of its own belongs to
// the last chapter that started before it.
func sectionOwner(chapters []chapter, e idm.OutlineEntry) int {
	if math.IsInf(startY(e), 1) {
		for i, c := range chapters {
			if c.startPage == e.Page {
				return i
			}
		}
		for i := len(chapters) - 1; i >= 0; i-- {
			if chapters[i].startPage < e.Page {
				return i
			}
		}
		return -1
	}

	for i := len(chapters) - 1; i >= 0; i-- {
		c := chapters[i]
		if e.Page > c.startPage || (e.Page == c.startPage && startY(e) <= c.startY+2) {
			return i
		}
	}
	return -1
}

// sectionAnchor is a stable id for a section within its chapter.
func sectionAnchor(n int) string { return fmt.Sprintf("sec-%02d", n) }

// sectionAnchorHTML emits the anchor element at the position a section begins.
// It is inserted before the first paragraph at or below the section start.
func sectionAnchorHTML(sec section) string {
	return fmt.Sprintf(`<span id="%s"></span>`, sec.anchor)
}

// sectionLinks turns a chapter's sections into navigation entries. The href
// points inside the chapter file, which is where the anchor was emitted.
func sectionLinks(sections []section, filename string) []epub.Section {
	if len(sections) == 0 {
		return nil
	}
	out := make([]epub.Section, len(sections))
	for i, sec := range sections {
		out[i] = epub.Section{
			Title: sec.title,
			Href:  filename + "#" + sec.anchor,
			Level: sec.level,
		}
	}
	return out
}

// outlineStarts picks the level of the outline that describes the document's
// structure.
//
// The shallowest level with at least two usable entries wins. A résumé has a
// single level-1 entry and seven level-2 sections, so using level 1 blindly
// produced one chapter for a document with a real table of contents.
func outlineStarts(outline []idm.OutlineEntry) []idm.OutlineEntry {
	byLevel := map[int][]idm.OutlineEntry{}
	var levels []int

	for _, e := range outline {
		if e.Page <= 0 {
			continue
		}
		if _, seen := byLevel[e.Level]; !seen {
			levels = append(levels, e.Level)
		}
		byLevel[e.Level] = append(byLevel[e.Level], e)
	}
	sort.Ints(levels)

	for _, level := range levels {
		if starts := sortAndDedupe(byLevel[level]); len(starts) >= 2 {
			return starts
		}
	}
	return nil
}

// sortAndDedupe orders entries by page then top-down, dropping entries that
// point at the same position.
func sortAndDedupe(entries []idm.OutlineEntry) []idm.OutlineEntry {
	sorted := append([]idm.OutlineEntry(nil), entries...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Page != sorted[j].Page {
			return sorted[i].Page < sorted[j].Page
		}
		return startY(sorted[i]) > startY(sorted[j])
	})

	// Entries without a position are kept: they are distinct sections that
	// will be located by title later. Dropping them here collapsed a résumé's
	// seven sections into one chapter.
	out := sorted[:0]
	lastPage := -1
	lastY := 0.0
	for _, e := range sorted {
		y := startY(e)
		if e.Page == lastPage && y == lastY && !math.IsInf(y, 1) {
			continue
		}
		lastPage, lastY = e.Page, y
		out = append(out, e)
	}
	return out
}

// locateUnpositioned gives a position to chapters whose bookmark points at a
// page without a vertical destination.
//
// Many producers write /Fit destinations, which carry no y at all — the résumé
// in the corpus has thirteen bookmarks on two pages and not one position. The
// bookmark title is still in the text, so the heading is found by name and its
// position is used instead.
func locateUnpositioned(chapters []chapter, paras []Paragraph) {
	prevPage := 0
	prevY := math.Inf(1)

	for i := range chapters {
		c := &chapters[i]

		if !math.IsInf(c.startY, 1) {
			prevPage, prevY = c.startPage, c.startY
			continue
		}

		page, y, ok := findTitle(paras, c.title, prevPage, prevY)
		if !ok {
			continue
		}
		c.startPage, c.startY = page, y
		prevPage, prevY = page, y
	}
}

// findTitle returns the position of the first paragraph at or after the given
// point whose text matches the bookmark title.
func findTitle(paras []Paragraph, title string, afterPage int, afterY float64) (int, float64, bool) {
	want := normalizeTitle(title)
	if want == "" {
		return 0, 0, false
	}

	for _, p := range paras {
		if p.Page < afterPage {
			continue
		}
		if p.Page == afterPage && p.Box.Y1 > afterY {
			continue
		}

		got := normalizeTitle(p.Text)
		if got == want || strings.HasPrefix(got, want+" ") || strings.HasPrefix(got, want+":") {
			return p.Page, p.Box.Y1, true
		}
	}

	return 0, 0, false
}

func normalizeTitle(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(s))), " ")
}

// startY is where a chapter begins on its page. A bookmark without a position
// starts at the top, which sorts first and contains everything on the page.
func startY(entry idm.OutlineEntry) float64 {
	if entry.Y <= 0 {
		return math.Inf(1)
	}
	return entry.Y
}

func hasHeadings(paras []Paragraph) bool {
	for _, p := range paras {
		if p.Kind == idm.KindHeading {
			return true
		}
	}
	return false
}

// ParagraphText joins grouped paragraphs the way a reader reads them: in
// order, separated by a single space. Code keeps its own line breaks.
func ParagraphText(paras []Paragraph) string {
	var b strings.Builder
	for _, p := range paras {
		text := p.Text
		switch p.Kind {
		case idm.KindTable:
			if p.Table != nil {
				// A table's words live in its grid, not in Text. Measurement
				// must see them: otherwise ground truth counts every recovered
				// cell as lost text and the score describes a book nobody gets.
				text = tableText(p.Table)
			}
		case idm.KindFigure:
			if p.Alt != "" {
				// A figure's labels live in the image and in its alt text, not
				// in the caption. Measurement must see them for the same reason
				// table cells are counted: they are text the reader still gets.
				if strings.TrimSpace(text) == "" {
					text = p.Alt
				} else {
					text = text + " " + p.Alt
				}
			}
		case idm.KindCode:
			// Code keeps its verbatim lines, then each annotation on its own
			// line in slice order.
			if len(p.Annotations) > 0 {
				var c strings.Builder
				c.WriteString(text)
				for _, a := range p.Annotations {
					c.WriteByte('\n')
					c.WriteString(a.Text)
				}
				text = c.String()
			}
		case idm.KindEquation:
			// The placeholder alt text is markup, not source text; any other
			// alt text was recovered and counts.
			if p.Alt != "Equation" {
				text = p.Alt
			} else {
				text = ""
			}
		case idm.KindTOCEntry, idm.KindIndexEntry:
			text = p.Text
		default:
			if isTitleAside(p.Aside) {
				text = p.Text
			}
		}
		if text == "" {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(text)
	}
	return b.String()
}

// tableText flattens a grid in reading order: rows top to bottom, cells left
// to right.
func tableText(grid *idm.TableGrid) string {
	var b strings.Builder
	for _, row := range grid.Cells {
		for _, cell := range row {
			if cell == "" {
				continue
			}
			if b.Len() > 0 {
				b.WriteByte(' ')
			}
			b.WriteString(cell)
		}
	}
	return b.String()
}

// chapterXHTML renders the body fragment and reports which pages got anchors.
func chapterXHTML(ch chapter, assets *assets, filename string, pageFile map[int]string) (string, []int) {
	var (
		b        strings.Builder
		pages    []int
		lastPage int
	)

	// Sections are emitted in reading order: page ascending, and top of page
	// first within a page. A section without a position starts at its page's
	// top, which is the paragraph order's first match.
	sections := append([]section(nil), ch.sections...)
	sort.SliceStable(sections, func(i, j int) bool {
		if sections[i].startPage != sections[j].startPage {
			return sections[i].startPage < sections[j].startPage
		}
		return sections[i].startY > sections[j].startY
	})
	next := 0

	notes := chapterNotes(ch.paras)
	refs := chapterRefs(ch.paras, notes)
	resolve := pageLinkResolver(filename, pageFile)
	assets.resolve = resolve

	// One aside stays open across its members, including across page breaks:
	// the page anchor is emitted inside it. It closes on an ID change, on a
	// nil Aside, and at chapter end.
	openAsideID := ""
	hasAside := false
	openAside := func(a *idm.Aside) {
		if hasAside && (a == nil || a.ID != openAsideID) {
			b.WriteString(asideClose())
			hasAside = false
			openAsideID = ""
		}
		if a != nil && !hasAside {
			b.WriteString(asideOpen(a))
			hasAside = true
			openAsideID = a.ID
		}
	}
	closeAside := func() {
		if hasAside {
			b.WriteString(asideClose())
			hasAside = false
			openAsideID = ""
		}
	}
	emitPage := func(page int) {
		if page == lastPage {
			return
		}
		// The anchor is empty so it does not disturb the flow, but it
		// carries the printed page number for the page list.
		fmt.Fprintf(&b, `<span id="page-%d" role="doc-pagebreak" epub:type="pagebreak" aria-label="%d"></span>`+"\n",
			page, page)
		pages = append(pages, page)
		lastPage = page
	}
	emitSections := func(p Paragraph) {
		for next < len(sections) && sectionStartsAt(sections[next], p) {
			b.WriteString(sectionAnchorHTML(sections[next]))
			b.WriteByte('\n')
			next++
		}
	}

	for i := 0; i < len(ch.paras); {
		p := ch.paras[i]

		// Printed contents and index entries render as one list per page:
		// a page change flushes the run so every page keeps its own list,
		// its anchor and its page-list entry.
		if p.Kind == idm.KindTOCEntry || p.Kind == idm.KindIndexEntry {
			// The aside boundary comes before any section anchor due at this
			// paragraph, so an anchor for the paragraph after an aside never
			// lands inside the previous aside.
			openAside(p.Aside)
			emitSections(p)
			j := i + 1
			for j < len(ch.paras) {
				q := ch.paras[j]
				if q.Kind != p.Kind || q.Page != p.Page || asideKey(q.Aside) != asideKey(p.Aside) {
					break
				}
				if next < len(sections) && sectionStartsAt(sections[next], q) {
					break
				}
				j++
			}
			emitPage(p.Page)
			if p.Kind == idm.KindTOCEntry {
				b.WriteString(tocXHTML(ch.paras[i:j], assets))
			} else {
				b.WriteString(indexXHTML(ch.paras[i:j], assets))
			}
			i = j
			continue
		}

		// A run of bulleted list items, in body text or one aside, is one <ul>.
		// The run stops at a page or aside boundary or a section anchor so
		// page anchors stay outside the list and no <span> is a direct child
		// of <ul>.
		if p.ListItem != nil {
			openAside(p.Aside)
			emitSections(p)
			j := i + 1
			for j < len(ch.paras) {
				q := ch.paras[j]
				if q.ListItem == nil || q.Page != p.Page || asideKey(q.Aside) != asideKey(p.Aside) {
					break
				}
				if next < len(sections) && sectionStartsAt(sections[next], q) {
					break
				}
				j++
			}
			emitPage(p.Page)
			b.WriteString(listXHTML(ch.paras[i:j], refs.inline, i, resolve))
			i = j
			continue
		}

		openAside(p.Aside)
		emitSections(p)
		emitPage(p.Page)

		switch {
		case p.Aside != nil && p.Aside.Role == "title":
			fmt.Fprintf(&b, "<p class=\"aside-title\">%s</p>\n",
				inlineXHTML(p.Text, p.Spans, refs.inline[i], resolve))
		case p.Kind == idm.KindFootnote && notes[i].id != "":
			note := notes[i]
			fmt.Fprintf(&b, "<aside class=\"footnote\" epub:type=\"footnote\" role=\"doc-footnote\" id=\"%s\">\n<p>", note.id)
			b.WriteString(inlineXHTML(p.Text, p.Spans, nil, resolve))
			if ref := refs.backlinks[note.id]; ref != "" {
				fmt.Fprintf(&b, ` <a class="backlink" href="#%s" aria-label="Back to text">↩</a>`, ref)
			}
			b.WriteString("</p>\n</aside>\n")
		case p.Kind == idm.KindHeading:
			fmt.Fprintf(&b, "<h%d>%s</h%d>\n", p.Level, escape(p.Text), p.Level)
		case p.Kind == idm.KindCode:
			b.WriteString("<pre><code>")
			b.WriteString(escapeCode(p.Text))
			b.WriteString("</code></pre>")
			b.WriteString(annotationsXHTML(p.Annotations))
			b.WriteByte('\n')
		case p.Kind == idm.KindTable && p.Table != nil:
			b.WriteString(tableXHTML(p.Table))
		case p.Kind == idm.KindFigure && p.Image != nil:
			b.WriteString(figureXHTML(p, assets, resolve))
		case p.Kind == idm.KindFigure:
			// A figure without an image is skipped; i still advances below.
		case p.Kind == idm.KindEquation && p.Image != nil:
			b.WriteString(equationXHTML(p, assets))
		case p.Kind == idm.KindEquation:
			// An equation without an image is skipped; i still advances below.
		default:
			fmt.Fprintf(&b, "<p>%s</p>\n", inlineXHTML(p.Text, p.Spans, refs.inline[i], resolve))
		}
		i++
	}
	closeAside()

	// A section whose page holds no paragraph still needs its anchor, or the
	// navigation link would dangle and the writer would reject the book.
	for ; next < len(sections); next++ {
		b.WriteString(sectionAnchorHTML(sections[next]))
		b.WriteByte('\n')
	}

	return b.String(), pages
}

// sectionStartsAt reports whether a paragraph is the first one at or after the
// section's position. Positionless sections start at their page's top.
// figureXHTML renders one figure with its alternative text and caption. A
// figure without caption is one image; a caption uses inline spans when they
// reconstruct its text exactly, like a paragraph's inline styling.
func figureXHTML(p Paragraph, assets *assets, resolve func(string) (string, bool)) string {
	var b strings.Builder
	fmt.Fprintf(&b, `<figure><img src="../images/%s" alt="%s"/>`, assets.add(p.Image), escape(p.Alt))
	if p.Text != "" {
		fmt.Fprintf(&b, `<figcaption>%s</figcaption>`, inlineXHTML(p.Text, p.Spans, nil, resolve))
	}
	b.WriteString("</figure>\n")
	return b.String()
}

func sectionStartsAt(sec section, p Paragraph) bool {
	if p.Page > sec.startPage {
		return true
	}
	return p.Page == sec.startPage && p.Box.Y1 <= sec.startY+2
}

func titleOf(doc idm.Document, opts Options) string {
	switch {
	case doc.Meta.Title != "":
		return doc.Meta.Title
	case opts.DefaultTitle != "":
		return opts.DefaultTitle
	case doc.Meta.SourceName != "":
		return strings.TrimSuffix(doc.Meta.SourceName, ".pdf")
	default:
		return "Untitled"
	}
}

func languageOf(doc idm.Document) string {
	if doc.Meta.Language != "" {
		return doc.Meta.Language
	}
	return "en"
}

// escape makes text safe for XHTML. encoding/xml also replaces invalid runes,
// which PDF text extraction does occasionally produce.
// tableXHTML renders a recovered grid. Header detection is left to the
// reading system: a plain grid with first-row scope is the honest markup for
// a table whose header row we did not verify.
func tableXHTML(grid *idm.TableGrid) string {
	var b strings.Builder
	b.WriteString("<table>\n")
	for _, row := range grid.Cells {
		b.WriteString("<tr>")
		for _, cell := range row {
			fmt.Fprintf(&b, "<td>%s</td>", escape(cell))
		}
		b.WriteString("</tr>\n")
	}
	b.WriteString("</table>\n")
	return b.String()
}

func escape(s string) string {
	var b strings.Builder
	if err := xml.EscapeText(&b, []byte(s)); err != nil {
		return ""
	}
	return b.String()
}

// escapeCode makes verbatim code safe for XHTML while preserving its bytes:
// only markup characters are escaped, newlines and tabs stay literal, carriage
// returns are emitted as character references, and XML-illegal runes become
// U+FFFD so the finished chapter is parseable.
func escapeCode(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '\r':
			b.WriteString("&#xD;")
		case '\n', '\t':
			b.WriteRune(r)
		default:
			if xmlChar(r) {
				b.WriteRune(r)
			} else {
				b.WriteRune('\uFFFD')
			}
		}
	}
	return b.String()
}

// xmlChar reports whether r is allowed by XML 1.0's Char production.
func xmlChar(r rune) bool {
	return r == '\t' || r == '\n' || r == '\r' ||
		(r >= 0x20 && r <= 0xD7FF) ||
		(r >= 0xE000 && r <= 0xFFFD) ||
		(r >= 0x10000 && r <= 0x10FFFF)
}
