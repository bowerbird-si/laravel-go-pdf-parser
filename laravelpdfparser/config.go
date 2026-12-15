package laravelpdfparser

import (
	"github.com/bowerbird-si/laravel-go-pdf-parser"
)

// Config holds application-wide PDF parser settings for Laravel for Go.
// Start from [DefaultConfig] and adjust the fields your application needs.
type Config struct {
	// Parser holds the underlying pdfparser.Config limits and extraction options.
	Parser pdfparser.Config
}

// DefaultConfig returns a [Config] initialized with [pdfparser.DefaultConfig].
func DefaultConfig() Config {
	return Config{
		Parser: pdfparser.DefaultConfig(),
	}
}

// Validate checks that all configured PDF parser limits are valid.
func (c Config) Validate() error {
	return c.Parser.Validate()
}

func (c Config) parserOptions(opts []pdfparser.Option) []pdfparser.Option {
	all := make([]pdfparser.Option, 0, 1+len(opts))
	all = append(all, pdfparser.WithConfig(c.Parser))
	all = append(all, opts...)
	return all
}
