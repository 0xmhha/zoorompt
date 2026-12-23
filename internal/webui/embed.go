// Package webui embeds the compiled React/Vite local workbench static bundle into
// the single CGO-free zoorompt Go binary (D-03, N-06, ADR-004).
package webui

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var rawFS embed.FS

// DistFS returns a sub-filesystem rooted at the built web/dist directory.
func DistFS() (fs.FS, error) {
	return fs.Sub(rawFS, "dist")
}
