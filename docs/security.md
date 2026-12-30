# PDF parsing security

Run untrusted PDFs in a separate worker with a memory limit and a deadline. Parser limits count specific operations and bytes. They do not guarantee a maximum process size or runtime.

Understand the trust boundaries, default resource limits, cycle guards, XMP hardening, and application responsibilities when parsing untrusted PDFs.

## Trust boundaries

Every PDF byte slice passed to `ParseBytes`, `ParseReader`, `ParseFile`, or `laravelpdfparser.ParseUpload` is untrusted binary input. Configuration values in `Config` come from the trusted host application.

See [`design/threat-model.md`](../design/threat-model.md) for the full threat analysis and [`SECURITY.md`](../SECURITY.md) for private vulnerability reporting.

## Default limits enforced by the package

| Limit | Config field | Default | Protects against |
| --- | --- | --- | --- |
| Raw input size | `MaxInputBytes` | 128 MiB | Unbounded upload or reader buffering |
| Per-stream decode cap | `DecodeMemoryLimit` | 32 MiB | Single-stream Flate, LZW, or RLE decompression bombs |
| Per-document decode cap | `MaxTotalDecodedBytes` | 128 MiB | Multi-stream cumulative memory amplification |
| Container nesting depth | `MaxNestingDepth` | 5,000 (heap stack) | Stack overflow via deeply nested arrays or dictionaries |
| XRef entry count | `MaxXRefEntries` | 1,000,000 | Million-entry cross-reference table CPU/memory exhaustion |
| Total object count | `MaxObjects` | 150,000 | Object-count amplification via `/ObjStm` or xref tables |
| XRef `/Prev` sections | `MaxXRefSections` | 1,024 | Long or cyclic `/Prev` chains |
| Indirect ref depth | `MaxIndirectionDepth` | 64 | Cyclic `/Filter`, `/Length`, or `Details` references |
| Page tree depth / count | `MaxPageTreeDepth` / `MaxPages` | 1,024 / 100,000 | Deep or cyclic `/Pages` trees |
| CMap `bfrange` span / total | `MaxBFRangeSpan` / `MaxCMapEntries` | 65,536 / 524,288 | Crafted `<00000000> <FFFFFFFF>` CMap loops |
| XMP XML bounds | `MaxXMPBytes` / `MaxXMPDepth` / `MaxXMPNodes` | 4 MiB / 128 / 10,000 | Oversized, deeply nested, or entity-expanding XMP XML |

## Built-in structural protections

- **Streaming decompression caps:** `FlateDecode`, `LZWDecode`, and `RunLengthDecode` count decoded bytes incrementally and abort before allocating past `DecodeMemoryLimit` or `MaxTotalDecodedBytes`. Raw DEFLATE fallback runs strictly in memory with no temporary files.
- **No stack-overflow parsing:** Arrays, dictionaries, and consecutive `%` comments are parsed iteratively on the heap rather than with unbounded Go call-stack recursion.
- **Cycle and DAG guards:** Visited sets stop cyclic `/Prev` offsets, cyclic or DAG-amplifying `/Pages` trees, cyclic indirect references, and cyclic or exponential diamond-DAG Form XObject `Do` chains.
- **Safe XMP XML parsing:** `<!DOCTYPE ...>` directives and custom XML entity expansion are rejected to prevent XXE and billion-laughs attacks.
- **Concurrency safety:** Zero package-level mutable state is used during parsing or text extraction; all traversal state is local to each call.
- **Fuzz testing:** Native Go fuzz targets (`FuzzParseContent`, `FuzzFilters`, `FuzzCMapAndXMP`, `FuzzElementsAndLexer`, `FuzzFontDecode`) cover every parser of untrusted input.

## What your application must still do

- **Sandbox file paths:** Never pass unsanitized user-controlled paths to `ParseFile`. Prefer `ParseBytes`, `ParseReader`, or `laravelpdfparser.ParseUpload` for user uploads.
- **Tighten limits for web endpoints:** Lower `MaxInputBytes`, `DecodeMemoryLimit`, and `MaxTotalDecodedBytes` to match your application's upload budget, and set `RetainImageContent = false` if you only need text and metadata.
- **Sanitize extracted output:** Extracted text and metadata come from untrusted PDF content. Escape or encode them appropriately before rendering into HTML, SQL, logs, or CSV exports.

## Setting a worker budget

Stream byte limits return an error even when ordinary decoding errors are tolerated. The parser checks the page count when it opens the document. The parser decodes a shared stream once. Joining repeated stream references on a single page also counts against a per-page byte allowance equal to the document decode cap.

Each ToUnicode mapping counts toward the CMap entry limit, including replacements. A destination can contain up to 256 UTF-8 bytes. Form extraction follows the configured indirect reference depth up to 64 nested forms.

For uploads, run parsing and extraction in a worker process with a memory limit and a deadline. Terminate the worker if its deadline expires. The parser limits work by counting bytes, objects and references. It does not enforce a wall-clock deadline or interrupt a blocked file read.

## Work limits

Parser configuration requires positive limits. The defaults allow 32 MiB per stream and 128 MiB of decoded data per document. PHP defaults to unlimited decoding. An empty Go `Config{}` selects the defaults. The defaults allow 700,000 object values (`WithMaxValues`), 1,000,000 content tokens per page (`WithMaxPageTokens`) and 14,000,000 per document text call (`WithMaxTotalTokens`). Text extraction skips discarded path coordinates. Each alternate font tried costs one token. A dictionary entry counts once for its value, and each container counts once when opened.

The parser accepts up to 150,000 indirect objects and counts 256 MiB of cross-reference scans per document. Text decoding counts input and output together across pages and font choices. The default is 128 MiB per extraction call (`WithMaxTextDecodeBytes`).

Page discovery counts up to 1,000,000 content references across pages (`WithMaxContentReferences`). Each text call allows 256 MiB of content scans (`WithMaxScanBytes`), 32 MiB for inline image headers and unsuccessful searches (`WithMaxInlineBytes`) and 100,000 form visits (`WithMaxForms`). A complete inline image contributes its payload only to the scan count. The font helpers return a limit error for decoded text over 16 MiB. The document text limit is 16 MiB per call. Page discovery checks up to 10,000 new forms per page and the configured form limit overall. Page order is cached. Later calls have independent extraction counters.

The document allows 20,000 inline and indirect fonts combined (`WithMaxFonts`) and 100,000 XMP nodes across packets (`WithMaxTotalXMPNodes`). Each packet also has its own node limit.

The parser allows the file size plus 16 MiB of filtered stream input per document, including fallback decompression attempts. This allowance is separate from the decoded output cap. Both report the total decoded bytes limit error.
