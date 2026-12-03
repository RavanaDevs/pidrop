// Package web embeds the built React app into the server binary.
//
// It sits inside web/ because //go:embed cannot reach parent folders.
// dist/ holds a committed .gitkeep, so the server builds (with a placeholder
// page) even before `npm run build` has run.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// FS returns the built app, rooted at dist/.
func FS() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err) // dist is embedded at build time, so this cannot fail
	}
	return sub
}
