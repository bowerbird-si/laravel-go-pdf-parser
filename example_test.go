package pdfparser_test

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/bowerbird-si/laravel-go-pdf-parser"
)

// The quick start: the README shows this example, and CI runs it.
func Example() {
	raw, err := os.ReadFile(filepath.Join("testdata", "conformance", "pdfs", "simple_hello.pdf"))
	if err != nil {
		panic(err)
	}

	parser, err := pdfparser.New(
		pdfparser.WithDecodeMemoryLimit(32 * 1024 * 1024),
	)
	if err != nil {
		panic(err)
	}

	doc, err := parser.ParseBytes(raw)
	if err != nil {
		panic(err)
	}

	text, err := doc.Text()
	if err != nil {
		panic(err)
	}
	details := doc.Details()

	fmt.Println(text)
	fmt.Println(details["Title"], details["Pages"])
	// Output:
	// Hello, PDF world!
	// Hello Document 1
}
