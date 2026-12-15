package laravelpdfparser

import (
	"fmt"
	"os"

	"go.laravel.com/web"

	"github.com/bowerbird-si/laravel-go-pdf-parser"
)

// ParseUpload parses a Laravel multipart upload using [DefaultConfig] and any
// optional per-call [pdfparser.Option] overrides.
func ParseUpload(upload *web.Upload, opts ...pdfparser.Option) (*pdfparser.Document, error) {
	return From(nil).ParseUpload(upload, opts...)
}

// ParseUpload opens and parses a Laravel multipart upload with the application's
// configured PDF parser defaults. Per-call options override those defaults.
// The upload file handle is closed before returning.
func (s *Service) ParseUpload(upload *web.Upload, opts ...pdfparser.Option) (*pdfparser.Document, error) {
	file, err := openUpload(upload)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	p, err := s.Parser(opts...)
	if err != nil {
		return nil, err
	}
	cfg := p.Config()
	if cfg.MaxInputBytes > 0 {
		if st, statErr := file.Stat(); statErr == nil && st.Size() > cfg.MaxInputBytes {
			return nil, &pdfparser.LimitError{
				Kind:   pdfparser.LimitInputBytes,
				Limit:  cfg.MaxInputBytes,
				Actual: st.Size(),
			}
		}
	}
	return p.ParseReader(file)
}

func openUpload(upload *web.Upload) (*os.File, error) {
	if upload == nil {
		return nil, fmt.Errorf("%w: nil upload", pdfparser.ErrIO)
	}
	file, err := openUploadFile(upload.Path())
	if err != nil {
		return nil, fmt.Errorf("%w: open upload: %w", pdfparser.ErrIO, err)
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, fmt.Errorf("%w: inspect upload: %w", pdfparser.ErrIO, err)
	}
	if !info.Mode().IsRegular() {
		file.Close()
		return nil, fmt.Errorf("%w: upload is not a regular file", pdfparser.ErrIO)
	}
	return file, nil
}
