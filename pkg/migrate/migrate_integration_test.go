//go:build integration

package migrate_test

import (
	"context"
	"testing"
	"testing/fstest"

	"github.com/itsnjstyle27/squirtle/pkg/internal/testinfra"
	"github.com/itsnjstyle27/squirtle/pkg/migrate"
)

func TestUpIsIdempotent(t *testing.T) {
	pg, err := testinfra.StartPostgres(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer pg.Terminate()
	pool, dsn := pg.NewDatabase(t)

	fsys := fstest.MapFS{
		"migrations/0001_products.up.sql":   {Data: []byte(`CREATE TABLE products (id TEXT PRIMARY KEY);`)},
		"migrations/0001_products.down.sql": {Data: []byte(`DROP TABLE products;`)},
		"migrations/0002_price.up.sql":      {Data: []byte(`ALTER TABLE products ADD COLUMN price_paise BIGINT NOT NULL DEFAULT 0;`)},
		"migrations/0002_price.down.sql":    {Data: []byte(`ALTER TABLE products DROP COLUMN price_paise;`)},
	}

	for range 2 { // the second run must be a no-op, as on every restart
		v, err := migrate.Up(dsn, fsys, "migrations")
		if err != nil {
			t.Fatal(err)
		}
		if v != 2 {
			t.Fatalf("version = %d, want 2", v)
		}
	}
	if _, err := pool.Exec(context.Background(), `INSERT INTO products (id, price_paise) VALUES ('p1', 4500)`); err != nil {
		t.Fatalf("schema not applied: %v", err)
	}
}
