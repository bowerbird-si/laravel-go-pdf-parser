//go:build !unix

package laravelpdfparser

import (
	"fmt"
	"os"

	"github.com/bowerbird-si/laravel-go-pdf-parser"
)

func openUploadFile(path string) (*os.File, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: upload is not a regular file", pdfparser.ErrIO)
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	opened, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, err
	}
	if !os.SameFile(info, opened) {
		file.Close()
		return nil, fmt.Errorf("%w: upload changed during open", pdfparser.ErrIO)
	}
	return file, nil
}
