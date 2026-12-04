// Package migrations embeds the goose SQL migrations so the single binary can
// apply them without shipping a separate migrations directory.
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
