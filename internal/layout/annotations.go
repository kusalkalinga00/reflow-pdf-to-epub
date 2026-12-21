package layout

import (
	"math"
	"regexp"
	"sort"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/figures"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/normalize"
)

// Annotation detection thresholds, from M3-C5 W5.
const (
	// annotationSizeRatio is the largest annotation font size relative to the
	// document body size.
	annotationSizeRatio = 0.98
	// annotationWidthRatio is the largest annotation width relative to the
	// page width.
	annotationWidthRatio = 0.45
	// annotationMarginBody is how far into the margin column an annotation
	// must start, measured in body line heights from the body-left margin.
	annotationMarginBody = 2.0
	// annotationClusterGap is the largest vertical gap between two lines of
	// one annotation cluster, as a multiple of line height.
	annotationClusterGap = 1.5
	// annotationClusterX is the x0 tolerance for clustering two lines that do
	// not overlap horizontally.
	annotationClusterX = 3.0
	// annotationClusterSize is the largest size difference between two lines
	// of one cluster, in points.
	annotationClusterSize = 0.5
	// annotationCaptionTolerance allows a caption to sit a hair below the
	// run's top line when deciding whether it sits directly above.
	annotationCaptionTolerance = 0.5
)

var (
	// nonAnnotationCaption matches captions that are never annotations.
	nonAnnotationCaption = regexp.MustCompile(`^(Listing|Figure|Table)\s`)
	// listingCaption matches a code listing's caption.
	listingCaption = regexp.MustCompile(`^Listing\s`)
)

// plannedAnnotation is one annotation cluster waiting to be attached to the
// code run that contains its anchor line.
type plannedAnnotation struct {
	text        string
	anchorBlock int
	topY        float64
	topX        float64
}

// codeAnnotationPlan is the result of annotation detection for one document.
// skip marks the annotation blocks that leave the reading flow; byAnchor maps
// an anchor code-line block index to the annotations attached to it.
type codeAnnotationPlan struct {
	skip     map[int]bool
	byAnchor map[int][]plannedAnnotation
}

// provisionalRun is a contiguous monospaced run found while ignoring
// candidate annotation blocks.
type provisionalRun struct {
	page    int
	column  int
	lines   []int // original block indexes, in document order
	bottomY float64
	topY    float64
	x0      float64
	x1      float64
	caption int // original block index of the Listing caption, or -1
	bandTop float64
	first   int // original block index of the topmost code line
}

// preparedRun augments a provisional run with the geometry used by the tie
// rules.
type preparedRun struct {
	provisionalRun
	margin float64
}

// detectCodeAnnotations finds margin notes attached to code listings and
// plans their removal from the reading flow. It works on the document after
// layout.Apply and before GroupCode.
func detectCodeAnnotations(doc idm.Document) codeAnnotationPlan {
	plan := codeAnnotationPlan{
		skip:     make(map[int]bool),
		byAnchor: make(map[int][]plannedAnnotation),
	}
	if len(doc.Blocks) == 0 || len(doc.Pages) == 0 {
		return plan
	}

	body := figures.BodyFontSize(doc.Blocks)
	if body <= 0 {
		return plan
	}

	pages := make(map[int]idm.Page, len(doc.Pages))
	for _, p := range doc.Pages {
		pages[p.Number] = p
	}
	paleBoxes := PaleBoxes(doc)
	exclusions := make(map[int][]idm.Rect)
	byPage := make(map[int][]int)
	for i, b := range doc.Blocks {
		byPage[b.Page] = append(byPage[b.Page], i)
		switch b.Kind {
		case idm.KindFigure, idm.KindTable, idm.KindEquation:
			if b.BBox.Valid() {
				exclusions[b.Page] = append(exclusions[b.Page], b.BBox)
			}
		}
	}

	candidates := make([]bool, len(doc.Blocks))
	anyCandidate := false
	for i, b := range doc.Blocks {
		if isAnnotationCandidate(b, body, pages[b.Page], paleBoxes[b.Page], exclusions[b.Page]) {
			candidates[i] = true
			anyCandidate = true
		}
	}
	if !anyCandidate {
		return plan
	}

	captions := make(map[int][]int)
	for i, b := range doc.Blocks {
		if b.Kind != idm.KindParagraph || b.Mono || b.Kind.IsFurniture() {
			continue
		}
		if listingCaption.MatchString(b.Text) {
			captions[b.Page] = append(captions[b.Page], i)
		}
	}

	margins := make(map[int]float64)
	candidatePages := make(map[int][]int)
	for i, b := range doc.Blocks {
		if candidates[i] {
			candidatePages[b.Page] = append(candidatePages[b.Page], i)
		}
	}

	runs := buildProvisionalRuns(doc, candidates)
	prepared := make([]preparedRun, 0, len(runs))
	for _, run := range runs {
		if _, ok := candidatePages[run.page]; !ok {
			continue
		}
		pr := prepareRun(run, doc.Blocks, captions[run.page])
		if margin, ok := margins[run.page]; ok {
			pr.margin = margin
		} else {
			pr.margin = pageBodyMargin(doc.Blocks, byPage[run.page], pages[run.page])
			margins[run.page] = pr.margin
		}
		prepared = append(prepared, pr)
	}
	if len(prepared) == 0 {
		return plan
	}

	// Assign each candidate to the run it annotates.
	runCandidates := make([][]int, len(prepared))
	for page, cands := range candidatePages {
		for _, ci := range cands {
			b := doc.Blocks[ci]
			centerY := (b.BBox.Y0 + b.BBox.Y1) / 2
			best := -1
			bestDistance := math.Inf(1)
			for ri := range prepared {
				run := &prepared[ri]
				if run.page != page {
					continue
				}
				if centerY < run.bottomY || centerY > run.bandTop {
					continue
				}
				if !annotationTie(b, doc.Blocks, run, body) {
					continue
				}
				dist := 0.0
				if centerY > run.topY {
					dist = centerY - run.topY
				} else if centerY < run.bottomY {
					dist = run.bottomY - centerY
				}
				if dist < bestDistance {
					bestDistance = dist
					best = ri
				}
			}
			if best >= 0 {
				runCandidates[best] = append(runCandidates[best], ci)
			}
		}
	}

	for ri := range prepared {
		if len(runCandidates[ri]) == 0 {
			continue
		}
		run := &prepared[ri]
		clusters := clusterAnnotations(doc.Blocks, runCandidates[ri])
		for _, cluster := range clusters {
			text := doc.Blocks[cluster[0]].Text
			for _, ci := range cluster[1:] {
				text = normalize.JoinLines(text, doc.Blocks[ci].Text)
			}
			top := doc.Blocks[cluster[0]]
			anchorPos := nearestCodeLine(run.lines, doc.Blocks, top)
			anchorBlock := run.lines[anchorPos]
			item := plannedAnnotation{
				text:        text,
				anchorBlock: anchorBlock,
				topY:        top.BBox.Y1,
				topX:        top.BBox.X0,
			}
			plan.byAnchor[anchorBlock] = append(plan.byAnchor[anchorBlock], item)
			for _, ci := range cluster {
				plan.skip[ci] = true
			}
		}
	}
	return plan
}

// isAnnotationCandidate reports whether b satisfies the candidate rules.
func isAnnotationCandidate(b idm.Block, body float64, page idm.Page, boxes, excluded []idm.Rect) bool {
	if b.Kind != idm.KindParagraph || b.Mono || b.Kind.IsFurniture() {
		return false
	}
	if nonAnnotationCaption.MatchString(b.Text) {
		return false
	}
	if b.FontSize <= 0 || b.FontSize > annotationSizeRatio*body {
		return false
	}
	if page.Width <= 0 || b.BBox.Width() <= 0 || b.BBox.Width() > annotationWidthRatio*page.Width {
		return false
	}
	// Margin notes live on portrait book pages; landscape slides use the
	// space beside a code panel for ordinary card labels.
	if page.Height > 0 && page.Width > page.Height {
		return false
	}
	cx := (b.BBox.X0 + b.BBox.X1) / 2
	cy := (b.BBox.Y0 + b.BBox.Y1) / 2
	for _, box := range boxes {
		if cx >= box.X0 && cx <= box.X1 && cy >= box.Y0 && cy <= box.Y1 {
			return false
		}
	}
	for _, ex := range excluded {
		if b.BBox.Intersects(ex) {
			return false
		}
	}
	return true
}

// buildProvisionalRuns groups consecutive monospaced lines into runs while
// ignoring the blocks marked in skip. Other blocks still break a run.
func buildProvisionalRuns(doc idm.Document, skip []bool) []provisionalRun {
	blocks := doc.Blocks
	kept := make([]int, 0, len(blocks))
	for i := range blocks {
		if skip[i] {
			continue
		}
		kept = append(kept, i)
	}

	var runs []provisionalRun
	for pos := 0; pos < len(kept); {
		idx := kept[pos]
		if !isCodeLine(blocks[idx]) {
			pos++
			continue
		}
		start := pos
		pos++
		for pos < len(kept) {
			next := kept[pos]
			if !isCodeLine(blocks[next]) ||
				blocks[next].Page != blocks[idx].Page ||
				blocks[next].Column != blocks[idx].Column {
				break
			}
			pos++
		}
		runs = append(runs, splitProvisionalSegment(blocks, kept[start:pos])...)
	}
	return runs
}

// splitProvisionalSegment splits one same-page, same-column code segment at
// pitch breaks, mirroring codeRuns.
func splitProvisionalSegment(blocks []idm.Block, idxs []int) []provisionalRun {
	if len(idxs) == 0 {
		return nil
	}
	lines := make([]idm.Block, len(idxs))
	for i, idx := range idxs {
		lines[i] = blocks[idx]
	}
	median := medianPitch(lines)
	var runs []provisionalRun
	appendRun := func(sub []int, subLines []idm.Block) {
		run := provisionalRun{
			page:    blocks[sub[0]].Page,
			column:  blocks[sub[0]].Column,
			lines:   append([]int(nil), sub...),
			caption: -1,
			first:   sub[0],
			bottomY: subLines[0].BBox.Y0,
			topY:    subLines[0].BBox.Y1,
			x0:      subLines[0].BBox.X0,
			x1:      subLines[0].BBox.X1,
		}
		topBaseline := subLines[0].BBox.Y0
		for i, line := range subLines {
			run.bottomY = math.Min(run.bottomY, line.BBox.Y0)
			run.topY = math.Max(run.topY, line.BBox.Y1)
			run.x0 = math.Min(run.x0, line.BBox.X0)
			run.x1 = math.Max(run.x1, line.BBox.X1)
			if line.BBox.Y0 > topBaseline {
				topBaseline = line.BBox.Y0
				run.first = sub[i]
			}
		}
		runs = append(runs, run)
	}
	start := 0
	for i := 1; i < len(idxs); i++ {
		if pitchBreakAt(lines, i, median) {
			appendRun(idxs[start:i], lines[start:i])
			start = i
		}
	}
	appendRun(idxs[start:], lines[start:])
	return runs
}

// prepareRun computes the vertical band of a run and finds the Listing
// caption directly above it, if any.
func prepareRun(run provisionalRun, blocks []idm.Block, pageCaptions []int) preparedRun {
	pr := preparedRun{provisionalRun: run}
	bestGap := math.Inf(1)
	for _, ci := range pageCaptions {
		cap := blocks[ci]
		if cap.BBox.Y0 < pr.topY-annotationCaptionTolerance {
			continue
		}
		if interveningCodeLine(run, blocks, cap) {
			continue
		}
		gap := cap.BBox.Y0 - pr.topY
		if gap < bestGap {
			bestGap = gap
			pr.caption = ci
		}
	}
	pr.bandTop = pr.topY
	if pr.caption >= 0 {
		if top := blocks[pr.caption].BBox.Y1; top > pr.bandTop {
			pr.bandTop = top
		}
	}
	return pr
}

// interveningCodeLine reports whether another code line on the page sits
// vertically between the run and the caption, meaning the caption is not
// directly above this run.
func interveningCodeLine(run provisionalRun, blocks []idm.Block, caption idm.Block) bool {
	for i, b := range blocks {
		if b.Page != run.page || !isCodeLine(b) {
			continue
		}
		inRun := false
		for _, li := range run.lines {
			if li == i {
				inRun = true
				break
			}
		}
		if inRun {
			continue
		}
		if b.BBox.Y0 >= run.topY-annotationCaptionTolerance && b.BBox.Y1 <= caption.BBox.Y0+1 {
			return true
		}
	}
	return false
}

// annotationTie applies the tie rules (a) and (b) to one candidate and run.
func annotationTie(b idm.Block, blocks []idm.Block, run *preparedRun, body float64) bool {
	// (a) margin column note that overlaps no code line horizontally.
	if b.BBox.X0 > run.margin+annotationMarginBody*body {
		overlap := false
		for _, li := range run.lines {
			line := blocks[li].BBox
			if b.BBox.Y0 < line.Y1 && line.Y0 < b.BBox.Y1 &&
				b.BBox.X0 < line.X1 && line.X0 < b.BBox.X1 {
				overlap = true
				break
			}
		}
		if !overlap {
			return true
		}
	}
	// (b) note between a same-page Listing caption and the run's first line.
	if run.caption >= 0 {
		cap := blocks[run.caption]
		first := blocks[run.first]
		centerY := (b.BBox.Y0 + b.BBox.Y1) / 2
		if centerY >= first.BBox.Y1 && centerY <= cap.BBox.Y0 {
			return true
		}
	}
	return false
}

// clusterAnnotations groups candidate blocks into annotation clusters. ids
// must be non-empty; the returned clusters preserve top-down line order.
func clusterAnnotations(blocks []idm.Block, ids []int) [][]int {
	sorted := append([]int(nil), ids...)
	sort.SliceStable(sorted, func(i, j int) bool {
		a, b := blocks[sorted[i]].BBox, blocks[sorted[j]].BBox
		if a.Y0 != b.Y0 {
			return a.Y0 > b.Y0
		}
		return a.X0 < b.X0
	})

	var clusters [][]int
	for _, ci := range sorted {
		b := blocks[ci]
		best := -1
		bestGap := math.Inf(1)
		for k, cluster := range clusters {
			last := blocks[cluster[len(cluster)-1]]
			gap := last.BBox.Y0 - b.BBox.Y1
			if gap > annotationClusterGap*annotationLineHeight(last, b) {
				continue
			}
			if !rectsOverlapX(last.BBox, b.BBox) &&
				math.Abs(last.BBox.X0-b.BBox.X0) > annotationClusterX {
				continue
			}
			if math.Abs(annotationSize(last)-annotationSize(b)) > annotationClusterSize {
				continue
			}
			if gap < bestGap {
				bestGap = gap
				best = k
			}
		}
		if best >= 0 {
			clusters[best] = append(clusters[best], ci)
		} else {
			clusters = append(clusters, []int{ci})
		}
	}
	return clusters
}

// annotationSize is the size of a note line used by the cluster size test.
func annotationSize(b idm.Block) float64 {
	if b.FontSize > 0 {
		return b.FontSize
	}
	return b.EmSize
}

// annotationLineHeight is the line height used for the cluster gap test.
func annotationLineHeight(a, b idm.Block) float64 {
	if h := math.Max(annotationSize(a), annotationSize(b)); h > 0 {
		return h
	}
	return math.Max(a.BBox.Height(), b.BBox.Height())
}

func rectsOverlapX(a, b idm.Rect) bool {
	return a.X0 < b.X1 && b.X0 < a.X1
}

// nearestCodeLine returns the position in lines whose baseline is nearest
// top's baseline. A note above the run's first line anchors to line 1.
func nearestCodeLine(lines []int, blocks []idm.Block, top idm.Block) int {
	if len(lines) == 0 {
		return 0
	}
	if top.BBox.Y0 >= blocks[lines[0]].BBox.Y0 {
		return 0
	}
	best := 0
	bestDist := math.Inf(1)
	for i, idx := range lines {
		d := math.Abs(blocks[idx].BBox.Y0 - top.BBox.Y0)
		if d < bestDist {
			bestDist = d
			best = i
		}
	}
	return best
}

// pageBodyMargin returns the page's body-left margin: the modal x0 of
// full-width prose lines, falling back to the leftmost body block when the
// page has no full-width prose.
func pageBodyMargin(blocks []idm.Block, pageBlocks []int, page idm.Page) float64 {
	if page.Width <= 0 || len(pageBlocks) == 0 {
		return 0
	}
	counts := make(map[int]int)
	sums := make(map[int]float64)
	bestCount := 0
	bestKey := 0
	for _, bi := range pageBlocks {
		b := blocks[bi]
		if b.Kind != idm.KindParagraph || b.Mono || b.Kind.IsFurniture() {
			continue
		}
		if b.BBox.Width() < 0.5*page.Width {
			continue
		}
		if listingCaption.MatchString(b.Text) {
			continue
		}
		key := int(math.Round(b.BBox.X0))
		counts[key]++
		sums[key] += b.BBox.X0
		if counts[key] > bestCount || (counts[key] == bestCount && key < bestKey) {
			bestCount = counts[key]
			bestKey = key
		}
	}
	if bestCount > 0 {
		return sums[bestKey] / float64(bestCount)
	}
	left := math.Inf(1)
	for _, bi := range pageBlocks {
		b := blocks[bi]
		if b.Kind.IsFurniture() || !b.BBox.Valid() {
			continue
		}
		if b.BBox.X0 < left {
			left = b.BBox.X0
		}
	}
	if math.IsInf(left, 1) {
		return 0
	}
	return left
}
