// Package migrations embeds the order database schema.
package migrations

import "embed"

// FS holds the migration files, applied on startup.
//
//go:embed *.sql
var FS embed.FS
