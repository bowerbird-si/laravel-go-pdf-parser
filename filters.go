package pdfparser

import (
	"bytes"
	"compress/flate"
	"compress/zlib"
	"errors"
	"fmt"
	"io"
)

// byteBudget tracks cumulative decoded bytes across all streams in a single Parse call.
type byteBudget struct {
	inputUsed, inputLimit int64
	xrefs                 map[int]parsedStream
	limit                 int64
	used                  int64
}

func (b *byteBudget) reserveInput(n int) error {
	if b == nil || b.inputLimit == 0 {
		return nil
	}
	if int64(n) > b.inputLimit-b.inputUsed {
		return &LimitError{Kind: LimitTotalDecodedBytes, Limit: b.inputLimit, Actual: b.inputUsed + int64(n)}
	}
	b.inputUsed += int64(n)
	return nil
}

func (b *byteBudget) reserve(n int64) error {
	if b == nil || b.limit <= 0 {
		return nil
	}
	if n < 0 || b.used > b.limit-n {
		actual := b.used + n
		if n < 0 || actual < b.used {
			actual = 1<<63 - 1
		}
		return &LimitError{
			Kind:   LimitTotalDecodedBytes,
			Limit:  b.limit,
			Actual: actual,
		}
	}
	b.used += n
	return nil
}

// AvailableFilters returns the names of all implemented PDF stream filters.
// PHP equivalent: FilterHelper::getAvailableFilters().
func AvailableFilters() []string {
	return []string{
		"ASCIIHexDecode",
		"ASCII85Decode",
		"LZWDecode",
		"FlateDecode",
		"RunLengthDecode",
	}
}

// DecodeFilter decodes raw stream bytes using the named PDF stream filter.
// If limit > 0, decoding aborts with [ErrLimitExceeded] as soon as output would
// exceed limit bytes. Pass limit == 0 to disable the per-stream cap.
//
// Supported filters: ASCIIHexDecode, ASCII85Decode, LZWDecode, FlateDecode, RunLengthDecode.
// Unimplemented PDF filters (DCTDecode, JPXDecode, CCITTFaxDecode, JBIG2Decode, Crypt)
// return [ErrUnsupportedFilter]. Unknown filter names return a copy of data unchanged.
//
// PHP equivalent: FilterHelper::decodeFilter($filter, $data, $decodeMemoryLimit).
func DecodeFilter(name string, data []byte, limit int64) ([]byte, error) {
	if limit < 0 {
		return nil, fmt.Errorf("%w: decode memory limit must be >= 0", ErrInvalidOption)
	}
	return decodeFilterInternal(name, data, limit, nil, 1)
}

func normalizeFilterName(name string) string {
	switch name {
	case "AHx":
		return "ASCIIHexDecode"
	case "A85":
		return "ASCII85Decode"
	case "LZW":
		return "LZWDecode"
	case "Fl":
		return "FlateDecode"
	case "RL":
		return "RunLengthDecode"
	case "DCT":
		return "DCTDecode"
	case "CCF":
		return "CCITTFaxDecode"
	default:
		return name
	}
}

func decodeFilterInternal(name string, data []byte, streamLimit int64, budget *byteBudget, earlyChange int) ([]byte, error) {
	canon := normalizeFilterName(name)
	switch canon {
	case "FlateDecode":
		return decodeFlate(data, streamLimit, budget)
	case "LZWDecode":
		return decodeLZW(data, streamLimit, budget, earlyChange)
	case "ASCIIHexDecode":
		return decodeASCIIHex(data, streamLimit, budget)
	case "ASCII85Decode":
		return decodeASCII85(data, streamLimit, budget)
	case "RunLengthDecode":
		return decodeRunLength(data, streamLimit, budget)
	case "DCTDecode", "JPXDecode", "CCITTFaxDecode", "JBIG2Decode", "Crypt":
		return nil, &FilterError{
			Filter: name,
			Reason: "not implemented",
			Err:    ErrUnsupportedFilter,
		}
	default:
		if streamLimit > 0 && int64(len(data)) > streamLimit {
			return nil, &LimitError{Kind: LimitDecodeMemory, Limit: streamLimit, Actual: int64(len(data))}
		}
		if err := budget.reserve(int64(len(data))); err != nil {
			return nil, err
		}
		out := make([]byte, len(data))
		copy(out, data)
		return out, nil
	}
}

func readBounded(r io.Reader, streamLimit int64, budget *byteBudget) ([]byte, error) {
	var out []byte
	var buf [16 * 1024]byte
	var total int64
	for {
		n, err := r.Read(buf[:])
		if n > 0 {
			chunkLen := int64(n)
			if streamLimit > 0 && total+chunkLen > streamLimit {
				return nil, &LimitError{
					Kind:   LimitDecodeMemory,
					Limit:  streamLimit,
					Actual: total + chunkLen,
				}
			}
			if err := budget.reserve(chunkLen); err != nil {
				return nil, err
			}
			out = append(out, buf[:n]...)
			total += chunkLen
		}
		if err == io.EOF || (err == io.ErrUnexpectedEOF && len(out) > 0) {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
	}
}

func decodeFlate(data []byte, streamLimit int64, budget *byteBudget) ([]byte, error) {
	if len(data) == 0 {
		return nil, &FilterError{Filter: "FlateDecode", Reason: "empty input", Err: ErrFilterDecode}
	}

	// 1. Standard RFC 1950 zlib stream.
	zr, zerr := zlib.NewReader(bytes.NewReader(data))
	if zerr == nil {
		out, rerr := readBounded(zr, streamLimit, budget)
		cerr := zr.Close()
		if rerr == nil && (cerr == nil || cerr == io.ErrUnexpectedEOF) {
			return out, nil
		}
		if errors.Is(rerr, ErrLimitExceeded) {
			return nil, &FilterError{Filter: "FlateDecode", Err: rerr}
		}
	}

	// 2. Fallback: raw RFC 1951 DEFLATE stream (no zlib header).
	if err := budget.reserveInput(len(data)); err != nil {
		return nil, err
	}
	fr := flate.NewReader(bytes.NewReader(data))
	out, ferr := readBounded(fr, streamLimit, budget)
	fcerr := fr.Close()
	if ferr == nil && (fcerr == nil || fcerr == io.ErrUnexpectedEOF) {
		return out, nil
	}
	if errors.Is(ferr, ErrLimitExceeded) {
		return nil, &FilterError{Filter: "FlateDecode", Err: ferr}
	}

	// 3. Fallback: zlib header with corrupted/CRC32 trailer (skip 2-byte RFC 1950 header,
	// optionally 4-byte preset dictionary if FDICT bit is set, and inflate raw deflate).
	if len(data) > 2 && (data[0]&0x0F) == 8 && (int(data[0])*256+int(data[1]))%31 == 0 {
		start := 2
		if (data[1]&0x20) != 0 && len(data) > 6 {
			start = 6
		}
		if err := budget.reserveInput(len(data) - start); err != nil {
			return nil, err
		}
		fr2 := flate.NewReader(bytes.NewReader(data[start:]))
		out2, ferr2 := readBounded(fr2, streamLimit, budget)
		fcerr2 := fr2.Close()
		if ferr2 == nil && (fcerr2 == nil || fcerr2 == io.ErrUnexpectedEOF) {
			return out2, nil
		}
		if errors.Is(ferr2, ErrLimitExceeded) {
			return nil, &FilterError{Filter: "FlateDecode", Err: ferr2}
		}
	}

	return nil, &FilterError{Filter: "FlateDecode", Reason: "invalid data", Err: ErrFilterDecode}
}

func decodeLZW(data []byte, streamLimit int64, budget *byteBudget, earlyChange int) ([]byte, error) {
	if earlyChange != 0 {
		earlyChange = 1
	}

	const (
		clearCode = 256
		eodCode   = 257
		maxTable  = 4096
	)

	var (
		prefix  [maxTable]int16
		suffix  [maxTable]byte
		length  [maxTable]uint16
		scratch [maxTable]byte
	)

	initTable := func() (int, uint) {
		for i := range 256 {
			prefix[i] = -1
			suffix[i] = byte(i)
			length[i] = 1
		}
		return 258, 9
	}

	nextCode, codeWidth := initTable()

	var (
		bitBuf  uint64
		bitLen  uint
		bytePos int
	)

	readCode := func(width uint) (int, bool) {
		for bitLen < width {
			if bytePos >= len(data) {
				return 0, false
			}
			bitBuf = (bitBuf << 8) | uint64(data[bytePos])
			bytePos++
			bitLen += 8
		}
		bitLen -= width
		code := int((bitBuf >> bitLen) & ((uint64(1) << width) - 1))
		return code, true
	}

	var out []byte
	var total int64
	prevCode := -1

	writeEntry := func(code int) (byte, error) {
		n := int(length[code])
		if n <= 0 || n > maxTable {
			return 0, &FilterError{Filter: "LZWDecode", Reason: "invalid dictionary entry", Err: ErrFilterDecode}
		}
		entryLen := int64(n)
		if streamLimit > 0 && total+entryLen > streamLimit {
			return 0, &FilterError{
				Filter: "LZWDecode",
				Err: &LimitError{
					Kind:   LimitDecodeMemory,
					Limit:  streamLimit,
					Actual: total + entryLen,
				},
			}
		}
		if err := budget.reserve(entryLen); err != nil {
			return 0, &FilterError{Filter: "LZWDecode", Err: err}
		}
		cur := code
		for i := n - 1; i >= 0; i-- {
			scratch[i] = suffix[cur]
			cur = int(prefix[cur])
		}
		out = append(out, scratch[:n]...)
		total += entryLen
		return scratch[0], nil
	}

	firstByteOf := func(code int) byte {
		cur := code
		for prefix[cur] >= 0 {
			cur = int(prefix[cur])
		}
		return suffix[cur]
	}

	for {
		code, ok := readCode(codeWidth)
		if !ok {
			break
		}
		if code == eodCode {
			break
		}
		if code == clearCode {
			nextCode, codeWidth = 258, 9
			prevCode = -1
			continue
		}

		if prevCode < 0 {
			if code >= nextCode {
				return nil, &FilterError{Filter: "LZWDecode", Reason: "code out of range", Err: ErrFilterDecode}
			}
			if _, err := writeEntry(code); err != nil {
				return nil, err
			}
			prevCode = code
			continue
		}

		var firstByte byte
		if code < nextCode {
			var err error
			firstByte, err = writeEntry(code)
			if err != nil {
				return nil, err
			}
		} else if code == nextCode {
			if nextCode >= maxTable {
				return nil, &FilterError{Filter: "LZWDecode", Reason: "dictionary overflow", Err: ErrFilterDecode}
			}
			fb := firstByteOf(prevCode)
			prefix[nextCode] = int16(prevCode)
			suffix[nextCode] = fb
			length[nextCode] = length[prevCode] + 1
			var err error
			firstByte, err = writeEntry(nextCode)
			if err != nil {
				return nil, err
			}
		} else {
			return nil, &FilterError{Filter: "LZWDecode", Reason: "code out of range", Err: ErrFilterDecode}
		}

		if nextCode < maxTable {
			prefix[nextCode] = int16(prevCode)
			suffix[nextCode] = firstByte
			length[nextCode] = length[prevCode] + 1
			nextCode++
			if nextCode == 512-earlyChange && codeWidth < 10 {
				codeWidth = 10
			} else if nextCode == 1024-earlyChange && codeWidth < 11 {
				codeWidth = 11
			} else if nextCode == 2048-earlyChange && codeWidth < 12 {
				codeWidth = 12
			}
		}
		prevCode = code
	}

	if out == nil {
		out = []byte{}
	}
	return out, nil
}

func isPDFWhitespaceByte(b byte) bool {
	return b == 0x00 || b == '\t' || b == '\n' || b == '\f' || b == '\r' || b == ' '
}

func hexNibble(b byte) (byte, bool) {
	switch {
	case b >= '0' && b <= '9':
		return b - '0', true
	case b >= 'a' && b <= 'f':
		return b - 'a' + 10, true
	case b >= 'A' && b <= 'F':
		return b - 'A' + 10, true
	default:
		return 0, false
	}
}

func decodeASCIIHex(data []byte, streamLimit int64, budget *byteBudget) ([]byte, error) {
	var out []byte
	var total int64
	haveHigh := false
	var high byte
	hasEOD := false

	appendByte := func(b byte) error {
		if streamLimit > 0 && total+1 > streamLimit {
			return &FilterError{
				Filter: "ASCIIHexDecode",
				Err: &LimitError{
					Kind:   LimitDecodeMemory,
					Limit:  streamLimit,
					Actual: total + 1,
				},
			}
		}
		if err := budget.reserve(1); err != nil {
			return &FilterError{Filter: "ASCIIHexDecode", Err: err}
		}
		out = append(out, b)
		total++
		return nil
	}

	for _, b := range data {
		if b == '>' {
			hasEOD = true
			break
		}
		if isPDFWhitespaceByte(b) {
			continue
		}
		n, ok := hexNibble(b)
		if !ok {
			return nil, &FilterError{Filter: "ASCIIHexDecode", Reason: "invalid code", Err: ErrFilterDecode}
		}
		if !haveHigh {
			high = n
			haveHigh = true
		} else {
			if err := appendByte((high << 4) | n); err != nil {
				return nil, err
			}
			haveHigh = false
		}
	}

	if haveHigh {
		if !hasEOD {
			return nil, &FilterError{Filter: "ASCIIHexDecode", Reason: "odd hex digit count without EOD", Err: ErrFilterDecode}
		}
		// ISO 32000-1 §7.4.2: assume trailing '0' for odd final digit before '>'.
		if err := appendByte(high << 4); err != nil {
			return nil, err
		}
	}

	if out == nil {
		out = []byte{}
	}
	return out, nil
}

func decodeASCII85(data []byte, streamLimit int64, budget *byteBudget) ([]byte, error) {
	// Skip leading whitespace and optional "<~" prefix.
	i := 0
	for i < len(data) && isPDFWhitespaceByte(data[i]) {
		i++
	}
	if i+1 < len(data) && data[i] == '<' && data[i+1] == '~' {
		i += 2
	}

	var out []byte
	var total int64

	appendBytes := func(bs ...byte) error {
		n := int64(len(bs))
		if streamLimit > 0 && total+n > streamLimit {
			return &FilterError{
				Filter: "ASCII85Decode",
				Err: &LimitError{
					Kind:   LimitDecodeMemory,
					Limit:  streamLimit,
					Actual: total + n,
				},
			}
		}
		if err := budget.reserve(n); err != nil {
			return &FilterError{Filter: "ASCII85Decode", Err: err}
		}
		out = append(out, bs...)
		total += n
		return nil
	}

	var group [5]uint64
	groupLen := 0

	for i < len(data) {
		b := data[i]
		i++
		if isPDFWhitespaceByte(b) {
			continue
		}
		if b == '~' {
			// Skip whitespace between '~' and '>' if any? Standard requires '~>'.
			if i < len(data) && data[i] == '>' {
				break
			}
			return nil, &FilterError{Filter: "ASCII85Decode", Reason: "invalid EOD sequence", Err: ErrFilterDecode}
		}
		if b == 'z' {
			if groupLen != 0 {
				return nil, &FilterError{Filter: "ASCII85Decode", Reason: "'z' inside partial group", Err: ErrFilterDecode}
			}
			// ISO 32000-1 §7.4.3: standalone 'z' represents four zero bytes.
			if err := appendBytes(0, 0, 0, 0); err != nil {
				return nil, err
			}
			continue
		}
		if b < '!' || b > 'u' {
			return nil, &FilterError{Filter: "ASCII85Decode", Reason: "invalid character", Err: ErrFilterDecode}
		}
		group[groupLen] = uint64(b - '!')
		groupLen++
		if groupLen == 5 {
			val := (((group[0]*85+group[1])*85+group[2])*85+group[3])*85 + group[4]
			if val > 0xFFFFFFFF {
				return nil, &FilterError{Filter: "ASCII85Decode", Reason: "32-bit overflow", Err: ErrFilterDecode}
			}
			if err := appendBytes(byte(val>>24), byte(val>>16), byte(val>>8), byte(val)); err != nil {
				return nil, err
			}
			groupLen = 0
		}
	}

	if groupLen == 1 {
		return nil, &FilterError{Filter: "ASCII85Decode", Reason: "invalid trailing single character", Err: ErrFilterDecode}
	}
	if groupLen > 1 {
		for j := groupLen; j < 5; j++ {
			group[j] = 84 // 'u' - '!'
		}
		val := (((group[0]*85+group[1])*85+group[2])*85+group[3])*85 + group[4]
		if val > 0xFFFFFFFF {
			return nil, &FilterError{Filter: "ASCII85Decode", Reason: "32-bit overflow", Err: ErrFilterDecode}
		}
		full := [4]byte{byte(val >> 24), byte(val >> 16), byte(val >> 8), byte(val)}
		if err := appendBytes(full[:groupLen-1]...); err != nil {
			return nil, err
		}
	}

	if out == nil {
		out = []byte{}
	}
	return out, nil
}

func decodeRunLength(data []byte, streamLimit int64, budget *byteBudget) ([]byte, error) {
	var out []byte
	var total int64
	i := 0

	for i < len(data) {
		b := int(data[i])
		i++
		if b == 128 {
			break
		}
		if b < 128 {
			count := b + 1
			if i+count > len(data) {
				count = len(data) - i
			}
			if count <= 0 {
				break
			}
			chunkLen := int64(count)
			if streamLimit > 0 && total+chunkLen > streamLimit {
				return nil, &FilterError{
					Filter: "RunLengthDecode",
					Err: &LimitError{
						Kind:   LimitDecodeMemory,
						Limit:  streamLimit,
						Actual: total + chunkLen,
					},
				}
			}
			if err := budget.reserve(chunkLen); err != nil {
				return nil, &FilterError{Filter: "RunLengthDecode", Err: err}
			}
			out = append(out, data[i:i+count]...)
			total += chunkLen
			i += count
		} else {
			if i >= len(data) {
				break
			}
			val := data[i]
			i++
			count := 257 - b
			chunkLen := int64(count)
			if streamLimit > 0 && total+chunkLen > streamLimit {
				return nil, &FilterError{
					Filter: "RunLengthDecode",
					Err: &LimitError{
						Kind:   LimitDecodeMemory,
						Limit:  streamLimit,
						Actual: total + chunkLen,
					},
				}
			}
			if err := budget.reserve(chunkLen); err != nil {
				return nil, &FilterError{Filter: "RunLengthDecode", Err: err}
			}
			for range count {
				out = append(out, val)
			}
			total += chunkLen
		}
	}

	if out == nil {
		out = []byte{}
	}
	return out, nil
}

// decodePredictor reverses TIFF (2) or PNG (10-15) predictors per ISO 32000-1 §7.4.4.4 / RFC 2083 §6.
func decodePredictor(data []byte, predictor, columns, colors, bpc int, streamLimit int64, budget *byteBudget) ([]byte, error) {
	if predictor <= 1 {
		return data, nil
	}
	if columns <= 0 {
		columns = 1
	}
	if colors <= 0 {
		colors = 1
	}
	if bpc <= 0 {
		bpc = 8
	}

	// Guard against integer overflow when computing row dimensions.
	if int64(colors) > (1<<31)/int64(bpc) || int64(columns) > (1<<31)/(int64(colors)*int64(bpc)) {
		return nil, &FilterError{Filter: "Predictor", Reason: "invalid predictor geometry", Err: ErrFilterDecode}
	}
	bitsPerPixel := int64(colors) * int64(bpc)
	bpp64 := (bitsPerPixel + 7) / 8
	rowBits := int64(columns) * bitsPerPixel
	rowLen64 := (rowBits + 7) / 8
	if bpp64 <= 0 || rowLen64 <= 0 || rowLen64 > 1<<28 {
		return nil, &FilterError{Filter: "Predictor", Reason: "invalid predictor geometry", Err: ErrFilterDecode}
	}
	bpp := int(bpp64)
	rowLen := int(rowLen64)

	if predictor == 2 {
		// TIFF Predictor 2 (horizontal differencing, 8-bit samples).
		if bpc != 8 {
			return nil, &FilterError{Filter: "Predictor", Reason: "unsupported TIFF predictor bit depth", Err: ErrFilterDecode}
		}
		out := make([]byte, len(data))
		copy(out, data)
		for rowStart := 0; rowStart < len(out); rowStart += rowLen {
			end := rowStart + rowLen
			if end > len(out) {
				end = len(out)
			}
			for j := rowStart + bpp; j < end; j++ {
				out[j] += out[j-bpp]
			}
		}
		return out, nil
	}

	if predictor >= 10 && predictor <= 15 {
		stride := rowLen + 1
		if stride <= 1 || len(data) == 0 {
			return []byte{}, nil
		}
		if streamLimit > 0 && int64(rowLen) > streamLimit {
			return nil, &FilterError{
				Filter: "PNGPredictor",
				Err: &LimitError{
					Kind:   LimitDecodeMemory,
					Limit:  streamLimit,
					Actual: int64(rowLen),
				},
			}
		}
		numRows := (len(data) + stride - 1) / stride
		expectedOut := min(int64(len(data)), int64(numRows)*int64(rowLen))
		if streamLimit > 0 && expectedOut > streamLimit {
			return nil, &FilterError{
				Filter: "PNGPredictor",
				Err: &LimitError{
					Kind:   LimitDecodeMemory,
					Limit:  streamLimit,
					Actual: expectedOut,
				},
			}
		}
		if err := budget.reserve(expectedOut); err != nil {
			return nil, &FilterError{Filter: "PNGPredictor", Err: err}
		}

		bufRowLen := min(rowLen, len(data))
		out := make([]byte, 0, int(expectedOut))
		prevRow := make([]byte, bufRowLen)
		curRow := make([]byte, bufRowLen)

		for off := 0; off < len(data); off += stride {
			filterByte := data[off]
			rawEnd := off + stride
			if rawEnd > len(data) {
				rawEnd = len(data)
			}
			raw := data[off+1 : rawEnd]
			n := len(raw)
			if n == 0 {
				break
			}
			for j := range curRow {
				curRow[j] = 0
			}

			switch filterByte {
			case 0: // PNG None
				copy(curRow[:n], raw)
			case 1: // PNG Sub
				for j := range n {
					var left byte
					if j >= bpp {
						left = curRow[j-bpp]
					}
					curRow[j] = raw[j] + left
				}
			case 2: // PNG Up
				for j := range n {
					curRow[j] = raw[j] + prevRow[j]
				}
			case 3: // PNG Average
				for j := range n {
					var left int
					if j >= bpp {
						left = int(curRow[j-bpp])
					}
					up := int(prevRow[j])
					curRow[j] = raw[j] + byte((left+up)/2)
				}
			case 4: // PNG Paeth
				for j := range n {
					var left, upLeft byte
					if j >= bpp {
						left = curRow[j-bpp]
						upLeft = prevRow[j-bpp]
					}
					up := prevRow[j]
					curRow[j] = raw[j] + paethPredictor(left, up, upLeft)
				}
			default:
				return nil, &FilterError{
					Filter: "PNGPredictor",
					Reason: fmt.Sprintf("unknown PNG filter type %d", filterByte),
					Err:    ErrFilterDecode,
				}
			}

			out = append(out, curRow[:n]...)
			copy(prevRow, curRow)
		}
		return out, nil
	}

	return nil, &FilterError{
		Filter: "Predictor",
		Reason: fmt.Sprintf("unsupported predictor %d", predictor),
		Err:    ErrFilterDecode,
	}
}

func paethPredictor(a, b, c byte) byte {
	ia, ib, ic := int(a), int(b), int(c)
	p := ia + ib - ic
	pa := p - ia
	if pa < 0 {
		pa = -pa
	}
	pb := p - ib
	if pb < 0 {
		pb = -pb
	}
	pc := p - ic
	if pc < 0 {
		pc = -pc
	}
	if pa <= pb && pa <= pc {
		return a
	}
	if pb <= pc {
		return b
	}
	return c
}
