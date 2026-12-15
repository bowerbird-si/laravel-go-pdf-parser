# PDF Parser Behaviour Specification

This document specifies the observable behaviour of [`smalot/pdfparser`](https://github.com/smalot/pdfparser) (`v2.15.0`, commit `5554d3d8e075332e591b6f16923ebc8bc0823e07`, licensed under `LGPL-3.0`) for independent MIT implementations in Rust (`laravel-rust-pdf-parser-core` and `laravel-rust-pdf-parser`) and Go (`github.com/bowerbird-si/laravel-go-pdf-parser`), produced under the two-session separation process for non-permissive upstreams.

## 1. Boundary and Provenance

`smalot/pdfparser` is licensed under `LGPL-3.0`. Both `laravel-rust-pdf-parser` (core and Laravel adapter crates) and `laravel-go-pdf-parser` are licensed under `MIT`.

- **Implementers MUST NOT read `smalot/pdfparser`'s PHP source code, tests, sample PDFs, or encoding/glyph data files.**
- Implement exclusively from this specification, the public standards cited in Section 2, independent primary data sources (such as ISO 32000-1 Annex D and Adobe's public Adobe Glyph List), and the black-box PHP parity fixtures in `conformance/fixtures/` (or `testdata/conformance/` in Go).
- Every synthetic PDF used for conformance testing is constructed from scratch by our own generator script; no upstream PDFs or third-party real-world documents are used.
- `README.md` MUST keep its `## Provenance` section stating that the package is an independent implementation containing no code from `smalot/pdfparser`, and `NOTICE` MUST keep the notice disclaiming ported code.
- **Scope:** PDF parsing and read-only extraction — plain text extraction (per document and per page), positioned text matrices, page and document structure, indirect objects and headers, cross-reference tables, cross-reference streams, compressed object streams, stream filters (`FlateDecode`, `LZWDecode`, `ASCIIHexDecode`, `ASCII85Decode`, `RunLengthDecode`), fonts and encodings (standard encodings, `Differences` arrays, `ToUnicode` CMaps, `PDFDocEncoding`), document metadata (`Info` dictionary and XMP XML streams), and configuration options.
- **Out of scope:** PDF creation/editing, cryptographic decryption of encrypted PDFs, AcroForm/XFA interactive form filling, rendering pages to raster images, and image codecs (`DCTDecode`, `JPXDecode`, `CCITTFaxDecode`, `JBIG2Decode`).

---

## 2. Public Standards and Primary Data Sources

Implementers MUST derive all PDF syntax, filter semantics, encoding tables, glyph-name mappings, CMap rules, and metadata rules from public standards:

1. **ISO 32000-1:2008 (PDF 1.7)** — *Document management — Portable document format — Part 1: PDF 1.7* (public Adobe copy: `https://opensource.adobe.com/dc-acrobat-sdk-docs/pdfstandards/PDF32000_2008.pdf`):
   - **§7.2 Lexical Conventions:** Table 1 white-space characters (`0x00` NUL, `0x09` HT, `0x0A` LF, `0x0C` FF, `0x0D` CR, `0x20` SP), Table 2 delimiter characters (`(`, `)`, `<`, `>`, `[`, `]`, `{`, `}`, `/`, `%`), comments (`%` to EOL).
   - **§7.3 Objects:** booleans (`true`, `false`), integers and reals, literal strings `(...)` with balanced parentheses and backslash escapes (Table 3, including octal `\ddd` and line continuation `\` + EOL), hexadecimal strings `<...>`, name objects `/` with `#XX` hexadecimal byte escapes, arrays `[...]`, dictionaries `<< ... >>`, streams (`stream` + EOL ... `endstream`), `null`, indirect objects (`N G obj ... endobj`) and indirect references (`N G R`).
   - **§7.4 Filters:** `ASCIIHexDecode` (§7.4.2), `ASCII85Decode` (§7.4.3), `LZWDecode` and `FlateDecode` (§7.4.4, including Table 10/11/12 PNG predictors `10`–`14`), `RunLengthDecode` (§7.4.5).
   - **§7.5 File Structure:** `%PDF-x.y` file header (§7.5.2), cross-reference table (§7.5.4), file trailer (§7.5.5), incremental updates via `/Prev` (§7.5.6), object streams `/Type /ObjStm` with `/N` and `/First` (§7.5.7, Table 16), cross-reference streams `/Type /XRef` with `/W`, `/Index`, `/Prev`, entry types 0/1/2 (§7.5.8, Tables 17–18).
   - **§7.7 Document Structure:** Document catalog `/Type /Catalog` (§7.7.2), page tree `/Type /Pages` and `/Type /Page` with inheritable `/Resources` and `/MediaBox` (§7.7.3).
   - **§7.8 Content Streams and Resources:** Content stream arrays (§7.8.2), resource dictionaries (`/Font`, `/XObject`).
   - **§7.9.2.2 Text String Type:** `PDFDocEncoding` vs UTF-16BE with `0xFE 0xFF` BOM.
   - **§7.9.4 Dates:** `D:YYYYMMDDHHmmSSOHH'mm'` format.
   - **§8.4 / §8.8 / §8.9:** Graphics state stack (`q`, `Q`), current transformation matrix (`cm`), Form XObjects (`Do`), inline images (`BI`, `ID`, `EI`).
   - **§9 Text, Fonts, and Encodings:** Text state operators (`Tf`, `TL`, `Tc`, `Tw`, `Tz`, `Tr`, `Ts`), text positioning (`BT`, `ET`, `Td`, `TD`, `Tm`, `T*`), text showing (`Tj`, `TJ`, `'`, `"`), simple font encodings (§9.6.6, Table 114 `/BaseEncoding` and `/Differences`), composite Type 0 fonts and `/DescendantFonts` (§9.7), `ToUnicode` CMaps (§9.10.3).
   - **§14.3.2 / §14.3.3 Metadata:** Document Information Dictionary (`/Info`) and XMP metadata streams (`/Type /Metadata`, `/Subtype /XML`).
   - **§14.6 / §14.9.4 Marked Content:** `BMC`, `BDC`, `EMC`, `MP`, `DP`, `/ActualText`, and `/ReversedChars`.
   - **Annex A:** Operator summary.
   - **Annex C:** Implementation limits (guidance on nesting, memory, and structural bounds).
   - **Annex D:** Character sets and encodings (`StandardEncoding`, `MacRomanEncoding`, `WinAnsiEncoding`, `PDFDocEncoding`, Tables D.1–D.2).
2. **Adobe Technical Note #5014 (Adobe CMap and CIDFont Files Specification)** and **Adobe Technical Note #5411 (ToUnicode Mapping File Tutorial):** syntax of `begincodespacerange`/`endcodespacerange`, `beginbfchar`/`endbfchar`, and `beginbfrange`/`endbfrange`.
3. **Adobe Glyph List Specification & AGLFN (Adobe Glyph List for New Fonts):** `https://github.com/adobe-type-tools/agl-aglfn` (BSD-3-Clause; primary source for mapping PostScript glyph names such as `Aacute`, `fi`, `Euro`, `quotedblleft` to Unicode code points). If an implementer bundles or generates code from AGLFN, record its BSD-3-Clause licence in `NOTICE` and `LICENSES/` per `STANDARDS.md` §2; alternatively, derive standard Annex D tables directly from ISO 32000-1 Annex D and the Unicode Character Database.
4. **ISO/IEC 8859-1** (`ISOLatin1Encoding`) and **ISO/IEC 8859-15** (`ISOLatin9Encoding`): single-byte Latin encodings.
5. **RFC 1950 (ZLIB)** and **RFC 1951 (DEFLATE)** / **RFC 1952 (GZIP):** compression stream formats for `FlateDecode`.
6. **ISO 16684-1 / Adobe XMP Specification Part 1 (Data Model, Serialization, and Core Properties):** `https://github.com/adobe/XMP-Toolkit-SDK/tree/main/docs` — RDF/XML serialization of XMP packets (`x:xmpmeta`, `rdf:RDF`, `rdf:Description`, `rdf:Bag`, `rdf:Seq`, `rdf:Alt`, `rdf:li`).

---

## 3. Observable Behaviour Specification (All 71 Abilities)

Every ability below corresponds one-to-one with a row in `parity.toml`. Section 4 defines additional security bounds that apply across all parsing and decoding operations.

### 3.1 Parser & Input (`parser.*`)

| Ability ID | PHP Equivalent | Core | Summary |
| --- | --- | --- | --- |
| `parser.parse_content` | `Parser::parseContent(string $content): Document` | Yes | Parse raw PDF bytes into a `Document`. |
| `parser.parse_file` | `Parser::parseFile(string $filename): Document` | Yes | Read file from disk and parse identically to `parseContent`. |
| `parser.get_config` | `Parser::getConfig(): Config` | No | Return the parser's active configuration. |
| `parser.cfg.ignore_filter_decoding_errors` | `Parser::__construct(['ignore_filter_decoding_errors' => bool])` | No | Tolerate (default `true`) or propagate (`false`) filter decoding errors. |
| `parser.cfg.ignore_missing_filter_decoders` | `Parser::__construct(['ignore_missing_filter_decoders' => bool])` | No | Tolerate (default `true`) or propagate (`false`) missing/unsupported filter errors. |

**Detailed rules:**

1. **Empty input:** If the input byte slice is empty, return an `EmptyPdf` error.
2. **Header detection:** Locate the first occurrence of ASCII `%PDF-`. If absent, return a `MissingPdfHeader` error. If leading bytes precede `%PDF-`, strip all bytes before `%PDF-` so all subsequent xref byte offsets are measured from `%PDF-`.
3. **Line-ending normalization fallback (`xref.line_endings`):** After locating `startxref`, if the target offset does not point at `xref` or a valid cross-reference stream object, check whether replacing `\r\n` with `\n` across the buffer places `xref` at that offset; if so, normalize `\r\n` to `\n` and re-parse the xref table.
4. **Encryption gate (`xref.encryption_detection`):** If the parsed trailer contains an `/Encrypt` entry and `ignore_encryption` is `false` (the default), abort before object extraction and return an `EncryptedPdf` error (`"Secured pdf file are currently not supported."` in PHP).
5. **Object extraction:** Iterate all in-use cross-reference entries (positive byte offsets). Parse each indirect object's header and optional stream (decoding stream filters in order). If an object's `/Type` is `/ObjStm`, expand all embedded compressed objects into the document's object map as `<obj_num>_0` and discard the container stream itself. If an object's `/Type` is `/Metadata`, feed its decoded stream into XMP metadata extraction.
6. **Empty object list:** If no indirect objects were extracted at all, return an `EmptyObjectList` / `NoObjects` error.
7. **Trailer & document init:** Attach the parsed trailer header (`Size`, `Root`, `Info`, `Encrypt`, `ID` with initial uppercase keys) and the object map to `Document`, then initialize the type/subtype index, document details, headers, and objects (including font ToUnicode tables and encoding maps).
8. **Filter error flags:**
   - When `ignore_filter_decoding_errors` is `true` (default), if a supported filter (`FlateDecode`, `LZWDecode`, `ASCIIHexDecode`, `ASCII85Decode`, `RunLengthDecode`) fails to decode a stream (corrupt data or decode memory limit exceeded), swallow the error and leave the stream at its prior stage, continuing document parsing. When `false`, abort parsing with a filter error.
   - Note: For security, see Section 4.1 — exceeding a configured security memory limit SHOULD either return an error when strict or discard/reject the oversized stream cleanly without exceeding the memory budget.
   - When `ignore_missing_filter_decoders` is `true` (default), unsupported filters (`DCTDecode`, `JPXDecode`, `CCITTFaxDecode`, `JBIG2Decode`, `Crypt`) are skipped and recorded as remaining filters, leaving the raw stream untouched. When `false`, raise a filter-not-implemented error.

---

### 3.2 Configuration Options (`config.*`)

| Ability ID | Option | Type | PHP Default | Observable Effect |
| --- | --- | --- | --- | --- |
| `config.font_space_limit` | `font_space_limit` | `int` | `-50` | Threshold in thousandths of a text-space unit for inserting a word space in `TJ` numeric adjustments. More negative values (e.g. `-60`, `-100`) require larger gaps before inserting a space. |
| `config.horizontal_offset` | `horizontal_offset` | `string` | `" "` | Horizontal offset separator string stored in config (e.g. `""` or `"\t"`). |
| `config.pdf_whitespaces` | `pdf_whitespaces` | `string` | `"\0\t\n\f\r "` | Set of bytes treated as PDF white-space when scanning xref headers, indirect object headers, and tokens. |
| `config.pdf_whitespaces_regex` | `pdf_whitespaces_regex` | `string` | `"[\\0\\t\\n\\f\\r ]"` | Pattern equivalent of PDF white-space bytes for header matching. |
| `config.retain_image_content` | `retain_image_content` | `bool` | `true` | When `false`, stream data for objects with `/Type /XObject` and `/Subtype /Image` is skipped/discarded (stored as empty/`None`) rather than retained in memory. |
| `config.decode_memory_limit` | `decode_memory_limit` | `int` (bytes) | `0` (PHP); bounded default in ours (see §4.1 & ADR 0002) | Maximum decompressed byte length allowed for a single stream across all expanding filters (`FlateDecode`, `LZWDecode`, `RunLengthDecode`, and decoded outputs of `ASCIIHexDecode`/`ASCII85Decode`). |
| `config.max_nesting_depth` | `max_nesting_depth` | `int` | `5000` (PHP); see §4.2 & ADR 0002 | Maximum nesting depth of nested arrays `[...]` and dictionaries `<< ... >>` inside an indirect object. Containers deeper than the limit are skipped cleanly (returned as empty containers) so surrounding syntax remains balanced. |
| `config.data_tm_font_info` | `data_tm_font_info_has_to_be_included` | `bool` | `false` | When `true`, `Page::getDataTm()` appends the active font resource identifier and font size to each entry emitted by `Tj`/`TJ`. |
| `config.ignore_encryption` | `ignore_encryption` | `bool` | `false` | When `true`, bypasses rejection when trailer contains `/Encrypt`, allowing parsing of unencrypted files that carry a spurious `/Encrypt` reference. |

*(See `design/decisions/0002-security-limits-and-defaults.md` for how safe defaults and additional security limits such as per-document memory cap and object count cap are exposed cleanly alongside PHP-compatible configuration.)*

---

### 3.3 Cross-Reference, Trailer & Object Streams (`xref.*`)

| Ability ID | Core | Observable Behaviour |
| --- | --- | --- |
| `xref.table` | Yes | Parse classic `xref` tables per ISO 32000-1 §7.5.4: locate the **last** `startxref <offset> %%EOF` in the file. Read subsection headers `<first_obj> <count>` and 20-byte (or lenient whitespace-separated) entries `<offset> <gen> <n|f>`. Record in-use (`n`) entries as `<obj>_<gen> => offset`, preserving the newest (first-seen) definition when following `/Prev` chains so incremental updates override older generations. Track visited offsets to stop cyclic `/Prev` chains without looping. Parse `trailer << ... >>` extracting `Size`, `Root`, `Encrypt`, `Info`, and `ID` (two hex strings) from the outermost (latest) trailer only. |
| `xref.stream` | Yes | Parse cross-reference streams (`/Type /XRef`) per ISO 32000-1 §7.5.8. Read `/W [w0 w1 w2]` byte widths (big-endian unsigned integers; if `w0 == 0`, entry type defaults to `1`), `/Index [first count ...]` (default `[0 Size]`), `/Prev` offset, and trailer fields (`Size`, `Root`, `Info`, `Encrypt`, `ID`) from the stream dictionary itself when the trailer has not yet been populated. Entry types: `0` = free (skip), `1` = uncompressed indirect object (`<obj>_<gen>` at byte offset `f1`, generation `f2`), `2` = compressed object in object stream `f1` at index `f2` (marked as compressed; extracted when object stream `f1_0` is parsed). Follow `/Prev` recursively with visited-offset cycle guard. |
| `xref.stream.png_predictor` | Yes | When an XRef stream dictionary has `/DecodeParms << /Predictor P /Columns C >>` with PNG predictor (`P >= 10`), decode each `(C + 1)`-byte row of the decompressed stream using the leading filter-type byte (`0` = None/10, `1` = Sub/11, `2` = Up/12, `3` = Average/13, `4` = Paeth/14) per RFC 2083 §6 / ISO 32000-1 §7.4.4.4. Return an error on an unknown filter-type byte. *(Note: ISO 32000-1 / RFC 2083 defines PNG Sub/Average/Paeth using the reconstructed left/up/up-left bytes; see `design/decisions/0002-security-limits-and-defaults.md`.)* |
| `xref.object_stream` | Yes | Parse `/Type /ObjStm` streams per ISO 32000-1 §7.5.7. Read integer pairs `(obj_num, relative_offset)` from the stream prefix before `/First` (validating `/N` and `/First` against stream length and pair boundaries). Sort entries by relative offset; slice each embedded object's byte range `[pos, next_pos)` after `/First`; parse its dictionary or array header; create a `PDFObject` stored under key `<obj_num>_0`. |
| `xref.line_endings` | No | Tolerate junk bytes before `%PDF-` and CRLF-to-LF line-ending mismatch when `startxref` offset only matches after `\r\n -> \n`. |
| `xref.encryption_detection` | Yes | Detect `/Encrypt` in either a classic trailer or an XRef stream dictionary and reject unless `ignore_encryption` is `true`. |

**Error cases for `xref.*`:**
- Missing `startxref ... %%EOF` -> error (`MissingStartXref`).
- `startxref` offset beyond EOF -> error (`InvalidXrefOffset`).
- Classic `xref` table without a following `trailer << ... >>` -> error (`MissingTrailer`).
- Unknown PNG predictor filter byte in XRef stream -> error (`UnknownPredictor`).

---

### 3.4 Stream Filters (`filter.*`)

| Ability ID | Filter Name | Core | Observable Behaviour (per ISO 32000-1 §7.4) |
| --- | --- | --- | --- |
| `filter.flate` | `FlateDecode` | Yes | Decompress zlib-wrapped DEFLATE bytes (RFC 1950). If standard zlib decompression fails (for example, raw deflate without zlib header, or a stream whose trailer checksum is CRC-32 rather than Adler-32), attempt raw DEFLATE decompression (RFC 1951) as a fallback before failing. Reject empty or non-deflate input with a filter decoding error. Enforce `decode_memory_limit` **during** streaming decompression (abort before allocating beyond the limit). |
| `filter.lzw` | `LZWDecode` | Yes | Decompress MSB-first variable-width LZW codes per ISO 32000-1 §7.4.4.2 (initial code width 9 bits, table initialized with 0..255, `256` = Clear Table, `257` = EOD, first dynamic entry `258`, EarlyChange = 1: code width increases to 10 at entry 511, 11 at 1023, 12 at 2047). Validate dictionary indices (reject invalid out-of-range codes or table overflow > 4096 without panicking). Enforce `decode_memory_limit` incrementally during decoding. |
| `filter.ascii_hex` | `ASCIIHexDecode` | Yes | Ignore all whitespace. Truncate at the first `>` (EOD marker) if present. If the remaining hex digit count is odd: if EOD `>` was present, treat the final digit as padded with a trailing `0` (ISO 32000-1 §7.4.2); *(note: observe conformance fixtures for odd-digit EOD padding behaviour)*; if no EOD was present, return an invalid-code error. Reject any non-hexadecimal character with an invalid-code error. Output one byte per pair of hex digits. |
| `filter.ascii85` | `ASCII85Decode` | Yes | Ignore all whitespace. Strip optional leading `<~` and trailing `~>` EOD sequence. Reject bytes outside `0x21..=0x75` (`!`..`u`) except `0x7A` (`z`). `z` is valid only at group position 0 and expands to four zero bytes (`\x00\x00\x00\x00`); `z` inside a partial group is an error. Decode each 5-character group as base-85 big-endian 32-bit unsigned integer into 4 bytes (rejecting overflow > `0xFFFFFFFF` or wrapping cleanly as specified by fixtures). A trailing group of 2, 3, or 4 characters produces 1, 2, or 3 bytes respectively (padding missing positions with `u` = 84); a trailing single character (group length 1) is an invalid-code error. |
| `filter.run_length` | `RunLengthDecode` | Yes | Read length byte `b`: if `b == 128`, stop (EOD). If `b <= 127`, copy the next `b + 1` literal bytes (truncating safely if input ends early). If `b >= 129`, repeat the next single byte `257 - b` times (stopping or erroring safely if no repeat byte follows). Enforce `decode_memory_limit` incrementally during decoding. |
| `filter.chain` | `/Filter [/F1 /F2]` | Yes | A stream's `/Filter` may be a direct Name, an Array of Names, or an indirect reference resolving to a Name or Array. Truncate raw stream bytes to `/Length` when `/Length` is a positive direct integer smaller than the extracted slice. Apply filters in array order (first listed filter applied first to the encoded stream). |
| `filter.unsupported` | `CCITTFaxDecode`, `JBIG2Decode`, `DCTDecode`, `JPXDecode`, `Crypt`, unknown | No | `getAvailableFilters()` lists the 5 implemented filters: `ASCIIHexDecode`, `ASCII85Decode`, `LZWDecode`, `FlateDecode`, `RunLengthDecode`. Calling `decodeFilter` directly with any of the 5 unimplemented PDF image/crypt filters returns `NotImplemented`. Calling `decodeFilter` with an unrecognized filter name returns the input bytes unchanged. During document stream decoding, non-implemented filters are placed in remaining filters rather than failing unless `ignore_missing_filter_decoders` is `false`. |

---

### 3.5 Document API & Metadata (`document.*`)

| Ability ID | PHP Equivalent | Core | Observable Behaviour |
| --- | --- | --- | --- |
| `document.get_text` | `Document::getText(?int $pageLimit = null): string` | Yes | Fetch ordered pages via `getPages()`. If `pageLimit` is a positive integer, take only the first `pageLimit` pages; if `null` or `<= 0`, process all pages. For each page, compute `trim(page.getText())` (trimming ASCII whitespace `" \t\n\r\0\x0B"`). Skip pages whose trimmed text is empty. Join non-empty page strings with `"\n\n"`. |
| `document.get_pages` | `Document::getPages(): Page[]` | Yes | Resolution priority: (1) If any object has `/Type /Catalog`, take the first catalog, follow its `/Pages` reference, and perform a deep traversal of its `/Kids` tree (with an ancestor cycle guard so a `/Pages` node pointing to an ancestor stops that branch without infinite recursion). Inherit `/Resources /Font` from parent `/Pages` onto child `Page` objects that have no fonts of their own. (2) Otherwise, if any `/Type /Pages` objects exist, deep-traverse all of them and concatenate their pages. (3) Otherwise, if any `/Type /Page` objects exist, return them in object-map order. (4) Otherwise, return a `MissingCatalog` error. Also support shallow vs deep `Pages::getPages(bool $deep)`. |
| `document.get_details` | `Document::getDetails(): array` | Yes | Start from the trailer's `/Info` object's header details (if `/Info` exists and resolves to an object). Add `Pages` set to `count(getPages())` (or `0` if `getPages()` fails). For each string value in details: if it is valid UTF-8, strip literal `\` + CR (`0x5C 0x0D`) line continuations; if it is not valid UTF-8, strip `\` + CR and convert from `PDFDocEncoding` to UTF-8. Finally merge any extracted XMP metadata on top (XMP keys win on exact-key collision, though XMP keys are lowercased `prefix:local` while Info keys are PascalCase like `Title`, `Author`, `Producer`, `CreationDate`, `ModDate`, `Pages`). |
| `document.xmp_metadata` | `Document::extractXMPMetadata(string $content): void` | Yes | Parse XML content from `/Type /Metadata` streams (and via direct calls). Lowercase all element tag names (preserving namespace prefix, e.g. `dc:title`, `pdf:producer`, `xmptpg:maxpagesize`). Ignore structural wrapper tags starting with `x:` and all `rdf:` tags **except** `rdf:li`. Build nested maps for named elements and lists for `rdf:li` items. Empty or whitespace-only **leaf** elements (no child elements, e.g. `<dc:description></dc:description>`, `<dc:description/>`, or `<dc:description>   </dc:description>`) are **omitted** from metadata. When closing a **container** element (one that contained child tags such as `<rdf:Bag></rdf:Bag>`, `<rdf:Bag><rdf:li></rdf:li></rdf:Bag>`, or a nested struct whose leaf children were all empty): if its collected value is a 1-element list containing a single string, unwrap it to that string; if it is empty (zero collected child values), record `""`. After parsing a packet, merge it into the document's XMP metadata map **only if** `dc:format` is absent or equals `"application/pdf"`. Multiple XMP packets merge in encounter order (later keys overwrite earlier keys). Malformed XML is silently ignored (does not fail document parsing). |
| `document.get_objects` | `Document::getObjects(): PDFObject[]` | Yes | Return map of all parsed objects keyed by `"<obj_num>_<gen_num>"`. |
| `document.get_object_by_id` | `Document::getObjectById(string $id)` | Yes | Return the object for `"<obj_num>_<gen_num>"`, or `None`/`nil` if absent. |
| `document.get_objects_by_type` | `Document::getObjectsByType(string $type, ?string $subtype = null)` / `hasObjectsByType(...)` | Yes | Return all objects whose header `/Type` equals `$type` (and, if `$subtype` is non-empty, whose `/Subtype` equals `$subtype`), preserving insertion order. |
| `document.get_dictionary` | `Document::getDictionary(): array` | No | Return the two-level index `{ type => { all => { id => obj }, subtype => { subtype => { id => obj } } } }`. |
| `document.get_fonts` | `Document::getFonts(): Font[]` / `getFirstFont(): ?Font` | Yes | `getFonts()` returns `getObjectsByType("Font")`; `getFirstFont()` returns the first font in that collection or `None`/`nil` when there are no fonts. |
| `document.get_trailer` | `Document::getTrailer(): Header` | Yes | Return the parsed trailer dictionary header. |
| `document.set_objects_and_trailer` | `Document::setObjects()`, `setTrailer()`, `init()` | No | Allow constructing a `Document` programmatically, setting its trailer and objects, and running initialization. |

---

### 3.6 Page & Content Stream Extraction (`page.*`)

| Ability ID | PHP Equivalent | Core | Observable Behaviour |
| --- | --- | --- | --- |
| `page.get_text` | `Page::getText(?Page $page = null): string` | Yes | Resolve `/Contents`: if missing or null, return `""`. If `/Contents` is an array (direct or indirect object wrapping an array of stream references), concatenate each stream's decoded content (separated by `"\n"` for a direct `ElementArray`, or concatenated directly when an indirect object holds numeric-keyed elements). Run content-stream text extraction with positional whitespace heuristics enabled; return the joined fragments followed by a single trailing space `" "` (matching `PDFObject::getText()` — note `Document::getText()` trims each page's result). |
| `page.get_text_array` | `Page::getTextArray(?Page $page = null): string[]` | Yes | Same `/Contents` resolution as `page.get_text`, but returns the array of decoded text fragments **without** positional whitespace heuristics (`\n`, `\t`, or inter-command `' '` insertion). |
| `page.get_details` | `Page::getDetails(bool $deep = true): array` | Yes | Return the page header's details map (e.g. `Type`, `MediaBox`, `CropBox`, `Rotate`, `Parent`, `Resources`, `Contents`). |
| `page.get_fonts` | `Page::getFonts()` / `getFont(string $id)` | Yes | Collect fonts from `/Resources /Font` (direct dictionary or indirect object). Index each font under its exact resource name (e.g. `"F1"`, `"R7"`, `"TT0"`) and also under a numeric-cleaned fallback key obtained by stripping characters outside `[0-9._-]` (when non-empty). `getFont(id)` looks up exact `id` first, then falls back to the cleaned key, returning `None`/`nil` if absent. If the page has no `/Resources /Font`, fonts inherited from its parent `/Pages` node during `Pages::getPages(true)` are used. |
| `page.get_xobjects` | `Page::getXObjects()` / `getXObject(string $id)` | Yes | Collect XObjects from `/Resources /XObject` indexed by exact name and numeric-cleaned fallback; `getXObject(id)` looks up by exact key and returns `None`/`nil` if absent. |
| `page.xobject_form` | `XObject\Form` + `Do` operator | Yes | When content stream invokes `/Name Do`: resolve `Name` in page XObjects. If missing or an `Image` XObject, do nothing. Otherwise, track invoked XObjects in a per-page visited set (including the page itself) so each XObject contributes its text **at most once per page** (preventing both direct/mutual cycles and exponential DAG amplification). Extract the Form XObject's text using the Form's own resources (so a Form can define its own `/Resources /Font`). If a `Form` XObject produces only `" "` (empty text), skip appending it; otherwise append its extracted text. Multiple pages or repeated calls on the same page reset the per-page visited set so each call gets the full text. |
| `page.marked_content.actual_text` | `BDC << /ActualText ... >> ... EMC` | Yes | When `BDC` carries a property dictionary containing a non-empty `/ActualText` string `(...)`, hex string `<...>`, or array `[...]`, push an `ActualText` marker onto the marked-content stack. While an `ActualText` marker is active on the stack, suppress emitting underlying `Tj`/`TJ` text fragments, recording only the position `(currentX, currentY)` of the first suppressed text command. On matching `EMC`, emit the `/ActualText` value decoded through the active font at that recorded position. |
| `page.marked_content.reversed_chars` | `BMC /ReversedChars ... EMC` | No | On `/ReversedChars BMC`, flush buffered text fragments to the output list, start a fresh buffer, and push a `ReversedChars` flag. Inside `ReversedChars`, compute horizontal gap in the reversed direction (`prev_x - current_x`) and append positional whitespace after the fragment instead of before it. On matching `EMC`, reverse the Unicode scalar values (grapheme/code-point order) of each buffered fragment and flush them to the output list. |
| `page.inline_images` | `BI ... ID ... EI` | Yes | Identify inline image blocks where `BI` is followed by a valid image dictionary containing width (`/W` or `/Width`) and height (`/H` or `/Height`), `ID`, binary image payload, and `EI`. Ensure `BI` appearing inside a literal string `(...)` is NOT misclassified as an inline image. Exclude inline image binary data from text operator parsing. |
| `page.get_data_tm` | `Page::getDataTm(?array $dataCommands = null): array` | Yes | Walk positioning and text commands (`BT`, `ET`, `cm`, `q`, `Q`, `TL`, `Td`, `TD`, `Tm`, `T*`, `Tf`, `Tj`, `TJ`, `'`, `"`) maintaining the current transformation matrix `concatTm` (stacked by `q`/`Q`, initialized to `[1, 0, 0, 1, 0, 0]`), text matrix `Tm` (reset to identity on `BT`, multiplied with `concatTm` on `Tm`), text leading `Tl` (`TL` sets `Tl = leading * Tm[3]`, `TD` sets `Tl = -(ty * Tm[3])`), and coordinates `Tx`, `Ty` (`Td`/`TD` add `tx * Tm[0]` and `ty * Tm[3]`; `T*`, `'`, `"` subtract `Tl` from `Ty`). Pair each text-showing operator (`Tj`, `TJ`, `'`, `"`) with the corresponding text string from `getTextArray()`, emitting `[Tm_6, text]` (or `[Tm_6, text, fontId, fontSize]` for `Tj`/`TJ` when `dataTmFontInfoHasToBeIncluded` is `true`, defaulting `fontId = -1` and `fontSize = 1` before any `Tf`). |
| `page.get_text_xy` | `Page::getTextXY(?float $x, ?float $y, float $xError = 0, float $yError = 0): array` | Yes | Filter `getDataTm()` entries where `Tm[4]` (X) is in `[x - xError, x + xError]` (when `x` is provided) and `Tm[5]` (Y) is in `[y - yError, y + yError]` (when `y` is provided). If both `x` and `y` are `null`/`None`, return an empty list. Each matching entry returns `[Tm_6, text]`. |
| `page.get_page_number` | `Page::getPageNumber(): int` | No | Return the 0-based index of this page in `Document::getPages()`. |
| `page.extract_raw_and_commands` | `Page::extractRawData()`, `extractDecodedRawData()`, `getDataCommands()` | No | Expose structured parsed content-stream commands (`type`, `operator`, `operands`) at raw, font-decoded, and text-positioning-filtered stages. |
| `page.fpdf_compat` | `Page::isFpdf()` and helpers | No | Detect documents whose `Details['Producer']` starts with `"FPDF"` and provide FPDI/FPDF XObject page extraction helpers where applicable. |

#### Detailed Content Stream & Text-Extraction Rules (Observable Heuristics)

Implementers MUST reproduce the following observable text-extraction rules so extracted plain text matches the PHP conformance fixtures:

1. **Binary stream guard:** Before tokenizing a content stream, check the prefix of the stream prior to the first literal string `(` or inline image data marker `ID `. If that prefix contains invalid UTF-8 or non-printable binary control bytes (outside `0x09`, `0x0A`, `0x0D`, `0x20..=0x7E`, and valid UTF-8 multibyte sequences), treat the stream as binary and extract no text (`""` / `[]`).
2. **Command filtering:** Keep every PDF command inside `BT ... ET` text blocks. Outside `BT ... ET`, retain only state/structure operators relevant to text positioning and extraction: `q`, `Q`, `cm`, `Tf`, `Do`, `BMC`, `BDC`, `EMC`, `MP`, `DP`. Ignore unbalanced `Q` when the graphics state stack is empty.
3. **Default font:** Before any `Tf` operator is seen on a page, select the page's first font (if any), else the document's first font (if any), else a default empty font (which decodes via UTF-8 / Windows-1252 fallback). On `Tf /FontName size`: if `/FontName` resolves on the page, update both `current_font` and `current_font_size`; if `/FontName` does not resolve, keep the previous `current_font` and `current_font_size` unchanged (do not crash).
4. **Coordinate tracking for positional whitespace (`getText`):**
   - Maintain graphics matrix `cm` (updated by `cm`, saved/restored by `q`/`Q`, initially identity), text matrix `tm` (updated by `Tm`, reset to identity on `BT`), relative offset `td` (reset to `(0, 0)` on `BT`, incremented by `Td`/`TD` scaled by `tm`'s `(a, i)` and `(b, j)` components), and leading `tl` (reset to `0` on `BT`; `TL` sets `tl = -leading * (tm.b + tm.j)`; `TD` sets `tl = -ty * (tm.b + tm.j)`; `T*`, `'`, `"` reset `current_position.x = 0`, `td.x = 0`, and add `tl` to `td.y`).
   - Effective text position before drawing: `currentX = cm.x + tm.x + td.x`, `currentY = cm.y + tm.y + td.y`.
   - Scale factors: `factorX = -font_size * (tm.a + tm.i)`, `factorY = font_size * (tm.b + tm.j)`.
   - When positional whitespace is enabled (`getText`, NOT `getTextArray`) and a previous text fragment has been written (`current_position.x` is set):
     - **Line break:** If `|currentY - prevY| >= |factorY| / 4`, insert `"\n"`.
     - **Horizontal gap (same line):** Otherwise compute `dx = currentX - prevX` (or `prevX - currentX` inside `ReversedChars`). If `dx >= |factorX * 7|`, insert `"\t"`. Else if `dx >= |factorX * 2|`, insert `" "` (single space).
   - Strip embedded `\r` and `\n` characters from the decoded text fragment itself before emitting.
   - Deduplicate adjacent spaces: when prepending `" "`, strip a single trailing space from the previous fragment if present; collapse leading double spaces/tabs (`"  "`, `"\t "`, `" \t"`, `"\t\t"`) at the start of the combined whitespace+fragment to `" "`.
   - After writing a fragment of character length `L` (in Unicode scalar values), estimate the new cursor X position as `prevX = currentX - L * (factorX / 2)` (note `factorX` is negative for normal left-to-right text, so subtracting `L * factorX / 2` advances X to the right by `L * font_size * scale / 2`), and `prevY = currentY`.
5. **`TJ` array word-spacing heuristic (`Font::decodeText`):**
   - For a `TJ` array containing strings (`(...)` or `<...>`) and numeric kerning adjustments (`n`), compute threshold `font_space = font_space_limit * |factorX| / 4` (with `factorX` defaulting to `4.0` when `decodeText` is called directly, so `font_space = font_space_limit`, default `-50`).
   - Whenever a numeric adjustment `offset` satisfies `offset < font_space` (i.e. `offset - font_space < 0`, a sufficiently negative PDF kerning value moving the next glyph right), start a new word slot in the word list.
   - Decode each word slot through `Font::decodeContent()`, replace any `\t` inside a word with `" "`, remove interior word slots that consist solely of spaces (preserving leading and trailing space-only slots), and join the remaining words with a single space `" "` while collapsing boundary spaces so `"a "` + `"b"` becomes `"a b"` (not `"a  b"`), and `"a "` + `" b"` becomes `"a  b"`.

---

### 3.7 Fonts, Encodings & Text Decoding (`font.*`)

| Ability ID | PHP Equivalent | Core | Observable Behaviour |
| --- | --- | --- | --- |
| `font.metadata` | `Font::getName()`, `getType()`, `getDetails()` | Yes | `getName()` returns `/BaseFont` as a string or `"[Unknown]"` if absent. `getType()` returns `/Subtype` as a string (e.g. `"Type1"`, `"TrueType"`, `"Type0"`, `"Type3"`, `"CIDFontType0"`, `"CIDFontType2"`). `getDetails()` returns `Name`, `Type`, `Encoding` (name from `/Encoding` or its `/BaseEncoding`, defaulting to `"Ansi"` when absent), plus all font dictionary header details. |
| `font.tounicode_cmap` | `Font::loadTranslateTable()` | Yes | Parse `/ToUnicode` stream per ISO 32000-1 §9.10.3 and Adobe TN #5014: (1) `begincodespacerange ... endcodespacerange`: determine source byte width `from = max(1, len(hex_from) / 2)` and `to = max(1, len(hex_to) / 2)` from the first entry. (2) `beginbfchar ... endbfchar`: update `from` width from first entry; map each `<src>` to UTF-8 text formed by splitting `<dst>` into 4-hex-digit UTF-16BE code units (handling multi-code-unit ligatures like `"fi"`, `"10/11"`, and surrogate pairs). (3) `beginbfrange ... endbfrange`: support both `<from> <to> <dst_start>` (incrementing the final code unit across `from..=to`, keeping any preceding prefix code units fixed) and `<from> <to> [<dst1> <dst2> ...]`. Support multiple sections of each type in one CMap. *(Security cap on range span: see §4.3.)* |
| `font.encoding.standard_names` | Named `/Encoding` | Yes | When `/Encoding` is a direct Name: map `StandardEncoding` (ISO-8859-1 / Annex D), `MacRomanEncoding` (Mac OS Roman), and `WinAnsiEncoding` (Windows-1252 / CP1252) to UTF-8. Also support `ISOLatin1Encoding`, `ISOLatin9Encoding`, and `PDFDocEncoding` as base encodings in encoding dictionaries. |
| `font.encoding.differences` | `/Encoding << /BaseEncoding ... /Differences [...] >>` | Yes | Support encoding dictionaries both inline (`Header`) and indirect (with or without `/Type /Encoding`). Start from `/BaseEncoding`'s 256-entry byte-to-glyph-name table (defaulting to `StandardEncoding` if `/BaseEncoding` is empty, or if `/BaseEncoding` is present and valid). Apply `/Differences` array: each numeric entry sets the current byte code `c`; each subsequent Name entry maps `c` to that PostScript glyph name and increments `c`. Translate each byte via the resulting glyph name -> Unicode code point lookup (Adobe Glyph List / AGLFN). If a glyph name is unmapped, fall back to the raw byte value as Unicode scalar. |
| `font.decode_text` | `Font::decodeText(array $commands, float $fontFactor = 4)` | Yes | Decode an array of `Tj`/`TJ` string and kerning-number operands into UTF-8 text following the `TJ` spacing rule in §3.6.5, unescaping literal string escapes per ISO 32000-1 §7.3.4.2 (`\\`, `\(`, `\)`, `\n`, `\r`, `\t`, `\f`, `\b`, octal `\ddd`, and unrecognized `\c` -> `c`) or hex strings (`<...>`). Follow single-pass ISO 32000-1 §7.3.4.2 unescaping so `\\` always yields a literal `\` regardless of the following character (see ADR 0002 §7 for how this differs from PHP's sequential multi-pass unescaping when `\\` precedes a space or escape letter). |
| `font.decode_content` | `Font::decodeContent(string $text)` | Yes | Decoding precedence for a raw byte string after PDF string unescaping: (1) If bytes start with UTF-16BE BOM (`0xFE 0xFF`), decode directly as UTF-16BE to UTF-8. (2) Else if font has `/ToUnicode`, chunk input by `codespace_from_bytes` (1 or 2+ bytes) and translate each chunk via `translateChar(chunk, use_default = false)`. Because `use_default` is `false`, any unmapped code of any byte width passes through as its raw byte(s) (e.g. `0x5A` -> `'Z'`, `0x00 0x42` -> raw `0x00 0x42`) rather than `"?"` (or converts via `uchr` if single-byte on a `WinAnsiEncoding` encoding object). (3) Else if font has `/Encoding`: if encoding dictionary, translate byte-by-byte through the encoding's mapping + glyph table; if encoding name (`StandardEncoding`, `MacRomanEncoding`, `WinAnsiEncoding`), transcode to UTF-8; otherwise if not valid UTF-8, transcode from Windows-1252. (4) Else (no `ToUnicode` and no `Encoding`): if valid UTF-8 return as-is, else transcode from Windows-1252 to UTF-8. |
| `font.translate_char` | `Font::translateChar(string $char, bool $useDefault = true)` / `setTable()` | Yes | Convert raw byte sequence `$char` to big-endian integer code and look up in translation table. If absent (regardless of 1-byte or multi-byte code width): when `useDefault` is `true` (default for direct calls), return `"?"`; when `useDefault` is `false` (used by `decodeContent`), if single byte and font uses a `WinAnsiEncoding` encoding object convert via `uchr`, otherwise return the raw `$char` bytes unchanged. `setTable` overrides the font's code-to-UTF-8 map. |
| `font.string_helpers` | `decodeHexadecimal`, `decodeOctal`, `decodeEntities`, `decodeUnicode`, `uchr` | Yes | **Octal:** decode `\d`, `\dd`, `\ddd` (1–3 octal digits) to byte values without corrupting escaped `\\` backslashes, and unescape `\(`, `\)`, `\\`. **Entities:** decode `#XX` (two hex digits) in PDF names to raw bytes. **Hexadecimal:** decode `<...>` chunks (ignoring internal whitespace, skipping if input contains `<?xml`), optionally wrapping in `(...)` with escaped backslashes. **Unicode:** if prefixed by `0xFE 0xFF`, decode 16-bit big-endian units to UTF-8; else return unchanged. **uchr:** convert integer Unicode code point to UTF-8 (returning `"?"` for non-finite / out-of-range values). |
| `font.fallback_on_control_chars` | Alternate-font retry in `TJ`/`Tj` | No | During page text extraction, if decoding a `Tj`/`TJ` command with the active font yields NUL bytes or ASCII control characters in `0x00..=0x08`, `0x0E..=0x1F`, or `0x7F` (allowing whitespace `0x09..=0x0D`), iterate through the page's other fonts and adopt the first decode free of those control characters; if none succeeds, return the original decoded string. |
| `font.calculate_text_width` | `Font::calculateTextWidth(string $text, ?array &$missing)` | No | Invert the font's translation table (UTF-8 char -> character code), map codes in `[FirstChar..=LastChar]` to indices `0..` in `/Widths`, sum widths for each character in `$text`, and append any character lacking a width entry to `$missing`. Return `None`/`nil` if no character had a width, else the float sum. |
| `font.encoding.object` | `Encoding::translateChar`, `getDetails`, `__toString` | No | Standalone encoding dictionary representation: `translateChar(byte)` maps byte -> glyph name -> Unicode code point (`Option<u32>` / `*int`); `getDetails()` exposes `BaseEncoding` (default `"Ansi"`) and `Differences`. Raise `EncodingNotFound` when `/BaseEncoding` names an unknown encoding. |
| `font.pdf_doc_encoding` | `PDFDocEncoding::convertPDFDoc2UTF8()` | Yes | Convert a `PDFDocEncoding` byte string to UTF-8 per ISO 32000-1 Annex D Table D.2 (bytes `0x18..=0x1F` diacritics, `0x7F`/`0x9F`/`0xAD` undefined/empty, `0x80..=0x9E` punctuation/ligatures/Latin-extended, `0xA0` = `U+20AC` Euro, `0xA1..=0xFF` matching Latin-1 except `0xAD`). |

---

### 3.8 PDF Objects, Headers & Elements (`object.*`)

| Ability ID | PHP Equivalent | Core | Observable Behaviour |
| --- | --- | --- | --- |
| `object.header` | `Header` (`has`, `get`, `getElements`, `getDetails`, `parse`) | Yes | Ordered key-value dictionary (or indexed list for array-backed headers). `get(name)` resolves indirect references (`ElementXRef`) lazily via `Document::getObjectById()`, returning a missing sentinel if the key or target object does not exist. `getDetails(deep)` recursively converts values: nested `Header` (if `deep`), referenced `PDFObject` (with `deep = false` to prevent cycles), `ElementArray` (if `deep`), and scalar `Element`s as strings. |
| `object.pdf_object` | `PDFObject` + subtype factory | Yes | Holds a `Header` and optional decoded stream `content`. Factory specializes by `/Type` (and `/Subtype`): `Pages`, `Page`, `Encoding`, `Font` (and subtypes `Type0`, `Type1`, `TrueType`, `Type3`, `CIDFontType0`, `CIDFontType2`), `XObject/Form`, `XObject/Image`, else generic `PDFObject`. |
| `object.element.primitives` | `ElementName`, `ElementNumeric`, `ElementBoolean`, `ElementNull`, `ElementMissing` | Yes | Name objects strip leading `/` and decode `#XX` hex escapes. Numerics parse signed integers and reals as float/number. Booleans parse `true`/`false` (case-insensitive). `null` parses as `ElementNull` (string `"null"`). Missing entries return `ElementMissing` (empty string `""`, `equals` always `false`). |
| `object.element.strings` | `ElementString`, `ElementHexa` | Yes | Literal strings `(...)` handle balanced unescaped parentheses, single-pass ISO 32000-1 §7.3.4.2 backslash escapes (`\\`, `\(`, `\)`, `\n`, `\r`, `\t`, `\b`, `\f`, octal `\ddd`, unrecognized `\c` -> `c`), `#XX`, and UTF-16BE BOM (`0xFE 0xFF`). See ADR 0002 §7 regarding PHP's multi-pass unescaping of `\\ ` in `element-string-escapes`. Hex strings `<...>` ignore non-hex whitespace: if starting with `00` or `FEFF` (case-insensitive), decode as 16-bit big-endian UTF-16 code units (stripping leading `FEFF`); otherwise decode as single-byte pairs. Both try `ElementDate` parsing first when used as header values. |
| `object.element.date` | `ElementDate` | Yes | Parse PDF date strings `D:YYYY[MM[DD[HH[mm[SS[Z|±HH[']mm[']]]]]]]` (lengths 4, 6, 8, 10, 12, 14, 15, 17, 18, 19 after stripping apostrophes `'`), defaulting timezone to UTC when omitted; also support `M-D-YYYY[,] HH:MM:SS±HHMM`. Format by default as ISO 8601 (`YYYY-MM-DDTHH:MM:SS+HH:MM`, PHP `'c'` format). If the string after `D:` does not match a valid date, fall back to plain `ElementString`. |
| `object.element.containers` | `ElementArray`, `ElementStruct` | Yes | Arrays `[...]` hold ordered elements with lazy indirect-reference resolution; `getDetails(deep)` expands nested arrays, headers, and referenced objects (with `deep = false` on objects). Inline dictionaries `<< ... >>` parse into nested `Header` instances. |
| `object.element.xref` | `ElementXRef` | Yes | Indirect references `N G R` normalize to ID string `"N_G"`, resolve to `Document::getObjectById("N_G")`, stringify as `"#Obj#N_G"`, and support numeric equality against object number `N`. |

---

### 3.9 Error Behaviour Summary

All errors MUST be typed (`#[non_exhaustive]` error enum in Rust; sentinel errors and/or typed errors compatible with `errors.Is` / `errors.As` in Go) and MUST NOT panic on any byte sequence.

| Condition | Expected Error Category |
| --- | --- |
| Empty input (`len == 0`) | `EmptyPdf` |
| Missing `%PDF-` header | `MissingPdfHeader` |
| Missing `startxref` or invalid/out-of-bounds offset | `InvalidXref` |
| Missing `trailer` dictionary after classic `xref` | `MissingTrailer` |
| Trailer contains `/Encrypt` and `ignore_encryption == false` | `EncryptedPdf` |
| No indirect objects extracted | `EmptyObjectList` |
| `Document::getPages()` finds no Catalog, Pages, or Page objects | `MissingCatalog` |
| Unimplemented filter invoked directly (`CCITTFaxDecode`, `JBIG2Decode`, `DCTDecode`, `JPXDecode`, `Crypt`) | `UnsupportedFilter` |
| Corrupt stream filter input (when not ignored or when invoked directly) | `FilterDecode` |
| Unknown PNG predictor filter byte in XRef stream | `InvalidXref` / `FilterDecode` |
| Unknown `/BaseEncoding` name | `EncodingNotFound` |
| Malformed inline dictionary passed to `parseDictionary` | `InvalidDictionary` |
| Security limit exceeded (per-stream decode cap, per-document decode cap, object count cap, xref count cap, bfrange span cap, XMP size/depth cap) | `LimitExceeded` (with limit kind) |
| I/O failure in `parse_file` | `Io` |

---

## 4. Security Requirements for Implementers

PDF files come from untrusted external uploads and third-party generators. Both packages set `security_sensitive = true` in `kit.toml` and MUST enforce defence-in-depth limits without panicking, hanging, or exhausting stack/heap memory. See `design/threat-model.md` and `design/decisions/0002-security-limits-and-defaults.md` for full rationale.

### 4.1 Decompression-Bomb & Memory Caps

1. **Per-stream decode limit (`decode_memory_limit`):**
   - MUST be enforced **incrementally during decompression** for `FlateDecode`, `LZWDecode`, and `RunLengthDecode`, and checked on output size for `ASCIIHexDecode` and `ASCII85Decode`. Never decompress an entire stream into an unbounded buffer and check the size afterwards.
   - Default in our packages: **64 MiB per stream** (configurable; callers may raise, lower, or explicitly disable for trusted local files if they opt in).
   - Never write temporary files to disk during decompression (keep fallback raw DEFLATE decompression purely in memory).
2. **Per-document total decoded memory cap (`max_total_decoded_bytes`):**
   - Maintain a cumulative byte counter across all streams decoded during a single `parse` call so thousands of small compressed streams cannot bypass the per-stream limit.
   - Default: **256 MiB per document** (configurable).
3. **Input size bound (`max_input_bytes`):**
   - Optional configurable cap on raw input PDF size (default e.g. **256 MiB**).
4. **Image content discarding (`retain_image_content`):**
   - When `retain_image_content` is `false`, skip copying and decoding `/Type /XObject /Subtype /Image` stream bytes completely.

### 4.2 Recursion Depth & Cyclic Reference Guards

1. **Container nesting depth (`max_nesting_depth`):**
   - Bound nesting of arrays `[...]` and dictionaries `<< ... >>` (default **5000** for PHP parity or a tighter safe default such as **512** — see ADR 0002; must be safe against native thread stack overflow, preferring an explicit heap stack or a stack-safe depth bound).
   - Do **not** recurse when skipping PDF comments (`%...`) — advance iteratively in a loop so consecutive comment lines cannot overflow the call stack.
2. **Cyclic `/Prev` xref chains:**
   - Track visited byte offsets in a `HashSet`/`map[int]struct{}` and cap the total number of xref sections followed (default **1024**).
3. **Cyclic indirect references:**
   - Guard indirect reference resolution during stream `/Filter` or `/Length` lookup, `Header::getDetails`, `ElementArray::getDetails`, and font `/DescendantFonts` traversal with a visited object-ID set and a maximum indirection depth (default **64**).
4. **Cyclic `/Pages` trees:**
   - Track ancestor `/Pages` object IDs in a single shared path set (insert on entry, remove on exit — $O(\text{depth})$ memory, never copying the set per level) and cap total tree traversal depth (default **1024** or iterative traversal) and total collected page count.
5. **Cyclic and DAG-amplifying Form XObjects (`Do`):**
   - Maintain the per-page visited XObject set as local execution state (NEVER global static mutable state, so concurrent parsing across threads/goroutines is race-free). Each XObject contributes its text at most once per page, stopping both cycles (`A -> A`, `A -> B -> A`) and exponential diamond DAGs (`2^N` invocations).

### 4.3 Structural & Parsing Count Caps

1. **XRef and object count caps:**
   - Cap total cross-reference entries (`max_xref_entries`, default **1,000,000**) and total parsed indirect objects including those expanded from `/ObjStm` (`max_objects`, default **500,000**).
2. **Object stream (`/ObjStm`) bounds:**
   - Validate `/First` and `/N` against decoded stream length; cap objects extracted from a single object stream; reject negative or out-of-range offsets without slicing panics.
3. **`ToUnicode` CMap `bfrange` span cap:**
   - Reject or cap any single `beginbfrange` entry whose range `char_to - char_from` exceeds **65,536** (and cap total CMap entries per font at **131,072**) so a crafted range like `<00000000> <FFFFFFFF> <0000>` cannot trigger a multi-billion iteration loop or OOM.
4. **XMP XML bounds:**
   - Parse XMP with a safe XML reader that disables external entities / DTD expansion (no XXE, no billion-laughs entity expansion), caps XMP stream size (default **4 MiB**), caps XML nesting depth (default **128**), and caps total extracted property nodes (default **10,000**).
5. **No sentinel-collision string unescaping:**
   - Implement literal-string and octal unescaping with a single-pass state-machine scanner (never placeholder-replacement tricks that can collide with user text).
6. **Panic-free malformed input handling:**
   - Never use unchecked byte/slice indexing, unchecked integer casts/shifts, or `unwrap`/`expect` in library code. Handle truncated streams, missing `endobj`/`endstream`, non-UTF-8 bytes, invalid surrogate pairs, huge numeric literals, NaN/Inf floats, and odd-length hex/UTF-16BE inputs cleanly.

### 4.4 Mandatory Fuzzing Targets

Both repositories MUST ship committed fuzz targets (with seed corpora built from synthetic PDFs) covering every untrusted-input parser before release:

1. **`fuzz_parse_content`** (Rust `cargo-fuzz` / Go `FuzzParseContent`): feeds arbitrary bytes into `Parser::parse_content` and, on `Ok(doc)`, exercises `doc.get_text()`, `doc.get_details()`, and `page.get_data_tm()` under tight security limits (e.g. 1 MiB stream cap, 4 MiB total cap).
2. **`fuzz_filters`** (`FuzzFilters`): feeds arbitrary bytes into all 5 stream decoders (`FlateDecode`, `LZWDecode`, `ASCIIHexDecode`, `ASCII85Decode`, `RunLengthDecode`) with a bounded decode memory limit.
3. **`fuzz_cmap_and_xmp`** (`FuzzCMapAndXMP`): feeds arbitrary bytes into the `ToUnicode` CMap parser and the XMP metadata parser.

---

## 5. Idiomatic Language Architecture Guidance

### 5.1 Rust (`laravel-rust-pdf-parser`)

- **Two-crate workspace** (released in lockstep at the same version):
  - `laravel-rust-pdf-parser-core` (`crates/laravel-rust-pdf-parser-core`): framework-free pure-Rust PDF parser. `#![forbid(unsafe_code)]`, `#![deny(missing_docs)]`, `clippy::unwrap_used` and `clippy::expect_used` denied, edition 2024, MSRV 1.99, `license = "MIT"` (or `MIT AND BSD-3-Clause` if bundling AGLFN data — see ADR 0001). Minimal dependencies (e.g. pure-Rust `flate2` / `miniz_oxide` for zlib/deflate, `quick-xml` or a lightweight safe XML parser for XMP).
  - `laravel-rust-pdf-parser` (`crates/laravel-rust-pdf-parser`): thin Laravel for Rust adapter depending on `laravel-rust-pdf-parser-core` and `laravel-rust = { version = "0.3", default-features = false }`, re-exporting core types and providing `PdfParserServiceProvider` (registering a configured `Parser` from Laravel config keys such as `pdf_parser.decode_memory_limit`, `pdf_parser.retain_image_content`, `pdf_parser.font_space_limit`, etc.).
- **API design for SemVer safety:**
  - `Config` builder with `Default`, non-exhaustive error enum `PdfError`, `Parser`, `Document`, `Page`, `Font`, `Encoding`, `PdfObject`, `Header`, `Element` (non-exhaustive), `TextMatrixEntry`.
  - Every public item's rustdoc names its PHP equivalent (e.g., `PHP: Document::getText()`).

### 5.2 Go (`laravel-go-pdf-parser`)

- **Single module** `github.com/bowerbird-si/laravel-go-pdf-parser` (package `pdfparser`), zero external dependencies beyond the Go standard library (`compress/zlib`, `compress/flate`, `encoding/xml`, `io`, etc.) for the core, plus optional thin Laravel for Go adapter package if/when framework config binding is added.
- **API design for SemVer safety:**
  - Functional options (`WithFontSpaceLimit`, `WithHorizontalOffset`, `WithRetainImageContent`, `WithDecodeMemoryLimit`, `WithMaxTotalDecodedBytes`, `WithMaxNestingDepth`, `WithDataTmFontInfo`, `WithIgnoreEncryption`, `WithIgnoreFilterDecodingErrors`, `WithIgnoreMissingFilterDecoders`) or an option struct with safe defaults.
  - Exported sentinel errors (`ErrEmptyPDF`, `ErrMissingPDFHeader`, `ErrInvalidXRef`, `ErrMissingTrailer`, `ErrEncryptedPDF`, `ErrEmptyObjectList`, `ErrMissingCatalog`, `ErrUnsupportedFilter`, `ErrFilterDecode`, `ErrEncodingNotFound`, `ErrInvalidDictionary`, `ErrLimitExceeded`) usable with `errors.Is`.
  - Go doc comments on every exported symbol naming the PHP equivalent, plus runnable `Example*` tests.

---

## 6. Black-Box PHP Conformance Fixtures

`laravel-rust-pdf-parser` owns the shared PHP parity fixtures in `conformance/fixtures/`. `laravel-go-pdf-parser` pins the owner's commit and syncs them via `scripts/kit parity sync` into `testdata/conformance/`.

- **Synthetic PDFs only:** `conformance/php/build_pdfs.php` constructs every test PDF programmatically from hand-assembled minimal PDF objects (header, objects, streams, xref tables, xref streams, object streams, fonts, ToUnicode CMaps, Differences arrays, XMP packets, Form XObjects, inline images, and malformed/edge-case inputs). No upstream test PDFs or external documents are ever used.
- **Oracle execution:** `conformance/php/generate.php` runs `smalot/pdfparser` `v2.15.0` exclusively through its public API inside the pinned PHP 8.4 FrankenPHP Docker image (`[environment] image` in `parity.toml`) and writes deterministic JSON fixtures to `conformance/fixtures/`.
- **Fixture format (`format_version: 1`):**
  - `conformance/fixtures/manifest.json`: `format_version`, `generated_by` (`format_version`, `generator`, `php`, `packages`, `extensions`), `files` (case count per fixture group), and `total_cases`.
  - Group files (`document.json`, `page_text.json`, `layout_tm.json`, `fonts_encodings.json`, `metadata.json`, `xref_objects.json`, `filters.json`, `config_errors.json`): each contains `generated_by`, `group`, and `cases` where each case has `id`, `ability`, `op`, `pdf` (name of synthetic PDF in `conformance/fixtures/pdfs/` or inline base64/text input for unit ops like filters/elements), `config` (optional config overrides), `expected` (status `ok`/`error` + observable value), and `notes`.
  - Synthetic PDFs themselves are generated deterministically by `conformance/generate.sh` into `conformance/fixtures/pdfs/` so both Rust and Go tests can load the exact binary PDF bytes alongside their expected outputs.
- **Fixture count rule:** `[fixtures] count` in `parity.toml` equals `total_cases` in `conformance/fixtures/manifest.json` (the sum of case entries across all group JSON files).

---

## 7. Session and Handover Log

| Role | Date | Scope and boundary |
| --- | --- | --- |
| Spec writer (Rust + Go, fixture owner) | 2026-12-15 | Read `smalot/pdfparser` `v2.15.0` (`5554d3d8e075332e591b6f16923ebc8bc0823e07`) source, docs, and tests to inventory all 71 public abilities; wrote this no-code behaviour specification, `design/threat-model.md`, `design/decisions/`, `parity.toml`, the synthetic PDF generator, and the black-box PHP conformance fixture generator; generated fixtures in the pinned PHP 8.4 image; deleted the local upstream checkout. Wrote no implementation code in any language. |
| Spec handover | 2026-12-15 | Clarified literal-string `\\` single-pass unescaping (ISO 32000-1 §7.3.4.2 vs PHP multi-pass fixtures), `ToUnicode` unmapped code fallback (`use_default = false` raw-byte passthrough vs direct `use_default = true` `"?"`), and empty XMP leaf omission vs empty container `""` collapse in §3.5, §3.7, §3.8, and ADR 0002. |
| Go implementer (`laravel-go-pdf-parser`) | 2026-12-15 | Session `08e9fbdb-a8f4-432a-824b-7b726b60fde3`; started 2026-12-15; did not read the upstream `smalot/pdfparser` source, tests, or assets. Implemented exclusively from `design/SPEC.md`, `design/threat-model.md`, `design/decisions/`, public standards (ISO 32000-1, Adobe TN #5014/#5411, RFC 1950/1951/2083, ISO/IEC 8859-1/15, ISO 16684-1), and the black-box PHP conformance fixtures. |
