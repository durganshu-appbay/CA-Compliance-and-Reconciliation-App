// Package web embeds the built React app so the Go server can serve it.
package web

import (
	"embed"
	"io/fs"
)

// dist/.gitkeep is committed so this compiles before the first build; vite copies it back
// from public/ on every build, because a build empties dist.
//
//go:embed all:dist
var dist embed.FS

// Dist returns the contents of web/dist (empty until `npm run build` has been run).
func Dist() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err) // "dist" is fixed at compile time, so this cannot happen
	}
	return sub
}
