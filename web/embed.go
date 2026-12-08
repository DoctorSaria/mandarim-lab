package web

import "embed"

// StaticFS embeds CSS, local htmx.min.js, and vanilla JS scripts into the Go binary.
//
//go:embed static
var StaticFS embed.FS
