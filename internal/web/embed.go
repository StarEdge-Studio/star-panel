package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var embeddedFS embed.FS

// DistFS returns the embedded frontend build directory (`dist`).
func DistFS() (fs.FS, error) {
	return fs.Sub(embeddedFS, "dist")
}
