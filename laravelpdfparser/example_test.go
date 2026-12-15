package laravelpdfparser_test

import (
	"fmt"

	laravel "go.laravel.com"
	"go.laravel.com/laraveltest"

	"github.com/bowerbird-si/laravel-go-pdf-parser/laravelpdfparser"
)

func ExampleNew() {
	app, err := laravel.New(laravel.Options{
		Config: laraveltest.Config(),
		Packages: []laravel.Package{
			laravelpdfparser.New(func(cfg *laravelpdfparser.Config) {
				cfg.Parser.DecodeMemoryLimit = 32 * 1024 * 1024
				cfg.Parser.RetainImageContent = false
			}),
		},
	})
	if err != nil {
		panic(err)
	}
	defer app.Close()
	fmt.Println(app != nil)
	// Output: true
}
