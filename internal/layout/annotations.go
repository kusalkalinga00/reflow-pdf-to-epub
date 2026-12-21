package layout

import (
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/figures"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/normalize"
)

// Annotation detection thresholds, from M3-C5 W5 and review r1.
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
	// annotationClusterGapFraction is the largest vertical gap between two
	// lines of one annotation cluster, as a fraction of the line's em size.
	annotationClusterGapFraction = 0.47
	// annotationClusterPitchFraction is the largest bottom-edge pitch between
	// two wrapped note lines, as a fraction of their size. It keeps a short
	// last line with a small glyph box (such as "use.") in its note.
	annotationClusterPitchFraction = 1.25
	// annotationClusterEdge is the tolerance for two note lines sharing a
	// left or right edge.
	annotationClusterEdge = 3.0
	// annotationClusterSize is the largest size difference between two lines
	// of one cluster, in points.
	annotationClusterSize = 0.5
	// annotationCaptionTolerance allows a caption to sit a hair below the
	// run's top line when deciding whether it sits directly above.
	annotationCaptionTolerance = 0.5
	// annotationBandExpandFactor is how many annotation line heights the run
	// band is expanded by at each edge when assigning a wrapped note cluster.
	annotationBandExpandFactor = 1.5
	// annotationMaxBodyPageRatio gates slide-like documents whose body text
	// is very large relative to the typical page: body / median page short
	// side > 2.5%. Large-print books near the threshold stay disabled.
	annotationMaxBodyPageRatio = 0.025
	// annotationMaxIterations bounds the accepted-skip fixed point.
	annotationMaxIterations = 8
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

// annotationCluster is one margin note built from candidate blocks.
type annotationCluster struct {
	blocks []int // original block indexes, top-down
	bbox   idm.Rect
	topY   float64
	topX   float64
	text   string
	expand float64
}

// provisionalRun is a contiguous monospaced run found while ignoring accepted
// annotation blocks.
type provisionalRun struct {
	page    int
	column  int
	lines   []int // original block indexes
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

// clusterAssignment binds one annotation cluster to the run it annotates.
type clusterAssignment struct {
	runIndex int
	cluster  annotationCluster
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
	bodyEm := bodyEmSize(doc.Blocks)
	if shortSide := medianPageShortSide(doc.Pages); shortSide > 0 && body/shortSide > annotationMaxBodyPageRatio {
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
		if isAnnotationCandidate(b, body, bodyEm, pages[b.Page], paleBoxes[b.Page], exclusions[b.Page]) {
			candidates[i] = true
			anyCandidate = true
		}
	}
	if !anyCandidate {
		return plan
	}

	captions := make(map[int][]int)
	candidatePages := make(map[int][]int)
	for i, b := range doc.Blocks {
		if candidates[i] {
			candidatePages[b.Page] = append(candidatePages[b.Page], i)
		}
		if b.Kind != idm.KindParagraph || b.Mono || b.Kind.IsFurniture() {
			continue
		}
		if listingCaption.MatchString(b.Text) {
			captions[b.Page] = append(captions[b.Page], i)
		}
	}

	clustersByPage := make(map[int][]annotationCluster)
	for page, ids := range candidatePages {
		for _, raw := range clusterAnnotations(doc.Blocks, ids) {
			clustersByPage[page] = append(clustersByPage[page], buildAnnotationCluster(doc.Blocks, raw))
		}
	}
	if len(clustersByPage) == 0 {
		return plan
	}

	// Start by ignoring every candidate so a listing's own note blocks do not
	// split its band; then iterate to a fixed point where only accepted
	// annotations are ignored, matching GroupCode's final skip set.
	skipMask := make([]bool, len(doc.Blocks))
	for i, c := range candidates {
		if c {
			skipMask[i] = true
		}
	}
	margins := make(map[int]float64)
	var lastPrepared []preparedRun
	var lastAssignments []clusterAssignment
	for iter := 0; iter < annotationMaxIterations; iter++ {
		runs := buildProvisionalRuns(doc, skipMask)
		prepared := prepareRuns(doc, runs, captions, byPage, pages, margins)
		assignments, newSkip := assignAnnotationClusters(doc, clustersByPage, prepared, body)
		lastPrepared = prepared
		lastAssignments = assignments
		if boolMasksEqual(skipMask, newSkip) {
			return buildAnnotationPlan(doc, prepared, assignments)
		}
		skipMask = newSkip
	}
	return buildAnnotationPlan(doc, lastPrepared, lastAssignments)
}

// buildAnnotationPlan turns final cluster assignments into the plan consumed
// by GroupCode.
func buildAnnotationPlan(doc idm.Document, prepared []preparedRun, assignments []clusterAssignment) codeAnnotationPlan {
	plan := codeAnnotationPlan{
		skip:     make(map[int]bool),
		byAnchor: make(map[int][]plannedAnnotation),
	}
	type anchored struct {
		runIndex    int
		anchorBlock int
		cluster     annotationCluster
	}
	items := make([]anchored, 0, len(assignments))
	for _, a := range assignments {
		run := &prepared[a.runIndex]
		top := doc.Blocks[a.cluster.blocks[0]]
		anchorPos := nearestCodeLine(run.lines, doc.Blocks, top)
		items = append(items, anchored{
			runIndex:    a.runIndex,
			anchorBlock: run.lines[anchorPos],
			cluster:     a.cluster,
		})
	}
	// Trailing note clusters that anchor the last code line below the run
	// describe one wrapped margin note around the bottom of the listing.
	merged := make([]anchored, 0, len(items))
	used := make([]bool, len(items))
	for i := range items {
		if used[i] {
			continue
		}
		item := items[i]
		used[i] = true
		run := &prepared[item.runIndex]
		bottomBlock := run.lines[0]
		for _, li := range run.lines[1:] {
			if doc.Blocks[li].BBox.Y0 < doc.Blocks[bottomBlock].BBox.Y0 {
				bottomBlock = li
			}
		}
		if item.anchorBlock != bottomBlock || item.cluster.bbox.Y0 >= run.bottomY {
			merged = append(merged, item)
			continue
		}
		group := []anchored{item}
		for j := i + 1; j < len(items); j++ {
			if used[j] {
				continue
			}
			other := items[j]
			if other.runIndex == item.runIndex && other.anchorBlock == bottomBlock &&
				other.cluster.bbox.Y0 < run.bottomY {
				group = append(group, other)
				used[j] = true
			}
		}
		if len(group) == 1 {
			merged = append(merged, item)
			continue
		}
		sort.SliceStable(group, func(a, b int) bool {
			return group[a].cluster.bbox.X0 < group[b].cluster.bbox.X0
		})
		combined := group[0].cluster
		for _, g := range group[1:] {
			combined.blocks = append(combined.blocks, g.cluster.blocks...)
			combined.text = joinAnnotationLines(combined.text, g.cluster.text)
			combined.bbox = unionRect(combined.bbox, g.cluster.bbox)
			if g.cluster.topY > combined.topY {
				combined.topY = g.cluster.topY
			}
			if g.cluster.topX < combined.topX {
				combined.topX = g.cluster.topX
			}
		}
		merged = append(merged, anchored{
			runIndex: item.runIndex, anchorBlock: bottomBlock, cluster: combined,
		})
	}
	for _, item := range merged {
		plan.byAnchor[item.anchorBlock] = append(plan.byAnchor[item.anchorBlock], plannedAnnotation{
			text:        item.cluster.text,
			anchorBlock: item.anchorBlock,
			topY:        item.cluster.topY,
			topX:        item.cluster.topX,
		})
		for _, bi := range item.cluster.blocks {
			plan.skip[bi] = true
		}
	}
	return plan
}

// prepareRuns computes caption bands and page margins for each run.
func prepareRuns(doc idm.Document, runs []provisionalRun, captions map[int][]int, byPage map[int][]int, pages map[int]idm.Page, margins map[int]float64) []preparedRun {
	prepared := make([]preparedRun, 0, len(runs))
	for _, run := range runs {
		pr := prepareRun(run, doc.Blocks, captions[run.page])
		if margin, ok := margins[run.page]; ok {
			pr.margin = margin
		} else {
			pr.margin = pageBodyMargin(doc.Blocks, byPage[run.page], pages[run.page])
			margins[run.page] = pr.margin
		}
		prepared = append(prepared, pr)
	}
	return prepared
}

// assignAnnotationClusters attaches each cluster to the nearest eligible run
// on its page and returns the accepted block skip mask.
func assignAnnotationClusters(doc idm.Document, clustersByPage map[int][]annotationCluster, prepared []preparedRun, body float64) ([]clusterAssignment, []bool) {
	newSkip := make([]bool, len(doc.Blocks))
	var assignments []clusterAssignment
	pages := make([]int, 0, len(clustersByPage))
	for page := range clustersByPage {
		pages = append(pages, page)
	}
	sort.Ints(pages)
	for _, page := range pages {
		for _, cluster := range clustersByPage[page] {
			best := -1
			bestDistance := math.Inf(1)
			centerY := (cluster.bbox.Y0 + cluster.bbox.Y1) / 2
			for ri := range prepared {
				run := &prepared[ri]
				if run.page != page {
					continue
				}
				expand := annotationBandExpandFactor * cluster.expand
				if cluster.bbox.Y0 > run.bandTop+expand ||
					cluster.bbox.Y1 < run.bottomY-expand {
					continue
				}
				if !clusterPassesTie(cluster, doc.Blocks, run, body) {
					continue
				}
				dist := 0.0
				if centerY > run.bandTop {
					dist = centerY - run.bandTop
				} else if centerY < run.bottomY {
					dist = run.bottomY - centerY
				}
				if dist < bestDistance {
					bestDistance = dist
					best = ri
				}
			}
			if best < 0 {
				continue
			}
			assignments = append(assignments, clusterAssignment{runIndex: best, cluster: cluster})
			for _, bi := range cluster.blocks {
				newSkip[bi] = true
			}
		}
	}
	return assignments, newSkip
}

// clusterPassesTie reports whether the cluster satisfies the margin tie rules
// for run: the symmetric left-margin rule at cluster level, or every line
// satisfying tie rule (a) or (b).
func clusterPassesTie(cluster annotationCluster, blocks []idm.Block, run *preparedRun, body float64) bool {
	if clusterLeftMargin(cluster, blocks, run, body) {
		return true
	}
	for _, bi := range cluster.blocks {
		if !annotationTie(blocks[bi], blocks, run, body) {
			return false
		}
	}
	return true
}

// clusterLeftMargin reports whether the whole cluster sits in the left margin
// beside code lines it overlaps vertically: its right edge is at least two
// body line heights left of the leftmost overlapped code line. Only
// horizontal lines of two or more characters count, so axis labels beside
// a figure's rotated tick labels or single-digit ticks are not notes.
func clusterLeftMargin(cluster annotationCluster, blocks []idm.Block, run *preparedRun, body float64) bool {
	minCodeX0 := math.Inf(1)
	overlaps := false
	for _, li := range run.lines {
		if !horizontalCodeLine(blocks[li]) {
			continue
		}
		line := blocks[li].BBox
		if cluster.bbox.Y0 < line.Y1 && line.Y0 < cluster.bbox.Y1 {
			overlaps = true
			if line.X0 < minCodeX0 {
				minCodeX0 = line.X0
			}
		}
	}
	return overlaps && cluster.bbox.X1 <= minCodeX0-annotationMarginBody*body
}

// horizontalCodeLine reports whether b reads like a line of code: at least
// two non-space characters laid out wider than tall.
func horizontalCodeLine(b idm.Block) bool {
	if len([]rune(strings.Join(strings.Fields(b.Text), ""))) < 2 {
		return false
	}
	return b.BBox.Width() >= b.BBox.Height()
}

// buildAnnotationCluster builds one cluster from its top-down block indexes.
func buildAnnotationCluster(blocks []idm.Block, ids []int) annotationCluster {
	cluster := annotationCluster{
		blocks: append([]int(nil), ids...),
		bbox:   blocks[ids[0]].BBox,
	}
	top := blocks[ids[0]]
	cluster.topY = top.BBox.Y1
	cluster.topX = top.BBox.X0
	cluster.text = top.Text
	cluster.expand = annotationEffectiveSize(top)
	for _, bi := range ids[1:] {
		b := blocks[bi]
		cluster.bbox = unionRect(cluster.bbox, b.BBox)
		cluster.text = joinAnnotationLines(cluster.text, b.Text)
		if s := annotationEffectiveSize(b); s > cluster.expand {
			cluster.expand = s
		}
	}
	if cluster.expand <= 0 {
		cluster.expand = cluster.bbox.Height()
	}
	return cluster
}

// medianPageShortSide returns the median short side across the document's
// pages, ignoring invalid page dimensions. Using the median keeps one small
// cover or foldout from disabling annotations for the whole book.
func medianPageShortSide(pages []idm.Page) float64 {
	shortSides := make([]float64, 0, len(pages))
	for _, p := range pages {
		if p.Width <= 0 || p.Height <= 0 {
			continue
		}
		shortSides = append(shortSides, math.Min(p.Width, p.Height))
	}
	if len(shortSides) == 0 {
		return 0
	}
	sort.Float64s(shortSides)
	mid := len(shortSides) / 2
	if len(shortSides)%2 == 1 {
		return shortSides[mid]
	}
	return (shortSides[mid-1] + shortSides[mid]) / 2
}

// bodyEmSize returns the character-weighted median EmSize of non-mono
// paragraph lines, mirroring figures.BodyFontSize for the trusted em size.
func bodyEmSize(blocks []idm.Block) float64 {
	chars := make(map[float64]int, 8)
	total := 0
	for _, b := range blocks {
		if b.Kind != idm.KindParagraph || b.Mono || b.EmSize <= 0 ||
			math.IsNaN(b.EmSize) || math.IsInf(b.EmSize, 0) {
			continue
		}
		n := len([]rune(b.Text))
		if n == 0 {
			continue
		}
		chars[b.EmSize] += n
		total += n
	}
	if total == 0 {
		return 0
	}
	sizes := make([]float64, 0, len(chars))
	for size := range chars {
		sizes = append(sizes, size)
	}
	sort.Float64s(sizes)
	seen := 0
	for i, size := range sizes {
		seen += chars[size]
		if seen*2 > total {
			return size
		}
		if seen*2 == total {
			if i+1 < len(sizes) {
				return (size + sizes[i+1]) / 2
			}
			return size
		}
	}
	return sizes[len(sizes)-1]
}

// boolMasksEqual reports whether two boolean masks are identical.
func boolMasksEqual(a, b []bool) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// isAnnotationCandidate reports whether b satisfies the candidate rules.
func isAnnotationCandidate(b idm.Block, body, bodyEm float64, page idm.Page, boxes, excluded []idm.Rect) bool {
	if b.Kind != idm.KindParagraph || b.Mono || b.Kind.IsFurniture() {
		return false
	}
	if nonAnnotationCaption.MatchString(b.Text) {
		return false
	}
	if b.FontSize <= 0 || b.FontSize > annotationSizeRatio*body {
		return false
	}
	if b.EmSize > 0 && bodyEm > 0 && b.EmSize > annotationSizeRatio*bodyEm {
		return false
	}
	if page.Width <= 0 || b.BBox.Width() <= 0 || b.BBox.Width() > annotationWidthRatio*page.Width {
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
// the same local pitch breaks GroupCode uses.
func splitProvisionalSegment(blocks []idm.Block, idxs []int) []provisionalRun {
	if len(idxs) == 0 {
		return nil
	}
	lines := make([]idm.Block, len(idxs))
	for i, idx := range idxs {
		lines[i] = blocks[idx]
	}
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
	for _, b := range codeRunBreakPositions(idxs, lines) {
		appendRun(idxs[start:b], lines[start:b])
		start = b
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
			if !annotationLinesAdjacent(last, b) {
				continue
			}
			if !annotationSharesEdge(last.BBox, b.BBox) {
				continue
			}
			sa, sb := annotationBlockSizes(last, b)
			if math.Abs(sa-sb) > annotationClusterSize {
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

// annotationBlockSizes compares EmSize when both lines carry it, otherwise
// FontSize. Cap-height FontSize noise on the same wrapped note is ignored.
func annotationBlockSizes(a, b idm.Block) (float64, float64) {
	if a.EmSize > 0 && b.EmSize > 0 {
		return a.EmSize, b.EmSize
	}
	sa, sb := a.FontSize, b.FontSize
	if sa <= 0 {
		sa = a.EmSize
	}
	if sb <= 0 {
		sb = b.EmSize
	}
	return sa, sb
}

// annotationLinesAdjacent reports whether b, below a, is close enough to be
// the next wrapped line of the same note: either the bbox gap is small, or
// the bottom-edge pitch is a normal line pitch. The pitch test matters when
// b has a short glyph box, which inflates the bbox gap.
func annotationLinesAdjacent(a, b idm.Block) bool {
	h := annotationClusterLineSize(a, b)
	if a.BBox.Y0-b.BBox.Y1 <= annotationClusterGapFraction*h {
		return true
	}
	pitch := a.BBox.Y0 - b.BBox.Y0
	return pitch > 0 && pitch <= annotationClusterPitchFraction*h
}

// annotationClusterLineSize is the size used to scale the vertical spacing
// tests between two note lines.
func annotationClusterLineSize(a, b idm.Block) float64 {
	sa, sb := annotationBlockSizes(a, b)
	h := math.Max(sa, sb)
	if h <= 0 {
		h = math.Max(a.BBox.Height(), b.BBox.Height())
	}
	return h
}

// annotationSharesEdge reports whether two note lines share a left or right
// edge within the alignment tolerance.
func annotationSharesEdge(a, b idm.Rect) bool {
	return math.Abs(a.X0-b.X0) <= annotationClusterEdge ||
		math.Abs(a.X1-b.X1) <= annotationClusterEdge
}

// annotationEffectiveSize is the trusted size of one note line.
func annotationEffectiveSize(b idm.Block) float64 {
	if b.EmSize > 0 {
		return b.EmSize
	}
	return b.FontSize
}

// joinAnnotationLines joins two lines of one margin note. A visible compound
// hyphen at a line break is kept, unlike body prose hyphenation.
func joinAnnotationLines(a, b string) string {
	a = strings.TrimRight(a, " \t")
	b = strings.TrimLeft(b, " \t")
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	last, _ := utf8.DecodeLastRuneInString(a)
	first, _ := utf8.DecodeRuneInString(b)
	if (last == '-' || last == '\u2010' || last == '\u2011') &&
		(unicode.IsLetter(first) || unicode.IsDigit(first)) {
		return a + b
	}
	return normalize.JoinLines(a, b)
}

// nearestCodeLine returns the position in lines whose baseline is nearest
// top's baseline, over all run lines by geometry.
func nearestCodeLine(lines []int, blocks []idm.Block, top idm.Block) int {
	if len(lines) == 0 {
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
// full-width prose lines, falling back to the leftmost body block (ignoring
// figures, tables and equations) when the page has no full-width prose.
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
