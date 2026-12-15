package pdfparser

import (
	"bytes"
	"compress/flate"
	"compress/zlib"
	"errors"
	"testing"
)

func TestFiltersBasic(t *testing.T) {
	// FlateDecode valid + raw deflate fallback + bomb protection.
	var zbuf bytes.Buffer
	zw := zlib.NewWriter(&zbuf)
	if _, err := zw.Write([]byte("hello flate")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	got, err := DecodeFilter("FlateDecode", zbuf.Bytes(), 1024)
	if err != nil || string(got) != "hello flate" {
		t.Fatalf("FlateDecode: got %q, err %v", got, err)
	}

	// Raw deflate fallback
	var fbuf bytes.Buffer
	fw, err := flate.NewWriter(&fbuf, flate.DefaultCompression)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write([]byte("raw deflate ok")); err != nil {
		t.Fatal(err)
	}
	if err := fw.Close(); err != nil {
		t.Fatal(err)
	}
	got, err = DecodeFilter("FlateDecode", fbuf.Bytes(), 1024)
	if err != nil || string(got) != "raw deflate ok" {
		t.Fatalf("raw FlateDecode fallback: got %q, err %v", got, err)
	}

	// Decompression bomb cap
	var bomb bytes.Buffer
	bw := zlib.NewWriter(&bomb)
	if _, err := bw.Write(bytes.Repeat([]byte("A"), 100_000)); err != nil {
		t.Fatal(err)
	}
	if err := bw.Close(); err != nil {
		t.Fatal(err)
	}
	_, err = DecodeFilter("FlateDecode", bomb.Bytes(), 1024)
	if !errors.Is(err, ErrLimitExceeded) {
		t.Fatalf("expected ErrLimitExceeded for bomb, got %v", err)
	}

	// ASCIIHex odd digit with EOD (ISO 32000-1 §7.4.2 -> 0x41 0x40)
	got, err = DecodeFilter("ASCIIHexDecode", []byte("414>"), 1024)
	if err != nil || !bytes.Equal(got, []byte{0x41, 0x40}) {
		t.Fatalf("ASCIIHex odd EOD: got %x, err %v", got, err)
	}

	// ASCII85 'z' shortcut (ISO 32000-1 §7.4.3 -> 4 zero bytes)
	got, err = DecodeFilter("ASCII85Decode", []byte("z~>"), 1024)
	if err != nil || !bytes.Equal(got, []byte{0, 0, 0, 0}) {
		t.Fatalf("ASCII85 z shortcut: got %x, err %v", got, err)
	}

	// PNG predictors: None, Sub, Up, Average, Paeth + unknown filter error
	// Row 1: [10, 20, 30, 40] encoded with Sub (1): [10, 10, 10, 10]
	// Row 2: [12, 24, 36, 48] encoded with Up (2):  [2, 4, 6, 8]
	// Row 3: [15, 28, 41, 54] encoded with Average (3):
	//   j=0: avg(0, 12)=6, raw=9
	//   j=1: avg(15, 24)=19, raw=9
	//   j=2: avg(28, 36)=32, raw=9
	//   j=3: avg(41, 48)=44, raw=10
	// Row 4: [16, 30, 44, 58] encoded with Paeth (4):
	//   j=0: paeth(0, 15, 0)=15, raw=1
	//   j=1: paeth(16, 28, 15)=28 (p=29, pa=13, pb=1, pc=14), raw=2
	//   j=2: paeth(30, 41, 28)=41 (p=43, pa=13, pb=2, pc=15), raw=3
	//   j=3: paeth(44, 54, 41)=54 (p=57, pa=13, pb=3, pc=16), raw=4
	encoded := []byte{
		1, 10, 10, 10, 10,
		2, 2, 4, 6, 8,
		3, 9, 9, 9, 10,
		4, 1, 2, 3, 4,
	}
	want := []byte{
		10, 20, 30, 40,
		12, 24, 36, 48,
		15, 28, 41, 54,
		16, 30, 44, 58,
	}
	got, err = decodePredictor(encoded, 12, 4, 1, 8, 1024, nil)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("PNG predictors: got %v, want %v, err %v", got, want, err)
	}

	if _, err := decodePredictor([]byte{9, 1, 2, 3, 4}, 12, 4, 1, 8, 1024, nil); !errors.Is(err, ErrFilterDecode) {
		t.Fatalf("expected ErrFilterDecode for unknown PNG filter byte, got %v", err)
	}
}
