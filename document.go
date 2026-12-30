package pdfparser

import (
	"errors"
	"maps"
	"strings"

	"unicode/utf8"
)

// TypeIndex holds the two-level object index for a single /Type in [Document.Dictionary].
// PHP equivalent: entry of Document::getDictionary().
type TypeIndex struct {
	All     map[string]*Object
	Subtype map[string]map[string]*Object
}

type fontSet struct {
	fonts map[string]*Font
	order []*Font
}

// Document represents a parsed PDF document, safe for concurrent read access after parsing.
// PHP equivalent: Smalot\PdfParser\Document.
type Document struct {
	work                workBudget
	pages               []*Page
	pageNumbers         map[string]int
	encCache            map[string]*Encoding
	formKeys            map[*Header]*Header
	forms               map[*Header][]*Object
	fontSets            map[*Header]fontSet
	xSets               map[*Header]map[string]*Object
	initErr             error
	mapsByID            map[string]*cmapTable
	mappings            int
	targets             int
	widths              map[string][]*Element
	fontCount, xmpNodes int
	inline              map[*Header]*Font
	cfg                 Config
	trailer             *Header
	objects             map[string]*Object
	objectIDs           []string
	dictionary          map[string]TypeIndex
	xmp                 map[string]any
	details             map[string]any
	firstFont           *Font
	inited              bool
}

// NewDocument creates an empty [Document] that can be populated programmatically
// with [Document.SetObjects], [Document.SetTrailer], [Document.ExtractXMPMetadata],
// and [Document.Init].
// PHP equivalent: new Smalot\PdfParser\Document().
func NewDocument(opts ...Option) (*Document, error) {
	cfg, err := applyOptions(DefaultConfig(), opts)
	if err != nil {
		return nil, err
	}
	return &Document{
		cfg:        cfg,
		trailer:    NewHeader(nil),
		objects:    make(map[string]*Object),
		dictionary: make(map[string]TypeIndex),
		xmp:        make(map[string]any),
	}, nil
}

// SetObjects replaces the document's indirect object map. Call [Document.Init] afterwards.
// PHP equivalent: Document::setObjects($objects).
func (d *Document) SetObjects(objects map[string]*Object) {
	d.objects = make(map[string]*Object, len(objects))
	d.objectIDs = make([]string, 0, len(objects))
	for id, obj := range objects {
		if obj == nil {
			continue
		}
		if obj.id == "" {
			obj.id = id
		}
		obj.attachDoc(d)
		d.objects[id] = obj
		d.objectIDs = append(d.objectIDs, id)
	}
	sortObjectIDs(d.objectIDs)
	d.pages = nil
	d.inited = false
}

// SetTrailer replaces the document's trailer dictionary header.
// PHP equivalent: Document::setTrailer($trailer).
func (d *Document) SetTrailer(trailer *Header) {
	if trailer == nil {
		trailer = NewHeader(d)
	} else {
		trailer.attachDoc(d)
	}
	d.trailer = trailer
	d.pages = nil
	d.inited = false
}

// ExtractXMPMetadata parses an XMP XML packet and merges it into the document's
// XMP metadata map (when dc:format is absent or "application/pdf").
// Malformed XML is silently ignored.
// PHP equivalent: Document::extractXMPMetadata($content).
func (d *Document) ExtractXMPMetadata(xmlContent string) {
	if d.xmp == nil {
		d.xmp = make(map[string]any)
	}
	parsed := readPacket(xmlContent, d.cfg, &d.initErr, &d.xmpNodes)
	if parsed == nil {
		return
	}
	for k, v := range parsed {
		d.xmp[k] = v
	}
	d.details = nil // invalidate cached details
}

// Init builds the type/subtype object dictionary, initializes all Font and Encoding
// objects, and computes document metadata details.
// PHP equivalent: Document::init().
func (d *Document) Init() {
	if d.trailer != nil {
		d.trailer.attachDoc(d)
	}
	d.dictionary = make(map[string]TypeIndex)
	for _, id := range d.objectIDs {
		obj := d.objects[id]
		if obj == nil {
			continue
		}
		obj.attachDoc(d)
		typ := obj.Type()
		if typ == "" {
			continue
		}
		idx, ok := d.dictionary[typ]
		if !ok {
			idx = TypeIndex{
				All:     make(map[string]*Object),
				Subtype: make(map[string]map[string]*Object),
			}
		}
		idx.All[id] = obj
		if st := obj.Subtype(); st != "" {
			if idx.Subtype[st] == nil {
				idx.Subtype[st] = make(map[string]*Object)
			}
			idx.Subtype[st][id] = obj
		}
		d.dictionary[typ] = idx
	}

	d.pages = nil
	d.encCache = make(map[string]*Encoding)
	d.mapsByID = make(map[string]*cmapTable)
	d.fontCount = 0
	d.inited = false
	d.inline = make(map[*Header]*Font)
	d.mappings = 0
	d.targets = 0
	d.widths = make(map[string][]*Element)
	// Initialize encodings first, then fonts (so fonts referencing encoding objects see them ready).
	for _, id := range d.objectIDs {
		obj := d.objects[id]
		if obj != nil && obj.encoding != nil {
			_ = obj.encoding.Init()
		}
	}
	for _, id := range d.objectIDs {
		obj := d.objects[id]
		if obj != nil && obj.font != nil {
			if !d.countFont() {
				return
			}
			obj.font.initWithMaps(d.mapsByID)
			if d.initErr != nil {
				return
			}
		}
	}

	d.fontSets = make(map[*Header]fontSet)
	d.formKeys = map[*Header]*Header{}
	d.forms = make(map[*Header][]*Object)
	d.xSets = make(map[*Header]map[string]*Object)
	for _, obj := range d.objects {
		if obj != nil && obj.header != nil && obj.header.Has("Resources") {
			collectFontsFromHeader(obj.header, d)
			collectXObjectsFromHeader(obj.header, d)
			if d.initErr != nil {
				return
			}
		}
	}
	pages, err := d.Pages()
	if errors.Is(err, ErrLimitExceeded) {
		d.initErr = err
		return
	}
	if err == nil {
		d.pages = append([]*Page{}, pages...)
		d.pageNumbers = map[string]int{}
		for i, p := range pages {
			if _, ok := d.pageNumbers[p.id]; !ok {
				d.pageNumbers[p.id] = i
			}
		}
	}
	d.details = d.buildDetails()
	d.inited = false
	d.firstFont = d.FirstFont()
	d.inited = true
}

// Objects returns a map of all indirect objects keyed by "<obj_num>_<gen_num>".
// PHP equivalent: Document::getObjects().
func (d *Document) Objects() map[string]*Object {
	if d == nil {
		return nil
	}
	out := make(map[string]*Object, len(d.objects))
	maps.Copy(out, d.objects)
	return out
}

// ObjectIDs returns all indirect object IDs in deterministic ascending order.
func (d *Document) ObjectIDs() []string {
	if d == nil {
		return nil
	}
	out := make([]string, len(d.objectIDs))
	copy(out, d.objectIDs)
	return out
}

// ObjectByID returns the indirect object with the given "<obj_num>_<gen_num>" ID, or nil.
// PHP equivalent: Document::getObjectById($id).
func (d *Document) ObjectByID(id string) *Object {
	if d == nil {
		return nil
	}
	return d.objects[id]
}

// ObjectsByType returns all objects matching /Type (and optional /Subtype).
// PHP equivalent: Document::getObjectsByType($type, $subtype = null).
func (d *Document) ObjectsByType(typ string, subtype ...string) map[string]*Object {
	out := make(map[string]*Object)
	if d == nil {
		return out
	}
	idx, ok := d.dictionary[typ]
	if !ok {
		return out
	}
	if len(subtype) > 0 && subtype[0] != "" {
		if m, ok := idx.Subtype[subtype[0]]; ok {
			maps.Copy(out, m)
		}
		return out
	}
	maps.Copy(out, idx.All)
	return out
}

// HasObjectsByType reports whether any object matches /Type (and optional /Subtype).
// PHP equivalent: Document::hasObjectsByType($type, $subtype = null).
func (d *Document) HasObjectsByType(typ string, subtype ...string) bool {
	if d == nil {
		return false
	}
	idx, ok := d.dictionary[typ]
	if !ok {
		return false
	}
	if len(subtype) > 0 && subtype[0] != "" {
		return len(idx.Subtype[subtype[0]]) > 0
	}
	return len(idx.All) > 0
}

// Dictionary returns the two-level /Type -> {All, Subtype} object index.
// PHP equivalent: Document::getDictionary().
func (d *Document) Dictionary() map[string]TypeIndex {
	if d == nil {
		return nil
	}
	out := make(map[string]TypeIndex, len(d.dictionary))
	for k, v := range d.dictionary {
		allCp := make(map[string]*Object, len(v.All))
		maps.Copy(allCp, v.All)
		subCp := make(map[string]map[string]*Object, len(v.Subtype))
		for sk, sv := range v.Subtype {
			m := make(map[string]*Object, len(sv))
			maps.Copy(m, sv)
			subCp[sk] = m
		}
		out[k] = TypeIndex{All: allCp, Subtype: subCp}
	}
	return out
}

// Fonts returns all /Type /Font objects in the document keyed by object ID.
// PHP equivalent: Document::getFonts().
func (d *Document) Fonts() map[string]*Font {
	out := make(map[string]*Font)
	if d == nil {
		return out
	}
	for id, obj := range d.ObjectsByType("Font") {
		if obj.font != nil {
			out[id] = obj.font
		}
	}
	return out
}

// FirstFont returns the first font object in document order, or nil when none exist.
// PHP equivalent: Document::getFirstFont().
func (d *Document) FirstFont() *Font {
	if d != nil && d.inited {
		return d.firstFont
	}
	if d == nil {
		return nil
	}
	for _, id := range d.objectIDs {
		obj := d.objects[id]
		if obj != nil && obj.kind == ObjectKindFont && obj.font != nil {
			return obj.font
		}
	}
	return nil
}

// Trailer returns the document's trailer dictionary [Header].
// PHP equivalent: Document::getTrailer().
func (d *Document) Trailer() *Header {
	if d == nil {
		return nil
	}
	return d.trailer
}

// Pages resolves and returns the ordered list of [Page] objects in the document,
// following Catalog -> Pages -> Page fallback with cycle protection and font inheritance.
// Returns [ErrMissingCatalog] if no Catalog, Pages, or Page objects exist.
// PHP equivalent: Document::getPages().
func (d *Document) Pages() ([]*Page, error) {
	if d == nil {
		return nil, ErrMissingCatalog
	}

	if d.pages != nil {
		return append([]*Page{}, d.pages...), nil
	} // 1. Catalog -> /Pages
	root := d.trailer.GetObject("Root")
	if _, ok := d.trailer.GetRaw("Root").RefID(); ok && root == nil {
		return nil, ErrMissingCatalog
	}
	if d.HasObjectsByType("Catalog") {
		for _, id := range d.objectIDs {
			obj := d.objects[id]
			if obj == nil || obj.Type() != "Catalog" || (root != nil && root != obj) {
				continue
			}
			pagesObj := obj.header.GetObject("Pages")
			if _, ok := obj.header.GetRaw("Pages").RefID(); ok && pagesObj == nil {
				return d.checkedPages(nil)
			}
			if pagesObj != nil {
				var out []*Page
				visited := map[string]struct{}{}
				if pagesObj.id != "" {
					visited[pagesObj.id] = struct{}{}
				}
				if err := d.collectPagesFromNode(pagesObj, true, visited, 0, nil, nil, &out); err != nil {
					return nil, err
				}
				return d.checkedPages(out)
			}
			break
		}
	}

	// 2. Fallback: all /Type /Pages nodes
	if d.HasObjectsByType("Pages") {
		var out []*Page
		visited := map[string]struct{}{}
		for _, id := range d.objectIDs {
			obj := d.objects[id]
			if obj == nil || obj.Type() != "Pages" {
				continue
			}
			if _, seen := visited[id]; seen {
				continue
			}
			visited[id] = struct{}{}
			if err := d.collectPagesFromNode(obj, true, visited, 0, nil, nil, &out); err != nil {
				return nil, err
			}
		}
		return d.checkedPages(out)
	}

	// 3. Fallback: all /Type /Page objects in object-map order
	if d.HasObjectsByType("Page") {
		var out []*Page
		for _, id := range d.objectIDs {
			obj := d.objects[id]
			if obj == nil || obj.Type() != "Page" || obj.page == nil {
				continue
			}
			out = append(out, obj.page)
			if d.cfg.MaxPages > 0 && len(out) > d.cfg.MaxPages {
				break
			}
		}
		return d.checkedPages(out)
	}

	return nil, ErrMissingCatalog
}

func (d *Document) checkedPages(pages []*Page) ([]*Page, error) {
	if d.cfg.MaxPages > 0 && len(pages) > d.cfg.MaxPages {
		return nil, &LimitError{Kind: LimitPages, Limit: int64(d.cfg.MaxPages), Actual: int64(len(pages))}
	}
	{
		var work workBudget
		for _, page := range pages {
			budget := &byteBudget{limit: d.cfg.MaxTotalDecodedBytes}
			if err := page.chargeContents(budget, &work); err != nil {
				return nil, err
			}
		}
	}
	return pages, nil
}

func (d *Document) collectPagesFromNode(node *Object, deep bool, ancestors map[string]struct{}, depth int, inheritedFonts map[string]*Font, inheritedOrder []*Font, out *[]*Page) error {
	if node == nil || node.header == nil {
		return nil
	}
	maxDepth := d.cfg.MaxPageTreeDepth
	if maxDepth <= 0 {
		maxDepth = DefaultMaxPageTreeDepth
	}
	if depth > maxDepth {
		return &LimitError{Kind: LimitPageTreeDepth, Limit: int64(maxDepth), Actual: int64(depth)}
	}
	maxPages := d.cfg.MaxPages
	if maxPages <= 0 {
		maxPages = DefaultMaxPages
	}

	// Collect fonts from this /Pages node to inherit onto children lacking their own.
	curFonts, curOrder := collectFontsFromHeader(node.header, d)
	if len(curFonts) == 0 {
		curFonts = inheritedFonts
		curOrder = inheritedOrder
	}

	kidsEl := node.header.GetRaw("Kids")
	var kids []*Element
	if kidsEl.Kind() == ElementKindArray {
		kids = kidsEl.Array()
	} else if kidsEl.Kind() == ElementKindXRef {
		if kObj := node.header.GetObject("Kids"); kObj != nil && kObj.header != nil {
			for _, k := range kObj.header.Keys() {
				kids = append(kids, kObj.header.GetRaw(k))
			}
		}
	}

	for _, kid := range kids {
		if len(*out) > maxPages {
			return nil
		}
		id, ok := kid.RefID()
		if !ok {
			continue
		}
		if _, seen := ancestors[id]; seen {
			// Cycle detected: skip without recursing.
			continue
		}
		child := d.ObjectByID(id)
		if child == nil {
			continue
		}
		switch child.Type() {
		case "Page":
			if child.page != nil {
				page := *child.page
				if len(curFonts) > 0 {
					ownFonts, _ := collectFontsFromHeader(child.header, d)
					if len(ownFonts) == 0 {
						page.inheritedFonts = curFonts
						page.inheritedFontOrder = curOrder
					}
				}
				*out = append(*out, &page)
			}
		case "Pages":
			if deep {
				ancestors[id] = struct{}{}
				if err := d.collectPagesFromNode(child, true, ancestors, depth+1, curFonts, curOrder, out); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// Text extracts plain text across the document's pages, trimming ASCII whitespace
// per page, skipping empty pages, and joining non-empty pages with "\n\n".
// If a positive pageLimit is passed, only the first pageLimit pages are processed.
// PHP equivalent: Document::getText(?int $pageLimit = null).
func (d *Document) Text(pageLimit ...int) (string, error) {
	pages, err := d.Pages()
	if err != nil {
		return "", err
	}
	limit := 0
	if len(pageLimit) > 0 && pageLimit[0] > 0 {
		limit = pageLimit[0]
	}
	if limit > 0 && limit < len(pages) {
		pages = pages[:limit]
	}

	var total, tokens int
	var texts []string
	x := newExtraction(d)
	for _, pg := range pages {
		x.output = total
		x.tokens.values = 0
		raw := pg.text(x)
		if x.failure != nil {
			return "", x.failure
		}

		if err := charge(&tokens, x.tokens.values, d.cfg.MaxTotalTokens, LimitTotalTokens); err != nil {
			return "", err
		}
		t := strings.Trim(raw, " \t\n\r\x00\x0B")
		size := len(raw)
		if len(texts) > 0 {
			size += 2
		}

		err := charge(&total, size, 16*1024*1024, LimitTextBytes)

		if err != nil {
			return "", err
		}
		if t != "" {
			texts = append(texts, t)
		}
	}
	return strings.Join(texts, "\n\n"), nil
}

// Details returns combined document metadata from the trailer /Info dictionary,
// total Pages count, and merged XMP metadata packets.
// PHP equivalent: Document::getDetails().
func (d *Document) Details() map[string]any {
	if d == nil {
		return map[string]any{}
	}
	if d.details == nil {
		d.details = d.buildDetails()
	}
	out := make(map[string]any, len(d.details))
	maps.Copy(out, d.details)
	return out
}

func (d *Document) buildDetails() map[string]any {
	details := make(map[string]any)

	// 1. Trailer /Info dictionary details.
	if d.trailer != nil && d.trailer.Has("Info") {
		if infoObj := d.trailer.GetObject("Info"); infoObj != nil && infoObj.header != nil {
			for _, key := range infoObj.header.Keys() {
				el := infoObj.header.GetRaw(key)
				if el == nil || el.IsMissing() {
					continue
				}
				switch el.Kind() {
				case ElementKindDate:
					details[key] = el.String()
				case ElementKindString, ElementKindHexa:
					raw := el.RawBytes()
					cleaned := stripBackslashCR(raw)
					if len(raw) >= 2 && raw[0] == 0xFE && raw[1] == 0xFF {
						details[key] = el.String()
					} else if utf8.Valid(cleaned) {
						details[key] = string(cleaned)
					} else {
						details[key] = ConvertPDFDocToUTF8(cleaned)
					}
				default:
					details[key] = el.String()
				}
			}
		}
	}

	// 2. Pages count (0 if Pages() fails).
	if pages, err := d.Pages(); err == nil {
		details["Pages"] = len(pages)
	} else {
		if errors.Is(err, ErrLimitExceeded) {
			d.initErr = err
		}
		details["Pages"] = 0
	}

	// 3. Merge XMP metadata on top (XMP wins on exact-key collision).
	for k, v := range d.xmp {
		details[k] = v
	}

	return details
}

func stripBackslashCR(b []byte) []byte {
	if !strings.Contains(string(b), "\\\r") {
		return b
	}
	out := make([]byte, 0, len(b))
	for i := 0; i < len(b); i++ {
		if b[i] == '\\' && i+1 < len(b) && b[i+1] == '\r' {
			i++
			continue
		}
		out = append(out, b[i])
	}
	return out
}

func (d *Document) countFont() bool {
	d.fontCount++
	if limit := d.cfg.MaxFonts; limit > 0 && d.fontCount > limit {
		d.initErr = &LimitError{Kind: LimitFonts, Limit: int64(limit), Actual: int64(d.fontCount)}
		return false
	}
	return true
}
