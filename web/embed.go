// Package web embeds the production build of the Angular UI. Build it with
// `make ui`; until then only the committed placeholder is embedded and the
// platform serves a "UI not built" page.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist/browser
var dist embed.FS

// Assets returns the built UI rooted at its index.html.
func Assets() fs.FS {
	f, err := fs.Sub(dist, "dist/browser")
	if err != nil {
		panic(err)
	}
	return f
}
