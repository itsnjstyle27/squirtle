// Package migrate applies a service's embedded SQL migrations at startup.
package migrate

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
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

// pgx5URL rewrites a postgres:// DSN to the scheme the pgx/v5 driver expects
// and drops pgxpool-only settings (pool_max_conns etc.): migrate opens a plain
// connection, and Postgres rejects parameters it does not know.
func pgx5URL(dsn string) (string, error) {
	u, err := url.Parse(dsn)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return "", errors.New("database URL must start with postgres:// or postgresql://")
	}
	q := u.Query()
	for k := range q {
		if strings.HasPrefix(k, "pool_") {
			q.Del(k)
		}
	}
	u.Scheme, u.RawQuery = "pgx5", q.Encode()
	return u.String(), nil
}
