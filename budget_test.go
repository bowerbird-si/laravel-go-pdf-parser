package pdfparser

import (
	"errors"
	"strings"
	"testing"
)

func TestObjectStreamOrder(t *testing.T) {
	pos := 0
	h, err := ParseHeader("<< /N 2 /First 8 >>", nil, &pos)
	if err != nil {
		t.Fatal(err)
	}
	objs := make(map[string]*Object)
	var packets []string
	if err := expandObjectStream(h, []byte("5 0 6 0 << /A 1 >>"), DefaultConfig(), objs, map[int]int{5: 0, 6: 1}, &packets); err != nil {
		t.Fatal(err)
	}
	if len(objs) != 1 || objs["6_0"] == nil {
		t.Fatal("expected second entry only")
	}
}
func TestValueAllowance(t *testing.T) {
	b := workBudget{values: objectLimit - 1}
	parseValueIterative([]byte("1"), 0, nil, DefaultPDFWhitespaces, 32, true, &b)
	if b.err() != nil {
		t.Fatal(b.err())
	}
	parseValueIterative([]byte("2"), 0, nil, DefaultPDFWhitespaces, 32, true, &b)
	if !errors.Is(b.err(), ErrLimitExceeded) {
		t.Fatal(b.err())
	}
}
func TestMarkedContentLevels(t *testing.T) {
	if _, err := tokenize([]byte(strings.Repeat("/Tag BMC ", 257)), false, new(workBudget)); err != nil {
		t.Fatal(err)
	}
}
func TestReaderAllowance(t *testing.T) {
	b := byteBudget{limit: 5}
	if _, err := readBounded(strings.NewReader("abc"), 5, &b); err != nil {
		t.Fatal(err)
	}
	if _, err := readBounded(strings.NewReader("def"), 5, &b); !errors.Is(err, ErrLimitExceeded) {
		t.Fatal(err)
	}
}

func TestSegmentCoordinates(t *testing.T) {
	for _, all := range []bool{false, true} {
		_, err := tokenize([]byte("1 2 m 3 4 l"), all, &workBudget{limit: 2})
		if errors.Is(err, ErrLimitExceeded) != all {
			t.Fatal(all, err)
		}
	}
}
func TestContentOperands(t *testing.T) {
	if _, err := tokenize([]byte("/Tag << /A [1 2 3] >> BDC EMC"), false, &workBudget{limit: 5}); !errors.Is(err, ErrLimitExceeded) {
		t.Fatal(err)
	}
	for _, tail := range []string{"< BT", "[< BT"} {
		cmds, err := tokenize([]byte("BT ET "+tail), true, new(workBudget))
		if err != nil || len(cmds) != 2 {
			t.Fatal(cmds, err)
		}
	}
	b := &workBudget{scanned: (256 << 20) - 2}
	if _, err := tokenize([]byte("BT"), true, b); err != nil {
		t.Fatal(err)
	}
	if _, err := tokenize([]byte("ET"), true, b); !errors.Is(err, ErrLimitExceeded) {
		t.Fatal(err)
	}
}
func TestInlineImageReads(t *testing.T) {
	const img = "BI /W 1 /H 1 ID x EI "
	data := []byte(strings.Repeat(img, 10000) + "BT ET")
	b := new(workBudget)
	if cmds, err := tokenize(data, true, b); err != nil || len(cmds) != 2 || b.text != len(" /W 1 /H 1 ID ")*10000 {
		t.Fatal(len(cmds), err, b.text)
	}
	b.text = (32 << 20) - 1
	if _, err := tokenize([]byte(img), true, b); !errors.Is(err, ErrLimitExceeded) {
		t.Fatal(err)
	}
}
func TestOrderedRanges(t *testing.T) {
	tbl, err := parseToUnicodeCMap([]byte("3 beginbfrange\n<01> <05> <0041>\n<03> <04> <0058>\n<03> <03> <005a>\nendbfrange"), 65536, 100)
	if err != nil {
		t.Fatal(err)
	}
	f := Font{ranges: tbl.ranges}
	for code, want := range []string{"", "A", "B", "Z", "Y", "E", ""} {
		if got, ok := f.lookup(uint32(code)); got != want || ok != (want != "") {
			t.Fatal(code, got)
		}
	}
}
func TestObjectStreamIndex(t *testing.T) {
	pos := 0
	h, err := ParseHeader("<< /N 2 /First 9 >>", nil, &pos)
	if err != nil {
		t.Fatal(err)
	}
	objs := map[string]*Object{}
	var packets []string
	if err := expandObjectStream(h, []byte("5 0 5 11 << /A 1 >> << /A 2 >>"), DefaultConfig(), objs, map[int]int{5: 1}, &packets); err != nil {
		t.Fatal(err)
	}
	if o := objs["5_0"]; o == nil || o.header.GetRaw("A").String() != "2" {
		t.Fatal(o)
	}
}
func TestFontResults(t *testing.T) {
	f := new(Font)
	f.SetTable(map[uint32]string{65: strings.Repeat("X", 16<<20+1)})
	if s, err := f.DecodeContent([]byte("A")); s != "" || !errors.Is(err, ErrLimitExceeded) {
		t.Fatal(len(s), err)
	}
	if s, err := f.DecodeText([]TextCommand{{Type: "(", Content: "A"}}, 4); s != "" || !errors.Is(err, ErrLimitExceeded) {
		t.Fatal(len(s), err)
	}
}
func TestIntegerValues(t *testing.T) {
	b := new(workBudget)
	el, _, ok := parseValueIterative([]byte("[7 7 8]"), 0, nil, DefaultPDFWhitespaces, 32, true, b)
	if !ok || el.arr[0] != el.arr[1] || el.arr[0] == el.arr[2] {
		t.Fatal(el)
	}
}

func TestSharedFormNames(t *testing.T) {
	doc, err := NewDocument()
	if err != nil {
		t.Fatal(err)
	}
	objs := map[string]*Object{}
	for id, data := range map[string]string{"1_0": "<< /Type /Page /Resources << /XObject 2 0 R >> >>", "2_0": "<< /X 3 0 R /Y 3 0 R >>", "3_0": "<< /Type /XObject /Subtype /Form >>"} {
		h, e := ParseHeader(data, doc, nil)
		if e != nil {
			t.Fatal(e)
		}
		objs[id] = NewObject(doc, h, nil)
	}
	doc.SetObjects(objs)
	doc.Init()
	if len(doc.forms[objs["1_0"].header]) != 1 || len(doc.xSets[objs["2_0"].header]) != 2 {
		t.Fatal("form names")
	}
}

func TestRangeWidths(t *testing.T) {
	h, err := ParseHeader("<< /FirstChar 1 /LastChar 4 /Widths [10 20 30 40] >>", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	f := newFontFromObject(NewObject(nil, h, nil))
	f.Init()
	f.table = map[uint32]string{}
	f.ranges = []codeRange{{1, 3, 65, ""}, {4, 4, 66, ""}}
	width, missing := f.CalculateTextWidth("ABC?")
	if width == nil || *width != 80 || strings.Join(missing, "") != "?" {
		t.Fatal(width, missing)
	}
}

func TestIndirectValueBoundary(t *testing.T) {
	data := []byte(" 5 0 obj    8")
	index := &indirectIndex{offsets: map[string]int{"5_0": 1}, ends: map[int]int{1: len(data) - 1}, values: map[string]*Element{}}
	h, e := ParseHeader("<< /Length 5 0 R >>", nil, nil)
	if e != nil {
		t.Fatal(e)
	}
	if n := resolveIndirectInt(data, h.GetRaw("Length"), DefaultConfig(), index, map[string]struct{}{}, 0); n != -1 {
		t.Fatal(n)
	}
}
func TestDateAccess(t *testing.T) {
	el, ok := ParseElementDate("(D:20260102123000+02'30')", nil, nil)
	if !ok {
		t.Fatal("date")
	}
	for range 2 {
		d, ok := el.Date()
		if !ok || d.Format("2006-01-02T15:04:05-07:00") != el.String() {
			t.Fatal(el)
		}
	}
}
func TestSectionAllowance(t *testing.T) {
	cfg := DefaultConfig()
	cfg.counter = &workBudget{scanned: (256 << 20) - 1}
	_, _, err := parseClassicXRefSection([]byte("xref\n0 1\n0000000000 65535 f \ntrailer\n<< /Size 1 >>"), 0, cfg, map[string]xrefEntry{}, new(int))
	var limit *LimitError
	if !errors.As(err, &limit) || limit.Kind != LimitXRefScanBytes {
		t.Fatal(err)
	}
}

func TestBaseEncodingTables(t *testing.T) {
	makeEncoding := func(raw string) *Encoding {
		t.Helper()
		h, err := ParseHeader(raw, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		e := NewEncoding(nil, h)
		if err = e.Init(); err != nil {
			t.Fatal(err)
		}
		return e
	}
	a := makeEncoding("<< /BaseEncoding /WinAnsiEncoding >>")
	b := makeEncoding("<< /BaseEncoding /WinAnsiEncoding /Differences [] >>")
	c := makeEncoding("<< /BaseEncoding /WinAnsiEncoding /Differences [65 /B] >>")
	if a.table() != b.table() || a.table() == c.table() {
		t.Fatal("unexpected encoding table sharing")
	}
	if a.DecodeBytes([]byte("A")) != "A" || c.DecodeBytes([]byte("A")) != "B" {
		t.Fatal("unexpected translation")
	}
}

func TestStreamInputAccounting(t *testing.T) {
	b := byteBudget{inputLimit: 12}
	if err := b.reserveInput(7); err != nil {
		t.Fatal(err)
	}
	if err := b.reserveInput(5); err != nil {
		t.Fatal(err)
	}
	if err := b.reserveInput(1); !errors.Is(err, ErrLimitExceeded) {
		t.Fatal(err)
	}
}
