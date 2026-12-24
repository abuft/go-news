// Package web embeds the static assets of the API's web UI.
package web

import (
	"embed"
	"io/fs"
)

//go:embed static
var assets embed.FS

// FS returns the embedded static assets, rooted at the static directory.
func FS() fs.FS {
	sub, err := fs.Sub(assets, "static")
	if err != nil {
		// The static directory is part of the binary, so this cannot fail.
		panic("web: embed static assets: " + err.Error())
	}

	return sub
}
