// Package migrations embeds the fulfilment database schema and seed riders.
package migrations

import "embed"

// FS holds the migration files, applied on startup.
//
//go:embed *.sql
var FS embed.FS
