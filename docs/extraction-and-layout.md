# Text extraction and layout

Extract plain text across a document or individual pages, inspect raw fragments, query positioned text matrices by coordinate box, and handle Form XObjects and marked content.

## Document and page text

- `doc.Text()` traverses `doc.Pages()`, trims ASCII whitespace per page, skips empty pages, and joins non-empty pages with `"\n\n"`. Pass a positive page limit (`doc.Text(2)`) to stop after the first `N` pages.
- `page.Text()` resolves `/Contents` (single stream, array of streams, or indirect array), runs positional whitespace heuristics (`\n` for vertical line steps, `\t` for wide horizontal gaps, `" "` for word gaps), and appends a trailing space `" "` to match PHP `Page::getText()`.
- `page.TextArray()` returns each decoded text fragment without positional whitespace insertion.

## Controlling TJ word spacing

PDF `TJ` arrays mix literal or hex strings with numeric kerning adjustments in thousandths of a text-space unit. Negative numbers advance the glyph cursor to the right.

`WithFontSpaceLimit` sets the threshold below which a numeric adjustment starts a new word (default `-50`). Use a more negative value such as `-100` to suppress spaces on tight kerning, or a value closer to zero such as `-20` to split smaller gaps:

```go
parser, err := pdfparser.New(pdfparser.WithFontSpaceLimit(-100))
```

## Positioned text matrices (`DataTm` and `TextXY`)

Use `page.DataTm()` to inspect the 6-element PDF affine transformation matrix `[a, b, c, d, x, y]` and decoded text for every `Tj`, `TJ`, `'`, and `"` operator:

```go
positions, err := page.DataTm()
if err != nil { return err }
for _, item := range positions {
	fmt.Printf("(%.1f, %.1f): %s\n", item.Matrix[4], item.Matrix[5], item.Text)
}
```

Enable `WithDataTmFontInfo(true)` to include `item.FontID` and `item.FontSize` on every `Tj`/`TJ` entry.

Use `page.TextXY(x, y, xError, yError)` to filter `DataTm` entries within a coordinate tolerance. Pass `nil` for `x` to match an entire horizontal row, or `nil` for `y` to match a vertical column. Passing `nil` for both returns an empty slice.

## Form XObjects, marked content, and inline images

- **Form XObjects (`Do`):** `page.Text()` recursively extracts text from `/Subtype /Form` XObjects using the form's own `/Resources` dictionary while skipping `/Subtype /Image` XObjects. A local per-page visited set guarantees each XObject contributes its text at most once per page, stopping both cycles and exponential diamond DAGs.
- **Marked content:** `BDC` dictionaries with `/ActualText` replace the underlying text operators up to the matching `EMC`. `/ReversedChars BMC ... EMC` reverses the Unicode scalar order of buffered fragments before flushing.
- **Inline images (`BI ... ID ... EI`):** Inline image binary payloads are skipped during content-stream tokenization without misinterpreting `BI` inside literal strings.

## Content commands and FPDF helpers

- `page.ExtractRawData()` returns every tokenized content-stream command.
- `page.ExtractDecodedRawData()` decodes text operands through the active page font.
- `page.DataCommands()` returns the graphics state, positioning, font, and text-showing commands consumed by `DataTm`.
- `page.IsFPDF()` reports whether the document's `Producer` metadata starts with `"FPDF"`, and `page.FPDFXObjectPage(name)` extracts text from a named Form XObject.
