package extract

import (
	"math"
	"strings"
	"unicode"

	"github.com/klippa-app/go-pdfium/responses"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

// line is one visual line of text after assembling its characters.
type line struct {
	text       string
	box        idm.Rect
	fontSize   float64
	confidence float64
	// mono, emSize and advance come from the page's glyph metrics. They stay
	// zero when the page has no metrics, leaving the ink-only path unchanged.
	mono    bool
	emSize  float64
	advance float64
	// words are the line's word boxes, in order. They are what table detection
	// and footnote finding need; the line text is a convenience for readers.
	words []word
	// styled carries every character of the line with its inline style, when
	// the line has any styling at all. It is what links and superscripts are
	// built from: the characters keep their exact spacing, so a styled run can
	// split a word without moving a space.
	styled []styledPiece
}

// styledPiece is one character with its box and whether it is raised or
// lowered.
type styledPiece struct {
	text  string
	box   idm.Rect
	super bool
	sub   bool
	mono  bool
}

type word struct {
	text string
	box  idm.Rect
}

// piece is one character with its box and, when the page carries them, its
// glyph metrics.
type piece struct {
	text    string
	box     idm.Rect
	metrics *charMetrics
	// redundant marks a synthetic space inserted directly before a real space
	// glyph. It stays in the measurement sequence so baseline and FontSize
	// match the base, but is omitted from styled output.
	redundant bool
}

// lineInfo is the per-candidate-line glyph data computed once before word
// breaks and spacing reconstruction change the piece sequence.
type lineInfo struct {
	emSize float64
	mono   bool
}

// buildLines groups characters into lines.
//
// Characters are used rather than PDFium's rect grouping: the rect mode
// corrupts text on real documents (it turned "The long road bent" into
// "The long roa d bh d" on a CUPS-generated PDF), while the character list is
// exact.
//
// PDFium already decides where lines break and marks them with newline
// characters, so that is the primary signal. Geometry is only used for two
// things: separating columns inside a line, and clustering when a document
// emits no newline markers at all.
func buildLines(chars []*responses.GetPageTextStructuredChar) []line {
	return buildLinesWithMetrics(chars, nil)
}

// buildLinesWithMetrics is buildLines with the page's per-character glyph
// metrics, aligned by index with chars. A nil or short metrics slice keeps the
// old ink geometry exactly; the one deliberate difference from the base is
// that a synthetic break before a real space glyph no longer drops spans.
func buildLinesWithMetrics(chars []*responses.GetPageTextStructuredChar, metrics []charMetrics) []line {
	if len(metrics) != len(chars) {
		metrics = nil
	}
	runs, sawNewline := splitRuns(chars, metrics)
	if len(runs) == 0 {
		return nil
	}

	if !sawNewline {
		return clusterByBaseline(flatten(runs))
	}

	var lines []line
	for _, run := range runs {
		lines = append(lines, splitRunByGap(run)...)
	}
	return lines
}

// splitRuns divides the character stream at newline markers. metrics is nil or
// the same length as chars; an accepted character keeps the pointer to its
// own index so later steps can read its font and origin.
func splitRuns(chars []*responses.GetPageTextStructuredChar, metrics []charMetrics) ([][]piece, bool) {
	var (
		runs       [][]piece
		current    []piece
		sawNewline bool
	)

	for i, c := range chars {
		if c == nil || c.Text == "" {
			continue
		}
		if isNewline(c.Text) {
			sawNewline = true
			if len(current) > 0 {
				runs = append(runs, current)
				current = nil
			}
			continue
		}

		box := rectOf(c)
		if !box.Valid() {
			continue
		}
		p := piece{text: c.Text, box: box}
		if metrics != nil {
			p.metrics = &metrics[i]
		}
		current = append(current, p)
	}

	if len(current) > 0 {
		runs = append(runs, current)
	}
	return runs, sawNewline
}

// splitRunByGap separates columns that PDFium reports as one line. A justified
// word space is a few points; a gutter is tens of points. With a trusted em
// size the threshold is two ems, because ink height varies with the glyphs a
// line happens to contain.
func splitRunByGap(run []piece) []line {
	if len(run) == 0 {
		return nil
	}
	info := infoForPieces(run)
	if len(run) > 1 {
		if at, ok := gapSplitIndex(run, info.emSize); ok {
			left := splitRunByGap(run[:at])
			right := splitRunByGap(run[at:])
			return append(left, right...)
		}
	}
	return appendLine(nil, joinPiecesWithInfo(run, info))
}

// gapSplitIndex finds the first gap that separates two candidate lines. A
// mixed-size run whose whole-run em size is untrusted is judged per side, so
// each candidate line is measured with its own cap height and em size before
// the gap threshold is applied.
func gapSplitIndex(run []piece, emSize float64) (int, bool) {
	if emSize > 0 {
		for i := 1; i < len(run); i++ {
			if gapSplits(run[i-1].box.HorizontalGap(run[i].box), pairHeight(run[i-1], run[i]), emSize) {
				return i, true
			}
		}
		return 0, false
	}

	if !hasPieceMetrics(run) {
		for i := 1; i < len(run); i++ {
			if gapSplits(run[i-1].box.HorizontalGap(run[i].box), pairHeight(run[i-1], run[i]), 0) {
				return i, true
			}
		}
		return 0, false
	}

	// The prefix/suffix EmSize scan repeats work per gap on an untrusted
	// mixed-size run. Real lines are short (the longest llm block is ~120
	// chars); this is left simple rather than cached until a long-line corpus
	// makes it measurable.
	trusted := make([]bool, len(run))
	for i := 1; i < len(run); i++ {
		gap := run[i-1].box.HorizontalGap(run[i].box)
		leftEm := pieceEmSize(run[:i])
		rightEm := pieceEmSize(run[i:])
		if leftEm > 0 && rightEm > 0 {
			trusted[i] = true
			if gap > 0 && gap > 2*math.Min(leftEm, rightEm) {
				return i, true
			}
		}
	}

	// No trusted split won. Apply the legacy ink rule only at gaps that trusted
	// metrics did not decide; a trusted no-split is final in that direction.
	for i := 1; i < len(run); i++ {
		if trusted[i] {
			continue
		}
		if gapSplits(run[i-1].box.HorizontalGap(run[i].box), pairHeight(run[i-1], run[i]), 0) {
			return i, true
		}
	}
	return 0, false
}

func pairHeight(a, b piece) float64 {
	return math.Max(a.box.Height(), b.box.Height())
}

func hasPieceMetrics(pieces []piece) bool {
	for _, p := range pieces {
		if p.metrics != nil {
			return true
		}
	}
	return false
}

func pieceEmSize(pieces []piece) float64 {
	return lineEmSize(pieces, capHeight(pieces, piecesBox(pieces)))
}

// gapSplits reports whether a horizontal gap separates columns rather than
// glyphs of one line. Metrics, when trusted, replace the ink-height threshold
// with a single em-size threshold; otherwise the old rule stays.
func gapSplits(gap, height, emSize float64) bool {
	if emSize > 0 {
		return gap > 2*emSize
	}
	return height > 0 && gap > 2*height
}

// clusterByBaseline groups characters by their baseline, then lets each
// baseline line apply the gap rule with its own cap height and em size. The
// fallback for documents where PDFium emits no newline markers.
func clusterByBaseline(pieces []piece) []line {
	if len(pieces) == 0 {
		return nil
	}

	var (
		lines []line
		cur   []piece
	)
	flush := func() {
		if len(cur) > 0 {
			lines = append(lines, splitRunByGap(cur)...)
			cur = nil
		}
	}

	for _, p := range pieces {
		if len(cur) == 0 {
			cur = append(cur, p)
			continue
		}

		last := cur[len(cur)-1]
		height := pairHeight(last, p)

		// The window is generous because a closing quote sits most of a line
		// height above the baseline while a descender sits below it.
		sameBaseline := math.Abs(p.box.Y0-last.box.Y0) <= 0.8*height
		if sameBaseline {
			cur = append(cur, p)
			continue
		}

		flush()
		cur = []piece{p}
	}
	flush()

	return lines
}

func flatten(runs [][]piece) []piece {
	n := 0
	for _, r := range runs {
		n += len(r)
	}

	out := make([]piece, 0, n)
	for _, r := range runs {
		out = append(out, r...)
	}
	return out
}

// infoForPieces computes the per-line glyph data once. The raw cap height
// before synthetic word-break spaces are inserted is used only to trust or
// reject the rendered em size; the line's FontSize and baseline are measured
// later on the same piece sequence the base code used.
func infoForPieces(pieces []piece) lineInfo {
	mono := lineMono(pieces)
	box := piecesBox(pieces)
	rawCapHeight := 0.0
	if mono {
		if baseline, ok := baselineOf(pieces); ok {
			rawCapHeight = legacyCapHeight(pieces, baseline, box)
		} else {
			rawCapHeight = box.Height()
		}
	} else {
		rawCapHeight = capHeight(pieces, box)
	}
	return lineInfo{
		emSize: lineEmSize(pieces, rawCapHeight),
		mono:   mono,
	}
}

// joinPieces assembles a line's characters and inserts the spaces a PDF relies
// on positioning to show instead of space glyphs.
func joinPieces(pieces []piece) line {
	if len(pieces) == 0 {
		return line{}
	}
	return joinPiecesWithInfo(pieces, infoForPieces(pieces))
}

func joinPiecesWithInfo(raw []piece, info lineInfo) line {
	mono := info.mono
	var (
		pieces  []piece
		measure []piece
	)
	if mono {
		pieces = withWordBreaks(raw, info.emSize)
		if len(pieces) == 0 {
			return line{}
		}
		advance := lineAdvance(pieces, info.emSize)
		pieces = monoSpacedPieces(pieces, advance)
		if len(pieces) == 0 {
			return line{}
		}
		measure = pieces
		return buildLine(pieces, measure, info, advance)
	}

	// The measurement sequence always uses the base word-break rule so
	// baseline and FontSize match the base in both metrics and fallback
	// builds. Metrics change only the displayed breaks and text.
	measure = splitWords(raw)
	if info.emSize > 0 {
		pieces = splitWordsWithMetrics(raw, info.emSize)
	} else {
		pieces = measure
	}
	if len(pieces) == 0 || len(measure) == 0 {
		return line{}
	}
	return buildLine(pieces, measure, info, 0)
}

func buildLine(pieces, measure []piece, info lineInfo, advance float64) line {
	mono := info.mono
	box := piecesBox(measure)
	baseline, haveBaseline := baselineOf(measure)
	size := capHeight(measure, box)
	styleSize := size
	if haveBaseline {
		if legacy := legacyCapHeight(measure, baseline, box); legacy > 0 {
			styleSize = legacy
		}
	}
	if mono && haveBaseline {
		// Code keeps its legacy ink-height size; inline-math cleaning is for
		// prose lines, not monospace listings.
		size = styleSize
	}
	if !mono && info.emSize > 0 {
		// The metrics gap threshold can keep a leading or trailing space glyph
		// attached; the base split it off, so the block's box must not include
		// it. FontSize and baseline above still use the full base sequence.
		box = piecesBox(trimEdgeSpaces(measure))
	}

	var b strings.Builder
	for _, p := range pieces {
		b.WriteString(p.text)
	}

	text := b.String()
	if !mono {
		text = strings.Join(strings.Fields(text), " ")
	}
	if text == "" {
		return line{}
	}

	// Line text is trimmed, so edge space glyphs cannot belong to styled
	// runs: keeping them would make span text differ from the line text and
	// drop otherwise valid styling (for example a subscripted caption).
	pieces = trimEdgeSpaces(pieces)
	// Styles are inferred with the legacy ink-height size, as before; the
	// measured capHeight is what FontSize and layout consumers use.
	super, sub := pieceStyles(pieces, styleSize, baseline)

	styled := make([]styledPiece, 0, len(pieces))
	for i, p := range pieces {
		if p.redundant {
			continue
		}
		pieceMono := p.metrics != nil && p.metrics.mono
		if mono && isSpace(p.text) {
			pieceMono = true
		}
		styled = append(styled, styledPiece{
			text:  p.text,
			box:   p.box,
			super: super[i],
			sub:   sub[i],
			mono:  pieceMono,
		})
	}

	return line{
		text:       text,
		box:        box,
		fontSize:   size,
		confidence: 1,
		mono:       mono,
		emSize:     info.emSize,
		advance:    advance,
		words:      wordBoxes(pieces),
		styled:     styled,
	}
}

// trimEdgeSpaces returns pieces without leading or trailing space pieces.
func trimEdgeSpaces(pieces []piece) []piece {
	start, end := 0, len(pieces)
	for start < end && isSpace(pieces[start].text) {
		start++
	}
	for end > start && isSpace(pieces[end-1].text) {
		end--
	}
	return pieces[start:end]
}

// piecesBox is the union of the pieces' ink boxes.
func piecesBox(pieces []piece) idm.Rect {
	if len(pieces) == 0 {
		return idm.Rect{}
	}
	box := pieces[0].box
	for _, p := range pieces[1:] {
		box = union(box, p.box)
	}
	return box
}

// lineEmSize is the line's trusted rendered em size, or 0 when the line has no
// metrics or the rendered size is implausible next to the cap height.
func lineEmSize(pieces []piece, capHeight float64) float64 {
	samples := make([]float64, 0, len(pieces))
	for _, p := range pieces {
		if p.metrics == nil || isSpace(p.text) {
			continue
		}
		samples = append(samples, p.metrics.renderedSize)
	}
	return trustedEmSize(samples, capHeight)
}

// lineMono reports whether every non-space character of the line is set in a
// monospace font. A line of spaces alone is not mono.
func lineMono(pieces []piece) bool {
	saw := false
	for _, p := range pieces {
		if isSpace(p.text) {
			continue
		}
		if p.metrics == nil || !p.metrics.mono {
			return false
		}
		saw = true
	}
	return saw
}

// lineAdvance estimates a monospace line's fixed advance from the origins of
// adjacent non-space glyphs, falling back to the loose box width and 0.6em.
// The caller has already established that the line is monospace.
func lineAdvance(pieces []piece, emSize float64) float64 {
	var deltas, widths []float64
	for i, p := range pieces {
		if isSpace(p.text) || p.metrics == nil {
			continue
		}
		widths = append(widths, p.metrics.loose.Width())
		if i == 0 || isSpace(pieces[i-1].text) || pieces[i-1].metrics == nil {
			continue
		}
		if d := p.metrics.originX - pieces[i-1].metrics.originX; d > 0 && !math.IsNaN(d) && !math.IsInf(d, 0) {
			deltas = append(deltas, d)
		}
	}
	return monoAdvance(deltas, widths, emSize)
}

// monoSpacedPieces rebuilds a mono line's whitespace from geometry: each run
// of space pieces between two words becomes one piece whose text has as many
// spaces as the gap is wide in character advances. Leading and trailing spaces
// are dropped; layout recovers indentation from the line's x position.
func monoSpacedPieces(pieces []piece, advance float64) []piece {
	first, last := -1, -1
	for i, p := range pieces {
		if !isSpace(p.text) {
			if first == -1 {
				first = i
			}
			last = i
		}
	}
	if first < 0 {
		return nil
	}

	out := make([]piece, 0, len(pieces))
	for i := first; i <= last; {
		p := pieces[i]
		if !isSpace(p.text) {
			out = append(out, p)
			i++
			continue
		}
		j := i
		for j <= last && isSpace(pieces[j].text) {
			j++
		}
		prev, next := pieces[i-1], pieces[j]
		width := wordSpaceCount(prev, next, advance)
		box := idm.Rect{X0: prev.box.X1, Y0: next.box.Y0, X1: next.box.X0, Y1: next.box.Y1}
		if !box.Valid() {
			box = idm.Rect{X0: next.box.X0, Y0: next.box.Y0, X1: next.box.X0, Y1: next.box.Y1}
		}
		out = append(out, piece{text: strings.Repeat(" ", width), box: box})
		i = j
	}
	return out
}

// wordSpaceCount is how many spaces a gap between two words stands for.
// Monospace positioning makes it one advance per space, so a two-space gap
// stays two spaces; with no known advance there is at least one space.
func wordSpaceCount(prev, next piece, advance float64) int {
	if advance <= 0 {
		return 1
	}
	var gap float64
	if prev.metrics != nil && next.metrics != nil {
		gap = next.metrics.originX - prev.metrics.loose.X1
	} else {
		gap = prev.box.HorizontalGap(next.box)
	}
	if gap <= 0 || math.IsNaN(gap) || math.IsInf(gap, 0) {
		return 1
	}
	n := int(math.Round(gap / advance))
	if n < 1 {
		n = 1
	}
	return n
}

// withWordBreaks makes the gap rule explicit: a break is a space piece between
// the two characters it separates. Real space glyphs are kept; synthetic ones
// are inserted at the same gaps that once produced a space in the text, so the
// word list and the line text are built from one sequence.
func withWordBreaks(pieces []piece, emSize float64) []piece {
	if emSize > 0 {
		return splitWordsWithMetrics(pieces, emSize)
	}
	return splitWords(pieces)
}

// splitWords inserts synthetic word breaks at the gaps that already produced a
// space in the line text, so the word list matches the text exactly. This is
// the ink-only rule, used when a page has no trusted metrics.
func splitWords(pieces []piece) []piece {
	return splitWordsBy(pieces, func(prev, p piece) bool {
		gap := prev.box.HorizontalGap(p.box)
		height := math.Max(prev.box.Height(), p.box.Height())
		return height > 0 && gap > 0.5*height
	})
}

// splitWordsWithMetrics uses each glyph's origin and loose box instead of its
// ink: a narrow '.' in Courier still occupies a full advance, so it must not
// be pushed away from its neighbours by its small ink box.
func splitWordsWithMetrics(pieces []piece, emSize float64) []piece {
	return splitWordsBy(pieces, func(prev, p piece) bool {
		if prev.metrics == nil || p.metrics == nil {
			gap := prev.box.HorizontalGap(p.box)
			height := math.Max(prev.box.Height(), p.box.Height())
			return height > 0 && gap > 0.5*height
		}
		return p.metrics.originX-prev.metrics.loose.X1 > 0.25*emSize
	})
}

// syntheticWordBreak builds the space piece inserted at a word break. When
// the next piece is already a real space glyph, the synthetic piece is marked
// redundant: it stays in the measurement sequence so baseline and FontSize
// match the base, but styled output omits it because two adjacent space pieces
// disagree with the collapsed line text and would make blocksFromLines drop
// spans (and real links) on lines with a wide gap before a space.
func syntheticWordBreak(prev, p piece) piece {
	return piece{
		text:      " ",
		box:       idm.Rect{X0: prev.box.X1, Y0: p.box.Y0, X1: p.box.X0, Y1: p.box.Y1},
		redundant: isSpace(p.text),
	}
}

// splitWordsBy inserts a synthetic space between adjacent non-space pieces
// whenever the gap rule says the two belong to separate words.
func splitWordsBy(pieces []piece, breaks func(prev, p piece) bool) []piece {
	out := make([]piece, 0, len(pieces))
	for i, p := range pieces {
		if i > 0 {
			prev := pieces[i-1]
			if !isSpace(prev.text) && breaks(prev, p) {
				out = append(out, syntheticWordBreak(prev, p))
			}
		}
		out = append(out, p)
	}
	return out
}

// wordBoxes merges character pieces into words, keeping each word's box. The
// pieces must already contain the synthetic space pieces from splitWords.
func wordBoxes(pieces []piece) []word {
	var out []word

	var (
		text strings.Builder
		box  idm.Rect
		open bool
	)

	flush := func() {
		if !open {
			return
		}
		if t := strings.TrimSpace(text.String()); t != "" {
			out = append(out, word{text: t, box: box})
		}
		text.Reset()
		open = false
	}

	for _, p := range pieces {
		// A break is a break whether it was a real space glyph or a synthetic
		// one inserted at a gap: both are space pieces in this sequence.
		if strings.TrimSpace(p.text) == "" {
			flush()
			continue
		}
		if open {
			box = union(box, p.box)
		} else {
			box = p.box
			open = true
		}
		text.WriteString(p.text)
	}
	flush()

	return out
}

// superscriptSpans finds raised, smaller glyph runs in a line.
//
// A footnote marker, an ordinal suffix and an exponent all have the same shape
// in a PDF: a short run of glyphs set smaller than the line and lifted above
// its baseline. That is the only inline styling extraction can infer reliably,
// because it has geometry and nothing else.
//
// The rule is narrow because a false positive is visible: quote marks, hyphens
// and the asterisk in a code sample are small glyphs whose ink sits above the
// baseline, and lifting them would corrupt text throughout the book. So a run
// must be small, raised, short, attached to the word before it, and made of
// digits, note marks, or an ordinal suffix. Everything else stays plain text.
// pieceStyles marks each piece of a line as raised (superscript), lowered
// (subscript) or ordinary text.
//
// The superscript rules are narrow because a false positive is visible: quote
// marks, hyphens and the asterisk in a code sample are small glyphs whose ink
// sits above the baseline, and lifting them would corrupt text throughout the
// book. So a run must be small, raised, short, attached to the word before it,
// and made of digits, note marks, or an ordinal suffix. Everything else stays
// plain text.
//
// A subscript is recognised by its geometry instead of its characters being
// special: a short run of digits, ASCII letters or a combination sits below
// the line's baseline but near it, hangs off the previous glyph without a
// word space, and is set smaller than the line when rendered sizes are known.
// Raised text wins when both rules could match.
func pieceStyles(pieces []piece, size, baseline float64) (super, sub []bool) {
	super = make([]bool, len(pieces))
	sub = make([]bool, len(pieces))
	if size <= 0 {
		return super, sub
	}

	var (
		begin  int
		raised bool
	)

	flush := func(end int) {
		if end <= begin || !raised {
			return
		}

		run := pieces[begin:end]
		text := pieceText(run)
		marked := looksLikeSuperscript(text, run, pieceBefore(pieces, begin), size)
		if marked && begin > 0 {
			marked = attachedTo(pieces[begin-1], run[0], size)
		}
		if marked && end < len(pieces) && isLetterPiece(pieces[end]) {
			// A marker ends a word or is followed by punctuation. A letter
			// right after the run means it was part of the word's own type,
			// lifted by a font quirk rather than set as annotation.
			marked = false
		}
		if !marked {
			return
		}
		for i := begin; i < end; i++ {
			if strings.TrimSpace(pieces[i].text) != "" {
				super[i] = true
			}
		}
	}

	for i, p := range pieces {
		if strings.TrimSpace(p.text) == "" {
			// A space ends a raised run: the marker is the glyphs only, and
			// the space belongs to the text that follows it.
			if raised && begin < i {
				flush(i)
				begin = i
				raised = false
			}
			continue
		}

		up := p.box.Height() > 0 &&
			p.box.Height() <= 0.8*size &&
			p.box.Y0 >= baseline+0.25*size

		if begin < i && up != raised {
			flush(i)
			begin = i
		}
		if begin == i {
			raised = up
		}
	}
	flush(len(pieces))

	markSubscripts(pieces, size, baseline, super, sub)
	return super, sub
}

// markSubscripts finds lowered runs: 1-3 ASCII letters/digits attached to the
// previous non-space glyph, sitting below the baseline yet within half a line
// height of it, and set at most 85% of the line's modal rendered size when the
// page carries per-glyph metrics.
func markSubscripts(pieces []piece, size, baseline float64, super, sub []bool) {
	em := modalRenderedSize(pieces, size, baseline)

	var (
		begin   int
		lowered bool
	)
	flush := func(end int) {
		if end <= begin || !lowered {
			return
		}
		if !isSubscriptRun(pieces[:end], begin, end, size, baseline, em) {
			return
		}
		for i := begin; i < end; i++ {
			if !super[i] {
				sub[i] = true
			}
		}
	}

	for i, p := range pieces {
		if strings.TrimSpace(p.text) == "" {
			if lowered && begin < i {
				flush(i)
				begin = i
				lowered = false
			}
			continue
		}
		down := loweredPiece(p, size, baseline, em)
		if begin < i && down != lowered {
			flush(i)
			begin = i
		}
		if begin == i {
			lowered = down
		}
	}
	flush(len(pieces))
}

// modalRenderedSize is the most common positive rendered glyph size among the
// line's base glyphs, or 0 when none carries metrics. Geometrically lowered
// candidates are skipped first so a formula like "x12" is compared against the
// line's upright size rather than against its own subscripts; if nothing else
// carries metrics, every piece is considered.
func modalRenderedSize(pieces []piece, size, baseline float64) float64 {
	if v := modeRenderedSize(pieces, func(p piece) bool {
		return !geometricallyLowered(p, size, baseline)
	}); v > 0 {
		return v
	}
	return modeRenderedSize(pieces, func(piece) bool { return true })
}

func modeRenderedSize(pieces []piece, use func(piece) bool) float64 {
	counts := make(map[int]int, len(pieces))
	bestCount := 0
	best := 0.0
	for _, p := range pieces {
		if p.metrics == nil || isSpace(p.text) || !use(p) {
			continue
		}
		v := p.metrics.renderedSize
		if v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
			continue
		}
		key := int(math.Round(v * 100))
		counts[key]++
		if counts[key] > bestCount {
			bestCount = counts[key]
			best = v
		}
	}
	return best
}

// geometricallyLowered reports whether one non-space glyph sits below the
// baseline within the subscript band, ignoring its rendered size.
func geometricallyLowered(p piece, size, baseline float64) bool {
	if p.box.Height() <= 0 {
		return false
	}
	if p.box.Y0 >= baseline-0.1*size {
		return false
	}
	return p.box.Y1 <= baseline+0.5*size
}

// loweredPiece reports whether one non-space glyph sits below the baseline
// within the subscript band and, when rendered sizes are known, at most 85% of
// the line's modal rendered size.
func loweredPiece(p piece, size, baseline, em float64) bool {
	if !geometricallyLowered(p, size, baseline) {
		return false
	}
	if em > 0 && p.metrics != nil && p.metrics.renderedSize > 0 {
		if p.metrics.renderedSize > 0.85*em {
			return false
		}
	}
	return true
}

// isSubscriptRun validates one candidate run pieces[begin:end]: 1-3 ASCII
// letters or digits, each lowered, and attached to the previous non-space
// glyph with no word space between them.
func isSubscriptRun(pieces []piece, begin, end int, size, baseline, em float64) bool {
	glyphs := 0
	for _, p := range pieces[begin:end] {
		if !loweredPiece(p, size, baseline, em) {
			return false
		}
		for _, r := range p.text {
			if !isSubscriptGlyph(r) {
				return false
			}
			glyphs++
		}
	}
	if glyphs < 1 || glyphs > 3 {
		return false
	}

	prev := -1
	for i := begin - 1; i >= 0; i-- {
		if !isSpace(pieces[i].text) {
			prev = i
			break
		}
	}
	if prev < 0 {
		return false
	}
	return pieces[begin].box.HorizontalGap(pieces[prev].box) <= 0.3*size
}

// isSubscriptGlyph is the ASCII letter or digit a subscript run may carry.
func isSubscriptGlyph(r rune) bool {
	return r >= '0' && r <= '9' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z'
}

// pieceBefore is the piece before index, or the zero piece at the start of a
// line.
func pieceBefore(pieces []piece, index int) piece {
	if index == 0 {
		return piece{}
	}
	return pieces[index-1]
}

// superscriptSpans is the span form of pieceStyles, used by tests and by any
// caller that does not need link geometry.
func superscriptSpans(pieces []piece, size, baseline float64) []idm.Span {
	styles, _ := pieceStyles(pieces, size, baseline)

	var (
		spans []idm.Span
		cur   strings.Builder
		super bool
		open  bool
	)
	flush := func() {
		if !open || cur.Len() == 0 {
			return
		}
		spans = append(spans, idm.Span{Text: cur.String(), Super: super})
		cur.Reset()
		open = false
	}
	sawSuper := false
	for i, p := range pieces {
		if strings.TrimSpace(p.text) == "" {
			cur.WriteString(p.text)
			continue
		}
		if !open {
			super, open = styles[i], true
		} else if styles[i] != super {
			flush()
			super, open = styles[i], true
		}
		if super {
			sawSuper = true
		}
		cur.WriteString(p.text)
	}
	flush()

	if !sawSuper {
		return nil
	}
	return spans
}

// endsInDigit reports whether a piece ends in a digit.
func endsInDigit(p piece) bool {
	runes := []rune(strings.TrimSpace(p.text))
	if len(runes) == 0 {
		return false
	}
	return unicode.IsDigit(runes[len(runes)-1])
}

// isLetterPiece reports whether a piece begins with a letter.
func isLetterPiece(p piece) bool {
	for _, r := range p.text {
		return unicode.IsLetter(r)
	}
	return false
}

// attachedTo reports whether a raised run directly continues the glyph before
// it. A marker is printed against its word; a stray asterisk in code is not.
func attachedTo(prev, first piece, size float64) bool {
	if strings.TrimSpace(prev.text) == "" {
		return false
	}
	return prev.box.HorizontalGap(first.box) <= 0.2*size
}

// looksLikeSuperscript accepts the runs that can only be markers or suffixes,
// and rejects the punctuation and small-caps glyphs that share their geometry.
func looksLikeSuperscript(text string, pieces []piece, before piece, size float64) bool {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return false
	}

	runes := []rune(trimmed)
	if len(runes) > 3 {
		return false
	}

	digits, marks, letters := 0, 0, 0
	for _, r := range runes {
		switch {
		case unicode.IsDigit(r):
			digits++
		case unicode.IsLetter(r):
			letters++
		case r == '*' || r == '\u2020' || r == '\u2021' || r == '\u00a7' || r == '\u00b6':
			marks++
		default:
			return false
		}
	}
	switch {
	case digits == len(runes):
		// A number: a reference marker.
	case marks == len(runes) && len(runes) <= 2:
		// An asterisk, dagger or section sign.
	case letters > 0 && digits == 0 && letters <= 2 && endsInDigit(before):
		// An ordinal suffix such as "1st" or "2nd": the digits are set in the
		// body face, the suffix is lifted.
	case letters > 0 && digits > 0 && letters <= 2:
		// A marker printed as one run, such as "1st".
	default:
		return false
	}

	// Small caps are also smaller than the line, but they sit on the
	// baseline; only a run lifted off it counts.
	height := 0.0
	for _, p := range pieces {
		if h := p.box.Height(); h > height {
			height = h
		}
	}
	return height > 0 && height <= 0.75*size
}

// pieceText concatenates a piece run.
func pieceText(pieces []piece) string {
	var b strings.Builder
	for _, p := range pieces {
		b.WriteString(p.text)
	}
	return b.String()
}

// capHeight estimates the text size from the line's ascender-to-baseline
// distance.
//
// The bounding box height is not usable as a size: a line containing a
// descender ("page", "gently") is roughly 30% taller than the same line without
// one, which is enough to make heading detection classify body text as a
// heading. A bare maximum top is not stable either: inline math adds tall
// parentheses, raised markers and lowered runs, inflating a body line by 15-20%
// and breaking paragraph merging and heading detection.
//
// So capHeight measures the top minus the baseline of ordinary alphanumeric
// glyphs only when the line shows raised or lowered math glyphs, excluding
// glyphs already classified as super/subscripts, raised glyphs and all
// punctuation, brackets and symbols, and takes the tallest remaining
// alphanumeric height. Lines without such math evidence keep the old maximum
// top measurement so normal prose, headings and captions do not drift. When
// there are too few ordinary glyphs, the old maximum top is the fallback too.
func capHeight(pieces []piece, box idm.Rect) float64 {
	baseline, ok := baselineOf(pieces)
	if !ok {
		return box.Height()
	}
	legacy := legacyCapHeight(pieces, baseline, box)
	if legacy <= 0 {
		return box.Height()
	}

	super, sub := pieceStyles(pieces, legacy, baseline)
	if !hasMathInflation(pieces, baseline, legacy, super, sub) {
		// Ordinary prose, headings and captions keep the existing measure
		// exactly, so only lines distorted by inline math change size.
		return legacy
	}

	const minCapHeightSamples = 8
	top := 0.0
	samples := 0
	for i, p := range pieces {
		if super[i] || sub[i] || !isAlphanumericPiece(p) {
			continue
		}
		// Raised math runs such as "(i)" are not always classed Super
		// because of their punctuation; a glyph whose ink bottom sits
		// clearly above the baseline is raised regardless.
		if p.box.Y0 > baseline+0.12*legacy {
			continue
		}
		if h := p.box.Y1 - baseline; h > 0 {
			samples++
			if h > top {
				top = h
			}
		}
	}
	if samples < minCapHeightSamples || top <= 0 {
		return legacy
	}
	// The upper tail of the ordinary letter heights is the cap/ascender
	// height. A low quantile drifts with the mix of short and tall letters on
	// a line (t and x-height glyphs can dominate a short sentence), so take
	// the tallest remaining alphanumeric height after excluding the outliers
	// above.
	return top
}

// mathRenderedSizeRatio is the largest rendered size, as a fraction of the
// line's modal rendered size, that counts as a smaller inline math glyph.
const mathRenderedSizeRatio = 0.8

// hasMathInflation reports whether a line actually carries inline math
// styling: a Super/Sub run, a glyph rendered noticeably smaller than the
// line's modal glyphs, or a glyph sitting in the measured raised/lowered
// band. Full-size parentheses, operators and ordinary punctuation do not
// trigger it.
func hasMathInflation(pieces []piece, baseline, legacy float64, super, sub []bool) bool {
	em := modalRenderedSize(pieces, legacy, baseline)
	for i, p := range pieces {
		if super[i] || sub[i] {
			return true
		}
		if isSpace(p.text) || p.box.Height() <= 0 {
			continue
		}
		// Inline code is set a little smaller than prose (about 85% in
		// technical books), so monospaced glyphs are never rendered-size
		// evidence, and the threshold sits below that ratio. Math
		// subscripts render near 75%.
		if em > 0 && p.metrics != nil && !p.metrics.mono && p.metrics.renderedSize > 0 &&
			p.metrics.renderedSize < mathRenderedSizeRatio*em {
			return true
		}
		if !isAlphanumericPiece(p) && !isRaisedMathPiece(p) {
			continue
		}
		if p.box.Height() <= 0.8*legacy && p.box.Y0 >= baseline+0.25*legacy {
			return true
		}
		if isAlphanumericPiece(p) && geometricallyLowered(p, legacy, baseline) {
			return true
		}
	}
	return false
}

// isRaisedMathPiece reports whether a non-alphanumeric glyph is something
// inline math raises (brackets, operators or symbols) rather than a raised
// quotation mark or ordinary punctuation.
func isRaisedMathPiece(p piece) bool {
	for _, r := range p.text {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) || unicode.IsSymbol(r) {
			return true
		}
		if strings.ContainsRune("()[]{}<>/\\|", r) {
			return true
		}
	}
	return false
}

// legacyCapHeight is the old capHeight measurement: the tallest glyph top above
// the baseline, including punctuation and raised or lowered runs.
func legacyCapHeight(pieces []piece, baseline float64, box idm.Rect) float64 {
	top := math.Inf(-1)
	for _, p := range pieces {
		if y := p.box.Y1; y > top {
			top = y
		}
	}
	if cap := top - baseline; cap > 0 {
		return cap
	}
	return box.Height()
}

// isAlphanumericPiece reports whether a piece is a letter or digit (possibly
// with combining marks attached) rather than punctuation, a bracket or a
// symbol. Multi-rune pieces must consist only of letters, digits or marks.
func isAlphanumericPiece(p piece) bool {
	if strings.TrimSpace(p.text) == "" {
		return false
	}
	sawAlnum := false
	for _, r := range p.text {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			sawAlnum = true
		case unicode.IsMark(r):
		default:
			return false
		}
	}
	return sawAlnum
}

// baselineOf finds the line's baseline as the most common glyph bottom.
//
// It cannot be the lowest bottom: a line ending in a closing quote, an
// apostrophe, or a superscript has glyphs whose boxes sit entirely above the
// baseline, and taking the maximum makes those lines look like 4pt text. In a
// 250-page novel that turned most body lines into "headings".
func baselineOf(pieces []piece) (float64, bool) {
	const bucket = 0.5 // points

	counts := make(map[float64]int, len(pieces))
	for _, p := range pieces {
		if p.box.Height() <= 0 {
			continue
		}
		counts[math.Round(p.box.Y0/bucket)*bucket]++
	}
	if len(counts) == 0 {
		return 0, false
	}

	var best float64
	bestCount := 0
	for y, n := range counts {
		if n > bestCount || (n == bestCount && y < best) {
			best, bestCount = y, n
		}
	}
	return best, true
}

// appendLine adds a non-empty line. Runs that contain only spaces produce no
// text and must not become blocks.
func appendLine(lines []line, l line) []line {
	if l.text == "" {
		return lines
	}
	return append(lines, l)
}

func rectOf(c *responses.GetPageTextStructuredChar) idm.Rect {
	p := c.PointPosition
	return idm.Rect{X0: p.Left, Y0: p.Bottom, X1: p.Right, Y1: p.Top}
}

// isSpace reports whether a piece is a space glyph. Space glyphs have no height
// and arrive in content order between the words they separate.
func isSpace(text string) bool {
	return strings.TrimSpace(text) == ""
}

func isNewline(text string) bool {
	return text == "\n" || text == "\r" || text == "\r\n"
}

func union(a, b idm.Rect) idm.Rect {
	return idm.Rect{
		X0: math.Min(a.X0, b.X0),
		Y0: math.Min(a.Y0, b.Y0),
		X1: math.Max(a.X1, b.X1),
		Y1: math.Max(a.Y1, b.Y1),
	}
}
