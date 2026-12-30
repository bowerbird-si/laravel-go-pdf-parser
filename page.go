package pdfparser

import (
	"bytes"
	"maps"
	"math"
	"strings"
)

// Page represents a single /Type /Page object in a PDF [Document].
// PHP equivalent: Smalot\PdfParser\Page.
type Page struct {
	*Object
	inheritedFonts     map[string]*Font
	inheritedFontOrder []*Font
}

func newPageFromObject(obj *Object) *Page {
	return &Page{Object: obj}
}

// Account for every stream use before concatenating page contents.
func (p *Page) chargeContents(budget *byteBudget, work *workBudget) error {
	seen := map[*Object]bool{}
	pending := []*Header{p.header}
	for len(pending) > 0 {
		h := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		for _, o := range collectXObjectsFromHeader(h, p.doc) {
			if o.kind != ObjectKindForm || seen[o] {
				continue
			}
			seen[o] = true
			if err := charge(&work.forms, 1, 10000, LimitForms); err != nil {
				return err
			}
			if err := budget.reserve(int64(len(o.content))); err != nil {
				return err
			}
			if err := work.scan(o.content, false); err != nil {
				return err
			}
			pending = append(pending, o.header)
		}
	}
	charge := func(el *Element) error {
		var size int
		if id, ok := el.RefID(); ok {
			if obj := p.doc.ObjectByID(id); obj != nil {
				if err := work.scan(obj.content, false); err != nil {
					return err
				}
				size = len(obj.content)
			}
		}
		return budget.reserve(int64(max(1, size)))
	}
	raw := p.header.GetRaw("Contents")
	if raw.Kind() == ElementKindArray {
		for _, el := range raw.Array() {
			if err := charge(el); err != nil {
				return err
			}
		}
	} else if obj := p.header.GetObject("Contents"); obj != nil {
		if obj.hasContent {
			return charge(raw)
		}
		if obj.header != nil {
			for _, k := range obj.header.Keys() {
				if err := charge(obj.header.GetRaw(k)); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// resolveContentStream resolves and concatenates the page's /Contents stream(s).
func (p *Page) resolveContentStream() []byte {
	if p == nil || p.header == nil || !p.header.Has("Contents") {
		return nil
	}
	raw := p.header.GetRaw("Contents")
	switch raw.Kind() {
	case ElementKindNull, ElementKindMissing:
		return nil
	case ElementKindXRef:
		obj := p.header.GetObject("Contents")
		if obj == nil {
			return nil
		}
		if obj.hasContent {
			return obj.content
		}
		// Indirect object wrapping an array of stream references (SPEC §3.6 page.get_text).
		if obj.header != nil {
			var buf bytes.Buffer
			for _, k := range obj.header.Keys() {
				el := obj.header.GetRaw(k)
				if id, ok := el.RefID(); ok && p.doc != nil {
					if part := p.doc.ObjectByID(id); part != nil && part.hasContent {
						buf.Write(part.content)
					}
				}
			}
			return buf.Bytes()
		}
		return nil
	case ElementKindArray:
		var buf bytes.Buffer
		first := true
		for _, item := range raw.Array() {
			if id, ok := item.RefID(); ok && p.doc != nil {
				if part := p.doc.ObjectByID(id); part != nil && part.hasContent {
					if !first {
						buf.WriteByte('\n')
					}
					buf.Write(part.content)
					first = false
				}
			}
		}
		return buf.Bytes()
	default:
		return nil
	}
}

// Text extracts plain text from the page with positional whitespace heuristics,
// ending with a single trailing space " " (matching PHP's Page::getText()).
// Use [Document.Text] for trimmed page text joined by "\n\n".
// PHP equivalent: Page::getText(?Page $page = null).
func (p *Page) Text() string {
	if p == nil {
		return ""
	}
	stream := p.resolveContentStream()
	if len(stream) == 0 {
		if p.header != nil && p.header.Has("Contents") {
			return " "
		}
		return ""
	}
	visited := make(map[string]struct{})
	if p.id != "" {
		visited[p.id] = struct{}{}
	}
	return extractTextFromStream(stream, p.Object, p, true, visited, 0)
}

// TextArray extracts decoded text fragments from the page without positional
// whitespace insertion.
// PHP equivalent: Page::getTextArray(?Page $page = null).
func (p *Page) TextArray() []string {
	if p == nil {
		return []string{}
	}
	stream := p.resolveContentStream()
	if len(stream) == 0 {
		return []string{}
	}
	visited := make(map[string]struct{})
	if p.id != "" {
		visited[p.id] = struct{}{}
	}
	parts := extractTextPartsFromStream(stream, p.Object, p, false, visited, 0)
	if parts == nil {
		return []string{}
	}
	return parts
}

// Details returns the page dictionary's details map.
// PHP equivalent: Page::getDetails($deep = true).
func (p *Page) Details(deep bool) map[string]any {
	if p == nil || p.header == nil {
		return map[string]any{}
	}
	return p.header.Details(deep)
}

func collectFontsFromHeader(hdr *Header, doc *Document) (map[string]*Font, []*Font) {
	fonts := make(map[string]*Font)
	var order []*Font
	if hdr == nil || !hdr.Has("Resources") {
		return fonts, order
	}

	var resHdr *Header
	switch v := hdr.Get("Resources").(type) {
	case *Header:
		resHdr = v
	case *Object:
		resHdr = v.header
	}
	if resHdr == nil || !resHdr.Has("Font") {
		return fonts, order
	}

	var fontDict *Header
	switch v := resHdr.Get("Font").(type) {
	case *Header:
		fontDict = v
	case *Object:
		fontDict = v.header
	}
	if fontDict == nil {
		return fonts, order
	}

	if doc != nil {
		if cached, ok := doc.fontSets[fontDict]; ok {
			return cached.fonts, cached.order
		}
	}
	for _, key := range fontDict.Keys() {
		var f *Font
		switch v := fontDict.Get(key).(type) {
		case *Object:
			if v.font != nil {
				f = v.font
			} else {
				f = newFontFromObject(v)
				f.doc = doc
			}
		case *Header:
			if doc != nil && doc.inline[v] != nil {
				f = doc.inline[v]
				break
			}
			obj := newObjectFromHeader("", v, nil, false)
			obj.attachDoc(doc)
			f = newFontFromObject(obj)
			if doc != nil && !doc.inited && doc.inline != nil {
				doc.inline[v] = f
				f.initWithMaps(doc.mapsByID)
			}
		}
		if f == nil {
			continue
		}
		f.Init()
		fonts[key] = f
		order = append(order, f)
		if cleaned := cleanResourceKey(key); cleaned != "" && !fontDict.Has(cleaned) {
			fonts[cleaned] = f
		}
	}
	if doc != nil && !doc.inited && doc.fontSets != nil {
		doc.fontSets[fontDict] = fontSet{fonts, order}
	}
	return fonts, order
}

func collectXObjectsFromHeader(hdr *Header, doc *Document) map[string]*Object {
	xobjs := make(map[string]*Object)
	if hdr == nil || !hdr.Has("Resources") {
		return xobjs
	}
	var resHdr *Header
	switch v := hdr.Get("Resources").(type) {
	case *Header:
		resHdr = v
	case *Object:
		resHdr = v.header
	}
	if resHdr == nil || !resHdr.Has("XObject") {
		return xobjs
	}
	var xobjDict *Header
	switch v := resHdr.Get("XObject").(type) {
	case *Header:
		xobjDict = v
	case *Object:
		xobjDict = v.header
	}
	if xobjDict == nil {
		return xobjs
	}
	if doc != nil && doc.xSets[xobjDict] != nil {
		return doc.xSets[xobjDict]
	}
	for _, key := range xobjDict.Keys() {
		if obj, ok := xobjDict.Get(key).(*Object); ok && obj != nil {
			xobjs[key] = obj
			if cleaned := cleanResourceKey(key); cleaned != "" && !xobjDict.Has(cleaned) {
				xobjs[cleaned] = obj
			}
		}
	}
	if doc != nil && !doc.inited && doc.xSets != nil {
		doc.xSets[xobjDict] = xobjs
	}
	return xobjs
}

func (p *Page) fontsWithOrder() (map[string]*Font, []*Font) {
	if p == nil {
		return map[string]*Font{}, nil
	}
	fonts, order := collectFontsFromHeader(p.header, p.doc)
	if len(fonts) == 0 && len(p.inheritedFonts) > 0 {
		return p.inheritedFonts, p.inheritedFontOrder
	}
	return fonts, order
}

// Fonts returns all fonts available to this page (including inherited parent /Pages fonts),
// indexed by exact resource name and numeric-cleaned fallback key.
// PHP equivalent: Page::getFonts().
func (p *Page) Fonts() map[string]*Font {
	fonts, _ := p.fontsWithOrder()
	out := make(map[string]*Font, len(fonts))
	for k, v := range fonts {
		out[k] = v
	}
	return out
}

// FontKeys returns the page's font resource keys in deterministic order.
func (p *Page) FontKeys() []string {
	if p == nil {
		return nil
	}
	// Preserve insertion order: exact key followed by numeric-cleaned fallback when different.
	var hdr *Header
	if p.header != nil && p.header.Has("Resources") {
		switch v := p.header.Get("Resources").(type) {
		case *Header:
			hdr = v
		case *Object:
			hdr = v.header
		}
	}
	var fontDict *Header
	if hdr != nil && hdr.Has("Font") {
		switch v := hdr.Get("Font").(type) {
		case *Header:
			fontDict = v
		case *Object:
			fontDict = v.header
		}
	}
	if fontDict != nil {
		seen := make(map[string]struct{})
		var keys []string
		for _, k := range fontDict.Keys() {
			if _, ok := seen[k]; !ok {
				keys = append(keys, k)
				seen[k] = struct{}{}
			}
			if cleaned := cleanResourceKey(k); cleaned != "" {
				if _, ok := seen[cleaned]; !ok {
					keys = append(keys, cleaned)
					seen[cleaned] = struct{}{}
				}
			}
		}
		return keys
	}
	// Fall back to inherited fonts.
	if len(p.inheritedFonts) > 0 {
		var keys []string
		// Exact non-numeric keys first, then numeric fallback keys.
		for k := range p.inheritedFonts {
			if cleanResourceKey(k) != k {
				keys = append(keys, k)
			}
		}
		for k := range p.inheritedFonts {
			if cleanResourceKey(k) == k {
				keys = append(keys, k)
			}
		}
		return keys
	}
	return nil
}

// Font returns a page font by exact resource name or numeric-cleaned fallback, or nil.
// PHP equivalent: Page::getFont($id).
func (p *Page) Font(id string) *Font {
	fonts, _ := p.fontsWithOrder()
	return lookupFont(fonts, id)
}

// XObjects returns all XObjects referenced in the page's /Resources /XObject dictionary.
// PHP equivalent: Page::getXObjects().
func (p *Page) XObjects() map[string]*Object {
	if p == nil {
		return map[string]*Object{}
	}
	return maps.Clone(collectXObjectsFromHeader(p.header, p.doc))
}

// XObject returns an XObject by resource name, or nil if absent.
// PHP equivalent: Page::getXObject($id).
func (p *Page) XObject(id string) *Object {
	if p == nil {
		return nil
	}
	xobjs := collectXObjectsFromHeader(p.header, p.doc)
	return xobjs[id]
}

// ExtractRawData returns all raw parsed commands from the page's content stream.
// PHP equivalent: Page::extractRawData().
func (p *Page) ExtractRawData() []Command {
	if p == nil {
		return nil
	}
	return parseContentStreamCommands(p.resolveContentStream(), true)
}

// ExtractDecodedRawData returns parsed commands with text operands decoded through
// the active page font.
// PHP equivalent: Page::extractDecodedRawData().
func (p *Page) ExtractDecodedRawData() []Command {
	raw := p.ExtractRawData()
	if len(raw) == 0 {
		return raw
	}
	fonts, order := p.fontsWithOrder()
	var currentFont *Font
	if len(order) > 0 {
		currentFont = order[0]
	} else if p.doc != nil {
		currentFont = p.doc.FirstFont()
	}
	if currentFont == nil {
		currentFont = &Font{Object: &Object{doc: p.doc}, fromBytes: 1}
	}

	out := make([]Command, len(raw))
	for i, cmd := range raw {
		if cmd.Operator == "Tf" {
			fields := strings.Fields(cmd.Content)
			if len(fields) >= 1 {
				if f := lookupFont(fonts, fields[0]); f != nil {
					currentFont = f
				}
			}
		} else if cmd.Operator == "Tj" || cmd.Operator == "TJ" || cmd.Operator == "'" || cmd.Operator == `"` {
			cmd.Content = currentFont.DecodeText(cmd.operands, 4)
		}
		out[i] = cmd
	}
	return out
}

// DataCommands returns positioning, graphics state, font, and text-showing commands
// used by [Page.DataTm].
// PHP equivalent: Page::getDataCommands().
func (p *Page) DataCommands() []Command {
	if p == nil {
		return nil
	}
	cmds := parseContentStreamCommands(p.resolveContentStream(), false)
	out := make([]Command, 0, len(cmds))
	for _, cmd := range cmds {
		switch cmd.Operator {
		case "BT", "ET", "cm", "q", "Q", "TL", "Td", "TD", "Tm", "T*", "Tf", "Tj", "TJ", "'", `"`:
			out = append(out, cmd)
		}
	}
	return out
}

// DataTm computes the 6-element transformation matrix and decoded text string
// for each text-showing operator on the page.
// PHP equivalent: Page::getDataTm(?array $dataCommands = null).
func (p *Page) DataTm(dataCommands ...[]Command) []TextMatrix {
	if p == nil {
		return []TextMatrix{}
	}
	var cmds []Command
	if len(dataCommands) > 0 && dataCommands[0] != nil {
		cmds = dataCommands[0]
	} else {
		cmds = p.DataCommands()
	}
	positions := make(map[int]string)
	extractCommands(cmds, p.Object, p, false, make(map[string]struct{}), 0, positions)

	includeFont := false
	if p.doc != nil {
		includeFont = p.doc.cfg.DataTmFontInfo
	}

	concatTm := identityMatrix()
	var cmStack []matrix6
	tm := identityMatrix()
	tl := 0.0
	fontID := "-1"
	fontSize := "1"

	var result []TextMatrix

	for ci, cmd := range cmds {
		switch cmd.Operator {
		case "q":
			cmStack = append(cmStack, concatTm)
		case "Q":
			if len(cmStack) > 0 {
				concatTm = cmStack[len(cmStack)-1]
				cmStack = cmStack[:len(cmStack)-1]
			}
		case "cm":
			if vals, ok := parseFloatOperands(cmd.Content, 6); ok {
				opM := matrix6{vals[0], vals[1], vals[2], vals[3], vals[4], vals[5]}
				concatTm = mulMatrix(opM, concatTm)
			}
		case "BT":
			tm = concatTm
			tl = 0
		case "ET":
			// End of text object.
		case "Tf":
			fields := strings.Fields(cmd.Content)
			if len(fields) >= 2 {
				fontID = fields[0]
				fontSize = fields[1]
			}
		case "Tm":
			if vals, ok := parseFloatOperands(cmd.Content, 6); ok {
				opM := matrix6{vals[0], vals[1], vals[2], vals[3], vals[4], vals[5]}
				tm = mulMatrix(opM, concatTm)
			}
		case "Td":
			if vals, ok := parseFloatOperands(cmd.Content, 2); ok {
				tm[4] += vals[0] * tm[0]
				tm[5] += vals[1] * tm[3]
			}
		case "TD":
			if vals, ok := parseFloatOperands(cmd.Content, 2); ok {
				tl = -(vals[1] * tm[3])
				tm[4] += vals[0] * tm[0]
				tm[5] += vals[1] * tm[3]
			}
		case "TL":
			if vals, ok := parseFloatOperands(cmd.Content, 1); ok {
				tl = vals[0] * tm[3]
			}
		case "T*":
			tm[5] -= tl
		case "Tj", "TJ", "'", `"`:
			if cmd.Operator == "'" || cmd.Operator == `"` {
				tm[5] -= tl
			}
			txt := positions[ci]
			entry := TextMatrix{
				Matrix: [6]float64(tm),
				Text:   txt,
			}
			if includeFont && (cmd.Operator == "Tj" || cmd.Operator == "TJ") {
				entry.FontID = fontID
				entry.FontSize = fontSize
				entry.HasFontInfo = true
			}
			result = append(result, entry)
		}
	}

	if result == nil {
		return []TextMatrix{}
	}
	return result
}

// TextXY filters [Page.DataTm] entries whose X (matrix[4]) and/or Y (matrix[5])
// coordinates fall within [x-xError, x+xError] and [y-yError, y+yError].
// Returns an empty slice when both x and y are nil.
// PHP equivalent: Page::getTextXY(?float $x, ?float $y, float $xError = 0, float $yError = 0).
func (p *Page) TextXY(x, y *float64, xError, yError float64) []TextMatrix {
	if p == nil || (x == nil && y == nil) {
		return []TextMatrix{}
	}
	if xError < 0 {
		xError = math.Abs(xError)
	}
	if yError < 0 {
		yError = math.Abs(yError)
	}
	all := p.DataTm()
	var matched []TextMatrix
	for _, entry := range all {
		ex := entry.Matrix[4]
		ey := entry.Matrix[5]
		if x != nil && (ex < *x-xError || ex > *x+xError) {
			continue
		}
		if y != nil && (ey < *y-yError || ey > *y+yError) {
			continue
		}
		matched = append(matched, TextMatrix{
			Matrix: entry.Matrix,
			Text:   entry.Text,
		})
	}
	if matched == nil {
		return []TextMatrix{}
	}
	return matched
}

// PageNumber returns the 0-based index of this page in [Document.Pages], or -1 if detached.
// PHP equivalent: Page::getPageNumber().
func (p *Page) PageNumber() int {
	if p == nil || p.doc == nil {
		return -1
	}
	pages, err := p.doc.Pages()
	if err != nil {
		return -1
	}
	for idx, pg := range pages {
		if pg == p || (p.id != "" && pg.id == p.id) {
			return idx
		}
	}
	return -1
}

// IsFPDF reports whether the parent document's Producer metadata starts with "FPDF".
// PHP equivalent: Page::isFpdf().
func (p *Page) IsFPDF() bool {
	if p == nil || p.doc == nil {
		return false
	}
	details := p.doc.Details()
	if prod, ok := details["Producer"].(string); ok {
		return strings.HasPrefix(prod, "FPDF")
	}
	return false
}

// FPDFXObjectPage extracts text from a Form XObject attached to an FPDF/FPDI page
// by resource name, returning "" if absent.
// PHP equivalent: FPDF/FPDI XObject page extraction helpers.
func (p *Page) FPDFXObjectPage(xobjectName string) string {
	if p == nil {
		return ""
	}
	xobj := p.XObject(xobjectName)
	if xobj == nil || xobj.kind != ObjectKindForm {
		return ""
	}
	return xobj.Text(p)
}

// PagesNode wraps a /Type /Pages tree object to support shallow and deep traversal.
// PHP equivalent: Smalot\PdfParser\Pages.
type PagesNode struct {
	*Object
}

// Pages traverses this /Pages node's /Kids array. When deep is true, nested /Pages
// nodes are traversed recursively with cycle protection and /Resources /Font inheritance.
// PHP equivalent: Pages::getPages($deep = false).
func (pn *PagesNode) Pages(deep bool) []*Page {
	if pn == nil || pn.doc == nil {
		return nil
	}
	ancestors := map[string]struct{}{}
	if pn.id != "" {
		ancestors[pn.id] = struct{}{}
	}
	var out []*Page
	pn.doc.collectPagesFromNode(pn.Object, deep, ancestors, 0, nil, nil, &out)
	if limit := pn.doc.cfg.MaxPages; limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}
