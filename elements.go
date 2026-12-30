package pdfparser

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

// ElementKind identifies the PDF object syntax kind of an [Element].
type ElementKind int

const (
	// ElementKindMissing represents an absent dictionary entry.
	// PHP equivalent: ElementMissing.
	ElementKindMissing ElementKind = iota
	// ElementKindNull represents the PDF null object.
	// PHP equivalent: ElementNull.
	ElementKindNull
	// ElementKindBoolean represents a PDF boolean (true or false).
	// PHP equivalent: ElementBoolean.
	ElementKindBoolean
	// ElementKindNumeric represents a PDF integer or real number.
	// PHP equivalent: ElementNumeric.
	ElementKindNumeric
	// ElementKindName represents a PDF name object (/Name).
	// PHP equivalent: ElementName.
	ElementKindName
	// ElementKindString represents a PDF literal string (...).
	// PHP equivalent: ElementString.
	ElementKindString
	// ElementKindHexa represents a PDF hexadecimal string (<...>).
	// PHP equivalent: ElementHexa.
	ElementKindHexa
	// ElementKindDate represents a PDF date string (D:...).
	// PHP equivalent: ElementDate.
	ElementKindDate
	// ElementKindArray represents a PDF array ([...]).
	// PHP equivalent: ElementArray.
	ElementKindArray
	// ElementKindStruct represents an inline PDF dictionary (<< ... >>).
	// PHP equivalent: ElementStruct / Header.
	ElementKindStruct
	// ElementKindXRef represents a PDF indirect object reference (N G R).
	// PHP equivalent: ElementXRef.
	ElementKindXRef
)

// Element represents a parsed PDF syntax value inside a [Header] or array.
// PHP equivalent: Smalot\PdfParser\Element and its subclasses.
type Element struct {
	kind     ElementKind
	isInt, b bool
	str      string
	raw      *[]byte // original unescaped bytes for string/hexa
	num      float64
	intVal   int64
	doc      *Document
	*elementExtra
}
type elementExtra struct {
	arr    []*Element
	header *Header
	refObj int
	refGen int
}

var missingElement = &Element{kind: ElementKindMissing}

// NewMissingElement returns the missing element sentinel.
// PHP equivalent: new ElementMissing().
func NewMissingElement() *Element { return missingElement }

// Kind returns the syntax kind of the element.
func (e *Element) Kind() ElementKind {
	if e == nil {
		return ElementKindMissing
	}
	return e.kind
}

// IsMissing reports whether the element is nil or [ElementKindMissing].
func (e *Element) IsMissing() bool {
	return e == nil || e.kind == ElementKindMissing
}

// String formats the element as a string matching PHP's __toString().
func (e *Element) String() string {
	if e == nil {
		return ""
	}
	switch e.kind {
	case ElementKindMissing:
		return ""
	case ElementKindNull:
		return "null"
	case ElementKindBoolean:
		if e.b {
			return "true"
		}
		return "false"
	case ElementKindNumeric:
		return formatPDFNumber(e.num, e.isInt, e.intVal)
	case ElementKindName, ElementKindString, ElementKindHexa, ElementKindDate:
		return e.str
	case ElementKindXRef:
		return fmt.Sprintf("#Obj#%d_%d", e.refObj, e.refGen)
	case ElementKindArray:
		var out strings.Builder
		stack := []*Element{e}
		for len(stack) > 0 {
			v := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if v == nil {
				out.WriteByte(',')
				continue
			}
			if v.kind != ElementKindArray {
				out.WriteString(v.String())
				continue
			}
			for i := len(v.arr) - 1; i >= 0; i-- {
				if i != len(v.arr)-1 {
					stack = append(stack, nil)
				}
				if v.arr[i] != nil {
					stack = append(stack, v.arr[i])
				}
			}
		}
		return out.String()
	case ElementKindStruct:
		return ""
	default:
		return ""
	}
}

// Content returns the Go value held by the element.
// PHP equivalent: Element::getContent().
func (e *Element) Content() any {
	if e == nil {
		return nil
	}
	switch e.kind {
	case ElementKindMissing, ElementKindNull:
		return nil
	case ElementKindBoolean:
		return e.b
	case ElementKindNumeric:
		if e.isInt {
			return int(e.intVal)
		}
		return e.num
	case ElementKindName, ElementKindString, ElementKindHexa, ElementKindDate:
		return e.str
	case ElementKindXRef:
		return fmt.Sprintf("%d_%d", e.refObj, e.refGen)
	case ElementKindArray:
		return e.arr
	case ElementKindStruct:
		return e.header
	default:
		return nil
	}
}

// RawBytes returns the raw decoded bytes for string/hexa elements, or []byte(e.String()) otherwise.
func (e *Element) RawBytes() []byte {
	if e == nil {
		return nil
	}
	if e.raw != nil {
		out := make([]byte, len(*e.raw))
		copy(out, *e.raw)
		return out
	}
	return []byte(e.String())
}

// Int returns the integer value of a numeric element if available.
func (e *Element) Int() (int, bool) {
	if e == nil || e.kind != ElementKindNumeric {
		return 0, false
	}
	if e.isInt {
		return int(e.intVal), true
	}
	return int(e.num), true
}

// Float returns the float64 value of a numeric element if available.
func (e *Element) Float() (float64, bool) {
	if e == nil || e.kind != ElementKindNumeric {
		return 0, false
	}
	return e.num, true
}

// Bool returns the boolean value of a boolean element if available.
func (e *Element) Bool() (bool, bool) {
	if e == nil || e.kind != ElementKindBoolean {
		return false, false
	}
	return e.b, true
}

// Date returns the parsed timestamp for a date element.
func (e *Element) Date() (time.Time, bool) {
	if e == nil || e.kind != ElementKindDate {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, e.str)
	return t, err == nil
}

// Array returns the child elements for an array element.
func (e *Element) Array() []*Element {
	if e == nil || e.kind != ElementKindArray {
		return nil
	}
	return e.arr
}

// Header returns the inline dictionary [Header] for a struct element.
func (e *Element) Header() *Header {
	if e == nil || e.kind != ElementKindStruct {
		return nil
	}
	return e.header
}

// RefID returns the normalized indirect object ID ("N_G") for an xref reference element.
func (e *Element) RefID() (string, bool) {
	if e == nil || e.kind != ElementKindXRef {
		return "", false
	}
	return fmt.Sprintf("%d_%d", e.refObj, e.refGen), true
}

// Equals compares the element against val (string, int, float64, bool).
// [ElementKindMissing] always returns false. [ElementKindXRef] matches its object number or "N_G" ID.
// PHP equivalent: Element::equals($value).
func (e *Element) Equals(val any) bool {
	if e == nil || e.kind == ElementKindMissing {
		return false
	}
	if e.kind == ElementKindXRef {
		switch v := val.(type) {
		case int:
			return e.refObj == v
		case int64:
			return int64(e.refObj) == v
		case string:
			return v == fmt.Sprintf("%d_%d", e.refObj, e.refGen) || v == e.String()
		}
		return false
	}
	switch v := val.(type) {
	case string:
		return e.String() == v
	case bool:
		return e.kind == ElementKindBoolean && e.b == v
	case int:
		return e.kind == ElementKindNumeric && e.num == float64(v)
	case int64:
		return e.kind == ElementKindNumeric && e.num == float64(v)
	case float64:
		return e.kind == ElementKindNumeric && e.num == v
	default:
		return false
	}
}

// Details converts an array or struct element to nested Go maps/slices/scalars.
// PHP equivalent: ElementArray::getDetails($deep) / Header::getDetails($deep).
func (e *Element) Details(deep bool) any {
	return e.detailsWithVisited(deep, map[string]struct{}{}, 0)
}

func (e *Element) detailsWithVisited(deep bool, visited map[string]struct{}, depth int) any {
	if e == nil || e.kind == ElementKindMissing {
		return ""
	}
	switch e.kind {
	case ElementKindArray:
		out := make([]any, 0, len(e.arr))
		for _, item := range e.arr {
			out = append(out, arrayItemDetail(item, deep, visited, depth+1))
		}
		return out
	case ElementKindStruct:
		if e.header == nil {
			return map[string]any{}
		}
		return e.header.detailsWithVisited(deep, visited, depth+1)
	case ElementKindXRef:
		if e.doc != nil && depth < maxDetailDepth(e.doc) {
			id := fmt.Sprintf("%d_%d", e.refObj, e.refGen)
			if _, seen := visited[id]; !seen {
				if obj := e.doc.ObjectByID(id); obj != nil {
					visited[id] = struct{}{}
					det := obj.detailsWithVisited(false, visited, depth+1)
					delete(visited, id)
					return det
				}
			}
		}
		return e.String()
	case ElementKindNumeric:
		if e.isInt {
			return int(e.intVal)
		}
		return e.num
	case ElementKindBoolean:
		return e.b
	case ElementKindNull:
		return nil
	default:
		return e.String()
	}
}

func arrayItemDetail(item *Element, deep bool, visited map[string]struct{}, depth int) any {
	if item == nil {
		return nil
	}
	switch item.kind {
	case ElementKindNumeric:
		if item.isInt {
			return int(item.intVal)
		}
		return item.num
	case ElementKindArray:
		if !deep {
			return item.String()
		}
		return item.detailsWithVisited(true, visited, depth)
	case ElementKindStruct:
		if !deep {
			return map[string]any{}
		}
		return item.detailsWithVisited(true, visited, depth)
	case ElementKindXRef:
		if deep && item.doc != nil && depth < maxDetailDepth(item.doc) {
			id := fmt.Sprintf("%d_%d", item.refObj, item.refGen)
			if _, seen := visited[id]; !seen {
				if obj := item.doc.ObjectByID(id); obj != nil {
					visited[id] = struct{}{}
					det := obj.detailsWithVisited(false, visited, depth+1)
					delete(visited, id)
					return det
				}
			}
		}
		return item.String()
	default:
		return item.String()
	}
}

func maxDetailDepth(doc *Document) int {
	if doc != nil && doc.cfg.MaxIndirectionDepth > 0 {
		return doc.cfg.MaxIndirectionDepth
	}
	return DefaultMaxIndirectionDepth
}

func formatPDFNumber(v float64, isInt bool, intVal int64) string {
	if isInt {
		return strconv.FormatInt(intVal, 10)
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func formatISODate(t time.Time) string {
	_, offset := t.Zone()
	if offset == 0 {
		return t.UTC().Format("2006-01-02T15:04:05+00:00")
	}
	return t.Format("2006-01-02T15:04:05-07:00")
}

// Header represents an ordered PDF dictionary (or indexed array wrapper) attached
// to a PDF object, inline struct, or document trailer.
// PHP equivalent: Smalot\PdfParser\Header.
type Header struct {
	order    []string
	elements map[string]*Element
	doc      *Document
}

// NewHeader creates an empty [Header].
func NewHeader(doc *Document) *Header {
	return &Header{
		elements: make(map[string]*Element),
		doc:      doc,
	}
}

// Set stores an element under key in the header, preserving insertion order.
func (h *Header) Set(key string, el *Element) {
	if h.elements == nil {
		h.elements = make(map[string]*Element)
	}
	if _, exists := h.elements[key]; !exists {
		h.order = append(h.order, key)
	}
	h.elements[key] = el
}

// Has reports whether key exists in the header.
// PHP equivalent: Header::has($name).
func (h *Header) Has(key string) bool {
	if h == nil {
		return false
	}
	_, ok := h.elements[key]
	return ok
}

// Keys returns the header keys in insertion order.
func (h *Header) Keys() []string {
	if h == nil {
		return nil
	}
	out := make([]string, len(h.order))
	copy(out, h.order)
	return out
}

// Elements returns a shallow copy of the raw elements map (unresolved).
// PHP equivalent: Header::getElements().
func (h *Header) Elements() map[string]*Element {
	if h == nil {
		return nil
	}
	out := make(map[string]*Element, len(h.elements))
	for k, v := range h.elements {
		out[k] = v
	}
	return out
}

// GetRaw returns the raw [Element] for key without resolving indirect references,
// or [NewMissingElement] if absent.
func (h *Header) GetRaw(key string) *Element {
	if h == nil {
		return missingElement
	}
	el, ok := h.elements[key]
	if !ok || el == nil {
		return missingElement
	}
	return el
}

// Get resolves key in the header. If the entry is an indirect reference and a
// [Document] is attached, it returns the referenced [*Object] (or [NewMissingElement]
// if missing). Otherwise it returns the [*Element] (or [NewMissingElement]).
// PHP equivalent: Header::get($name).
func (h *Header) Get(key string) any {
	if h == nil {
		return missingElement
	}
	el, ok := h.elements[key]
	if !ok || el == nil {
		return missingElement
	}
	if el.kind == ElementKindXRef {
		if h.doc != nil {
			if obj := h.doc.ObjectByID(fmt.Sprintf("%d_%d", el.refObj, el.refGen)); obj != nil {
				return obj
			}
		}
		return missingElement
	}
	if el.kind == ElementKindStruct && el.header != nil {
		return el.header
	}
	return el
}

// GetObject resolves key to a referenced [*Object] if key is an indirect reference
// pointing to an existing object in the document.
func (h *Header) GetObject(key string) *Object {
	obj, _ := h.Get(key).(*Object)
	return obj
}

// GetElement resolves key to an [*Element], following indirect references if needed
// (not returning *Object). Returns [NewMissingElement] if missing.
func (h *Header) GetElement(key string) *Element {
	if h == nil {
		return missingElement
	}
	el, ok := h.elements[key]
	if !ok || el == nil {
		return missingElement
	}
	return el
}

// Details converts header entries into a Go map of strings, slices, and nested maps.
// PHP equivalent: Header::getDetails($deep = true).
func (h *Header) Details(deep bool) map[string]any {
	return h.detailsWithVisited(deep, map[string]struct{}{}, 0)
}

func (h *Header) detailsWithVisited(deep bool, visited map[string]struct{}, depth int) map[string]any {
	out := make(map[string]any)
	if h == nil {
		return out
	}
	maxDepth := maxDetailDepth(h.doc)
	for _, k := range h.order {
		el := h.elements[k]
		if el == nil || el.kind == ElementKindMissing {
			continue
		}
		switch el.kind {
		case ElementKindStruct:
			if deep && el.header != nil && depth < maxDepth {
				out[k] = el.header.detailsWithVisited(true, visited, depth+1)
			}
		case ElementKindArray:
			if deep && depth < maxDepth {
				out[k] = el.detailsWithVisited(true, visited, depth+1)
			}
		case ElementKindXRef:
			if deep && h.doc != nil && depth < maxDepth {
				id := fmt.Sprintf("%d_%d", el.refObj, el.refGen)
				if _, seen := visited[id]; !seen {
					if obj := h.doc.ObjectByID(id); obj != nil {
						visited[id] = struct{}{}
						out[k] = obj.detailsWithVisited(false, visited, depth+1)
						delete(visited, id)
					}
				}
			}
		default:
			out[k] = el.String()
		}
	}
	return out
}

func (h *Header) attachDoc(doc *Document) {
	if h == nil {
		return
	}
	hStack := []*Header{h}
	var eStack []*Element
	for len(hStack) > 0 || len(eStack) > 0 {
		for len(hStack) > 0 {
			cur := hStack[len(hStack)-1]
			hStack = hStack[:len(hStack)-1]
			cur.doc = doc
			for _, el := range cur.elements {
				if el != nil {
					eStack = append(eStack, el)
				}
			}
		}
		for len(eStack) > 0 {
			cur := eStack[len(eStack)-1]
			eStack = eStack[:len(eStack)-1]
			cur.doc = doc
			if cur.Header() != nil {
				hStack = append(hStack, cur.header)
			}
			for _, child := range cur.Array() {
				if child != nil && child.kind != ElementKindNumeric {
					eStack = append(eStack, child)
				}
			}
		}
	}
}

// --- Lexing & Parsing ---

func isWSByte(b byte, ws string) bool {
	if ws == "" || ws == DefaultPDFWhitespaces {
		return b == 0x00 || b == '\t' || b == '\n' || b == '\f' || b == '\r' || b == ' '
	}
	return strings.IndexByte(ws, b) >= 0
}

func isPDFDelimiter(b byte) bool {
	switch b {
	case '(', ')', '<', '>', '[', ']', '{', '}', '/', '%':
		return true
	default:
		return false
	}
}

// skipWSAndComments advances pos past all PDF whitespace and %... comments iteratively.
func skipWSAndComments(data []byte, pos int, ws string) int {
	n := len(data)
	for pos < n {
		b := data[pos]
		if isWSByte(b, ws) {
			pos++
			continue
		}
		if b == '%' {
			pos++
			for pos < n && data[pos] != '\n' && data[pos] != '\r' {
				pos++
			}
			continue
		}
		break
	}
	return pos
}

// ParseElementName parses a PDF name (/...) at offset.
// PHP equivalent: ElementName::parse($content, $document, $offset).
func ParseElementName(content string, doc *Document, offset *int) (*Element, bool) {
	data := []byte(content)
	pos := 0
	if offset != nil {
		pos = *offset
	}
	el, next, ok := parseName(data, pos, doc, DefaultPDFWhitespaces)
	if ok && offset != nil {
		*offset = next
	}
	return el, ok
}

func parseName(data []byte, pos int, doc *Document, ws string) (*Element, int, bool) {
	pos = skipWSAndComments(data, pos, ws)
	if pos >= len(data) || data[pos] != '/' {
		return nil, pos, false
	}
	pos++
	start := pos
	for pos < len(data) && !isWSByte(data[pos], ws) && !isPDFDelimiter(data[pos]) {
		pos++
	}
	decoded := DecodeEntities(string(data[start:pos]))
	return &Element{kind: ElementKindName, str: decoded, doc: doc}, pos, true
}

// ParseElementNumeric parses a PDF integer or real number at offset.
// PHP equivalent: ElementNumeric::parse($content, $document, $offset).
func ParseElementNumeric(content string, doc *Document, offset *int) (*Element, bool) {
	data := []byte(content)
	pos := 0
	if offset != nil {
		pos = *offset
	}
	el, next, ok := parseNumeric(data, pos, doc, DefaultPDFWhitespaces, nil)
	if ok && offset != nil {
		*offset = next
	}
	return el, ok
}

func parseNumeric(data []byte, pos int, doc *Document, ws string, counter *workBudget) (*Element, int, bool) {
	pos = skipWSAndComments(data, pos, ws)
	if pos >= len(data) {
		return nil, pos, false
	}
	start := pos
	if data[pos] == '+' || data[pos] == '-' {
		pos++
	}
	hasDigit := false
	hasDot := false
	for pos < len(data) {
		b := data[pos]
		if b >= '0' && b <= '9' {
			hasDigit = true
			pos++
		} else if b == '.' && !hasDot {
			hasDot = true
			pos++
		} else {
			break
		}
	}
	if !hasDigit {
		return nil, start, false
	}
	if pos < len(data) && !isWSByte(data[pos], ws) && !isPDFDelimiter(data[pos]) {
		return nil, start, false
	}
	raw := string(data[start:pos])
	if !hasDot {
		if iv, err := strconv.ParseInt(raw, 10, 64); err == nil {
			if counter != nil && iv >= 0 && iv < 256 {
				if counter.small == nil {
					counter.small = new([256]*Element)
				}
				slot := &counter.small[iv]
				if *slot == nil {
					*slot = &Element{kind: ElementKindNumeric, num: float64(iv), isInt: true, intVal: iv, doc: doc}
				}
				return *slot, pos, true
			}
			return &Element{
				kind:   ElementKindNumeric,
				num:    float64(iv),
				isInt:  true,
				intVal: iv,
				doc:    doc,
			}, pos, true
		}
	}
	fv, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(fv) || math.IsInf(fv, 0) {
		return nil, start, false
	}
	return &Element{kind: ElementKindNumeric, num: fv, doc: doc}, pos, true
}

// ParseElementBoolean parses a PDF boolean (true/false) at offset.
// PHP equivalent: ElementBoolean::parse($content, $document, $offset).
func ParseElementBoolean(content string, doc *Document, offset *int) (*Element, bool) {
	data := []byte(content)
	pos := 0
	if offset != nil {
		pos = *offset
	}
	el, next, ok := parseBoolean(data, pos, doc, DefaultPDFWhitespaces)
	if ok && offset != nil {
		*offset = next
	}
	return el, ok
}

func parseBoolean(data []byte, pos int, doc *Document, ws string) (*Element, int, bool) {
	pos = skipWSAndComments(data, pos, ws)
	if pos+4 <= len(data) && strings.EqualFold(string(data[pos:pos+4]), "true") {
		end := pos + 4
		if end == len(data) || isWSByte(data[end], ws) || isPDFDelimiter(data[end]) {
			return &Element{kind: ElementKindBoolean, b: true, doc: doc}, end, true
		}
	}
	if pos+5 <= len(data) && strings.EqualFold(string(data[pos:pos+5]), "false") {
		end := pos + 5
		if end == len(data) || isWSByte(data[end], ws) || isPDFDelimiter(data[end]) {
			return &Element{kind: ElementKindBoolean, b: false, doc: doc}, end, true
		}
	}
	return nil, pos, false
}

// ParseElementNull parses the PDF null keyword at offset.
// PHP equivalent: ElementNull::parse($content, $document, $offset).
func ParseElementNull(content string, doc *Document, offset *int) (*Element, bool) {
	data := []byte(content)
	pos := 0
	if offset != nil {
		pos = *offset
	}
	el, next, ok := parseNull(data, pos, doc, DefaultPDFWhitespaces)
	if ok && offset != nil {
		*offset = next
	}
	return el, ok
}

func parseNull(data []byte, pos int, doc *Document, ws string) (*Element, int, bool) {
	pos = skipWSAndComments(data, pos, ws)
	if pos+4 <= len(data) && strings.EqualFold(string(data[pos:pos+4]), "null") {
		end := pos + 4
		if end == len(data) || isWSByte(data[end], ws) || isPDFDelimiter(data[end]) {
			return &Element{kind: ElementKindNull, doc: doc}, end, true
		}
	}
	return nil, pos, false
}

// ParseElementXRef parses an indirect reference (N G R) at offset.
// PHP equivalent: ElementXRef::parse($content, $document, $offset).
func ParseElementXRef(content string, doc *Document, offset *int) (*Element, bool) {
	data := []byte(content)
	pos := 0
	if offset != nil {
		pos = *offset
	}
	el, next, ok := parseXRefRef(data, pos, doc, DefaultPDFWhitespaces)
	if ok && offset != nil {
		*offset = next
	}
	return el, ok
}

func parseXRefRef(data []byte, pos int, doc *Document, ws string) (*Element, int, bool) {
	p := skipWSAndComments(data, pos, ws)
	start1 := p
	for p < len(data) && data[p] >= '0' && data[p] <= '9' {
		p++
	}
	if p == start1 || p >= len(data) || !isWSByte(data[p], ws) {
		return nil, pos, false
	}
	objNum, err := strconv.Atoi(string(data[start1:p]))
	if err != nil {
		return nil, pos, false
	}
	p = skipWSAndComments(data, p, ws)
	start2 := p
	for p < len(data) && data[p] >= '0' && data[p] <= '9' {
		p++
	}
	if p == start2 || p >= len(data) || !isWSByte(data[p], ws) {
		return nil, pos, false
	}
	genNum, err := strconv.Atoi(string(data[start2:p]))
	if err != nil {
		return nil, pos, false
	}
	p = skipWSAndComments(data, p, ws)
	if p >= len(data) || data[p] != 'R' {
		return nil, pos, false
	}
	p++
	if p < len(data) && !isWSByte(data[p], ws) && !isPDFDelimiter(data[p]) {
		return nil, pos, false
	}
	return &Element{kind: ElementKindXRef, elementExtra: &elementExtra{refObj: objNum, refGen: genNum}, doc: doc}, p, true
}

// ParseElementString parses a PDF literal string (...) at offset.
// PHP equivalent: ElementString::parse($content, $document, $offset).
func ParseElementString(content string, doc *Document, offset *int) (*Element, bool) {
	data := []byte(content)
	pos := 0
	if offset != nil {
		pos = *offset
	}
	el, next, ok := parseLiteralString(data, pos, doc, DefaultPDFWhitespaces)
	if ok && offset != nil {
		*offset = next
	}
	return el, ok
}

// unescapeLiteralString decodes the body of a PDF literal string in a single pass
// per ISO 32000-1 §7.3.4.2 Table 3 (no sentinel-collision replacements).
func unescapeLiteralString(raw []byte) []byte {
	out := make([]byte, 0, len(raw))
	i := 0
	n := len(raw)
	for i < n {
		b := raw[i]
		if b != '\\' {
			out = append(out, b)
			i++
			continue
		}
		i++
		if i >= n {
			break
		}
		esc := raw[i]
		switch esc {
		case 'n':
			out = append(out, '\n')
			i++
		case 'r':
			out = append(out, '\r')
			i++
		case 't':
			out = append(out, '\t')
			i++
		case 'b':
			out = append(out, '\b')
			i++
		case 'f':
			out = append(out, '\f')
			i++
		case '(', ')', '\\', '/', ' ':
			out = append(out, esc)
			i++
		case '\r':
			i++
			if i < n && raw[i] == '\n' {
				i++
			}
		case '\n':
			i++
		default:
			if esc >= '0' && esc <= '7' {
				val := int(esc - '0')
				i++
				for k := 0; k < 2 && i < n && raw[i] >= '0' && raw[i] <= '7'; k++ {
					val = val*8 + int(raw[i]-'0')
					i++
				}
				out = append(out, byte(val&0xFF))
			} else {
				// ISO 32000-1 Table 3: reverse solidus is ignored before other characters.
				out = append(out, esc)
				i++
			}
		}
	}
	return out
}

func scanLiteralStringBounds(data []byte, pos int) (rawBody []byte, nextPos int, ok bool) {
	if pos >= len(data) || data[pos] != '(' {
		return nil, pos, false
	}
	start := pos + 1
	i := start
	depth := 1
	n := len(data)
	for i < n && depth > 0 {
		b := data[i]
		if b == '\\' {
			i += 2
			if i > n {
				i = n
			}
			continue
		}
		if b == '(' {
			depth++
		} else if b == ')' {
			depth--
			if depth == 0 {
				return data[start:i], i + 1, true
			}
		}
		i++
	}
	return nil, pos, false
}

func parseLiteralString(data []byte, pos int, doc *Document, ws string) (*Element, int, bool) {
	pos = skipWSAndComments(data, pos, ws)
	rawBody, next, ok := scanLiteralStringBounds(data, pos)
	if !ok {
		return nil, pos, false
	}
	decoded := unescapeLiteralString(rawBody)
	str := DecodeUnicodeBytes(decoded)
	return &Element{
		kind: ElementKindString,
		str:  str,
		raw:  distinctRaw(decoded, str),
		doc:  doc,
	}, next, true
}

// ParseElementHexa parses a PDF hexadecimal string (<...>) at offset.
// PHP equivalent: ElementHexa::parse($content, $document, $offset).
func ParseElementHexa(content string, doc *Document, offset *int) (*Element, bool) {
	data := []byte(content)
	pos := 0
	if offset != nil {
		pos = *offset
	}
	el, next, ok := parseHexaString(data, pos, doc, DefaultPDFWhitespaces)
	if ok && offset != nil {
		*offset = next
	}
	return el, ok
}

func parseHexaString(data []byte, pos int, doc *Document, ws string) (*Element, int, bool) {
	pos = skipWSAndComments(data, pos, ws)
	if pos >= len(data) || data[pos] != '<' {
		return nil, pos, false
	}
	if pos+1 < len(data) && data[pos+1] == '<' {
		return nil, pos, false
	}
	end := bytes.IndexByte(data[pos+1:], '>')
	if end < 0 {
		return nil, pos, false
	}
	inner := data[pos+1 : pos+1+end]
	next := pos + 1 + end + 1

	// Strip non-hex characters (whitespace, etc.).
	hexDigits := make([]byte, 0, len(inner))
	for _, b := range inner {
		if _, ok := hexNibble(b); ok {
			hexDigits = append(hexDigits, b)
		}
	}
	if len(hexDigits)%2 != 0 {
		hexDigits = append(hexDigits, '0')
	}

	raw := make([]byte, len(hexDigits)/2)
	_, _ = hex.Decode(raw, hexDigits)

	var str string
	if len(raw) >= 2 && raw[0] == 0xFE && raw[1] == 0xFF {
		str = decodeUTF16BE(raw[2:])
	} else if len(raw) >= 2 && raw[0] == 0x00 && len(raw)%2 == 0 {
		str = decodeUTF16BE(raw)
	} else {
		str = string(raw)
	}

	return &Element{
		kind: ElementKindString,
		str:  str,
		raw:  distinctRaw(raw, str),
		doc:  doc,
	}, next, true
}

func decodeUTF16BE(b []byte) string {
	n := len(b) / 2
	if n == 0 {
		return ""
	}
	u16 := make([]uint16, n)
	for i := range n {
		u16[i] = uint16(b[2*i])<<8 | uint16(b[2*i+1])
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

// ParseElementDate parses a PDF date string (D:...) at offset.
// PHP equivalent: ElementDate::parse($content, $document, $offset).
func ParseElementDate(content string, doc *Document, offset *int) (*Element, bool) {
	data := []byte(content)
	pos := 0
	if offset != nil {
		pos = *offset
	}
	el, next, ok := parseDateElement(data, pos, doc, DefaultPDFWhitespaces)
	if ok && offset != nil {
		*offset = next
	}
	return el, ok
}

func parseDateElement(data []byte, pos int, doc *Document, ws string) (*Element, int, bool) {
	p := skipWSAndComments(data, pos, ws)
	if p >= len(data) {
		return nil, pos, false
	}
	var str string
	var next int
	var ok bool
	if data[p] == '(' {
		var el *Element
		el, next, ok = parseLiteralString(data, p, doc, ws)
		if !ok {
			return nil, pos, false
		}
		str = el.str
	} else if data[p] == '<' && (p+1 >= len(data) || data[p+1] != '<') {
		var el *Element
		el, next, ok = parseHexaString(data, p, doc, ws)
		if !ok {
			return nil, pos, false
		}
		str = el.str
	} else {
		return nil, pos, false
	}

	t, matched := parsePDFDateString(str)
	if !matched {
		return nil, pos, false
	}
	return &Element{
		kind: ElementKindDate,

		str: formatISODate(t),
		doc: doc,
	}, next, true
}

func parsePDFDateString(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "D:") {
		return time.Time{}, false
	}
	body := strings.TrimSpace(s[2:])
	if body == "" {
		return time.Time{}, false
	}

	// Alternate format: M-D-YYYY[,] HH:MM:SS±HHMM
	if strings.Contains(body, "-") && strings.Contains(body, ":") {
		if t, ok := parseAlternateDate(body); ok {
			return t, true
		}
	}

	// Standard ISO 32000-1 §7.9.4 format after stripping apostrophes.
	clean := strings.ReplaceAll(body, "'", "")
	// Separate optional timezone suffix (Z, +, -).
	tzIdx := -1
	for i := 4; i < len(clean); i++ {
		if clean[i] == 'Z' || clean[i] == 'z' || clean[i] == '+' || clean[i] == '-' {
			tzIdx = i
			break
		}
	}
	datePart := clean
	tzPart := ""
	if tzIdx >= 0 {
		datePart = clean[:tzIdx]
		tzPart = clean[tzIdx:]
	}

	if len(datePart) < 4 || len(datePart) > 14 || len(datePart)%2 != 0 {
		return time.Time{}, false
	}
	for i := range len(datePart) {
		if datePart[i] < '0' || datePart[i] > '9' {
			return time.Time{}, false
		}
	}

	year, _ := strconv.Atoi(datePart[0:4])
	month, day, hour, min, sec := 1, 1, 0, 0, 0
	if len(datePart) >= 6 {
		month, _ = strconv.Atoi(datePart[4:6])
	}
	if len(datePart) >= 8 {
		day, _ = strconv.Atoi(datePart[6:8])
	}
	if len(datePart) >= 10 {
		hour, _ = strconv.Atoi(datePart[8:10])
	}
	if len(datePart) >= 12 {
		min, _ = strconv.Atoi(datePart[10:12])
	}
	if len(datePart) >= 14 {
		sec, _ = strconv.Atoi(datePart[12:14])
	}
	if month < 1 || month > 12 || day < 1 || day > 31 || hour > 23 || min > 59 || sec > 60 {
		return time.Time{}, false
	}

	loc := time.UTC
	if tzPart != "" {
		var ok bool
		loc, ok = parsePDFTimezone(tzPart)
		if !ok {
			return time.Time{}, false
		}
	}
	return time.Date(year, time.Month(month), day, hour, min, sec, 0, loc), true
}

func parsePDFTimezone(tz string) (*time.Location, bool) {
	if tz == "Z" || tz == "z" || tz == "Z0000" || tz == "Z00" {
		return time.UTC, true
	}
	if len(tz) < 2 || (tz[0] != '+' && tz[0] != '-') {
		return nil, false
	}
	sign := 1
	if tz[0] == '-' {
		sign = -1
	}
	digits := strings.ReplaceAll(tz[1:], ":", "")
	if len(digits) != 2 && len(digits) != 4 {
		return nil, false
	}
	for i := range len(digits) {
		if digits[i] < '0' || digits[i] > '9' {
			return nil, false
		}
	}
	h, _ := strconv.Atoi(digits[0:2])
	m := 0
	if len(digits) == 4 {
		m, _ = strconv.Atoi(digits[2:4])
	}
	if h > 23 || m > 59 {
		return nil, false
	}
	if h == 0 && m == 0 {
		return time.UTC, true
	}
	return time.FixedZone("", sign*(h*3600+m*60)), true
}

func parseAlternateDate(body string) (time.Time, bool) {
	// e.g. "12-15-2026, 08:05:00+0000" or "12-15-2026 08:05:00-05:00"
	clean := strings.ReplaceAll(body, ",", " ")
	fields := strings.Fields(clean)
	if len(fields) < 2 {
		return time.Time{}, false
	}
	dParts := strings.Split(fields[0], "-")
	if len(dParts) != 3 {
		return time.Time{}, false
	}
	month, err1 := strconv.Atoi(dParts[0])
	day, err2 := strconv.Atoi(dParts[1])
	year, err3 := strconv.Atoi(dParts[2])
	if err1 != nil || err2 != nil || err3 != nil || month < 1 || month > 12 || day < 1 || day > 31 {
		return time.Time{}, false
	}

	timeField := fields[1]
	tzStr := ""
	if len(fields) >= 3 {
		tzStr = fields[2]
	}
	for i := 0; i < len(timeField); i++ {
		if timeField[i] == '+' || timeField[i] == '-' || timeField[i] == 'Z' || timeField[i] == 'z' {
			tzStr = timeField[i:]
			timeField = timeField[:i]
			break
		}
	}
	tParts := strings.Split(timeField, ":")
	if len(tParts) != 3 {
		return time.Time{}, false
	}
	hour, err1 := strconv.Atoi(tParts[0])
	min, err2 := strconv.Atoi(tParts[1])
	sec, err3 := strconv.Atoi(tParts[2])
	if err1 != nil || err2 != nil || err3 != nil || hour < 0 || hour > 23 || min < 0 || min > 59 || sec < 0 || sec > 60 {
		return time.Time{}, false
	}
	loc := time.UTC
	if tzStr != "" {
		var ok bool
		loc, ok = parsePDFTimezone(tzStr)
		if !ok {
			return time.Time{}, false
		}
	}
	return time.Date(year, time.Month(month), day, hour, min, sec, 0, loc), true
}

// ParseElementArray parses a PDF array ([...]) at offset using an explicit heap stack.
// PHP equivalent: ElementArray::parse($content, $document, $offset).
func ParseElementArray(content string, doc *Document, offset *int) (*Element, bool) {
	data := []byte(content)
	pos := 0
	if offset != nil {
		pos = *offset
	}
	maxDepth := DefaultMaxNestingDepth
	ws := DefaultPDFWhitespaces
	if doc != nil {
		maxDepth = doc.cfg.MaxNestingDepth
		ws = doc.cfg.PDFWhitespaces
	}
	el, next, ok := parseValueIterative(data, pos, doc, ws, maxDepth, true)
	if !ok || el.kind != ElementKindArray {
		return nil, false
	}
	if offset != nil {
		*offset = next
	}
	return el, true
}

// ParseElementStruct parses an inline PDF dictionary (<< ... >>) at offset.
// PHP equivalent: ElementStruct::parse($content, $document, $offset).
func ParseElementStruct(content string, doc *Document, offset *int) (*Element, bool) {
	data := []byte(content)
	pos := 0
	if offset != nil {
		pos = *offset
	}
	maxDepth := DefaultMaxNestingDepth
	ws := DefaultPDFWhitespaces
	if doc != nil {
		maxDepth = doc.cfg.MaxNestingDepth
		ws = doc.cfg.PDFWhitespaces
	}
	el, next, ok := parseValueIterative(data, pos, doc, ws, maxDepth, true)
	if !ok || el.kind != ElementKindStruct {
		return nil, false
	}
	if offset != nil {
		*offset = next
	}
	return el, true
}

// ParseHeader parses a PDF dictionary (<< ... >>) or array ([...]) into a [Header].
// PHP equivalent: Header::parse($content, $document, $offset).
func ParseHeader(content string, doc *Document, offset *int) (*Header, error) {
	data := []byte(content)
	pos := 0
	if offset != nil {
		pos = *offset
	}
	maxDepth := DefaultMaxNestingDepth
	ws := DefaultPDFWhitespaces
	if doc != nil {
		maxDepth = doc.cfg.MaxNestingDepth
		ws = doc.cfg.PDFWhitespaces
	}
	hdr, next, err := parseHeaderBytes(data, pos, doc, ws, maxDepth)
	if err != nil {
		return nil, err
	}
	if offset != nil {
		*offset = next
	}
	return hdr, nil
}

func parseHeaderBytes(data []byte, pos int, doc *Document, ws string, maxDepth int, counters ...*workBudget) (*Header, int, error) {
	p := skipWSAndComments(data, pos, ws)
	if p >= len(data) {
		return nil, pos, ErrInvalidDictionary
	}
	if p+1 < len(data) && data[p] == '<' && data[p+1] == '<' {
		el, next, ok := parseValueIterative(data, p, doc, ws, maxDepth, true, counters...)
		if !ok || el.kind != ElementKindStruct || el.header == nil {
			return nil, pos, ErrInvalidDictionary
		}
		return el.header, next, nil
	}
	if data[p] == '[' {
		el, next, ok := parseValueIterative(data, p, doc, ws, maxDepth, true, counters...)
		if !ok || el.kind != ElementKindArray {
			return nil, pos, ErrInvalidDictionary
		}
		hdr := NewHeader(doc)
		for i, item := range el.arr {
			hdr.Set(strconv.Itoa(i), item)
		}
		return hdr, next, nil
	}
	return nil, pos, ErrInvalidDictionary
}

// skipBalancedContainer iteratively skips a nested '[' or '<<' container when nesting exceeds maxDepth.
func skipBalancedContainer(data []byte, pos int, ws string) int {
	n := len(data)
	depth := 0
	for pos < n {
		pos = skipWSAndComments(data, pos, ws)
		if pos >= n {
			return pos
		}
		b := data[pos]
		if b == '(' {
			if _, next, ok := scanLiteralStringBounds(data, pos); ok {
				pos = next
				continue
			}
			return n
		}
		if b == '<' && pos+1 < n && data[pos+1] == '<' {
			depth++
			pos += 2
			continue
		}
		if b == '>' && pos+1 < n && data[pos+1] == '>' {
			pos += 2
			depth--
			if depth <= 0 {
				return pos
			}
			continue
		}
		if b == '<' {
			end := bytes.IndexByte(data[pos+1:], '>')
			if end >= 0 {
				pos += end + 2
				continue
			}
			return n
		}
		if b == '[' {
			depth++
			pos++
			continue
		}
		if b == ']' {
			pos++
			depth--
			if depth <= 0 {
				return pos
			}
			continue
		}
		pos++
	}
	return pos
}

type frameKind int

const (
	frameArray frameKind = iota
	frameDict
)

type parseFrame struct {
	kind   frameKind
	arr    []*Element
	header *Header
	key    string
	hasKey bool
}

// parseValueIterative parses any PDF object value (including arbitrarily nested arrays
// and dictionaries) using an explicit heap stack so deep containers never overflow the Go call stack.
func parseValueIterative(data []byte, pos int, doc *Document, ws string, maxDepth int, tryDate bool, counters ...*workBudget) (*Element, int, bool) {
	pos = skipWSAndComments(data, pos, ws)
	if pos >= len(data) {
		return nil, pos, false
	}

	var counter *workBudget
	if len(counters) > 0 {
		counter = counters[0]
	}
	var stack []parseFrame

	attach := func(val *Element) (*Element, bool) {
		if len(stack) > 0 {
			top := &stack[len(stack)-1]
			if top.kind == frameArray {
				top.arr = append(top.arr, val)
				return nil, false
			}
			// frameDict
			if !top.hasKey {
				// Expecting a key name; ignore stray non-name values cleanly.
				if val.kind == ElementKindName {
					top.key = val.str
					top.hasKey = true
				}
				return nil, false
			}
			top.header.Set(top.key, val)
			top.hasKey = false
			top.key = ""
			return nil, false
		}
		return val, true
	}

	for {
		pos = skipWSAndComments(data, pos, ws)
		if pos >= len(data) {
			// Close any unclosed frames gracefully on truncated input.
			if len(stack) == 0 {
				return nil, pos, false
			}
			for len(stack) > 0 {
				top := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				var closed *Element
				if top.kind == frameArray {
					closed = &Element{kind: ElementKindArray, elementExtra: &elementExtra{arr: top.arr}, doc: doc}
				} else {
					closed = &Element{kind: ElementKindStruct, elementExtra: &elementExtra{header: top.header}, doc: doc}
				}
				if root, done := attach(closed); done {
					return root, pos, true
				}
			}
			return nil, pos, false
		}

		// A container counts at its opening. Each dictionary entry counts at its value.
		if len(stack) > 0 {
			top := &stack[len(stack)-1]
			if top.kind == frameArray && data[pos] == ']' {
				pos++
				closed := &Element{kind: ElementKindArray, elementExtra: &elementExtra{arr: top.arr}, doc: doc}
				stack = stack[:len(stack)-1]
				if root, done := attach(closed); done {
					return root, pos, true
				}
				continue
			}
			if top.kind == frameDict && pos+1 < len(data) && data[pos] == '>' && data[pos+1] == '>' {
				pos += 2
				closed := &Element{kind: ElementKindStruct, elementExtra: &elementExtra{header: top.header}, doc: doc}
				stack = stack[:len(stack)-1]
				if root, done := attach(closed); done {
					return root, pos, true
				}
				continue
			}
			if top.kind == frameDict && !top.hasKey {
				// Parse next dictionary key.
				if nameEl, next, ok := parseName(data, pos, doc, ws); ok {
					if counter != nil && counter.contentTokens && !counter.value() {
						return nil, pos, false
					}
					top.key = nameEl.str
					top.hasKey = true
					pos = next
					continue
				}
				if !counter.value() {
					return nil, pos, false
				}
				// Unexpected token where key expected: bail out cleanly on malformed dictionary.
				if len(stack) == 1 && pos+1 < len(data) && data[pos] != '>' {
					// Advance one byte to avoid infinite loop on malformed dict unless at EOF/endobj.
					if hasKeywordAt(data, pos, "endobj", ws) || hasKeywordAt(data, pos, "stream", ws) {
						return nil, pos, false
					}
					pos++
					continue
				}
				return nil, pos, false
			}
		}

		if !counter.value() {
			return nil, pos, false
		}
		b := data[pos]
		// Opening container '[' or '<<'.
		if b == '[' {
			if maxDepth > 0 && len(stack) >= maxDepth {
				pos = skipBalancedContainer(data, pos, ws)
				empty := &Element{kind: ElementKindArray, elementExtra: &elementExtra{arr: []*Element{}}, doc: doc}
				if root, done := attach(empty); done {
					return root, pos, true
				}
				continue
			}
			pos++
			stack = append(stack, parseFrame{kind: frameArray, arr: []*Element{}})
			continue
		}
		if b == '<' && pos+1 < len(data) && data[pos+1] == '<' {
			if maxDepth > 0 && len(stack) >= maxDepth {
				pos = skipBalancedContainer(data, pos, ws)
				empty := &Element{kind: ElementKindStruct, elementExtra: &elementExtra{header: NewHeader(doc)}, doc: doc}
				if root, done := attach(empty); done {
					return root, pos, true
				}
				continue
			}
			pos += 2
			stack = append(stack, parseFrame{kind: frameDict, header: NewHeader(doc)})
			continue
		}

		// Parse scalar element.
		el, next, ok := parseScalar(data, pos, doc, ws, tryDate, counter)
		if !ok {
			if len(stack) == 0 {
				return nil, pos, false
			}
			// Skip unrecognized token inside container without looping infinitely.
			if hasKeywordAt(data, pos, "endobj", ws) || hasKeywordAt(data, pos, "stream", ws) {
				return nil, pos, false
			}
			if data[pos] == '(' || data[pos] == '<' {
				return nil, pos, false
			}
			pos++
			for pos < len(data) && !strings.ContainsRune(ws+"()<>[]{}/%", rune(data[pos])) {
				pos++
			}
			continue
		}
		pos = next
		if root, done := attach(el); done {
			return root, pos, true
		}
	}
}

func parseScalar(data []byte, pos int, doc *Document, ws string, tryDate bool, counter *workBudget) (*Element, int, bool) {
	if pos >= len(data) {
		return nil, pos, false
	}
	switch data[pos] {
	case '/':
		return parseName(data, pos, doc, ws)
	case '(':
		if tryDate {
			if el, next, ok := parseDateElement(data, pos, doc, ws); ok {
				return el, next, true
			}
		}
		return parseLiteralString(data, pos, doc, ws)
	case '<':
		if tryDate {
			if el, next, ok := parseDateElement(data, pos, doc, ws); ok {
				return el, next, true
			}
		}
		return parseHexaString(data, pos, doc, ws)
	}
	if el, next, ok := parseXRefRef(data, pos, doc, ws); ok {
		return el, next, true
	}
	if el, next, ok := parseBoolean(data, pos, doc, ws); ok {
		return el, next, true
	}
	if el, next, ok := parseNull(data, pos, doc, ws); ok {
		return el, next, true
	}
	if el, next, ok := parseNumeric(data, pos, doc, ws, counter); ok {
		return el, next, true
	}
	return nil, pos, false
}

func hasKeywordAt(data []byte, pos int, kw string, ws string) bool {
	if pos+len(kw) > len(data) {
		return false
	}
	if string(data[pos:pos+len(kw)]) != kw {
		return false
	}
	end := pos + len(kw)
	return end == len(data) || isWSByte(data[end], ws) || isPDFDelimiter(data[end])
}

func distinctRaw(raw []byte, text string) *[]byte {
	if string(raw) == text {
		return nil
	}
	return &raw
}
