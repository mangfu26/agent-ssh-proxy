// Package web contains the management console bundled into the executable.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var files embed.FS

// Assets returns the built web application, rooted at its index.html.
func Assets() fs.FS {
	assets, err := fs.Sub(files, "dist")
	if err != nil {
		panic(err)
	}
	return assets
}
