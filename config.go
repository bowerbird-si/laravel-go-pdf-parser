package pdfparser

import "fmt"

// Default security and parser limits.
const (
	// DefaultFontSpaceLimit is the default TJ kerning threshold in thousandths of a text-space unit.
	// PHP equivalent: Config::fontSpaceLimit (-50).
	DefaultFontSpaceLimit = -50

	// DefaultHorizontalOffset is the default horizontal offset separator.
	// PHP equivalent: Config::horizontalOffset (" ").
	DefaultHorizontalOffset = " "

	// DefaultPDFWhitespaces is the ISO 32000-1 Table 1 PDF white-space byte set.
	// PHP equivalent: Config::pdfWhitespaces.
	DefaultPDFWhitespaces = "\x00\t\n\f\r "

	// DefaultPDFWhitespacesRegex is the regex character class for PDF white-space bytes.
	// PHP equivalent: Config::pdfWhitespacesRegex.
	DefaultPDFWhitespacesRegex = `[\0\t\n\f\r ]`

	// DefaultDecodeMemoryLimit is the default per-stream decompressed byte cap (32 MiB).
	// PHP defaults to 0 (unlimited); this package enforces 32 MiB by default for safety.
	DefaultDecodeMemoryLimit int64 = 32 * 1024 * 1024

	// DefaultMaxTotalDecodedBytes is the default cumulative per-document decompressed byte cap (128 MiB).
	DefaultMaxTotalDecodedBytes int64 = 128 * 1024 * 1024

	// DefaultMaxInputBytes is the default raw PDF input size cap (128 MiB).
	DefaultMaxInputBytes int64 = 128 * 1024 * 1024

	// DefaultMaxNestingDepth is the default container nesting depth limit.
	// PHP equivalent: Config::maxNestingDepth (5000).
	DefaultMaxNestingDepth = 5000

	// DefaultMaxXRefEntries caps the total number of cross-reference entries parsed.
	DefaultMaxXRefEntries = 1_000_000

	// DefaultMaxObjects caps the total number of indirect objects extracted (including from ObjStm).
	DefaultMaxObjects = 150_000

	// DefaultMaxXRefSections caps the number of /Prev cross-reference sections followed.
	DefaultMaxXRefSections = 1024

	// DefaultMaxIndirectionDepth caps indirect reference resolution depth.
	DefaultMaxIndirectionDepth = 64

	// DefaultMaxPageTreeDepth caps /Pages tree traversal depth.
	DefaultMaxPageTreeDepth = 1024

	// DefaultMaxPages caps the total number of pages collected from a document.
	DefaultMaxPages = 100_000

	// DefaultMaxBFRangeSpan caps the span of any single beginbfrange entry in a ToUnicode CMap.
	DefaultMaxBFRangeSpan = 65_536

	// DefaultMaxCMapEntries caps the total number of character mappings loaded across the document.
	DefaultMaxCMapEntries = 524_288

	// DefaultMaxXMPBytes caps the size of an XMP metadata XML packet (4 MiB).
	DefaultMaxXMPBytes int64 = 4 * 1024 * 1024

	// DefaultMaxXMPDepth caps the XML element nesting depth in an XMP metadata packet.
	DefaultMaxXMPDepth = 128

	// DefaultMaxXMPNodes caps the total metadata nodes extracted from an XMP packet.
	DefaultMaxXMPNodes = 10_000
)

// Config holds parser, extraction, and security limit settings.
// Start from [DefaultConfig] or configure a [Parser] with functional [Option] values.
// PHP equivalent: Smalot\PdfParser\Config and Parser::__construct($cfg, $config).
type Config struct {
	// MaxContentReferences limits page content references.
	MaxContentReferences int
	// MaxTextDecodeBytes limits input and output across text decoding attempts.
	MaxTextDecodeBytes int
	// MaxFonts limits inline and indirect fonts per document.
	MaxFonts int
	// MaxTotalXMPNodes limits XMP nodes across all packets per document.
	MaxTotalXMPNodes int
	// MaxScanBytes limits content bytes scanned.
	MaxScanBytes int
	// MaxInlineBytes limits inline image header and unsuccessful search bytes.
	MaxInlineBytes int
	// MaxForms limits form visits.
	MaxForms int
	// MaxTotalTokens limits content tokens per document text call.
	MaxTotalTokens int
	// MaxPageTokens limits content tokens per page.
	MaxPageTokens int
	// MaxValues limits object values during parsing.
	MaxValues int
	counter   *workBudget
	// DefaultConfig distinguishes an explicit zero byte cap from an omitted limit.
	initialized bool

	// FontSpaceLimit is the TJ kerning threshold for inserting a word space (default -50).
	// PHP equivalent: Config::getFontSpaceLimit() / setFontSpaceLimit().
	FontSpaceLimit int

	// HorizontalOffset is the horizontal offset string (default " ").
	// PHP equivalent: Config::getHorizontalOffset() / setHorizontalOffset().
	HorizontalOffset string

	// PDFWhitespaces lists bytes treated as PDF white-space (default "\x00\t\n\f\r ").
	// PHP equivalent: Config::getPdfWhitespaces() / setPdfWhitespaces().
	PDFWhitespaces string

	// PDFWhitespacesRegex is the regex representation of PDF white-space bytes.
	// PHP equivalent: Config::getPdfWhitespacesRegex() / setPdfWhitespacesRegex().
	PDFWhitespacesRegex string

	// RetainImageContent controls whether /Type /XObject /Subtype /Image stream bytes
	// are retained in memory (default true).
	// PHP equivalent: Config::getRetainImageContent() / setRetainImageContent().
	RetainImageContent bool

	// DecodeMemoryLimit caps decompressed output bytes for a single stream.
	// Defaults to 32 MiB (DefaultDecodeMemoryLimit). Must be positive.
	// PHP equivalent: Config::getDecodeMemoryLimit() / setDecodeMemoryLimit().
	DecodeMemoryLimit int64

	// MaxTotalDecodedBytes caps cumulative decompressed bytes across all streams in a document.
	// Defaults to 128 MiB (DefaultMaxTotalDecodedBytes). Must be positive.
	MaxTotalDecodedBytes int64

	// MaxInputBytes caps the raw input PDF byte length.
	// Defaults to 128 MiB (DefaultMaxInputBytes). Must be positive.
	MaxInputBytes int64

	// MaxNestingDepth caps nested array [...] and dictionary << ... >> depth (default 5000).
	// Containers deeper than this limit are skipped cleanly and returned empty.
	// PHP equivalent: Config::getMaxNestingDepth() / setMaxNestingDepth().
	MaxNestingDepth int

	// DataTmFontInfo appends active font ID and font size to Page.DataTm entries (default false).
	// PHP equivalent: Config::getDataTmFontInfoHasToBeIncluded() / setDataTmFontInfoHasToBeIncluded().
	DataTmFontInfo bool

	// IgnoreEncryption allows parsing PDFs whose trailer has an /Encrypt entry (default false).
	// PHP equivalent: Config::getIgnoreEncryption() / setIgnoreEncryption().
	IgnoreEncryption bool

	// IgnoreFilterDecodingErrors swallows filter decode errors during document parsing (default true).
	// PHP equivalent: Parser::__construct(['ignore_filter_decoding_errors' => bool]).
	IgnoreFilterDecodingErrors bool

	// IgnoreMissingFilterDecoders skips unsupported stream filters during document parsing (default true).
	// PHP equivalent: Parser::__construct(['ignore_missing_filter_decoders' => bool]).
	IgnoreMissingFilterDecoders bool

	// Security structural limits (default to DefaultMax* constants; must be positive).
	MaxXRefEntries      int
	MaxObjects          int
	MaxXRefSections     int
	MaxIndirectionDepth int
	MaxPageTreeDepth    int
	MaxPages            int
	MaxBFRangeSpan      int
	MaxCMapEntries      int
	MaxXMPBytes         int64
	MaxXMPDepth         int
	MaxXMPNodes         int
}

// DefaultConfig returns a [Config] populated with safe defaults.
// PHP equivalent: new Smalot\PdfParser\Config() (with bounded default DecodeMemoryLimit).
func DefaultConfig() Config {
	return Config{
		initialized:                 true,
		FontSpaceLimit:              DefaultFontSpaceLimit,
		HorizontalOffset:            DefaultHorizontalOffset,
		PDFWhitespaces:              DefaultPDFWhitespaces,
		PDFWhitespacesRegex:         DefaultPDFWhitespacesRegex,
		RetainImageContent:          true,
		DecodeMemoryLimit:           DefaultDecodeMemoryLimit,
		MaxTotalDecodedBytes:        DefaultMaxTotalDecodedBytes,
		MaxInputBytes:               DefaultMaxInputBytes,
		MaxNestingDepth:             DefaultMaxNestingDepth,
		DataTmFontInfo:              false,
		IgnoreEncryption:            false,
		IgnoreFilterDecodingErrors:  true,
		IgnoreMissingFilterDecoders: true,
		MaxXRefEntries:              DefaultMaxXRefEntries,
		MaxObjects:                  DefaultMaxObjects,
		MaxXRefSections:             DefaultMaxXRefSections,
		MaxIndirectionDepth:         DefaultMaxIndirectionDepth,
		MaxPageTreeDepth:            DefaultMaxPageTreeDepth,
		MaxValues:                   objectLimit,
		MaxPageTokens:               1_000_000,
		MaxContentReferences:        1_000_000,
		MaxTextDecodeBytes:          128 << 20,
		MaxFonts:                    20_000,
		MaxTotalXMPNodes:            100_000,
		MaxScanBytes:                268_435_456,
		MaxInlineBytes:              33_554_432,
		MaxForms:                    100_000,
		MaxTotalTokens:              14_000_000,
		MaxPages:                    DefaultMaxPages,
		MaxBFRangeSpan:              DefaultMaxBFRangeSpan,
		MaxCMapEntries:              DefaultMaxCMapEntries,
		MaxXMPBytes:                 DefaultMaxXMPBytes,
		MaxXMPDepth:                 DefaultMaxXMPDepth,
		MaxXMPNodes:                 DefaultMaxXMPNodes,
	}
}

// Validate checks that all numeric limits in c are positive.
func (c Config) Validate() error {
	if c.DecodeMemoryLimit <= 0 {
		return fmt.Errorf("%w: decode_memory_limit must be positive", ErrInvalidOption)
	}
	if c.MaxTotalDecodedBytes <= 0 {
		return fmt.Errorf("%w: max_total_decoded_bytes must be positive", ErrInvalidOption)
	}
	if c.MaxInputBytes <= 0 {
		return fmt.Errorf("%w: max_input_bytes must be positive", ErrInvalidOption)
	}
	if c.MaxNestingDepth <= 0 {
		return fmt.Errorf("%w: max_nesting_depth must be positive", ErrInvalidOption)
	}
	if c.MaxXRefEntries <= 0 {
		return fmt.Errorf("%w: max_xref_entries must be positive", ErrInvalidOption)
	}
	if c.MaxObjects <= 0 {
		return fmt.Errorf("%w: max_objects must be positive", ErrInvalidOption)
	}
	if c.MaxXRefSections <= 0 {
		return fmt.Errorf("%w: max_xref_sections must be positive", ErrInvalidOption)
	}
	if c.MaxIndirectionDepth <= 0 {
		return fmt.Errorf("%w: max_indirection_depth must be positive", ErrInvalidOption)
	}
	if c.MaxPageTreeDepth <= 0 {
		return fmt.Errorf("%w: max_page_tree_depth must be positive", ErrInvalidOption)
	}
	if c.MaxValues <= 0 {
		return fmt.Errorf("%w: MaxValues must be positive", ErrInvalidOption)
	}
	if c.MaxPageTokens <= 0 {
		return fmt.Errorf("%w: MaxPageTokens must be positive", ErrInvalidOption)
	}
	if c.MaxContentReferences <= 0 {
		return fmt.Errorf("%w: MaxContentReferences must be positive", ErrInvalidOption)
	}
	if c.MaxTextDecodeBytes <= 0 {
		return fmt.Errorf("%w: MaxTextDecodeBytes must be positive", ErrInvalidOption)
	}
	if c.MaxFonts <= 0 {
		return fmt.Errorf("%w: MaxFonts must be positive", ErrInvalidOption)
	}
	if c.MaxTotalXMPNodes <= 0 {
		return fmt.Errorf("%w: MaxTotalXMPNodes must be positive", ErrInvalidOption)
	}
	if c.MaxScanBytes <= 0 {
		return fmt.Errorf("%w: MaxScanBytes must be positive", ErrInvalidOption)
	}
	if c.MaxInlineBytes <= 0 {
		return fmt.Errorf("%w: MaxInlineBytes must be positive", ErrInvalidOption)
	}
	if c.MaxForms <= 0 {
		return fmt.Errorf("%w: MaxForms must be positive", ErrInvalidOption)
	}
	if c.MaxTotalTokens <= 0 {
		return fmt.Errorf("%w: MaxTotalTokens must be positive", ErrInvalidOption)
	}
	if c.MaxPages <= 0 {
		return fmt.Errorf("%w: max_pages must be positive", ErrInvalidOption)
	}
	if c.MaxBFRangeSpan <= 0 {
		return fmt.Errorf("%w: max_bfrange_span must be positive", ErrInvalidOption)
	}
	if c.MaxCMapEntries <= 0 {
		return fmt.Errorf("%w: max_cmap_entries must be positive", ErrInvalidOption)
	}
	if c.MaxXMPBytes <= 0 {
		return fmt.Errorf("%w: max_xmp_bytes must be positive", ErrInvalidOption)
	}
	if c.MaxXMPDepth <= 0 {
		return fmt.Errorf("%w: max_xmp_depth must be positive", ErrInvalidOption)
	}
	if c.MaxXMPNodes <= 0 {
		return fmt.Errorf("%w: max_xmp_nodes must be positive", ErrInvalidOption)
	}
	return nil
}

// Option configures a [Parser] or [Document].
type Option interface {
	apply(*Config) error
}

type optionFunc func(*Config) error

func (f optionFunc) apply(c *Config) error { return f(c) }

func applyOptions(base Config, opts []Option) (Config, error) {
	cfg := base
	for _, opt := range opts {
		if opt == nil {
			return Config{}, fmt.Errorf("%w: nil option", ErrInvalidOption)
		}
		if err := opt.apply(&cfg); err != nil {
			return Config{}, err
		}
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// A struct literal can omit numeric limits. Apply defaults before options so
// explicit limit options are validated independently.
func (c Config) withDefaults() Config {
	if c.initialized {
		return c
	}
	if c.PDFWhitespaces == "" {
		c.PDFWhitespaces = DefaultPDFWhitespaces
	}
	if c.PDFWhitespacesRegex == "" {
		c.PDFWhitespacesRegex = DefaultPDFWhitespacesRegex
	}
	if c.MaxInputBytes == 0 {
		c.MaxInputBytes = DefaultMaxInputBytes
	}
	if c.MaxTotalDecodedBytes == 0 {
		c.MaxTotalDecodedBytes = DefaultMaxTotalDecodedBytes
	}
	if c.DecodeMemoryLimit == 0 {
		c.DecodeMemoryLimit = DefaultDecodeMemoryLimit
	}
	if c.MaxNestingDepth == 0 {
		c.MaxNestingDepth = DefaultMaxNestingDepth
	}
	if c.MaxXRefEntries == 0 {
		c.MaxXRefEntries = DefaultMaxXRefEntries
	}
	if c.MaxObjects == 0 {
		c.MaxObjects = DefaultMaxObjects
	}
	if c.MaxXRefSections == 0 {
		c.MaxXRefSections = DefaultMaxXRefSections
	}
	if c.MaxIndirectionDepth == 0 {
		c.MaxIndirectionDepth = DefaultMaxIndirectionDepth
	}
	if c.MaxPageTreeDepth == 0 {
		c.MaxPageTreeDepth = DefaultMaxPageTreeDepth
	}
	if c.MaxValues == 0 {
		c.MaxValues = objectLimit
	}
	if c.MaxPageTokens == 0 {
		c.MaxPageTokens = 1_000_000
	}
	if c.MaxContentReferences == 0 {
		c.MaxContentReferences = 1_000_000
	}
	if c.MaxTextDecodeBytes == 0 {
		c.MaxTextDecodeBytes = 128 << 20
	}
	if c.MaxFonts == 0 {
		c.MaxFonts = 20_000
	}
	if c.MaxTotalXMPNodes == 0 {
		c.MaxTotalXMPNodes = 100_000
	}
	if c.MaxScanBytes == 0 {
		c.MaxScanBytes = 268_435_456
	}
	if c.MaxInlineBytes == 0 {
		c.MaxInlineBytes = 33_554_432
	}
	if c.MaxForms == 0 {
		c.MaxForms = 100_000
	}
	if c.MaxTotalTokens == 0 {
		c.MaxTotalTokens = 14_000_000
	}
	if c.MaxPages == 0 {
		c.MaxPages = DefaultMaxPages
	}
	if c.MaxBFRangeSpan == 0 {
		c.MaxBFRangeSpan = DefaultMaxBFRangeSpan
	}
	if c.MaxCMapEntries == 0 {
		c.MaxCMapEntries = DefaultMaxCMapEntries
	}
	if c.MaxXMPBytes == 0 {
		c.MaxXMPBytes = DefaultMaxXMPBytes
	}
	if c.MaxXMPDepth == 0 {
		c.MaxXMPDepth = DefaultMaxXMPDepth
	}
	if c.MaxXMPNodes == 0 {
		c.MaxXMPNodes = DefaultMaxXMPNodes
	}
	c.initialized = true
	return c
}

// WithConfig replaces the parser configuration with cfg. A struct literal
// inherits omitted limits. Explicit limits must be positive.
// PHP equivalent: Parser::__construct($cfg, $config).
func WithConfig(cfg Config) Option {
	return optionFunc(func(c *Config) error {
		*c = cfg.withDefaults()
		return nil
	})
}

// WithFontSpaceLimit sets the TJ kerning threshold for word-space insertion.
// PHP equivalent: Config::setFontSpaceLimit().
func WithFontSpaceLimit(limit int) Option {
	return optionFunc(func(c *Config) error {
		c.FontSpaceLimit = limit
		return nil
	})
}

// WithHorizontalOffset sets the horizontal offset string.
// PHP equivalent: Config::setHorizontalOffset().
func WithHorizontalOffset(offset string) Option {
	return optionFunc(func(c *Config) error {
		c.HorizontalOffset = offset
		return nil
	})
}

// WithPDFWhitespaces sets the bytes treated as PDF white-space.
// PHP equivalent: Config::setPdfWhitespaces().
func WithPDFWhitespaces(ws string) Option {
	return optionFunc(func(c *Config) error {
		c.PDFWhitespaces = ws
		return nil
	})
}

// WithPDFWhitespacesRegex sets the regex pattern for PDF white-space bytes.
// PHP equivalent: Config::setPdfWhitespacesRegex().
func WithPDFWhitespacesRegex(pattern string) Option {
	return optionFunc(func(c *Config) error {
		c.PDFWhitespacesRegex = pattern
		return nil
	})
}

// WithRetainImageContent controls whether image XObject stream payloads are kept in memory.
// PHP equivalent: Config::setRetainImageContent().
func WithRetainImageContent(retain bool) Option {
	return optionFunc(func(c *Config) error {
		c.RetainImageContent = retain
		return nil
	})
}

// WithDecodeMemoryLimit sets the per-stream decompressed byte cap.
// PHP equivalent: Config::setDecodeMemoryLimit().
func WithDecodeMemoryLimit(limit int64) Option {
	return optionFunc(func(c *Config) error {
		c.DecodeMemoryLimit = limit
		return nil
	})
}

// WithMaxTotalDecodedBytes sets the cumulative per-document decompressed byte cap.
func WithMaxTotalDecodedBytes(limit int64) Option {
	return optionFunc(func(c *Config) error {
		c.MaxTotalDecodedBytes = limit
		return nil
	})
}

// WithMaxInputBytes sets the raw PDF input byte cap.
func WithMaxInputBytes(limit int64) Option {
	return optionFunc(func(c *Config) error {
		c.MaxInputBytes = limit
		return nil
	})
}

// WithMaxNestingDepth sets the maximum nesting depth of PDF arrays and dictionaries.
// PHP equivalent: Config::setMaxNestingDepth().
func WithMaxNestingDepth(depth int) Option {
	return optionFunc(func(c *Config) error {
		c.MaxNestingDepth = depth
		return nil
	})
}

// WithDataTmFontInfo controls whether Page.DataTm includes active font ID and font size.
// PHP equivalent: Config::setDataTmFontInfoHasToBeIncluded().
func WithDataTmFontInfo(include bool) Option {
	return optionFunc(func(c *Config) error {
		c.DataTmFontInfo = include
		return nil
	})
}

// WithIgnoreEncryption controls whether PDFs with trailer /Encrypt are parsed instead of rejected.
// PHP equivalent: Config::setIgnoreEncryption().
func WithIgnoreEncryption(ignore bool) Option {
	return optionFunc(func(c *Config) error {
		c.IgnoreEncryption = ignore
		return nil
	})
}

// WithIgnoreFilterDecodingErrors controls whether filter decode errors are tolerated during parsing.
// PHP equivalent: Parser::__construct(['ignore_filter_decoding_errors' => bool]).
func WithIgnoreFilterDecodingErrors(ignore bool) Option {
	return optionFunc(func(c *Config) error {
		c.IgnoreFilterDecodingErrors = ignore
		return nil
	})
}

// WithIgnoreMissingFilterDecoders controls whether unsupported filters are tolerated during parsing.
// PHP equivalent: Parser::__construct(['ignore_missing_filter_decoders' => bool]).
func WithIgnoreMissingFilterDecoders(ignore bool) Option {
	return optionFunc(func(c *Config) error {
		c.IgnoreMissingFilterDecoders = ignore
		return nil
	})
}

// WithMaxXRefEntries sets the maximum number of cross-reference entries allowed.
func WithMaxXRefEntries(limit int) Option {
	return optionFunc(func(c *Config) error {
		c.MaxXRefEntries = limit
		return nil
	})
}

// WithMaxObjects sets the maximum number of indirect objects extracted from a PDF (default 150,000).
func WithMaxObjects(limit int) Option {
	return optionFunc(func(c *Config) error {
		c.MaxObjects = limit
		return nil
	})
}

// WithMaxXRefSections sets the maximum number of /Prev xref sections followed.
func WithMaxXRefSections(limit int) Option {
	return optionFunc(func(c *Config) error {
		c.MaxXRefSections = limit
		return nil
	})
}

// WithMaxBFRangeSpan sets the maximum span of any single beginbfrange entry.
func WithMaxBFRangeSpan(limit int) Option {
	return optionFunc(func(c *Config) error {
		c.MaxBFRangeSpan = limit
		return nil
	})
}

// WithMaxCMapEntries sets the maximum total CMap entries loaded across a document.
func WithMaxCMapEntries(limit int) Option {
	return optionFunc(func(c *Config) error {
		c.MaxCMapEntries = limit
		return nil
	})
}

// WithMaxXMPBytes sets the maximum byte length of an XMP metadata packet.
func WithMaxXMPBytes(limit int64) Option {
	return optionFunc(func(c *Config) error {
		c.MaxXMPBytes = limit
		return nil
	})
}

// WithMaxXMPDepth sets the maximum XML element nesting depth in an XMP metadata packet.
func WithMaxXMPDepth(limit int) Option {
	return optionFunc(func(c *Config) error {
		c.MaxXMPDepth = limit
		return nil
	})
}

// WithMaxXMPNodes sets the maximum number of extracted metadata nodes in an XMP packet.
func WithMaxXMPNodes(limit int) Option {
	return optionFunc(func(c *Config) error {
		c.MaxXMPNodes = limit
		return nil
	})
}

// WithMaxPages sets the maximum number of pages, for example WithMaxPages(50).
// PHP equivalent: no document-wide page count limit.
func WithMaxPages(limit int) Option {
	return optionFunc(func(c *Config) error { c.MaxPages = limit; return nil })
}

// WithMaxValues sets the MaxValues allowance (default 700,000).
func WithMaxValues(limit int) Option {
	return optionFunc(func(c *Config) error { c.MaxValues = limit; return nil })
}

// WithMaxPageTokens sets the MaxPageTokens allowance.
func WithMaxPageTokens(limit int) Option {
	return optionFunc(func(c *Config) error { c.MaxPageTokens = limit; return nil })
}

// WithMaxTotalTokens sets the MaxTotalTokens allowance (default 14,000,000).
func WithMaxTotalTokens(limit int) Option {
	return optionFunc(func(c *Config) error { c.MaxTotalTokens = limit; return nil })
}

// WithMaxContentReferences limits page content references.
func WithMaxContentReferences(limit int) Option {
	return optionFunc(func(c *Config) error { c.MaxContentReferences = limit; return nil })
}

// WithMaxFonts limits inline and indirect fonts per document (default 20_000).
func WithMaxFonts(limit int) Option {
	return optionFunc(func(c *Config) error { c.MaxFonts = limit; return nil })
}

// WithMaxTotalXMPNodes limits XMP nodes across all packets per document (default 100_000).
func WithMaxTotalXMPNodes(limit int) Option {
	return optionFunc(func(c *Config) error { c.MaxTotalXMPNodes = limit; return nil })
}

// WithMaxScanBytes limits content bytes scanned.
func WithMaxScanBytes(limit int) Option {
	return optionFunc(func(c *Config) error { c.MaxScanBytes = limit; return nil })
}

// WithMaxInlineBytes limits inline image header and unsuccessful search bytes.
func WithMaxInlineBytes(limit int) Option {
	return optionFunc(func(c *Config) error { c.MaxInlineBytes = limit; return nil })
}

// WithMaxForms limits form visits.
func WithMaxForms(limit int) Option {
	return optionFunc(func(c *Config) error { c.MaxForms = limit; return nil })
}

// WithMaxTextDecodeBytes sets the input and output allowance for text decoding.
func WithMaxTextDecodeBytes(limit int) Option {
	return optionFunc(func(c *Config) error { c.MaxTextDecodeBytes = limit; return nil })
}
