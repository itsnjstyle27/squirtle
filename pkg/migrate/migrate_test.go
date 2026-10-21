package migrate

import "testing"

func TestPgx5URL(t *testing.T) {
	got, err := pgx5URL("postgres://u:p@db:5432/inv?sslmode=disable&pool_max_conns=20")
	if err != nil || got != "pgx5://u:p@db:5432/inv?sslmode=disable" {
		t.Fatalf("got %q %v", got, err)
	}
	if _, err := pgx5URL("mysql://x"); err == nil {
		t.Fatal("non-postgres URL accepted")
	}
}
