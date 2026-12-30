package pdfparser

import (
	"errors"
	"fmt"
)

// Sentinel errors returned by the PDF parser and its components.
// Callers should test for these with [errors.Is].
var (
	// ErrEmptyPDF indicates an empty input byte slice or stream.
	// PHP equivalent: Smalot\PdfParser\Exception\EmptyPdfException.
	ErrEmptyPDF = errors.New("pdfparser: empty PDF data")

	// ErrMissingPDFHeader indicates input without a "%PDF-" file header.
	// PHP equivalent: Smalot\PdfParser\Exception\MissingPdfHeaderException.
	ErrMissingPDFHeader = errors.New("pdfparser: missing %PDF- header")

	// ErrInvalidXRef indicates a missing, malformed, cyclic, or out-of-bounds
	// cross-reference table or cross-reference stream.
	ErrInvalidXRef = errors.New("pdfparser: invalid cross-reference table or stream")

	// ErrMissingTrailer indicates a classic xref table without a following trailer dictionary.
	ErrMissingTrailer = errors.New("pdfparser: missing trailer dictionary")

	// ErrEncryptedPDF indicates a trailer with an /Encrypt entry when IgnoreEncryption is false.
	// PHP equivalent: secured PDF Exception in Parser::parseContent.
	ErrEncryptedPDF = errors.New("pdfparser: encrypted PDF files are not supported")

	// ErrEmptyObjectList indicates that no indirect objects were extracted from the PDF.
	ErrEmptyObjectList = errors.New("pdfparser: no indirect objects found")

	// ErrMissingCatalog indicates that Document.Pages found no Catalog, Pages, or Page objects.
	// PHP equivalent: Smalot\PdfParser\Exception\MissingCatalogException.
	ErrMissingCatalog = errors.New("pdfparser: missing catalog")

	// ErrUnsupportedFilter indicates an unimplemented PDF stream filter such as DCTDecode or Crypt.
	// PHP equivalent: Smalot\PdfParser\Exception\NotImplementedException.
	ErrUnsupportedFilter = errors.New("pdfparser: unsupported stream filter")

	// ErrFilterDecode indicates corrupt or invalid data supplied to a stream filter decoder.
	ErrFilterDecode = errors.New("pdfparser: stream filter decoding failed")

	// ErrEncodingNotFound indicates an unknown /BaseEncoding name on an Encoding dictionary.
	// PHP equivalent: Smalot\PdfParser\Exception\EncodingNotFoundException.
	ErrEncodingNotFound = errors.New("pdfparser: encoding not found")

	// ErrInvalidDictionary indicates malformed PDF dictionary syntax.
	ErrInvalidDictionary = errors.New("pdfparser: invalid dictionary syntax")

	// ErrLimitExceeded indicates that a configured resource or security limit was exceeded.
	ErrLimitExceeded = errors.New("pdfparser: security limit exceeded")

	// ErrInvalidOption indicates an invalid configuration or option value.
	ErrInvalidOption = errors.New("pdfparser: invalid option")

	// ErrIO indicates a file or reader I/O failure.
	ErrIO = errors.New("pdfparser: I/O error")
)

// LimitKind identifies which security or resource limit was exceeded.
type LimitKind string

// LimitFilters caps the number of filter stages.
const LimitFilters LimitKind = "max_filters"

// LimitValues counts parsed object values.
const LimitValues LimitKind = "max_values"

// LimitTextBytes counts UTF-8 output.
const LimitTextBytes LimitKind = "max_text_bytes"

// LimitForms counts form uses.
const LimitForms LimitKind = "max_forms"

// LimitKind values reported in [LimitError].
const (
	LimitInputBytes        LimitKind = "max_input_bytes"
	LimitDecodeMemory      LimitKind = "decode_memory_limit"
	LimitTotalDecodedBytes LimitKind = "max_total_decoded_bytes"
	LimitXRefEntries       LimitKind = "max_xref_entries"
	LimitXRefSections      LimitKind = "max_xref_sections"
	LimitObjects           LimitKind = "max_objects"
	LimitIndirectionDepth  LimitKind = "max_indirection_depth"
	LimitPageTreeDepth     LimitKind = "max_page_tree_depth"
	LimitCMapTargetBytes   LimitKind = "cmap_target_bytes"
	LimitPages             LimitKind = "max_pages"
	LimitBFRangeSpan       LimitKind = "max_bfrange_span"
	LimitCMapEntries       LimitKind = "max_cmap_entries"
	LimitXMPBytes          LimitKind = "max_xmp_bytes"
	LimitXMPDepth          LimitKind = "max_xmp_depth"
	LimitXMPNodes          LimitKind = "max_xmp_nodes"
)

// LimitError provides structured detail when a security limit is exceeded.
// It unwraps to [ErrLimitExceeded].
type LimitError struct {
	Kind   LimitKind
	Limit  int64
	Actual int64
}

// Error formats the limit violation message.
func (e *LimitError) Error() string {
	if e.Actual > 0 {
		return fmt.Sprintf("pdfparser: %s limit exceeded (limit %d, got %d)", e.Kind, e.Limit, e.Actual)
	}
	return fmt.Sprintf("pdfparser: %s limit exceeded (limit %d)", e.Kind, e.Limit)
}

// Unwrap returns [ErrLimitExceeded] for [errors.Is] matching.
func (e *LimitError) Unwrap() error {
	return ErrLimitExceeded
}

// FilterError provides structured detail when a stream filter fails or is unsupported.
// It unwraps to [ErrUnsupportedFilter] or [ErrFilterDecode] (and [ErrLimitExceeded] when applicable).
type FilterError struct {
	Filter string
	Reason string
	Err    error
}

// Error formats the filter error message.
func (e *FilterError) Error() string {
	if e.Reason != "" {
		return fmt.Sprintf("pdfparser: filter %s: %s", e.Filter, e.Reason)
	}
	if e.Err != nil {
		return fmt.Sprintf("pdfparser: filter %s: %v", e.Filter, e.Err)
	}
	return fmt.Sprintf("pdfparser: filter %s failed", e.Filter)
}

// Unwrap returns the underlying sentinel or wrapped error.
func (e *FilterError) Unwrap() error {
	return e.Err
}

// LimitContentReferences counts page content references.
const LimitContentReferences LimitKind = "max_content_references"

// LimitFonts counts inline and indirect fonts per document.
const LimitFonts LimitKind = "max_fonts"

// LimitTotalXMPNodes counts XMP nodes across all packets per document.
const LimitTotalXMPNodes LimitKind = "max_total_xmp_nodes"

// LimitScanBytes counts content bytes scanned.
const LimitScanBytes LimitKind = "max_scan_bytes"

// LimitInlineBytes counts inline image header and unsuccessful search bytes.
const LimitInlineBytes LimitKind = "max_inline_bytes"

// LimitTextDecodeBytes identifies the text decode bytes limit.
const LimitTextDecodeBytes LimitKind = "max_text_decode_bytes"

// LimitPageTokens identifies the page tokens limit.
const LimitPageTokens LimitKind = "max_page_tokens"

// LimitTotalTokens identifies the total tokens limit.
const LimitTotalTokens LimitKind = "max_total_tokens"

// LimitXRefScanBytes identifies the xref scan bytes limit.
const LimitXRefScanBytes LimitKind = "max_xref_scan_bytes"
