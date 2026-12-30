package pdfparser_test

import (
	"bytes"
	"compress/flate"
	"compress/zlib"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	pdfparser "github.com/bowerbird-si/laravel-go-pdf-parser"
)

func buildMinimalTestPDF(objects map[int]string, trailerExtra map[string]string) []byte {
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")

	maxObj := 0
	for n := range objects {
		if n > maxObj {
			maxObj = n
		}
	}
	offsets := make(map[int]int, len(objects))
	for i := 1; i <= maxObj; i++ {
		body, ok := objects[i]
		if !ok {
			continue
		}
		offsets[i] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", i, body)
	}

	xrefOff := buf.Len()
	size := maxObj + 1
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", size)
	for i := 1; i < size; i++ {
		if off, ok := offsets[i]; ok {
			fmt.Fprintf(&buf, "%010d 00000 n \n", off)
		} else {
			buf.WriteString("0000000000 65535 f \n")
		}
	}

	var tparts []string
	tparts = append(tparts, fmt.Sprintf("/Size %d", size))
	for k, v := range trailerExtra {
		tparts = append(tparts, fmt.Sprintf("/%s %s", k, v))
	}
	fmt.Fprintf(&buf, "trailer\n<< %s >>\nstartxref\n%d\n%%%%EOF\n", strings.Join(tparts, " "), xrefOff)
	return buf.Bytes()
}

func makeStreamObj(dict string, payload []byte) string {
	if dict == "" {
		return fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(payload), string(payload))
	}
	return fmt.Sprintf("<< %s /Length %d >>\nstream\n%s\nendstream", dict, len(payload), string(payload))
}

func compressZlib(data []byte) []byte {
	var buf bytes.Buffer
	zw, _ := zlib.NewWriterLevel(&buf, zlib.BestCompression)
	_, _ = zw.Write(data)
	_ = zw.Close()
	return buf.Bytes()
}

func TestSecurityDecompressionBombSingleStream(t *testing.T) {
	// 10 MiB of zeroes compresses to ~10 KiB.
	bomb := compressZlib(make([]byte, 10*1024*1024))
	pdf := buildMinimalTestPDF(map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Parent 2 0 R /Contents 4 0 R >>",
		4: makeStreamObj("/Filter /FlateDecode", bomb),
	}, map[string]string{"Root": "1 0 R"})

	p, err := pdfparser.New(
		pdfparser.WithDecodeMemoryLimit(64*1024),
		pdfparser.WithIgnoreFilterDecodingErrors(false),
	)
	if err != nil {
		t.Fatal(err)
	}
	_, err = p.ParseBytes(pdf)
	var le *pdfparser.LimitError
	if !errors.Is(err, pdfparser.ErrLimitExceeded) || !errors.As(err, &le) || le.Kind != pdfparser.LimitDecodeMemory {
		t.Fatalf("expected LimitError(decode_memory_limit), got %v", err)
	}
}

func TestSecurityMultiStreamCumulativeBudget(t *testing.T) {
	// 20 streams each decompressing to 64 KiB (under 128 KiB per-stream cap,
	// but 1280 KiB total > 512 KiB per-document cap).
	chunk := compressZlib(bytes.Repeat([]byte("X"), 64*1024))
	objs := map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Parent 2 0 R >>",
	}
	for i := 4; i < 24; i++ {
		objs[i] = makeStreamObj("/Filter /FlateDecode", chunk)
	}
	pdf := buildMinimalTestPDF(objs, map[string]string{"Root": "1 0 R"})

	p, err := pdfparser.New(
		pdfparser.WithDecodeMemoryLimit(128*1024),
		pdfparser.WithMaxTotalDecodedBytes(512*1024),
	)
	if err != nil {
		t.Fatal(err)
	}
	_, err = p.ParseBytes(pdf)
	var le *pdfparser.LimitError
	if !errors.Is(err, pdfparser.ErrLimitExceeded) || !errors.As(err, &le) || le.Kind != pdfparser.LimitTotalDecodedBytes {
		t.Fatalf("expected LimitError(max_total_decoded_bytes), got %v", err)
	}
}

func TestSecurityMaxInputBytes(t *testing.T) {
	pdf := buildMinimalTestPDF(map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Parent 2 0 R >>",
	}, map[string]string{"Root": "1 0 R"})

	p, err := pdfparser.New(pdfparser.WithMaxInputBytes(32))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.ParseBytes(pdf); !errors.Is(err, pdfparser.ErrLimitExceeded) {
		t.Fatalf("ParseBytes: expected ErrLimitExceeded, got %v", err)
	}
	if _, err := p.ParseReader(bytes.NewReader(pdf)); !errors.Is(err, pdfparser.ErrLimitExceeded) {
		t.Fatalf("ParseReader: expected ErrLimitExceeded, got %v", err)
	}
	tmp := filepath.Join(t.TempDir(), "tiny.pdf")
	if err := os.WriteFile(tmp, pdf, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := p.ParseFile(tmp); !errors.Is(err, pdfparser.ErrLimitExceeded) {
		t.Fatalf("ParseFile: expected ErrLimitExceeded, got %v", err)
	}
}

func TestSecurityDeepNestingAndCommentRunsStackSafe(t *testing.T) {
	// 8000 nested arrays + 20000 consecutive comment lines must not overflow the stack.
	deepArr := strings.Repeat("[", 8000) + "1" + strings.Repeat("]", 8000)
	deepDict := strings.Repeat("<< /A ", 6000) + "1" + strings.Repeat(" >>", 6000)
	comments := strings.Repeat("% comment line\n", 20000)

	pdf := buildMinimalTestPDF(map[int]string{
		1: comments + "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Parent 2 0 R /Contents 4 0 R >>",
		4: makeStreamObj("", []byte("BT (Safe) Tj ET")),
		5: deepArr,
		6: deepDict,
	}, map[string]string{"Root": "1 0 R"})

	doc, err := pdfparser.ParseBytes(pdf)
	if err != nil {
		t.Fatalf("deep nesting parse failed: %v", err)
	}
	txt, err := doc.Text()
	if err != nil || txt != "Safe" {
		t.Fatalf("got text %q, err %v", txt, err)
	}
}

func TestSecurityCyclicPrevXRef(t *testing.T) {
	// Self-referencing /Prev points back to the xref table's own offset.
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	o1 := buf.Len()
	buf.WriteString("1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n")
	o2 := buf.Len()
	buf.WriteString("2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n")
	o3 := buf.Len()
	buf.WriteString("3 0 obj\n<< /Type /Page /Parent 2 0 R /Contents 4 0 R >>\nendobj\n")
	o4 := buf.Len()
	buf.WriteString("4 0 obj\n" + makeStreamObj("", []byte("BT (Cycle OK) Tj ET")) + "\nendobj\n")

	xrefOff := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 5\n0000000000 65535 f \n%010d 00000 n \n%010d 00000 n \n%010d 00000 n \n%010d 00000 n \n", o1, o2, o3, o4)
	fmt.Fprintf(&buf, "trailer\n<< /Size 5 /Root 1 0 R /Prev %d >>\nstartxref\n%d\n%%%%EOF\n", xrefOff, xrefOff)

	doc, err := pdfparser.ParseBytes(buf.Bytes())
	if err != nil {
		t.Fatalf("cyclic /Prev failed: %v", err)
	}
	txt, err := doc.Text()
	if err != nil || txt != "Cycle OK" {
		t.Fatalf("got %q, err %v", txt, err)
	}
}

func TestSecurityXRefAndObjectCountCaps(t *testing.T) {
	pdf := buildMinimalTestPDF(map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Parent 2 0 R >>",
		4: "<< /A 1 >>",
		5: "<< /B 2 >>",
	}, map[string]string{"Root": "1 0 R"})

	if _, err := pdfparser.ParseBytes(pdf, pdfparser.WithMaxXRefEntries(3)); !errors.Is(err, pdfparser.ErrLimitExceeded) {
		t.Fatalf("expected ErrLimitExceeded for MaxXRefEntries, got %v", err)
	}
	if _, err := pdfparser.ParseBytes(pdf, pdfparser.WithMaxObjects(2)); !errors.Is(err, pdfparser.ErrLimitExceeded) {
		t.Fatalf("expected ErrLimitExceeded for MaxObjects, got %v", err)
	}
}

func TestSecurityCyclicIndirectRefs(t *testing.T) {
	// Cyclic /Filter and /Length indirect references and cyclic header details must terminate cleanly.
	pdf := buildMinimalTestPDF(map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R /Self 1 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Parent 2 0 R /Contents 4 0 R >>",
		4: "<< /Filter 5 0 R /Length 6 0 R >>\nstream\nBT (Ref OK) Tj ET\nendstream",
		5: "5 0 R",
		6: "6 0 R",
	}, map[string]string{"Root": "1 0 R"})

	doc, err := pdfparser.ParseBytes(pdf)
	if err != nil {
		t.Fatalf("cyclic indirect refs failed: %v", err)
	}
	_ = doc.ObjectByID("1_0").Details(true)
	txt, err := doc.Text()
	if err != nil || txt != "Ref OK" {
		t.Fatalf("got %q, err %v", txt, err)
	}
}

func TestSecurityDiamondDAGFormXObject(t *testing.T) {
	// 25-level diamond DAG where each level invokes the next level twice (2^25 naive paths).
	objs := map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Parent 2 0 R /Resources << /XObject << /F0 10 0 R >> >> /Contents 4 0 R >>",
		4: makeStreamObj("", []byte("/F0 Do /F0 Do")),
	}
	for lvl := 0; lvl < 25; lvl++ {
		id := 10 + lvl
		nextID := id + 1
		if lvl < 24 {
			objs[id] = makeStreamObj(
				fmt.Sprintf("/Type /XObject /Subtype /Form /Resources << /XObject << /N %d 0 R >> >>", nextID),
				[]byte("/N Do /N Do"),
			)
		} else {
			objs[id] = makeStreamObj("/Type /XObject /Subtype /Form", []byte("BT (Leaf) Tj ET"))
		}
	}
	pdf := buildMinimalTestPDF(objs, map[string]string{"Root": "1 0 R"})

	start := time.Now()
	doc, err := pdfparser.ParseBytes(pdf)
	if err != nil {
		t.Fatal(err)
	}
	txt, err := doc.Text()
	if err != nil {
		t.Fatal(err)
	}
	if txt != "Leaf" {
		t.Fatalf("expected Leaf, got %q", txt)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("diamond DAG took too long: %v", elapsed)
	}
}

func TestSecurityCMapBFRangeSpanCap(t *testing.T) {
	hugeCMap := "begincmap\n1 begincodespacerange\n<00000000> <FFFFFFFF>\nendcodespacerange\n1 beginbfrange\n<00000000> <FFFFFFFF> <0000>\nendbfrange\nendcmap\n"
	pdf := buildMinimalTestPDF(map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 4 0 R >> >> /Contents 6 0 R >>",
		4: "<< /Type /Font /Subtype /Type0 /BaseFont /BombFont /ToUnicode 5 0 R >>",
		5: makeStreamObj("", []byte(hugeCMap)),
		6: makeStreamObj("", []byte("BT /F1 12 Tf (A) Tj ET")),
	}, map[string]string{"Root": "1 0 R"})

	start := time.Now()
	_, err := pdfparser.ParseBytes(pdf)
	if !errors.Is(err, pdfparser.ErrLimitExceeded) {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("huge bfrange took too long: %v", elapsed)
	}
}

func TestSecurityXMPXXEAndLimits(t *testing.T) {
	doc, err := pdfparser.NewDocument(
		pdfparser.WithMaxXMPBytes(1024),
		pdfparser.WithMaxXMPDepth(10),
		pdfparser.WithMaxXMPNodes(50),
	)
	if err != nil {
		t.Fatal(err)
	}

	// 1. XXE DOCTYPE must be rejected cleanly.
	xxe := `<?xml version="1.0"?><!DOCTYPE foo [<!ENTITY xxe SYSTEM "file:///etc/passwd">]><x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#"><rdf:Description xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>&xxe;</dc:title></rdf:Description></rdf:RDF></x:xmpmeta>`
	doc.ExtractXMPMetadata(xxe)
	if _, exists := doc.Details()["dc:title"]; exists {
		t.Fatalf("XXE packet should have been rejected")
	}

	// 2. Deep nesting (> 10) must be ignored cleanly.
	deep := strings.Repeat("<a>", 20) + "x" + strings.Repeat("</a>", 20)
	doc.ExtractXMPMetadata(deep)

	// 3. Oversized (> 1024 bytes) must be ignored cleanly.
	oversized := "<x:xmpmeta><dc:title>" + strings.Repeat("A", 2000) + "</dc:title></x:xmpmeta>"
	doc.ExtractXMPMetadata(oversized)
	if _, exists := doc.Details()["dc:title"]; exists {
		t.Fatalf("oversized XMP should have been ignored")
	}

	// 4. Too many nodes (> 50) must be ignored cleanly.
	var sb strings.Builder
	sb.WriteString(`<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#"><rdf:Description xmlns:dc="http://purl.org/dc/elements/1.1/">`)
	for i := range 60 {
		fmt.Fprintf(&sb, "<dc:k%d>v</dc:k%d>", i, i)
	}
	sb.WriteString(`</rdf:Description></rdf:RDF></x:xmpmeta>`)
	doc.ExtractXMPMetadata(sb.String())
	if _, exists := doc.Details()["dc:k0"]; exists {
		t.Fatalf("over-node XMP should have been ignored")
	}
}

func TestSecurityFlateBadAdlerAndRawFallbackInMemory(t *testing.T) {
	// Zlib header + valid raw deflate payload + corrupted Adler-32 trailer.
	z := compressZlib([]byte("fallback ok"))
	corruptTrailer := append([]byte(nil), z...)
	corruptTrailer[len(corruptTrailer)-1] ^= 0xFF

	got, err := pdfparser.DecodeFilter("FlateDecode", corruptTrailer, 1024)
	if err != nil || string(got) != "fallback ok" {
		t.Fatalf("corrupt Adler-32 fallback: got %q, err %v", got, err)
	}

	// Raw deflate without zlib header.
	var raw bytes.Buffer
	fw, _ := flate.NewWriter(&raw, flate.DefaultCompression)
	_, _ = fw.Write([]byte("pure raw deflate"))
	_ = fw.Close()
	got, err = pdfparser.DecodeFilter("FlateDecode", raw.Bytes(), 1024)
	if err != nil || string(got) != "pure raw deflate" {
		t.Fatalf("raw deflate fallback: got %q, err %v", got, err)
	}
}

func TestSecurityCRLFLineEndingFallback(t *testing.T) {
	// Build an LF PDF, then convert LF -> CRLF without updating startxref offset.
	lfPDF := buildMinimalTestPDF(map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Parent 2 0 R /Contents 4 0 R >>",
		4: makeStreamObj("", []byte("BT (CRLF Recovered) Tj ET")),
	}, map[string]string{"Root": "1 0 R"})
	crlfPDF := bytes.ReplaceAll(lfPDF, []byte("\n"), []byte("\r\n"))

	doc, err := pdfparser.ParseBytes(crlfPDF)
	if err != nil {
		t.Fatalf("CRLF fallback parse failed: %v", err)
	}
	txt, err := doc.Text()
	if err != nil || txt != "CRLF Recovered" {
		t.Fatalf("got %q, err %v", txt, err)
	}
}

func TestSecurityConcurrentParsingRaceFree(t *testing.T) {
	pdfsDir := filepath.Join("testdata", "conformance", "pdfs")
	entries, err := os.ReadDir(pdfsDir)
	if err != nil {
		t.Fatal(err)
	}
	var samples [][]byte
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".pdf") {
			b, err := os.ReadFile(filepath.Join(pdfsDir, e.Name()))
			if err != nil {
				t.Fatal(err)
			}
			samples = append(samples, b)
		}
	}

	p, err := pdfparser.New()
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func(seed int) {
			defer wg.Done()
			for i := range samples {
				raw := samples[(i+seed)%len(samples)]
				doc, err := p.ParseBytes(raw)
				if err != nil {
					continue
				}
				_, _ = doc.Text()
				_ = doc.Details()
				if pages, err := doc.Pages(); err == nil {
					for _, pg := range pages {
						_, _ = pg.DataTm()
					}
				}
			}
		}(g)
	}
	wg.Wait()
}

func TestPageCollectionOptions(t *testing.T) {
	pdf := buildMinimalTestPDF(map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>",
		3: "<< /Type /Page /Parent 2 0 R /Contents [5 0 R 5 0 R] >>",
		4: "<< /Type /Page /Parent 2 0 R /Contents 5 0 R >>",
		5: makeStreamObj("", []byte("BT (A) Tj ET")),
	}, map[string]string{"Root": "1 0 R"})
	for _, tc := range []struct {
		option pdfparser.Option
		kind   pdfparser.LimitKind
	}{
		{pdfparser.WithMaxPages(1), pdfparser.LimitPages},
		{pdfparser.WithMaxTotalDecodedBytes(23), pdfparser.LimitTotalDecodedBytes},
	} {
		_, err := pdfparser.ParseBytes(pdf, tc.option)
		var le *pdfparser.LimitError
		if !errors.As(err, &le) || le.Kind != tc.kind {
			t.Fatalf("wanted %v, got %v", tc.kind, err)
		}
	}
	doc, err := pdfparser.ParseReader(bytes.NewReader(pdf), pdfparser.WithMaxInputBytes(1<<63-1), pdfparser.WithMaxPages(2), pdfparser.WithMaxTotalDecodedBytes(24))
	if err != nil {
		t.Fatal(err)
	}
	if pages, err := doc.Pages(); err != nil || len(pages) != 2 {
		t.Fatalf("pages: %d, %v", len(pages), err)
	}
}

func TestConfiguredLimits(t *testing.T) {
	p, err := pdfparser.New(pdfparser.WithConfig(pdfparser.Config{MaxPages: 3}))
	if err != nil {
		t.Fatal(err)
	}
	c := p.Config()
	d := pdfparser.DefaultConfig()
	if c.MaxPages != 3 || c.MaxInputBytes != d.MaxInputBytes || c.DecodeMemoryLimit != d.DecodeMemoryLimit ||
		c.MaxTotalDecodedBytes != d.MaxTotalDecodedBytes || c.MaxNestingDepth != d.MaxNestingDepth ||
		c.MaxXRefEntries != d.MaxXRefEntries || c.MaxObjects != d.MaxObjects || c.MaxXRefSections != d.MaxXRefSections ||
		c.MaxIndirectionDepth != d.MaxIndirectionDepth || c.MaxPageTreeDepth != d.MaxPageTreeDepth ||
		c.MaxBFRangeSpan != d.MaxBFRangeSpan || c.MaxCMapEntries != d.MaxCMapEntries ||
		c.MaxXMPBytes != d.MaxXMPBytes || c.MaxXMPDepth != d.MaxXMPDepth || c.MaxXMPNodes != d.MaxXMPNodes {
		t.Fatal(c)
	}
	d.MaxInputBytes = 0
	_, err = pdfparser.New(pdfparser.WithConfig(d))
	if !errors.Is(err, pdfparser.ErrInvalidOption) {
		t.Fatalf("explicit input limit: %v", err)
	}
}

func TestDateLiteral(t *testing.T) {
	pdf := buildMinimalTestPDF(map[int]string{1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Contents 4 0 R >>",
		4: "(D:123é5)"}, map[string]string{"Root": "1 0 R"})
	_, err := pdfparser.ParseBytes(pdf)
	if err != nil {
		t.Fatal(err)
	}
}

func TestPageDictionary(t *testing.T) {
	pdf := buildMinimalTestPDF(map[int]string{1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Contents 4 0 R >>",
		4: "<< /1 5 0 R /2 5 0 R >>",
		5: "<<  /Length 12 >>\nstream\nBT (A) Tj ET\nendstream"}, map[string]string{"Root": "1 0 R"})
	_, err := pdfparser.ParseBytes(pdf, pdfparser.WithMaxTotalDecodedBytes(15))
	if !errors.Is(err, pdfparser.ErrLimitExceeded) {
		t.Fatalf("expected limit, got %v", err)
	}
}

func TestTrailerRoot(t *testing.T) {
	pdf := buildMinimalTestPDF(map[int]string{1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Contents 4 0 R >>",
		4: "<<  /Length 14 >>\nstream\nBT (One) Tj ET\nendstream",
		5: "<< /Type /Catalog /Pages 6 0 R >>",
		6: "<< /Type /Pages /Kids [7 0 R] /Count 1 >>",
		7: "<< /Type /Page /Contents 8 0 R >>",
		8: "<<  /Length 14 >>\nstream\nBT (Two) Tj ET\nendstream"}, map[string]string{"Root": "5 0 R"})
	doc, err := pdfparser.ParseBytes(pdf)
	if err != nil {
		t.Fatal(err)
	}
	if s, _ := doc.Text(); s != "Two" {
		t.Fatal(s)
	}
}

func TestFormPosition(t *testing.T) {
	pdf := buildMinimalTestPDF(map[int]string{1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Resources << /XObject << /F 5 0 R >> >> /Contents 4 0 R >>",
		4: "<<  /Length 28 >>\nstream\n/F Do BT 1 2 Td (Main) Tj ET\nendstream",
		5: "<< /Type /XObject /Subtype /Form /Length 15 >>\nstream\nBT (Form) Tj ET\nendstream"}, map[string]string{"Root": "1 0 R"})
	doc, err := pdfparser.ParseBytes(pdf)
	if err != nil {
		t.Fatal(err)
	}
	pages, _ := doc.Pages()
	if v, err := pages[0].DataTm(); err != nil || len(v) != 1 || v[0].Text != "Main" {
		t.Fatal(v)
	}
}

func TestPageTreeDepth(t *testing.T) {
	pdf := buildMinimalTestPDF(map[int]string{1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [4 0 R] >>",
		3: "<< /Type /Page /Contents 4 0 R >>",
		4: "<< /Type /Pages /Kids [5 0 R] >>",
		5: "<< /Type /Pages /Kids [3 0 R] >>"}, map[string]string{"Root": "1 0 R"})
	_, err := pdfparser.ParseBytes(pdf, pdfparser.WithConfig(func() pdfparser.Config { c := pdfparser.DefaultConfig(); c.MaxPageTreeDepth = 1; return c }()))
	if !errors.Is(err, pdfparser.ErrLimitExceeded) {
		t.Fatalf("expected limit, got %v", err)
	}
}

func TestConfiguredPageCount(t *testing.T) {
	pdf := buildMinimalTestPDF(map[int]string{1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Contents 4 0 R >>",
		4: "<<  /Length 0 >>\nstream\n\nendstream"}, map[string]string{"Root": "1 0 R"})
	_, err := pdfparser.ParseBytes(pdf, pdfparser.WithMaxPages(0))
	if err == nil {
		t.Fatal("expected configuration error")
	}
}

func TestFilterList(t *testing.T) {
	pdf := buildMinimalTestPDF(map[int]string{1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Contents 4 0 R >>",
		4: "<< /Filter [" + strings.Repeat("/Unknown ", 65) + "] /Length 3 >>\nstream\nabc\nendstream"}, map[string]string{"Root": "1 0 R"})
	_, err := pdfparser.ParseBytes(pdf)
	if !errors.Is(err, pdfparser.ErrLimitExceeded) {
		t.Fatalf("expected limit, got %v", err)
	}
}

func TestMappingCount(t *testing.T) {
	pdf := buildMinimalTestPDF(map[int]string{1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Contents 4 0 R >>",
		4: "<<  /Length 0 >>\nstream\n\nendstream",
		5: "<< /Type /Font /Subtype /Type0 /ToUnicode 6 0 R >>",
		6: "<<  /Length 35 >>\nstream\n1 beginbfchar\n<01> <0041>\nendbfchar\nendstream",
		7: "<< /Type /Font /Subtype /Type0 /ToUnicode 8 0 R >>",
		8: "<<  /Length 35 >>\nstream\n1 beginbfchar\n<01> <0041>\nendbfchar\nendstream"}, map[string]string{"Root": "1 0 R"})
	_, err := pdfparser.ParseBytes(pdf, pdfparser.WithMaxCMapEntries(1))
	if !errors.Is(err, pdfparser.ErrLimitExceeded) {
		t.Fatalf("expected limit, got %v", err)
	}
}

func TestCurrentRevision(t *testing.T) {
	b := buildMinimalTestPDF(map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>", 2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Contents 4 0 R >>", 4: makeStreamObj("", []byte("BT (Draft) Tj ET")),
	}, map[string]string{"Root": "1 0 R"})
	prev := bytes.Index(b, []byte("xref\n"))
	b = fmt.Appendf(b, "xref\n4 1\n0000000000 00001 f \ntrailer\n<< /Size 5 /Root 1 0 R /Prev %d >>\nstartxref\n%d\n%%%%EOF\n", prev, len(b))
	doc, err := pdfparser.ParseBytes(b)
	if err != nil {
		t.Fatal(err)
	}
	if text, err := doc.Text(); err != nil || text != "" {
		t.Fatalf("current page %q, %v", text, err)
	}
}
func TestResourceNames(t *testing.T) {
	b := buildMinimalTestPDF(map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>", 2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Resources << /XObject << /1 5 0 R /F1 6 0 R >> >> /Contents 4 0 R >>",
		4: makeStreamObj("", []byte("/1 Do")), 5: makeStreamObj("/Type /XObject /Subtype /Form", []byte("BT (One) Tj ET")), 6: makeStreamObj("/Type /XObject /Subtype /Form", []byte("BT (Other) Tj ET")),
	}, map[string]string{"Root": "1 0 R"})
	doc, err := pdfparser.ParseBytes(b)
	if err != nil {
		t.Fatal(err)
	}
	if text, err := doc.Text(); err != nil || text != "One" {
		t.Fatalf("resource %q, %v", text, err)
	}
}

func TestSharedInlineFont(t *testing.T) {
	b := buildMinimalTestPDF(map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>", 2: "<< /Type /Pages /Kids [3 0 R 3 0 R] /Count 2 >>",
		3: "<< /Type /Page /Resources 4 0 R >>", 4: "<< /Font << /F1 << /Type /Font /Subtype /Type1 /Widths [10] >> >> >>",
	}, map[string]string{"Root": "1 0 R"})
	doc, err := pdfparser.ParseBytes(b, pdfparser.WithMaxCMapEntries(1))
	if err != nil {
		t.Fatal(err)
	}
	pages, err := doc.Pages()
	if err != nil || len(pages) != 2 || pages[0].Font("F1") == nil || pages[0].Font("F1") != pages[1].Font("F1") {
		t.Fatalf("shared font: %v", err)
	}
}

func TestSharedPageResources(t *testing.T) {
	for _, kind := range []string{"kerned", "forms"} {
		t.Run(kind, func(t *testing.T) {
			objects := map[int]string{1: "<< /Type /Catalog /Pages 2 0 R >>", 4: "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>"}
			var refs, draw, resources strings.Builder
			for i := 0; i < 30; i++ {
				objects[5+i] = makeStreamObj("/Type /XObject /Subtype /Form", []byte("BT (Sample) Tj ET"))
				fmt.Fprintf(&resources, " /X%d %d 0 R", i, 5+i)
				fmt.Fprintf(&draw, " /X%d Do", i)
			}
			objects[3] = "<< /Font << /F1 4 0 R >> /XObject <<" + resources.String() + " >> >>"
			data := draw.String()
			if kind == "kerned" {
				data = "BT /F1 10 Tf " + strings.Repeat("[(Sample) -120 (words) -120 (with) -120 (kerning)] TJ T* ", 45) + "ET"
			}
			objects[35] = makeStreamObj("", []byte(data))
			for i := 36; i < 536; i++ {
				fmt.Fprintf(&refs, " %d 0 R", i)
				objects[i] = "<< /Type /Page /Resources 3 0 R /Contents 35 0 R >>"
			}
			objects[2] = "<< /Type /Pages /Count 500 /Kids [" + refs.String() + "] >>"
			doc, err := pdfparser.ParseBytes(buildMinimalTestPDF(objects, map[string]string{"Root": "1 0 R"}))
			if err != nil {
				t.Fatal(err)
			}
			for i := 0; i < 50; i++ {
				pages, err := doc.Pages()
				if err != nil || len(pages) != 500 || pages[499].PageNumber() != 499 {
					t.Fatal(err)
				}
			}
			text, err := doc.Text()
			if err != nil || strings.Count(text, "Sample") < 15000 {
				t.Fatalf("text %d %v", len(text), err)
			}
		})
	}
}

// Set PDF_TEST_CHROMIUM to a Chromium executable to generate the print locally.
func TestBrowserPrint(t *testing.T) {
	chrome := os.Getenv("PDF_TEST_CHROMIUM")
	if chrome == "" {
		t.Skip("requires PDF_TEST_CHROMIUM")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "print.html")
	out := filepath.Join(dir, "print.pdf")
	html := "<style>article{break-after:page}div{font:12px/18px sans-serif}</style>" + strings.Repeat("<article>"+strings.Repeat("<div>Sample browser print with words and punctuation.</div>", 45)+"</article>", 500)
	if err := os.WriteFile(src, []byte(html), 0600); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command(chrome, "--headless", "--disable-background-networking", "--no-pdf-header-footer", "--user-data-dir="+dir, "--print-to-pdf="+out, "file://"+src).Run(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := pdfparser.ParseBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	pages, err := doc.Pages()
	if err != nil || len(pages) != 500 {
		t.Fatal(len(pages), err)
	}
	text, err := doc.Text()
	if err != nil || text == "" {
		t.Fatal(err)
	}
}

func TestMarkedPosition(t *testing.T) {
	b := buildMinimalTestPDF(map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>", 2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Contents 4 0 R >>", 4: makeStreamObj("", []byte("BT /Span << /ActualText (Visible) >> BDC (glyphs) Tj EMC ET")),
	}, map[string]string{"Root": "1 0 R"})
	doc, err := pdfparser.ParseBytes(append(b, make([]byte, 70000)...))
	if err != nil {
		t.Fatal(err)
	}
	pages, err := doc.Pages()
	if err != nil {
		t.Fatal(err)
	}
	entries, err := pages[0].DataTm()
	if err != nil || len(entries) != 1 || entries[0].Text != "Visible" {
		t.Fatalf("entries %v, %v", entries, err)
	}
}

func TestDocumentTextOptions(t *testing.T) {
	pdf := buildMinimalTestPDF(map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R 3 0 R] /Count 2 >>",
		3: "<< /Type /Page /Parent 2 0 R /Resources << /XObject 6 0 R >> /Contents 4 0 R >>",
		4: makeStreamObj("", []byte("/X Do /Y Do")),
		5: makeStreamObj("/Type /XObject /Subtype /Form", []byte("BT (A) Tj ET")),
		6: "<< /X 5 0 R /Y 5 0 R >>",
	}, map[string]string{"Root": "1 0 R", "Encrypt": "null"})
	if _, err := pdfparser.ParseBytes(pdf, pdfparser.WithMaxValues(1)); !errors.Is(err, pdfparser.ErrLimitExceeded) {
		t.Fatal(err)
	}
	for _, opt := range []pdfparser.Option{pdfparser.WithMaxTotalTokens(8), pdfparser.WithMaxPageTokens(7)} {
		doc, err := pdfparser.ParseBytes(pdf, opt)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := doc.Text(); !errors.Is(err, pdfparser.ErrLimitExceeded) {
			t.Fatal(err)
		}
	}
	doc, err := pdfparser.ParseBytes(pdf, pdfparser.WithMaxTotalTokens(16))
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if s, err := doc.Text(); err != nil || s != "A\n\nA" {
			t.Fatal(s, err)
		}
	}
}

func TestPageWorkOptions(t *testing.T) {
	build := func(data string) []byte {
		return buildMinimalTestPDF(map[int]string{
			1: "<< /Type /Catalog /Pages 2 0 R >>", 2: "<< /Type /Pages /Kids [3 0 R 3 0 R] /Count 2 >>",
			3: "<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 6 0 R /F2 7 0 R >> /XObject << /X 8 0 R >> >> /Contents 4 0 R >>",
			4: "[5 0 R]", 5: makeStreamObj("", []byte(data)), 6: "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>", 7: "<< /Type /Font /Subtype /Type1 /BaseFont /Courier >>", 8: makeStreamObj("/Type /XObject /Subtype /Form", []byte("BT (A) Tj ET")),
		}, map[string]string{"Root": "1 0 R"})
	}
	for _, tc := range []struct {
		data string
		opt  pdfparser.Option
		kind pdfparser.LimitKind
	}{
		{"BT ET", pdfparser.WithMaxContentReferences(1), pdfparser.LimitContentReferences},
		{"BT ET", pdfparser.WithMaxScanBytes(6), pdfparser.LimitScanBytes},
		{"BI /W 1 /H 1 ID x EI", pdfparser.WithMaxInlineBytes(15), pdfparser.LimitInlineBytes},
		{"/X Do", pdfparser.WithMaxForms(1), pdfparser.LimitForms},
		{"BT /F1 10 Tf (\\001) Tj ET", pdfparser.WithMaxPageTokens(7), pdfparser.LimitPageTokens},
	} {
		d, e := pdfparser.ParseBytes(build(tc.data), tc.opt)
		if e == nil {
			_, e = d.Text()
		}
		var limit *pdfparser.LimitError
		if !errors.As(e, &limit) || limit.Kind != tc.kind {
			t.Errorf("%s: %v", tc.kind, e)
		}
	}
	for _, data := range []string{"BI /W 1 /H 1 ID 012345678901234567890 EI BT (AB) Tj ET", "/ReversedChars BMC /ReversedChars BMC BT (BA) Tj ET EMC EMC"} {
		d, e := pdfparser.ParseBytes(build(data), pdfparser.WithMaxInlineBytes(30))
		if e != nil {
			t.Fatal(e)
		}
		if got, e := d.Text(); e != nil || got != "AB\n\nAB" {
			t.Fatal(got, e)
		}
	}
}

func TestTextDecodingOptions(t *testing.T) {
	for _, tc := range []struct{ ops, want string }{
		{"BI /W 1 /H 1 ID\n\xff EI BT (AB) Tj ET", "xy"},
		{"BT /F1 12 Tf (AFB) Tj ET", "x\u00a0y"},
		{"BT /F1 12 Tf 1 0 0 1 1 800 Tm (a) Tj 1 -770 Td (b) Tj 1 0 0 1 501 30 Tm (c) Tj ET", "a\nb\nc"},
		{"BT /F1 12 Tf (CDE) Tj ET", "αφffi"},
		{"BT /F1 12 Tf [(A) Tc (B) - (A)] TJ ET", "xyx"},
		{"BT /F1 12 Tf /Span << /ActualText (AB) >> BDC (A) Tj EMC ET", "AB"},
		{"BT /F1 12 Tf (AB) Tj ET", "xy"},
		{"BT /F1 12 Tf (A B) Tj ET", "x\u00a0y"},
		{"BT /F1 12 Tf (A) Tj q /F2 12 Tf (A) Tj Q (A) Tj ET", "xAx"},
		{"/ReversedChars BMC BT (abc) Tj ET /ReversedChars BMC BT (def) Tj ET EMC EMC", "cbafed"},
		{"/ReversedChars BMC BT (abc) Tj ET", "cba"},
		{"/ReversedChars BMC BT (abc) Tj ET /X Do EMC", "cba fed"},
	} {
		data := buildMinimalTestPDF(map[int]string{
			1: "<< /Type /Catalog /Pages 2 0 R >>", 2: "<< /Type /Pages /Kids [3 0 R 3 0 R] /Count 2 >>",
			3: "<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 5 0 R /F2 << /Type /Font /Subtype /Type1 >> >> /XObject << /X 8 0 R >> >> /Contents 4 0 R >>",
			4: makeStreamObj("", []byte(tc.ops)), 5: "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding 6 0 R >>",
			6: "<< /Type /Encoding /BaseEncoding /WinAnsiEncoding /Differences 7 0 R >>", 7: "[65 /x /y /alpha /phi /f_f_i /space]", 8: makeStreamObj("/Subtype /Form", []byte("BT (def) Tj ET")),
		}, map[string]string{"Root": "1 0 R"})
		d, e := pdfparser.ParseBytes(data)
		if e != nil {
			t.Fatal(e)
		}
		if s, e := d.Text(); e != nil || s != tc.want+"\n\n"+tc.want {
			t.Errorf("%s: %q %v", tc.ops, s, e)
		}
		d, e = pdfparser.ParseBytes(data, pdfparser.WithMaxTextDecodeBytes(4))
		if e != nil {
			t.Fatal(e)
		}
		_, e = d.Text()
		var limit *pdfparser.LimitError
		if !errors.As(e, &limit) || limit.Kind != pdfparser.LimitTextDecodeBytes {
			t.Errorf("%s: %v", tc.ops, e)
		}
	}
}

func TestDocumentResourceLimits(t *testing.T) {
	packet := makeStreamObj("/Type /Metadata /Subtype /XML", []byte("<root><field>one</field></root>"))
	pdf := buildMinimalTestPDF(map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 4 0 R /F2 << /Type /Font >> >> >> >>",
		4: "<< /Type /Font >>", 5: packet, 6: packet,
	}, map[string]string{"Root": "1 0 R"})
	if _, err := pdfparser.ParseBytes(pdf, pdfparser.WithMaxFonts(2), pdfparser.WithMaxTotalXMPNodes(4), pdfparser.WithMaxXMPNodes(2)); err != nil {
		t.Fatal(err)
	}
	for kind, opt := range map[pdfparser.LimitKind]pdfparser.Option{
		pdfparser.LimitFonts:         pdfparser.WithMaxFonts(1),
		pdfparser.LimitTotalXMPNodes: pdfparser.WithMaxTotalXMPNodes(3),
		pdfparser.LimitXMPNodes:      pdfparser.WithMaxXMPNodes(1),
	} {
		_, err := pdfparser.ParseBytes(pdf, opt)
		var limit *pdfparser.LimitError
		if !errors.As(err, &limit) || limit.Kind != kind {
			t.Fatalf("expected %v, got %v", kind, err)
		}
	}
}

func TestSharedStreamFilters(t *testing.T) {
	stream := makeStreamObj("/Filter 6 0 R /DecodeParms [7 0 R null]", []byte("41>"))
	pdf := buildMinimalTestPDF(map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Parent 2 0 R >>",
		4: stream, 5: stream, 6: "[/ASCIIHexDecode /DCTDecode]", 7: "<< /Predictor 1 >>",
	}, map[string]string{"Root": "1 0 R"})
	doc, err := pdfparser.ParseBytes(pdf)
	if err != nil {
		t.Fatal(err)
	}
	a := doc.ObjectByID("4_0").RemainingFilters()
	if len(a) != 1 || a[0] != "DCTDecode" {
		t.Fatal(a)
	}
	a[0] = "changed"
	if b := doc.ObjectByID("5_0").RemainingFilters(); len(b) != 1 || b[0] != "DCTDecode" {
		t.Fatal(b)
	}
}

func TestFontResourceTypes(t *testing.T) {
	for typ, want := range map[string]string{"": "AA", "/Type /Font": "ZZ"} {
		pdf := buildMinimalTestPDF(map[int]string{
			1: "<< /Type /Catalog /Pages 2 0 R >>",
			2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
			3: "<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 4 0 R /F2 4 0 R >> >> /Contents 5 0 R >>",
			4: "<< " + typ + " /Subtype /Type1 /BaseFont /Helvetica /ToUnicode 6 0 R >>",
			5: makeStreamObj("", []byte("BT /F1 12 Tf (A) Tj /F2 12 Tf (A) Tj ET")),
			6: makeStreamObj("", []byte("1 begincodespacerange\n<00> <FF>\nendcodespacerange\n1 beginbfchar\n<41> <005A>\nendbfchar")),
		}, map[string]string{"Root": "1 0 R"})
		doc, err := pdfparser.ParseBytes(pdf, pdfparser.WithMaxFonts(1))
		if err != nil {
			t.Fatal(err)
		}
		if got, err := doc.Text(); err != nil || got != want {
			t.Fatalf("%q got %q, want %q (%v)", typ, got, want, err)
		}
	}
}

func TestSharedCompressedContent(t *testing.T) {
	raw := []byte("BT (sample) Tj ET")
	page := "<< /Type /Page /Parent 2 0 R /Contents 5 0 R >>"
	pdf := buildMinimalTestPDF(map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>",
		3: page, 4: page, 5: makeStreamObj("/Filter /FlateDecode", compressZlib(raw)),
	}, map[string]string{"Root": "1 0 R"})
	doc, err := pdfparser.ParseBytes(pdf, pdfparser.WithMaxTotalDecodedBytes(int64(len(raw))))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := doc.Text(); err != nil || got != "sample\n\nsample" {
		t.Fatal(got, err)
	}
}

func TestHybridRevisions(t *testing.T) {
	for _, shared := range []bool{true, false} {
		base := buildMinimalTestPDF(map[int]string{
			1: "<< /Type /Catalog /Pages 2 0 R >>", 2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
			3: "<< /Type /Page /Parent 2 0 R /Contents 4 0 R >>",
		}, map[string]string{"Root": "1 0 R"})
		prev := bytes.Index(base, []byte("xref\n"))
		buf := bytes.NewBuffer(base)
		var offset, id int
		for rev := 0; rev < 3; rev++ {
			if !shared || rev == 0 {
				id = 5 + rev
				content := buf.Len()
				fmt.Fprintf(buf, "4 0 obj\n%s\nendobj\n    ", makeStreamObj("", []byte(fmt.Sprintf("BT (%d) Tj ET", rev))))
				offset = buf.Len()
				fmt.Fprintf(buf, "%d 0 obj\n<< /Type /XRef /Size %d /W [1 4 2] /Index [4 1] /Filter /ASCIIHexDecode /Length 15 >>\nstream\n01%08x0000>\nendstream\nendobj\n", id, id+1, content)
			}
			target := offset
			if shared {
				target -= rev + 1
			}
			next := buf.Len()
			fmt.Fprintf(buf, "xref\n%d 1\n%010d 00000 n \ntrailer\n<< /Root 1 0 R /Size %d /XRefStm %d /Prev %d >>\nstartxref\n%d\n%%%%EOF\n", id, offset, id+1, target, prev, next)
			prev = next
		}
		want, n := "2", 3
		if shared {
			want, n = "0", 1
		}
		doc, err := pdfparser.ParseBytes(buf.Bytes(), pdfparser.WithMaxTotalDecodedBytes(int64(7*n+len("BT (0) Tj ET"))))
		if err != nil {
			t.Fatal(err)
		}
		if got, err := doc.Text(); err != nil || got != want {
			t.Fatalf("shared %t got %q want %q (%v)", shared, got, want, err)
		}
	}
}

func TestFlateSyncFlush(t *testing.T) {
	data := []byte{120, 156, 114, 10, 81, 208, 8, 78, 204, 45, 200, 73, 213, 84, 8, 201, 82, 112, 13, 1, 0, 0, 0, 255, 255}
	got, err := pdfparser.DecodeFilter("FlateDecode", data, 256)
	if err != nil || string(got) != "BT (Sample) Tj ET" {
		t.Fatal(string(got), err)
	}
}

func TestShortSubsection(t *testing.T) {
	data := buildMinimalTestPDF(map[int]string{1: "<< /Type /Catalog /Pages 2 0 R >>", 2: "<< /Type /Pages /Kids [] /Count 0 >>"}, map[string]string{"Root": "1 0 R", "Prev": "0"})
	data = bytes.Replace(data, []byte("65535 f \n"), []byte("65535 f \n1 2\n"), 1)
	if _, err := pdfparser.ParseBytes(data); err != nil {
		t.Fatal(err)
	}
}
