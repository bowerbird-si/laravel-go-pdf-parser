package laravelpdfparser_test

import (
	"bytes"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/bowerbird-si/laravel-go-pdf-parser"
	"github.com/bowerbird-si/laravel-go-pdf-parser/laravelpdfparser"
)

type pdfUploadForm struct {
	Document *web.Upload `json:"document"`
}

func TestLaravelIntegrationAndUpload(t *testing.T) {
	samplePDF, err := os.ReadFile(filepath.Join("..", "testdata", "conformance", "pdfs", "simple_hello.pdf"))
	if err != nil {
		t.Fatal(err)
	}

	app, err := laravel.New(laravel.Options{
		Config: laraveltest.Config(),
		Packages: []laravel.Package{
			laravelpdfparser.New(func(cfg *laravelpdfparser.Config) {
				cfg.Parser.DecodeMemoryLimit = 16 * 1024 * 1024
				cfg.Parser.RetainImageContent = false
			}),
		},
		Routes: laravel.Routes{
			Bare: func(router *routing.Router, _ *config.Config) {
				router.Post("/extract", func(r *web.Request) *web.Response {
					form, err := r.Bind[pdfUploadForm]()
					if err != nil {
						return web.Text(err.Error()).WithStatus(http.StatusBadRequest)
					}
					svc := laravelpdfparser.From(r)
					doc, err := svc.ParseUpload(form.Document)
					if err != nil {
						return web.Text(err.Error()).WithStatus(http.StatusUnprocessableEntity)
					}
					text, err := doc.Text()
					if err != nil {
						return web.Text(err.Error()).WithStatus(http.StatusUnprocessableEntity)
					}
					return web.Text(text)
				})
				router.Get("/config", func(r *web.Request) *web.Response {
					cfg := laravelpdfparser.ConfigFrom(r)
					if cfg.Parser.DecodeMemoryLimit != 16*1024*1024 || cfg.Parser.RetainImageContent {
						return web.Text("bad config").WithStatus(http.StatusInternalServerError)
					}
					return web.Text("ok")
				})
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := app.Close(); err != nil {
			t.Error(err)
		}
	})

	// Check configured limits are propagated through request context.
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/config", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "ok" {
		t.Fatalf("/config: status=%d body=%q", rec.Code, rec.Body.String())
	}

	// Upload synthetic PDF via multipart form.
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("document", "hello.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(samplePDF); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodPost, "/extract", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec = httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "Hello, PDF world!" {
		t.Fatalf("/extract: status=%d body=%q", rec.Code, rec.Body.String())
	}
}

func TestLaravelPackageValidationAndErrors(t *testing.T) {
	var nilPkg *laravelpdfparser.Package
	if err := nilPkg.Register(nil); !errors.Is(err, pdfparser.ErrInvalidOption) {
		t.Fatalf("expected ErrInvalidOption for nil package Register, got %v", err)
	}

	if _, err := laravel.New(laravel.Options{
		Config: laraveltest.Config(),
		Packages: []laravel.Package{
			laravelpdfparser.New(func(cfg *laravelpdfparser.Config) {
				cfg.Parser.DecodeMemoryLimit = -5
			}),
		},
	}); !errors.Is(err, pdfparser.ErrInvalidOption) {
		t.Fatalf("expected ErrInvalidOption for negative limit, got %v", err)
	}

	// Fallback From(nil) uses DefaultConfig and parses bytes cleanly.
	samplePDF, err := os.ReadFile(filepath.Join("..", "testdata", "conformance", "pdfs", "simple_hello.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	svc := laravelpdfparser.From(nil)
	doc, err := svc.ParseBytes(samplePDF)
	if err != nil {
		t.Fatal(err)
	}
	txt, err := doc.Text()
	if err != nil || txt != "Hello, PDF world!" {
		t.Fatalf("unexpected text %q, err %v", txt, err)
	}

	if _, err := laravelpdfparser.ParseUpload(nil); !errors.Is(err, pdfparser.ErrIO) {
		t.Fatalf("expected ErrIO for nil upload, got %v", err)
	}
}
