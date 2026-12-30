# Getting started

Install `laravel-go-pdf-parser` in Go 1.27 or newer and extract plain text and metadata from PDF bytes, readers, files, or Laravel for Go uploads.

## Prerequisites

- Go 1.27 or newer
- Optional: Laravel for Go (`go.laravel.com` v0.7.0) if you use the `laravelpdfparser` adapter subpackage

## Install

```shellscript
go get github.com/bowerbird-si/laravel-go-pdf-parser@v0.1.0
```

The root `pdfparser` package imports only the Go standard library. Import `github.com/bowerbird-si/laravel-go-pdf-parser/laravelpdfparser` only when integrating with Laravel for Go.

## Extract text and metadata

```go
package main

import (
	"fmt"
	"os"

	"github.com/bowerbird-si/laravel-go-pdf-parser"
)

func main() {
	raw, err := os.ReadFile("sample.pdf")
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
}
```

`Parser` holds immutable configuration and is safe for concurrent calls across goroutines. Every parsed `Document` is read-only and safe to inspect concurrently.

## Laravel for Go setup

Register `laravelpdfparser.New` in your application's `Packages` list to share parser limits across HTTP handlers and parse multipart uploads safely:

```go
app, err := laravel.New(laravel.Options{
	Packages: []laravel.Package{
		laravelpdfparser.New(func(cfg *laravelpdfparser.Config) {
			cfg.Parser.DecodeMemoryLimit = 32 * 1024 * 1024
			cfg.Parser.RetainImageContent = false
		}),
	},
})
```

## Next

- Read [Text extraction and layout](extraction-and-layout.md) for per-page extraction, `DataTm`, and `TextXY`.
- Read [Fonts, encodings, and metadata](fonts-and-metadata.md) for `ToUnicode` CMaps, `/Info`, and XMP.
- Read [PDF parsing security](security.md) before accepting untrusted PDF uploads.
