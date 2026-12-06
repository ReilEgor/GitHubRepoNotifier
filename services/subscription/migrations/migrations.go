// Package migrations holds the schema of the subscription database. The files are built into the binary,
// so an image always carries the migrations of its own version (ADR-0013).
package migrations

import "embed"

// Blocking holds the structural migrations applied on start, before the service takes requests.
//
//go:embed *.sql
var Blocking embed.FS
