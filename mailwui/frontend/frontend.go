// Package frontend is the web UI's page, built from ../web by
// web/build.sh: index.html, app.css and the bundled app.js.
package frontend

import "embed"

// Files are the page's files.
//
//go:embed index.html app.css app.js
var Files embed.FS
