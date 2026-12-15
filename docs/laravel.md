# Laravel integration

Register `laravelpdfparser` on a Laravel for Go v0.3.0 application to share PDF security limits across routes and parse multipart PDF uploads safely.

## Register the package

Add `laravelpdfparser.New(...)` to `laravel.Options.Packages`. Every callback edits a copy of `laravelpdfparser.DefaultConfig()` and is validated at boot time:

```go
app, err := laravel.New(laravel.Options{
	Packages: []laravel.Package{
		laravelpdfparser.New(func(cfg *laravelpdfparser.Config) {
			cfg.Parser.MaxInputBytes = 20 * 1024 * 1024
			cfg.Parser.DecodeMemoryLimit = 16 * 1024 * 1024
			cfg.Parser.MaxTotalDecodedBytes = 64 * 1024 * 1024
			cfg.Parser.RetainImageContent = false
		}),
	},
})
```

Invalid negative limits fail `laravel.New` immediately with `pdfparser.ErrInvalidOption`.

## Parse multipart uploads in a handler

Bind the uploaded file to a `*web.Upload` field and call `laravelpdfparser.From(r).ParseUpload(upload)`:

```go
type uploadForm struct {
	Document *web.Upload `json:"document"`
}

router.Post("/extract", func(r *web.Request) *web.Response {
	form, err := r.Bind[uploadForm]()
	if err != nil {
		return web.Text("missing upload").WithStatus(http.StatusBadRequest)
	}
	doc, err := laravelpdfparser.From(r).ParseUpload(form.Document)
	if errors.Is(err, pdfparser.ErrLimitExceeded) {
		return web.Text("PDF exceeds configured limits").WithStatus(http.StatusRequestEntityTooLarge)
	}
	if errors.Is(err, pdfparser.ErrEncryptedPDF) {
		return web.Text("encrypted PDFs are not supported").WithStatus(http.StatusUnprocessableEntity)
	}
	if err != nil {
		return web.Text("invalid PDF").WithStatus(http.StatusUnprocessableEntity)
	}
	text, err := doc.Text()
	if err != nil {
		return web.Text("could not extract text").WithStatus(http.StatusUnprocessableEntity)
	}
	return web.Text(text)
})
```

`ParseUpload` opens the uploaded file without following symlinks (`O_NOFOLLOW | O_NONBLOCK` on Unix), verifies that it is a regular file, enforces `MaxInputBytes`, parses the PDF with the application's configured limits, and closes the file descriptor before returning.

## Optional registration and per-call overrides

If a route calls `laravelpdfparser.From(r)` when the package was not registered, it falls back to `laravelpdfparser.DefaultConfig()`. Every `Service` method (`ParseUpload`, `ParseBytes`, `ParseReader`, `ParseFile`, `Parser`) accepts trailing `pdfparser.Option` values that override the application defaults for that call only.
