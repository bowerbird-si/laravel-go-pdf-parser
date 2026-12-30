package pdfparser

import (
	"bytes"
	"errors"
	"fmt"
	"sort"
	"strconv"
)

type xrefEntry struct {
	objNum     int
	genNum     int
	offset     int
	compressed bool
	stmObjNum  int
	stmIndex   int
}

type parsedPDFData struct {
	work       workBudget
	trailer    *Header
	objects    map[string]*Object
	objectList []string
	xmpPackets []string
}

func parseRawPDF(raw []byte, cfg Config) (*parsedPDFData, error) {
	if len(raw) == 0 {
		return nil, ErrEmptyPDF
	}
	if cfg.MaxInputBytes > 0 && int64(len(raw)) > cfg.MaxInputBytes {
		return nil, &LimitError{
			Kind:   LimitInputBytes,
			Limit:  cfg.MaxInputBytes,
			Actual: int64(len(raw)),
		}
	}

	hdrIdx := bytes.Index(raw, []byte("%PDF-"))
	if hdrIdx < 0 {
		return nil, ErrMissingPDFHeader
	}
	data := raw[hdrIdx:]

	startXRefOffset, ok := findLastStartXRef(data, cfg.PDFWhitespaces)
	if !ok {
		return nil, fmt.Errorf("%w: unable to find startxref", ErrInvalidXRef)
	}

	if !isValidXRefTarget(data, startXRefOffset, cfg.PDFWhitespaces) {
		// Line-ending normalization fallback (SPEC §3.1.3 & xref.line_endings):
		// check whether CRLF -> LF places xref or XRef stream at startXRefOffset.
		normalized := bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
		if !bytes.Equal(normalized, data) && isValidXRefTarget(normalized, startXRefOffset, cfg.PDFWhitespaces) {
			data = normalized
		} else {
			return nil, fmt.Errorf("%w: invalid startxref offset %d", ErrInvalidXRef, startXRefOffset)
		}
	}

	var work workBudget
	work.limit = cfg.MaxValues
	cfg.counter = &work
	budget := &byteBudget{limit: cfg.MaxTotalDecodedBytes, inputLimit: int64(len(raw)) + (16 << 20), xrefs: make(map[int]parsedStream)}
	entries := make(map[string]xrefEntry)
	visitedOffsets := make(map[int]struct{})
	var trailer *Header
	totalXRefEntries := 0
	sections := 0

	seenObjects := make(map[int]bool)
	queue := []int{startXRefOffset}
	for len(queue) > 0 {
		off := queue[0]
		queue = queue[1:]

		if off < 0 || off >= len(data) {
			return nil, fmt.Errorf("%w: xref offset %d out of bounds", ErrInvalidXRef, off)
		}
		p := skipWSAndComments(data, off, cfg.PDFWhitespaces)
		if err := charge(&work.scanned, p-off, 256<<20, LimitXRefScanBytes); err != nil {
			return nil, err
		}
		if _, seen := visitedOffsets[p]; seen {
			continue
		}
		if cfg.MaxXRefSections > 0 && sections >= cfg.MaxXRefSections {
			return nil, &LimitError{
				Kind:   LimitXRefSections,
				Limit:  int64(cfg.MaxXRefSections),
				Actual: int64(sections + 1),
			}
		}
		visitedOffsets[p] = struct{}{}
		sections++
		section := make(map[string]xrefEntry)
		if p < len(data) && hasKeywordAt(data, p, "xref", cfg.PDFWhitespaces) {
			secTrailer, prevOffsets, err := parseClassicXRefSection(data, p, cfg, section, &totalXRefEntries)
			if err != nil {
				return nil, err
			}
			if trailer == nil {
				trailer = extractTrailerFields(secTrailer)
			}
			if hybrid, ok := secTrailer.GetRaw("XRefStm").Int(); ok && hybrid >= 0 && hybrid < len(data) && len(prevOffsets) > 0 {
				prevOffsets = prevOffsets[1:]
				start := skipWSAndComments(data, hybrid, cfg.PDFWhitespaces)
				if err := charge(&work.scanned, start-hybrid, 256<<20, LimitXRefScanBytes); err != nil {
					return nil, err
				}
				if _, seen := visitedOffsets[start]; !seen {
					visitedOffsets[start] = struct{}{}
					supplement := make(map[string]xrefEntry)
					if _, _, err := parseXRefStreamSection(data, start, cfg, budget, supplement, &totalXRefEntries, true); err != nil {
						return nil, err
					}
					active := map[int]bool{}
					for _, e := range section {
						if e.offset > 0 || e.compressed {
							active[e.objNum] = true
						}
					}
					for id, e := range supplement {
						if active[e.objNum] {
							continue
						}
						delete(section, fmt.Sprintf("%d_0", e.objNum))
						section[id] = e
					}
				}
			}
			queue = append(queue, prevOffsets...)
		} else {
			secTrailer, prevOffsets, err := parseXRefStreamSection(data, p, cfg, budget, section, &totalXRefEntries, false)
			if err != nil {
				return nil, err
			}
			if trailer == nil {
				trailer = extractTrailerFields(secTrailer)
			}
			queue = append(queue, prevOffsets...)
		}
		best := map[int]int{}
		for _, e := range section {
			best[e.objNum] = max(best[e.objNum], e.genNum)
		}
		for id, entry := range section {
			if entry.genNum != best[entry.objNum] {
				continue
			}
			if !seenObjects[entry.objNum] {
				entries[id] = entry
				seenObjects[entry.objNum] = true
			}
		}
	}
	if trailer == nil {
		trailer = NewHeader(nil)
	}

	// Encryption gate (SPEC §3.1.4 & xref.encryption_detection).
	if trailer.Has("Encrypt") && trailer.GetRaw("Encrypt").Kind() != ElementKindNull && !cfg.IgnoreEncryption {
		return nil, ErrEncryptedPDF
	}

	// Collect uncompressed entries in deterministic (objNum, genNum) order.
	uncompressed := make([]xrefEntry, 0, len(entries))
	compressedByStm := make(map[int]map[int]int) // stmObjNum -> map[objNum]stmIndex
	for _, e := range entries {
		if e.compressed {
			if compressedByStm[e.stmObjNum] == nil {
				compressedByStm[e.stmObjNum] = make(map[int]int)
			}
			compressedByStm[e.stmObjNum][e.objNum] = e.stmIndex
		} else if e.offset > 0 {
			uncompressed = append(uncompressed, e)
		}
	}
	if cfg.MaxObjects > 0 && len(uncompressed) > cfg.MaxObjects {
		return nil, &LimitError{Kind: LimitObjects, Limit: int64(cfg.MaxObjects), Actual: int64(len(uncompressed))}
	}
	sort.Slice(uncompressed, func(i, j int) bool {
		a, b := uncompressed[i], uncompressed[j]
		if a.offset != b.offset {
			return a.offset < b.offset
		}
		if a.objNum != b.objNum {
			return a.objNum < b.objNum
		}
		return a.genNum < b.genNum
	})
	ends := make(map[int]int, len(uncompressed))
	end := len(data)
	for i := len(uncompressed) - 1; i >= 0; i-- {
		off := uncompressed[i].offset
		if off < end {
			ends[off] = end
			end = off
		}
	}
	// Prefer the actual object header when multiple entries share an offset.
	unique := uncompressed[:0]
	for i := 0; i < len(uncompressed); {
		e := uncompressed[i]
		j := i + 1
		for j < len(uncompressed) && uncompressed[j].offset == e.offset {
			j++
		}
		if end, ok := ends[e.offset]; ok && j > i+1 {
			if num, gen, _, valid := parseObjHeader(data[:end], e.offset, cfg.PDFWhitespaces); valid {
				for _, candidate := range uncompressed[i:j] {
					if candidate.objNum == num && candidate.genNum == gen {
						e = candidate
						break
					}
				}
			}
		}
		unique = append(unique, e)
		i = j
	}
	uncompressed = unique
	sort.Slice(uncompressed, func(i, j int) bool {
		if uncompressed[i].objNum != uncompressed[j].objNum {
			return uncompressed[i].objNum < uncompressed[j].objNum
		}
		return uncompressed[i].genNum < uncompressed[j].genNum
	})

	// Build raw offset lookup for indirect /Length and /Filter resolution during object decoding.
	offsetByID := &indirectIndex{ends: make(map[int]int, len(ends)), offsets: make(map[string]int, len(uncompressed)), values: make(map[string]*Element)}
	for _, e := range uncompressed {
		if _, exists := offsetByID.ends[e.offset]; exists {
			continue
		}
		offsetByID.ends[e.offset] = ends[e.offset]
		offsetByID.offsets[fmt.Sprintf("%d_%d", e.objNum, e.genNum)] = e.offset
	}

	objects := make(map[string]*Object)
	var xmpPackets []string

	addObject := func(id string, obj *Object) error {
		if _, exists := objects[id]; !exists {
			if cfg.MaxObjects > 0 && len(objects) >= cfg.MaxObjects {
				return &LimitError{
					Kind:   LimitObjects,
					Limit:  int64(cfg.MaxObjects),
					Actual: int64(len(objects) + 1),
				}
			}
		}
		objects[id] = obj
		return nil
	}

	for _, e := range uncompressed {
		id := fmt.Sprintf("%d_%d", e.objNum, e.genNum)
		end, ok := ends[e.offset]
		if !ok {
			continue
		}
		delete(ends, e.offset)
		hdr, stream, err := parseIndirectObjectAt(data, e.offset, end, cfg, budget, offsetByID, 0)
		if limit := work.err(); limit != nil {
			return nil, limit
		}
		if err != nil {
			if errors.Is(err, ErrLimitExceeded) || errors.Is(err, ErrFilterDecode) || errors.Is(err, ErrUnsupportedFilter) {
				return nil, err
			}
			// Skip malformed non-fatal object entries cleanly.
			continue
		}
		if hdr == nil {
			continue
		}

		objType := hdr.GetRaw("Type").String()
		if objType == "XRef" {
			// Cross-reference streams are structural objects.
			continue
		}

		if objType == "ObjStm" {
			// Expand compressed objects from /ObjStm (SPEC §3.1.5 & xref.object_stream).
			if err := expandObjectStream(hdr, stream.data, cfg, objects, compressedByStm[e.objNum], &xmpPackets); err != nil {
				return nil, err
			}
			continue
		}

		if objType == "Metadata" && stream.present {
			xmpPackets = append(xmpPackets, string(stream.data))
		}

		obj := newObjectFromHeader(id, hdr, stream.data, stream.present)
		obj.remainingFilters = stream.remaining
		if err := addObject(id, obj); err != nil {
			return nil, err
		}
	}

	if len(objects) == 0 {
		return nil, ErrEmptyObjectList
	}

	ids := make([]string, 0, len(objects))
	for id := range objects {
		ids = append(ids, id)
	}
	sortObjectIDs(ids)

	if err := work.err(); err != nil {
		return nil, err
	}
	return &parsedPDFData{work: work,
		trailer:    trailer,
		objects:    objects,
		objectList: ids,
		xmpPackets: xmpPackets,
	}, nil
}

func sortObjectIDs(ids []string) {
	sort.Slice(ids, func(i, j int) bool {
		aObj, aGen := splitObjectID(ids[i])
		bObj, bGen := splitObjectID(ids[j])
		if aObj != bObj {
			return aObj < bObj
		}
		if aGen != bGen {
			return aGen < bGen
		}
		return ids[i] < ids[j]
	})
}

func splitObjectID(id string) (int, int) {
	for i := range len(id) {
		if id[i] == '_' {
			o, _ := strconv.Atoi(id[:i])
			g, _ := strconv.Atoi(id[i+1:])
			return o, g
		}
	}
	o, _ := strconv.Atoi(id)
	return o, 0
}

func findLastStartXRef(data []byte, ws string) (int, bool) {

	needle := []byte("startxref")
	searchEnd := len(data)
	for searchEnd > 0 {
		idx := bytes.LastIndex(data[:searchEnd], needle)
		if idx < 0 {
			return 0, false
		}
		p := skipWSAndComments(data[:searchEnd], idx+len(needle), ws)
		start := p
		for p < len(data) && data[p] >= '0' && data[p] <= '9' {
			p++
		}
		if p > start {
			off, err := strconv.Atoi(string(data[start:p]))
			if err == nil && off >= 0 {
				return off, true
			}
		}
		searchEnd = idx
	}
	return 0, false
}

func isValidXRefTarget(data []byte, off int, ws string) bool {
	if off < 0 || off >= len(data) {
		return false
	}
	p := skipWSAndComments(data, off, ws)
	if p >= len(data) {
		return false
	}
	if hasKeywordAt(data, p, "xref", ws) {
		return true
	}
	// Check for indirect object header "N G obj".
	_, _, _, ok := parseObjHeader(data, p, ws)
	return ok
}

func parseObjHeader(data []byte, pos int, ws string) (objNum, genNum, nextPos int, ok bool) {
	p := skipWSAndComments(data, pos, ws)
	s1 := p
	for p < len(data) && data[p] >= '0' && data[p] <= '9' {
		p++
	}
	if p == s1 || p >= len(data) || !isWSByte(data[p], ws) {
		return 0, 0, pos, false
	}
	on, err := strconv.Atoi(string(data[s1:p]))
	if err != nil {
		return 0, 0, pos, false
	}
	p = skipWSAndComments(data, p, ws)
	s2 := p
	for p < len(data) && data[p] >= '0' && data[p] <= '9' {
		p++
	}
	if p == s2 || p >= len(data) || !isWSByte(data[p], ws) {
		return 0, 0, pos, false
	}
	gn, err := strconv.Atoi(string(data[s2:p]))
	if err != nil {
		return 0, 0, pos, false
	}
	p = skipWSAndComments(data, p, ws)
	if !hasKeywordAt(data, p, "obj", ws) {
		return 0, 0, pos, false
	}
	return on, gn, p + 3, true
}

func readIntToken(data []byte, pos int, ws string) (int, int, bool) {
	p := skipWSAndComments(data, pos, ws)
	s := p
	for p < len(data) && data[p] >= '0' && data[p] <= '9' {
		p++
	}
	if p == s {
		return 0, pos, false
	}
	v, err := strconv.Atoi(string(data[s:p]))
	if err != nil {
		return 0, pos, false
	}
	return v, p, true
}

func parseClassicXRefSection(data []byte, pos int, cfg Config, entries map[string]xrefEntry, totalEntries *int) (*Header, []int, error) {
	ws := cfg.PDFWhitespaces
	p := pos + len("xref")

	for {
		p = skipWSAndComments(data, p, ws)
		if p >= len(data) {
			return nil, nil, ErrMissingTrailer
		}
		if hasKeywordAt(data, p, "trailer", ws) {
			p += len("trailer")
			break
		}
		firstObj, next, ok := readIntToken(data, p, ws)
		if !ok {
			return nil, nil, fmt.Errorf("%w: expected subsection start object number", ErrInvalidXRef)
		}
		count, next, ok := readIntToken(data, next, ws)
		if !ok || count < 0 {
			return nil, nil, fmt.Errorf("%w: expected subsection count", ErrInvalidXRef)
		}
		if cfg.MaxXRefEntries > 0 && (*totalEntries+count > cfg.MaxXRefEntries || count > cfg.MaxXRefEntries) {
			return nil, nil, &LimitError{
				Kind:   LimitXRefEntries,
				Limit:  int64(cfg.MaxXRefEntries),
				Actual: int64(*totalEntries) + int64(count),
			}
		}
		p = next

		for i := range count {
			p = skipWSAndComments(data, p, ws)
			if hasKeywordAt(data, p, "trailer", ws) {
				break
			}
			if len(data)-p >= 18 && data[p+10] == 32 && data[p+16] == 32 && (data[p+17] == 'n' || data[p+17] == 'f') {
				if _, err := strconv.Atoi(string(data[p : p+10])); err != nil {
					p += 18
					*totalEntries++
					continue
				}
			}
			off, next, ok := readIntToken(data, p, ws)
			if !ok {
				return nil, nil, fmt.Errorf("%w: malformed xref entry offset", ErrInvalidXRef)
			}
			gen, next, ok := readIntToken(data, next, ws)
			if !ok {
				return nil, nil, fmt.Errorf("%w: malformed xref entry generation", ErrInvalidXRef)
			}
			flagPos := skipWSAndComments(data, next, ws)
			if bytes.ContainsAny(data[next:flagPos], "\r\n") && flagPos < len(data) && data[flagPos] >= '0' && data[flagPos] <= '9' {
				break
			}
			next = flagPos
			if next >= len(data) || (data[next] != 'n' && data[next] != 'f') {
				return nil, nil, fmt.Errorf("%w: malformed xref entry flag", ErrInvalidXRef)
			}
			flag := data[next]
			p = next + 1
			*totalEntries++

			if flag == 'f' {
				sectionID := fmt.Sprintf("%d_0", firstObj+i)
				entries[sectionID] = xrefEntry{objNum: firstObj + i}
			}
			if flag == 'n' && off > 0 {
				objNum := firstObj + i
				id := fmt.Sprintf("%d_%d", objNum, gen)
				if _, exists := entries[id]; !exists {
					entries[id] = xrefEntry{
						objNum: objNum,
						genNum: gen,
						offset: off,
					}
				}
			}
		}
	}

	trailerHdr, trailerEnd, err := parseHeaderBytes(data, p, nil, ws, cfg.MaxNestingDepth, cfg.counter)
	if limit := cfg.counter.err(); limit != nil {
		return nil, nil, limit
	}
	if err != nil {
		return nil, nil, ErrMissingTrailer
	}

	var prevOffsets []int
	if prev, ok := trailerHdr.GetRaw("Prev").Int(); ok && prev > 0 {
		prevOffsets = append(prevOffsets, prev)
	}
	if xstm, ok := trailerHdr.GetRaw("XRefStm").Int(); ok && xstm >= 0 {
		prevOffsets = append([]int{xstm}, prevOffsets...)
	}
	if err := charge(&cfg.counter.scanned, trailerEnd-pos, 256<<20, LimitXRefScanBytes); err != nil {
		return nil, nil, err
	}
	return trailerHdr, prevOffsets, nil
}

func parseXRefStreamSection(data []byte, pos int, cfg Config, budget *byteBudget, entries map[string]xrefEntry, totalEntries *int, supplement bool) (*Header, []int, error) {
	hdr, stream, err := parseIndirectObjectAt(data, pos, len(data), cfg, budget, nil, 0)
	if limit := cfg.counter.err(); limit != nil {
		return nil, nil, limit
	}
	if err != nil {
		return nil, nil, err
	}
	if hdr == nil || hdr.GetRaw("Type").String() != "XRef" {
		return nil, nil, fmt.Errorf("%w: object at startxref is not /Type /XRef", ErrInvalidXRef)
	}

	if supplement && len(stream.remaining) > 0 && (stream.remaining[0] == "FlateDecode" || stream.remaining[0] == "Fl") {
		// Leave the classic entries intact when the supplemental data cannot be inflated.
		return hdr, nil, nil
	}
	decoded := stream.data
	wArr := hdr.GetRaw("W").Array()
	if len(wArr) != 3 {
		return nil, nil, fmt.Errorf("%w: XRef stream missing valid /W array", ErrInvalidXRef)
	}
	var w [3]int
	for i := range 3 {
		v, ok := wArr[i].Int()
		if !ok || v < 0 || v > 8 {
			return nil, nil, fmt.Errorf("%w: invalid /W width %d", ErrInvalidXRef, v)
		}
		w[i] = v
	}
	rowWidth := w[0] + w[1] + w[2]
	if rowWidth <= 0 {
		return nil, nil, fmt.Errorf("%w: zero XRef stream row width", ErrInvalidXRef)
	}

	size, _ := hdr.GetRaw("Size").Int()
	var indexPairs [][2]int
	if idxArr := hdr.GetRaw("Index").Array(); len(idxArr) >= 2 {
		for i := 0; i+1 < len(idxArr); i += 2 {
			first, ok1 := idxArr[i].Int()
			cnt, ok2 := idxArr[i+1].Int()
			if ok1 && ok2 && first >= 0 && cnt >= 0 {
				indexPairs = append(indexPairs, [2]int{first, cnt})
			}
		}
	} else if size > 0 {
		indexPairs = append(indexPairs, [2]int{0, size})
	}

	streamPos := 0
	for _, pair := range indexPairs {
		firstObj, count := pair[0], pair[1]
		if cfg.MaxXRefEntries > 0 && (*totalEntries+count > cfg.MaxXRefEntries || count > cfg.MaxXRefEntries) {
			return nil, nil, &LimitError{
				Kind:   LimitXRefEntries,
				Limit:  int64(cfg.MaxXRefEntries),
				Actual: int64(*totalEntries) + int64(count),
			}
		}
		for i := range count {
			if streamPos+rowWidth > len(decoded) {
				break
			}
			var f0 uint64 = 1
			if w[0] > 0 {
				f0 = readBigEndianUint(decoded[streamPos : streamPos+w[0]])
			}
			f1 := readBigEndianUint(decoded[streamPos+w[0] : streamPos+w[0]+w[1]])
			f2 := readBigEndianUint(decoded[streamPos+w[0]+w[1] : streamPos+rowWidth])
			streamPos += rowWidth
			*totalEntries++

			objNum := firstObj + i
			switch f0 {
			case 0:
				entries[fmt.Sprintf("%d_0", objNum)] = xrefEntry{objNum: objNum}
			case 1:
				gen := int(f2)
				id := fmt.Sprintf("%d_%d", objNum, gen)
				if _, exists := entries[id]; !exists && f1 > 0 && f1 < uint64(len(data)) {
					entries[id] = xrefEntry{
						objNum: objNum,
						genNum: gen,
						offset: int(f1),
					}
				}
			case 2:
				id := fmt.Sprintf("%d_0", objNum)
				if _, exists := entries[id]; !exists {
					entries[id] = xrefEntry{
						objNum:     objNum,
						genNum:     0,
						compressed: true,
						stmObjNum:  int(f1),
						stmIndex:   int(f2),
					}
				}
			}
		}
	}

	var prevOffsets []int
	if prev, ok := hdr.GetRaw("Prev").Int(); ok && prev > 0 {
		prevOffsets = append(prevOffsets, prev)
	}
	return hdr, prevOffsets, nil
}

func readBigEndianUint(b []byte) uint64 {
	var v uint64
	for _, x := range b {
		v = (v << 8) | uint64(x)
	}
	return v
}

func extractTrailerFields(src *Header) *Header {
	dst := NewHeader(nil)
	if src == nil {
		return dst
	}
	for _, key := range []string{"Size", "Root", "Encrypt", "Info", "ID"} {
		if src.Has(key) {
			dst.Set(key, src.GetRaw(key))
		}
	}
	return dst
}

type parsedStream struct {
	data      []byte
	present   bool
	remaining []string
}

func parseIndirectObjectAt(all []byte, offset, end int, cfg Config, budget *byteBudget, offsetByID *indirectIndex, depth int) (*Header, parsedStream, error) {
	ws := cfg.PDFWhitespaces
	data := all[:end]
	_, _, afterObj, ok := parseObjHeader(data, offset, ws)
	if !ok {
		return nil, parsedStream{}, fmt.Errorf("%w: invalid object header at %d", ErrInvalidXRef, offset)
	}

	p := skipWSAndComments(data, afterObj, ws)
	if p >= len(data) {
		return nil, parsedStream{}, nil
	}

	var hdr *Header
	if (p+1 < len(data) && data[p] == '<' && data[p+1] == '<') || data[p] == '[' {
		var err error
		hdr, p, err = parseHeaderBytes(data, p, nil, ws, cfg.MaxNestingDepth, cfg.counter)
		if err != nil {
			return nil, parsedStream{}, err
		}
	} else {
		// Scalar indirect object (e.g., an integer /Length or name /Filter).
		el, next, ok := parseValueIterative(data, p, nil, ws, cfg.MaxNestingDepth, true, cfg.counter)
		if !ok {
			return nil, parsedStream{}, nil
		}
		hdr = NewHeader(nil)
		hdr.Set("0", el)
		p = next
	}

	p = skipWSAndComments(data, p, ws)
	if !hasKeywordAt(data, p, "stream", ws) {
		return hdr, parsedStream{}, nil
	}

	// Skip "stream" and mandatory EOL (CRLF or LF, or CR).
	p += len("stream")
	if p < len(data) && data[p] == '\r' {
		p++
		if p < len(data) && data[p] == '\n' {
			p++
		}
	} else if p < len(data) && data[p] == '\n' {
		p++
	}

	// If RetainImageContent is false and this is an Image XObject, discard stream completely.
	if !cfg.RetainImageContent && hdr.GetRaw("Type").String() == "XObject" && hdr.GetRaw("Subtype").String() == "Image" {
		return hdr, parsedStream{}, nil
	}

	// Resolve /Length (direct or indirect with cycle guard).
	streamLen := resolveIndirectInt(all, hdr.GetRaw("Length"), cfg, offsetByID, map[string]struct{}{}, depth)

	scanEnd := len(data)
	var rawStream []byte
	if streamLen >= 0 && streamLen <= len(data)-p {
		// Verify endstream follows (allowing optional EOL whitespace).
		after := p + streamLen
		check := after
		if check < len(data) && data[check] == '\r' {
			check++
		}
		if check < len(data) && data[check] == '\n' {
			check++
		}
		for check < len(data) && check-after < 8 && isWSByte(data[check], ws) {
			check++
		}
		if hasKeywordAt(data, check, "endstream", ws) {
			scanEnd = check + 9
			rawStream = data[p : p+streamLen]
		}
	}
	if rawStream == nil {
		endIdx := bytes.Index(data[p:], []byte("endstream"))
		if endIdx < 0 {
			rawStream = data[p:]
		} else {
			scanEnd = p + endIdx + 9
			slice := data[p : p+endIdx]
			if streamLen >= 0 && streamLen <= len(slice) {
				slice = slice[:streamLen]
			} else {
				// Strip single trailing EOL before endstream.
				if bytes.HasSuffix(slice, []byte("\r\n")) {
					slice = slice[:len(slice)-2]
				} else if bytes.HasSuffix(slice, []byte("\n")) || bytes.HasSuffix(slice, []byte("\r")) {
					slice = slice[:len(slice)-1]
				}
			}
			rawStream = slice
		}
	}

	if offsetByID == nil && cfg.counter != nil {
		if err := charge(&cfg.counter.scanned, scanEnd-offset, 256<<20, LimitXRefScanBytes); err != nil {
			return nil, parsedStream{}, err
		}
	}
	// A cross-reference stream may also be listed as an ordinary indirect object.
	if cached, ok := budget.xrefs[p]; ok {
		return hdr, cached, nil
	}
	if hdr.Has("Filter") {
		if err := budget.reserveInput(len(rawStream)); err != nil {
			return nil, parsedStream{}, err
		}
	}
	stream, err := decodeStreamFilters(all, hdr, rawStream, cfg, budget, offsetByID, depth)
	if offsetByID == nil && err == nil {
		budget.xrefs[p] = stream
	}
	return hdr, stream, err
}

type indirectIndex struct {
	filters map[string][]string
	ends    map[int]int
	offsets map[string]int
	values  map[string]*Element
}

func resolveIndirectInt(data []byte, el *Element, cfg Config, index *indirectIndex, visited map[string]struct{}, depth int) int {
	value := resolveIndirectElement(data, el, cfg, index, visited, depth)
	if n, ok := value.Int(); ok {
		return n
	}
	return -1
}

func resolveIndirectElement(data []byte, el *Element, cfg Config, offsetByID *indirectIndex, visited map[string]struct{}, depth int) *Element {
	if el == nil || el.IsMissing() {
		return missingElement
	}
	id, ok := el.RefID()
	if !ok || offsetByID == nil {
		return el
	}
	maxDepth := cfg.MaxIndirectionDepth
	if maxDepth <= 0 {
		maxDepth = DefaultMaxIndirectionDepth
	}
	if depth >= maxDepth {
		return missingElement
	}
	if _, seen := visited[id]; seen {
		return missingElement
	}
	if cached, ok := offsetByID.values[id]; ok {
		return cached
	}
	offsetByID.values[id] = missingElement
	off, exists := offsetByID.offsets[id]
	if !exists {
		return missingElement
	}
	visited[id] = struct{}{}
	defer delete(visited, id)

	bounded := data[:offsetByID.ends[off]]
	_, _, afterObj, ok := parseObjHeader(bounded, off, cfg.PDFWhitespaces)
	if !ok {
		return missingElement
	}
	resolved, _, ok := parseValueIterative(bounded, afterObj, nil, cfg.PDFWhitespaces, cfg.MaxNestingDepth, false, cfg.counter)
	if !ok {
		return missingElement
	}
	if resolved.Kind() == ElementKindXRef {
		resolved = resolveIndirectElement(data, resolved, cfg, offsetByID, visited, depth+1)
	}
	offsetByID.values[id] = resolved
	return resolved
}

// Keep large image samples in their original representation for explicit decoding.
func deferImage(h *Header, limit int64) bool {
	if limit <= 0 || h.GetRaw("Subtype").String() != "Image" {
		return false
	}
	w, _ := h.GetRaw("Width").Int()
	height, _ := h.GetRaw("Height").Int()
	bits, _ := h.GetRaw("BitsPerComponent").Int()
	if w <= 0 || height <= 0 || bits <= 0 {
		return false
	}
	channels := int64(1)
	switch h.GetRaw("ColorSpace").String() {
	case "DeviceRGB":
		channels = 3
	case "DeviceCMYK":
		channels = 4
	}
	if limit > 1<<59 {
		return false
	}
	return int64(w) > (limit*8)/int64(height)/channels/int64(bits)
}

func decodeStreamFilters(data []byte, hdr *Header, raw []byte, cfg Config, budget *byteBudget, offsetByID *indirectIndex, depth int) (parsedStream, error) {
	visited := map[string]struct{}{}
	var filters []string
	id, indirect := hdr.GetRaw("Filter").RefID()
	if indirect && offsetByID != nil {
		filters = offsetByID.filters[id]
	}
	if filters == nil {
		filterEl := resolveIndirectElement(data, hdr.GetRaw("Filter"), cfg, offsetByID, visited, depth)
		switch filterEl.Kind() {
		case ElementKindName:
			filters = []string{filterEl.String()}
		case ElementKindArray:
			if n := len(filterEl.Array()); n > 64 {
				return parsedStream{}, &LimitError{Kind: LimitFilters, Limit: 64, Actual: int64(n)}
			}
			for _, item := range filterEl.Array() {
				r := resolveIndirectElement(data, item, cfg, offsetByID, visited, depth+1)
				if r.Kind() == ElementKindName {
					filters = append(filters, r.String())
				}
			}
		}

		if indirect && offsetByID != nil {
			if offsetByID.filters == nil {
				offsetByID.filters = make(map[string][]string)
			}
			offsetByID.filters[id] = filters
		}
	}
	// Resolve optional /DecodeParms (single dictionary or parallel array of dictionaries/nulls).
	var parms []*Header
	if hdr.Has("DecodeParms") {
		dpEl := resolveIndirectElement(data, hdr.GetRaw("DecodeParms"), cfg, offsetByID, visited, depth)
		switch dpEl.Kind() {
		case ElementKindStruct:
			parms = []*Header{dpEl.Header()}
		case ElementKindArray:
			if n := len(dpEl.Array()); n > 64 {
				return parsedStream{}, &LimitError{Kind: LimitFilters, Limit: 64, Actual: int64(n)}
			}
			for _, item := range dpEl.Array() {
				r := resolveIndirectElement(data, item, cfg, offsetByID, visited, depth+1)
				if r.Kind() == ElementKindStruct {
					parms = append(parms, r.Header())
				} else {
					parms = append(parms, nil)
				}
			}
		}
	}

	if len(filters) > 64 {
		return parsedStream{}, &LimitError{Kind: LimitFilters, Limit: 64, Actual: int64(len(filters))}
	}
	cur := raw
	// Keep the undecoded suffix in its original order, including the failing stage.
	finish := func(done int) (parsedStream, error) {
		if done == 0 {
			if err := budget.reserve(int64(len(raw))); err != nil {
				return parsedStream{}, err
			}
			cur = bytes.Clone(raw)
		}
		return parsedStream{data: cur, present: true, remaining: filters[done:]}, nil
	}
	if len(filters) == 0 || deferImage(hdr, cfg.DecodeMemoryLimit) {
		return finish(0)
	}
	for idx, f := range filters {
		var dp *Header
		if idx < len(parms) {
			dp = parms[idx]
		}
		earlyChange := 1
		if dp != nil {
			if ec, ok := dp.GetRaw("EarlyChange").Int(); ok {
				earlyChange = ec
			}
		}

		next, err := decodeFilterInternal(f, cur, cfg.DecodeMemoryLimit, budget, earlyChange)
		if err != nil {
			if errors.Is(err, ErrUnsupportedFilter) {
				if cfg.IgnoreMissingFilterDecoders {
					// Leave stream at prior stage.
					return finish(idx)
				}
				return parsedStream{}, err
			}
			if errors.Is(err, ErrLimitExceeded) {
				return parsedStream{}, err
			}
			if cfg.IgnoreFilterDecodingErrors {
				return finish(idx)
			}
			return parsedStream{}, err
		}

		if dp != nil {
			if pred, ok := dp.GetRaw("Predictor").Int(); ok && pred > 1 {
				cols, _ := dp.GetRaw("Columns").Int()
				colors, _ := dp.GetRaw("Colors").Int()
				bpc, _ := dp.GetRaw("BitsPerComponent").Int()
				unpred, perr := decodePredictor(next, pred, cols, colors, bpc, cfg.DecodeMemoryLimit, budget)
				if perr != nil {
					// Unknown PNG predictor in XRef streams must propagate.
					if hdr.GetRaw("Type").String() == "XRef" || !cfg.IgnoreFilterDecodingErrors || errors.Is(perr, ErrLimitExceeded) {
						return parsedStream{}, perr
					}
					return finish(idx)
				}
				next = unpred
			}
		}
		cur = next
	}

	return finish(len(filters))
}

func expandObjectStream(hdr *Header, stream []byte, cfg Config, objects map[string]*Object, owners map[int]int, xmpPackets *[]string) error {
	nVal, okN := hdr.GetRaw("N").Int()
	first, okF := hdr.GetRaw("First").Int()
	if !okN || !okF || nVal <= 0 || first < 0 || first > len(stream) {
		return nil
	}
	if cfg.MaxObjects > 0 && nVal > cfg.MaxObjects {
		return &LimitError{
			Kind:   LimitObjects,
			Limit:  int64(cfg.MaxObjects),
			Actual: int64(nVal),
		}
	}

	type pair struct {
		objNum int
		relOff int
		order  int
	}
	pairs := make([]pair, 0, min(nVal, first/4+1, 4096))
	p := 0
	prefix := stream[:first]
	for i := range nVal {
		objNum, next, ok := readIntToken(prefix, p, cfg.PDFWhitespaces)
		if !ok {
			break
		}
		relOff, next, ok := readIntToken(prefix, next, cfg.PDFWhitespaces)
		if !ok || relOff < 0 {
			break
		}
		p = next
		pairs = append(pairs, pair{objNum: objNum, relOff: relOff, order: i})
	}
	if len(pairs) == 0 {
		return nil
	}

	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].relOff != pairs[j].relOff {
			return pairs[i].relOff < pairs[j].relOff
		}
		return pairs[i].order < pairs[j].order
	})

	exact := map[int]bool{}
	for _, pr := range pairs {
		if idx, ok := owners[pr.objNum]; ok && idx == pr.order {
			exact[pr.objNum] = true
		}
	}
	body := stream[first:]
	for i, pr := range pairs {
		start := pr.relOff
		if start < 0 || start >= len(body) {
			continue
		}
		end := len(body)
		if i+1 < len(pairs) {
			end = min(end, pairs[i+1].relOff)
		}
		if idx, ok := owners[pr.objNum]; !ok || (exact[pr.objNum] && idx != pr.order) || end <= start {
			continue
		}
		slice := body[start:end]
		objHdr, _, err := parseHeaderBytes(slice, 0, nil, cfg.PDFWhitespaces, cfg.MaxNestingDepth, cfg.counter)
		if limit := cfg.counter.err(); limit != nil {
			return limit
		}
		if err != nil {
			el, _, ok := parseValueIterative(slice, 0, nil, cfg.PDFWhitespaces, cfg.MaxNestingDepth, true, cfg.counter)
			if !ok {
				continue
			}
			objHdr = NewHeader(nil)
			objHdr.Set("0", el)
		}

		id := fmt.Sprintf("%d_0", pr.objNum)
		if _, exists := objects[id]; exists {
			continue
		}
		if cfg.MaxObjects > 0 && len(objects) >= cfg.MaxObjects {
			return &LimitError{
				Kind:   LimitObjects,
				Limit:  int64(cfg.MaxObjects),
				Actual: int64(len(objects) + 1),
			}
		}
		if objHdr.GetRaw("Type").String() == "Metadata" {
			*xmpPackets = append(*xmpPackets, "")
		}
		objects[id] = newObjectFromHeader(id, objHdr, nil, false)
	}
	return nil
}
