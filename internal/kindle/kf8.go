package kindle

import (
	"encoding/binary"
	"fmt"
	"math"
	"unicode/utf8"
)

// outlineEntry is one entry of a book's table of contents. Depth is zero for
// top-level entries.
type outlineEntry struct {
	Depth int
	Label string
}

// kf8Book is what the verifier needs from a decoded AZW3: the HTML flow and
// the structural outline. It deliberately does not retain labels or text for
// error messages; callers compare them in private.
type kf8Book struct {
	html          string
	skeletonCount int
	outline       []outlineEntry
}

// record0 holds the fields needed to decode a KF8 book.
type record0 struct {
	compression uint16
	textLength  uint32
	textRecords int
	recordSize  int
	extraFlags  uint32
	fdstIndex   int
	skelIndex   int
	fragIndex   int
	ncxIndex    int
	recordCount int
}

func decodeKF8(data []byte) (*kf8Book, error) {
	records, err := palmRecords(data)
	if err != nil {
		return nil, err
	}
	if len(records) == 0 {
		return nil, fmt.Errorf("kindle file has no records")
	}
	r0, err := parseRecord0(records[0], len(records))
	if err != nil {
		return nil, err
	}
	if r0.fdstIndex >= len(records) || r0.skelIndex >= len(records) ||
		r0.fragIndex >= len(records) || r0.ncxIndex >= len(records) {
		return nil, fmt.Errorf("kindle header names a record outside the file")
	}

	text, err := decodeText(records, r0)
	if err != nil {
		return nil, err
	}
	flow0, err := cutFlow0(records[r0.fdstIndex], text)
	if err != nil {
		return nil, err
	}
	if !utf8.Valid(flow0) {
		return nil, fmt.Errorf("kindle HTML flow is not valid UTF-8")
	}

	skel, err := parseINDX(records, r0.skelIndex)
	if err != nil {
		return nil, fmt.Errorf("skeleton index: %w", err)
	}
	ncx, err := parseINDX(records, r0.ncxIndex)
	if err != nil {
		return nil, fmt.Errorf("contents index: %w", err)
	}
	outline, err := decodeOutline(ncx)
	if err != nil {
		return nil, fmt.Errorf("contents: %w", err)
	}

	return &kf8Book{
		html:          string(flow0),
		skeletonCount: len(skel.entries),
		outline:       outline,
	}, nil
}

// palmRecords returns the record slices named by the PalmDB header. Every
// offset is checked before slicing so malformed input returns an error.
func palmRecords(data []byte) ([][]byte, error) {
	if len(data) < 78 {
		return nil, fmt.Errorf("PalmDB header is truncated")
	}
	count := int(binary.BigEndian.Uint16(data[76:78]))
	tableEnd := 78 + count*8 + 2
	if tableEnd > len(data) {
		return nil, fmt.Errorf("PalmDB record table is truncated")
	}
	offsets := make([]int, count)
	for i := 0; i < count; i++ {
		at := 78 + i*8
		off := binary.BigEndian.Uint32(data[at : at+4])
		if uint64(off) > uint64(len(data)) {
			return nil, fmt.Errorf("PalmDB record %d starts past the file", i)
		}
		offsets[i] = int(off)
		if i > 0 && offsets[i] < offsets[i-1] {
			return nil, fmt.Errorf("PalmDB record table is out of order")
		}
	}
	records := make([][]byte, count)
	for i := 0; i < count; i++ {
		start := offsets[i]
		end := len(data)
		if i+1 < count {
			end = offsets[i+1]
		}
		if start < tableEnd || end < start || end > len(data) {
			return nil, fmt.Errorf("PalmDB record %d has invalid bounds", i)
		}
		records[i] = data[start:end]
	}
	return records, nil
}

func parseRecord0(rec0 []byte, totalRecords int) (record0, error) {
	if len(rec0) < 16 {
		return record0{}, fmt.Errorf("PalmDOC header is truncated")
	}
	r0 := record0{
		compression: binary.BigEndian.Uint16(rec0[0:2]),
		textLength:  binary.BigEndian.Uint32(rec0[4:8]),
		textRecords: int(binary.BigEndian.Uint16(rec0[8:10])),
		recordSize:  int(binary.BigEndian.Uint16(rec0[10:12])),
		recordCount: totalRecords,
	}
	if r0.compression != 1 && r0.compression != 2 {
		return record0{}, fmt.Errorf("unsupported PalmDOC compression %d", r0.compression)
	}
	if len(rec0) < 16+24 || string(rec0[16:20]) != "MOBI" {
		return record0{}, fmt.Errorf("MOBI header is missing")
	}
	headerLen := binary.BigEndian.Uint32(rec0[20:24])
	if headerLen < 240 || uint64(headerLen)+16 > uint64(len(rec0)) {
		return record0{}, fmt.Errorf("MOBI header length is invalid")
	}
	if enc := binary.BigEndian.Uint32(rec0[28:32]); enc != 65001 {
		return record0{}, fmt.Errorf("unsupported MOBI text encoding %d", enc)
	}
	u32 := func(off int) int {
		return int(binary.BigEndian.Uint32(rec0[off : off+4]))
	}
	r0.fdstIndex = u32(192) // MOBI offset 176
	r0.extraFlags = binary.BigEndian.Uint32(rec0[240:244])
	if r0.extraFlags&^uint32(0xffff) != 0 {
		return record0{}, fmt.Errorf("unsupported extra record flags")
	}
	r0.ncxIndex = u32(244)  // MOBI offset 228
	r0.fragIndex = u32(248) // MOBI offset 232
	r0.skelIndex = u32(252) // MOBI offset 236
	if r0.textRecords > totalRecords-1 {
		return record0{}, fmt.Errorf("text record count exceeds the file")
	}
	if r0.recordSize == 0 {
		r0.recordSize = 4096
	}
	return r0, nil
}

func decodeText(records [][]byte, r0 record0) ([]byte, error) {
	if r0.textRecords > len(records)-1 {
		return nil, fmt.Errorf("text records exceed the file")
	}
	var text []byte
	for i := 0; i < r0.textRecords; i++ {
		body, err := stripTrailing(records[1+i], r0.extraFlags)
		if err != nil {
			return nil, fmt.Errorf("text record %d: %w", i+1, err)
		}
		var chunk []byte
		switch r0.compression {
		case 1:
			chunk = body
		case 2:
			chunk, err = decompressPalmDOC(body, r0.recordSize)
			if err != nil {
				return nil, fmt.Errorf("text record %d: %w", i+1, err)
			}
		}
		if uint64(len(text))+uint64(len(chunk)) > math.MaxInt32 {
			return nil, fmt.Errorf("decompressed text is too large")
		}
		text = append(text, chunk...)
	}
	if uint64(len(text)) != uint64(r0.textLength) {
		return nil, fmt.Errorf("text length is %d, header says %d", len(text), r0.textLength)
	}
	return text, nil
}

// stripTrailing removes the extra-data regions named by flags. kindling
// appends the multibyte overlap first (bit 0) and TBS last (bit 1); regions
// are stripped from the end in descending bit order.
func stripTrailing(rec []byte, flags uint32) ([]byte, error) {
	end := len(rec)
	for bit := 15; bit >= 1; bit-- {
		if flags&(1<<uint(bit)) == 0 {
			continue
		}
		if end == 0 {
			return nil, fmt.Errorf("trailing data is truncated")
		}
		next, err := stripTrailingRegion(rec, end)
		if err != nil {
			return nil, err
		}
		end = next
	}
	if flags&1 != 0 {
		if end == 0 {
			return nil, fmt.Errorf("multibyte overlap is truncated")
		}
		n := int(rec[end-1]&3) + 1
		if n > end {
			return nil, fmt.Errorf("multibyte overlap is truncated")
		}
		end -= n
	}
	return rec[:end], nil
}

func stripTrailingRegion(rec []byte, end int) (int, error) {
	start := -1
	low := end - 5
	if low < 0 {
		low = 0
	}
	for i := end - 1; i >= low; i-- {
		if rec[i]&0x80 != 0 {
			start = i
			break
		}
	}
	if start < 0 {
		return 0, fmt.Errorf("trailing data has no length")
	}
	var size uint64
	for i := start; i < end; i++ {
		if i == start {
			size = uint64(rec[i] & 0x7f)
		} else {
			size = (size << 7) | uint64(rec[i]&0x7f)
		}
		if size > uint64(end) {
			return 0, fmt.Errorf("trailing data length is out of bounds")
		}
	}
	if size == 0 {
		return 0, fmt.Errorf("trailing data length is zero")
	}
	return end - int(size), nil
}

// decompressPalmDOC decodes one compressed record, refusing output larger
// than the PalmDOC record size so a malformed stream cannot allocate without
// bound.
func decompressPalmDOC(src []byte, maxOut int) ([]byte, error) {
	if maxOut <= 0 {
		maxOut = 4096
	}
	out := make([]byte, 0, min(len(src)*2, maxOut))
	i := 0
	for i < len(src) {
		b := src[i]
		i++
		switch {
		case b == 0 || (b >= 0x09 && b <= 0x7f):
			if len(out)+1 > maxOut {
				return nil, fmt.Errorf("decompressed record is too large")
			}
			out = append(out, b)
		case b <= 0x08:
			n := int(b)
			if n > len(src)-i || len(out)+n > maxOut {
				return nil, fmt.Errorf("PalmDOC literal run is out of bounds")
			}
			out = append(out, src[i:i+n]...)
			i += n
		case b <= 0xbf:
			if i >= len(src) {
				return nil, fmt.Errorf("PalmDOC back reference is truncated")
			}
			pair := (int(b)<<8 | int(src[i])) & 0x3fff
			i++
			dist := pair >> 3
			n := (pair & 7) + 3
			if dist == 0 || dist > len(out) || len(out)+n > maxOut {
				return nil, fmt.Errorf("PalmDOC back reference is out of bounds")
			}
			for k := 0; k < n; k++ {
				out = append(out, out[len(out)-dist])
			}
		default:
			if len(out)+2 > maxOut {
				return nil, fmt.Errorf("decompressed record is too large")
			}
			out = append(out, ' ', b^0x80)
		}
	}
	return out, nil
}

func cutFlow0(fdst, text []byte) ([]byte, error) {
	if len(fdst) < 12 || string(fdst[0:4]) != "FDST" {
		return nil, fmt.Errorf("FDST record is missing")
	}
	headerLen := int(binary.BigEndian.Uint32(fdst[4:8]))
	flows := int(binary.BigEndian.Uint32(fdst[8:12]))
	if headerLen < 12 || flows < 1 {
		return nil, fmt.Errorf("FDST header is invalid")
	}
	if uint64(headerLen)+uint64(flows)*8 > uint64(len(fdst)) {
		return nil, fmt.Errorf("FDST is truncated")
	}
	start := binary.BigEndian.Uint32(fdst[headerLen : headerLen+4])
	end := binary.BigEndian.Uint32(fdst[headerLen+4 : headerLen+8])
	if start > end || uint64(end) > uint64(len(text)) {
		return nil, fmt.Errorf("FDST flow 0 is out of bounds")
	}
	return text[start:end], nil
}

// --- INDX / TAGX / CNCX ---

const maxTAGXDefs = 32

type tagDef struct {
	number         int
	valuesPerEntry int
	mask           uint8
	shift          uint
}

type indexEntry struct {
	label []byte
	tags  map[int][]uint32
}

type indxIndex struct {
	entries []indexEntry
	cncx    [][]byte
}

func parseINDX(records [][]byte, primary int) (*indxIndex, error) {
	if primary < 0 || primary >= len(records) {
		return nil, fmt.Errorf("index record is outside the file")
	}
	rec := records[primary]
	if len(rec) < 192 || string(rec[0:4]) != "INDX" {
		return nil, fmt.Errorf("INDX header is truncated")
	}
	headerLen := int(binary.BigEndian.Uint32(rec[4:8]))
	if headerLen < 192 || headerLen > len(rec) {
		return nil, fmt.Errorf("INDX header length is invalid")
	}
	numData := int(binary.BigEndian.Uint32(rec[24:28]))
	if numData < 0 || numData > len(records)-primary-1 {
		return nil, fmt.Errorf("INDX data record count exceeds the file")
	}
	numCNCX := int(binary.BigEndian.Uint32(rec[52:56]))
	cncxStart := primary + 1 + numData
	if numCNCX < 0 || numCNCX > len(records)-cncxStart {
		return nil, fmt.Errorf("INDX CNCX count exceeds the file")
	}
	tagxOffset := int(binary.BigEndian.Uint32(rec[180:184]))
	if tagxOffset == 0 {
		tagxOffset = headerLen
	}
	defs, err := parseTAGX(rec, tagxOffset)
	if err != nil {
		return nil, err
	}

	idx := &indxIndex{
		cncx: records[cncxStart : cncxStart+numCNCX],
	}
	for d := 0; d < numData; d++ {
		dr := records[primary+1+d]
		entries, err := parseINDXDataRecord(dr, defs)
		if err != nil {
			return nil, fmt.Errorf("index data record %d: %w", d+1, err)
		}
		idx.entries = append(idx.entries, entries...)
	}
	return idx, nil
}

func parseTAGX(rec []byte, at int) ([]tagDef, error) {
	if at < 0 || at+12 > len(rec) || string(rec[at:at+4]) != "TAGX" {
		return nil, fmt.Errorf("TAGX block is missing")
	}
	length := int(binary.BigEndian.Uint32(rec[at+4 : at+8]))
	controls := int(binary.BigEndian.Uint32(rec[at+8 : at+12]))
	if controls != 1 {
		return nil, fmt.Errorf("unsupported control byte count %d", controls)
	}
	if length < 12 || at+length > len(rec) {
		return nil, fmt.Errorf("TAGX length is invalid")
	}
	var defs []tagDef
	body := rec[at+12 : at+length]
	for i := 0; i+4 <= len(body); i += 4 {
		number := int(body[i])
		vpe := int(body[i+1])
		mask := body[i+2]
		end := body[i+3]
		if end != 0 {
			break
		}
		if vpe == 0 || mask == 0 {
			return nil, fmt.Errorf("TAGX tag definition is invalid")
		}
		if len(defs) >= maxTAGXDefs {
			return nil, fmt.Errorf("TAGX has more than %d tag definitions", maxTAGXDefs)
		}
		shift := uint(0)
		for mask&(1<<shift) == 0 {
			shift++
		}
		defs = append(defs, tagDef{
			number:         number,
			valuesPerEntry: vpe,
			mask:           mask,
			shift:          shift,
		})
	}
	if len(defs) == 0 {
		return nil, fmt.Errorf("TAGX has no tag definitions")
	}
	return defs, nil
}

func parseINDXDataRecord(dr []byte, defs []tagDef) ([]indexEntry, error) {
	if len(dr) < 192 || string(dr[0:4]) != "INDX" {
		return nil, fmt.Errorf("INDX header is truncated")
	}
	headerLen := int(binary.BigEndian.Uint32(dr[4:8]))
	idxt := int(binary.BigEndian.Uint32(dr[20:24]))
	count := int(binary.BigEndian.Uint32(dr[24:28]))
	if headerLen < 192 || headerLen > len(dr) {
		return nil, fmt.Errorf("INDX header length is invalid")
	}
	if idxt < headerLen || idxt+4 > len(dr) || string(dr[idxt:idxt+4]) != "IDXT" {
		return nil, fmt.Errorf("IDXT footer is missing")
	}
	if count < 0 || count > (len(dr)-idxt-4)/2 {
		return nil, fmt.Errorf("IDXT entry count exceeds the record")
	}
	offsets := make([]int, count)
	prev := headerLen - 1
	for i := 0; i < count; i++ {
		at := idxt + 4 + i*2
		off := int(binary.BigEndian.Uint16(dr[at : at+2]))
		if off < headerLen || off >= idxt || off <= prev {
			return nil, fmt.Errorf("IDXT offset %d is out of bounds or not increasing", i)
		}
		offsets[i] = off
		prev = off
	}
	entries := make([]indexEntry, 0, count)
	for i, off := range offsets {
		entry, err := parseINDXEntry(dr[off:idxt], defs)
		if err != nil {
			return nil, fmt.Errorf("entry %d: %w", i, err)
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

func parseINDXEntry(data []byte, defs []tagDef) (indexEntry, error) {
	if len(data) < 2 {
		return indexEntry{}, fmt.Errorf("entry is truncated")
	}
	labelLen := int(data[0])
	pos := 1 + labelLen
	if pos+1 > len(data) {
		return indexEntry{}, fmt.Errorf("entry label is truncated")
	}
	entry := indexEntry{
		label: data[1:pos],
		tags:  make(map[int][]uint32),
	}
	control := data[pos]
	pos++
	for _, def := range defs {
		groups := uint32((control & def.mask) >> def.shift)
		if groups == 0 {
			continue
		}
		values := int(groups) * def.valuesPerEntry
		var vals []uint32
		for k := 0; k < values; k++ {
			v, n, err := readVWIInv(data[pos:])
			if err != nil {
				return indexEntry{}, fmt.Errorf("tag %d value: %w", def.number, err)
			}
			pos += n
			vals = append(vals, v)
		}
		entry.tags[def.number] = vals
	}
	return entry, nil
}

// readVWIInv reads the inverted variable-width integer used by INDX values
// and CNCX length prefixes: pairs of 7-bit groups, high bit set on the last
// byte.
func readVWIInv(data []byte) (uint32, int, error) {
	var value uint64
	for i := 0; i < len(data) && i < 5; i++ {
		b := data[i]
		value = (value << 7) | uint64(b&0x7f)
		if value > math.MaxUint32 {
			return 0, 0, fmt.Errorf("integer is out of range")
		}
		if b&0x80 != 0 {
			return uint32(value), i + 1, nil
		}
	}
	if len(data) >= 5 {
		return 0, 0, fmt.Errorf("integer is too long")
	}
	return 0, 0, fmt.Errorf("integer is truncated")
}

func readCNCX(cncx [][]byte, offset uint32) (string, error) {
	recIdx := int(offset >> 16)
	byteOff := int(offset & 0xffff)
	if recIdx < 0 || recIdx >= len(cncx) || byteOff >= len(cncx[recIdx]) {
		return "", fmt.Errorf("CNCX offset is out of bounds")
	}
	data := cncx[recIdx][byteOff:]
	length, n, err := readVWIInv(data)
	if err != nil {
		return "", err
	}
	if uint64(length) > uint64(len(data)-n) {
		return "", fmt.Errorf("CNCX string is truncated")
	}
	raw := data[n : n+int(length)]
	if !utf8.Valid(raw) {
		return "", fmt.Errorf("CNCX string is not valid UTF-8")
	}
	return string(raw), nil
}

func decodeOutline(idx *indxIndex) ([]outlineEntry, error) {
	entries := idx.entries
	children := make([][]int, len(entries))
	var roots []int
	for i, e := range entries {
		parentVals, ok := e.tags[21]
		if !ok {
			roots = append(roots, i)
			continue
		}
		if len(parentVals) == 0 {
			return nil, fmt.Errorf("entry %d has an empty parent tag", i)
		}
		parent := uint64(parentVals[0])
		if parent >= uint64(i) {
			return nil, fmt.Errorf("entry %d has parent %d out of order", i, parent)
		}
		children[parent] = append(children[parent], i)
	}

	// Iterative depth-first walk: parent, then its children in index order.
	type item struct {
		index int
		depth int
	}
	stack := make([]item, 0, len(entries))
	for i := len(roots) - 1; i >= 0; i-- {
		stack = append(stack, item{index: roots[i]})
	}
	outline := make([]outlineEntry, 0, len(entries))
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		e := entries[cur.index]
		labelVals, ok := e.tags[3]
		if !ok || len(labelVals) == 0 {
			return nil, fmt.Errorf("entry %d has no label", cur.index)
		}
		label, err := readCNCX(idx.cncx, labelVals[0])
		if err != nil {
			return nil, fmt.Errorf("entry %d label: %w", cur.index, err)
		}
		outline = append(outline, outlineEntry{Depth: cur.depth, Label: label})
		for i := len(children[cur.index]) - 1; i >= 0; i-- {
			stack = append(stack, item{index: children[cur.index][i], depth: cur.depth + 1})
		}
	}
	if len(outline) != len(entries) {
		return nil, fmt.Errorf("contents tree does not reach every entry")
	}
	return outline, nil
}
