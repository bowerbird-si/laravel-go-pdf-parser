# ADR 0001: Independent Implementation and Primary Data Sources

- **Status:** Accepted
- **Date:** 2026-12-15

## Context

`smalot/pdfparser` v2.15.0 is licensed under `LGPL-3.0`. Both `laravel-rust-pdf-parser` and `laravel-go-pdf-parser` ship under the `MIT` licence. Under our package standards (`STANDARDS.md` §2), no code, comments, tests, sample PDFs, or data tables may be copied, translated, or adapted from an LGPL-3.0 upstream.

## Decision

1. **Two-session separation:** A spec writer reads the upstream PHP library solely to write the no-code behaviour specification (`design/SPEC.md`), the ability inventory (`parity.toml`), and a black-box PHP conformance fixture generator operating exclusively on newly synthesized PDFs. Separate implementer sessions write the Rust and Go packages solely from `design/SPEC.md`, public standards, and the recorded JSON fixtures, never reading upstream PHP source, tests, or assets.
2. **Primary public sources for encoding and glyph tables:**
   - `StandardEncoding`, `MacRomanEncoding`, `WinAnsiEncoding`, and `PDFDocEncoding`: derived directly from **ISO 32000-1:2008 Annex D** (Tables D.1–D.2).
   - `ISOLatin1Encoding` and `ISOLatin9Encoding`: derived directly from **ISO/IEC 8859-1** and **ISO/IEC 8859-15**.
   - PostScript glyph name -> Unicode code point lookup (for `/Differences` arrays): derived from **Adobe Glyph List for New Fonts (AGLFN)** / **Adobe Glyph List (AGL)** (`https://github.com/adobe-type-tools/agl-aglfn`, BSD-3-Clause) or generated from the official Adobe specification file.
   - If an implementation bundles or compiles tables derived from AGL/AGLFN, the crate/module MUST record its BSD-3-Clause licence in `NOTICE`, ship `LICENSES/BSD-3-Clause.txt`, and declare `MIT AND BSD-3-Clause` in `Cargo.toml` / `kit.toml` per `STANDARDS.md` §2.
3. **Synthetic test data only:** Every conformance PDF in `conformance/fixtures/pdfs/` is generated programmatically by `conformance/php/build_pdfs.php` from hand-constructed minimal PDF objects.

## Consequences

- Both packages remain cleanly MIT-licensed (with explicit SPDX declaration if a permissive third-party glyph list such as BSD-3-Clause AGLFN is bundled).
- Implementers have unambiguous, authoritative public specifications for every byte mapping and PDF construct.
