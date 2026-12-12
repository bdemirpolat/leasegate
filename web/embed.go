// Package web holds the built web app, embedded into the binary.
package web

import "embed"

// Dist is the output of `npm run build`. Before the first build it holds only
// dist/.gitkeep, so the Go code still compiles.
//
//go:embed all:dist
var Dist embed.FS
