package pdfparser

import (
	"encoding/hex"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

// Font represents a PDF /Type /Font object with encoding, ToUnicode CMap,
// glyph widths, and text-decoding methods.
// PHP equivalent: Smalot\PdfParser\Font and its subclasses.
type Font struct {
	*Object
	table        map[uint32]string
	ranges       []codeRange
	fromBytes    int
	hasToUnicode bool
	encodingObj  *Encoding
	encodingName string
	initialized  bool
	widths       []*Element
	widthIndex   func() widthIndex
}

func newFontFromObject(obj *Object) *Font {
	return &Font{
		Object:    obj,
		fromBytes: 1,
	}
}

// Init loads the font's ToUnicode CMap and /Encoding dictionary.
// PHP equivalent: Font::init().
func (f *Font) Init() { f.initWithMaps(make(map[string]*cmapTable)) }

func (f *Font) initWithMaps(mapsByID map[string]*cmapTable) {
	if f == nil || f.initialized {
		return
	}
	f.initialized = true
	f.widthIndex = sync.OnceValue(f.buildWidthIndex)
	if f.Object == nil || f.header == nil {
		return
	}

	w := f.header.GetRaw("Widths")
	if w.Kind() == ElementKindArray {
		f.widths = w.Array()
	}
	shared := false
	if id, ok := w.RefID(); ok && f.doc != nil {
		f.widths, shared = f.doc.widths[id]
		if !shared {
			if obj := f.doc.ObjectByID(id); obj != nil && obj.header != nil {
				for _, k := range obj.header.Keys() {
					f.widths = append(f.widths, obj.header.GetRaw(k))
				}
			}
			if !f.doc.inited && f.doc.widths != nil {
				f.doc.widths[id] = f.widths
			}
		}
	}
	if !shared && f.doc != nil && !f.doc.inited {
		if err := charge(&f.doc.mappings, len(f.widths), f.doc.cfg.MaxCMapEntries, LimitCMapEntries); err != nil {
			f.doc.initErr = err
			return
		}
	}
	// Load /ToUnicode CMap if present.
	if f.header.Has("ToUnicode") {
		if tuObj := f.header.GetObject("ToUnicode"); tuObj != nil && len(tuObj.content) > 0 {
			maxSpan := DefaultMaxBFRangeSpan
			maxEntries := DefaultMaxCMapEntries
			if f.doc != nil {
				maxSpan = f.doc.cfg.MaxBFRangeSpan
				maxEntries = f.doc.cfg.MaxCMapEntries
			}
			tbl, seen := mapsByID[tuObj.id]
			if !seen {
				var err error
				tbl, err = parseToUnicodeCMap(tuObj.content, maxSpan, maxEntries)
				if f.doc != nil && !f.doc.inited {
					if err != nil {
						f.doc.initErr = err
						return
					}
					if tbl != nil {
						for _, v := range tbl.entries {
							if err := charge(&f.doc.targets, len(v), 16*1024*1024, LimitTextBytes); err != nil {
								f.doc.initErr = err
								return
							}
						}
						f.doc.mappings += tbl.mappings
						if f.doc.mappings > maxEntries {
							f.doc.initErr = &LimitError{Kind: LimitCMapEntries, Limit: int64(maxEntries), Actual: int64(f.doc.mappings)}
							return
						}
					}
				}
				mapsByID[tuObj.id] = tbl
			}
			if tbl != nil {
				if tbl.widthIndex == nil {
					source := &Font{table: tbl.entries, ranges: tbl.ranges}
					tbl.widthIndex = sync.OnceValue(source.buildWidthIndex)
				}
				f.widthIndex = tbl.widthIndex
				f.table = tbl.entries
				f.ranges = tbl.ranges
				f.fromBytes = tbl.fromBytes
				f.hasToUnicode = true
			}
		}
	}

	// Load /Encoding (named, indirect dictionary, or inline dictionary).
	if f.header.Has("Encoding") {
		raw := f.header.GetRaw("Encoding")
		switch raw.Kind() {
		case ElementKindName:
			f.encodingName = raw.String()
		case ElementKindStruct:
			if raw.Header() != nil {
				enc := NewEncoding(f.doc, raw.Header())
				if err := enc.Init(); err == nil {
					f.encodingObj = enc
					f.encodingName = enc.BaseEncoding()
				}
			}
		case ElementKindXRef:
			if f.doc != nil {
				if id, ok := raw.RefID(); ok {
					if obj := f.doc.ObjectByID(id); obj != nil && obj.header != nil {
						enc, known := f.doc.encCache[id]
						if !known {
							enc = NewEncoding(f.doc, obj.header)
							enc.indirect = true
							if enc.Init() != nil {
								enc = nil
							}
							if !f.doc.inited && f.doc.encCache != nil {
								f.doc.encCache[id] = enc
							}
						}
						if enc != nil {
							f.encodingObj = enc
							f.encodingName = enc.BaseEncoding()
						}
					}
				}
			}
		}
	}
}

// Name returns the font's /BaseFont name or "[Unknown]" if absent.
// PHP equivalent: Font::getName().
func (f *Font) Name() string {
	if f == nil || f.Object == nil || f.header == nil || !f.header.Has("BaseFont") {
		return "[Unknown]"
	}
	if s := f.header.GetRaw("BaseFont").String(); s != "" {
		return s
	}
	return "[Unknown]"
}

// Type returns the font's /Subtype (e.g., "Type1", "TrueType", "Type0").
// PHP equivalent: Font::getType().
func (f *Font) Type() string {
	if f == nil || f.Object == nil || f.header == nil {
		return ""
	}
	return f.header.GetRaw("Subtype").String()
}

// EncodingName returns the font's encoding name, defaulting to "Ansi".
func (f *Font) EncodingName() string {
	if f == nil {
		return "Ansi"
	}
	if !f.initialized {
		f.Init()
	}
	if f.encodingName != "" {
		return f.encodingName
	}
	return "Ansi"
}

// Details returns font metadata including Name, Type, Encoding, and header fields.
// PHP equivalent: Font::getDetails($deep = true).
func (f *Font) Details(deep bool) map[string]any {
	return f.detailsWithVisited(deep, map[string]struct{}{}, 0)
}

func (f *Font) detailsWithVisited(deep bool, visited map[string]struct{}, depth int) map[string]any {
	out := make(map[string]any)
	if f == nil {
		return out
	}
	if !f.initialized {
		f.Init()
	}
	if f.Object != nil && f.header != nil {
		for k, v := range f.header.detailsWithVisited(deep, visited, depth) {
			out[k] = v
		}
	}
	out["Name"] = f.Name()
	out["Type"] = f.Type()
	out["Encoding"] = f.EncodingName()
	return out
}

// SetTable replaces the font's code-to-UTF-8 translation table.
// PHP equivalent: Font::setTable($table).
func (f *Font) SetTable(table map[uint32]string) {
	if f == nil {
		return
	}
	cp := make(map[uint32]string, len(table))
	for k, v := range table {
		cp[k] = v
	}
	f.widthIndex = sync.OnceValue(f.buildWidthIndex)
	f.table = cp
	f.ranges = nil
	f.hasToUnicode = len(cp) > 0
}

func (f *Font) lookup(code uint32) (string, bool) {
	if v, ok := f.table[code]; ok {
		return v, true
	}
	i := sort.Search(len(f.ranges), func(i int) bool { return f.ranges[i].hi >= code })
	if i < len(f.ranges) {
		r := f.ranges[i]
		if code >= r.lo && code <= r.hi {
			return r.prefix + Uchr(float64(r.base+code-r.lo)), true
		}
	}
	return "", false
}

// TranslateChar looks up the raw byte sequence char in the font's translation table.
// When unmapped: if useDefault is true, returns "?"; if false, returns the raw char
// (or WinAnsi unicode scalar when single byte with WinAnsiEncoding).
// PHP equivalent: Font::translateChar($char, $useDefault = true).
func (f *Font) TranslateChar(char []byte, useDefault bool) string {
	if f == nil || len(char) == 0 {
		if useDefault {
			return "?"
		}
		return ""
	}
	if !f.initialized {
		f.Init()
	}
	var code uint32
	for _, b := range char {
		code = (code << 8) | uint32(b)
	}
	if f.table != nil {
		if s, ok := f.lookup(code); ok {
			return s
		}
	}
	if useDefault {
		return "?"
	}
	if len(char) == 1 && f.encodingObj != nil && f.encodingObj.BaseEncoding() == "WinAnsiEncoding" {
		if cp, ok := f.encodingObj.TranslateChar(int(char[0])); ok {
			return string(cp)
		}
	}
	return string(char)
}

// DecodeContent decodes a raw PDF byte string (after literal/hex unescaping) to UTF-8.
// PHP equivalent: Font::decodeContent($text).
func (f *Font) DecodeContent(raw []byte) (string, error) {
	x := new(extraction)
	return x.result(f.decodeContent(raw, x))
}
func (x *extraction) result(s string) (string, error) {
	if x.failure != nil {
		return "", x.failure
	}
	if len(s) > 16<<20 {
		return "", &LimitError{Kind: LimitTextBytes, Limit: 16 << 20, Actual: int64(len(s))}
	}
	return s, nil
}

// ActualText is a replacement string, independent of the selected font.
func (f *Font) decodeActualText(raw []byte, x *extraction) string {
	if !utf8.Valid(raw) {
		return f.decodeContent(raw, x)
	}
	if x.failure == nil {
		x.failure = charge(&x.decoded, 2*len(raw), x.decodeLimit, LimitTextDecodeBytes)
	}
	if x.failure != nil {
		return ""
	}
	return string(raw)
}

func (f *Font) decodeContent(raw []byte, x *extraction) string {
	if x.decodeLimit == 0 {
		x.decodeLimit = 128 << 20
	}
	if x.failure != nil {
		return ""
	}
	x.failure = charge(&x.decoded, len(raw), x.decodeLimit, LimitTextDecodeBytes)
	if x.failure != nil {
		return ""
	}
	s := f.decodeBytes(raw, x)
	if x.failure == nil {
		x.failure = charge(&x.decoded, len(s), x.decodeLimit, LimitTextDecodeBytes)
	}
	if x.failure != nil {
		return ""
	}
	return s
}
func (f *Font) decodeBytes(raw []byte, x *extraction) string {
	if len(raw) == 0 {
		return ""
	}
	// 1. UTF-16BE BOM takes precedence.
	if len(raw) >= 2 && raw[0] == 0xFE && raw[1] == 0xFF {
		return decodeUTF16BE(raw[2:])
	}

	if f != nil && !f.initialized {
		f.Init()
	}

	// 2. ToUnicode CMap translation.
	if f != nil && f.hasToUnicode && f.table != nil {
		step := f.fromBytes
		if step <= 0 {
			step = 1
		}

		var sb strings.Builder
		for i := 0; i < len(raw); i += step {
			end := i + step
			if end > len(raw) {
				end = len(raw)
			}
			chunk := raw[i:end]
			var code uint32
			for _, b := range chunk {
				code = (code << 8) | uint32(b)
			}
			if mapped, ok := f.lookup(code); ok {
				if !x.accept(len(mapped)) {
					return ""
				}
				sb.WriteString(mapped)
				continue
			}
			sb.WriteString(f.TranslateChar(chunk, false))
		}
		s := sb.String()
		if !utf8.ValidString(s) {
			return string([]rune(s))
		}
		return s
	}
	// 3. Encoding dictionary or named encoding.
	if f != nil {
		if f.encodingObj != nil {
			return f.encodingObj.DecodeBytes(raw)
		}
		if f.encodingName != "" {
			return decodeNamedEncoding(f.encodingName, raw)
		}
	}

	// 4. Fallback: UTF-8 if valid, else Windows-1252.
	if utf8.Valid(raw) {
		return string(raw)
	}
	return decodeSingleByteTable(raw, &winAnsiTable)
}

// TextCommand represents a single operand inside a Tj or TJ command for [Font.DecodeText].
type TextCommand struct {
	Type    string // "(", "<", "n", or ""
	Content string
}

// DecodeText decodes an array of Tj/TJ string and kerning-number operands into UTF-8 text,
// applying the TJ word-spacing heuristic using Config.FontSpaceLimit.
// PHP equivalent: Font::decodeText($commands, $fontFactor = 4).
func (f *Font) DecodeText(commands []TextCommand, fontFactor float64) (string, error) {
	x := new(extraction)
	return x.result(f.decodeText(commands, fontFactor, x))
}
func (f *Font) decodeText(commands []TextCommand, fontFactor float64, x *extraction) string {
	if fontFactor == 0 {
		fontFactor = 4
	}
	spaceLimit := DefaultFontSpaceLimit
	if f != nil && f.Object != nil && f.doc != nil {
		spaceLimit = f.doc.cfg.FontSpaceLimit
	}
	threshold := float64(spaceLimit) * math.Abs(fontFactor) / 4.0

	// Group string fragments into word slots split whenever numeric adjustment < threshold.
	type wordSlot struct {
		parts [][]byte
	}
	slots := []wordSlot{{}}

	for _, cmd := range commands {
		switch cmd.Type {
		case "n":
			v, err := strconv.ParseFloat(strings.TrimSpace(cmd.Content), 64)
			if err == nil && v < threshold {
				slots = append(slots, wordSlot{})
			}
		case "(":
			raw := unescapeLiteralString([]byte(cmd.Content))
			slots[len(slots)-1].parts = append(slots[len(slots)-1].parts, raw)
		case "<":
			raw := decodeHexContentBytes(cmd.Content)
			slots[len(slots)-1].parts = append(slots[len(slots)-1].parts, raw)
		default:
			if cmd.Content != "" {
				slots[len(slots)-1].parts = append(slots[len(slots)-1].parts, []byte(cmd.Content))
			}
		}
	}

	words := make([]string, 0, len(slots))
	for _, slot := range slots {
		if len(slot.parts) == 0 {
			continue
		}
		var combined []byte
		for _, p := range slot.parts {
			combined = append(combined, p...)
		}
		before := x.output
		decoded := f.decodeContent(combined, x)
		if x.failure != nil || !x.accept(max(0, len(decoded)-(x.output-before))) {
			return ""
		}
		decoded = strings.ReplaceAll(decoded, "\t", " ")
		words = append(words, decoded)
	}

	if len(words) == 0 {
		return ""
	}

	// Remove interior word slots that consist solely of spaces, preserving leading/trailing slots.
	filtered := make([]string, 0, len(words))
	for idx, w := range words {
		isInterior := idx > 0 && idx < len(words)-1
		if isInterior && strings.Trim(w, " ") == "" {
			continue
		}
		filtered = append(filtered, w)
	}

	// Join words with single space, collapsing a trailing space on the left word with the join space
	// (so "a " + "b" -> "a b", and "a " + " b" -> "a  b").
	var sb strings.Builder
	for idx, w := range filtered {
		if idx == 0 {
			sb.WriteString(w)
			continue
		}
		cur := sb.String()
		if strings.HasSuffix(cur, " ") {
			sb.WriteString(w)
		} else {
			sb.WriteByte(' ')
			sb.WriteString(w)
		}
	}
	return sb.String()
}

func decodeHexContentBytes(s string) []byte {
	digits := make([]byte, 0, len(s))
	for i := range len(s) {
		if _, ok := hexNibble(s[i]); ok {
			digits = append(digits, s[i])
		}
	}
	if len(digits)%2 != 0 {
		digits = append(digits, '0')
	}
	out := make([]byte, len(digits)/2)
	_, _ = hex.Decode(out, digits)
	return out
}

// CalculateTextWidth sums glyph widths from /FirstChar, /LastChar, and /Widths
// for each character in text. Characters lacking a width entry are returned in missing.
// Returns nil width if no character in text had a width entry.
// PHP equivalent: Font::calculateTextWidth($text, &$missing).
func (f *Font) CalculateTextWidth(text string) (*float64, []string) {
	missing := []string{}
	if f == nil || f.Object == nil || f.header == nil {
		for _, r := range text {
			missing = append(missing, string(r))
		}
		return nil, missing
	}
	if !f.initialized {
		f.Init()
	}

	firstChar, okFirst := f.header.GetRaw("FirstChar").Int()
	lastChar, okLast := f.header.GetRaw("LastChar").Int()
	widthArr := f.widths

	if !okFirst || !okLast || len(widthArr) == 0 {
		for _, r := range text {
			missing = append(missing, string(r))
		}
		return nil, missing
	}

	index := f.widthIndex()
	reverse, spans := index.reverse, index.spans
	var total float64
	foundAny := false
	for _, r := range text {
		ch := string(r)
		code, ok := reverse[ch]
		if !ok {
			cp := uint32(r)
			i := sort.Search(len(spans), func(i int) bool { return spans[i].hi >= cp })
			if i < len(spans) && spans[i].lo <= cp {
				code = int(spans[i].base + (cp - spans[i].lo))
				ok = true
			}
		}
		if !ok || code < firstChar || code > lastChar {
			missing = append(missing, ch)
			continue
		}
		idx := code - firstChar
		if idx < 0 || idx >= len(widthArr) {
			missing = append(missing, ch)
			continue
		}
		w, okW := widthArr[idx].Float()
		if !okW {
			missing = append(missing, ch)
			continue
		}
		total += w
		foundAny = true
	}

	if !foundAny {
		return nil, missing
	}
	return &total, missing
}

// --- Static Font String Helpers (SPEC §3.7 font.string_helpers) ---

// DecodeOctal decodes octal escape sequences (\d, \dd, \ddd) and escaped
// parentheses/backslashes (\(, \), \\) in a single pass without corrupting
// escaped backslashes.
// PHP equivalent: Font::decodeOctal($text).
func DecodeOctal(text string) string {
	var out []byte
	i := 0
	n := len(text)
	for i < n {
		if text[i] != '\\' {
			out = append(out, text[i])
			i++
			continue
		}
		if i+1 >= n {
			out = append(out, '\\')
			break
		}
		next := text[i+1]
		switch next {
		case '\\', '(', ')':
			out = append(out, next)
			i += 2
		default:
			if next >= '0' && next <= '7' {
				val := int(next - '0')
				j := i + 2
				for k := 0; k < 2 && j < n && text[j] >= '0' && text[j] <= '7'; k++ {
					val = val*8 + int(text[j]-'0')
					j++
				}
				out = append(out, byte(val&0xFF))
				i = j
			} else {
				out = append(out, '\\', next)
				i += 2
			}
		}
	}
	return string(out)
}

// DecodeEntities decodes #XX two-hex-digit byte escapes in PDF names.
// PHP equivalent: Font::decodeEntities($text).
func DecodeEntities(text string) string {
	if !strings.ContainsRune(text, '#') {
		return text
	}
	out := make([]byte, 0, len(text))
	i := 0
	n := len(text)
	for i < n {
		if text[i] == '#' && i+2 < n {
			hi, ok1 := hexNibble(text[i+1])
			lo, ok2 := hexNibble(text[i+2])
			if ok1 && ok2 {
				out = append(out, (hi<<4)|lo)
				i += 3
				continue
			}
		}
		out = append(out, text[i])
		i++
	}
	return string(out)
}

// DecodeHexadecimal decodes <...> hexadecimal string chunks inside text,
// ignoring internal whitespace and leaving XML inputs containing "<?xml" untouched.
// If addBraces is true, decoded chunks are wrapped in (...) with escaped backslashes/parens.
// PHP equivalent: Font::decodeHexadecimal($hexa, $addBraces = false).
func DecodeHexadecimal(hexa string, addBraces bool) string {
	if strings.Contains(hexa, "<?xml") {
		return hexa
	}
	var sb strings.Builder
	i := 0
	n := len(hexa)
	for i < n {
		if hexa[i] == '<' {
			end := strings.IndexByte(hexa[i+1:], '>')
			if end >= 0 {
				inner := hexa[i+1 : i+1+end]
				valid := true
				digits := make([]byte, 0, len(inner))
				for j := range len(inner) {
					b := inner[j]
					if isPDFWhitespaceByte(b) {
						continue
					}
					if _, ok := hexNibble(b); !ok {
						valid = false
						break
					}
					digits = append(digits, b)
				}
				if valid && len(digits) > 0 {
					if len(digits)%2 != 0 {
						digits = append(digits, '0')
					}
					decoded := make([]byte, len(digits)/2)
					_, _ = hex.Decode(decoded, digits)
					if addBraces {
						sb.WriteByte('(')
						for _, b := range decoded {
							if b == '\\' || b == '(' || b == ')' {
								sb.WriteByte('\\')
							}
							sb.WriteByte(b)
						}
						sb.WriteByte(')')
					} else {
						sb.Write(decoded)
					}
					i = i + 1 + end + 1
					continue
				}
			}
		}
		sb.WriteByte(hexa[i])
		i++
	}
	return sb.String()
}

// DecodeUnicode decodes a UTF-16BE string prefixed with BOM (0xFE 0xFF) to UTF-8,
// leaving non-BOM strings unchanged.
// PHP equivalent: Font::decodeUnicode($text).
func DecodeUnicode(text string) string {
	return DecodeUnicodeBytes([]byte(text))
}

// DecodeUnicodeBytes decodes UTF-16BE bytes prefixed with BOM (0xFE 0xFF) to UTF-8,
// returning string(raw) unchanged when no BOM is present.
func DecodeUnicodeBytes(raw []byte) string {
	if len(raw) >= 2 && raw[0] == 0xFE && raw[1] == 0xFF {
		return decodeUTF16BE(raw[2:])
	}
	return string(raw)
}

// Uchr converts a numeric Unicode code point to a UTF-8 string, returning "?"
// for non-finite, negative, or out-of-range values.
// PHP equivalent: Font::uchr($code).
func Uchr(code float64) string {
	if math.IsNaN(code) || math.IsInf(code, 0) || code < 0 || code > float64(utf8.MaxRune) {
		return "?"
	}
	r := rune(code)
	if !utf8.ValidRune(r) {
		return "?"
	}
	return string(r)
}

type widthIndex struct {
	reverse map[string]int
	spans   []codeRange
}

func (f *Font) buildWidthIndex() widthIndex {
	// Invert translation table (UTF-8 string -> character code).
	reverse := make(map[string]int)
	if f.table != nil {
		for code, str := range f.table {
			if _, exists := reverse[str]; !exists {
				reverse[str] = int(code)
			}
		}
	} else if f.encodingObj != nil {
		for c := range 256 {
			if r, ok := f.encodingObj.TranslateChar(c); ok {
				s := string(r)
				if _, exists := reverse[s]; !exists {
					reverse[s] = c
				}
			}
		}
	} else {
		for c := range 256 {
			s := string(winAnsiTable[c])
			if _, exists := reverse[s]; !exists {
				reverse[s] = c
			}
		}
	}

	spans := make([]codeRange, 0, len(f.ranges))
	for _, span := range f.ranges {
		if span.prefix == "" {
			spans = append(spans, codeRange{lo: span.base, hi: span.base + (span.hi - span.lo), base: span.lo})
		}
	}
	spans = normalizeRanges(spans)
	return widthIndex{reverse, spans}
}
