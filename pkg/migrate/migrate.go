// Package migrate applies a service's embedded SQL migrations at startup.
package migrate

import (
	"errors"
	"fmt"
	"io/fs"
	"strings"

	gomigrate "github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5" // registers pgx5://
	"github.com/golang-migrate/migrate/v4/source/iofs"
)

// Up applies every pending migration found in dir inside fsys. golang-migrate
// holds a Postgres advisory lock while it runs, so replicas that start at the
// same time do not race each other.
//
// Typical use from a service:
//
//	//go:embed migrations/*.sql
//	var migrations embed.FS
//	migrate.Up(cfg.DatabaseURL, migrations, "migrations")
func Up(dsn string, fsys fs.FS, dir string) (version uint, err error) {
	src, err := iofs.New(fsys, dir)
	if err != nil {
		return 0, fmt.Errorf("migration source: %w", err)
	}
	url, err := pgx5URL(dsn)
	if err != nil {
		return 0, err
	}
	m, err := gomigrate.NewWithSourceInstance("iofs", src, url)
	if err != nil {
		return 0, fmt.Errorf("migrate init: %w", err)
	}
	defer func() {
		srcErr, dbErr := m.Close()
		err = errors.Join(err, srcErr, dbErr)
	}()

	if err := m.Up(); err != nil && !errors.Is(err, gomigrate.ErrNoChange) {
		return 0, fmt.Errorf("migrate up: %w", err)
	}
	v, dirty, err := m.Version()
	if err != nil && !errors.Is(err, gomigrate.ErrNilVersion) {
		return 0, fmt.Errorf("migrate version: %w", err)
	}
	if dirty {
		return v, fmt.Errorf("database is dirty at version %d; fix it by hand, then force the version", v)
	}
	return v, nil
}

// pgx5URL rewrites a postgres:// DSN to the scheme the pgx/v5 driver expects.
func pgx5URL(dsn string) (string, error) {
	for _, prefix := range []string{"postgres://", "postgresql://"} {
		if rest, ok := strings.CutPrefix(dsn, prefix); ok {
			return "pgx5://" + rest, nil
		}
	}
	return "", errors.New("database URL must start with postgres:// or postgresql://")
}
