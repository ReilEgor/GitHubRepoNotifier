// Package migrations holds the schema of the subscription database. The files are built into the binary,
// so an image always carries the migrations of its own version (ADR-0013). The rules of what goes where are in
// docs/spec/delivery.md and are checked by scripts/check.sh migrations.
package migrations

import (
	"embed"

	"github.com/ReilEgor/GitHubRepoNotifier/shared/infrastructure/storage/postgres/migration"
)

//go:embed *.sql background
var files embed.FS

// Blocking holds the structural migrations applied on start, before the service takes requests.
var Blocking = migration.Sequence{Source: files, Table: migration.BlockingTable}

// Background holds the indexes and data updates that migrate --background applies after the switch.
var Background = migration.Sequence{Source: files, Dir: "background", Table: migration.BackgroundTable}
