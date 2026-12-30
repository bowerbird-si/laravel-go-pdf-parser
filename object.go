package pdfparser

// ObjectKind identifies the specialized PDF object subtype created by the object factory.
type ObjectKind int

const (
	// ObjectKindGeneric is an unspecialized PDFObject.
	ObjectKindGeneric ObjectKind = iota
	// ObjectKindPages is a /Type /Pages tree node.
	ObjectKindPages
	// ObjectKindPage is a /Type /Page object.
	ObjectKindPage
	// ObjectKindEncoding is a /Type /Encoding dictionary object.
	ObjectKindEncoding
	// ObjectKindFont is a /Type /Font object.
	ObjectKindFont
	// ObjectKindForm is a /Type /XObject /Subtype /Form object.
	ObjectKindForm
	// ObjectKindImage is a /Type /XObject /Subtype /Image object.
	ObjectKindImage
)

// Object represents a parsed indirect PDF object with its dictionary [Header]
// and optional decoded stream content.
// PHP equivalent: Smalot\PdfParser\PDFObject and its subclasses.
type Object struct {
	id               string
	header           *Header
	content          []byte
	remainingFilters []string
	hasContent       bool
	doc              *Document
	kind             ObjectKind
	font             *Font
	encoding         *Encoding
	page             *Page
}

func newObjectFromHeader(id string, hdr *Header, content []byte, hasContent bool) *Object {
	if hdr == nil {
		hdr = NewHeader(nil)
	}
	obj := &Object{
		id:         id,
		header:     hdr,
		content:    content,
		hasContent: hasContent,
		kind:       classifyObjectKind(hdr),
	}
	switch obj.kind {
	case ObjectKindFont:
		obj.font = newFontFromObject(obj)
	case ObjectKindEncoding:
		obj.encoding = NewEncoding(nil, hdr)
	case ObjectKindPage:
		obj.page = newPageFromObject(obj)
	}
	return obj
}

func classifyObjectKind(hdr *Header) ObjectKind {
	if hdr == nil {
		return ObjectKindGeneric
	}
	typ := hdr.GetRaw("Type").String()
	subtype := hdr.GetRaw("Subtype").String()
	switch typ {
	case "Pages":
		return ObjectKindPages
	case "Page":
		return ObjectKindPage
	case "Encoding":
		return ObjectKindEncoding
	case "Font":
		return ObjectKindFont
	case "", "XObject":
		switch subtype {
		case "Form":
			return ObjectKindForm
		case "Image":
			return ObjectKindImage
		}
	}
	return ObjectKindGeneric
}

// NewObject creates a PDF [Object] programmatically from a [Header] and optional content.
// PHP equivalent: PDFObject::factory($document, $header, $content).
func NewObject(doc *Document, header *Header, content []byte) *Object {
	hasContent := content != nil
	var cp []byte
	if content != nil {
		cp = make([]byte, len(content))
		copy(cp, content)
	}
	obj := newObjectFromHeader("", header, cp, hasContent)
	obj.attachDoc(doc)
	return obj
}

func (o *Object) attachDoc(doc *Document) {
	if o == nil {
		return
	}
	o.doc = doc
	if o.header != nil {
		o.header.attachDoc(doc)
	}
	if o.font != nil {
		o.font.doc = doc
	}
	if o.encoding != nil {
		o.encoding.doc = doc
	}
	if o.page != nil {
		o.page.doc = doc
	}
}

// ID returns the indirect object identifier ("<obj_num>_<gen_num>").
func (o *Object) ID() string {
	if o == nil {
		return ""
	}
	return o.id
}

// Kind returns the specialized [ObjectKind] dispatched from /Type and /Subtype.
func (o *Object) Kind() ObjectKind {
	if o == nil {
		return ObjectKindGeneric
	}
	return o.kind
}

// ClassName returns the PHP-compatible short class name for this object
// (e.g., "PDFObject", "Page", "Pages", "FontType1", "Form", "Image").
func (o *Object) ClassName() string {
	if o == nil {
		return "PDFObject"
	}
	switch o.kind {
	case ObjectKindPages:
		return "Pages"
	case ObjectKindPage:
		return "Page"
	case ObjectKindEncoding:
		return "Encoding"
	case ObjectKindForm:
		return "Form"
	case ObjectKindImage:
		return "Image"
	case ObjectKindFont:
		switch o.Subtype() {
		case "Type0":
			return "FontType0"
		case "Type1":
			return "FontType1"
		case "TrueType":
			return "FontTrueType"
		case "Type3":
			return "FontType3"
		case "CIDFontType0":
			return "FontCIDFontType0"
		case "CIDFontType2":
			return "FontCIDFontType2"
		default:
			return "Font"
		}
	default:
		return "PDFObject"
	}
}

// Header returns the object's dictionary [Header].
// PHP equivalent: PDFObject::getHeader().
func (o *Object) Header() *Header {
	if o == nil {
		return nil
	}
	return o.header
}

// Type returns the object's /Type name, or "" if absent.
func (o *Object) Type() string {
	if o == nil || o.header == nil {
		return ""
	}
	return o.header.GetRaw("Type").String()
}

// Subtype returns the object's /Subtype name, or "" if absent.
func (o *Object) Subtype() string {
	if o == nil || o.header == nil {
		return ""
	}
	return o.header.GetRaw("Subtype").String()
}

// RemainingFilters lists the filters still needed to decode [Object.Content].
// For example, an image may retain DCTDecode. The returned slice is a copy.
// PHP equivalent: remaining filters after stream decoding.
func (o *Object) RemainingFilters() []string {
	if o == nil {
		return nil
	}
	return append([]string(nil), o.remainingFilters...)
}

// Content returns a copy of the object's decoded stream bytes, or nil when no stream
// content is stored (for example when RetainImageContent is false on an Image XObject).
// PHP equivalent: PDFObject::getContent().
func (o *Object) Content() []byte {
	if o == nil || !o.hasContent {
		return nil
	}
	out := make([]byte, len(o.content))
	copy(out, o.content)
	return out
}

// HasContent reports whether the object carries a stream payload.
func (o *Object) HasContent() bool {
	return o != nil && o.hasContent
}

// AsFont returns the [*Font] view if this object is a Font, or nil otherwise.
func (o *Object) AsFont() *Font {
	if o == nil {
		return nil
	}
	return o.font
}

// AsEncoding returns the [*Encoding] view if this object is an Encoding, or nil otherwise.
func (o *Object) AsEncoding() *Encoding {
	if o == nil {
		return nil
	}
	return o.encoding
}

// AsPage returns the [*Page] view if this object is a Page, or nil otherwise.
func (o *Object) AsPage() *Page {
	if o == nil {
		return nil
	}
	return o.page
}

// Details returns the object's header metadata map.
// PHP equivalent: PDFObject::getDetails($deep = true).
func (o *Object) Details(deep bool) map[string]any {
	return o.detailsWithVisited(deep, map[string]struct{}{}, 0)
}

func (o *Object) detailsWithVisited(deep bool, visited map[string]struct{}, depth int) map[string]any {
	if o == nil {
		return map[string]any{}
	}
	switch o.kind {
	case ObjectKindFont:
		if o.font != nil {
			return o.font.detailsWithVisited(deep, visited, depth)
		}
	case ObjectKindEncoding:
		if o.encoding != nil {
			return o.encoding.Details(deep)
		}
	}
	if o.header == nil {
		return map[string]any{}
	}
	return o.header.detailsWithVisited(deep, visited, depth)
}

// Text extracts plain text from this object (Page, Form XObject, or content stream).
// Image XObjects return "".
// PHP equivalent: PDFObject::getText(?Page $page = null).
func (o *Object) Text(page *Page) (string, error) {
	if o == nil {
		return "", nil
	}
	x := newExtraction(o.doc)
	s := o.text(page, x)
	if x.failure != nil {
		return "", x.failure
	}
	return s, nil
}
func (o *Object) text(page *Page, x *extraction) string {
	if o == nil || o.kind == ObjectKindImage {
		return ""
	}
	if o.kind == ObjectKindPage && o.page != nil {
		return o.page.text(x)
	}
	if !o.hasContent || len(o.content) == 0 {
		return ""
	}
	visited := make(map[string]struct{})
	if page != nil && page.id != "" {
		visited[page.id] = struct{}{}
	}
	if o.id != "" {
		visited[o.id] = struct{}{}
	}
	return extractTextFromStream(o.content, o, page, true, visited, 0, x)
}
