# laravel-go-pdf-parser

<!-- kit:badges -->
[![CI](https://img.shields.io/github/actions/workflow/status/bowerbird-si/laravel-go-pdf-parser/ci.yml?branch=main&style=flat&logo=githubactions&logoColor=white&label=CI)](https://github.com/bowerbird-si/laravel-go-pdf-parser/actions/workflows/ci.yml) [![status: alpha](https://img.shields.io/badge/status-alpha-orange?style=flat)](#status-and-licence) [![Go reference](https://img.shields.io/badge/pkg.go.dev-reference-blue?style=flat&logo=go)](https://pkg.go.dev/github.com/bowerbird-si/laravel-go-pdf-parser) [![docs](https://img.shields.io/badge/docs-guide-blue?style=flat&logo=readthedocs)](https://github.com/bowerbird-si/laravel-go-pdf-parser/blob/main/docs/index.md) [![PHP parity: full](https://img.shields.io/badge/parity-full%20%C2%B7%20144%20fixtures-brightgreen?style=flat&logo=php)](#php-parity) [![Go 1.27](https://img.shields.io/badge/Go-1.27-blue?style=flat&logo=go)](#compatibility) [![Licence: MIT](https://img.shields.io/badge/licence-MIT-blue?style=flat)](LICENSE) [![Discord](https://img.shields.io/badge/community-Discord-5865F2?style=flat&logo=discord)](https://bowerbird.si/community)
<!-- /kit:badges -->

Independent Go implementation of the behaviour of [`smalot/pdfparser`](https://github.com/smalot/pdfparser): PDF parsing, text extraction, font decoding and metadata reading for Laravel for Go.

The root `pdfparser` package imports only the Go standard library and extracts plain text, positioned text matrices, document structure, fonts, encodings, and `/Info` + XMP metadata under bounded default security limits. The `laravelpdfparser` subpackage integrates with Laravel for Go (`go.laravel.com` v0.7.0) for shared configuration and multipart upload parsing. Behaviour is verified against fixtures recorded by running the PHP package.

Run untrusted PDFs in a separate worker with a memory limit and a deadline. Parser limits count specific operations and bytes. They do not guarantee a maximum process size or runtime.

## Quick start

```sh
go get github.com/bowerbird-si/laravel-go-pdf-parser
```

```go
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
```

The same code is in [`example_test.go`](example_test.go); CI compiles and runs it.

## PHP parity

<!-- kit:parity -->
Follows [smalot/pdfparser](https://github.com/smalot/pdfparser) 2.15.0 (commit `5554d3d8e075`).

| Parity level | Abilities | Covered | Diverged | Planned | PHP fixtures | Last verified |
| --- | --- | --- | --- | --- | --- | --- |
| full | 71 | 65 | 6 | 0 | 144 | 2026-12-15 |

Every ability is listed in [`parity.toml`](https://github.com/bowerbird-si/laravel-go-pdf-parser/blob/main/parity.toml), with the tests that cover it or the reason it differs.
<!-- /kit:parity -->

## Differences from PHP

- For incremental PDFs, the trailer’s `/Root` selects the catalog. A newer revision can replace or free an object. This can produce different pages from PHP when multiple catalogs remain in the file.
- **Bounded default decode limits (`config.decode_memory_limit`):** Parser configuration requires positive limits. The defaults allow 32 MiB per stream and 128 MiB of decoded data per document. PHP defaults to unlimited decoding.
- **`ASCIIHexDecode` odd final hex digit (`filter.ascii_hex`):** Follows ISO 32000-1 §7.4.2 by padding an odd final hex digit before `>` with a trailing `0` (`414>` decodes to `0x41 0x40` instead of PHP's `0x41 0x04`).
- **`ASCII85Decode` `z` shortcut (`filter.ascii85`):** Follows ISO 32000-1 §7.4.3 by expanding a standalone `z` at group position 0 into four zero bytes (`\x00\x00\x00\x00`) instead of returning an error.
- **Single-pass literal string unescaping (`object.element.strings`):** Unescapes `(...)` literal strings in a single pass per ISO 32000-1 §7.3.4.2 with no sentinel collisions, preserving `\\` followed by a space as `\ ` where PHP drops the backslash.

- **PNG predictors (`xref.stream.png_predictor`)** use reconstructed neighbours for Sub, Average and Paeth. On synthetic cross-reference streams, PHP 2.15.0 returned empty text for Sub and reported a missing catalog for Average and Paeth.

## Provenance

This package is an independent implementation of the behaviour of
[smalot/pdfparser](https://github.com/smalot/pdfparser), which is licensed under LGPL-3.0. It was written from
public specifications and from the observed behaviour of the PHP package, and contains no code from it.
The parity fixtures are outputs recorded by running the PHP package.

**Nobody who writes code for this package reads, copies, translates or adapts the PHP package's source
files or its tests.** The specification (`design/SPEC.md`) was written by a separate session; the Go
implementation was written exclusively from `design/SPEC.md`, `design/threat-model.md`,
`design/decisions/`, public standards (ISO 32000-1, Adobe TN #5014 and #5411, RFC 1950/1951/2083,
ISO/IEC 8859-1/15, ISO 16684-1), and the recorded black-box parity fixtures.

## Installation and configuration

```sh
go get github.com/bowerbird-si/laravel-go-pdf-parser
```

Use `pdfparser.New(...)` with functional options (`WithDecodeMemoryLimit`, `WithMaxTotalDecodedBytes`, `WithRetainImageContent`, `WithFontSpaceLimit`, `WithDataTmFontInfo`, `WithIgnoreEncryption`, and others) directly in any Go program. For Laravel for Go applications, register `laravelpdfparser.New(...)` in `laravel.Options.Packages` and parse uploads with `laravelpdfparser.From(r).ParseUpload(upload)`. See the [guide](docs/index.md).

## Compatibility

<!-- kit:compatibility -->
| Module | Framework | Lowest supported | Latest tested | Go |
| --- | --- | --- | --- | --- |
| `github.com/bowerbird-si/laravel-go-pdf-parser` | `go.laravel.com` v0.7.0 | v0.7.0 | v0.7.0 | 1.27 |
<!-- /kit:compatibility -->

<!-- kit:counts -->
47 tests · 144 PHP fixtures · 5 fuzz targets (counted by `kit readme`)
<!-- /kit:counts -->

<!-- kit:related -->
## Related packages

- [`laravel-rust-pdf-parser`](https://github.com/bowerbird-si/laravel-rust-pdf-parser): the Rust version of this package.
<!-- /kit:related -->

## Contributing

Issues and pull requests are welcome, of any size: bug reports, failing test cases, docs fixes, new
features. Contributions written with AI coding agents are welcome too; please say what you checked. Run
`scripts/kit ci` before opening a pull request, and see [CONTRIBUTING.md](CONTRIBUTING.md). If you aren't
sure, open an issue first.

## Credits

Follows the behaviour of [smalot/pdfparser](https://github.com/smalot/pdfparser); see [Provenance](#provenance).

## Status and licence

Alpha 0.1.0. Maintenance status: active.

<!-- kit:licence -->
Licence: [MIT](LICENSE).
<!-- /kit:licence -->

Community package, not affiliated with Laravel.
