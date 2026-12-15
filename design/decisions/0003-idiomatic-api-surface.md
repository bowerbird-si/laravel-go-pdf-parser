# ADR 0003: Idiomatic Rust and Go API Surface

- **Status:** Accepted
- **Date:** 2026-12-15

## Context

`smalot/pdfparser` is an object-oriented PHP 7/8 library using mutable class hierarchies (`PDFObject` base class extended by `Page`, `Pages`, `Font`, `Encoding`, `XObject\Form`, `XObject\Image`), PHP associative arrays for `getDetails()` and `getDataTm()`, and untyped `\Exception` throws. Rust and Go have stronger static type systems and distinct framework integration conventions.

## Decision

1. **Rust crate split (`laravel-rust-pdf-parser-core` + `laravel-rust-pdf-parser`):**
   - `laravel-rust-pdf-parser-core` contains the entire framework-free PDF parser, filter decoders, font/encoding/CMap engine, XMP parser, and text extraction engine.
   - `laravel-rust-pdf-parser` depends on `laravel-rust-pdf-parser-core` (same workspace version, released in lockstep) and `laravel-rust = { version = "0.3", default-features = false }`, re-exporting core types and adding a `PdfParserServiceProvider` for Laravel config binding.
   - Use an owned `Document` (storing parsed objects in a `HashMap`/`BTreeMap` or arena by `ObjectId(u32, u16)`) so references avoid `Rc`/`RefCell` cycles and `Document` is `Send + Sync`.
   - Use `#[non_exhaustive]` on `PdfError`, `Element`, and `MetadataValue` so additions are non-breaking.
2. **Go module layout (`github.com/bowerbird-si/laravel-go-pdf-parser`):**
   - Root package `pdfparser` provides the framework-free parser (`New(opts ...Option)`, `ParseBytes`, `ParseFile`, `ParseReader`, `Document`, `Page`, `Font`, `Encoding`, `Object`, `Header`, `Element`, `TextMatrix`).
   - All exported errors wrap package-level sentinels (`ErrEmptyPDF`, `ErrEncryptedPDF`, `ErrLimitExceeded`, etc.) for `errors.Is` matching.
   - All types are safe for concurrent read access after parsing; no package-level mutable state is used during parsing or extraction.
3. **FPDF/FPDI compatibility helpers (`page.fpdf_compat`):**
   - Implementers may expose FPDF detection (`is_fpdf` / `IsFpdf`) and XObject page fallback cleanly as optional helpers or document any PHP-specific mutating object constructors as idiomatic equivalents or deliberate divergences where PHP's class-cloning shape does not apply.

## Consequences

- Callers outside Laravel can depend directly on `laravel-rust-pdf-parser-core` or `github.com/bowerbird-si/laravel-go-pdf-parser` with zero framework overhead.
- Both implementations are thread-safe (`Send + Sync` in Rust, goroutine-safe in Go) and SemVer-resilient.
