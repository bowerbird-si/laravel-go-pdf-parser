package pdfparser

import (
	"container/heap"
	"encoding/hex"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

type codeRange struct {
	lo, hi, base uint32
	prefix       string
}
type cmapTable struct {
	widthIndex func() widthIndex
	ranges     []codeRange
	mappings   int
	fromBytes  int
	toBytes    int
	entries    map[uint32]string
}

// ParseToUnicodeCMap parses a PDF /ToUnicode CMap stream per ISO 32000-1 §9.10.3
// and Adobe Technical Note #5014, enforcing maxBFRangeSpan and maxCMapEntries.
func parseToUnicodeCMap(data []byte, maxBFRangeSpan, maxCMapEntries int) (*cmapTable, error) {
	if maxBFRangeSpan <= 0 {
		maxBFRangeSpan = DefaultMaxBFRangeSpan
	}
	if maxCMapEntries <= 0 {
		maxCMapEntries = DefaultMaxCMapEntries
	}

	tbl := &cmapTable{
		fromBytes: 1,
		toBytes:   2,
		entries:   make(map[uint32]string),
	}

	s := string(data)
	setFrom := false

	// 1. Parse begincodespacerange ... endcodespacerange
	pos := 0
	for {
		startIdx := indexWord(s, "begincodespacerange", pos)
		if startIdx < 0 {
			break
		}
		secStart := startIdx + len("begincodespacerange")
		endIdx := indexWord(s, "endcodespacerange", secStart)
		if endIdx < 0 {
			break
		}
		hexTokens := extractHexTokens(s[secStart:endIdx])
		if len(hexTokens) >= 2 && !setFrom {
			tbl.fromBytes = max(1, len(hexTokens[0])/2)
			tbl.toBytes = max(1, len(hexTokens[1])/2)
			setFrom = true
		}
		pos = endIdx + len("endcodespacerange")
	}

	// 2. Parse beginbfchar ... endbfchar
	pos = 0
	for {
		startIdx := indexWord(s, "beginbfchar", pos)
		if startIdx < 0 {
			break
		}
		secStart := startIdx + len("beginbfchar")
		endIdx := indexWord(s, "endbfchar", secStart)
		if endIdx < 0 {
			break
		}
		hexTokens := extractHexTokens(s[secStart:endIdx])
		for i := 0; i+1 < len(hexTokens); i += 2 {
			if tbl.mappings >= maxCMapEntries {
				return nil, &LimitError{
					Kind:   LimitCMapEntries,
					Limit:  int64(maxCMapEntries),
					Actual: int64(tbl.mappings + 1),
				}
			}
			srcHex := hexTokens[i]
			dstHex := hexTokens[i+1]
			if i == 0 && len(srcHex) >= 2 {
				tbl.fromBytes = max(1, len(srcHex)/2)
			}
			code, ok := parseCMapHexCode(srcHex)
			if !ok {
				continue
			}
			tbl.mappings++
			tbl.entries[code] = decodeCMapDestHex(dstHex)
			if len(tbl.entries[code]) > 256 {
				return nil, &LimitError{Kind: LimitCMapTargetBytes, Limit: 256, Actual: int64(len(tbl.entries[code]))}
			}
		}
		pos = endIdx + len("endbfchar")
	}

	// 3. Parse beginbfrange ... endbfrange
	pos = 0
	for {
		startIdx := indexWord(s, "beginbfrange", pos)
		if startIdx < 0 {
			break
		}
		secStart := startIdx + len("beginbfrange")
		endIdx := indexWord(s, "endbfrange", secStart)
		if endIdx < 0 {
			break
		}
		if err := parseBFRangeSection(s[secStart:endIdx], tbl, maxBFRangeSpan, maxCMapEntries); err != nil {
			return nil, err
		}
		pos = endIdx + len("endbfrange")
	}

	tbl.ranges = normalizeRanges(tbl.ranges)
	return tbl, nil
}

func indexWord(s, word string, from int) int {
	for from < len(s) {
		idx := strings.Index(s[from:], word)
		if idx < 0 {
			return -1
		}
		abs := from + idx
		beforeOK := abs == 0 || isCMapSep(s[abs-1])
		afterPos := abs + len(word)
		afterOK := afterPos >= len(s) || isCMapSep(s[afterPos])
		if beforeOK && afterOK {
			return abs
		}
		from = abs + 1
	}
	return -1
}

func isCMapSep(b byte) bool {
	return isPDFWhitespaceByte(b) || isPDFDelimiter(b)
}

func extractHexTokens(section string) []string {
	var tokens []string
	i := 0
	n := len(section)
	for i < n {
		if section[i] == '%' {
			for i < n && section[i] != '\n' && section[i] != '\r' {
				i++
			}
			continue
		}
		if section[i] == '<' {
			end := strings.IndexByte(section[i+1:], '>')
			if end < 0 {
				break
			}
			raw := section[i+1 : i+1+end]
			tokens = append(tokens, cleanHexString(raw))
			i = i + 1 + end + 1
			continue
		}
		i++
	}
	return tokens
}

func cleanHexString(s string) string {
	var sb strings.Builder
	sb.Grow(len(s))
	for i := range len(s) {
		if _, ok := hexNibble(s[i]); ok {
			sb.WriteByte(s[i])
		}
	}
	return sb.String()
}

func parseCMapHexCode(h string) (uint32, bool) {
	if h == "" || len(h) > 8 {
		return 0, false
	}
	v, err := strconv.ParseUint(h, 16, 32)
	if err != nil {
		return 0, false
	}
	return uint32(v), true
}

func decodeCMapDestHex(h string) string {
	if h == "" {
		return ""
	}
	if len(h)%2 != 0 {
		h = "0" + h
	}
	if len(h) == 2 {
		v, err := strconv.ParseUint(h, 16, 32)
		if err != nil {
			return ""
		}
		return string(rune(v))
	}
	// Pad to multiple of 4 hex digits (UTF-16BE code units).
	if len(h)%4 != 0 {
		h = strings.Repeat("0", 4-(len(h)%4)) + h
	}
	raw, err := hex.DecodeString(h)
	if err != nil {
		return ""
	}
	n := len(raw) / 2
	u16 := make([]uint16, n)
	for i := range n {
		u16[i] = uint16(raw[2*i])<<8 | uint16(raw[2*i+1])
	}
	runes := utf16.Decode(u16)
	var sb strings.Builder
	sb.Grow(len(runes))
	for _, r := range runes {
		if utf8.ValidRune(r) {
			sb.WriteRune(r)
		} else {
			sb.WriteRune(utf8.RuneError)
		}
	}
	return sb.String()
}

func parseBFRangeSection(section string, tbl *cmapTable, maxSpan, maxEntries int) error {
	i := 0
	n := len(section)

	skipWS := func() {
		for i < n {
			if isPDFWhitespaceByte(section[i]) {
				i++
				continue
			}
			if section[i] == '%' {
				for i < n && section[i] != '\n' && section[i] != '\r' {
					i++
				}
				continue
			}
			break
		}
	}

	readHex := func() (string, bool) {
		skipWS()
		if i >= n || section[i] != '<' {
			return "", false
		}
		end := strings.IndexByte(section[i+1:], '>')
		if end < 0 {
			i = n
			return "", false
		}
		raw := cleanHexString(section[i+1 : i+1+end])
		i = i + 1 + end + 1
		return raw, true
	}

	for i < n {
		fromHex, ok := readHex()
		if !ok {
			i++
			continue
		}
		toHex, ok := readHex()
		if !ok {
			break
		}
		fromCode, ok1 := parseCMapHexCode(fromHex)
		toCode, ok2 := parseCMapHexCode(toHex)
		if !ok1 || !ok2 || toCode < fromCode {
			// Skip destination token cleanly.
			skipWS()
			if i < n && section[i] == '[' {
				if closeIdx := strings.IndexByte(section[i:], ']'); closeIdx >= 0 {
					i += closeIdx + 1
				} else {
					break
				}
			} else {
				_, _ = readHex()
			}
			continue
		}

		skipWS()
		if strings.HasPrefix(section[i:], "<>") {
			i += 2
			continue
		}
		span := uint64(toCode) - uint64(fromCode)
		if span >= uint64(maxSpan) {
			return &LimitError{
				Kind:   LimitBFRangeSpan,
				Limit:  int64(maxSpan),
				Actual: int64(span + 1),
			}
		}

		skipWS()
		if i >= n {
			break
		}

		if section[i] == '[' {
			// Array form: <from> <to> [<dst1> <dst2> ...]
			i++
			curCode := fromCode
			for i < n {
				skipWS()
				if i >= n {
					break
				}
				if section[i] == ']' {
					i++
					break
				}
				dstHex, ok := readHex()
				if !ok {
					i++
					continue
				}
				if curCode <= toCode {
					if tbl.mappings >= maxEntries {
						return &LimitError{
							Kind:   LimitCMapEntries,
							Limit:  int64(maxEntries),
							Actual: int64(tbl.mappings + 1),
						}
					}
					tbl.mappings++
					tbl.entries[curCode] = decodeCMapDestHex(dstHex)
					if len(tbl.entries[curCode]) > 256 {
						return &LimitError{Kind: LimitCMapTargetBytes, Limit: 256, Actual: int64(len(tbl.entries[curCode]))}
					}
					if curCode == ^uint32(0) {
						break
					}
					curCode++
				}
			}
		} else if section[i] == '<' {
			// Offset form: <from> <to> <dstStart>
			dstHex, ok := readHex()
			if !ok {
				continue
			}
			if len(dstHex) == 0 {
				continue
			}
			if len(dstHex)%4 != 0 && len(dstHex) > 2 {
				dstHex = strings.Repeat("0", 4-(len(dstHex)%4)) + dstHex
			}
			var prefixStr string
			var lastUnit uint32
			if len(dstHex) <= 4 {
				v, err := strconv.ParseUint(dstHex, 16, 32)
				if err != nil {
					continue
				}
				lastUnit = uint32(v)
			} else {
				prefixStr = decodeCMapDestHex(dstHex[:len(dstHex)-4])
				v, err := strconv.ParseUint(dstHex[len(dstHex)-4:], 16, 32)
				if err != nil {
					continue
				}
				lastUnit = uint32(v)
				if lastUnit >= 0xdc00 && lastUnit <= 0xdfff && len(dstHex) >= 8 {
					high, err := strconv.ParseUint(dstHex[len(dstHex)-8:len(dstHex)-4], 16, 16)
					if err == nil && high >= 0xd800 && high <= 0xdbff {
						prefixStr = decodeCMapDestHex(dstHex[:len(dstHex)-8])
						lastUnit = uint32(utf16.DecodeRune(rune(high), rune(lastUnit)))
					}
				}
			}
			if tbl.mappings >= maxEntries {
				return &LimitError{Kind: LimitCMapEntries, Limit: int64(maxEntries), Actual: int64(tbl.mappings + 1)}
			}
			if len(prefixStr)+4 > 256 {
				return &LimitError{Kind: LimitCMapTargetBytes, Limit: 256, Actual: int64(len(prefixStr) + 4)}
			}
			tbl.mappings++
			tbl.ranges = append(tbl.ranges, codeRange{fromCode, toCode, lastUnit, prefixStr})
		}
	}

	return nil
}

// Higher source indices take precedence between successive endpoints.
type rangePriority []int

func (h rangePriority) Len() int           { return len(h) }
func (h rangePriority) Less(i, j int) bool { return h[i] > h[j] }
func (h rangePriority) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *rangePriority) Push(v any)        { *h = append(*h, v.(int)) }
func (h *rangePriority) Pop() any          { n := len(*h) - 1; v := (*h)[n]; *h = (*h)[:n]; return v }

func normalizeRanges(src []codeRange) []codeRange {
	ordered := true
	for i := 1; i < len(src); i++ {
		if src[i-1].hi >= src[i].lo {
			ordered = false
			break
		}
	}
	if ordered {
		return src
	}
	type event struct {
		at    uint64
		index int
	}
	events := make([]event, 0, 2*len(src))
	for i, r := range src {
		events = append(events, event{uint64(r.lo), i}, event{uint64(r.hi) + 1, -1})
	}
	sort.Slice(events, func(i, j int) bool { return events[i].at < events[j].at })
	out := make([]codeRange, 0, len(src))
	var active rangePriority
	for i, e := range events {
		if e.index >= 0 {
			heap.Push(&active, e.index)
		}
		if i+1 == len(events) || events[i+1].at == e.at {
			continue
		}
		for len(active) > 0 && uint64(src[active[0]].hi) < e.at {
			heap.Pop(&active)
		}
		if len(active) > 0 {
			r := src[active[0]]
			lo := uint32(e.at)
			out = append(out, codeRange{lo, uint32(events[i+1].at - 1), r.base + lo - r.lo, r.prefix})
		}
	}
	return out
}
