package pdfparser

import (
	"fmt"
	"io"
	"os"
)

// Parser parses PDF bytes, streams, or files into a [Document].
// A Parser holds only immutable configuration and is safe for concurrent use
// across goroutines.
// PHP equivalent: Smalot\PdfParser\Parser.
type Parser struct {
	cfg Config
}

// New creates a [Parser] configured with safe defaults plus any functional [Option]s.
// PHP equivalent: new Smalot\PdfParser\Parser($cfg, $config).
func New(opts ...Option) (*Parser, error) {
	cfg, err := applyOptions(DefaultConfig(), opts)
	if err != nil {
		return nil, err
	}
	return &Parser{cfg: cfg}, nil
}

// Config returns a copy of the parser's active [Config].
// PHP equivalent: Parser::getConfig().
func (p *Parser) Config() Config {
	if p == nil {
		return DefaultConfig()
	}
	return p.cfg.withDefaults()
}

// ParseBytes parses raw PDF bytes into a [Document].
// PHP equivalent: Parser::parseContent($content).
func (p *Parser) ParseBytes(data []byte) (doc *Document, err error) {
	cfg := p.Config()
	defer func() {
		if r := recover(); r != nil {
			doc = nil
			err = fmt.Errorf("pdfparser: internal parser error: %v", r)
		}
	}()

	parsed, err := parseRawPDF(data, cfg)
	if err != nil {
		return nil, err
	}

	doc = &Document{work: parsed.work,
		cfg:        cfg,
		trailer:    parsed.trailer,
		objects:    parsed.objects,
		objectIDs:  parsed.objectList,
		dictionary: make(map[string]TypeIndex),
		xmp:        make(map[string]any),
	}
	for _, xmlPacket := range parsed.xmpPackets {
		doc.ExtractXMPMetadata(xmlPacket)
		if doc.initErr != nil {
			return nil, doc.initErr
		}
	}
	if err := doc.work.details(doc); err != nil {
		return nil, err
	}
	doc.Init()
	if doc.initErr != nil {
		return nil, doc.initErr
	}

	return doc, nil
}

// ParseFile reads a PDF file from disk and parses it into a [Document].
// Applications must validate and sandbox untrusted file paths before calling ParseFile.
// PHP equivalent: Parser::parseFile($filename).
func (p *Parser) ParseFile(path string) (*Document, error) {
	cfg := p.Config()
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrIO, err)
	}
	defer f.Close()

	if cfg.MaxInputBytes > 0 {
		if st, statErr := f.Stat(); statErr == nil && st.Mode().IsRegular() && st.Size() > cfg.MaxInputBytes {
			return nil, &LimitError{
				Kind:   LimitInputBytes,
				Limit:  cfg.MaxInputBytes,
				Actual: st.Size(),
			}
		}
	}
	return p.ParseReader(f)
}

// ParseReader reads raw PDF bytes from r (bounded by Config.MaxInputBytes) and parses them.
func (p *Parser) ParseReader(r io.Reader) (*Document, error) {
	if r == nil {
		return nil, fmt.Errorf("%w: nil reader", ErrIO)
	}
	cfg := p.Config()
	var (
		data []byte
		err  error
	)
	if cfg.MaxInputBytes > 0 && cfg.MaxInputBytes < 1<<63-1 {
		limited := io.LimitReader(r, cfg.MaxInputBytes+1)
		data, err = io.ReadAll(limited)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrIO, err)
		}
		if int64(len(data)) > cfg.MaxInputBytes {
			return nil, &LimitError{
				Kind:   LimitInputBytes,
				Limit:  cfg.MaxInputBytes,
				Actual: int64(len(data)),
			}
		}
	} else {
		data, err = io.ReadAll(r)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrIO, err)
		}
	}
	return p.ParseBytes(data)
}

// ParseBytes parses raw PDF bytes with optional [Option] overrides.
// PHP equivalent: (new Parser())->parseContent($content).
func ParseBytes(data []byte, opts ...Option) (*Document, error) {
	p, err := New(opts...)
	if err != nil {
		return nil, err
	}
	return p.ParseBytes(data)
}

// ParseFile reads and parses a PDF file from disk with optional [Option] overrides.
// PHP equivalent: (new Parser())->parseFile($filename).
func ParseFile(path string, opts ...Option) (*Document, error) {
	p, err := New(opts...)
	if err != nil {
		return nil, err
	}
	return p.ParseFile(path)
}

// ParseReader reads and parses a PDF stream with optional [Option] overrides.
func ParseReader(r io.Reader, opts ...Option) (*Document, error) {
	p, err := New(opts...)
	if err != nil {
		return nil, err
	}
	return p.ParseReader(r)
}
