# Changelog

All notable changes to this package. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow the package standards'
versioning rules: while the version is `0.x`, a minor release may break, a patch never does.

## [Unreleased]

## [0.1.0] - 2026-12-30

### Added

- Configurable document limits default to 700,000 values, 150,000 objects, 14,000,000 content tokens per extraction, 20,000 fonts and 100,000 XMP nodes.

- Independent stdlib-only Go PDF parser (`pdfparser`) following `smalot/pdfparser` v2.15.0 across all 71 abilities (66 covered, 5 documented divergences) verified against 144 PHP-generated conformance fixtures.
- Classic cross-reference tables with incremental `/Prev` chains, PDF 1.5 `/Type /XRef` streams with PNG predictors (10–14), compressed `/Type /ObjStm` object streams, and CRLF/leading-junk recovery.
- Five stream filter decoders (`FlateDecode` with in-memory raw DEFLATE fallback, `LZWDecode`, `ASCIIHexDecode`, `ASCII85Decode`, `RunLengthDecode`), chained and indirect `/Filter` resolution, and `/Length` truncation.
- Text extraction (`Document.Text`, `Page.Text`, `Page.TextArray`), positioned layout extraction (`Page.DataTm`, `Page.TextXY`), `TJ` word-spacing heuristics, Form XObject `Do` extraction with cycle/DAG protection, inline image skipping, and `/ActualText` and `/ReversedChars` marked content.
- Font and encoding engine supporting `ToUnicode` CMaps, `WinAnsiEncoding`, `MacRomanEncoding`, `StandardEncoding`, `ISOLatin1Encoding`, `ISOLatin9Encoding`, `PDFDocEncoding`, `/Differences` dictionaries, glyph width calculation, alternate-font control-character fallback, and low-level string helpers.
- Document metadata extraction combining `/Info` dictionaries (PDFDocEncoding, UTF-16BE, ISO 8601 dates) and XXE-safe bounded XMP XML packets.
- Security defaults: streaming per-stream (32 MiB) and cumulative per-document (128 MiB) decode caps, heap-stacked container nesting bounds, cycle and DAG guards, CMap span/entry caps, and five committed native Go fuzz targets.
- Laravel for Go (`go.laravel.com` v0.7.0) adapter subpackage (`laravelpdfparser`) with application package registration, request context lookup, and safe multipart upload parsing.
- User documentation in `docs/` including getting started, layout, fonts/metadata, Laravel integration, cookbook, PHP migration guide, troubleshooting, security guide, and `docs/home.toml`.
