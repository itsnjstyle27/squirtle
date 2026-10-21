// Package migrations embeds the inventory database schema and seed data.
package migrations

import "embed"

// FS holds the migration files, applied on startup.
//
//go:embed *.sql
var FS embed.FS
