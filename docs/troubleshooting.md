# Troubleshooting

Diagnose common parsing failures, sentinel errors, encrypted PDFs, missing text, and resource limit rejections with direct fixes.

## `ErrEmptyPDF` or `ErrMissingPDFHeader`

- **Symptom:** `ParseBytes`, `ParseReader`, or `ParseFile` returns an error matching `pdfparser.ErrEmptyPDF` or `pdfparser.ErrMissingPDFHeader`.
- **Cause:** The input buffer is empty or does not contain a `%PDF-` header anywhere in the byte stream (for example, an HTML error page or truncated upload).
- **Fix:** Validate upload content before parsing and check `errors.Is(err, pdfparser.ErrEmptyPDF)` or `errors.Is(err, pdfparser.ErrMissingPDFHeader)` to return HTTP 400/422.

## `ErrEncryptedPDF`

- **Symptom:** Parsing fails with `pdfparser.ErrEncryptedPDF`.
- **Cause:** The trailer dictionary contains an `/Encrypt` entry. Cryptographic decryption is out of scope for this package.
- **Fix:** Decrypt the document externally before parsing, or if the file is unencrypted and carries a spurious `/Encrypt` reference, opt in with `pdfparser.WithIgnoreEncryption(true)`.

## `ErrLimitExceeded` (`*pdfparser.LimitError`)

- **Symptom:** Parsing or filter decoding fails with `errors.Is(err, pdfparser.ErrLimitExceeded)`.
- **Cause:** A stream or document exceeded a configured security bound such as `decode_memory_limit` (64 MiB default), `max_total_decoded_bytes` (256 MiB default), `max_input_bytes`, `max_xref_entries`, or `max_objects`.
- **Fix:** Inspect `var le *pdfparser.LimitError; errors.As(err, &le)` to see `le.Kind`, `le.Limit`, and `le.Actual`. For trusted large documents, raise the specific cap with `WithDecodeMemoryLimit`, `WithMaxTotalDecodedBytes`, or `WithMaxInputBytes`.

## `ErrMissingCatalog`

- **Symptom:** `doc.Pages()` or `doc.Text()` returns `pdfparser.ErrMissingCatalog`.
- **Cause:** The PDF parsed into indirect objects, but none of them has `/Type /Catalog`, `/Type /Pages`, or `/Type /Page`.
- **Fix:** Check `doc.Objects()` to inspect the raw objects; the file may be an FDF or non-page PDF container.

## `ErrUnsupportedFilter` or `ErrFilterDecode`

- **Symptom:** Parsing fails with `ErrUnsupportedFilter` (for `DCTDecode`, `JPXDecode`, `CCITTFaxDecode`, `JBIG2Decode`, or `Crypt`) or `ErrFilterDecode`.
- **Cause:** Strict mode (`WithIgnoreMissingFilterDecoders(false)` or `WithIgnoreFilterDecodingErrors(false)`) was enabled on a PDF containing image streams or corrupt compressed data.
- **Fix:** Keep the default tolerant settings for document parsing, or pass `WithRetainImageContent(false)` so image XObject streams are skipped before filter decoding.

## Words glued together or split mid-word in `TJ` text

- **Symptom:** Extracted text merges adjacent words or inserts spaces inside words.
- **Cause:** The PDF generator uses custom kerning numbers in `TJ` arrays that differ from the default `-50` threshold.
- **Fix:** Tune `pdfparser.WithFontSpaceLimit(-100)` (fewer spaces) or `pdfparser.WithFontSpaceLimit(-20)` (more spaces) for that generator's documents.

## `ErrEncodingNotFound`

- **Symptom:** `enc.Init()` returns `pdfparser.ErrEncodingNotFound`.
- **Cause:** An `/Encoding` dictionary named an unknown `/BaseEncoding` outside the supported encodings (`StandardEncoding`, `WinAnsiEncoding`, `MacRomanEncoding`, `PDFDocEncoding`, `ISOLatin1Encoding`, `ISOLatin9Encoding`).
- **Fix:** Inspect `enc.Details(false)` to log the unsupported encoding name and handle fallback text extraction.
