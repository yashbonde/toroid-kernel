// Package web embeds the browser client assets served by the GUI backend.
package web

import "embed"

//go:embed *.html *.js *.css *.svg *.txt
var Files embed.FS
