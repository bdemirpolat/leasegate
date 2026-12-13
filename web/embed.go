// Package web holds the built web app, embedded into the binary.
package web

import "embed"

// Dist is the output of `npm run build`. Before the first build it holds only
// dist/.gitkeep, so the Go code still compiles.
//
//go:embed all:dist
var Dist embed.FS

// QueryExamples are the example queries of the request form. Agents get the
// same ones.
//
//go:embed src/api/queryExamples.json
var QueryExamples string
