# ADR 0002: Security Limits, Safe Defaults, and Deliberate Divergences

- **Status:** Accepted
- **Date:** 2026-12-15

## Context

PDF parsing handles untrusted binary documents where default-unlimited decompression or unbounded recursion can exhaust server memory or CPU. Several defaults and edge cases require explicit decisions up front so both the Rust and Go implementations behave consistently and safely.

## Decisions

1. **Bounded default `decode_memory_limit` (64 MiB per stream):**
   - PHP's `Config` defaults `decodeMemoryLimit` to `0` (unlimited) for backward compatibility.
   - Our packages default `decode_memory_limit` to **64 MiB** (`67_108_864` bytes) per stream, plus a per-document total cap `max_total_decoded_bytes` defaulting to **256 MiB** (`268_435_456` bytes).
   - Callers who explicitly pass `0` (unlimited) or a custom byte limit can override both caps. Document this default difference under "Differences from PHP" in `README.md` (`config.decode_memory_limit` may be recorded as `diverged` with this security rationale if desired, while still honouring explicit caller-supplied values identically to PHP).
2. **Stack-safe `max_nesting_depth`:**
   - Default `max_nesting_depth` matches `5000` when using an explicit heap stack for array/dictionary parsing (preferred, so 5000 levels never risks native thread stack overflow even on small worker thread stacks), OR defaults to a stack-safe ceiling (e.g. `512`) if recursive descent is used. An explicit heap-backed iterative parser is strongly recommended so both safety and exact PHP parity (`5000`) hold simultaneously.
3. **Additional security caps with generous defaults:**
   - `max_xref_entries`: `1_000_000`
   - `max_objects`: `500_000`
   - `max_xref_sections` (`/Prev` chain hops): `1024`
   - `max_bfrange_span`: `65_536` (and max total CMap entries per font: `131_072`)
   - `max_xmp_bytes`: `4 MiB`, `max_xmp_depth`: `128`, `max_xmp_nodes`: `10_000`
   - These defaults never interfere with legitimate PDFs while stopping adversarial inputs cleanly with a typed `LimitExceeded` error.
4. **In-memory `FlateDecode` fallback:**
   - When standard zlib decompression fails (e.g., raw deflate without header or mismatched Adler-32 checksum), fall back to in-memory raw DEFLATE decompression using the same streaming byte-cap reader — never write temporary files to disk.
5. **ISO 32000-1 / RFC 2083 PNG predictor semantics for XRef streams:**
   - Implement PNG None (10), Sub (11), Up (12), Average (13), and Paeth (14) strictly per RFC 2083 §6 / ISO 32000-1 §7.4.4.4 using the reconstructed left, up, and up-left bytes. Standard PDF generators predominantly use PNG Up (12), which matches across all parsers.
6. **Filter edge cases vs ISO 32000-1:**
   - **ASCIIHexDecode odd-digit EOD padding:** ISO 32000-1 §7.4.2 specifies that an odd final hex digit before `>` is treated as if a trailing `0` followed it (e.g. `414>` -> `41 40`). Conformance fixtures record PHP's exact output; implementers should decide consistently across Rust and Go (following ISO 32000-1 §7.4.2 and recording the difference in `parity.toml` / "Differences from PHP" if departing from the fixture).
   - **ASCII85Decode `z` shortcut:** ISO 32000-1 §7.4.3 defines a standalone `z` at group position 0 as four zero bytes (`\x00\x00\x00\x00`). Implementers should support `z` per ISO 32000-1 §7.4.3 and record any fixture difference in `parity.toml` / "Differences from PHP".
7. **Single-pass literal-string backslash unescaping (ISO 32000-1 §7.3.4.2):**
   - ISO 32000-1 §7.3.4.2 Table 3 defines literal-string unescaping as a single-pass operation: `\\` always produces one literal `\` and never combines with the following character (such as a space, `n`, `r`, `t`, `b`, `f`, `(`, or `)`).
   - PHP's multi-pass string replacement reduces `\\` to `\` before running subsequent escape replacements, so `\\ ` in `element-string-escapes` and `page-text-escaped-strings` loses its backslash and becomes a space, while `\\` before a non-escape character (or in `decodeOctal` alone) preserves `\`.
   - Both Rust and Go implementations follow ISO 32000-1 §7.3.4.2 single-pass unescaping (`\\` always yields `\`) and document this difference from PHP's sequential replacement in `parity.toml` and "Differences from PHP".

## Consequences

- Both Rust and Go ports share the exact same defence-in-depth defaults and threat posture.
- No unsafe temporary file creation, no global mutable state, and no unbounded decompression or iteration.
