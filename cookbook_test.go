package pdfparser_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/bowerbird-si/laravel-go-pdf-parser"
)

func TestCookbookRecipes(t *testing.T) {
	pdfsDir := filepath.Join("testdata", "conformance", "pdfs")

	t.Run("recipe-1-index-first-n-pages", func(t *testing.T) {
		rawPDF, err := os.ReadFile(filepath.Join(pdfsDir, "multipage.pdf"))
		if err != nil {
			t.Fatal(err)
		}
		parser, err := pdfparser.New(
			pdfparser.WithRetainImageContent(false),
			pdfparser.WithDecodeMemoryLimit(8*1024*1024),
			pdfparser.WithMaxTotalDecodedBytes(32*1024*1024),
		)
		if err != nil {
			t.Fatal(err)
		}
		doc, err := parser.ParseBytes(rawPDF)
		if err != nil {
			t.Fatal(err)
		}
		preview, err := doc.Text(2)
		if err != nil {
			t.Fatal(err)
		}
		if preview != "Page One Text" {
			t.Fatalf("got %q", preview)
		}
	})

	t.Run("recipe-2-extract-row-by-y", func(t *testing.T) {
		rawPDF, err := os.ReadFile(filepath.Join(pdfsDir, "text_layout_positioning.pdf"))
		if err != nil {
			t.Fatal(err)
		}
		doc, err := pdfparser.ParseBytes(rawPDF, pdfparser.WithDataTmFontInfo(true))
		if err != nil {
			t.Fatal(err)
		}
		pages, err := doc.Pages()
		if err != nil || len(pages) == 0 {
			t.Fatalf("pages: %v", err)
		}
		rowY := 720.0
		matches, err := pages[0].TextXY(nil, &rowY, 0, 2.0)
		if err != nil {
			t.Fatal(err)
		}
		cells := make([]string, 0, len(matches))
		for _, m := range matches {
			cells = append(cells, m.Text)
		}
		want := []string{"Alpha", "Beta"}
		if !reflect.DeepEqual(cells, want) {
			t.Fatalf("got %v, want %v", cells, want)
		}
	})

	t.Run("recipe-3-combined-info-and-xmp", func(t *testing.T) {
		rawPDF, err := os.ReadFile(filepath.Join(pdfsDir, "metadata_info_and_xmp.pdf"))
		if err != nil {
			t.Fatal(err)
		}
		doc, err := pdfparser.ParseBytes(rawPDF)
		if err != nil {
			t.Fatal(err)
		}
		details := doc.Details()
		title, _ := details["Title"].(string)
		xmpTitle, _ := details["dc:title"].(string)
		subjects, _ := details["dc:subject"].([]any)
		pageCount, _ := details["Pages"].(int)
		if title == "" || xmpTitle != "XMP Title Value" || len(subjects) != 3 || pageCount != 1 {
			t.Fatalf("unexpected details: %#v", details)
		}
	})

	t.Run("recipe-4-classify-errors", func(t *testing.T) {
		parser, err := pdfparser.New(
			pdfparser.WithMaxInputBytes(10*1024*1024),
			pdfparser.WithDecodeMemoryLimit(100),
			pdfparser.WithMaxTotalDecodedBytes(16*1024*1024),
			pdfparser.WithIgnoreFilterDecodingErrors(false),
		)
		if err != nil {
			t.Fatal(err)
		}
		classify := func(untrustedBytes []byte) string {
			_, err := parser.ParseBytes(untrustedBytes)
			if err == nil {
				return "ok"
			}
			var limitErr *pdfparser.LimitError
			switch {
			case errors.Is(err, pdfparser.ErrEmptyPDF), errors.Is(err, pdfparser.ErrMissingPDFHeader):
				return "invalid"
			case errors.Is(err, pdfparser.ErrEncryptedPDF):
				return "encrypted"
			case errors.As(err, &limitErr):
				return fmt.Sprintf("limit:%s", limitErr.Kind)
			default:
				return "other"
			}
		}

		encPDF, _ := os.ReadFile(filepath.Join(pdfsDir, "encrypted_flag.pdf"))
		bombPDF, _ := os.ReadFile(filepath.Join(pdfsDir, "decompress_limit_test.pdf"))
		if got := classify([]byte("not a pdf")); got != "invalid" {
			t.Fatalf("got %q", got)
		}
		if got := classify(encPDF); got != "encrypted" {
			t.Fatalf("got %q", got)
		}
		if got := classify(bombPDF); got != "limit:decode_memory_limit" {
			t.Fatalf("got %q", got)
		}
	})
}
