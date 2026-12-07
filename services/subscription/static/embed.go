// Package static holds the web page of the service (docs/spec/web.md, ADR-0016). app.js and api.js are compiled from
// ts/ by make generate and committed, like the other generated code, so go build needs no Node.js.
package static

import "embed"

// Files are the files of the page, served by the HTTP transport on / and /static/.
//
//go:embed index.html styles.css favicon.svg app.js api.js
var Files embed.FS
