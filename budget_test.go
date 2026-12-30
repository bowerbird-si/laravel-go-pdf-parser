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
