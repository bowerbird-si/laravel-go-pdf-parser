# Changelog

All notable changes to this package. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow the package standards'
versioning rules: while the version is `0.x`, a minor release may break, a patch never does.

## [Unreleased]

## [0.1.0] - 2026-12-30

### Added

- Read PDF files with classic or compressed cross-reference tables, several revisions and object streams.
- Decode Flate, LZW, ASCIIHex, ASCII85 and RunLength streams.
- Extract text per document and per page (`Text`, `TextArray`), with positions (`DataTm`) or from a spot on the page
  (`TextXY`).
- Decode fonts with ToUnicode maps, the standard encodings and `/Differences`.
- Restore the font on `Q`, read short cross-reference subsections and recover Flate text ending at a sync flush.
- Leave oversized filtered images encoded when their declared dimensions exceed the stream limit.
- Read the document information and XMP metadata.
- Limits for memory, objects, values and text, on by default: 32 MiB per stream, 128 MiB of decoded data, 150,000
  objects and 14,000,000 content tokens per document.
- A package for Laravel for Go 0.7 with shared limits and safe upload parsing. The core package needs only the standard library.
