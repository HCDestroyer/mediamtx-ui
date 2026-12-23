// Package web holds the booth's interface, built from src/booth in the repository root
// (npm run build:booth) and kept here so the program carries it.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// UI is the built interface.
func UI() fs.FS {
	f, _ := fs.Sub(dist, "dist")
	return f
}
