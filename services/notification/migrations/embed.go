// Package migrations embeds the notification database schema.
package migrations

import "embed"

// FS holds the migration files, applied on startup.
//
//go:embed *.sql
var FS embed.FS
