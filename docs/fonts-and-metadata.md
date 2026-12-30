# Fonts, encodings, and metadata

Decode PDF fonts using ToUnicode CMaps, predefined single-byte encodings, and `/Differences` dictionaries, and read merged `/Info` and XMP XML document metadata.

## Font decoding precedence

When `font.DecodeContent(raw)` decodes an unescaped byte string:

1. **UTF-16BE BOM:** Bytes starting with `0xFE 0xFF` decode directly as UTF-16BE to UTF-8.
2. **`/ToUnicode` CMap:** Parses `begincodespacerange`, `beginbfchar`, and `beginbfrange` (both sequential offset ranges and destination arrays, including multi-code-unit ligatures and surrogate pairs). Both `bfrange` spans and total CMap entries per document are bounded by configuration limits.
3. **`/Encoding` dictionary or name:** Applies `/BaseEncoding` plus `/Differences` glyph-name overrides, or transcodes named encodings (`WinAnsiEncoding`, `MacRomanEncoding`, `StandardEncoding`, `ISOLatin1Encoding`, `ISOLatin9Encoding`, `PDFDocEncoding`).
4. **Fallback:** Valid UTF-8 is returned as-is; otherwise bytes transcode from Windows-1252.

During page text extraction, if the active font decodes a `Tj`/`TJ` command to NUL or ASCII control characters (`0x00..0x08`, `0x0E..0x1F`, `0x7F`), the extractor retries the page's other fonts and keeps the first clean decode.

## Standalone encodings and glyph widths

- `pdfparser.NewEncoding(doc, header)` resolves `/BaseEncoding` and `/Differences` glyph names via ISO 32000-1 Annex D tables and `uniXXXX`/`uXXXX` rules. Unknown `/BaseEncoding` names return `ErrEncodingNotFound`.
- `pdfparser.ConvertPDFDocToUTF8(raw)` converts ISO 32000-1 Annex D `PDFDocEncoding` bytes to UTF-8.
- `font.CalculateTextWidth(text)` sums `/Widths` entries between `/FirstChar` and `/LastChar`, returning a `*float64` total (or `nil` when no character had a width) and the slice of missing characters.
- Static helpers `DecodeOctal`, `DecodeHexadecimal`, `DecodeEntities`, `DecodeUnicode`, and `Uchr` expose the low-level PDF string decoders directly.

## Document metadata (`/Info` and XMP)

`doc.Details()` combines three sources:

1. **Trailer `/Info` dictionary:** Strings with UTF-16BE BOMs decode as UTF-16BE; non-UTF-8 strings convert from `PDFDocEncoding` after stripping `\` + CR continuations; `D:` PDF dates format as ISO 8601 (`YYYY-MM-DDTHH:MM:SS±HH:MM`).
2. **`Pages` count:** Total pages resolved by `doc.Pages()` (or `0` when no page tree exists).
3. **XMP XML streams (`/Type /Metadata`):** Lowercased `prefix:local` keys such as `dc:title`, `dc:creator`, `dc:subject`, `pdf:producer`, and nested structures like `xmptpg:maxpagesize`. Packets whose `dc:format` is present and not `"application/pdf"` are ignored. Malformed XML is ignored without failing document parsing.

The parser reports a limit error when a CMap or XMP packet exceeds its configured limits.
