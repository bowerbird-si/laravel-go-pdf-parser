# Migrating from PHP

Map `smalot/pdfparser` v2.15.0 classes, methods, and config keys to idiomatic Go types and review every deliberate behavioural difference.

## Side-by-side example

PHP (`smalot/pdfparser` 2.15.0):

```php
<?php
$config = new \Smalot\PdfParser\Config();
$config->setRetainImageContent(false);
$config->setFontSpaceLimit(-80);

$parser = new \Smalot\PdfParser\Parser([], $config);
$pdf = $parser->parseFile('document.pdf');
$text = $pdf->getText();
$details = $pdf->getDetails();
```

Go (`laravel-go-pdf-parser`):

```go
parser, err := pdfparser.New(
	pdfparser.WithRetainImageContent(false),
	pdfparser.WithFontSpaceLimit(-80),
)
if err != nil {
	return err
}
doc, err := parser.ParseFile("document.pdf")
if err != nil {
	return err
}
text, err := doc.Text()
if err != nil {
	return err
}
details := doc.Details()
```

## API mapping

| PHP (`smalot/pdfparser` 2.15.0) | Go (`pdfparser`) |
| --- | --- |
| `new Parser($cfg, $config)` | `pdfparser.New(opts ...pdfparser.Option)` |
| `Parser::parseContent($bytes)` | `parser.ParseBytes(data)` |
| `Parser::parseFile($path)` | `parser.ParseFile(path)` |
| `Parser::getConfig()` | `parser.Config()` |
| `Config::setFontSpaceLimit($n)` | `pdfparser.WithFontSpaceLimit(n)` |
| `Config::setHorizontalOffset($s)` | `pdfparser.WithHorizontalOffset(s)` |
| `Config::setRetainImageContent($b)` | `pdfparser.WithRetainImageContent(b)` |
| `Config::setDecodeMemoryLimit($n)` | `pdfparser.WithDecodeMemoryLimit(n)` |
| `Config::setMaxNestingDepth($n)` | `pdfparser.WithMaxNestingDepth(n)` |
| `Config::setDataTmFontInfoHasToBeIncluded($b)` | `pdfparser.WithDataTmFontInfo(b)` |
| `Config::setIgnoreEncryption($b)` | `pdfparser.WithIgnoreEncryption(b)` |
| `['ignore_filter_decoding_errors' => $b]` | `pdfparser.WithIgnoreFilterDecodingErrors(b)` |
| `['ignore_missing_filter_decoders' => $b]` | `pdfparser.WithIgnoreMissingFilterDecoders(b)` |
| `Document::getText($pageLimit)` | `doc.Text(pageLimit...)` |
| `Document::getPages()` | `doc.Pages()` |
| `Document::getDetails()` | `doc.Details()` |
| `Document::extractXMPMetadata($xml)` | `doc.ExtractXMPMetadata(xml)` |
| `Document::getObjects()` / `getObjectById($id)` | `doc.Objects()` / `doc.ObjectByID(id)` |
| `Document::getObjectsByType($type, $sub)` | `doc.ObjectsByType(typ, sub...)` |
| `Document::getFonts()` / `getFirstFont()` | `doc.Fonts()` / `doc.FirstFont()` |
| `Document::getTrailer()` | `doc.Trailer()` |
| `Page::getText()` / `getTextArray()` | `page.Text()` / `page.TextArray()` |
| `Page::getDataTm()` / `getTextXY(...)` | `page.DataTm()` / `page.TextXY(x, y, xe, ye)` |
| `Page::getFonts()` / `getXObjects()` | `page.Fonts()` / `page.XObjects()` |
| `Page::getPageNumber()` / `isFpdf()` | `page.PageNumber()` / `page.IsFPDF()` |
| `FilterHelper::decodeFilter(...)` | `pdfparser.DecodeFilter(name, data, limit)` |
| `PDFDocEncoding::convertPDFDoc2UTF8(...)` | `pdfparser.ConvertPDFDocToUTF8(bytes)` |

## Deliberate differences from PHP

These seven abilities are marked `diverged` in [`parity.toml`](../parity.toml):

1. **Bounded default `DecodeMemoryLimit` (`config.decode_memory_limit`):**
   Parser configuration requires positive limits. The defaults allow 32 MiB per stream and 128 MiB of decoded data per document. PHP defaults to unlimited decoding.
2. **`ASCIIHexDecode` odd final hex digit before `>` (`filter.ascii_hex`):**
   Per ISO 32000-1 §7.4.2, an odd final hex digit before `>` is padded with a trailing `0` (`414>` decodes to `0x41 0x40`). PHP pads with a leading zero nibble (`0x41 0x04`).
3. **`ASCII85Decode` standalone `z` shortcut (`filter.ascii85`):**
   Per ISO 32000-1 §7.4.3, a standalone `z` at group position 0 decodes to four zero bytes (`\x00\x00\x00\x00`). PHP raises an invalid-code error on `z`.
4. **Single-pass literal string unescaping (`object.element.strings`):**
   Literal strings `(...)` are unescaped in a single pass per ISO 32000-1 §7.3.4.2 with no sentinel collisions, so `\\` followed by a space produces `\ `. PHP's sequential replacement drops the backslash before a space.
5. **PNG predictors in cross-reference streams (`xref.stream.png_predictor`)**
   The decoder uses reconstructed neighbouring bytes for Sub, Average and Paeth as specified in RFC 2083 section 6.
6. **Catalog selection (`document.get_pages`)**
   For incremental PDFs, the trailer’s `/Root` selects the catalog. A newer revision can replace or free an object. This can produce different pages from PHP when multiple catalogs remain in the file.
7. **Page text (`page.get_text`)**
   The parser preserves mapped ligatures and characters outside the basic multilingual plane where PHP can return control bytes or `??`. It ignores PDF comments and stray operators inside text arrays. Inferred spaces, tabs and line breaks can differ, especially when the selected fonts differ. Form text keeps its trailing space. Line moves reset horizontal positioning. The double-quote operator emits only the decoded string, while PHP can include the numeric operands. A text block keeps relative moves across `Tm` commands until the next `BT`. An indirect encoding dictionary with a base encoding and differences can map the space glyph to a no-break space.

## Stream recovery

A Flate stream ending at a sync flush can yield readable text without a final block. When the declared dimensions of a filtered image exceed the stream budget, check the remaining filters before using the encoded bytes.

## Migration traps

Call `Object.RemainingFilters()` before using stream bytes in another decoder. The result starts with the first filter the parser could not apply.

- **No exceptions:** Every fallible operation returns a typed Go `error` wrapping package sentinel errors (`ErrEmptyPDF`, `ErrMissingPDFHeader`, `ErrEncryptedPDF`, `ErrMissingCatalog`, `ErrLimitExceeded`, and others). Match them with `errors.Is` or `errors.As`.
- **Typed `TextMatrix`:** `page.DataTm()` returns `([]TextMatrix, error)` with `[6]float64` coordinates rather than mixed string/number PHP arrays.
- **No mutable global state:** Concurrent parsing across goroutines requires no locking; `Parser` and parsed `Document` values are safe to share.
