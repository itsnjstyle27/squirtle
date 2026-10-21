//go:build integration

// Package testkit starts throwaway Postgres and Redpanda containers for the
// integration tests across the repo (pkg and services). Each test package starts its containers
// once in TestMain; individual tests get a fresh database or topic so they
// never see each other's data.
package testkit

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/modules/redpanda"
	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
)

// Images match deploy/compose.yaml so tests run against what we deploy.
const (
	PostgresImage = "postgres:18.6-alpine"
	RedpandaImage = "redpandadata/redpanda:v26.2.5"
)

// Postgres is a running Postgres container.
type Postgres struct {
	ctr   *tcpostgres.PostgresContainer
	admin *pgxpool.Pool
	dsn   string
}

// StartPostgres starts a container. Call Terminate when done.
func StartPostgres(ctx context.Context) (*Postgres, error) {
	ctr, err := tcpostgres.Run(ctx, PostgresImage,
		tcpostgres.WithDatabase("squirtle"),
		tcpostgres.WithUsername("squirtle"),
		tcpostgres.WithPassword("squirtle"),
		tcpostgres.BasicWaitStrategies(),
	)
	if err != nil {
		return nil, fmt.Errorf("start postgres: %w", err)
	}
	dsn, err := ctr.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		return nil, err
	}
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, err
	}
	return &Postgres{ctr: ctr, admin: admin, dsn: dsn}, nil
}

// Terminate stops the container.
func (p *Postgres) Terminate() {
	p.admin.Close()
	_ = testcontainers.TerminateContainer(p.ctr)
}

// NewDatabase creates an empty database, applies the given DDL and returns a
// pool plus its DSN. The pool is closed when the test ends.
func (p *Postgres) NewDatabase(t *testing.T, ddl ...string) (*pgxpool.Pool, string) {
	t.Helper()
	ctx := context.Background()
	name := "t_" + RandomSuffix()
	if _, err := p.admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatalf("create database: %v", err)
	}
	u, err := url.Parse(p.dsn)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	dsn := u.String()

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect %s: %v", name, err)
	}
	t.Cleanup(pool.Close)
	for _, stmt := range ddl {
		if _, err := pool.Exec(ctx, stmt); err != nil {
			t.Fatalf("apply ddl: %v", err)
		}
	}
	return pool, dsn
}

// Kafka is a running single-node Redpanda.
type Kafka struct {
	ctr     *redpanda.Container
	Brokers []string
}

// StartRedpanda starts a broker with topic auto-creation disabled, like the
// compose stack.
func StartRedpanda(ctx context.Context) (*Kafka, error) {
	ctr, err := redpanda.Run(ctx, RedpandaImage)
	if err != nil {
		return nil, fmt.Errorf("start redpanda: %w", err)
	}
	broker, err := ctr.KafkaSeedBroker(ctx)
	if err != nil {
		return nil, err
	}
	return &Kafka{ctr: ctr, Brokers: []string{broker}}, nil
}

// Terminate stops the container.
func (k *Kafka) Terminate() { _ = testcontainers.TerminateContainer(k.ctr) }

// CreateTopic creates a uniquely named topic and returns its name.
func (k *Kafka) CreateTopic(t *testing.T, prefix string, partitions int32) string {
	t.Helper()
	cl, err := kgo.NewClient(kgo.SeedBrokers(k.Brokers...))
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	name := prefix + "-" + RandomSuffix()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	resp, err := kadm.NewClient(cl).CreateTopic(ctx, partitions, 1, nil, name)
	if err != nil || resp.Err != nil {
		t.Fatalf("create topic %s: %v %v", name, err, resp.Err)
	}
	return name
}

// RandomSuffix returns 8 random hex characters.
func RandomSuffix() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
