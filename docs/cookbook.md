# Cookbook

Complete end-to-end recipes for indexing PDFs, reading invoice fields by coordinates, auditing document metadata, discarding embedded images, and handling untrusted uploads.

## Recipe 1: Index the first N pages of a PDF for search

**Goal:** Extract trimmed plain text from only the first two pages while discarding embedded raster image bytes to keep memory usage low.

```go
parser, err := pdfparser.New(
	pdfparser.WithRetainImageContent(false),
	pdfparser.WithDecodeMemoryLimit(8*1024*1024),
	pdfparser.WithMaxTotalDecodedBytes(32*1024*1024),
)
if err != nil {
	return "", err
}
doc, err := parser.ParseBytes(rawPDF)
if err != nil {
	return "", err
}
preview, err := doc.Text(2)
if err != nil {
	return "", err
}
```

**How it works and pitfalls:** `WithRetainImageContent(false)` skips copying and decoding `/Type /XObject /Subtype /Image` streams during parsing. `doc.Text(2)` processes only the first two pages and skips blank pages before joining with `"\n\n"`.

## Recipe 2: Extract a row of table values by Y coordinate

**Goal:** Read every text item placed along a known horizontal line on page 0 within a `+/- 2` pt tolerance.

```go
doc, err := pdfparser.ParseBytes(rawPDF, pdfparser.WithDataTmFontInfo(true))
if err != nil {
	return nil, err
}
pages, err := doc.Pages()
if err != nil || len(pages) == 0 {
	return nil, err
}

rowY := 720.0
matches, err := pages[0].TextXY(nil, &rowY, 0, 2.0)
if err != nil { return err }
cells := make([]string, 0, len(matches))
for _, m := range matches {
	cells = append(cells, m.Text)
}
```

**How it works and pitfalls:** PDF coordinates originate at the bottom-left of the page. Passing `nil` for `x` matches every column on the target row. If a document rotates or transforms the coordinate system with `cm`, `DataTm` already multiplies each text matrix by the current transformation matrix.

## Recipe 3: Read combined `/Info` and XMP metadata

**Goal:** Inspect document title, author, page count, and structured XMP properties such as `dc:subject` and `xmptpg:maxpagesize`.

```go
doc, err := pdfparser.ParseBytes(rawPDF)
if err != nil {
	return err
}
details := doc.Details()
title, _ := details["Title"].(string)
xmpTitle, _ := details["dc:title"].(string)
subjects, _ := details["dc:subject"].([]any)
pageCount, _ := details["Pages"].(int)
```

**How it works and pitfalls:** `/Info` keys use PascalCase (`Title`, `Author`, `CreationDate`) while XMP keys are lowercased with their namespace prefix (`dc:title`, `pdf:producer`). Single-item XMP `rdf:Alt` / `rdf:Seq` / `rdf:Bag` containers unwrap to a `string`; multi-item lists remain `[]any`.

## Recipe 4: Handle untrusted PDFs with typed error checks

**Goal:** Classify empty files, encrypted PDFs, decompression bombs, and corrupt streams cleanly for user-facing error messages.

```go
parser, err := pdfparser.New(
	pdfparser.WithMaxInputBytes(10*1024*1024),
	pdfparser.WithDecodeMemoryLimit(4*1024*1024),
	pdfparser.WithMaxTotalDecodedBytes(16*1024*1024),
	pdfparser.WithIgnoreFilterDecodingErrors(false),
)
if err != nil {
	return err
}
doc, err := parser.ParseBytes(untrustedBytes)
if err != nil {
	var limitErr *pdfparser.LimitError
	switch {
	case errors.Is(err, pdfparser.ErrEmptyPDF), errors.Is(err, pdfparser.ErrMissingPDFHeader):
		return fmt.Errorf("not a valid PDF file: %w", err)
	case errors.Is(err, pdfparser.ErrEncryptedPDF):
		return fmt.Errorf("password-protected PDFs are unsupported: %w", err)
	case errors.As(err, &limitErr):
		return fmt.Errorf("PDF exceeded %s cap (%d bytes)", limitErr.Kind, limitErr.Limit)
	default:
		return err
	}
}
```

**How it works and pitfalls:** Setting `WithIgnoreFilterDecodingErrors(false)` surfaces corrupt stream data and per-stream `ErrLimitExceeded` immediately instead of tolerating failed filters. Per-document `LimitTotalDecodedBytes` always aborts parsing even when `IgnoreFilterDecodingErrors` is `true`.

## Recipe 5: Parse a PDF upload in a Laravel for Go route

**Goal:** Accept a multipart PDF upload in a Laravel for Go handler and return extracted text with HTTP status codes mapped from sentinel errors.

See [Laravel integration](laravel.md#parse-multipart-uploads-in-a-handler) for the complete route handler and package registration setup.
