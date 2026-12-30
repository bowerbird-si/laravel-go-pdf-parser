package pdfparser

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func FuzzParseContent(f *testing.F) {
	// Seed with synthetic conformance PDFs and malformed inputs.
	pdfsDir := filepath.Join("testdata", "conformance", "pdfs")
	if entries, err := os.ReadDir(pdfsDir); err == nil {
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".pdf") {
				if raw, err := os.ReadFile(filepath.Join(pdfsDir, e.Name())); err == nil {
					f.Add(raw)
				}
			}
		}
	}
	f.Add([]byte(""))
	f.Add([]byte("%PDF-1.4\nstartxref\n0\n%%EOF\n"))
	f.Add([]byte("%PDF-1.7\n[[[[[[[[[["))

	p, err := New(
		WithMaxInputBytes(2*1024*1024),
		WithDecodeMemoryLimit(1*1024*1024),
		WithMaxTotalDecodedBytes(4*1024*1024),
		WithMaxNestingDepth(256),
		WithMaxXRefEntries(10_000),
		WithMaxObjects(10_000),
		WithMaxXRefSections(64),
		WithMaxBFRangeSpan(4096),
		WithMaxCMapEntries(8192),
		WithMaxXMPBytes(256*1024),
		WithMaxXMPDepth(64),
		WithMaxXMPNodes(1000),
	)
	if err != nil {
		f.Fatal(err)
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		doc, err := p.ParseBytes(data)
		if err != nil || doc == nil {
			return
		}
		_, _ = doc.Text()
		_ = doc.Details()
		if pages, err := doc.Pages(); err == nil {
			for i, pg := range pages {
				if i >= 16 {
					break
				}
				_, _ = pg.Text()
				_, _ = pg.TextArray()
				_, _ = pg.DataTm()
			}
		}
	})
}

func FuzzFilters(f *testing.F) {
	f.Add([]byte("48 65 6C 6C 6F>"))
	f.Add([]byte("<~87cURD]j7BEbo80~>"))
	f.Add([]byte("z~>"))
	f.Add([]byte{0x78, 0x9c, 0x03, 0x00, 0x00, 0x00, 0x00, 0x01})
	f.Add([]byte{0x80, 0x00, 0x80})
	f.Add([]byte{0x04, 'H', 'e', 'l', 'l', 'o', 0x80})

	const limit int64 = 256 * 1024
	filters := AvailableFilters()

	f.Fuzz(func(t *testing.T, data []byte) {
		for _, name := range filters {
			out, err := DecodeFilter(name, data, limit)
			if err == nil && int64(len(out)) > limit {
				t.Fatalf("filter %s exceeded limit %d: got %d", name, limit, len(out))
			}
		}
		_, _ = decodePredictor(data, 12, 4, 1, 8, limit, nil)
	})
}

func FuzzCMapAndXMP(f *testing.F) {
	f.Add([]byte("begincmap\n1 begincodespacerange\n<0000> <FFFF>\nendcodespacerange\n1 beginbfchar\n<0001> <0041>\nendbfchar\n1 beginbfrange\n<0010> <0015> <0061>\nendbfrange\nendcmap"))
	f.Add([]byte("begincmap\n1 beginbfrange\n<00000000> <FFFFFFFF> <0000>\nendbfrange\nendcmap"))
	f.Add([]byte(`<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#"><rdf:Description xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>Test</dc:title></rdf:Description></rdf:RDF></x:xmpmeta>`))
	f.Add([]byte(`<!DOCTYPE x [<!ENTITY a "lol">]><x:xmpmeta>&a;</x:xmpmeta>`))

	cfg := DefaultConfig()
	cfg.MaxXMPBytes = 256 * 1024
	cfg.MaxXMPDepth = 64
	cfg.MaxXMPNodes = 1000

	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = parseToUnicodeCMap(data, 4096, 8192)
		_ = parseXMPPacket(string(data), cfg)
	})
}

func FuzzElementsAndLexer(f *testing.F) {
	f.Add([]byte("<< /Type /Page /Count 3 /MediaBox [0 0 612 792] /Date (D:20261215120000Z) >>"))
	f.Add([]byte("(Hello \\(world\\) \\101 \\\\ end)"))
	f.Add([]byte("<FEFF0048006920AC>"))
	f.Add([]byte("[1 2 3 [4 5]]"))
	f.Add([]byte("BT /F1 12 Tf 1 0 0 1 50 700 Tm (Hello) Tj BI /W 1 /H 1 ID \x00 EI ET"))

	f.Fuzz(func(t *testing.T, data []byte) {
		s := string(data)
		off := 0
		_, _ = ParseHeader(s, nil, &off)
		off = 0
		_, _ = ParseElementArray(s, nil, &off)
		off = 0
		_, _ = ParseElementString(s, nil, &off)
		off = 0
		_, _ = ParseElementHexa(s, nil, &off)
		off = 0
		_, _ = ParseElementDate(s, nil, &off)
		off = 0
		_, _ = ParseElementName(s, nil, &off)
		off = 0
		_, _ = ParseElementNumeric(s, nil, &off)
		off = 0
		_, _ = ParseElementXRef(s, nil, &off)
		_ = DecodeOctal(s)
		_ = DecodeHexadecimal(s, false)
		_ = DecodeEntities(s)
		_ = DecodeUnicode(s)
		_ = parseContentStreamCommands(data, true)
	})
}

func FuzzFontDecode(f *testing.F) {
	f.Add([]byte("Caf\xE9 \x80 \x93Hi\x94"))
	f.Add([]byte("\xFE\xFF\x00H\x00i\x20\xAC"))
	f.Add([]byte{0x18, 0x19, 0x7F, 0x80, 0x93, 0xA0, 0xAD, 0xE9})

	doc, _ := NewDocument()
	hdr, _ := ParseHeader("<< /Type /Font /Subtype /Type1 /BaseFont /FuzzFont /Encoding << /BaseEncoding /WinAnsiEncoding /Differences [65 /Aacute /Euro] >> >>", doc, nil)
	fontObj := NewObject(doc, hdr, nil)
	font := fontObj.AsFont()
	font.Init()

	f.Fuzz(func(t *testing.T, data []byte) {
		_ = ConvertPDFDocToUTF8(data)
		_, _ = font.DecodeContent(data)
		_, _ = font.DecodeText([]TextCommand{{Type: "(", Content: string(data)}}, 4)
		_ = decodeNamedEncoding("WinAnsiEncoding", data)
		_ = decodeNamedEncoding("MacRomanEncoding", data)
		_ = decodeNamedEncoding("StandardEncoding", data)
	})
}
