package layout

import (
	"math"
	"sort"
	"strings"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

// Code grouping thresholds, relative to a run's median line pitch.
const (
	// codePitchBreak is the largest consecutive pitch that still belongs to
	// the same run. A larger gap is a separate listing.
	codePitchBreak = 2.5
	// codeBlankGap is the pitch above which the gap stands for a blank line
	// in the source listing.
	codeBlankGap = 1.6
	// codeMinAdvanceFraction is the smallest plausible advance as a fraction
	// of the line's em size (or ink font size when no em size is known).
	// Rotated or heavily scaled labels can report a near-zero advance, which
	// would turn a few points of x offset into millions of spaces.
	codeMinAdvanceFraction = 0.25
	// codeMaxIndent caps a single line's recovered indentation as a final
	// safety net against bad geometry.
	codeMaxIndent = 200
)

// GroupCode turns consecutive monospaced line blocks into verbatim code blocks.
//
// Extraction emits one block per visual line, and a code listing is a run of
// those lines on one page and column. Every run, including a single line,
// becomes a KindCode block so its indentation and line breaks survive into the
// EPUB. Non-monospaced blocks are never consumed, and reading order is
// otherwise unchanged.
func GroupCode(doc idm.Document) idm.Document {
	blocks := doc.Blocks
	out := make([]idm.Block, 0, len(blocks))

	for i := 0; i < len(blocks); {
		if !isCodeLine(blocks[i]) {
			out = append(out, blocks[i])
			i++
			continue
		}

		j := i + 1
		for j < len(blocks) && isCodeLine(blocks[j]) &&
			blocks[j].Page == blocks[i].Page &&
			blocks[j].Column == blocks[i].Column {
			j++
		}
		out = append(out, codeRuns(blocks[i:j])...)
		i = j
	}

	return doc.WithBlocks(out)
}

// isCodeLine reports whether a block is a monospaced line that GroupCode may
// consume. Furniture is not body code, and an existing KindCode block is
// already grouped.
func isCodeLine(b idm.Block) bool {
	if !b.Mono || b.Kind.IsFurniture() || b.Kind == idm.KindCode {
		return false
	}
	return strings.TrimSpace(b.Text) != ""
}

// codeRuns splits one consecutive same-page, same-column monospaced sequence
// into runs and turns each run into a KindCode block.
func codeRuns(lines []idm.Block) []idm.Block {
	if len(lines) == 0 {
		return nil
	}

	median := medianPitch(lines)
	var runs []idm.Block
	start := 0
	for i := 1; i < len(lines); i++ {
		if median > 0 && linePitch(lines[i-1], lines[i]) > codePitchBreak*median {
			runs = append(runs, makeCodeBlock(lines[start:i]))
			start = i
		}
	}
	return append(runs, makeCodeBlock(lines[start:]))
}

// linePitch is the vertical distance from one line down to the next. It is
// positive when the next line sits below the previous one.
func linePitch(prev, next idm.Block) float64 {
	return prev.BBox.Y0 - next.BBox.Y0
}

// medianPitch returns the typical positive line-to-line pitch of a run.
//
// Non-positive deltas are excluded: side-by-side fragments of one visual line
// share a baseline, and a marginal note can pull a line out of vertical order,
// so counting those zeros would drag the median down and split the listing.
func medianPitch(lines []idm.Block) float64 {
	if len(lines) < 2 {
		return 0
	}
	pitches := make([]float64, 0, len(lines)-1)
	for i := 1; i < len(lines); i++ {
		if p := linePitch(lines[i-1], lines[i]); p > 0 {
			pitches = append(pitches, p)
		}
	}
	if len(pitches) == 0 {
		return 0
	}
	return medianFloats(pitches)
}

// makeCodeBlock joins one run into a KindCode block. Lines keep their reading
// order; indentation is recovered from each line's left edge against the
// run's leftmost edge, and a gap wider than a normal line pitch leaves a blank
// line in the text.
func makeCodeBlock(lines []idm.Block) idm.Block {
	first := lines[0]
	box := first.BBox
	minX0 := first.BBox.X0
	confidence := first.Confidence
	for _, b := range lines[1:] {
		box = unionRect(box, b.BBox)
		minX0 = math.Min(minX0, b.BBox.X0)
		confidence = math.Min(confidence, b.Confidence)
	}

	advance := medianValue(lines, func(b idm.Block) float64 { return b.Advance })
	emSize := medianValue(lines, func(b idm.Block) float64 { return b.EmSize })
	fontSize := medianValue(lines, func(b idm.Block) float64 { return b.FontSize })
	scale := emSize
	if scale <= 0 {
		scale = fontSize
	}
	indent := advance > 0 && scale > 0 && advance >= codeMinAdvanceFraction*scale
	pitch := medianPitch(lines)

	var text strings.Builder
	for i, b := range lines {
		if i > 0 {
			text.WriteByte('\n')
			if pitch > 0 && linePitch(lines[i-1], b) > codeBlankGap*pitch {
				text.WriteByte('\n')
			}
		}
		if indent {
			spaces := int(math.Round((b.BBox.X0 - minX0) / advance))
			if spaces > codeMaxIndent {
				spaces = codeMaxIndent
			}
			if spaces > 0 {
				text.WriteString(strings.Repeat(" ", spaces))
			}
		}
		text.WriteString(b.Text)
	}

	return idm.Block{
		Kind:       idm.KindCode,
		Text:       text.String(),
		Page:       first.Page,
		BBox:       box,
		Confidence: confidence,
		FontSize:   fontSize,
		Mono:       true,
		EmSize:     emSize,
		Advance:    advance,
		Column:     first.Column,
	}
}

// medianValue returns the median of one field across the lines.
func medianValue(lines []idm.Block, value func(idm.Block) float64) float64 {
	if len(lines) == 0 {
		return 0
	}
	values := make([]float64, len(lines))
	for i, b := range lines {
		values[i] = value(b)
	}
	return medianFloats(values)
}

func medianFloats(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	mid := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return sorted[mid]
	}
	return (sorted[mid-1] + sorted[mid]) / 2
}
