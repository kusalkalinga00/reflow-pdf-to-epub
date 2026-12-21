package figures

import "github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"

// Apply replaces detected figure regions with KindFigure blocks using the
// rendered images aligned with regions.
//
// Precondition: len(images) == len(regions); otherwise doc is returned
// unchanged. For each region i:
//   - PassThrough >= 0: keep that image block (its Image, BBox and position),
//     set Text to the caption and Alt to the labels; drop caption, label and
//     the other Images blocks.
//   - else images[i] == nil: leave the region untouched.
//   - else emit Block{Kind: KindFigure, Page, BBox: Region.BBox, Confidence: 1,
//     Image: images[i], Text: caption, Alt: labels, Cover: Region.Cover,
//     Column: first member's, Words nil, Spans nil} at the position of the
//     region's lowest member index, and drop all members.
//
// Caption lines are joined with normalize.CollectHyphenEvidence(doc.Body())
// and (*HyphenEvidence).JoinLines. Alt is the label text in block order joined
// by a single space, at most 250 runes, cut at the last space within 250 (hard
// cut if none). Cover regions carry Alt = "" and Text = "" because cover text
// is dropped rather than captioned.
func Apply(doc idm.Document, regions []Region, images []*idm.Image) idm.Document {
	return doc
}
