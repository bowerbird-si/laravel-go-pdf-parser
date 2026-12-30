package pdfparser_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	pdfparser "github.com/bowerbird-si/laravel-go-pdf-parser"
)

func TestParserGetConfigAndOptions(t *testing.T) {
	p, err := pdfparser.New(
		pdfparser.WithFontSpaceLimit(-80),
		pdfparser.WithHorizontalOffset("\t"),
		pdfparser.WithPDFWhitespaces("\x00\t\n\f\r "),
		pdfparser.WithPDFWhitespacesRegex(`[\0\t\n\f\r ]`),
		pdfparser.WithRetainImageContent(false),
		pdfparser.WithDecodeMemoryLimit(1024*1024),
		pdfparser.WithMaxNestingDepth(256),
		pdfparser.WithDataTmFontInfo(true),
		pdfparser.WithIgnoreEncryption(true),
		pdfparser.WithIgnoreFilterDecodingErrors(false),
		pdfparser.WithIgnoreMissingFilterDecoders(false),
	)
	if err != nil {
		t.Fatal(err)
	}
	cfg := p.Config()
	if cfg.FontSpaceLimit != -80 || cfg.HorizontalOffset != "\t" ||
		cfg.RetainImageContent || cfg.DecodeMemoryLimit != 1024*1024 ||
		cfg.MaxNestingDepth != 256 || !cfg.DataTmFontInfo || !cfg.IgnoreEncryption ||
		cfg.IgnoreFilterDecodingErrors || cfg.IgnoreMissingFilterDecoders {
		t.Fatalf("unexpected parser config: %+v", cfg)
	}

	// Negative limits must be rejected with ErrInvalidOption.
	if _, err := pdfparser.New(pdfparser.WithDecodeMemoryLimit(-1)); !errors.Is(err, pdfparser.ErrInvalidOption) {
		t.Fatalf("expected ErrInvalidOption, got %v", err)
	}
	if _, err := pdfparser.New(nil); !errors.Is(err, pdfparser.ErrInvalidOption) {
		t.Fatalf("expected ErrInvalidOption for nil option, got %v", err)
	}
}

func TestParserMissingFilterDecodersStrict(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "conformance", "pdfs", "unsupported_filter_stream.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := pdfparser.ParseBytes(raw)
	if err != nil {
		t.Fatal(err)
	}
	image := doc.ObjectByID("4_0")
	filters := image.RemainingFilters()
	if len(filters) != 1 || filters[0] != "DCTDecode" {
		t.Fatal(filters)
	}
	filters[0] = "changed"
	if image.RemainingFilters()[0] != "DCTDecode" || len(doc.ObjectByID("5_0").RemainingFilters()) != 0 {
		t.Fatal("unexpected remaining filters")
	}
	p, err := pdfparser.New(pdfparser.WithIgnoreMissingFilterDecoders(false))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.ParseBytes(raw); !errors.Is(err, pdfparser.ErrUnsupportedFilter) {
		t.Fatalf("expected ErrUnsupportedFilter, got %v", err)
	}
}

func TestDocumentSetObjectsTrailerAndPagesShallowDeep(t *testing.T) {
	doc, err := pdfparser.NewDocument()
	if err != nil {
		t.Fatal(err)
	}

	catHdr, err := pdfparser.ParseHeader("<< /Type /Catalog /Pages 2 0 R >>", doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	rootPagesHdr, err := pdfparser.ParseHeader("<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>", doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	subPagesHdr, err := pdfparser.ParseHeader("<< /Type /Pages /Kids [5 0 R] /Count 1 >>", doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	p1Hdr, err := pdfparser.ParseHeader("<< /Type /Page /Contents 6 0 R >>", doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	p2Hdr, err := pdfparser.ParseHeader("<< /Type /Page /Contents 7 0 R >>", doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	c1Hdr := pdfparser.NewHeader(doc)
	c2Hdr := pdfparser.NewHeader(doc)

	trailerHdr, err := pdfparser.ParseHeader("<< /Size 8 /Root 1 0 R >>", doc, nil)
	if err != nil {
		t.Fatal(err)
	}

	doc.SetTrailer(trailerHdr)
	doc.SetObjects(map[string]*pdfparser.Object{
		"1_0": pdfparser.NewObject(doc, catHdr, nil),
		"2_0": pdfparser.NewObject(doc, rootPagesHdr, nil),
		"3_0": pdfparser.NewObject(doc, subPagesHdr, nil),
		"4_0": pdfparser.NewObject(doc, p1Hdr, nil),
		"5_0": pdfparser.NewObject(doc, p2Hdr, nil),
		"6_0": pdfparser.NewObject(doc, c1Hdr, []byte("BT (Direct Page) Tj ET")),
		"7_0": pdfparser.NewObject(doc, c2Hdr, []byte("BT (Nested Page) Tj ET")),
	})
	doc.Init()

	// Shallow PagesNode traversal yields only direct Page child (4_0).
	pagesNode := &pdfparser.PagesNode{Object: doc.ObjectByID("2_0")}
	shallow, err := pagesNode.Pages(false)
	if err != nil {
		t.Fatal(err)
	}
	if len(shallow) != 1 || shallow[0].ID() != "4_0" {
		t.Fatalf("shallow pages: got %d", len(shallow))
	}
	deep, err := pagesNode.Pages(true)
	if err != nil {
		t.Fatal(err)
	}
	if len(deep) != 2 {
		t.Fatalf("deep pages: got %d", len(deep))
	}

	txt, err := doc.Text()
	if err != nil || txt != "Nested Page\n\nDirect Page" {
		t.Fatalf("programmatic doc text: got %q, err %v", txt, err)
	}
}

func TestPageFontsPageNumberRawAndFPDFCompat(t *testing.T) {
	pdf := buildMinimalTestPDF(map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 4 0 R >> /XObject << /Fm1 6 0 R >> >> /Contents 5 0 R >>",
		4: "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
		5: makeStreamObj("", []byte("BT /F1 12 Tf (Hello FPDF) Tj ET")),
		6: makeStreamObj("/Type /XObject /Subtype /Form /Resources << /Font << /F1 4 0 R >> >>", []byte("BT /F1 12 Tf (Form Text) Tj ET")),
		7: "<< /Producer (FPDF 1.86) >>",
	}, map[string]string{"Root": "1 0 R", "Info": "7 0 R"})

	doc, err := pdfparser.ParseBytes(pdf)
	if err != nil {
		t.Fatal(err)
	}
	pages, err := doc.Pages()
	if err != nil || len(pages) != 1 {
		t.Fatalf("pages: %v", err)
	}
	pg := pages[0]
	if pg.PageNumber() != 0 {
		t.Fatalf("expected page 0, got %d", pg.PageNumber())
	}
	if pg.Font("F1") == nil || pg.Font("1") == nil || pg.Font("Missing") != nil {
		t.Fatalf("page font lookup mismatch")
	}
	rawCmds, e1 := pg.ExtractRawData()
	decodedCmds, e2 := pg.ExtractDecodedRawData()
	if e1 != nil || e2 != nil || len(rawCmds) == 0 || len(decodedCmds) == 0 {
		t.Fatalf("expected non-empty raw and decoded commands")
	}
	if !pg.IsFPDF() {
		t.Fatalf("expected IsFPDF() == true")
	}
	if got, err := pg.FPDFXObjectPage("Fm1"); err != nil || got != "Form Text " {
		t.Fatalf("FPDFXObjectPage: got %q", got)
	}
}

func TestFontDirectDecodeAndSetTable(t *testing.T) {
	doc, _ := pdfparser.NewDocument()
	hdr, _ := pdfparser.ParseHeader("<< /Type /Font /Subtype /Type1 /BaseFont /TestFont /Encoding /WinAnsiEncoding >>", doc, nil)
	obj := pdfparser.NewObject(doc, hdr, nil)
	font := obj.AsFont()
	if font == nil {
		t.Fatal("expected Font object")
	}

	// DecodeContent with UTF-16BE BOM and WinAnsi.
	if got, err := font.DecodeContent([]byte{0xFE, 0xFF, 0x00, 'O', 0x00, 'K'}); err != nil || got != "OK" {
		t.Fatalf("DecodeContent UTF-16BE: got %q", got)
	}
	if got, err := font.DecodeContent([]byte{'A', 0x80}); err != nil || got != "A\u20ac" {
		t.Fatalf("DecodeContent WinAnsi: got %q", got)
	}

	// DecodeText with kerning adjustments.
	cmds := []pdfparser.TextCommand{
		{Type: "(", Content: "Hi"},
		{Type: "n", Content: "-100"},
		{Type: "(", Content: "There"},
	}
	if got, err := font.DecodeText(cmds, 4); err != nil || got != "Hi There" {
		t.Fatalf("DecodeText: got %q", got)
	}

	// SetTable and TranslateChar with useDefault=true and false.
	font.SetTable(map[uint32]string{0x41: "Alpha"})
	if got := font.TranslateChar([]byte{0x41}, true); got != "Alpha" {
		t.Fatalf("TranslateChar mapped: got %q", got)
	}
	if got := font.TranslateChar([]byte{0x42}, true); got != "?" {
		t.Fatalf("TranslateChar unmapped default: got %q", got)
	}
	if got := font.TranslateChar([]byte{0x42}, false); got != "B" {
		t.Fatalf("TranslateChar unmapped raw: got %q", got)
	}
}

func TestFilterChainIndirectFilterAndLengthTruncation(t *testing.T) {
	payload := compressZlib([]byte("BT (Indirect Filter) Tj ET"))
	// Append trailing junk bytes past /Length to confirm /Length truncation works.
	padded := append(append([]byte(nil), payload...), []byte("TRAILING_JUNK")...)

	pdf := buildMinimalTestPDF(map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Parent 2 0 R /Contents 4 0 R >>",
		4: "<< /Filter 5 0 R /Length " + string([]byte{'0' + byte(len(payload)/10), '0' + byte(len(payload)%10)}) + " >>\nstream\n" + string(padded) + "\nendstream",
		5: "[/FlateDecode]",
	}, map[string]string{"Root": "1 0 R"})

	doc, err := pdfparser.ParseBytes(pdf)
	if err != nil {
		t.Fatal(err)
	}
	txt, err := doc.Text()
	if err != nil || txt != "Indirect Filter" {
		t.Fatalf("indirect filter chain: got %q, err %v", txt, err)
	}
}

func TestElementPrimitivesAndFactory(t *testing.T) {
	missing := pdfparser.NewMissingElement()
	if !missing.IsMissing() || missing.Equals("") || missing.String() != "" {
		t.Fatalf("ElementMissing contract failed")
	}

	off := 0
	ref, ok := pdfparser.ParseElementXRef("7 0 R", nil, &off)
	if !ok || !ref.Equals(7) || !ref.Equals("7_0") || ref.String() != "#Obj#7_0" {
		t.Fatalf("ElementXRef contract failed: %v", ref)
	}

	off = 0
	st, ok := pdfparser.ParseElementStruct("<< /Key (Val) >>", nil, &off)
	if !ok || st.Header() == nil || !st.Header().Has("Key") {
		t.Fatalf("ElementStruct contract failed")
	}

	// Verify PDFObject subtype factory dispatch.
	doc, _ := pdfparser.NewDocument()
	cases := []struct {
		header string
		class  string
	}{
		{"<< /Type /Pages >>", "Pages"},
		{"<< /Type /Page >>", "Page"},
		{"<< /Type /Encoding >>", "Encoding"},
		{"<< /Type /Font /Subtype /Type0 >>", "FontType0"},
		{"<< /Type /Font /Subtype /Type1 >>", "FontType1"},
		{"<< /Type /Font /Subtype /TrueType >>", "FontTrueType"},
		{"<< /Type /Font /Subtype /Type3 >>", "FontType3"},
		{"<< /Type /Font /Subtype /CIDFontType0 >>", "FontCIDFontType0"},
		{"<< /Type /Font /Subtype /CIDFontType2 >>", "FontCIDFontType2"},
		{"<< /Type /XObject /Subtype /Form >>", "Form"},
		{"<< /Type /XObject /Subtype /Image >>", "Image"},
		{"<< /Type /Other >>", "PDFObject"},
	}
	for _, tc := range cases {
		hdr, err := pdfparser.ParseHeader(tc.header, doc, nil)
		if err != nil {
			t.Fatalf("%s: %v", tc.header, err)
		}
		obj := pdfparser.NewObject(doc, hdr, nil)
		if obj.ClassName() != tc.class {
			t.Fatalf("%s: got class %q, want %q", tc.header, obj.ClassName(), tc.class)
		}
	}
}

func TestXMPEmptyLeafVsEmptyContainerAndToUnicodeFallback(t *testing.T) {
	doc, err := pdfparser.NewDocument()
	if err != nil {
		t.Fatal(err)
	}
	xmp := `<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#"><rdf:Description xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:description></dc:description><dc:subject><rdf:Bag></rdf:Bag></dc:subject><dc:title>Keep</dc:title></rdf:Description></rdf:RDF></x:xmpmeta>`
	doc.ExtractXMPMetadata(xmp)
	doc.Init()
	details := doc.Details()
	if _, exists := details["dc:description"]; exists {
		t.Fatalf("empty leaf dc:description should be omitted, got %#v", details["dc:description"])
	}
	if subj, exists := details["dc:subject"]; !exists || subj != "" {
		t.Fatalf("empty container dc:subject should collapse to empty string, got exists=%v val=%#v", exists, subj)
	}
	if details["dc:title"] != "Keep" {
		t.Fatalf("dc:title = %#v, want Keep", details["dc:title"])
	}
}
