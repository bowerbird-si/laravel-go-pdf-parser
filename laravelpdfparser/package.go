package laravelpdfparser

import (
	"context"
	"fmt"
	"io"
	"slices"

	laravel "go.laravel.com"
	"go.laravel.com/web"

	"github.com/bowerbird-si/laravel-go-pdf-parser"
)

// Package installs the PDF parser service in a Laravel for Go application.
// Its zero value installs [DefaultConfig].
type Package struct {
	configure []func(*Config)
}

var _ laravel.Package = (*Package)(nil)

// New creates a Laravel package for PDF parsing. Callbacks amend [DefaultConfig]
// in order when the application boots.
func New(configure ...func(*Config)) *Package {
	return &Package{configure: slices.Clone(configure)}
}

type serviceKey struct{}

// Register validates and installs the PDF parser service on the Laravel application.
func (p *Package) Register(app *laravel.Registrar) error {
	if p == nil {
		return fmt.Errorf("laravelpdfparser: %w: nil package", pdfparser.ErrInvalidOption)
	}
	cfg := DefaultConfig()
	for _, change := range p.configure {
		if change != nil {
			change(&cfg)
		}
	}
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("laravelpdfparser: %w", err)
	}

	svc := Service{config: cfg}
	app.Services(svc)
	app.Middleware(func(m *laravel.Middleware) {
		m.Global.Prepend(web.MiddlewareFunc(func(r *web.Request, next web.Next) *web.Response {
			return next(r.WithContext(context.WithValue(r.Context(), serviceKey{}, svc)))
		}))
	})
	return nil
}

// Service parses PDF bytes, streams, files, and uploaded files using the
// application's configured [Config] defaults. Obtain one with [From].
type Service struct {
	config Config
}

// From returns a PDF parser [Service] for r's application. It falls back to
// [DefaultConfig] if the application did not register [Package] or r is nil.
func From(r *web.Request) *Service {
	if r != nil && r.Request != nil {
		if svc, ok := r.Context().Value(serviceKey{}).(Service); ok {
			return &svc
		}
	}
	return &Service{config: DefaultConfig()}
}

// ConfigFrom returns a copy of the [Config] active for r.
func ConfigFrom(r *web.Request) Config {
	return From(r).config
}

// Parser returns a [*pdfparser.Parser] configured with the service's defaults
// plus any per-call option overrides.
func (s *Service) Parser(opts ...pdfparser.Option) (*pdfparser.Parser, error) {
	return pdfparser.New(s.config.parserOptions(opts)...)
}

// ParseBytes parses raw PDF bytes with the application's configured limits and options.
func (s *Service) ParseBytes(data []byte, opts ...pdfparser.Option) (*pdfparser.Document, error) {
	p, err := s.Parser(opts...)
	if err != nil {
		return nil, err
	}
	return p.ParseBytes(data)
}

// ParseReader parses a PDF from r with the application's configured limits and options.
func (s *Service) ParseReader(r io.Reader, opts ...pdfparser.Option) (*pdfparser.Document, error) {
	p, err := s.Parser(opts...)
	if err != nil {
		return nil, err
	}
	return p.ParseReader(r)
}

// ParseFile parses a PDF file on disk with the application's configured limits and options.
// Applications must validate and sandbox untrusted file paths before calling ParseFile.
func (s *Service) ParseFile(path string, opts ...pdfparser.Option) (*pdfparser.Document, error) {
	p, err := s.Parser(opts...)
	if err != nil {
		return nil, err
	}
	return p.ParseFile(path)
}
