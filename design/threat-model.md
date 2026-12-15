# PDF Parser Threat Model

Uploaded and externally sourced PDF files are untrusted binary input. A single small PDF can trigger severe resource exhaustion if streams, cross-reference tables, object graphs, CMap ranges, or XMP metadata are decoded without bounds.

## Trust Boundaries

- **Untrusted input:** Raw PDF bytes passed to `parseContent` or read from disk via `parseFile`, including file headers, cross-reference tables/streams, compressed stream payloads, content stream operators, font `ToUnicode` CMaps, and embedded XMP XML packets.
- **Trusted boundary:** Configuration limits supplied by the host application (`Config`).
- **Output consumers:** Application search indexes, display layers, and logs consuming extracted plain text, metadata maps, or error messages.

## Threats and Mitigations

| Threat | Attack Vector | Mitigation Enforced by Package |
| --- | --- | --- |
| **Decompression bomb (single stream)** | Small `FlateDecode`, `LZWDecode`, or `RunLengthDecode` stream expanding to gigabytes of zeroes or repeated bytes. | Streaming incremental byte counter enforced against `decode_memory_limit` (default 64 MiB per stream) before allocating output; abort immediately when exceeded. Never write temporary files to disk during decompression. |
| **Multi-stream memory amplification** | Hundreds of streams each below the single-stream cap whose combined decoded size exhausts heap memory. | Cumulative per-document decoded byte budget (`max_total_decoded_bytes`, default 256 MiB) tracked across all streams and object streams. |
| **Stack overflow via deep nesting** | Pathologically nested arrays `[[[...]]]` or dictionaries `<<<...>>>`, or long runs of `%` comment lines. | Bounded `max_nesting_depth` (iterative skipping of over-deep containers) and iterative comment/whitespace scanning with no recursion on comments. Prefer heap-backed explicit stacks where practical. |
| **Infinite loops via cyclic references** | Cyclic `/Prev` xref offsets, cyclic `/Pages` `/Kids` trees, cyclic Form XObject `Do` invocations, or cyclic indirect references in `/Filter` / `/Length` / `/DescendantFonts`. | Visited-set cycle detection on `/Prev` offsets (plus max xref section count), shared-path ancestor tracking on `/Pages` trees ($O(\text{depth})$ memory), per-page local visited set on Form XObjects (also bounding diamond DAG `2^N` amplification), and bounded indirection depth on object references. |
| **Quadratic or exponential CPU exhaustion** | Huge `beginbfrange` spans (`<00000000> <FFFFFFFF>`), catastrophic regex backtracking on content streams, or million-entry xref tables. | Single-pass linear-time scanners for strings, inline images, and balanced parentheses; cap `bfrange` span (65,536) and total CMap entries per font (131,072); cap total xref entries (1,000,000) and total objects (500,000). |
| **XML External Entity (XXE) & billion-laughs in XMP** | Crafted `/Type /Metadata` XML stream with `<!DOCTYPE ...>` / external entity references or deeply nested XML elements. | Parse XMP using a safe XML parser with external entities and DTD expansion disabled; cap XMP input size (4 MiB), element nesting depth (128), and total metadata nodes (10,000). |
| **Panics / memory safety on malformed input** | Truncated streams, negative/overflowing offsets, invalid UTF-8, out-of-bounds LZW codes, odd-length hex/UTF-16BE, huge numeric tokens. | Rust forbids `unsafe` code (`#![forbid(unsafe_code)]`) and denies `unwrap`/`expect`; Go uses checked slicing and safe integer arithmetic. All malformed inputs return typed errors or degrade cleanly without panicking. |
| **Cross-request state leakage / data races** | Concurrent parsing of multiple untrusted PDFs in a web server. | Zero global mutable state for recursion tracking, caches, or parser state; all traversal state is local to a parse/extraction call. |
| **Filesystem access via `parseFile`** | Caller passing an unsanitized path. | Applications MUST validate and sandbox file paths before calling `parseFile`, or pass already-loaded bytes to `parseContent`. |

## Verification

- Unit and integration tests exercise every limit and cycle guard using synthetic adversarial PDFs.
- Committed fuzz targets (`fuzz_parse_content`, `fuzz_filters`, `fuzz_cmap_and_xmp`) continuously test arbitrary byte inputs for panics, hangs, and excessive allocations.
- Vulnerability reports follow [SECURITY.md](../SECURITY.md).
